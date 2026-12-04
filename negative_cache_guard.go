package task

import (
	"encoding/json"
	"errors"
	"sort"
	"sync"
	"time"
)

// Errors reported while caching negative DNS results and guarding them against
// authority changes.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrInvalidKind    = errors.New("invalid negative kind")
	ErrInvalidTTL     = errors.New("invalid negative ttl")
	ErrEntryNotFound  = errors.New("negative cache entry not found")
	ErrCacheBudget    = errors.New("negative cache budget exhausted")
	ErrBadSnapshot    = errors.New("malformed negative cache snapshot")
)

// NegativeKind is the kind of a negative DNS result.
type NegativeKind string

// Negative result kinds.
const (
	NegativeNXDomain NegativeKind = "nxdomain"
	NegativeNoData   NegativeKind = "nodata"
)

// NegativeState is the effective state of one negative cache entry.
type NegativeState string

// Negative cache entry states.
const (
	NegativeCached    NegativeState = "cached"
	NegativeExpired   NegativeState = "expired"
	NegativeRefreshed NegativeState = "refreshed"
)

// NegativeCacheConfig carries the entry bound and the ttl ceiling. A
// non-positive bound means no entry limit and a non-positive ceiling means no
// ttl limit.
type NegativeCacheConfig struct {
	MaxEntries int
	MaxTTL     time.Duration
}

// NegativeEntry is one negative result as observed at a given clock value.
type NegativeEntry struct {
	Name        string
	QType       uint16
	Kind        NegativeKind
	Fingerprint string
	State       NegativeState
	StoredAt    time.Time
	ExpiresAt   time.Time
	Generation  uint64
}

// NegativeCacheStats reports the entry counts per effective state and the
// cumulative invalidation count.
type NegativeCacheStats struct {
	Entries     int
	Cached      int
	Expired     int
	Refreshed   int
	Invalidated int
}

// NegativeCacheGuard owns the negative cache entries, their ttl deadlines, the
// authority fingerprints and the invalidation counter.
type NegativeCacheGuard struct {
	cfg         NegativeCacheConfig
	now         time.Time
	mu          sync.Mutex
	entries     map[negativeKey]negativeEntry
	invalidated int
}

// NewNegativeCacheGuard builds an empty guard with the given bounds.
func NewNegativeCacheGuard(cfg NegativeCacheConfig) *NegativeCacheGuard {
	return &NegativeCacheGuard{
		cfg:     cfg,
		entries: make(map[negativeKey]negativeEntry),
	}
}

// Config returns the bounds the guard was built with.
func (g *NegativeCacheGuard) Config() NegativeCacheConfig {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.cfg
}

// SetNow moves the module clock used for ttl deadlines.
func (g *NegativeCacheGuard) SetNow(now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.now = now
}

// Store records one negative result for a name and query type.
func (g *NegativeCacheGuard) Store(name string, qtype uint16, kind NegativeKind, fingerprint string, ttl time.Duration) (NegativeEntry, error) {
	if name == "" || qtype == 0 || fingerprint == "" {
		return NegativeEntry{}, ErrInvalidRequest
	}
	if !validNegativeKind(kind) {
		return NegativeEntry{}, ErrInvalidKind
	}
	if ttl <= 0 {
		return NegativeEntry{}, ErrInvalidTTL
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureEntriesLocked()

	key := negativeKey{name: name, qtype: qtype}
	old, exists := g.entries[key]
	if !exists && g.cfg.MaxEntries > 0 && len(g.entries) >= g.cfg.MaxEntries {
		g.purgeExpiredLocked()
		if g.cfg.MaxEntries > 0 && len(g.entries) >= g.cfg.MaxEntries {
			return NegativeEntry{}, ErrCacheBudget
		}
	}

	entry := negativeEntry{
		kind:        kind,
		fingerprint: fingerprint,
		storedAt:    g.now,
		expiresAt:   g.now.Add(g.cappedTTL(ttl)),
	}
	if exists {
		entry.generation = old.generation + 1
	} else {
		entry.generation = 1
	}
	g.entries[key] = entry
	return g.entryView(key, entry), nil
}

// Lookup returns a negative entry only while its ttl is still valid.
func (g *NegativeCacheGuard) Lookup(name string, qtype uint16) (NegativeEntry, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	key := negativeKey{name: name, qtype: qtype}
	entry, ok := g.entries[key]
	if !ok || !g.now.Before(entry.expiresAt) {
		return NegativeEntry{}, false
	}
	return g.entryView(key, entry), true
}

// Inspect returns a negative entry in any state, including expired ones.
func (g *NegativeCacheGuard) Inspect(name string, qtype uint16) (NegativeEntry, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	key := negativeKey{name: name, qtype: qtype}
	entry, ok := g.entries[key]
	if !ok {
		return NegativeEntry{}, false
	}
	return g.entryView(key, entry), true
}

// Refresh renews an existing negative entry with a new ttl and fingerprint.
func (g *NegativeCacheGuard) Refresh(name string, qtype uint16, fingerprint string, ttl time.Duration) (NegativeEntry, error) {
	if name == "" || qtype == 0 || fingerprint == "" {
		return NegativeEntry{}, ErrInvalidRequest
	}
	if ttl <= 0 {
		return NegativeEntry{}, ErrInvalidTTL
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	key := negativeKey{name: name, qtype: qtype}
	old, ok := g.entries[key]
	if !ok {
		return NegativeEntry{}, ErrEntryNotFound
	}
	entry := old
	entry.fingerprint = fingerprint
	entry.storedAt = g.now
	entry.expiresAt = g.now.Add(g.cappedTTL(ttl))
	entry.generation = old.generation + 1
	entry.refreshed = true
	g.entries[key] = entry
	return g.entryView(key, entry), nil
}

// Observe records the authority fingerprint seen for a name and query type.
// A different fingerprint invalidates the cached negative result.
func (g *NegativeCacheGuard) Observe(name string, qtype uint16, fingerprint string) error {
	if name == "" || qtype == 0 || fingerprint == "" {
		return ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	key := negativeKey{name: name, qtype: qtype}
	entry, ok := g.entries[key]
	if !ok || entry.fingerprint == fingerprint {
		return nil
	}
	delete(g.entries, key)
	g.invalidated++
	return nil
}

// Invalidate removes one negative entry and counts the invalidation.
func (g *NegativeCacheGuard) Invalidate(name string, qtype uint16) error {
	if name == "" || qtype == 0 {
		return ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	key := negativeKey{name: name, qtype: qtype}
	if _, ok := g.entries[key]; !ok {
		return ErrEntryNotFound
	}
	delete(g.entries, key)
	g.invalidated++
	return nil
}

// Purge removes every expired entry and reports how many were removed.
func (g *NegativeCacheGuard) Purge() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.purgeExpiredLocked()
}

// Stats reports the entry counts per effective state.
func (g *NegativeCacheGuard) Stats() NegativeCacheStats {
	g.mu.Lock()
	defer g.mu.Unlock()

	stats := NegativeCacheStats{
		Entries:     len(g.entries),
		Invalidated: g.invalidated,
	}
	for _, entry := range g.entries {
		switch g.effectiveState(entry) {
		case NegativeCached:
			stats.Cached++
		case NegativeExpired:
			stats.Expired++
		case NegativeRefreshed:
			stats.Refreshed++
		}
	}
	return stats
}

// Snapshot exports the bounds, every entry and the invalidation counter.
func (g *NegativeCacheGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	keys := make([]negativeKey, 0, len(g.entries))
	for key := range g.entries {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].name == keys[j].name {
			return keys[i].qtype < keys[j].qtype
		}
		return keys[i].name < keys[j].name
	})

	snapshot := negativeSnapshot{
		Version:     negativeSnapshotVersion,
		Config:      g.cfg,
		Invalidated: g.invalidated,
		Entries:     make([]negativeSnapshotEntry, 0, len(keys)),
	}
	for _, key := range keys {
		entry := g.entries[key]
		snapshot.Entries = append(snapshot.Entries, negativeSnapshotEntry{
			Name:        key.name,
			QType:       key.qtype,
			Kind:        entry.kind,
			Fingerprint: entry.fingerprint,
			StoredAt:    entry.storedAt,
			ExpiresAt:   entry.expiresAt,
			Generation:  entry.generation,
			Refreshed:   entry.refreshed,
		})
	}
	return json.Marshal(snapshot)
}

// Restore replaces the whole guard state from a snapshot.
func (g *NegativeCacheGuard) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snapshot negativeSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Version != negativeSnapshotVersion || snapshot.Invalidated < 0 {
		return ErrBadSnapshot
	}
	if snapshot.Config.MaxEntries > 0 && len(snapshot.Entries) > snapshot.Config.MaxEntries {
		return ErrBadSnapshot
	}

	entries := make(map[negativeKey]negativeEntry, len(snapshot.Entries))
	for _, snapshotEntry := range snapshot.Entries {
		if snapshotEntry.Name == "" || snapshotEntry.QType == 0 || snapshotEntry.Fingerprint == "" {
			return ErrBadSnapshot
		}
		if !validNegativeKind(snapshotEntry.Kind) || snapshotEntry.Generation == 0 {
			return ErrBadSnapshot
		}
		if snapshotEntry.Refreshed && snapshotEntry.Generation < 2 {
			return ErrBadSnapshot
		}
		if !snapshotEntry.ExpiresAt.After(snapshotEntry.StoredAt) {
			return ErrBadSnapshot
		}
		if snapshot.Config.MaxTTL > 0 && snapshotEntry.ExpiresAt.After(snapshotEntry.StoredAt.Add(snapshot.Config.MaxTTL)) {
			return ErrBadSnapshot
		}

		key := negativeKey{name: snapshotEntry.Name, qtype: snapshotEntry.QType}
		if _, exists := entries[key]; exists {
			return ErrBadSnapshot
		}
		entries[key] = negativeEntry{
			kind:        snapshotEntry.Kind,
			fingerprint: snapshotEntry.Fingerprint,
			storedAt:    snapshotEntry.StoredAt,
			expiresAt:   snapshotEntry.ExpiresAt,
			generation:  snapshotEntry.Generation,
			refreshed:   snapshotEntry.Refreshed,
		}
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.cfg = snapshot.Config
	g.entries = entries
	g.invalidated = snapshot.Invalidated
	return nil
}

const negativeSnapshotVersion = 1

func validNegativeKind(kind NegativeKind) bool {
	return kind == NegativeNXDomain || kind == NegativeNoData
}

func (g *NegativeCacheGuard) ensureEntriesLocked() {
	if g.entries == nil {
		g.entries = make(map[negativeKey]negativeEntry)
	}
}

func (g *NegativeCacheGuard) cappedTTL(ttl time.Duration) time.Duration {
	if g.cfg.MaxTTL > 0 && ttl > g.cfg.MaxTTL {
		return g.cfg.MaxTTL
	}
	return ttl
}

func (g *NegativeCacheGuard) effectiveState(entry negativeEntry) NegativeState {
	if !g.now.Before(entry.expiresAt) {
		return NegativeExpired
	}
	if entry.refreshed {
		return NegativeRefreshed
	}
	return NegativeCached
}

func (g *NegativeCacheGuard) entryView(key negativeKey, entry negativeEntry) NegativeEntry {
	return NegativeEntry{
		Name:        key.name,
		QType:       key.qtype,
		Kind:        entry.kind,
		Fingerprint: entry.fingerprint,
		State:       g.effectiveState(entry),
		StoredAt:    entry.storedAt,
		ExpiresAt:   entry.expiresAt,
		Generation:  entry.generation,
	}
}

func (g *NegativeCacheGuard) purgeExpiredLocked() int {
	removed := 0
	for key, entry := range g.entries {
		if !g.now.Before(entry.expiresAt) {
			delete(g.entries, key)
			removed++
		}
	}
	return removed
}

// negativeKey identifies one cached negative result.
type negativeKey struct {
	name  string
	qtype uint16
}

// negativeEntry is the internal record of a negative result.
type negativeEntry struct {
	kind        NegativeKind
	fingerprint string
	storedAt    time.Time
	expiresAt   time.Time
	generation  uint64
	refreshed   bool
}

// negativeSnapshot is the serialized form of the guard.
type negativeSnapshot struct {
	Version     int                     `json:"version"`
	Config      NegativeCacheConfig     `json:"config"`
	Invalidated int                     `json:"invalidated"`
	Entries     []negativeSnapshotEntry `json:"entries"`
}

// negativeSnapshotEntry is one serialized negative entry.
type negativeSnapshotEntry struct {
	Name        string       `json:"name"`
	QType       uint16       `json:"qtype"`
	Kind        NegativeKind `json:"kind"`
	Fingerprint string       `json:"fingerprint"`
	StoredAt    time.Time    `json:"storedAt"`
	ExpiresAt   time.Time    `json:"expiresAt"`
	Generation  uint64       `json:"generation"`
	Refreshed   bool         `json:"refreshed"`
}
