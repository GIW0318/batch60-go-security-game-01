package task

import (
	"errors"
	"testing"

	impl "gsb/batch60-go-game-render-01"
)

func newScheduler(maxPasses int) *impl.RenderGraphScheduler {
	return impl.NewRenderGraphScheduler(impl.GraphConfig{MaxPasses: maxPasses})
}

func mustRegisterPass(t *testing.T, s *impl.RenderGraphScheduler, id string, optional bool, deps ...string) {
	t.Helper()
	if err := s.RegisterPass(impl.PassSpec{PassID: id, DependsOn: deps, Optional: optional}); err != nil {
		t.Fatalf("RegisterPass(%q) failed: %v", id, err)
	}
}

func TestRegisterPassValidatesSpec(t *testing.T) {
	s := newScheduler(8)
	if err := s.RegisterPass(impl.PassSpec{PassID: " "}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank pass error = %v, want ErrInvalidRequest", err)
	}
	if err := s.RegisterPass(impl.PassSpec{PassID: "a", DependsOn: []string{""}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank dependency error = %v, want ErrInvalidRequest", err)
	}
	if err := s.RegisterPass(impl.PassSpec{PassID: "a", DependsOn: []string{"b", "b"}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("duplicate dependency error = %v, want ErrInvalidRequest", err)
	}
	if err := s.RegisterPass(impl.PassSpec{PassID: "a", DependsOn: []string{"a"}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("self dependency error = %v, want ErrInvalidRequest", err)
	}
	mustRegisterPass(t, s, "a", false)
	if err := s.RegisterPass(impl.PassSpec{PassID: "a"}); !errors.Is(err, impl.ErrPassExists) {
		t.Fatalf("duplicate pass error = %v, want ErrPassExists", err)
	}
}

func TestRegisterPassAllowsForwardDependency(t *testing.T) {
	s := newScheduler(8)
	mustRegisterPass(t, s, "a", false, "b")
	if err := s.Validate(); !errors.Is(err, impl.ErrPassUnknown) {
		t.Fatalf("Validate with unregistered dependency = %v, want ErrPassUnknown", err)
	}
	mustRegisterPass(t, s, "b", false)
	if err := s.Validate(); err != nil {
		t.Fatalf("Validate after dependency registration failed: %v", err)
	}
	order, err := s.Plan()
	if err != nil || len(order) != 2 || order[0] != "b" || order[1] != "a" {
		t.Fatalf("Plan = %v/%v, want [b a]", order, err)
	}
}

func TestMaxPassesLimit(t *testing.T) {
	s := newScheduler(2)
	mustRegisterPass(t, s, "a", false)
	mustRegisterPass(t, s, "b", false)
	if err := s.RegisterPass(impl.PassSpec{PassID: "c"}); !errors.Is(err, impl.ErrLimitExceeded) {
		t.Fatalf("third pass error = %v, want ErrLimitExceeded", err)
	}
	unbounded := newScheduler(0)
	mustRegisterPass(t, unbounded, "a", false)
	mustRegisterPass(t, unbounded, "b", false)
	mustRegisterPass(t, unbounded, "c", false)
	if stats := unbounded.Stats(); stats.Passes != 3 {
		t.Fatalf("unbounded pass count = %d, want 3", stats.Passes)
	}
}

func TestStateReadiness(t *testing.T) {
	s := newScheduler(8)
	mustRegisterPass(t, s, "root", false)
	mustRegisterPass(t, s, "child", false, "root")
	root, err := s.State("root")
	if err != nil {
		t.Fatalf("State root failed: %v", err)
	}
	if root.Status != impl.PassReady || root.Frame != 0 {
		t.Fatalf("root state = %+v, want ready at frame 0", root)
	}
	child, err := s.State("child")
	if err != nil {
		t.Fatalf("State child failed: %v", err)
	}
	if child.Status != impl.PassPending {
		t.Fatalf("child state = %+v, want pending", child)
	}
	if _, err := s.State("ghost"); !errors.Is(err, impl.ErrPassUnknown) {
		t.Fatalf("unknown state error = %v, want ErrPassUnknown", err)
	}
}

func TestRunPassRequiresReady(t *testing.T) {
	s := newScheduler(8)
	mustRegisterPass(t, s, "root", false)
	mustRegisterPass(t, s, "child", false, "root")
	if err := s.RunPass("child"); !errors.Is(err, impl.ErrPassNotReady) {
		t.Fatalf("run dependent error = %v, want ErrPassNotReady", err)
	}
	if err := s.RunPass("root"); err != nil {
		t.Fatalf("run root failed: %v", err)
	}
	state, err := s.State("root")
	if err != nil || state.Status != impl.PassDone {
		t.Fatalf("root state = %+v/%v, want done", state, err)
	}
	if err := s.RunPass("root"); !errors.Is(err, impl.ErrPassState) {
		t.Fatalf("second run error = %v, want ErrPassState", err)
	}
}

func TestRunPassRecordsFrame(t *testing.T) {
	s := newScheduler(8)
	if err := s.SetFrame(3); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	mustRegisterPass(t, s, "a", false)
	if err := s.RunPass("ghost"); !errors.Is(err, impl.ErrPassUnknown) {
		t.Fatalf("unknown pass run error = %v, want ErrPassUnknown", err)
	}
	if err := s.RunPass("a"); err != nil {
		t.Fatalf("run a failed: %v", err)
	}
	state, err := s.State("a")
	if err != nil || state.Frame != 3 {
		t.Fatalf("run state = %+v/%v, want frame 3", state, err)
	}
	if stats := s.Stats(); stats.Done != 1 {
		t.Fatalf("done count = %d, want 1", stats.Done)
	}
}

func TestPlanOrdersDiamondGraph(t *testing.T) {
	s := newScheduler(8)
	mustRegisterPass(t, s, "a", false)
	mustRegisterPass(t, s, "b", false, "a")
	mustRegisterPass(t, s, "c", false, "a")
	mustRegisterPass(t, s, "d", false, "b", "c")
	order, err := s.Plan()
	if err != nil {
		t.Fatalf("Plan failed: %v", err)
	}
	want := []string{"a", "b", "c", "d"}
	if len(order) != len(want) {
		t.Fatalf("Plan = %v, want %v", order, want)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("Plan = %v, want %v", order, want)
		}
	}
}

func TestPlanOrdersForwardRegistrations(t *testing.T) {
	s := newScheduler(8)
	mustRegisterPass(t, s, "c", false, "b")
	mustRegisterPass(t, s, "b", false, "a")
	mustRegisterPass(t, s, "a", false)
	order, err := s.Plan()
	if err != nil {
		t.Fatalf("Plan failed: %v", err)
	}
	want := []string{"a", "b", "c"}
	for i := range want {
		if i >= len(order) || order[i] != want[i] {
			t.Fatalf("Plan = %v, want %v", order, want)
		}
	}
}

func TestValidateAcceptsAcyclicGraph(t *testing.T) {
	s := newScheduler(8)
	mustRegisterPass(t, s, "a", false)
	mustRegisterPass(t, s, "b", false, "a")
	if err := s.Validate(); err != nil {
		t.Fatalf("Validate failed: %v", err)
	}
	order, err := s.Plan()
	if err != nil || len(order) != 2 {
		t.Fatalf("Plan = %v/%v, want two passes", order, err)
	}
}

func TestSkipPassRejectsRequiredAndUnknown(t *testing.T) {
	s := newScheduler(8)
	mustRegisterPass(t, s, "required", false)
	mustRegisterPass(t, s, "optional", true)
	if err := s.SkipPass("required"); !errors.Is(err, impl.ErrNotOptional) {
		t.Fatalf("skip required error = %v, want ErrNotOptional", err)
	}
	if err := s.SkipPass("ghost"); !errors.Is(err, impl.ErrPassUnknown) {
		t.Fatalf("skip unknown error = %v, want ErrPassUnknown", err)
	}
	if err := s.SkipPass("optional"); err != nil {
		t.Fatalf("skip optional failed: %v", err)
	}
	state, err := s.State("optional")
	if err != nil || state.Status != impl.PassSkipped {
		t.Fatalf("optional state = %+v/%v, want skipped", state, err)
	}
}

func TestSkipOptionalCountsInStats(t *testing.T) {
	s := newScheduler(8)
	mustRegisterPass(t, s, "optional", true)
	if err := s.SkipPass("optional"); err != nil {
		t.Fatalf("SkipPass failed: %v", err)
	}
	stats := s.Stats()
	if stats.Passes != 1 || stats.Skipped != 1 || stats.Ready != 0 || stats.Done != 0 {
		t.Fatalf("stats after skip = %+v, want one skipped pass", stats)
	}
}

func TestExecuteRunsAllPassesInPlanOrder(t *testing.T) {
	s := newScheduler(8)
	mustRegisterPass(t, s, "a", false)
	mustRegisterPass(t, s, "b", false, "a")
	mustRegisterPass(t, s, "c", false, "a")
	mustRegisterPass(t, s, "d", false, "b", "c")
	executed, err := s.Execute()
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}
	want := []string{"a", "b", "c", "d"}
	for i := range want {
		if i >= len(executed) || executed[i] != want[i] {
			t.Fatalf("Execute = %v, want %v", executed, want)
		}
	}
	stats := s.Stats()
	if stats.Done != 4 || stats.Pending != 0 || stats.Ready != 0 {
		t.Fatalf("stats after execute = %+v, want four done passes", stats)
	}
	if _, err := s.Execute(); !errors.Is(err, impl.ErrPassState) {
		t.Fatalf("second execute error = %v, want ErrPassState", err)
	}
}

func TestExecuteIsAtomicWhenPassAlreadyDone(t *testing.T) {
	s := newScheduler(8)
	mustRegisterPass(t, s, "a", false)
	mustRegisterPass(t, s, "b", false)
	if err := s.RunPass("a"); err != nil {
		t.Fatalf("RunPass failed: %v", err)
	}
	if _, err := s.Execute(); !errors.Is(err, impl.ErrPassState) {
		t.Fatalf("Execute with done pass error = %v, want ErrPassState", err)
	}
	state, err := s.State("b")
	if err != nil || state.Status != impl.PassPending {
		t.Fatalf("b state after aborted execute = %+v/%v, want pending", state, err)
	}
	stats := s.Stats()
	if stats.Done != 1 || stats.Pending != 1 {
		t.Fatalf("stats after aborted execute = %+v, want one done and one pending", stats)
	}
}

func TestSetFrameResetsAndRejectsBackwardFrames(t *testing.T) {
	s := newScheduler(8)
	if err := s.SetFrame(2); err != nil {
		t.Fatalf("SetFrame 2 failed: %v", err)
	}
	mustRegisterPass(t, s, "a", false)
	if err := s.RunPass("a"); err != nil {
		t.Fatalf("RunPass failed: %v", err)
	}
	if err := s.SetFrame(1); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("backward frame error = %v, want ErrFrameOrder", err)
	}
	if err := s.SetFrame(2); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("same frame error = %v, want ErrFrameOrder", err)
	}
	if err := s.SetFrame(3); err != nil {
		t.Fatalf("forward frame failed: %v", err)
	}
	state, err := s.State("a")
	if err != nil || state.Status != impl.PassPending || state.Frame != 3 {
		t.Fatalf("state after new frame = %+v/%v, want pending at frame 3", state, err)
	}
}

func TestSnapshotRestorePreservesScheduler(t *testing.T) {
	s := newScheduler(8)
	if err := s.SetFrame(4); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	mustRegisterPass(t, s, "a", false)
	mustRegisterPass(t, s, "b", false, "a")
	if err := s.RunPass("a"); err != nil {
		t.Fatalf("RunPass failed: %v", err)
	}
	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newScheduler(8)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	state, err := restored.State("a")
	if err != nil || state.Status != impl.PassDone || state.Frame != 4 {
		t.Fatalf("restored a state = %+v/%v, want done at frame 4", state, err)
	}
	child, err := restored.State("b")
	if err != nil || child.Status != impl.PassReady {
		t.Fatalf("restored b state = %+v/%v, want ready", child, err)
	}
	if err := restored.Restore([]byte("broken")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if state, err := restored.State("a"); err != nil || state.Status != impl.PassDone {
		t.Fatalf("state after bad restore = %+v/%v, want done", state, err)
	}
	if err := restored.SetFrame(4); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("frame after restore error = %v, want ErrFrameOrder", err)
	}
	if err := restored.SetFrame(5); err != nil {
		t.Fatalf("SetFrame 5 failed: %v", err)
	}
	executed, err := restored.Execute()
	if err != nil || len(executed) != 2 {
		t.Fatalf("Execute after restore = %v/%v, want two passes", executed, err)
	}
}
