package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch60-go-game-dev-01"
)

func newAccumulator(t *testing.T, cfg impl.Config) *impl.FixedStepAccumulator {
	t.Helper()
	a, err := impl.NewFixedStepAccumulator(cfg)
	if err != nil {
		t.Fatalf("NewFixedStepAccumulator(%+v) failed: %v", cfg, err)
	}
	return a
}

func mustAdvance(t *testing.T, a *impl.FixedStepAccumulator, frameID, deltaTicks int64) impl.FramePlan {
	t.Helper()
	plan, err := a.Advance(frameID, deltaTicks)
	if err != nil {
		t.Fatalf("Advance(%d, %d) failed: %v", frameID, deltaTicks, err)
	}
	return plan
}

func TestNewValidatesConfig(t *testing.T) {
	if _, err := impl.NewFixedStepAccumulator(impl.Config{StepTicks: 0, MaxStepsPerFrame: 4, MaxHistory: 8}); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("zero step error = %v, want ErrInvalidConfig", err)
	}
	if _, err := impl.NewFixedStepAccumulator(impl.Config{StepTicks: 10, MaxStepsPerFrame: 0, MaxHistory: 8}); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("zero step budget error = %v, want ErrInvalidConfig", err)
	}
	if _, err := impl.NewFixedStepAccumulator(impl.Config{StepTicks: 10, MaxStepsPerFrame: 4, MaxHistory: 0}); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("zero history error = %v, want ErrInvalidConfig", err)
	}
	a := newAccumulator(t, impl.Config{StepTicks: 10, MaxStepsPerFrame: 4, MaxHistory: 8})
	if a.Config().StepTicks != 10 || a.Config().MaxStepsPerFrame != 4 || a.Config().MaxHistory != 8 {
		t.Fatalf("Config = %+v, want the submitted values", a.Config())
	}
	plan := mustAdvance(t, a, 1, 10)
	if len(plan.Steps) != 1 || plan.Steps[0].Index != 1 {
		t.Fatalf("first plan = %+v, want one step at index 1", plan)
	}
}

func TestAdvanceRejectsFrameOrder(t *testing.T) {
	a := newAccumulator(t, impl.Config{StepTicks: 10, MaxStepsPerFrame: 4, MaxHistory: 8})
	mustAdvance(t, a, 2, 10)
	if _, err := a.Advance(2, 10); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("duplicate frame error = %v, want ErrFrameOrder", err)
	}
	if _, err := a.Advance(1, 10); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("backward frame error = %v, want ErrFrameOrder", err)
	}
	if a.LastFrame() != 2 {
		t.Fatalf("LastFrame = %d, want 2", a.LastFrame())
	}
	if stats := a.Stats(); stats.Frames != 1 || stats.RejectedFrames != 2 || stats.Steps != 1 {
		t.Fatalf("stats = %+v, want one frame, two rejections and one step", stats)
	}
}

func TestAdvanceRejectsNonPositiveDelta(t *testing.T) {
	a := newAccumulator(t, impl.Config{StepTicks: 10, MaxStepsPerFrame: 4, MaxHistory: 8})
	if _, err := a.Advance(1, -5); !errors.Is(err, impl.ErrInvalidDelta) {
		t.Fatalf("negative delta error = %v, want ErrInvalidDelta", err)
	}
	if _, err := a.Advance(1, -1); !errors.Is(err, impl.ErrInvalidDelta) {
		t.Fatalf("second negative delta error = %v, want ErrInvalidDelta", err)
	}
	if a.LastFrame() != 0 || a.PendingTicks() != 0 || a.StepIndex() != 0 {
		t.Fatalf("clock changed after rejected deltas: frame=%d pending=%d step=%d", a.LastFrame(), a.PendingTicks(), a.StepIndex())
	}
	if stats := a.Stats(); stats.RejectedFrames != 2 || stats.Frames != 0 {
		t.Fatalf("stats = %+v, want two rejections and no frames", stats)
	}
}

func TestSubStepDeltaOnlyAccumulates(t *testing.T) {
	a := newAccumulator(t, impl.Config{StepTicks: 10, MaxStepsPerFrame: 4, MaxHistory: 8})
	plan := mustAdvance(t, a, 1, 4)
	if len(plan.Steps) != 0 || plan.RemainderTicks != 4 || plan.DroppedSteps != 0 {
		t.Fatalf("plan = %+v, want zero steps and a remainder of 4", plan)
	}
	if a.PendingTicks() != 4 || a.StepIndex() != 0 || a.Phase() != impl.PhaseAccumulating {
		t.Fatalf("clock = pending %d step %d phase %v, want 4/0/accumulating", a.PendingTicks(), a.StepIndex(), a.Phase())
	}
}

func TestAccumulationCrossesStepBoundary(t *testing.T) {
	a := newAccumulator(t, impl.Config{StepTicks: 10, MaxStepsPerFrame: 4, MaxHistory: 8})
	first := mustAdvance(t, a, 1, 6)
	if len(first.Steps) != 0 || first.RemainderTicks != 6 {
		t.Fatalf("first plan = %+v, want zero steps and remainder 6", first)
	}
	second := mustAdvance(t, a, 2, 7)
	if len(second.Steps) != 1 || second.RemainderTicks != 3 {
		t.Fatalf("second plan = %+v, want one step and remainder 3", second)
	}
	if second.Steps[0].Index != 1 || second.Steps[0].SimTick != 10 {
		t.Fatalf("step = %+v, want index 1 at simulated tick 10", second.Steps[0])
	}
	if a.PendingTicks() != 3 || a.StepIndex() != 1 || a.Phase() != impl.PhaseStepped {
		t.Fatalf("clock = pending %d step %d phase %v, want 3/1/stepped", a.PendingTicks(), a.StepIndex(), a.Phase())
	}
}

func TestStepIndicesAreContiguous(t *testing.T) {
	a := newAccumulator(t, impl.Config{StepTicks: 10, MaxStepsPerFrame: 5, MaxHistory: 8})
	var indexes []int64
	for frame := int64(1); frame <= 3; frame++ {
		plan := mustAdvance(t, a, frame, 25)
		for _, step := range plan.Steps {
			indexes = append(indexes, step.Index)
			if step.SimTick != step.Index*10 {
				t.Fatalf("step %+v has an inconsistent simulated tick", step)
			}
		}
	}
	if len(indexes) != 7 {
		t.Fatalf("executed steps = %d, want 7", len(indexes))
	}
	for i, index := range indexes {
		if index != int64(i+1) {
			t.Fatalf("indexes = %v, want a contiguous sequence starting at 1", indexes)
		}
	}
	if a.StepIndex() != 7 {
		t.Fatalf("StepIndex = %d, want 7", a.StepIndex())
	}
}

func TestBudgetClampsStepsAndDropsExcess(t *testing.T) {
	a := newAccumulator(t, impl.Config{StepTicks: 10, MaxStepsPerFrame: 3, MaxHistory: 8})
	plan := mustAdvance(t, a, 1, 45)
	if len(plan.Steps) != 3 || plan.DroppedSteps != 1 || plan.RemainderTicks != 5 {
		t.Fatalf("plan = %+v, want three steps, one dropped and remainder 5", plan)
	}
	if a.StepIndex() != 3 || a.PendingTicks() != 5 {
		t.Fatalf("clock = step %d pending %d, want 3/5", a.StepIndex(), a.PendingTicks())
	}
	if stats := a.Stats(); stats.Steps != 3 || stats.DroppedSteps != 1 {
		t.Fatalf("stats = %+v, want three steps and one dropped", stats)
	}
}

func TestRemainderStaysBelowStep(t *testing.T) {
	a := newAccumulator(t, impl.Config{StepTicks: 10, MaxStepsPerFrame: 4, MaxHistory: 8})
	deltas := []int64{7, 13, 1, 29, 3}
	for i, delta := range deltas {
		plan := mustAdvance(t, a, int64(i+1), delta)
		if plan.RemainderTicks >= 10 || plan.RemainderTicks < 0 {
			t.Fatalf("remainder after delta %d = %d, want [0,10)", delta, plan.RemainderTicks)
		}
		if plan.RemainderTicks != a.PendingTicks() {
			t.Fatalf("plan remainder = %d, pending = %d", plan.RemainderTicks, a.PendingTicks())
		}
	}
}

func TestPlanHistoryIsBounded(t *testing.T) {
	a := newAccumulator(t, impl.Config{StepTicks: 10, MaxStepsPerFrame: 4, MaxHistory: 2})
	for frame := int64(1); frame <= 3; frame++ {
		mustAdvance(t, a, frame, 10)
	}
	if _, ok := a.PlanByFrame(1); ok {
		t.Fatal("oldest plan was not evicted")
	}
	second, ok := a.PlanByFrame(2)
	if !ok || second.FrameID != 2 {
		t.Fatalf("plan 2 = %+v/%v, want frame 2", second, ok)
	}
	third, ok := a.PlanByFrame(3)
	if !ok || third.FrameID != 3 || len(third.Steps) != 1 {
		t.Fatalf("plan 3 = %+v/%v, want frame 3 with one step", third, ok)
	}
}

func TestSetStepTicksAppliesToNextFrame(t *testing.T) {
	a := newAccumulator(t, impl.Config{StepTicks: 10, MaxStepsPerFrame: 4, MaxHistory: 8})
	first := mustAdvance(t, a, 1, 15)
	if len(first.Steps) != 1 || first.RemainderTicks != 5 {
		t.Fatalf("first plan = %+v, want one step and remainder 5", first)
	}
	if err := a.SetStepTicks(20); err != nil {
		t.Fatalf("SetStepTicks failed: %v", err)
	}
	if a.Config().StepTicks != 20 || a.PendingTicks() != 5 {
		t.Fatalf("after change: step %d pending %d, want 20/5", a.Config().StepTicks, a.PendingTicks())
	}
	second := mustAdvance(t, a, 2, 30)
	if len(second.Steps) != 1 || second.RemainderTicks != 15 {
		t.Fatalf("second plan = %+v, want one step and remainder 15", second)
	}
	if second.Steps[0].Index != 2 || second.Steps[0].SimTick != 40 {
		t.Fatalf("second step = %+v, want index 2 at simulated tick 40", second.Steps[0])
	}
	if err := a.SetStepTicks(0); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("invalid step error = %v, want ErrInvalidConfig", err)
	}
	if err := a.SetMaxStepsPerFrame(0); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("invalid budget error = %v, want ErrInvalidConfig", err)
	}
}

func TestResetClearsClockAndHistory(t *testing.T) {
	a := newAccumulator(t, impl.Config{StepTicks: 10, MaxStepsPerFrame: 4, MaxHistory: 8})
	mustAdvance(t, a, 1, 35)
	a.Reset()
	if a.PendingTicks() != 0 || a.StepIndex() != 0 || a.LastFrame() != 0 || a.Phase() != impl.PhaseIdle {
		t.Fatalf("clock after reset = pending %d step %d frame %d phase %v, want all zero", a.PendingTicks(), a.StepIndex(), a.LastFrame(), a.Phase())
	}
	if _, ok := a.PlanByFrame(1); ok {
		t.Fatal("reset kept the frame history")
	}
	if stats := a.Stats(); stats != (impl.AccumulatorStats{}) {
		t.Fatalf("stats after reset = %+v, want zero", stats)
	}
	plan := mustAdvance(t, a, 1, 10)
	if len(plan.Steps) != 1 || plan.Steps[0].Index != 1 {
		t.Fatalf("plan after reset = %+v, want a fresh step index 1", plan)
	}
}

func TestStatsCountAcceptedAndRejectedFrames(t *testing.T) {
	a := newAccumulator(t, impl.Config{StepTicks: 10, MaxStepsPerFrame: 5, MaxHistory: 8})
	mustAdvance(t, a, 1, 30)
	mustAdvance(t, a, 2, 5)
	if _, err := a.Advance(3, -1); !errors.Is(err, impl.ErrInvalidDelta) {
		t.Fatalf("negative delta error = %v, want ErrInvalidDelta", err)
	}
	mustAdvance(t, a, 3, 15)
	stats := a.Stats()
	if stats.Frames != 3 || stats.Steps != 5 || stats.RejectedFrames != 1 || stats.DroppedSteps != 0 || stats.PendingTicks != 0 {
		t.Fatalf("stats = %+v, want frames 3, steps 5, rejections 1, dropped 0, pending 0", stats)
	}
}

func TestConcurrentAdvanceHasSingleFrameWinner(t *testing.T) {
	a := newAccumulator(t, impl.Config{StepTicks: 10, MaxStepsPerFrame: 4, MaxHistory: 8})
	const workers = 16
	var wg sync.WaitGroup
	results := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := a.Advance(2, 10)
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	accepted := 0
	for err := range results {
		switch {
		case err == nil:
			accepted++
		case errors.Is(err, impl.ErrFrameOrder):
		default:
			t.Fatalf("unexpected concurrent advance error = %v", err)
		}
	}
	if accepted != 1 {
		t.Fatalf("accepted advances = %d, want 1", accepted)
	}
	if a.StepIndex() != 1 || a.LastFrame() != 2 {
		t.Fatalf("clock = step %d frame %d, want 1/2", a.StepIndex(), a.LastFrame())
	}
	if stats := a.Stats(); stats.Frames != 1 || stats.RejectedFrames != workers-1 {
		t.Fatalf("stats = %+v, want one frame and %d rejections", stats, workers-1)
	}
}

func TestSnapshotRestorePreservesClock(t *testing.T) {
	a := newAccumulator(t, impl.Config{StepTicks: 10, MaxStepsPerFrame: 4, MaxHistory: 8})
	mustAdvance(t, a, 1, 25)
	mustAdvance(t, a, 2, 7)
	before := a.Stats()
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newAccumulator(t, impl.Config{StepTicks: 5, MaxStepsPerFrame: 2, MaxHistory: 2})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != a.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), a.Config())
	}
	if restored.Stats() != before || restored.PendingTicks() != a.PendingTicks() || restored.StepIndex() != a.StepIndex() || restored.LastFrame() != 2 {
		t.Fatalf("restored clock = %+v pending %d step %d frame %d, want %+v pending %d step %d frame 2", restored.Stats(), restored.PendingTicks(), restored.StepIndex(), restored.LastFrame(), before, a.PendingTicks(), a.StepIndex())
	}
	if plan, ok := restored.PlanByFrame(1); !ok || len(plan.Steps) != 2 {
		t.Fatalf("restored plan 1 = %+v/%v, want two steps", plan, ok)
	}
	next := mustAdvance(t, restored, 3, 20)
	if len(next.Steps) != 2 || next.Steps[0].Index != 3 {
		t.Fatalf("next plan = %+v, want two steps starting at index 3", next)
	}
}

func TestRestoreRejectsMalformedAndKeepsClock(t *testing.T) {
	a := newAccumulator(t, impl.Config{StepTicks: 10, MaxStepsPerFrame: 4, MaxHistory: 8})
	mustAdvance(t, a, 1, 25)
	before := a.Stats()
	if err := a.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := a.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if a.Stats() != before || a.LastFrame() != 1 || a.PendingTicks() != 5 {
		t.Fatalf("clock after rejected restore = %+v frame %d pending %d, want %+v frame 1 pending 5", a.Stats(), a.LastFrame(), a.PendingTicks(), before)
	}
}
