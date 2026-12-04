package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

// Errors reported while building variant keys, compiling variants, pinning
// them, evicting them and restoring snapshots.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrVariantUnknown = errors.New("variant unknown")
	ErrVariantState   = errors.New("variant state does not allow the action")
	ErrNotInUse       = errors.New("variant is not pinned")
	ErrFrameOrder     = errors.New("frame order violated")
	ErrBadSnapshot    = errors.New("malformed variant cache snapshot")
)

// Variant status values.
const (
	VariantRequested = "requested"
	VariantCompiled  = "compiled"
	VariantEvicted   = "evicted"
)

// VariantCacheConfig bounds the number of compiled variants. A non-positive
// value means no bound.
type VariantCacheConfig struct {
	MaxVariants int
}

// VariantFields is the deterministic input of one material variant key.
type VariantFields struct {
	MaterialID string
	Quality    int
	Pass       string
	Keywords   []string
}

// VariantEntry is one cached material variant.
type VariantEntry struct {
	Key           string
	MaterialID    string
	Quality       int
	Pass          string
	Keywords      []string
	Status        string
	RequestFrame  int64
	CompileFrame  int64
	LastUsedFrame int64
	Pins          int
	CompileCount  int
}

// CacheStats reports the current variant cache occupancy.
type CacheStats struct {
	Variants  int
	Requested int
	Compiled  int
	Evicted   int
	Pinned    int
	Budget    int
}

// MaterialVariantCache owns variant entries, their compile state, pin counts
// and frame bookkeeping.
type MaterialVariantCache struct {
	cfg     VariantCacheConfig
	frame   int64
	mu      sync.Mutex
	entries map[string]*VariantEntry
}

// keyPayload is the canonical, unambiguous encoding of one variant key. JSON
// struct encoding keeps field boundaries impossible to confuse with content.
type keyPayload struct {
	MaterialID string   `json:"m"`
	Quality    int      `json:"q"`
	Pass       string   `json:"p"`
	Keywords   []string `json:"k"`
}

// snapshotPayload is the serialized form of the whole cache.
type snapshotPayload struct {
	Version int                `json:"v"`
	Frame   int64              `json:"frame"`
	Config  VariantCacheConfig `json:"config"`
	Entries []VariantEntry     `json:"entries"`
}

const snapshotVersion = 1

// NewMaterialVariantCache builds an empty cache with the given bound.
func NewMaterialVariantCache(cfg VariantCacheConfig) *MaterialVariantCache {
	return &MaterialVariantCache{cfg: cfg, entries: make(map[string]*VariantEntry)}
}

// Config returns the bounds the cache was built with.
func (c *MaterialVariantCache) Config() VariantCacheConfig {
	return c.cfg
}

// SetFrame moves the cache to a strictly newer frame.
func (c *MaterialVariantCache) SetFrame(frame int64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if frame <= c.frame {
		return ErrFrameOrder
	}
	c.frame = frame
	return nil
}

// Key builds the deterministic key of one material variant.
func (c *MaterialVariantCache) Key(fields VariantFields) (string, error) {
	normalized, err := normalizeFields(fields)
	if err != nil {
		return "", err
	}
	data, err := json.Marshal(keyPayload{
		MaterialID: normalized.MaterialID,
		Quality:    normalized.Quality,
		Pass:       normalized.Pass,
		Keywords:   normalized.Keywords,
	})
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func normalizeFields(fields VariantFields) (VariantFields, error) {
	material := strings.TrimSpace(fields.MaterialID)
	pass := strings.TrimSpace(fields.Pass)
	if material == "" || pass == "" {
		return VariantFields{}, ErrInvalidRequest
	}
	if fields.Quality < 0 || fields.Quality > 3 {
		return VariantFields{}, ErrInvalidRequest
	}
	seen := make(map[string]struct{}, len(fields.Keywords))
	keywords := make([]string, 0, len(fields.Keywords))
	for _, kw := range fields.Keywords {
		trimmed := strings.TrimSpace(kw)
		if trimmed == "" {
			return VariantFields{}, ErrInvalidRequest
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		keywords = append(keywords, trimmed)
	}
	sort.Strings(keywords)
	return VariantFields{
		MaterialID: material,
		Quality:    fields.Quality,
		Pass:       pass,
		Keywords:   keywords,
	}, nil
}

// decodeKeyFields recovers the variant fields from a key built by Key. Keys
// not produced by Key decode to zero fields but remain usable.
func decodeKeyFields(key string) VariantFields {
	var payload keyPayload
	if err := json.Unmarshal([]byte(key), &payload); err != nil {
		return VariantFields{}
	}
	return VariantFields{
		MaterialID: payload.MaterialID,
		Quality:    payload.Quality,
		Pass:       payload.Pass,
		Keywords:   payload.Keywords,
	}
}

func cloneEntry(entry *VariantEntry) VariantEntry {
	out := *entry
	if entry.Keywords != nil {
		out.Keywords = append([]string(nil), entry.Keywords...)
	}
	return out
}

// Request records that one variant key is needed.
func (c *MaterialVariantCache) Request(key string) (VariantEntry, error) {
	if key == "" {
		return VariantEntry{}, ErrInvalidRequest
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if entry, ok := c.entries[key]; ok {
		if entry.Status == VariantEvicted {
			entry.Status = VariantRequested
			entry.RequestFrame = c.frame
		}
		return cloneEntry(entry), nil
	}
	fields := decodeKeyFields(key)
	entry := &VariantEntry{
		Key:          key,
		MaterialID:   fields.MaterialID,
		Quality:      fields.Quality,
		Pass:         fields.Pass,
		Keywords:     fields.Keywords,
		Status:       VariantRequested,
		RequestFrame: c.frame,
	}
	c.entries[key] = entry
	return cloneEntry(entry), nil
}

// Compile marks one requested variant as compiled.
func (c *MaterialVariantCache) Compile(key string) (VariantEntry, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	if !ok {
		return VariantEntry{}, ErrVariantUnknown
	}
	if entry.Status != VariantRequested {
		return VariantEntry{}, ErrVariantState
	}
	entry.Status = VariantCompiled
	entry.CompileFrame = c.frame
	entry.CompileCount++
	return cloneEntry(entry), nil
}

// Acquire pins one compiled variant while it is in use.
func (c *MaterialVariantCache) Acquire(key string) (VariantEntry, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	if !ok {
		return VariantEntry{}, ErrVariantUnknown
	}
	if entry.Status != VariantCompiled {
		return VariantEntry{}, ErrVariantState
	}
	entry.Pins++
	entry.LastUsedFrame = c.frame
	return cloneEntry(entry), nil
}

// Release removes one pin from a compiled variant.
func (c *MaterialVariantCache) Release(key string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	if !ok {
		return ErrVariantUnknown
	}
	if entry.Pins <= 0 {
		return ErrNotInUse
	}
	entry.Pins--
	entry.LastUsedFrame = c.frame
	return nil
}

// Evict removes unpinned compiled variants until the bound holds and returns
// the evicted keys in eviction order.
func (c *MaterialVariantCache) Evict() ([]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	evicted := []string{}
	if c.cfg.MaxVariants <= 0 {
		return evicted, nil
	}
	compiled := 0
	occupied := 0
	candidates := make([]*VariantEntry, 0, len(c.entries))
	for _, entry := range c.entries {
		switch entry.Status {
		case VariantCompiled:
			compiled++
			occupied++
			if entry.Pins == 0 {
				candidates = append(candidates, entry)
			}
		case VariantEvicted:
			occupied++
		}
	}
	overage := occupied - c.cfg.MaxVariants
	if overage <= 0 {
		return evicted, nil
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].LastUsedFrame != candidates[j].LastUsedFrame {
			return candidates[i].LastUsedFrame < candidates[j].LastUsedFrame
		}
		return candidates[i].Key < candidates[j].Key
	})
	for _, entry := range candidates {
		if overage <= 0 {
			break
		}
		entry.Status = VariantEvicted
		compiled--
		overage--
		evicted = append(evicted, entry.Key)
	}
	return evicted, nil
}

// State returns one variant entry.
func (c *MaterialVariantCache) State(key string) (VariantEntry, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	if !ok {
		return VariantEntry{}, ErrVariantUnknown
	}
	return cloneEntry(entry), nil
}

// Stats reports variant counts by state, pin total and the bound.
func (c *MaterialVariantCache) Stats() CacheStats {
	c.mu.Lock()
	defer c.mu.Unlock()
	stats := CacheStats{Budget: c.cfg.MaxVariants}
	for _, entry := range c.entries {
		stats.Variants++
		stats.Pinned += entry.Pins
		switch entry.Status {
		case VariantRequested:
			stats.Requested++
		case VariantCompiled:
			stats.Compiled++
		case VariantEvicted:
			stats.Evicted++
		}
	}
	return stats
}

// Snapshot exports variant entries, states, pins and frame bookkeeping.
func (c *MaterialVariantCache) Snapshot() ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	payload := snapshotPayload{
		Version: snapshotVersion,
		Frame:   c.frame,
		Config:  c.cfg,
		Entries: make([]VariantEntry, 0, len(c.entries)),
	}
	for _, entry := range c.entries {
		payload.Entries = append(payload.Entries, cloneEntry(entry))
	}
	sort.Slice(payload.Entries, func(i, j int) bool {
		return payload.Entries[i].Key < payload.Entries[j].Key
	})
	return json.Marshal(payload)
}

// Restore replaces the whole cache state from a snapshot.
func (c *MaterialVariantCache) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	entries := make(map[string]*VariantEntry, len(payload.Entries))
	for i := range payload.Entries {
		entry := payload.Entries[i]
		if entry.Key == "" {
			return ErrBadSnapshot
		}
		switch entry.Status {
		case VariantRequested, VariantCompiled, VariantEvicted:
		default:
			return ErrBadSnapshot
		}
		if entry.Pins < 0 || entry.CompileCount < 0 {
			return ErrBadSnapshot
		}
		if _, dup := entries[entry.Key]; dup {
			return ErrBadSnapshot
		}
		copy := entry
		entries[entry.Key] = &copy
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.frame = payload.Frame
	c.cfg = payload.Config
	c.entries = entries
	return nil
}
