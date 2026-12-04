package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"
)

// Errors reported while binding certificate subjects, renewing versions,
// authorizing writes and revoking bindings.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrBindingExists   = errors.New("account already has a binding")
	ErrBindingNotFound = errors.New("binding not found")
	ErrBindingRevoked  = errors.New("binding revoked")
	ErrStaleVersion    = errors.New("certificate version is stale")
	ErrVersionConflict = errors.New("certificate version conflict")
	ErrRenewalBudget   = errors.New("renewal budget exhausted")
	ErrSubjectMismatch = errors.New("host does not match the bound subject")
	ErrBadSnapshot     = errors.New("malformed binding snapshot")
)

// BindingConfig carries the bound on renewals kept for one binding. A
// non-positive value means no bound.
type BindingConfig struct {
	MaxRenewalsPerBinding int
}

// BindingState is the lifecycle position of one account binding.
type BindingState string

const (
	// BindingStateBound marks a binding that can authorize writes.
	BindingStateBound BindingState = "bound"
	// BindingStateRevoked marks a binding that is permanently retired.
	BindingStateRevoked BindingState = "revoked"
)

// SubjectBinding is one certificate subject bound to one account at one
// version.
type SubjectBinding struct {
	AccountID string
	Subject   string
	Version   int
	State     BindingState
	Renewals  int
	CreatedAt time.Time
	UpdatedAt time.Time
	RevokedAt time.Time
}

// BindingStats reports binding occupancy and authorization outcomes.
type BindingStats struct {
	Accounts int
	Active   int
	Revoked  int
	Renewals int
	Allowed  int
	Rejected int
}

const (
	certSnapshotFormat   = "gsb/batch60-go-safety-auth-13/cert-subject-binding"
	certSnapshotVersion  = 1
	maxDomainNameLength  = 253
	maxDomainLabelLength = 63
)

type certSnapshot struct {
	Format   string                    `json:"format"`
	Version  int                       `json:"version"`
	Config   BindingConfig             `json:"config"`
	Allowed  int                       `json:"allowed"`
	Rejected int                       `json:"rejected"`
	Bindings map[string]SubjectBinding `json:"bindings"`
}

// CertSubjectBinding owns account bindings, their certificate subject
// patterns and the current version that is allowed to write.
type CertSubjectBinding struct {
	cfg      BindingConfig
	now      time.Time
	mu       sync.Mutex
	bindings map[string]SubjectBinding
	allowed  int
	rejected int
}

// NewCertSubjectBinding builds an empty binding store with the given bound.
func NewCertSubjectBinding(cfg BindingConfig) *CertSubjectBinding {
	return &CertSubjectBinding{
		cfg:      cfg,
		bindings: make(map[string]SubjectBinding),
	}
}

// Config returns the limits the store was built with.
func (b *CertSubjectBinding) Config() BindingConfig {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.cfg
}

// SetNow moves the module clock used for binding timestamps.
func (b *CertSubjectBinding) SetNow(now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.now = now
}

func (b *CertSubjectBinding) ensureBindingsLocked() {
	if b.bindings == nil {
		b.bindings = make(map[string]SubjectBinding)
	}
}

func (b *CertSubjectBinding) currentTimeLocked() time.Time {
	if b.now.IsZero() {
		return time.Now().UTC()
	}
	return b.now
}

func validAccountID(accountID string) bool {
	return strings.TrimSpace(accountID) != ""
}

func validDomainName(domain string) bool {
	if domain == "" || len(domain) > maxDomainNameLength {
		return false
	}
	if strings.ContainsAny(domain, " \t\r\n") {
		return false
	}

	labels := strings.Split(domain, ".")
	for _, label := range labels {
		if label == "" || len(label) > maxDomainLabelLength || strings.Contains(label, "*") {
			return false
		}
	}
	return true
}

func validSubjectPattern(subject string) bool {
	if subject == "" {
		return false
	}
	if strings.HasPrefix(subject, "*.") {
		return validDomainName(subject[2:])
	}
	return validDomainName(subject)
}

func subjectMatches(pattern, host string) bool {
	if pattern == "" || host == "" || !validSubjectPattern(pattern) || !validDomainName(host) {
		return false
	}

	if strings.HasPrefix(pattern, "*.") {
		baseLabels := strings.Split(pattern[2:], ".")
		hostLabels := strings.Split(host, ".")
		if len(hostLabels) != len(baseLabels)+1 {
			return false
		}
		for index, baseLabel := range baseLabels {
			if !strings.EqualFold(hostLabels[index+1], baseLabel) {
				return false
			}
		}
		return true
	}

	return strings.EqualFold(pattern, host)
}

// Bind creates the first binding of one account to one certificate subject
// pattern.
func (b *CertSubjectBinding) Bind(accountID, subject string, version int) (SubjectBinding, error) {
	if !validAccountID(accountID) || !validSubjectPattern(subject) || version <= 0 {
		return SubjectBinding{}, ErrInvalidRequest
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	b.ensureBindingsLocked()

	if existing, ok := b.bindings[accountID]; ok {
		if existing.State == BindingStateRevoked {
			return SubjectBinding{}, ErrBindingRevoked
		}
		return SubjectBinding{}, ErrBindingExists
	}

	now := b.currentTimeLocked()
	record := SubjectBinding{
		AccountID: accountID,
		Subject:   subject,
		Version:   version,
		State:     BindingStateBound,
		Renewals:  0,
		CreatedAt: now,
		UpdatedAt: now,
	}
	b.bindings[accountID] = record
	return record, nil
}

// Renew replaces the binding version, optionally changing the subject, and
// retires the previous version.
func (b *CertSubjectBinding) Renew(accountID string, fromVersion, toVersion int, newSubject string) (SubjectBinding, error) {
	if newSubject != "" && !validSubjectPattern(newSubject) {
		return SubjectBinding{}, ErrInvalidRequest
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	b.ensureBindingsLocked()

	record, ok := b.bindings[accountID]
	if !ok {
		return SubjectBinding{}, ErrBindingNotFound
	}
	if record.State == BindingStateRevoked {
		return SubjectBinding{}, ErrBindingRevoked
	}
	if fromVersion != record.Version {
		return SubjectBinding{}, ErrVersionConflict
	}
	if toVersion <= fromVersion {
		return SubjectBinding{}, ErrInvalidRequest
	}
	if b.cfg.MaxRenewalsPerBinding > 0 && record.Renewals >= b.cfg.MaxRenewalsPerBinding {
		return SubjectBinding{}, ErrRenewalBudget
	}

	record.Version = toVersion
	if newSubject != "" {
		record.Subject = newSubject
	}
	record.Renewals++
	record.UpdatedAt = b.currentTimeLocked()
	b.bindings[accountID] = record
	return record, nil
}

// Authorize checks the account, the current version and the host against the
// bound subject pattern.
func (b *CertSubjectBinding) Authorize(accountID string, version int, host string) error {
	if accountID == "" || version <= 0 || host == "" {
		return ErrInvalidRequest
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	record, ok := b.bindings[accountID]
	if !ok {
		b.rejected++
		return ErrBindingNotFound
	}
	if record.State == BindingStateRevoked {
		b.rejected++
		return ErrBindingRevoked
	}
	if version != record.Version {
		b.rejected++
		return ErrStaleVersion
	}
	if !subjectMatches(record.Subject, host) {
		b.rejected++
		return ErrSubjectMismatch
	}

	b.allowed++
	return nil
}

// Revoke retires the current binding version.
func (b *CertSubjectBinding) Revoke(accountID string, version int) error {
	if version <= 0 {
		return ErrInvalidRequest
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	record, ok := b.bindings[accountID]
	if !ok {
		return ErrBindingNotFound
	}
	if record.State == BindingStateRevoked {
		if version == record.Version {
			return nil
		}
		return ErrStaleVersion
	}
	if version != record.Version {
		return ErrStaleVersion
	}

	record.State = BindingStateRevoked
	record.RevokedAt = b.currentTimeLocked()
	b.bindings[accountID] = record
	return nil
}

// Lookup returns the binding of one account.
func (b *CertSubjectBinding) Lookup(accountID string) (SubjectBinding, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()

	record, ok := b.bindings[accountID]
	return record, ok
}

// SubjectMatches reports whether a host matches an exact or wildcard subject
// pattern.
func (b *CertSubjectBinding) SubjectMatches(pattern, host string) bool {
	return subjectMatches(pattern, host)
}

// Stats reports bindings, renewals and authorization outcomes.
func (b *CertSubjectBinding) Stats() BindingStats {
	b.mu.Lock()
	defer b.mu.Unlock()

	stats := BindingStats{
		Accounts: len(b.bindings),
		Allowed:  b.allowed,
		Rejected: b.rejected,
	}
	for _, record := range b.bindings {
		stats.Renewals += record.Renewals
		switch record.State {
		case BindingStateBound:
			stats.Active++
		case BindingStateRevoked:
			stats.Revoked++
		}
	}
	return stats
}

// Snapshot exports bindings, versions and counters.
func (b *CertSubjectBinding) Snapshot() ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	snapshot := certSnapshot{
		Format:   certSnapshotFormat,
		Version:  certSnapshotVersion,
		Config:   b.cfg,
		Allowed:  b.allowed,
		Rejected: b.rejected,
		Bindings: make(map[string]SubjectBinding, len(b.bindings)),
	}
	for accountID, record := range b.bindings {
		snapshot.Bindings[accountID] = record
	}

	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, fmt.Errorf("marshal binding snapshot: %w", err)
	}
	return data, nil
}

// Restore replaces the whole binding state from a snapshot.
func (b *CertSubjectBinding) Restore(data []byte) error {
	if len(bytes.TrimSpace(data)) == 0 {
		return fmt.Errorf("%w: empty snapshot", ErrBadSnapshot)
	}

	var snapshot certSnapshot
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&snapshot); err != nil {
		return fmt.Errorf("%w: decode snapshot: %v", ErrBadSnapshot, err)
	}

	var extra json.RawMessage
	if err := decoder.Decode(&extra); err != io.EOF {
		return fmt.Errorf("%w: trailing snapshot data", ErrBadSnapshot)
	}

	if snapshot.Format != certSnapshotFormat || snapshot.Version != certSnapshotVersion {
		return fmt.Errorf("%w: unrecognized snapshot", ErrBadSnapshot)
	}
	if snapshot.Allowed < 0 || snapshot.Rejected < 0 {
		return fmt.Errorf("%w: negative counters", ErrBadSnapshot)
	}

	records := make(map[string]SubjectBinding, len(snapshot.Bindings))
	for accountID, record := range snapshot.Bindings {
		if accountID == "" || record.AccountID != accountID {
			return fmt.Errorf("%w: inconsistent account key", ErrBadSnapshot)
		}
		if !validAccountID(record.AccountID) || !validSubjectPattern(record.Subject) {
			return fmt.Errorf("%w: invalid subject", ErrBadSnapshot)
		}
		if record.Version <= 0 || record.Renewals < 0 {
			return fmt.Errorf("%w: invalid version or renewal count", ErrBadSnapshot)
		}
		if record.State != BindingStateBound && record.State != BindingStateRevoked {
			return fmt.Errorf("%w: invalid binding state", ErrBadSnapshot)
		}
		records[accountID] = record
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	b.cfg = snapshot.Config
	b.allowed = snapshot.Allowed
	b.rejected = snapshot.Rejected
	b.bindings = records
	return nil
}
