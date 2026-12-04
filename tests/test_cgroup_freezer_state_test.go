package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch60-go-safety-sys-08"
)

func newFreezer(maxCgroups, maxTasks int) *impl.CgroupFreezerState {
	return impl.NewCgroupFreezerState(impl.FreezerConfig{MaxCgroups: maxCgroups, MaxTasks: maxTasks})
}

func mustCgroup(t *testing.T, f *impl.CgroupFreezerState, path, parent string) {
	t.Helper()
	if err := f.CreateCgroup(path, parent); err != nil {
		t.Fatalf("CreateCgroup(%q, %q) failed: %v", path, parent, err)
	}
}

func mustTask(t *testing.T, f *impl.CgroupFreezerState, cgroup, taskID string) {
	t.Helper()
	if err := f.AttachTask(cgroup, taskID); err != nil {
		t.Fatalf("AttachTask(%q, %q) failed: %v", cgroup, taskID, err)
	}
}

func mustFreeze(t *testing.T, f *impl.CgroupFreezerState, path string) {
	t.Helper()
	if err := f.Freeze(path); err != nil {
		t.Fatalf("Freeze(%q) failed: %v", path, err)
	}
}

func mustFreezeTask(t *testing.T, f *impl.CgroupFreezerState, taskID string) {
	t.Helper()
	if err := f.FreezeTask(taskID); err != nil {
		t.Fatalf("FreezeTask(%q) failed: %v", taskID, err)
	}
}

func mustState(t *testing.T, f *impl.CgroupFreezerState, path string) impl.CgroupInfo {
	t.Helper()
	info, err := f.State(path)
	if err != nil {
		t.Fatalf("State(%q) failed: %v", path, err)
	}
	return info
}

func TestRootCgroupExistsAndCannotBeRemoved(t *testing.T) {
	f := newFreezer(8, 8)
	root := mustState(t, f, "/")
	if root.State != impl.FreezerThawed || root.Parent != "" {
		t.Fatalf("root info = %+v, want a thawed root without parent", root)
	}
	if err := f.RemoveCgroup("/"); !errors.Is(err, impl.ErrRootCgroup) {
		t.Fatalf("remove root error = %v, want ErrRootCgroup", err)
	}
	if err := f.CreateCgroup("/", ""); !errors.Is(err, impl.ErrCgroupExists) {
		t.Fatalf("create root error = %v, want ErrCgroupExists", err)
	}
}

func TestCreateCgroupValidatesParentAndDuplicates(t *testing.T) {
	f := newFreezer(8, 8)
	if err := f.CreateCgroup("relative", "/"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("relative path error = %v, want ErrInvalidRequest", err)
	}
	if err := f.CreateCgroup("/a", "/missing"); !errors.Is(err, impl.ErrCgroupNotFound) {
		t.Fatalf("missing parent error = %v, want ErrCgroupNotFound", err)
	}
	mustCgroup(t, f, "/a", "/")
	if err := f.CreateCgroup("/a", "/"); !errors.Is(err, impl.ErrCgroupExists) {
		t.Fatalf("duplicate cgroup error = %v, want ErrCgroupExists", err)
	}
	if err := f.CreateCgroup("/a/b", "/"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("mismatched parent error = %v, want ErrInvalidRequest", err)
	}
	if err := f.CreateCgroup("/a/", "/a"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("trailing slash error = %v, want ErrInvalidRequest", err)
	}
	if err := f.CreateCgroup("/a//b", "/a"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty segment error = %v, want ErrInvalidRequest", err)
	}
	mustCgroup(t, f, "/a/b", "/a")
}

func TestCreateCgroupEnforcesBudget(t *testing.T) {
	f := newFreezer(3, 8)
	mustCgroup(t, f, "/a", "/")
	mustCgroup(t, f, "/b", "/")
	if err := f.CreateCgroup("/c", "/"); !errors.Is(err, impl.ErrCgroupBudget) {
		t.Fatalf("root child over budget error = %v, want ErrCgroupBudget", err)
	}
	if err := f.CreateCgroup("/a/x", "/a"); !errors.Is(err, impl.ErrCgroupBudget) {
		t.Fatalf("nested child over budget error = %v, want ErrCgroupBudget", err)
	}
	if stats := f.Stats(); stats.Cgroups != 3 || stats.Thawed != 3 {
		t.Fatalf("stats = %+v, want three thawed cgroups", stats)
	}
}

func TestAttachTaskRequiresThawedCgroupAndUniqueTask(t *testing.T) {
	f := newFreezer(8, 8)
	mustCgroup(t, f, "/a", "/")
	mustCgroup(t, f, "/b", "/")
	if err := f.AttachTask("/missing", "task-1"); !errors.Is(err, impl.ErrCgroupNotFound) {
		t.Fatalf("unknown cgroup error = %v, want ErrCgroupNotFound", err)
	}
	if err := f.AttachTask("/a", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank task error = %v, want ErrInvalidRequest", err)
	}
	mustTask(t, f, "/a", "task-1")
	if err := f.AttachTask("/a", "task-1"); err != nil {
		t.Fatalf("idempotent attach failed: %v", err)
	}
	if err := f.AttachTask("/b", "task-1"); !errors.Is(err, impl.ErrTaskExists) {
		t.Fatalf("second cgroup attach error = %v, want ErrTaskExists", err)
	}
	task, err := f.TaskState("task-1")
	if err != nil {
		t.Fatalf("TaskState failed: %v", err)
	}
	if task.Cgroup != "/a" || task.Frozen {
		t.Fatalf("task state = %+v, want task-1 at /a and thawed", task)
	}
	if info := mustState(t, f, "/a"); info.Tasks != 1 || info.FrozenTasks != 0 {
		t.Fatalf("cgroup info = %+v, want one thawed task", info)
	}
}

func TestAttachTaskEnforcesBudgetAndDetachRules(t *testing.T) {
	f := newFreezer(8, 1)
	mustCgroup(t, f, "/a", "/")
	mustCgroup(t, f, "/b", "/")
	mustTask(t, f, "/a", "task-1")
	if err := f.AttachTask("/a", "task-2"); !errors.Is(err, impl.ErrTaskBudget) {
		t.Fatalf("task over budget error = %v, want ErrTaskBudget", err)
	}
	if err := f.DetachTask("task-ghost"); !errors.Is(err, impl.ErrTaskNotFound) {
		t.Fatalf("unknown detach error = %v, want ErrTaskNotFound", err)
	}
	if err := f.DetachTask("task-1"); err != nil {
		t.Fatalf("DetachTask failed: %v", err)
	}
	mustTask(t, f, "/b", "task-1")

	frozen := newFreezer(8, 8)
	mustCgroup(t, frozen, "/c", "/")
	mustTask(t, frozen, "/c", "task-3")
	mustFreeze(t, frozen, "/c")
	if err := frozen.AttachTask("/c", "task-4"); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("attach during freeze error = %v, want ErrInvalidState", err)
	}
	if err := frozen.DetachTask("task-3"); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("detach during freeze error = %v, want ErrInvalidState", err)
	}
}

func TestFreezeStartsFreezingAndCountsTasks(t *testing.T) {
	f := newFreezer(8, 8)
	mustCgroup(t, f, "/a", "/")
	mustTask(t, f, "/a", "task-1")
	mustTask(t, f, "/a", "task-2")
	mustFreeze(t, f, "/a")
	info := mustState(t, f, "/a")
	if info.State != impl.FreezerFreezing || info.Tasks != 2 || info.FrozenTasks != 0 {
		t.Fatalf("info after Freeze = %+v, want freezing with two thawed tasks", info)
	}
	if err := f.Freeze("/a"); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("second freeze error = %v, want ErrInvalidState", err)
	}
	stats := f.Stats()
	if stats.Cgroups != 2 || stats.Thawed != 1 || stats.Freezing != 1 || stats.Frozen != 0 {
		t.Fatalf("stats after Freeze = %+v, want one thawed and one freezing", stats)
	}
	if stats.Tasks != 2 || stats.FrozenTasks != 0 || stats.FreezeCalls != 1 {
		t.Fatalf("task stats after Freeze = %+v, want two thawed tasks and one request", stats)
	}
}

func TestFreezeTaskCompletesCgroup(t *testing.T) {
	f := newFreezer(8, 8)
	mustCgroup(t, f, "/a", "/")
	mustTask(t, f, "/a", "task-1")
	mustTask(t, f, "/a", "task-2")
	mustFreeze(t, f, "/a")
	mustFreezeTask(t, f, "task-1")
	if info := mustState(t, f, "/a"); info.State != impl.FreezerFreezing || info.FrozenTasks != 1 {
		t.Fatalf("info after first ack = %+v, want still freezing with one frozen task", info)
	}
	mustFreezeTask(t, f, "task-1")
	mustFreezeTask(t, f, "task-2")
	info := mustState(t, f, "/a")
	if info.State != impl.FreezerFrozen || info.FrozenTasks != 2 {
		t.Fatalf("info after all acks = %+v, want frozen with two frozen tasks", info)
	}
	task, err := f.TaskState("task-1")
	if err != nil || !task.Frozen {
		t.Fatalf("TaskState = %+v/%v, want a frozen task", task, err)
	}
	if err := f.FreezeTask("task-ghost"); !errors.Is(err, impl.ErrTaskNotFound) {
		t.Fatalf("unknown task ack error = %v, want ErrTaskNotFound", err)
	}
	if stats := f.Stats(); stats.Frozen != 1 || stats.FrozenTasks != 2 {
		t.Fatalf("stats after completion = %+v, want one frozen cgroup and two frozen tasks", stats)
	}
}

func TestFreezeRejectsEmptySubtree(t *testing.T) {
	f := newFreezer(8, 8)
	mustCgroup(t, f, "/a", "/")
	mustCgroup(t, f, "/a/b", "/a")
	if err := f.Freeze("/a"); !errors.Is(err, impl.ErrNoTasks) {
		t.Fatalf("empty subtree freeze error = %v, want ErrNoTasks", err)
	}
	if info := mustState(t, f, "/a"); info.State != impl.FreezerThawed {
		t.Fatalf("info after rejected freeze = %+v, want thawed", info)
	}
	if stats := f.Stats(); stats.FreezeCalls != 0 {
		t.Fatalf("freeze calls = %d, want 0", stats.FreezeCalls)
	}
}

func TestFreezeTaskRequiresActiveFreeze(t *testing.T) {
	f := newFreezer(8, 8)
	mustCgroup(t, f, "/a", "/")
	mustCgroup(t, f, "/b", "/")
	mustTask(t, f, "/a", "task-1")
	mustTask(t, f, "/b", "task-2")
	if err := f.FreezeTask("task-1"); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("ack without freeze error = %v, want ErrInvalidState", err)
	}
	if err := f.FreezeTask("task-ghost"); !errors.Is(err, impl.ErrTaskNotFound) {
		t.Fatalf("unknown task error = %v, want ErrTaskNotFound", err)
	}
	mustFreeze(t, f, "/a")
	mustFreezeTask(t, f, "task-1")
	if info := mustState(t, f, "/a"); info.State != impl.FreezerFrozen {
		t.Fatalf("frozen cgroup info = %+v, want frozen", info)
	}
	if err := f.FreezeTask("task-2"); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("ack for thawed subtree error = %v, want ErrInvalidState", err)
	}
}

func TestThawResetsStatesAndTasks(t *testing.T) {
	f := newFreezer(8, 8)
	mustCgroup(t, f, "/a", "/")
	mustTask(t, f, "/a", "task-1")
	mustFreeze(t, f, "/a")
	mustFreezeTask(t, f, "task-1")
	if err := f.Thaw("/a"); err != nil {
		t.Fatalf("Thaw failed: %v", err)
	}
	if info := mustState(t, f, "/a"); info.State != impl.FreezerThawed || info.FrozenTasks != 0 {
		t.Fatalf("info after thaw = %+v, want thawed without frozen tasks", info)
	}
	task, err := f.TaskState("task-1")
	if err != nil || task.Frozen {
		t.Fatalf("TaskState after thaw = %+v/%v, want thawed task", task, err)
	}
	if err := f.Thaw("/a"); err != nil {
		t.Fatalf("idempotent Thaw failed: %v", err)
	}
	if stats := f.Stats(); stats.FreezeCalls != 1 || stats.ThawCalls != 1 {
		t.Fatalf("stats after thaw = %+v, want one freeze and one thaw request", stats)
	}
}

func TestThawRejectsFrozenAncestor(t *testing.T) {
	f := newFreezer(8, 8)
	mustCgroup(t, f, "/a", "/")
	mustCgroup(t, f, "/a/b", "/a")
	mustTask(t, f, "/a/b", "task-1")
	mustFreeze(t, f, "/a")
	mustFreezeTask(t, f, "task-1")
	if info := mustState(t, f, "/a/b"); info.State != impl.FreezerFrozen {
		t.Fatalf("child info = %+v, want frozen child", info)
	}
	if err := f.Thaw("/a/b"); !errors.Is(err, impl.ErrAncestorFrozen) {
		t.Fatalf("child thaw error = %v, want ErrAncestorFrozen", err)
	}
	if err := f.Thaw("/a"); err != nil {
		t.Fatalf("ancestor thaw failed: %v", err)
	}
	if info := mustState(t, f, "/a/b"); info.State != impl.FreezerThawed {
		t.Fatalf("child after ancestor thaw = %+v, want thawed", info)
	}
	task, err := f.TaskState("task-1")
	if err != nil || task.Frozen {
		t.Fatalf("task after ancestor thaw = %+v/%v, want thawed", task, err)
	}
}

func TestConcurrentFreezeTaskHasOneTerminalState(t *testing.T) {
	f := newFreezer(8, 8)
	mustCgroup(t, f, "/a", "/")
	mustTask(t, f, "/a", "task-1")
	mustFreeze(t, f, "/a")

	const workers = 32
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- f.FreezeTask("task-1")
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent ack error = %v, want nil", err)
		}
	}
	info := mustState(t, f, "/a")
	if info.State != impl.FreezerFrozen || info.FrozenTasks != 1 {
		t.Fatalf("info after concurrent acks = %+v, want frozen with one frozen task", info)
	}
	if stats := f.Stats(); stats.FrozenTasks != 1 || stats.Frozen != 1 {
		t.Fatalf("stats after concurrent acks = %+v, want one frozen task", stats)
	}
}

func TestSnapshotRestorePreservesStates(t *testing.T) {
	f := newFreezer(8, 8)
	mustCgroup(t, f, "/a", "/")
	mustCgroup(t, f, "/b", "/")
	mustTask(t, f, "/a", "task-1")
	mustTask(t, f, "/b", "task-2")
	mustFreeze(t, f, "/a")
	mustFreezeTask(t, f, "task-1")
	mustFreeze(t, f, "/b")
	data, err := f.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newFreezer(8, 8)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if info := mustState(t, restored, "/a"); info.State != impl.FreezerFrozen {
		t.Fatalf("restored /a = %+v, want frozen", info)
	}
	if info := mustState(t, restored, "/b"); info.State != impl.FreezerFreezing {
		t.Fatalf("restored /b = %+v, want freezing", info)
	}
	task, err := restored.TaskState("task-2")
	if err != nil || task.Frozen {
		t.Fatalf("restored task-2 = %+v/%v, want thawed", task, err)
	}
	if restored.Stats() != f.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), f.Stats())
	}
	mustFreezeTask(t, restored, "task-2")
	if info := mustState(t, restored, "/b"); info.State != impl.FreezerFrozen {
		t.Fatalf("restored /b after ack = %+v, want frozen", info)
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	f := newFreezer(8, 8)
	mustCgroup(t, f, "/a", "/")
	mustTask(t, f, "/a", "task-1")
	before := f.Stats()
	if err := f.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := f.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if after := f.Stats(); after != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", after, before)
	}
	if info := mustState(t, f, "/a"); info.State != impl.FreezerThawed || info.Tasks != 1 {
		t.Fatalf("info after bad restore = %+v, want unchanged cgroup", info)
	}
}

func TestRemoveCgroupRequiresEmptyAndThawed(t *testing.T) {
	f := newFreezer(8, 8)
	mustCgroup(t, f, "/a", "/")
	mustCgroup(t, f, "/a/b", "/a")
	if err := f.RemoveCgroup("/a"); !errors.Is(err, impl.ErrCgroupNotEmpty) {
		t.Fatalf("remove with child error = %v, want ErrCgroupNotEmpty", err)
	}
	if err := f.RemoveCgroup("/a/b"); err != nil {
		t.Fatalf("remove empty child failed: %v", err)
	}
	mustTask(t, f, "/a", "task-1")
	if err := f.RemoveCgroup("/a"); !errors.Is(err, impl.ErrCgroupNotEmpty) {
		t.Fatalf("remove with task error = %v, want ErrCgroupNotEmpty", err)
	}
	mustFreeze(t, f, "/a")
	if err := f.RemoveCgroup("/a"); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("remove freezing cgroup error = %v, want ErrInvalidState", err)
	}
	if err := f.Thaw("/a"); err != nil {
		t.Fatalf("Thaw failed: %v", err)
	}
	if err := f.DetachTask("task-1"); err != nil {
		t.Fatalf("DetachTask failed: %v", err)
	}
	if err := f.RemoveCgroup("/a"); err != nil {
		t.Fatalf("remove thawed empty cgroup failed: %v", err)
	}
	if _, err := f.State("/a"); !errors.Is(err, impl.ErrCgroupNotFound) {
		t.Fatalf("state after remove error = %v, want ErrCgroupNotFound", err)
	}
}
