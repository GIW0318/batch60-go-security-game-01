package task

import (
	"encoding/json"
	"errors"
	"sync"
)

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

const snapshotMagic = "fixed-step-accumulator/v1"

// snapshotWire is the serialized form of one accumulator state.
type snapshotWire struct {
	Magic        string           `json:"magic"`
	Config       Config           `json:"config"`
	PendingTicks int64            `json:"pending_ticks"`
	StepIndex    int64            `json:"step_index"`
	LastFrame    int64            `json:"last_frame"`
	Phase        Phase            `json:"phase"`
	Plans        []FramePlan      `json:"plans"`
	Stats        AccumulatorStats `json:"stats"`
}

// FixedStepAccumulator owns the pending tick remainder, the monotonic step
// index and the retained frame plans.
type FixedStepAccumulator struct {
	cfg Config
	mu  sync.Mutex

	pendingTicks int64
	stepIndex    int64
	nextIndex    int64
	lastFrame    int64
	phase        Phase
	plans        []FramePlan
	stats        AccumulatorStats
}

// NewFixedStepAccumulator validates the configuration and builds an empty
// accumulator.
func NewFixedStepAccumulator(cfg Config) (*FixedStepAccumulator, error) {
	if cfg.StepTicks <= 0 || cfg.MaxStepsPerFrame <= 0 || cfg.MaxHistory <= 0 {
		return nil, ErrInvalidConfig
	}
	return &FixedStepAccumulator{
		cfg:       cfg,
		nextIndex: 1,
		phase:     PhaseIdle,
	}, nil
}

// Config returns the active configuration.
func (a *FixedStepAccumulator) Config() Config {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg
}

// Advance consumes one frame delta and returns the fixed steps that execute
// in this frame. Frame order, accumulation, step emission and history
// bookkeeping commit together under one lock, so a rejected frame never
// leaves partial state behind.
func (a *FixedStepAccumulator) Advance(frameID int64, deltaTicks int64) (FramePlan, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if frameID <= a.lastFrame {
		a.stats.RejectedFrames++
		return FramePlan{}, ErrFrameOrder
	}
	if deltaTicks <= 0 {
		a.stats.RejectedFrames++
		return FramePlan{}, ErrInvalidDelta
	}

	totalTicks := a.pendingTicks + deltaTicks
	wantedSteps := totalTicks / a.cfg.StepTicks
	remainder := totalTicks % a.cfg.StepTicks

	executed := wantedSteps
	var dropped int64
	if maxSteps := int64(a.cfg.MaxStepsPerFrame); executed > maxSteps {
		executed = maxSteps
		dropped = wantedSteps - executed
	}

	plan := FramePlan{
		FrameID:        frameID,
		RemainderTicks: remainder,
		DroppedSteps:   dropped,
	}
	if executed > 0 {
		plan.Steps = make([]Step, 0, executed)
		for i := int64(0); i < executed; i++ {
			index := a.nextIndex + i
			plan.Steps = append(plan.Steps, Step{
				Index:   index,
				SimTick: index * a.cfg.StepTicks,
			})
		}
		a.phase = PhaseStepped
	} else {
		a.phase = PhaseAccumulating
	}

	a.pendingTicks = remainder
	a.nextIndex += executed
	a.stepIndex += executed
	a.lastFrame = frameID
	a.stats.Frames++
	a.stats.Steps += executed
	a.stats.DroppedSteps += dropped
	a.appendPlanLocked(plan)

	return clonePlan(plan), nil
}

// SetStepTicks changes the fixed step size used by subsequent frames.
func (a *FixedStepAccumulator) SetStepTicks(ticks int64) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if ticks <= 0 {
		return ErrInvalidConfig
	}
	a.cfg.StepTicks = ticks
	return nil
}

// SetMaxStepsPerFrame changes the per-frame step budget used by subsequent
// frames.
func (a *FixedStepAccumulator) SetMaxStepsPerFrame(n int) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if n <= 0 {
		return ErrInvalidConfig
	}
	a.cfg.MaxStepsPerFrame = n
	return nil
}

// PendingTicks returns the remainder that has not reached one fixed step yet.
func (a *FixedStepAccumulator) PendingTicks() int64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.pendingTicks
}

// StepIndex returns the total number of executed fixed steps.
func (a *FixedStepAccumulator) StepIndex() int64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.stepIndex
}

// LastFrame returns the most recently accepted frame identifier.
func (a *FixedStepAccumulator) LastFrame() int64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.lastFrame
}

// PlanByFrame returns one retained frame plan. Evicted or unknown frames
// report false.
func (a *FixedStepAccumulator) PlanByFrame(frameID int64) (FramePlan, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, plan := range a.plans {
		if plan.FrameID == frameID {
			return clonePlan(plan), true
		}
	}
	return FramePlan{}, false
}

// Phase returns the phase left by the most recent advance.
func (a *FixedStepAccumulator) Phase() Phase {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.phase
}

// Reset clears the pending ticks, the step index, the frame history and all
// counters. The active configuration is retained.
func (a *FixedStepAccumulator) Reset() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.pendingTicks = 0
	a.stepIndex = 0
	a.nextIndex = 1
	a.lastFrame = 0
	a.phase = PhaseIdle
	a.plans = nil
	a.stats = AccumulatorStats{}
}

// Stats reports frame and step counters.
func (a *FixedStepAccumulator) Stats() AccumulatorStats {
	a.mu.Lock()
	defer a.mu.Unlock()
	stats := a.stats
	stats.PendingTicks = a.pendingTicks
	return stats
}

// Snapshot exports the configuration, clock state, frame history and counters.
func (a *FixedStepAccumulator) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	stats := a.stats
	stats.PendingTicks = a.pendingTicks
	wire := snapshotWire{
		Magic:        snapshotMagic,
		Config:       a.cfg,
		PendingTicks: a.pendingTicks,
		StepIndex:    a.stepIndex,
		LastFrame:    a.lastFrame,
		Phase:        a.phase,
		Plans:        clonePlans(a.plans),
		Stats:        stats,
	}
	data, err := json.Marshal(&wire)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the whole accumulator state from a snapshot. Malformed
// payloads are rejected without touching the current state.
func (a *FixedStepAccumulator) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var wire snapshotWire
	if err := json.Unmarshal(data, &wire); err != nil {
		return ErrBadSnapshot
	}
	if err := validateSnapshot(wire); err != nil {
		return err
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	a.cfg = wire.Config
	a.pendingTicks = wire.PendingTicks
	a.stepIndex = wire.StepIndex
	a.lastFrame = wire.LastFrame
	a.phase = wire.Phase
	a.plans = clonePlans(wire.Plans)
	a.stats = wire.Stats
	a.stats.PendingTicks = a.pendingTicks

	// The emission cursor resumes at the last emitted index carried by the
	// snapshot, so the first frame after restore continues from that index.
	a.nextIndex = wire.StepIndex
	if a.nextIndex == 0 {
		a.nextIndex = 1
	}
	return nil
}

// appendPlanLocked records one plan and evicts the oldest entries once the
// history bound is reached. Frame identifiers are unique because Advance
// rejects out-of-order frames, so an existing entry can never be overwritten.
func (a *FixedStepAccumulator) appendPlanLocked(plan FramePlan) {
	a.plans = append(a.plans, clonePlan(plan))
	if len(a.plans) > a.cfg.MaxHistory {
		drop := len(a.plans) - a.cfg.MaxHistory
		a.plans = append([]FramePlan(nil), a.plans[drop:]...)
	}
}

func validateSnapshot(wire snapshotWire) error {
	if wire.Magic != snapshotMagic {
		return ErrBadSnapshot
	}
	if wire.Config.StepTicks <= 0 || wire.Config.MaxStepsPerFrame <= 0 || wire.Config.MaxHistory <= 0 {
		return ErrBadSnapshot
	}
	if wire.PendingTicks < 0 || wire.PendingTicks >= wire.Config.StepTicks {
		return ErrBadSnapshot
	}
	if wire.StepIndex < 0 || wire.LastFrame < 0 {
		return ErrBadSnapshot
	}
	if wire.Phase < PhaseIdle || wire.Phase > PhaseStepped {
		return ErrBadSnapshot
	}
	if wire.Stats.Frames < 0 || wire.Stats.Steps < 0 || wire.Stats.DroppedSteps < 0 || wire.Stats.RejectedFrames < 0 {
		return ErrBadSnapshot
	}
	if len(wire.Plans) > wire.Config.MaxHistory {
		return ErrBadSnapshot
	}
	var previousFrame int64
	for i, plan := range wire.Plans {
		if i == 0 {
			previousFrame = plan.FrameID
			continue
		}
		if plan.FrameID <= previousFrame {
			return ErrBadSnapshot
		}
		previousFrame = plan.FrameID
	}
	if len(wire.Plans) > 0 && wire.Plans[len(wire.Plans)-1].FrameID != wire.LastFrame {
		return ErrBadSnapshot
	}
	return nil
}

func clonePlan(plan FramePlan) FramePlan {
	if plan.Steps != nil {
		plan.Steps = append([]Step(nil), plan.Steps...)
	}
	return plan
}

func clonePlans(plans []FramePlan) []FramePlan {
	if len(plans) == 0 {
		return nil
	}
	cloned := make([]FramePlan, len(plans))
	for i, plan := range plans {
		cloned[i] = clonePlan(plan)
	}
	return cloned
}
