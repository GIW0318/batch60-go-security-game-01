package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

// Errors reported while registering credentials, moving their backup flags
// and recording assertions.
var (
	ErrInvalidRequest     = errors.New("invalid request")
	ErrCredentialExists   = errors.New("credential already exists")
	ErrCredentialNotFound = errors.New("credential not found")
	ErrCredentialRevoked  = errors.New("credential revoked")
	ErrCredentialBudget   = errors.New("credential budget exhausted")
	ErrNotBackupEligible  = errors.New("credential is not backup eligible")
	ErrFlagRegression     = errors.New("backup flag regression")
	ErrDeviceMismatch     = errors.New("device mismatch")
	ErrCounterRegression  = errors.New("signature counter regression")
	ErrVersionConflict    = errors.New("version conflict")
	ErrBadSnapshot        = errors.New("malformed backup snapshot")
)

const (
	statusPending = "pending"
	statusActive  = "active"
	statusRevoked = "revoked"
)

// BackupGuardConfig bounds the number of credentials kept by one guard. A
// non-positive value means no bound.
type BackupGuardConfig struct {
	MaxCredentials int
}

// CredentialRecord is one registered credential together with its backup
// eligibility, backup state and signature counter.
type CredentialRecord struct {
	CredentialID   string
	UserID         string
	DeviceID       string
	Status         string
	BackupEligible bool
	BackupState    bool
	SignCount      uint32
	Version        int
	UpdatedAt      time.Time
}

// BackupStats reports the current credential occupancy.
type BackupStats struct {
	Total    int
	Pending  int
	Active   int
	Revoked  int
	Eligible int
	Synced   int
}

// BackupStateGuard owns credential records, their backup flags and their
// monotonic signature counters.
type BackupStateGuard struct {
	cfg     BackupGuardConfig
	now     time.Time
	mu      sync.Mutex
	records map[string]CredentialRecord
}

// NewBackupStateGuard builds an empty guard with the given bound.
func NewBackupStateGuard(cfg BackupGuardConfig) *BackupStateGuard {
	return &BackupStateGuard{cfg: cfg, records: make(map[string]CredentialRecord)}
}

// Config returns the limits the guard was built with.
func (g *BackupStateGuard) Config() BackupGuardConfig {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.cfg
}

// SetNow moves the module clock used for record timestamps.
func (g *BackupStateGuard) SetNow(now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.now = now
}

// Register creates one pending credential record.
func (g *BackupStateGuard) Register(credentialID, userID string) (CredentialRecord, error) {
	if strings.TrimSpace(credentialID) == "" || strings.TrimSpace(userID) == "" {
		return CredentialRecord{}, ErrInvalidRequest
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.records[credentialID]; ok {
		return CredentialRecord{}, ErrCredentialExists
	}
	if g.cfg.MaxCredentials > 0 && len(g.records) >= g.cfg.MaxCredentials {
		return CredentialRecord{}, ErrCredentialBudget
	}
	rec := CredentialRecord{
		CredentialID:   credentialID,
		UserID:         userID,
		Status:         statusPending,
		BackupEligible: false,
		BackupState:    false,
		SignCount:      0,
		Version:        1,
		UpdatedAt:      g.now,
	}
	g.records[credentialID] = rec
	return rec, nil
}

// Activate moves a pending credential to active. Activating an active
// credential is accepted without change.
func (g *BackupStateGuard) Activate(credentialID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	rec, ok := g.records[credentialID]
	if !ok {
		return ErrCredentialNotFound
	}
	switch rec.Status {
	case statusRevoked:
		return ErrCredentialRevoked
	case statusActive:
		return nil
	default:
		rec.Status = statusActive
		rec.Version++
		rec.UpdatedAt = g.now
		g.records[credentialID] = rec
		return nil
	}
}

// MarkEligible sets the backup eligibility flag of an active credential.
func (g *BackupStateGuard) MarkEligible(credentialID string, version int, eligible bool) (CredentialRecord, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	rec, ok := g.records[credentialID]
	if !ok {
		return CredentialRecord{}, ErrCredentialNotFound
	}
	if rec.Status == statusRevoked {
		return CredentialRecord{}, ErrCredentialRevoked
	}
	if rec.Version != version {
		return CredentialRecord{}, ErrVersionConflict
	}
	if rec.Status != statusActive {
		return CredentialRecord{}, ErrInvalidRequest
	}
	if !eligible {
		if rec.BackupEligible {
			return CredentialRecord{}, ErrFlagRegression
		}
		return rec, nil
	}
	if rec.BackupEligible {
		return rec, nil
	}
	rec.BackupEligible = true
	rec.Version++
	rec.UpdatedAt = g.now
	g.records[credentialID] = rec
	return rec, nil
}

// MarkSynced sets the backup state flag of an active, backup eligible
// credential.
func (g *BackupStateGuard) MarkSynced(credentialID string, version int, synchronized bool) (CredentialRecord, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	rec, ok := g.records[credentialID]
	if !ok {
		return CredentialRecord{}, ErrCredentialNotFound
	}
	if rec.Status == statusRevoked {
		return CredentialRecord{}, ErrCredentialRevoked
	}
	if rec.Version != version {
		return CredentialRecord{}, ErrVersionConflict
	}
	if !rec.BackupEligible {
		return CredentialRecord{}, ErrNotBackupEligible
	}
	if !synchronized {
		if rec.BackupState {
			return CredentialRecord{}, ErrFlagRegression
		}
		return rec, nil
	}
	if rec.BackupState {
		return rec, nil
	}
	rec.BackupState = true
	rec.Version++
	rec.UpdatedAt = g.now
	g.records[credentialID] = rec
	return rec, nil
}

// RecordAssertion checks one assertion counter and binds the presenting
// device to the credential.
func (g *BackupStateGuard) RecordAssertion(credentialID, deviceID string, version int, counter uint32) (CredentialRecord, error) {
	if strings.TrimSpace(deviceID) == "" {
		return CredentialRecord{}, ErrInvalidRequest
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	rec, ok := g.records[credentialID]
	if !ok {
		return CredentialRecord{}, ErrCredentialNotFound
	}
	if rec.Status == statusRevoked {
		return CredentialRecord{}, ErrCredentialRevoked
	}
	if rec.Version != version {
		return CredentialRecord{}, ErrVersionConflict
	}
	if rec.Status != statusActive {
		return CredentialRecord{}, ErrInvalidRequest
	}
	firstAssertion := rec.DeviceID == ""
	if !firstAssertion && rec.DeviceID != deviceID && !rec.BackupState {
		return CredentialRecord{}, ErrDeviceMismatch
	}
	if !firstAssertion && counter <= rec.SignCount {
		return CredentialRecord{}, ErrCounterRegression
	}
	if firstAssertion {
		rec.DeviceID = deviceID
	} else if rec.BackupState && rec.DeviceID != deviceID {
		rec.DeviceID = deviceID
	}
	rec.SignCount = counter
	rec.Version++
	rec.UpdatedAt = g.now
	g.records[credentialID] = rec
	return rec, nil
}

// Revoke permanently revokes a credential. Revoking twice is accepted.
func (g *BackupStateGuard) Revoke(credentialID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	rec, ok := g.records[credentialID]
	if !ok {
		return ErrCredentialNotFound
	}
	if rec.Status == statusRevoked {
		return nil
	}
	rec.Status = statusRevoked
	rec.Version++
	rec.UpdatedAt = g.now
	g.records[credentialID] = rec
	return nil
}

// Get returns one credential record.
func (g *BackupStateGuard) Get(credentialID string) (CredentialRecord, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	rec, ok := g.records[credentialID]
	if !ok {
		return CredentialRecord{}, false
	}
	return rec, true
}

// List returns every credential of one user ordered by credential identifier.
func (g *BackupStateGuard) List(userID string) []CredentialRecord {
	g.mu.Lock()
	defer g.mu.Unlock()
	ids := make([]string, 0)
	for id, rec := range g.records {
		if rec.UserID == userID {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	out := make([]CredentialRecord, 0, len(ids))
	for _, id := range ids {
		out = append(out, g.records[id])
	}
	return out
}

// Stats reports credential counts by status and backup flags.
func (g *BackupStateGuard) Stats() BackupStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	stats := BackupStats{Total: len(g.records)}
	for _, rec := range g.records {
		switch rec.Status {
		case statusPending:
			stats.Pending++
		case statusActive:
			stats.Active++
		case statusRevoked:
			stats.Revoked++
		}
		if rec.BackupEligible {
			stats.Eligible++
		}
		if rec.BackupState {
			stats.Synced++
		}
	}
	return stats
}

type snapshotPayload struct {
	Format  string             `json:"format"`
	Config  BackupGuardConfig  `json:"config"`
	Records []CredentialRecord `json:"records"`
}

// Snapshot exports every credential record.
func (g *BackupStateGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	ids := make([]string, 0, len(g.records))
	for id := range g.records {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	records := make([]CredentialRecord, 0, len(ids))
	for _, id := range ids {
		records = append(records, g.records[id])
	}
	payload := snapshotPayload{
		Format:  "backup-state-guard/v1",
		Config:  g.cfg,
		Records: records,
	}
	return json.Marshal(payload)
}

// Restore replaces the whole guard state from a snapshot.
func (g *BackupStateGuard) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Format != "backup-state-guard/v1" {
		return ErrBadSnapshot
	}
	restored := make(map[string]CredentialRecord, len(payload.Records))
	for _, rec := range payload.Records {
		if strings.TrimSpace(rec.CredentialID) == "" ||
			strings.TrimSpace(rec.UserID) == "" ||
			rec.Version < 1 ||
			(rec.Status != statusPending && rec.Status != statusActive && rec.Status != statusRevoked) ||
			(rec.BackupState && !rec.BackupEligible) {
			return ErrBadSnapshot
		}
		if _, dup := restored[rec.CredentialID]; dup {
			return ErrBadSnapshot
		}
		restored[rec.CredentialID] = rec
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.cfg = payload.Config
	g.records = restored
	return nil
}
