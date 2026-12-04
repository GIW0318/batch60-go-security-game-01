package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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
	cfg   VariantCacheConfig
	frame int64
	mu    sync.Mutex
}

// NewMaterialVariantCache builds an empty cache with the given bound.
func NewMaterialVariantCache(cfg VariantCacheConfig) *MaterialVariantCache {
	return &MaterialVariantCache{cfg: cfg}
}

// Config returns the bounds the cache was built with.
func (c *MaterialVariantCache) Config() VariantCacheConfig {
	return c.cfg
}

// SetFrame moves the cache to a strictly newer frame.
func (c *MaterialVariantCache) SetFrame(frame int64) error {
	return errNotImplemented
}

// Key builds the deterministic key of one material variant.
func (c *MaterialVariantCache) Key(fields VariantFields) (string, error) {
	return "", errNotImplemented
}

// Request records that one variant key is needed.
func (c *MaterialVariantCache) Request(key string) (VariantEntry, error) {
	return VariantEntry{}, errNotImplemented
}

// Compile marks one requested variant as compiled.
func (c *MaterialVariantCache) Compile(key string) (VariantEntry, error) {
	return VariantEntry{}, errNotImplemented
}

// Acquire pins one compiled variant while it is in use.
func (c *MaterialVariantCache) Acquire(key string) (VariantEntry, error) {
	return VariantEntry{}, errNotImplemented
}

// Release removes one pin from a compiled variant.
func (c *MaterialVariantCache) Release(key string) error {
	return errNotImplemented
}

// Evict removes unpinned compiled variants until the bound holds and returns
// the evicted keys in eviction order.
func (c *MaterialVariantCache) Evict() ([]string, error) {
	return nil, errNotImplemented
}

// State returns one variant entry.
func (c *MaterialVariantCache) State(key string) (VariantEntry, error) {
	return VariantEntry{}, errNotImplemented
}

// Stats reports variant counts by state, pin total and the bound.
func (c *MaterialVariantCache) Stats() CacheStats {
	return CacheStats{}
}

// Snapshot exports variant entries, states, pins and frame bookkeeping.
func (c *MaterialVariantCache) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole cache state from a snapshot.
func (c *MaterialVariantCache) Restore(data []byte) error {
	return errNotImplemented
}
