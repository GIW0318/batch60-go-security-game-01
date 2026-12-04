package task

import (
	"encoding/json"
	"errors"
	"sort"
	"sync"
	"time"
)

const apiKeySnapshotVersion = 1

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
	cfg     ApiKeyPrefixConfig
	now     time.Time
	mu      sync.Mutex
	entries map[string]*apiKeyEntry
}

// NewApiKeyPrefixRegistry builds an empty registry with the given bound.
func NewApiKeyPrefixRegistry(cfg ApiKeyPrefixConfig) *ApiKeyPrefixRegistry {
	return &ApiKeyPrefixRegistry{
		cfg:     cfg,
		entries: make(map[string]*apiKeyEntry),
	}
}

// Config returns the limits the registry was built with.
func (r *ApiKeyPrefixRegistry) Config() ApiKeyPrefixConfig {
	r.mu.Lock()
	defer r.mu.Unlock()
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
	if prefix == "" || credentialID == "" || ttl <= 0 {
		return ApiKeyRecord{}, ErrInvalidRequest
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if r.entries == nil {
		r.entries = make(map[string]*apiKeyEntry)
	}
	if _, exists := r.entries[prefix]; exists {
		return ApiKeyRecord{}, ErrPrefixTaken
	}
	if r.cfg.MaxKeysPerCredential > 0 {
		live := 0
		for _, entry := range r.entries {
			if entry.credentialID != credentialID {
				continue
			}
			switch r.stateLocked(entry) {
			case ApiKeyIssued, ApiKeyActive:
				live++
			}
		}
		if live >= r.cfg.MaxKeysPerCredential {
			return ApiKeyRecord{}, ErrKeyBudget
		}
	}

	entry := &apiKeyEntry{
		prefix:       prefix,
		credentialID: credentialID,
		issuedAt:     r.now,
		expiresAt:    r.now.Add(ttl),
	}
	r.entries[prefix] = entry
	return r.recordLocked(entry), nil
}

// Activate moves an issued key to active. Repeating activation for the same
// credential is accepted.
func (r *ApiKeyPrefixRegistry) Activate(prefix, credentialID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	entry, ok := r.entries[prefix]
	if !ok {
		return ErrKeyUnknown
	}
	if entry.credentialID != credentialID {
		return ErrCredentialMismatch
	}
	if entry.revoked {
		return ErrKeyRevoked
	}
	if r.expiredLocked(entry) {
		return ErrKeyExpired
	}
	if entry.activated {
		return nil
	}
	entry.activated = true
	entry.activatedAt = r.now
	return nil
}

// Revoke tombstones a prefix. Repeating revocation is accepted and keeps the
// first revocation time.
func (r *ApiKeyPrefixRegistry) Revoke(prefix string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	entry, ok := r.entries[prefix]
	if !ok {
		return ErrKeyUnknown
	}
	if entry.revoked {
		return nil
	}
	entry.revoked = true
	entry.revokedAt = r.now
	return nil
}

// Verify reports whether a prefix may be used by the credential right now.
func (r *ApiKeyPrefixRegistry) Verify(prefix, credentialID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	entry, ok := r.entries[prefix]
	if !ok {
		return ErrKeyUnknown
	}
	if entry.credentialID != credentialID {
		return ErrCredentialMismatch
	}
	if entry.revoked {
		return ErrKeyRevoked
	}
	if r.expiredLocked(entry) {
		return ErrKeyExpired
	}
	if !entry.activated {
		return ErrKeyNotActive
	}
	return nil
}

// Lookup returns any registered prefix, including revoked and expired
// tombstones.
func (r *ApiKeyPrefixRegistry) Lookup(prefix string) (ApiKeyRecord, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	entry, ok := r.entries[prefix]
	if !ok {
		return ApiKeyRecord{}, false
	}
	return r.recordLocked(entry), true
}

// ByCredential returns every prefix ever issued to a credential, ordered by
// prefix.
func (r *ApiKeyPrefixRegistry) ByCredential(credentialID string) []ApiKeyRecord {
	r.mu.Lock()
	defer r.mu.Unlock()

	records := make([]ApiKeyRecord, 0)
	for _, entry := range r.entries {
		if entry.credentialID == credentialID {
			records = append(records, r.recordLocked(entry))
		}
	}
	sort.Slice(records, func(i, j int) bool {
		return records[i].Prefix < records[j].Prefix
	})
	return records
}

// Stats reports the number of prefixes per effective state.
func (r *ApiKeyPrefixRegistry) Stats() ApiKeyPrefixStats {
	r.mu.Lock()
	defer r.mu.Unlock()

	stats := ApiKeyPrefixStats{Prefixes: len(r.entries)}
	credentials := make(map[string]struct{})
	for _, entry := range r.entries {
		credentials[entry.credentialID] = struct{}{}
		switch r.stateLocked(entry) {
		case ApiKeyIssued:
			stats.Issued++
		case ApiKeyActive:
			stats.Active++
		case ApiKeyExpired:
			stats.Expired++
		case ApiKeyRevoked:
			stats.Revoked++
		}
	}
	stats.Credentials = len(credentials)
	return stats
}

// Snapshot exports the bound, every prefix record and the revocation
// tombstones.
func (r *ApiKeyPrefixRegistry) Snapshot() ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	records := make([]apiKeySnapshotRecord, 0, len(r.entries))
	for _, entry := range r.entries {
		records = append(records, apiKeySnapshotRecord{
			Prefix:       entry.prefix,
			CredentialID: entry.credentialID,
			IssuedAt:     entry.issuedAt,
			ExpiresAt:    entry.expiresAt,
			ActivatedAt:  entry.activatedAt,
			RevokedAt:    entry.revokedAt,
			Activated:    entry.activated,
			Revoked:      entry.revoked,
		})
	}
	sort.Slice(records, func(i, j int) bool {
		return records[i].Prefix < records[j].Prefix
	})
	return json.Marshal(apiKeySnapshot{
		Version: apiKeySnapshotVersion,
		Config:  r.cfg,
		Records: records,
	})
}

// Restore replaces the whole registry state from a snapshot.
func (r *ApiKeyPrefixRegistry) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	var snapshot apiKeySnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Version != apiKeySnapshotVersion {
		return ErrBadSnapshot
	}

	entries := make(map[string]*apiKeyEntry, len(snapshot.Records))
	for _, record := range snapshot.Records {
		if record.Prefix == "" || record.CredentialID == "" || record.ExpiresAt.IsZero() {
			return ErrBadSnapshot
		}
		if record.Activated && record.ActivatedAt.IsZero() {
			return ErrBadSnapshot
		}
		if !record.Activated && !record.ActivatedAt.IsZero() {
			return ErrBadSnapshot
		}
		if record.Revoked && record.RevokedAt.IsZero() {
			return ErrBadSnapshot
		}
		if !record.Revoked && !record.RevokedAt.IsZero() {
			return ErrBadSnapshot
		}
		if _, exists := entries[record.Prefix]; exists {
			return ErrBadSnapshot
		}
		entries[record.Prefix] = &apiKeyEntry{
			prefix:       record.Prefix,
			credentialID: record.CredentialID,
			issuedAt:     record.IssuedAt,
			expiresAt:    record.ExpiresAt,
			activatedAt:  record.ActivatedAt,
			revokedAt:    record.RevokedAt,
			activated:    record.Activated,
			revoked:      record.Revoked,
		}
	}

	r.cfg = snapshot.Config
	r.entries = entries
	return nil
}

func (r *ApiKeyPrefixRegistry) expiredLocked(entry *apiKeyEntry) bool {
	return !entry.expiresAt.IsZero() && !r.now.Before(entry.expiresAt)
}

func (r *ApiKeyPrefixRegistry) stateLocked(entry *apiKeyEntry) ApiKeyState {
	if entry.revoked {
		return ApiKeyRevoked
	}
	if r.expiredLocked(entry) {
		return ApiKeyExpired
	}
	if entry.activated {
		return ApiKeyActive
	}
	return ApiKeyIssued
}

func (r *ApiKeyPrefixRegistry) recordLocked(entry *apiKeyEntry) ApiKeyRecord {
	return ApiKeyRecord{
		Prefix:       entry.prefix,
		CredentialID: entry.credentialID,
		State:        r.stateLocked(entry),
		IssuedAt:     entry.issuedAt,
		ExpiresAt:    entry.expiresAt,
		ActivatedAt:  entry.activatedAt,
		RevokedAt:    entry.revokedAt,
	}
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
