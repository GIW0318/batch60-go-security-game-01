package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
)

// Errors reported while advancing frames and recycling command buffers.
var (
	ErrInvalidConfig  = errors.New("invalid recycler config")
	ErrInvalidRequest = errors.New("invalid recycler request")
	ErrFrameOrder     = errors.New("frame order violated")
	ErrFrameBusy      = errors.New("frame still has recording buffers")
	ErrNoActiveFrame  = errors.New("no active frame")
	ErrBufferBudget   = errors.New("command buffer budget exhausted")
	ErrBufferNotFound = errors.New("command buffer not found")
	ErrStaleLease     = errors.New("stale command buffer lease")
	ErrBufferState    = errors.New("invalid command buffer state")
	ErrFencePending   = errors.New("frame fence still pending")
	ErrBadSnapshot    = errors.New("malformed recycler snapshot")
)

// RecyclerConfig carries the maximum number of allocated command buffers.
type RecyclerConfig struct {
	BufferBudget int
}

// BufferState is the lifecycle state of one command buffer.
type BufferState int

// Command buffer states.
const (
	BufferRecording BufferState = iota + 1
	BufferSubmitted
	BufferRecycled
)

// BufferLease identifies one recording generation of a command buffer.
type BufferLease struct {
	BufferID   string
	Generation int
}

// CommandBuffer is a stable copy of one pooled command buffer.
type CommandBuffer struct {
	BufferID   string
	FrameID    int64
	Owner      string
	State      BufferState
	Generation int
}

// RecyclerStats reports pool occupancy and frame counters.
type RecyclerStats struct {
	Buffers      int
	Recording    int
	Submitted    int
	Recycled     int
	Frames       int64
	FencedFrames int64
}

// commandBuffer is the mutable pool entry behind a stable CommandBuffer copy.
type commandBuffer struct {
	id         string
	seq        int
	frameID    int64
	owner      string
	state      BufferState
	generation int
}

// CommandBufferRecycler owns the frame cursor, the fence cursor and the pool
// of command buffers.
type CommandBufferRecycler struct {
	cfg          RecyclerConfig
	mu           sync.Mutex
	currentFrame int64
	lastFenced   int64
	nextSequence int
	frames       int64
	fencedFrames int64
	pool         []*commandBuffer
	buffersByID  map[string]*commandBuffer
}

// NewCommandBufferRecycler validates the configuration and builds an empty
// pool.
func NewCommandBufferRecycler(cfg RecyclerConfig) (*CommandBufferRecycler, error) {
	if cfg.BufferBudget <= 0 {
		return nil, ErrInvalidConfig
	}
	return &CommandBufferRecycler{
		cfg:         cfg,
		buffersByID: make(map[string]*commandBuffer),
	}, nil
}

// Config returns the limits the recycler was built with.
func (r *CommandBufferRecycler) Config() RecyclerConfig {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cfg
}

// BeginFrame starts the next recording frame.
func (r *CommandBufferRecycler) BeginFrame(frameID int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if frameID <= 0 || frameID <= r.currentFrame {
		return ErrFrameOrder
	}
	for _, buffer := range r.pool {
		if buffer.state == BufferRecording {
			return ErrFrameBusy
		}
	}
	r.currentFrame = frameID
	r.frames++
	return nil
}

// Acquire leases one command buffer for recording in the active frame.
func (r *CommandBufferRecycler) Acquire(owner string) (BufferLease, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.currentFrame == 0 {
		return BufferLease{}, ErrNoActiveFrame
	}
	if owner == "" {
		return BufferLease{}, ErrInvalidRequest
	}

	var reuse *commandBuffer
	for _, buffer := range r.pool {
		if buffer.state == BufferRecycled && (reuse == nil || buffer.seq < reuse.seq) {
			reuse = buffer
		}
	}
	if reuse != nil {
		reuse.state = BufferRecording
		reuse.frameID = r.currentFrame
		reuse.owner = owner
		reuse.generation++
		return BufferLease{BufferID: reuse.id, Generation: reuse.generation}, nil
	}

	if len(r.pool) >= r.cfg.BufferBudget {
		return BufferLease{}, ErrBufferBudget
	}
	r.nextSequence++
	buffer := &commandBuffer{
		id:         fmt.Sprintf("cb-%d", r.nextSequence),
		seq:        r.nextSequence,
		frameID:    r.currentFrame,
		owner:      owner,
		state:      BufferRecording,
		generation: 1,
	}
	r.pool = append(r.pool, buffer)
	r.buffersByID[buffer.id] = buffer
	return BufferLease{BufferID: buffer.id, Generation: buffer.generation}, nil
}

// Submit moves one recording buffer to the submitted state.
func (r *CommandBufferRecycler) Submit(lease BufferLease) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	buffer, ok := r.buffersByID[lease.BufferID]
	if !ok {
		return ErrBufferNotFound
	}
	if buffer.generation != lease.Generation {
		return ErrStaleLease
	}
	if buffer.state != BufferRecording {
		return ErrBufferState
	}
	buffer.state = BufferSubmitted
	return nil
}

// Release returns one submitted buffer to the pool after its frame fence.
func (r *CommandBufferRecycler) Release(lease BufferLease) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	buffer, ok := r.buffersByID[lease.BufferID]
	if !ok {
		return ErrBufferNotFound
	}
	if buffer.generation != lease.Generation {
		return ErrStaleLease
	}
	if buffer.state != BufferSubmitted {
		return ErrBufferState
	}
	if buffer.frameID > r.lastFenced {
		return ErrFencePending
	}
	buffer.state = BufferRecycled
	buffer.owner = ""
	return nil
}

// Fence advances the frame fence and reports how many buffers became
// releasable.
func (r *CommandBufferRecycler) Fence(frameID int64) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if frameID <= 0 || frameID > r.currentFrame || frameID <= r.lastFenced {
		return 0, ErrFrameOrder
	}
	r.lastFenced = frameID
	r.fencedFrames++
	releasable := 0
	for _, buffer := range r.pool {
		if buffer.state == BufferSubmitted && buffer.frameID <= frameID {
			releasable++
		}
	}
	return releasable, nil
}

// Buffer returns a stable copy of one buffer when the lease generation still
// matches.
func (r *CommandBufferRecycler) Buffer(lease BufferLease) (CommandBuffer, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	buffer, ok := r.buffersByID[lease.BufferID]
	if !ok || buffer.generation != lease.Generation {
		return CommandBuffer{}, false
	}
	return r.snapshotBuffer(buffer), true
}

// Buffers returns every allocated buffer in identifier order.
func (r *CommandBufferRecycler) Buffers() []CommandBuffer {
	r.mu.Lock()
	defer r.mu.Unlock()
	ordered := make([]*commandBuffer, len(r.pool))
	copy(ordered, r.pool)
	sort.Slice(ordered, func(i, j int) bool {
		return ordered[i].seq < ordered[j].seq
	})
	result := make([]CommandBuffer, len(ordered))
	for i, buffer := range ordered {
		result[i] = r.snapshotBuffer(buffer)
	}
	return result
}

// CurrentFrame returns the active frame identifier.
func (r *CommandBufferRecycler) CurrentFrame() int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.currentFrame
}

// LastFenced returns the most recently fenced frame identifier.
func (r *CommandBufferRecycler) LastFenced() int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.lastFenced
}

// Stats reports pool occupancy and frame counters.
func (r *CommandBufferRecycler) Stats() RecyclerStats {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.statsLocked()
}

// Reset clears frames, fences, buffers and counters.
func (r *CommandBufferRecycler) Reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.currentFrame = 0
	r.lastFenced = 0
	r.nextSequence = 0
	r.frames = 0
	r.fencedFrames = 0
	r.pool = nil
	r.buffersByID = make(map[string]*commandBuffer)
}

// Snapshot exports frame state, fences, buffers, generations and counters.
func (r *CommandBufferRecycler) Snapshot() ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	payload := recyclerSnapshot{
		Version:      recyclerSnapshotVersion,
		BufferBudget: r.cfg.BufferBudget,
		CurrentFrame: r.currentFrame,
		LastFenced:   r.lastFenced,
		NextSequence: r.nextSequence,
		Frames:       r.frames,
		FencedFrames: r.fencedFrames,
		Buffers:      make([]bufferSnapshot, 0, len(r.pool)),
	}
	for _, buffer := range r.pool {
		payload.Buffers = append(payload.Buffers, bufferSnapshot{
			ID:         buffer.id,
			Seq:        buffer.seq,
			FrameID:    buffer.frameID,
			Owner:      buffer.owner,
			State:      int(buffer.state),
			Generation: buffer.generation,
		})
	}
	return json.Marshal(payload)
}

// Restore replaces the whole recycler state from a snapshot.
func (r *CommandBufferRecycler) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var payload recyclerSnapshot
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if err := validateSnapshot(payload); err != nil {
		return err
	}

	pool := make([]*commandBuffer, 0, len(payload.Buffers))
	byID := make(map[string]*commandBuffer, len(payload.Buffers))
	for _, entry := range payload.Buffers {
		buffer := &commandBuffer{
			id:         entry.ID,
			seq:        entry.Seq,
			frameID:    entry.FrameID,
			owner:      entry.Owner,
			state:      BufferState(entry.State),
			generation: entry.Generation,
		}
		pool = append(pool, buffer)
		byID[buffer.id] = buffer
	}
	sort.Slice(pool, func(i, j int) bool {
		return pool[i].seq < pool[j].seq
	})

	r.mu.Lock()
	defer r.mu.Unlock()
	r.cfg = RecyclerConfig{BufferBudget: payload.BufferBudget}
	r.currentFrame = payload.CurrentFrame
	r.lastFenced = payload.LastFenced
	r.nextSequence = payload.NextSequence
	r.frames = payload.Frames
	r.fencedFrames = payload.FencedFrames
	r.pool = pool
	r.buffersByID = byID
	return nil
}

const recyclerSnapshotVersion = 1

type recyclerSnapshot struct {
	Version      int              `json:"version"`
	BufferBudget int              `json:"buffer_budget"`
	CurrentFrame int64            `json:"current_frame"`
	LastFenced   int64            `json:"last_fenced"`
	NextSequence int              `json:"next_sequence"`
	Frames       int64            `json:"frames"`
	FencedFrames int64            `json:"fenced_frames"`
	Buffers      []bufferSnapshot `json:"buffers"`
}

type bufferSnapshot struct {
	ID         string `json:"id"`
	Seq        int    `json:"seq"`
	FrameID    int64  `json:"frame_id"`
	Owner      string `json:"owner"`
	State      int    `json:"state"`
	Generation int    `json:"generation"`
}

func validateSnapshot(payload recyclerSnapshot) error {
	if payload.Version != recyclerSnapshotVersion ||
		payload.BufferBudget <= 0 ||
		payload.CurrentFrame < 0 ||
		payload.LastFenced < 0 ||
		payload.LastFenced > payload.CurrentFrame ||
		payload.NextSequence < 0 ||
		payload.Frames < 0 ||
		payload.FencedFrames < 0 ||
		len(payload.Buffers) > payload.BufferBudget {
		return ErrBadSnapshot
	}
	seen := make(map[string]bool, len(payload.Buffers))
	for _, entry := range payload.Buffers {
		if entry.ID == "" || seen[entry.ID] ||
			entry.Seq <= 0 || entry.Seq > payload.NextSequence ||
			entry.Generation <= 0 ||
			entry.State < int(BufferRecording) || entry.State > int(BufferRecycled) ||
			entry.FrameID < 0 || entry.FrameID > payload.CurrentFrame ||
			(entry.State != int(BufferRecycled) && entry.Owner == "") ||
			(entry.State == int(BufferRecycled) && entry.Owner != "") ||
			(entry.State == int(BufferRecording) && entry.FrameID != payload.CurrentFrame) {
			return ErrBadSnapshot
		}
		seen[entry.ID] = true
	}
	return nil
}

func (r *CommandBufferRecycler) snapshotBuffer(buffer *commandBuffer) CommandBuffer {
	return CommandBuffer{
		BufferID:   buffer.id,
		FrameID:    buffer.frameID,
		Owner:      buffer.owner,
		State:      buffer.state,
		Generation: buffer.generation,
	}
}

func (r *CommandBufferRecycler) statsLocked() RecyclerStats {
	stats := RecyclerStats{
		Buffers:      len(r.pool),
		Frames:       r.frames,
		FencedFrames: r.fencedFrames,
	}
	for _, buffer := range r.pool {
		switch buffer.state {
		case BufferRecording:
			stats.Recording++
		case BufferSubmitted:
			stats.Submitted++
		case BufferRecycled:
			stats.Recycled++
		}
	}
	return stats
}
