package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch60-go-game-dev-07"
)

func newCraftBench(slots int) *impl.CraftSlotArbiter {
	return impl.NewCraftSlotArbiter(impl.CraftConfig{Slots: slots})
}

func mustMaterials(t *testing.T, a *impl.CraftSlotArbiter, playerID, kind string, qty int) {
	t.Helper()
	if err := a.AddMaterials(playerID, kind, qty); err != nil {
		t.Fatalf("AddMaterials(%q, %q, %d) failed: %v", playerID, kind, qty, err)
	}
}

func mustStartCraft(t *testing.T, a *impl.CraftSlotArbiter, playerID, recipe string, materials map[string]int) impl.CraftJob {
	t.Helper()
	job, err := a.StartCraft(playerID, recipe, materials)
	if err != nil {
		t.Fatalf("StartCraft(%q, %q, %v) failed: %v", playerID, recipe, materials, err)
	}
	return job
}

func TestStartCraftValidatesInputs(t *testing.T) {
	a := newCraftBench(2)
	if _, err := a.StartCraft(" ", "blade", map[string]int{"ore": 1}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank player error = %v, want ErrInvalidRequest", err)
	}
	if _, err := a.StartCraft("player-1", "", map[string]int{"ore": 1}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank recipe error = %v, want ErrInvalidRequest", err)
	}
	if _, err := a.StartCraft("player-1", "blade", nil); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("nil materials error = %v, want ErrInvalidRequest", err)
	}
	if _, err := a.StartCraft("player-1", "blade", map[string]int{}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty materials error = %v, want ErrInvalidRequest", err)
	}
	if _, err := a.StartCraft("player-1", "blade", map[string]int{"ore": 0}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero quantity error = %v, want ErrInvalidRequest", err)
	}
	if _, err := a.StartCraft("player-1", "blade", map[string]int{"ore": 3}); !errors.Is(err, impl.ErrMaterialsInsufficient) {
		t.Fatalf("no material error = %v, want ErrMaterialsInsufficient", err)
	}
	if stats := a.Stats(); stats.Jobs != 0 || stats.Running != 0 {
		t.Fatalf("stats after rejected starts = %+v, want no jobs", stats)
	}
}

func TestAddMaterialsValidatesAndAccumulates(t *testing.T) {
	a := newCraftBench(2)
	if err := a.AddMaterials(" ", "ore", 1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank player error = %v, want ErrInvalidRequest", err)
	}
	if err := a.AddMaterials("player-1", "", 1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank kind error = %v, want ErrInvalidRequest", err)
	}
	if err := a.AddMaterials("player-1", "ore", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero quantity error = %v, want ErrInvalidRequest", err)
	}
	if err := a.AddMaterials("player-1", "ore", -1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative quantity error = %v, want ErrInvalidRequest", err)
	}
	mustMaterials(t, a, "player-1", "ore", 3)
	mustMaterials(t, a, "player-1", "ore", 2)
	materials, err := a.Materials("player-1")
	if err != nil {
		t.Fatalf("Materials failed: %v", err)
	}
	if materials["ore"] != 5 {
		t.Fatalf("ore = %d, want 5", materials["ore"])
	}
	if _, err := a.Materials("player-ghost"); !errors.Is(err, impl.ErrPlayerNotFound) {
		t.Fatalf("unknown player materials error = %v, want ErrPlayerNotFound", err)
	}
}

func TestStartCraftReservesMaterialsAndSlot(t *testing.T) {
	a := newCraftBench(2)
	mustMaterials(t, a, "player-1", "ore", 10)
	job := mustStartCraft(t, a, "player-1", "blade", map[string]int{"ore": 3})
	if job.ID <= 0 || job.State != impl.CraftRunning || job.Slot != 0 {
		t.Fatalf("job = %+v, want a running job in slot 0", job)
	}
	if job.PlayerID != "player-1" || job.Recipe != "blade" || job.Materials["ore"] != 3 {
		t.Fatalf("job details = %+v, want player-1/blade with 3 ore", job)
	}
	materials, err := a.Materials("player-1")
	if err != nil {
		t.Fatalf("Materials failed: %v", err)
	}
	if materials["ore"] != 7 {
		t.Fatalf("remaining ore = %d, want 7", materials["ore"])
	}
	if free := a.FreeSlots(); free != 1 {
		t.Fatalf("free slots = %d, want 1", free)
	}
	looked, ok := a.Job(job.ID)
	if !ok || looked.Recipe != "blade" || looked.Slot != 0 {
		t.Fatalf("Job = %+v/%v, want the started job", looked, ok)
	}
}

func TestStartCraftInsufficientMaterialsChangesNothing(t *testing.T) {
	a := newCraftBench(2)
	mustMaterials(t, a, "player-1", "ore", 2)
	if _, err := a.StartCraft("player-1", "blade", map[string]int{"ore": 3}); !errors.Is(err, impl.ErrMaterialsInsufficient) {
		t.Fatalf("insufficient error = %v, want ErrMaterialsInsufficient", err)
	}
	materials, err := a.Materials("player-1")
	if err != nil {
		t.Fatalf("Materials failed: %v", err)
	}
	if materials["ore"] != 2 {
		t.Fatalf("ore after failed start = %d, want 2", materials["ore"])
	}
	if free := a.FreeSlots(); free != 2 {
		t.Fatalf("free slots after failed start = %d, want 2", free)
	}
	if stats := a.Stats(); stats.Jobs != 0 || stats.Running != 0 {
		t.Fatalf("stats after failed start = %+v, want no jobs", stats)
	}
}

func TestStartCraftAllocatesLowestFreeSlot(t *testing.T) {
	a := newCraftBench(3)
	mustMaterials(t, a, "player-1", "ore", 20)
	first := mustStartCraft(t, a, "player-1", "blade", map[string]int{"ore": 3})
	second := mustStartCraft(t, a, "player-1", "shield", map[string]int{"ore": 4})
	if first.Slot != 0 || second.Slot != 1 {
		t.Fatalf("slots = %d,%d, want 0,1", first.Slot, second.Slot)
	}
	if free := a.FreeSlots(); free != 1 {
		t.Fatalf("free slots = %d, want 1", free)
	}
}

func TestNoSlotAvailableLeavesMaterials(t *testing.T) {
	a := newCraftBench(1)
	mustMaterials(t, a, "player-1", "ore", 10)
	mustMaterials(t, a, "player-2", "ore", 10)
	mustStartCraft(t, a, "player-1", "blade", map[string]int{"ore": 5})
	if _, err := a.StartCraft("player-2", "shield", map[string]int{"ore": 5}); !errors.Is(err, impl.ErrNoSlotAvailable) {
		t.Fatalf("full bench error = %v, want ErrNoSlotAvailable", err)
	}
	materials, err := a.Materials("player-2")
	if err != nil {
		t.Fatalf("Materials failed: %v", err)
	}
	if materials["ore"] != 10 {
		t.Fatalf("second player ore = %d, want 10", materials["ore"])
	}
	if stats := a.Stats(); stats.Running != 1 || stats.FreeSlots != 0 {
		t.Fatalf("stats = %+v, want one running job and no free slot", stats)
	}
}

func TestCompleteConsumesMaterialsAndFreesSlot(t *testing.T) {
	a := newCraftBench(1)
	mustMaterials(t, a, "player-1", "ore", 4)
	job := mustStartCraft(t, a, "player-1", "blade", map[string]int{"ore": 3})
	completed, err := a.Complete(job.ID)
	if err != nil {
		t.Fatalf("Complete failed: %v", err)
	}
	if completed.State != impl.CraftCompleted {
		t.Fatalf("completed state = %v, want CraftCompleted", completed.State)
	}
	materials, err := a.Materials("player-1")
	if err != nil {
		t.Fatalf("Materials failed: %v", err)
	}
	if materials["ore"] != 1 {
		t.Fatalf("ore after complete = %d, want 1", materials["ore"])
	}
	if free := a.FreeSlots(); free != 1 {
		t.Fatalf("free slots after complete = %d, want 1", free)
	}
	if _, err := a.Complete(job.ID); !errors.Is(err, impl.ErrJobClosed) {
		t.Fatalf("second complete error = %v, want ErrJobClosed", err)
	}
	if _, err := a.Complete(99999); !errors.Is(err, impl.ErrJobNotFound) {
		t.Fatalf("unknown complete error = %v, want ErrJobNotFound", err)
	}
	if stats := a.Stats(); stats.Running != 0 || stats.Completed != 1 {
		t.Fatalf("stats = %+v, want one completed job", stats)
	}
}

func TestCancelReturnsReservedMaterials(t *testing.T) {
	a := newCraftBench(2)
	mustMaterials(t, a, "player-1", "ore", 5)
	mustMaterials(t, a, "player-1", "herb", 2)
	job := mustStartCraft(t, a, "player-1", "elixir", map[string]int{"ore": 3, "herb": 1})
	materials, err := a.Materials("player-1")
	if err != nil {
		t.Fatalf("Materials failed: %v", err)
	}
	if materials["ore"] != 2 || materials["herb"] != 1 {
		t.Fatalf("reserved materials = %+v, want ore 2 and herb 1", materials)
	}
	canceled, err := a.Cancel(job.ID)
	if err != nil {
		t.Fatalf("Cancel failed: %v", err)
	}
	if canceled.State != impl.CraftCanceled {
		t.Fatalf("canceled state = %v, want CraftCanceled", canceled.State)
	}
	materials, err = a.Materials("player-1")
	if err != nil {
		t.Fatalf("Materials failed: %v", err)
	}
	if materials["ore"] != 5 || materials["herb"] != 2 {
		t.Fatalf("returned materials = %+v, want ore 5 and herb 2", materials)
	}
	if stats := a.Stats(); stats.Canceled != 1 || stats.Running != 0 {
		t.Fatalf("stats = %+v, want one canceled job", stats)
	}
}

func TestCancelTwiceReturnsMaterialsOnce(t *testing.T) {
	a := newCraftBench(2)
	mustMaterials(t, a, "player-1", "ore", 5)
	job := mustStartCraft(t, a, "player-1", "blade", map[string]int{"ore": 3})
	if _, err := a.Cancel(job.ID); err != nil {
		t.Fatalf("first cancel failed: %v", err)
	}
	if _, err := a.Cancel(job.ID); !errors.Is(err, impl.ErrJobClosed) {
		t.Fatalf("second cancel error = %v, want ErrJobClosed", err)
	}
	materials, err := a.Materials("player-1")
	if err != nil {
		t.Fatalf("Materials failed: %v", err)
	}
	if materials["ore"] != 5 {
		t.Fatalf("ore after double cancel = %d, want 5", materials["ore"])
	}
	if _, err := a.Complete(job.ID); !errors.Is(err, impl.ErrJobClosed) {
		t.Fatalf("complete canceled job error = %v, want ErrJobClosed", err)
	}
}

func TestJobAndJobsAreIndependentCopies(t *testing.T) {
	a := newCraftBench(2)
	mustMaterials(t, a, "player-1", "ore", 10)
	job := mustStartCraft(t, a, "player-1", "blade", map[string]int{"ore": 3})
	jobs := a.Jobs()
	if len(jobs) != 1 || jobs[0].ID != job.ID {
		t.Fatalf("Jobs = %+v, want the started job", jobs)
	}
	jobs[0].Materials["ore"] = 99
	materials, err := a.Materials("player-1")
	if err != nil {
		t.Fatalf("Materials failed: %v", err)
	}
	if materials["ore"] != 7 {
		t.Fatalf("materials after mutating a job copy = %d, want 7", materials["ore"])
	}
	fetched, ok := a.Job(job.ID)
	if !ok || fetched.Materials["ore"] != 3 {
		t.Fatalf("Job after mutating a copy = %+v/%v, want 3 ore", fetched, ok)
	}
	materials["ore"] = 0
	materials, err = a.Materials("player-1")
	if err != nil {
		t.Fatalf("Materials failed: %v", err)
	}
	if materials["ore"] != 7 {
		t.Fatalf("materials after mutating a materials copy = %d, want 7", materials["ore"])
	}
}

func TestFreeSlotsFollowsCompletedJobs(t *testing.T) {
	a := newCraftBench(3)
	mustMaterials(t, a, "player-1", "ore", 20)
	first := mustStartCraft(t, a, "player-1", "blade", map[string]int{"ore": 3})
	second := mustStartCraft(t, a, "player-1", "shield", map[string]int{"ore": 3})
	if first.Slot != 0 || second.Slot != 1 {
		t.Fatalf("slots = %d,%d, want 0,1", first.Slot, second.Slot)
	}
	if free := a.FreeSlots(); free != 1 {
		t.Fatalf("free slots = %d, want 1", free)
	}
	if _, err := a.Complete(first.ID); err != nil {
		t.Fatalf("Complete failed: %v", err)
	}
	if free := a.FreeSlots(); free != 2 {
		t.Fatalf("free slots after complete = %d, want 2", free)
	}
	third := mustStartCraft(t, a, "player-1", "helm", map[string]int{"ore": 3})
	if third.Slot != 0 {
		t.Fatalf("third job slot = %d, want the lowest free slot 0", third.Slot)
	}
	if free := a.FreeSlots(); free != 1 {
		t.Fatalf("free slots after third start = %d, want 1", free)
	}
}

func TestStatsAcrossCompletedAndCanceledJobs(t *testing.T) {
	a := newCraftBench(2)
	mustMaterials(t, a, "player-1", "ore", 10)
	mustMaterials(t, a, "player-2", "ore", 10)
	first := mustStartCraft(t, a, "player-1", "blade", map[string]int{"ore": 2})
	second := mustStartCraft(t, a, "player-2", "shield", map[string]int{"ore": 3})
	if _, err := a.Complete(first.ID); err != nil {
		t.Fatalf("Complete failed: %v", err)
	}
	if _, err := a.Cancel(second.ID); err != nil {
		t.Fatalf("Cancel failed: %v", err)
	}
	stats := a.Stats()
	if stats.Players != 2 || stats.Jobs != 2 || stats.Running != 0 || stats.Completed != 1 || stats.Canceled != 1 {
		t.Fatalf("stats = %+v, want two players with one completed and one canceled job", stats)
	}
}

func TestConcurrentStartTakesDistinctSlots(t *testing.T) {
	a := newCraftBench(3)
	playerIDs := []string{"player-a", "player-b", "player-c"}
	for _, playerID := range playerIDs {
		mustMaterials(t, a, playerID, "ore", 10)
	}

	const workers = 3
	slots := make(chan int, workers)
	var wg sync.WaitGroup
	for _, playerID := range playerIDs {
		id := playerID
		wg.Add(1)
		go func() {
			defer wg.Done()
			job, err := a.StartCraft(id, "blade", map[string]int{"ore": 3})
			if err != nil {
				t.Errorf("concurrent start for %q failed: %v", id, err)
				return
			}
			slots <- job.Slot
		}()
	}
	wg.Wait()
	close(slots)
	seen := map[int]bool{}
	for slot := range slots {
		if seen[slot] {
			t.Fatalf("duplicate slot %d", slot)
		}
		seen[slot] = true
	}
	if len(seen) != workers {
		t.Fatalf("distinct slots = %d, want %d", len(seen), workers)
	}
	for _, playerID := range playerIDs {
		materials, err := a.Materials(playerID)
		if err != nil {
			t.Fatalf("Materials(%q) failed: %v", playerID, err)
		}
		if materials["ore"] != 7 {
			t.Fatalf("%s ore = %d, want 7", playerID, materials["ore"])
		}
	}
	if stats := a.Stats(); stats.Running != workers || stats.Jobs != workers {
		t.Fatalf("stats = %+v, want three running jobs", stats)
	}
}

func TestSnapshotRestorePreservesBench(t *testing.T) {
	a := newCraftBench(2)
	mustMaterials(t, a, "player-1", "ore", 10)
	mustMaterials(t, a, "player-1", "herb", 5)
	mustMaterials(t, a, "player-2", "ore", 4)
	first := mustStartCraft(t, a, "player-1", "elixir", map[string]int{"ore": 3, "herb": 1})
	second := mustStartCraft(t, a, "player-2", "blade", map[string]int{"ore": 4})
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newCraftBench(1)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got := restored.Config().Slots; got != 2 {
		t.Fatalf("restored slot count = %d, want 2", got)
	}
	if free := restored.FreeSlots(); free != 0 {
		t.Fatalf("restored free slots = %d, want 0", free)
	}
	jobs := restored.Jobs()
	if len(jobs) != 2 || jobs[0].ID != first.ID || jobs[1].ID != second.ID {
		t.Fatalf("restored jobs = %+v, want the original two jobs", jobs)
	}
	if jobs[0].Slot != 0 || jobs[1].Slot != 1 || jobs[0].State != impl.CraftRunning || jobs[1].State != impl.CraftRunning {
		t.Fatalf("restored job slots/states = %+v, want running in slots 0 and 1", jobs)
	}
	materials, err := restored.Materials("player-1")
	if err != nil {
		t.Fatalf("restored Materials failed: %v", err)
	}
	if materials["ore"] != 7 || materials["herb"] != 4 {
		t.Fatalf("restored player-1 materials = %+v, want ore 7 and herb 4", materials)
	}
	if _, err := restored.Complete(first.ID); err != nil {
		t.Fatalf("Complete after restore failed: %v", err)
	}
	if free := restored.FreeSlots(); free != 1 {
		t.Fatalf("free slots after restored complete = %d, want 1", free)
	}
	third := mustStartCraft(t, restored, "player-1", "helm", map[string]int{"ore": 3})
	if third.Slot != 0 || third.ID <= second.ID {
		t.Fatalf("new job = %+v, want slot 0 and an id above %d", third, second.ID)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	a := newCraftBench(2)
	mustMaterials(t, a, "player-1", "ore", 8)
	job := mustStartCraft(t, a, "player-1", "blade", map[string]int{"ore": 3})
	before := a.Stats()
	if err := a.Restore([]byte("not-a-craft-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := a.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if after := a.Stats(); after != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", after, before)
	}
	materials, err := a.Materials("player-1")
	if err != nil {
		t.Fatalf("Materials failed: %v", err)
	}
	if materials["ore"] != 5 {
		t.Fatalf("ore after bad restore = %d, want 5", materials["ore"])
	}
	looked, ok := a.Job(job.ID)
	if !ok || looked.State != impl.CraftRunning || looked.Slot != 0 {
		t.Fatalf("job after bad restore = %+v/%v, want the original running job", looked, ok)
	}
}
