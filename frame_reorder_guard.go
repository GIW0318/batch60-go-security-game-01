package task

import (
	"encoding/json"
	"errors"
	"sort"
	"sync"
)

// Errors reported while receiving frames, skipping a lost run and restoring a
// snapshot.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrWindowFull     = errors.New("reorder window full")
	ErrFrameStale     = errors.New("frame is older than the expected sequence")
	ErrBadSnapshot    = errors.New("malformed reorder snapshot")
)

// SlotState is the lifecycle of one display sequence slot.
type SlotState int

const (
	SlotBuffered SlotState = iota
	SlotDelivered
)

// ReorderConfig carries the bound on buffered frames.
type ReorderConfig struct {
	Window int
}

// ReorderFrame is one frame ready for display.
type ReorderFrame struct {
	Seq     int64
	Payload string
}

// ReceiveResult describes the effect of one Receive call.
type ReceiveResult struct {
	Seq       int64
	Buffered  int
	Pending   int
	Duplicate bool
}

// SkipReport describes one explicit loss declaration.
type SkipReport struct {
	From    int64
	To      int64
	Dropped int
	Skipped int
}

// ReorderStats reports cumulative reorder counters.
type ReorderStats struct {
	Received   int64
	Buffered   int64
	Delivered  int64
	Dropped    int64
	Skipped    int64
	Stale      int64
	Duplicates int64
}

// FrameReorderGuard buffers frames until their display sequence is due.
type FrameReorderGuard struct {
	cfg ReorderConfig
	mu  sync.Mutex

	expected int64
	buffer   map[int64]string
	stats    ReorderStats
}

// NewFrameReorderGuard builds an empty guard with the given window.
func NewFrameReorderGuard(cfg ReorderConfig) *FrameReorderGuard {
	return &FrameReorderGuard{
		cfg:    cfg,
		buffer: make(map[int64]string),
	}
}

// Config returns the window the guard was built with.
func (g *FrameReorderGuard) Config() ReorderConfig {
	if g == nil {
		return ReorderConfig{}
	}
	return g.cfg
}

// Receive buffers one frame by display sequence.
func (g *FrameReorderGuard) Receive(seq int64, payload string) (ReceiveResult, error) {
	if g == nil || g.cfg.Window <= 0 || seq < 0 || payload == "" {
		return ReceiveResult{}, ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	g.stats.Received++
	result := ReceiveResult{Seq: seq}

	if seq < g.expected {
		g.stats.Stale++
		result.Buffered = int(g.stats.Buffered)
		result.Pending = len(g.buffer)
		return result, ErrFrameStale
	}

	if _, ok := g.buffer[seq]; ok {
		g.stats.Duplicates++
		result.Buffered = int(g.stats.Buffered)
		result.Pending = len(g.buffer)
		result.Duplicate = true
		return result, nil
	}

	if len(g.buffer) >= g.cfg.Window {
		result.Buffered = int(g.stats.Buffered)
		result.Pending = len(g.buffer)
		return result, ErrWindowFull
	}

	if g.buffer == nil {
		g.buffer = make(map[int64]string)
	}
	g.buffer[seq] = payload
	g.stats.Buffered++

	result.Buffered = int(g.stats.Buffered)
	result.Pending = len(g.buffer)
	return result, nil
}

// Next delivers the frame at the expected sequence when it is buffered.
func (g *FrameReorderGuard) Next() (ReorderFrame, bool) {
	if g == nil {
		return ReorderFrame{}, false
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	payload, ok := g.buffer[g.expected]
	if !ok {
		return ReorderFrame{}, false
	}

	delete(g.buffer, g.expected)
	frame := ReorderFrame{Seq: g.expected, Payload: payload}
	g.expected++
	g.stats.Delivered++
	return frame, true
}

// Expected returns the next display sequence due.
func (g *FrameReorderGuard) Expected() int64 {
	if g == nil {
		return 0
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	return g.expected
}

// Pending returns the number of buffered frames.
func (g *FrameReorderGuard) Pending() int {
	if g == nil {
		return 0
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.buffer)
}

// SkipTo declares the sequences before seq lost and advances the expectation.
func (g *FrameReorderGuard) SkipTo(seq int64) (SkipReport, error) {
	if g == nil || seq < 0 {
		return SkipReport{}, ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if seq < g.expected {
		return SkipReport{}, ErrInvalidRequest
	}
	if seq == g.expected {
		return SkipReport{}, nil
	}

	from := g.expected
	dropped := 0
	for bufferedSeq := range g.buffer {
		if bufferedSeq >= from && bufferedSeq < seq {
			delete(g.buffer, bufferedSeq)
			dropped++
		}
	}

	missing := seq - from - int64(dropped)
	g.stats.Dropped += int64(dropped)
	g.stats.Skipped += missing
	g.expected = seq

	return SkipReport{
		From:    from,
		To:      seq,
		Dropped: dropped,
		Skipped: int(missing),
	}, nil
}

// Reset clears the buffer and counters.
func (g *FrameReorderGuard) Reset() error {
	if g == nil {
		return ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	g.expected = 0
	g.buffer = make(map[int64]string)
	g.stats = ReorderStats{}
	return nil
}

// Stats returns cumulative reorder counters.
func (g *FrameReorderGuard) Stats() ReorderStats {
	if g == nil {
		return ReorderStats{}
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	return g.stats
}

// BufferedSeqs returns the buffered display sequences in ascending order.
func (g *FrameReorderGuard) BufferedSeqs() []int64 {
	if g == nil {
		return nil
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	seqs := make([]int64, 0, len(g.buffer))
	for seq := range g.buffer {
		seqs = append(seqs, seq)
	}
	sort.Slice(seqs, func(i, j int) bool { return seqs[i] < seqs[j] })
	return seqs
}

const (
	reorderSnapshotMagic   = "gsb/batch60-go-game-av-05/frame-reorder-guard"
	reorderSnapshotVersion = 1
)

type reorderSnapshotFrame struct {
	Seq     int64  `json:"seq"`
	Payload string `json:"payload"`
}

type reorderSnapshot struct {
	Magic    string                 `json:"magic"`
	Version  int                    `json:"version"`
	Expected int64                  `json:"expected"`
	Frames   []reorderSnapshotFrame `json:"frames"`
	Stats    ReorderStats           `json:"stats"`
}

// Snapshot exports the guard state.
func (g *FrameReorderGuard) Snapshot() ([]byte, error) {
	if g == nil {
		return nil, ErrBadSnapshot
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	frames := make([]reorderSnapshotFrame, 0, len(g.buffer))
	for seq, payload := range g.buffer {
		frames = append(frames, reorderSnapshotFrame{Seq: seq, Payload: payload})
	}
	sort.Slice(frames, func(i, j int) bool { return frames[i].Seq < frames[j].Seq })

	snapshot := reorderSnapshot{
		Magic:    reorderSnapshotMagic,
		Version:  reorderSnapshotVersion,
		Expected: g.expected,
		Frames:   frames,
		Stats:    g.stats,
	}
	return json.Marshal(snapshot)
}

// Restore replaces the guard state from a snapshot.
func (g *FrameReorderGuard) Restore(data []byte) error {
	if g == nil || len(data) == 0 {
		return ErrBadSnapshot
	}

	var snapshot reorderSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Magic != reorderSnapshotMagic || snapshot.Version != reorderSnapshotVersion {
		return ErrBadSnapshot
	}
	if snapshot.Expected < 0 || hasNegativeStats(snapshot.Stats) {
		return ErrBadSnapshot
	}

	buffer := make(map[int64]string, len(snapshot.Frames))
	for _, frame := range snapshot.Frames {
		if frame.Seq < snapshot.Expected || frame.Payload == "" {
			return ErrBadSnapshot
		}
		if _, exists := buffer[frame.Seq]; exists {
			return ErrBadSnapshot
		}
		buffer[frame.Seq] = frame.Payload
	}
	if g.cfg.Window <= 0 && len(buffer) > 0 {
		return ErrBadSnapshot
	}
	if g.cfg.Window > 0 && len(buffer) > g.cfg.Window {
		return ErrBadSnapshot
	}

	g.mu.Lock()
	g.expected = snapshot.Expected
	g.buffer = buffer
	g.stats = snapshot.Stats
	g.mu.Unlock()
	return nil
}

func hasNegativeStats(stats ReorderStats) bool {
	return stats.Received < 0 ||
		stats.Buffered < 0 ||
		stats.Delivered < 0 ||
		stats.Dropped < 0 ||
		stats.Skipped < 0 ||
		stats.Stale < 0 ||
		stats.Duplicates < 0
}
