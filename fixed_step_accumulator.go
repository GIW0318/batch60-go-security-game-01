package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while advancing the fixed step clock.
var (
	ErrInvalidConfig = errors.New("invalid fixed step config")
	ErrFrameOrder    = errors.New("frame order violated")
	ErrInvalidDelta  = errors.New("invalid frame delta")
	ErrBadSnapshot   = errors.New("malformed accumulator snapshot")
)

// Config carries the fixed step size, the per-frame step budget and the
// history bound. All three must be positive.
type Config struct {
	StepTicks        int64
	MaxStepsPerFrame int
	MaxHistory       int
}

// Step is one fixed simulation step.
type Step struct {
	Index   int64
	SimTick int64
}

// FramePlan is the outcome of one frame advance.
type FramePlan struct {
	FrameID        int64
	Steps          []Step
	RemainderTicks int64
	DroppedSteps   int64
}

// Phase is the accumulator phase after the most recent advance.
type Phase int

// Accumulator phases.
const (
	PhaseIdle Phase = iota
	PhaseAccumulating
	PhaseStepped
)

// AccumulatorStats reports frame and step counters.
type AccumulatorStats struct {
	Frames         int64
	Steps          int64
	DroppedSteps   int64
	RejectedFrames int64
	PendingTicks   int64
}

// FixedStepAccumulator owns the pending tick remainder, the monotonic step
// index and the retained frame plans.
type FixedStepAccumulator struct {
	cfg Config
	mu  sync.Mutex
}

// NewFixedStepAccumulator validates the configuration and builds an empty
// accumulator.
func NewFixedStepAccumulator(cfg Config) (*FixedStepAccumulator, error) {
	if cfg.StepTicks <= 0 || cfg.MaxStepsPerFrame <= 0 || cfg.MaxHistory <= 0 {
		return nil, ErrInvalidConfig
	}
	return &FixedStepAccumulator{cfg: cfg}, nil
}

// Config returns the active configuration.
func (a *FixedStepAccumulator) Config() Config {
	return a.cfg
}

// Advance consumes one frame delta and returns the fixed steps that execute
// in this frame.
func (a *FixedStepAccumulator) Advance(frameID int64, deltaTicks int64) (FramePlan, error) {
	return FramePlan{}, errNotImplemented
}

// SetStepTicks changes the fixed step size used by subsequent frames.
func (a *FixedStepAccumulator) SetStepTicks(ticks int64) error {
	return errNotImplemented
}

// SetMaxStepsPerFrame changes the per-frame step budget used by subsequent
// frames.
func (a *FixedStepAccumulator) SetMaxStepsPerFrame(n int) error {
	return errNotImplemented
}

// PendingTicks returns the remainder that has not reached one fixed step yet.
func (a *FixedStepAccumulator) PendingTicks() int64 {
	return 0
}

// StepIndex returns the total number of executed fixed steps.
func (a *FixedStepAccumulator) StepIndex() int64 {
	return 0
}

// LastFrame returns the most recently accepted frame identifier.
func (a *FixedStepAccumulator) LastFrame() int64 {
	return 0
}

// PlanByFrame returns one retained frame plan.
func (a *FixedStepAccumulator) PlanByFrame(frameID int64) (FramePlan, bool) {
	return FramePlan{}, false
}

// Phase returns the phase left by the most recent advance.
func (a *FixedStepAccumulator) Phase() Phase {
	return PhaseIdle
}

// Reset clears the pending ticks, the step index, the frame history and all
// counters.
func (a *FixedStepAccumulator) Reset() {}

// Stats reports frame and step counters.
func (a *FixedStepAccumulator) Stats() AccumulatorStats {
	return AccumulatorStats{}
}

// Snapshot exports the configuration, clock state, frame history and counters.
func (a *FixedStepAccumulator) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole accumulator state from a snapshot.
func (a *FixedStepAccumulator) Restore(data []byte) error {
	return errNotImplemented
}
