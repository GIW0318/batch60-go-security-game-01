package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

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

// Depth bounds accepted for every particle, inclusive.
const (
	minParticleDepth = int64(-1000000)
	maxParticleDepth = int64(1000000)
)

const (
	snapshotMagic   = "gsb/batch60-go-game-render-04/particle-sort-arbiter"
	snapshotVersion = 1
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

// particleRecord is the mutable internal state of one submitted particle.
type particleRecord struct {
	id       string
	depth    int64
	sequence int
}

// batchRecord owns the submission-ordered particles and the committed sort
// rank (particle ids in draw order).
type batchRecord struct {
	id          string
	status      string
	sortedFrame int64
	drawnFrame  int64
	nextSeq     int
	particles   []*particleRecord
	byID        map[string]*particleRecord
	rank        []string
}

// snapshotFile is the on-disk/byte representation of the whole arbiter.
type snapshotFile struct {
	Magic   string          `json:"magic"`
	Version int             `json:"version"`
	Frame   int64           `json:"frame"`
	Batches []snapshotBatch `json:"batches"`
}

type snapshotBatch struct {
	ID          string             `json:"id"`
	Status      string             `json:"status"`
	SortedFrame int64              `json:"sortedFrame"`
	DrawnFrame  int64              `json:"drawnFrame"`
	NextSeq     int                `json:"nextSeq"`
	Particles   []snapshotParticle `json:"particles"`
}

type snapshotParticle struct {
	ID       string `json:"id"`
	Depth    int64  `json:"depth"`
	Sequence int    `json:"sequence"`
}

// ParticleSortArbiter owns particle batches, their particle lists, sort
// results and frame bookkeeping. All state is guarded by mu so that sort
// settlement and the resulting status/frame write happen atomically.
type ParticleSortArbiter struct {
	cfg        SortConfig
	frame      int64
	mu         sync.Mutex
	batchOrder []string
	batches    map[string]*batchRecord
}

// NewParticleSortArbiter builds an empty arbiter with the given bounds.
func NewParticleSortArbiter(cfg SortConfig) *ParticleSortArbiter {
	return &ParticleSortArbiter{
		cfg:     cfg,
		batches: make(map[string]*batchRecord),
	}
}

// Config returns the bounds the arbiter was built with.
func (a *ParticleSortArbiter) Config() SortConfig {
	return a.cfg
}

func identifierPresent(id string) bool {
	return strings.TrimSpace(id) != ""
}

func depthAllowed(depth int64) bool {
	return depth >= minParticleDepth && depth <= maxParticleDepth
}

// sortLess defines the canonical order: deeper particles first, and ties are
// broken by the per-batch submission sequence (ascending).
func sortLess(left, right *particleRecord) bool {
	if left.depth != right.depth {
		return left.depth > right.depth
	}
	return left.sequence < right.sequence
}

// materializeOrder returns a fresh value slice following the committed rank,
// reading current depths so constant shifts are reflected.
func materializeOrder(batch *batchRecord) []Particle {
	order := make([]Particle, 0, len(batch.rank))
	for _, particleID := range batch.rank {
		record := batch.byID[particleID]
		order = append(order, Particle{
			ParticleID: record.id,
			Depth:      record.depth,
			Sequence:   record.sequence,
		})
	}
	return order
}

// SetFrame moves the arbiter to a strictly newer frame.
func (a *ParticleSortArbiter) SetFrame(frame int64) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if frame <= a.frame {
		return ErrFrameOrder
	}
	a.frame = frame
	return nil
}

// BeginBatch creates one empty particle batch.
func (a *ParticleSortArbiter) BeginBatch(batchID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !identifierPresent(batchID) {
		return ErrInvalidRequest
	}
	if _, exists := a.batches[batchID]; exists {
		return ErrBatchExists
	}
	if a.cfg.MaxBatches > 0 && len(a.batchOrder) >= a.cfg.MaxBatches {
		return ErrLimitExceeded
	}
	a.batches[batchID] = &batchRecord{
		id:     batchID,
		status: BatchUnsorted,
		byID:   make(map[string]*particleRecord),
	}
	a.batchOrder = append(a.batchOrder, batchID)
	return nil
}

// Submit adds one particle with its depth to an unsorted batch.
func (a *ParticleSortArbiter) Submit(batchID, particleID string, depth int64) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	batch, exists := a.batches[batchID]
	if !exists {
		return ErrBatchUnknown
	}
	if !identifierPresent(particleID) {
		return ErrInvalidRequest
	}
	if !depthAllowed(depth) {
		return ErrInvalidRequest
	}
	if batch.status != BatchUnsorted {
		return ErrBatchState
	}
	if _, duplicate := batch.byID[particleID]; duplicate {
		return ErrParticleExists
	}
	if a.cfg.MaxParticlesPerBatch > 0 && len(batch.particles) >= a.cfg.MaxParticlesPerBatch {
		return ErrLimitExceeded
	}
	batch.nextSeq++
	record := &particleRecord{
		id:       particleID,
		depth:    depth,
		sequence: batch.nextSeq,
	}
	batch.particles = append(batch.particles, record)
	batch.byID[particleID] = record
	return nil
}

// UpdateDepth changes the depth of one particle of an unsorted batch.
func (a *ParticleSortArbiter) UpdateDepth(batchID, particleID string, depth int64) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	batch, exists := a.batches[batchID]
	if !exists {
		return ErrBatchUnknown
	}
	if batch.status != BatchUnsorted {
		return ErrBatchState
	}
	record, exists := batch.byID[particleID]
	if !exists {
		return ErrParticleUnknown
	}
	if !depthAllowed(depth) {
		return ErrInvalidRequest
	}
	record.depth = depth
	return nil
}

// ShiftDepths adds the same delta to every particle depth of one batch.
// The range check runs over all particles before any depth is modified, so
// an out-of-range shift is rejected atomically and the existing rank is
// preserved because a constant offset cannot reorder anything.
func (a *ParticleSortArbiter) ShiftDepths(batchID string, delta int64) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	batch, exists := a.batches[batchID]
	if !exists {
		return ErrBatchUnknown
	}
	for _, record := range batch.particles {
		shifted := record.depth + delta
		if !depthAllowed(shifted) {
			return ErrInvalidRequest
		}
	}
	for _, record := range batch.particles {
		record.depth += delta
	}
	return nil
}

// Sort orders one batch by depth descending and submission sequence
// ascending, commits the rank together with the sorted status and frame in
// the same critical section, and returns a copy of the order. Repeated
// calls on an already settled batch replay the identical rank without
// touching status or frame bookkeeping.
func (a *ParticleSortArbiter) Sort(batchID string) ([]Particle, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	batch, exists := a.batches[batchID]
	if !exists {
		return nil, ErrBatchUnknown
	}
	if batch.status == BatchUnsorted {
		if len(batch.particles) == 0 {
			return nil, ErrEmptyBatch
		}
		ordered := make([]*particleRecord, len(batch.particles))
		copy(ordered, batch.particles)
		sort.Slice(ordered, func(i, j int) bool {
			return sortLess(ordered[i], ordered[j])
		})
		rank := make([]string, len(ordered))
		for index, record := range ordered {
			rank[index] = record.id
		}
		batch.rank = rank
		batch.status = BatchSorted
		batch.sortedFrame = a.frame
	}
	return materializeOrder(batch), nil
}

// Draw marks one sorted batch as drawn and records the draw frame.
func (a *ParticleSortArbiter) Draw(batchID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	batch, exists := a.batches[batchID]
	if !exists {
		return ErrBatchUnknown
	}
	if batch.status != BatchSorted {
		return ErrBatchState
	}
	batch.status = BatchDrawn
	batch.drawnFrame = a.frame
	return nil
}

// Order returns a copy of the current draw order of one sorted or drawn
// batch.
func (a *ParticleSortArbiter) Order(batchID string) ([]Particle, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	batch, exists := a.batches[batchID]
	if !exists {
		return nil, ErrBatchUnknown
	}
	if batch.status != BatchSorted && batch.status != BatchDrawn {
		return nil, ErrBatchState
	}
	return materializeOrder(batch), nil
}

// State returns the state and particle count of one batch.
func (a *ParticleSortArbiter) State(batchID string) (BatchState, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	batch, exists := a.batches[batchID]
	if !exists {
		return BatchState{}, ErrBatchUnknown
	}
	return BatchState{
		BatchID:     batch.id,
		Status:      batch.status,
		Particles:   len(batch.particles),
		SortedFrame: batch.sortedFrame,
		DrawnFrame:  batch.drawnFrame,
	}, nil
}

// Stats reports batch and particle counts by batch state.
func (a *ParticleSortArbiter) Stats() SortStats {
	a.mu.Lock()
	defer a.mu.Unlock()
	stats := SortStats{Batches: len(a.batchOrder)}
	for _, batchID := range a.batchOrder {
		batch := a.batches[batchID]
		stats.Particles += len(batch.particles)
		switch batch.status {
		case BatchUnsorted:
			stats.Unsorted++
		case BatchSorted:
			stats.Sorted++
		case BatchDrawn:
			stats.Drawn++
		}
	}
	return stats
}

// Snapshot exports the whole arbiter state, including per-particle
// sequences and all frame bookkeeping.
func (a *ParticleSortArbiter) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	doc := snapshotFile{
		Magic:   snapshotMagic,
		Version: snapshotVersion,
		Frame:   a.frame,
		Batches: make([]snapshotBatch, 0, len(a.batchOrder)),
	}
	for _, batchID := range a.batchOrder {
		batch := a.batches[batchID]
		encoded := snapshotBatch{
			ID:          batch.id,
			Status:      batch.status,
			SortedFrame: batch.sortedFrame,
			DrawnFrame:  batch.drawnFrame,
			NextSeq:     batch.nextSeq,
			Particles:   make([]snapshotParticle, 0, len(batch.particles)),
		}
		for _, record := range batch.particles {
			encoded.Particles = append(encoded.Particles, snapshotParticle{
				ID:       record.id,
				Depth:    record.depth,
				Sequence: record.sequence,
			})
		}
		doc.Batches = append(doc.Batches, encoded)
	}
	return json.Marshal(doc)
}

// Restore validates and decodes a snapshot into fresh state and swaps it
// in only after every structural and invariant check passes, so a rejected
// payload leaves the current arbiter untouched.
func (a *ParticleSortArbiter) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var doc snapshotFile
	if err := json.Unmarshal(data, &doc); err != nil {
		return ErrBadSnapshot
	}
	if doc.Magic != snapshotMagic || doc.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	newOrder := make([]string, 0, len(doc.Batches))
	newBatches := make(map[string]*batchRecord, len(doc.Batches))
	seenBatches := make(map[string]struct{}, len(doc.Batches))
	for _, encodedBatch := range doc.Batches {
		if !identifierPresent(encodedBatch.ID) {
			return ErrBadSnapshot
		}
		if _, duplicate := seenBatches[encodedBatch.ID]; duplicate {
			return ErrBadSnapshot
		}
		seenBatches[encodedBatch.ID] = struct{}{}

		switch encodedBatch.Status {
		case BatchUnsorted, BatchSorted, BatchDrawn:
		default:
			return ErrBadSnapshot
		}
		if (encodedBatch.Status == BatchSorted || encodedBatch.Status == BatchDrawn) &&
			len(encodedBatch.Particles) == 0 {
			return ErrBadSnapshot
		}

		batch := &batchRecord{
			id:          encodedBatch.ID,
			status:      encodedBatch.Status,
			sortedFrame: encodedBatch.SortedFrame,
			drawnFrame:  encodedBatch.DrawnFrame,
			nextSeq:     encodedBatch.NextSeq,
			byID:        make(map[string]*particleRecord, len(encodedBatch.Particles)),
		}
		seenParticles := make(map[string]struct{}, len(encodedBatch.Particles))
		seenSequences := make(map[int]struct{}, len(encodedBatch.Particles))
		maxSequence := 0
		for _, encodedParticle := range encodedBatch.Particles {
			if !identifierPresent(encodedParticle.ID) {
				return ErrBadSnapshot
			}
			if _, duplicate := seenParticles[encodedParticle.ID]; duplicate {
				return ErrBadSnapshot
			}
			seenParticles[encodedParticle.ID] = struct{}{}
			if encodedParticle.Sequence < 1 {
				return ErrBadSnapshot
			}
			if _, duplicate := seenSequences[encodedParticle.Sequence]; duplicate {
				return ErrBadSnapshot
			}
			seenSequences[encodedParticle.Sequence] = struct{}{}
			if encodedParticle.Sequence > maxSequence {
				maxSequence = encodedParticle.Sequence
			}
			if !depthAllowed(encodedParticle.Depth) {
				return ErrBadSnapshot
			}
			record := &particleRecord{
				id:       encodedParticle.ID,
				depth:    encodedParticle.Depth,
				sequence: encodedParticle.Sequence,
			}
			batch.particles = append(batch.particles, record)
			batch.byID[record.id] = record
		}
		if batch.nextSeq != maxSequence {
			return ErrBadSnapshot
		}

		if batch.status != BatchUnsorted {
			ordered := make([]*particleRecord, len(batch.particles))
			copy(ordered, batch.particles)
			sort.Slice(ordered, func(i, j int) bool {
				return sortLess(ordered[i], ordered[j])
			})
			batch.rank = make([]string, len(ordered))
			for index, record := range ordered {
				batch.rank[index] = record.id
			}
		}

		newBatches[batch.id] = batch
		newOrder = append(newOrder, batch.id)
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	a.frame = doc.Frame
	a.batchOrder = newOrder
	a.batches = newBatches
	return nil
}
