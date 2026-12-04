package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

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

// CertSubjectBinding owns account bindings, their certificate subject
// patterns and the current version that is allowed to write.
type CertSubjectBinding struct {
	cfg BindingConfig
	now time.Time
	mu  sync.Mutex
}

// NewCertSubjectBinding builds an empty binding store with the given bound.
func NewCertSubjectBinding(cfg BindingConfig) *CertSubjectBinding {
	return &CertSubjectBinding{cfg: cfg}
}

// Config returns the limits the store was built with.
func (b *CertSubjectBinding) Config() BindingConfig {
	return b.cfg
}

// SetNow moves the module clock used for binding timestamps.
func (b *CertSubjectBinding) SetNow(now time.Time) {
	b.now = now
}

// Bind creates the first binding of one account to one certificate subject
// pattern.
func (b *CertSubjectBinding) Bind(accountID, subject string, version int) (SubjectBinding, error) {
	return SubjectBinding{}, errNotImplemented
}

// Renew replaces the binding version, optionally changing the subject, and
// retires the previous version.
func (b *CertSubjectBinding) Renew(accountID string, fromVersion, toVersion int, newSubject string) (SubjectBinding, error) {
	return SubjectBinding{}, errNotImplemented
}

// Authorize checks the account, the current version and the host against the
// bound subject pattern.
func (b *CertSubjectBinding) Authorize(accountID string, version int, host string) error {
	return errNotImplemented
}

// Revoke retires the current binding version.
func (b *CertSubjectBinding) Revoke(accountID string, version int) error {
	return errNotImplemented
}

// Lookup returns the binding of one account.
func (b *CertSubjectBinding) Lookup(accountID string) (SubjectBinding, bool) {
	return SubjectBinding{}, false
}

// SubjectMatches reports whether a host matches an exact or wildcard subject
// pattern.
func (b *CertSubjectBinding) SubjectMatches(pattern, host string) bool {
	return false
}

// Stats reports bindings, renewals and authorization outcomes.
func (b *CertSubjectBinding) Stats() BindingStats {
	return BindingStats{}
}

// Snapshot exports bindings, versions and counters.
func (b *CertSubjectBinding) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole binding state from a snapshot.
func (b *CertSubjectBinding) Restore(data []byte) error {
	return errNotImplemented
}
