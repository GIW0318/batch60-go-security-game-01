package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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
}

// NewFrameReorderGuard builds an empty guard with the given window.
func NewFrameReorderGuard(cfg ReorderConfig) *FrameReorderGuard {
	return &FrameReorderGuard{cfg: cfg}
}

// Config returns the window the guard was built with.
func (g *FrameReorderGuard) Config() ReorderConfig {
	return g.cfg
}

// Receive buffers one frame by display sequence.
func (g *FrameReorderGuard) Receive(seq int64, payload string) (ReceiveResult, error) {
	return ReceiveResult{}, errNotImplemented
}

// Next delivers the frame at the expected sequence when it is buffered.
func (g *FrameReorderGuard) Next() (ReorderFrame, bool) {
	return ReorderFrame{}, false
}

// Expected returns the next display sequence due.
func (g *FrameReorderGuard) Expected() int64 {
	return 0
}

// Pending returns the number of buffered frames.
func (g *FrameReorderGuard) Pending() int {
	return 0
}

// SkipTo declares the sequences before seq lost and advances the expectation.
func (g *FrameReorderGuard) SkipTo(seq int64) (SkipReport, error) {
	return SkipReport{}, errNotImplemented
}

// Reset clears the buffer and counters.
func (g *FrameReorderGuard) Reset() error {
	return errNotImplemented
}

// Stats returns cumulative reorder counters.
func (g *FrameReorderGuard) Stats() ReorderStats {
	return ReorderStats{}
}

// BufferedSeqs returns the buffered display sequences in ascending order.
func (g *FrameReorderGuard) BufferedSeqs() []int64 {
	return nil
}

// Snapshot exports the guard state.
func (g *FrameReorderGuard) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the guard state from a snapshot.
func (g *FrameReorderGuard) Restore(data []byte) error {
	return errNotImplemented
}
