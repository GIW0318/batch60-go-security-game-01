package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while building particle batches, submitting particles,
// sorting them and restoring snapshots.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrBatchExists     = errors.New("batch already exists")
	ErrBatchUnknown    = errors.New("batch unknown")
	ErrParticleExists  = errors.New("particle already exists")
	ErrParticleUnknown = errors.New("particle unknown")
	ErrEmptyBatch      = errors.New("batch is empty")
	ErrBatchState      = errors.New("batch state does not allow the action")
	ErrFrameOrder      = errors.New("frame order violated")
	ErrLimitExceeded   = errors.New("batch limit exceeded")
	ErrBadSnapshot     = errors.New("malformed particle snapshot")
)

// Batch status values.
const (
	BatchUnsorted = "unsorted"
	BatchSorted   = "sorted"
	BatchDrawn    = "drawn"
)

// SortConfig bounds the number of batches and the particles of one batch.
// Non-positive values mean no bound.
type SortConfig struct {
	MaxBatches           int
	MaxParticlesPerBatch int
}

// Particle is one submitted particle with its depth and submission sequence.
type Particle struct {
	ParticleID string
	Depth      int64
	Sequence   int
}

// BatchState is the externally visible state of one particle batch.
type BatchState struct {
	BatchID     string
	Status      string
	Particles   int
	SortedFrame int64
	DrawnFrame  int64
}

// SortStats reports the current arbiter occupancy.
type SortStats struct {
	Batches   int
	Particles int
	Unsorted  int
	Sorted    int
	Drawn     int
}

// ParticleSortArbiter owns particle batches, their particle lists, sort
// results and frame bookkeeping.
type ParticleSortArbiter struct {
	cfg   SortConfig
	frame int64
	mu    sync.Mutex
}

// NewParticleSortArbiter builds an empty arbiter with the given bounds.
func NewParticleSortArbiter(cfg SortConfig) *ParticleSortArbiter {
	return &ParticleSortArbiter{cfg: cfg}
}

// Config returns the bounds the arbiter was built with.
func (a *ParticleSortArbiter) Config() SortConfig {
	return a.cfg
}

// SetFrame moves the arbiter to a strictly newer frame.
func (a *ParticleSortArbiter) SetFrame(frame int64) error {
	return errNotImplemented
}

// BeginBatch creates one empty particle batch.
func (a *ParticleSortArbiter) BeginBatch(batchID string) error {
	return errNotImplemented
}

// Submit adds one particle with its depth to an unsorted batch.
func (a *ParticleSortArbiter) Submit(batchID, particleID string, depth int64) error {
	return errNotImplemented
}

// UpdateDepth changes the depth of one particle of an unsorted batch.
func (a *ParticleSortArbiter) UpdateDepth(batchID, particleID string, depth int64) error {
	return errNotImplemented
}

// ShiftDepths adds the same delta to every particle depth of one batch.
func (a *ParticleSortArbiter) ShiftDepths(batchID string, delta int64) error {
	return errNotImplemented
}

// Sort orders one batch by depth and returns the order.
func (a *ParticleSortArbiter) Sort(batchID string) ([]Particle, error) {
	return nil, errNotImplemented
}

// Draw marks one sorted batch as drawn.
func (a *ParticleSortArbiter) Draw(batchID string) error {
	return errNotImplemented
}

// Order returns the current draw order of one sorted or drawn batch.
func (a *ParticleSortArbiter) Order(batchID string) ([]Particle, error) {
	return nil, errNotImplemented
}

// State returns the state of one batch.
func (a *ParticleSortArbiter) State(batchID string) (BatchState, error) {
	return BatchState{}, errNotImplemented
}

// Stats reports batch and particle counts by batch state.
func (a *ParticleSortArbiter) Stats() SortStats {
	return SortStats{}
}

// Snapshot exports batches, particles, depths, sequences, states and frames.
func (a *ParticleSortArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole arbiter state from a snapshot.
func (a *ParticleSortArbiter) Restore(data []byte) error {
	return errNotImplemented
}
