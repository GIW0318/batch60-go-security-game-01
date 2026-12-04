package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering, activating, revoking and verifying API
// key prefixes.
var (
	ErrInvalidRequest     = errors.New("invalid request")
	ErrPrefixTaken        = errors.New("api key prefix already registered")
	ErrKeyUnknown         = errors.New("api key prefix unknown")
	ErrKeyNotActive       = errors.New("api key not active")
	ErrKeyExpired         = errors.New("api key expired")
	ErrKeyRevoked         = errors.New("api key revoked")
	ErrCredentialMismatch = errors.New("credential mismatch")
	ErrKeyBudget          = errors.New("credential key budget exhausted")
	ErrBadSnapshot        = errors.New("malformed api key snapshot")
)

// ApiKeyState is the effective state of one registered prefix.
type ApiKeyState string

// Effective prefix states. Revocation takes precedence over expiry, and expiry
// takes precedence over activation.
const (
	ApiKeyIssued  ApiKeyState = "issued"
	ApiKeyActive  ApiKeyState = "active"
	ApiKeyExpired ApiKeyState = "expired"
	ApiKeyRevoked ApiKeyState = "revoked"
)

// ApiKeyPrefixConfig carries the bound on keys that one credential may hold in
// issued or active state. A non-positive value means no bound.
type ApiKeyPrefixConfig struct {
	MaxKeysPerCredential int
}

// ApiKeyRecord is one prefix registration as observed at a given clock value.
type ApiKeyRecord struct {
	Prefix       string
	CredentialID string
	State        ApiKeyState
	IssuedAt     time.Time
	ExpiresAt    time.Time
	ActivatedAt  time.Time
	RevokedAt    time.Time
}

// ApiKeyPrefixStats reports the current registry occupancy by effective state.
type ApiKeyPrefixStats struct {
	Prefixes    int
	Issued      int
	Active      int
	Expired     int
	Revoked     int
	Credentials int
}

// ApiKeyPrefixRegistry owns the prefix ledger and the lifecycle records of all
// keys ever issued through it.
type ApiKeyPrefixRegistry struct {
	cfg ApiKeyPrefixConfig
	now time.Time
	mu  sync.Mutex
}

// NewApiKeyPrefixRegistry builds an empty registry with the given bound.
func NewApiKeyPrefixRegistry(cfg ApiKeyPrefixConfig) *ApiKeyPrefixRegistry {
	return &ApiKeyPrefixRegistry{cfg: cfg}
}

// Config returns the limits the registry was built with.
func (r *ApiKeyPrefixRegistry) Config() ApiKeyPrefixConfig {
	return r.cfg
}

// SetNow moves the module clock used for issuance, activation and expiry.
func (r *ApiKeyPrefixRegistry) SetNow(now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.now = now
}

// Issue registers a new prefix for one credential. A prefix is reserved
// permanently once issued, and a credential may not exceed its issued or
// active key bound.
func (r *ApiKeyPrefixRegistry) Issue(prefix, credentialID string, ttl time.Duration) (ApiKeyRecord, error) {
	return ApiKeyRecord{}, errNotImplemented
}

// Activate moves an issued key to active. Repeating activation for the same
// credential is accepted.
func (r *ApiKeyPrefixRegistry) Activate(prefix, credentialID string) error {
	return errNotImplemented
}

// Revoke tombstones a prefix. Repeating revocation is accepted and keeps the
// first revocation time.
func (r *ApiKeyPrefixRegistry) Revoke(prefix string) error {
	return errNotImplemented
}

// Verify reports whether a prefix may be used by the credential right now.
func (r *ApiKeyPrefixRegistry) Verify(prefix, credentialID string) error {
	return errNotImplemented
}

// Lookup returns any registered prefix, including revoked and expired
// tombstones.
func (r *ApiKeyPrefixRegistry) Lookup(prefix string) (ApiKeyRecord, bool) {
	return ApiKeyRecord{}, false
}

// ByCredential returns every prefix ever issued to a credential, ordered by
// prefix.
func (r *ApiKeyPrefixRegistry) ByCredential(credentialID string) []ApiKeyRecord {
	return nil
}

// Stats reports the number of prefixes per effective state.
func (r *ApiKeyPrefixRegistry) Stats() ApiKeyPrefixStats {
	return ApiKeyPrefixStats{}
}

// Snapshot exports the bound, every prefix record and the revocation
// tombstones.
func (r *ApiKeyPrefixRegistry) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole registry state from a snapshot.
func (r *ApiKeyPrefixRegistry) Restore(data []byte) error {
	return errNotImplemented
}

// apiKeyEntry is the internal life record of a prefix.
type apiKeyEntry struct {
	prefix       string
	credentialID string
	issuedAt     time.Time
	expiresAt    time.Time
	activatedAt  time.Time
	revokedAt    time.Time
	activated    bool
	revoked      bool
}

// apiKeySnapshot is the serialized form of the registry.
type apiKeySnapshot struct {
	Version int                    `json:"version"`
	Config  ApiKeyPrefixConfig     `json:"config"`
	Records []apiKeySnapshotRecord `json:"records"`
}

// apiKeySnapshotRecord is one serialized prefix record.
type apiKeySnapshotRecord struct {
	Prefix       string    `json:"prefix"`
	CredentialID string    `json:"credentialID"`
	IssuedAt     time.Time `json:"issuedAt"`
	ExpiresAt    time.Time `json:"expiresAt"`
	ActivatedAt  time.Time `json:"activatedAt"`
	RevokedAt    time.Time `json:"revokedAt"`
	Activated    bool      `json:"activated"`
	Revoked      bool      `json:"revoked"`
}
