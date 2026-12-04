package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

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
	cfg BackupGuardConfig
	now time.Time
	mu  sync.Mutex
}

// NewBackupStateGuard builds an empty guard with the given bound.
func NewBackupStateGuard(cfg BackupGuardConfig) *BackupStateGuard {
	return &BackupStateGuard{cfg: cfg}
}

// Config returns the limits the guard was built with.
func (g *BackupStateGuard) Config() BackupGuardConfig {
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
	return CredentialRecord{}, errNotImplemented
}

// Activate moves a pending credential to active. Activating an active
// credential is accepted without change.
func (g *BackupStateGuard) Activate(credentialID string) error {
	return errNotImplemented
}

// MarkEligible sets the backup eligibility flag of an active credential.
func (g *BackupStateGuard) MarkEligible(credentialID string, version int, eligible bool) (CredentialRecord, error) {
	return CredentialRecord{}, errNotImplemented
}

// MarkSynced sets the backup state flag of an active, backup eligible
// credential.
func (g *BackupStateGuard) MarkSynced(credentialID string, version int, synchronized bool) (CredentialRecord, error) {
	return CredentialRecord{}, errNotImplemented
}

// RecordAssertion checks one assertion counter and binds the presenting
// device to the credential.
func (g *BackupStateGuard) RecordAssertion(credentialID, deviceID string, version int, counter uint32) (CredentialRecord, error) {
	return CredentialRecord{}, errNotImplemented
}

// Revoke permanently revokes a credential. Revoking twice is accepted.
func (g *BackupStateGuard) Revoke(credentialID string) error {
	return errNotImplemented
}

// Get returns one credential record.
func (g *BackupStateGuard) Get(credentialID string) (CredentialRecord, bool) {
	return CredentialRecord{}, false
}

// List returns every credential of one user ordered by credential identifier.
func (g *BackupStateGuard) List(userID string) []CredentialRecord {
	return nil
}

// Stats reports credential counts by status and backup flags.
func (g *BackupStateGuard) Stats() BackupStats {
	return BackupStats{}
}

// Snapshot exports every credential record.
func (g *BackupStateGuard) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole guard state from a snapshot.
func (g *BackupStateGuard) Restore(data []byte) error {
	return errNotImplemented
}
