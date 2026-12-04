package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch60-go-game-render-08"
)

func newBufferRecycler(t *testing.T, budget int) *impl.CommandBufferRecycler {
	t.Helper()
	recycler, err := impl.NewCommandBufferRecycler(impl.RecyclerConfig{BufferBudget: budget})
	if err != nil {
		t.Fatalf("NewCommandBufferRecycler(budget=%d) failed: %v", budget, err)
	}
	return recycler
}

func mustBeginFrame(t *testing.T, recycler *impl.CommandBufferRecycler, frameID int64) {
	t.Helper()
	if err := recycler.BeginFrame(frameID); err != nil {
		t.Fatalf("BeginFrame(%d) failed: %v", frameID, err)
	}
}

func mustAcquire(t *testing.T, recycler *impl.CommandBufferRecycler, owner string) impl.BufferLease {
	t.Helper()
	lease, err := recycler.Acquire(owner)
	if err != nil {
		t.Fatalf("Acquire(%q) failed: %v", owner, err)
	}
	return lease
}

func mustSubmit(t *testing.T, recycler *impl.CommandBufferRecycler, lease impl.BufferLease) {
	t.Helper()
	if err := recycler.Submit(lease); err != nil {
		t.Fatalf("Submit(%+v) failed: %v", lease, err)
	}
}

func mustFence(t *testing.T, recycler *impl.CommandBufferRecycler, frameID int64) int {
	t.Helper()
	count, err := recycler.Fence(frameID)
	if err != nil {
		t.Fatalf("Fence(%d) failed: %v", frameID, err)
	}
	return count
}

func TestCommandBufferRecyclerValidatesConfig(t *testing.T) {
	if _, err := impl.NewCommandBufferRecycler(impl.RecyclerConfig{BufferBudget: 0}); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("zero budget error = %v, want ErrInvalidConfig", err)
	}
	if _, err := impl.NewCommandBufferRecycler(impl.RecyclerConfig{BufferBudget: -3}); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("negative budget error = %v, want ErrInvalidConfig", err)
	}
	recycler := newBufferRecycler(t, 4)
	if recycler.Config().BufferBudget != 4 {
		t.Fatalf("Config().BufferBudget = %d, want 4", recycler.Config().BufferBudget)
	}
	if recycler.CurrentFrame() != 0 || recycler.LastFenced() != 0 {
		t.Fatalf("initial cursors = %d/%d, want 0/0", recycler.CurrentFrame(), recycler.LastFenced())
	}
	if stats := recycler.Stats(); stats != (impl.RecyclerStats{}) {
		t.Fatalf("stats = %+v, want zero", stats)
	}
}

func TestBeginFrameRequiresIncreasingIDs(t *testing.T) {
	recycler := newBufferRecycler(t, 4)
	for _, frameID := range []int64{0, -1} {
		if err := recycler.BeginFrame(frameID); !errors.Is(err, impl.ErrFrameOrder) {
			t.Fatalf("BeginFrame(%d) error = %v, want ErrFrameOrder", frameID, err)
		}
	}
	mustBeginFrame(t, recycler, 2)
	if recycler.CurrentFrame() != 2 {
		t.Fatalf("current frame = %d, want 2", recycler.CurrentFrame())
	}
	if err := recycler.BeginFrame(2); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("duplicate frame error = %v, want ErrFrameOrder", err)
	}
	if err := recycler.BeginFrame(1); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("backward frame error = %v, want ErrFrameOrder", err)
	}
	if stats := recycler.Stats(); stats.Frames != 1 {
		t.Fatalf("frames = %d, want 1", stats.Frames)
	}
}

func TestBeginFrameRejectsOpenRecording(t *testing.T) {
	recycler := newBufferRecycler(t, 4)
	mustBeginFrame(t, recycler, 1)
	lease := mustAcquire(t, recycler, "owner-a")
	if err := recycler.BeginFrame(2); !errors.Is(err, impl.ErrFrameBusy) {
		t.Fatalf("open recording frame error = %v, want ErrFrameBusy", err)
	}
	if recycler.CurrentFrame() != 1 {
		t.Fatalf("current frame = %d, want 1", recycler.CurrentFrame())
	}
	mustSubmit(t, recycler, lease)
	mustBeginFrame(t, recycler, 2)
	if recycler.CurrentFrame() != 2 {
		t.Fatalf("current frame after submit = %d, want 2", recycler.CurrentFrame())
	}
	if stats := recycler.Stats(); stats.Frames != 2 {
		t.Fatalf("frames = %d, want 2", stats.Frames)
	}
}

func TestAcquireRequiresActiveFrameAndOwner(t *testing.T) {
	recycler := newBufferRecycler(t, 4)
	if _, err := recycler.Acquire("owner-a"); !errors.Is(err, impl.ErrNoActiveFrame) {
		t.Fatalf("acquire before frame error = %v, want ErrNoActiveFrame", err)
	}
	mustBeginFrame(t, recycler, 1)
	if _, err := recycler.Acquire(""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank owner error = %v, want ErrInvalidRequest", err)
	}
	if stats := recycler.Stats(); stats.Buffers != 0 || stats.Recording != 0 {
		t.Fatalf("stats after rejected acquires = %+v, want an empty pool", stats)
	}
}

func TestAcquireEnforcesBudget(t *testing.T) {
	recycler := newBufferRecycler(t, 2)
	mustBeginFrame(t, recycler, 1)
	first := mustAcquire(t, recycler, "owner-a")
	second := mustAcquire(t, recycler, "owner-b")
	if first.BufferID == "" || second.BufferID == "" {
		t.Fatalf("leases = %+v/%+v, want buffer identifiers", first, second)
	}
	if _, err := recycler.Acquire("owner-c"); !errors.Is(err, impl.ErrBufferBudget) {
		t.Fatalf("over budget error = %v, want ErrBufferBudget", err)
	}
	stats := recycler.Stats()
	if stats.Buffers != 2 || stats.Recording != 2 || stats.Submitted != 0 || stats.Recycled != 0 {
		t.Fatalf("stats = %+v, want two recording buffers", stats)
	}
}

func TestSubmitMovesRecordingToSubmitted(t *testing.T) {
	recycler := newBufferRecycler(t, 2)
	mustBeginFrame(t, recycler, 1)
	lease := mustAcquire(t, recycler, "owner-a")
	mustSubmit(t, recycler, lease)
	buffer, ok := recycler.Buffer(lease)
	if !ok || buffer.State != impl.BufferSubmitted || buffer.FrameID != 1 || buffer.Owner != "owner-a" {
		t.Fatalf("buffer after submit = %+v/%v, want submitted in frame 1", buffer, ok)
	}
	if err := recycler.Submit(lease); !errors.Is(err, impl.ErrBufferState) {
		t.Fatalf("second submit error = %v, want ErrBufferState", err)
	}
	if err := recycler.Submit(impl.BufferLease{BufferID: "cb-9", Generation: 1}); !errors.Is(err, impl.ErrBufferNotFound) {
		t.Fatalf("unknown buffer error = %v, want ErrBufferNotFound", err)
	}
	stats := recycler.Stats()
	if stats.Recording != 0 || stats.Submitted != 1 {
		t.Fatalf("stats = %+v, want one submitted buffer", stats)
	}
}

func TestReleaseWaitsForFence(t *testing.T) {
	recycler := newBufferRecycler(t, 2)
	mustBeginFrame(t, recycler, 1)
	lease := mustAcquire(t, recycler, "owner-a")
	mustSubmit(t, recycler, lease)
	if err := recycler.Release(lease); !errors.Is(err, impl.ErrFencePending) {
		t.Fatalf("release before fence error = %v, want ErrFencePending", err)
	}
	if count := mustFence(t, recycler, 1); count != 1 {
		t.Fatalf("fence count = %d, want 1", count)
	}
	if err := recycler.Release(lease); err != nil {
		t.Fatalf("Release after fence failed: %v", err)
	}
	buffer, ok := recycler.Buffer(lease)
	if !ok || buffer.State != impl.BufferRecycled || buffer.Owner != "" {
		t.Fatalf("buffer after release = %+v/%v, want recycled with no owner", buffer, ok)
	}
	if err := recycler.Release(lease); !errors.Is(err, impl.ErrBufferState) {
		t.Fatalf("second release error = %v, want ErrBufferState", err)
	}
	stats := recycler.Stats()
	if stats.Submitted != 0 || stats.Recycled != 1 {
		t.Fatalf("stats = %+v, want one recycled buffer", stats)
	}
}

func TestFenceRequiresOrder(t *testing.T) {
	recycler := newBufferRecycler(t, 4)
	mustBeginFrame(t, recycler, 3)
	if _, err := recycler.Fence(0); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("zero fence error = %v, want ErrFrameOrder", err)
	}
	if _, err := recycler.Fence(4); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("future fence error = %v, want ErrFrameOrder", err)
	}
	if count := mustFence(t, recycler, 3); count != 0 {
		t.Fatalf("fence count = %d, want 0", count)
	}
	if recycler.LastFenced() != 3 {
		t.Fatalf("last fenced = %d, want 3", recycler.LastFenced())
	}
	if _, err := recycler.Fence(3); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("duplicate fence error = %v, want ErrFrameOrder", err)
	}
	if _, err := recycler.Fence(2); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("backward fence error = %v, want ErrFrameOrder", err)
	}
	if stats := recycler.Stats(); stats.FencedFrames != 1 {
		t.Fatalf("fenced frames = %d, want 1", stats.FencedFrames)
	}
}

func TestRecycledBufferIsReusedWithNewGeneration(t *testing.T) {
	recycler := newBufferRecycler(t, 2)
	mustBeginFrame(t, recycler, 1)
	first := mustAcquire(t, recycler, "owner-a")
	mustSubmit(t, recycler, first)
	mustFence(t, recycler, 1)
	if err := recycler.Release(first); err != nil {
		t.Fatalf("Release failed: %v", err)
	}
	mustBeginFrame(t, recycler, 2)
	second := mustAcquire(t, recycler, "owner-b")
	if second.BufferID != first.BufferID {
		t.Fatalf("reused buffer = %q, want %q", second.BufferID, first.BufferID)
	}
	if second.Generation != first.Generation+1 {
		t.Fatalf("generation = %d, want %d", second.Generation, first.Generation+1)
	}
	buffer, ok := recycler.Buffer(second)
	if !ok || buffer.State != impl.BufferRecording || buffer.FrameID != 2 || buffer.Owner != "owner-b" {
		t.Fatalf("reused buffer = %+v/%v, want a fresh recording in frame 2", buffer, ok)
	}
	if stats := recycler.Stats(); stats.Buffers != 1 || stats.Recording != 1 || stats.Recycled != 0 {
		t.Fatalf("stats = %+v, want one recording buffer", stats)
	}
}

func TestBuffersAreSortedWithStates(t *testing.T) {
	recycler := newBufferRecycler(t, 4)
	mustBeginFrame(t, recycler, 1)
	first := mustAcquire(t, recycler, "owner-a")
	second := mustAcquire(t, recycler, "owner-b")
	mustSubmit(t, recycler, first)
	buffers := recycler.Buffers()
	if len(buffers) != 2 {
		t.Fatalf("buffers = %+v, want two", buffers)
	}
	if buffers[0].BufferID != first.BufferID || buffers[1].BufferID != second.BufferID {
		t.Fatalf("buffer order = %q/%q, want %q/%q", buffers[0].BufferID, buffers[1].BufferID, first.BufferID, second.BufferID)
	}
	if buffers[0].State != impl.BufferSubmitted || buffers[0].Owner != "owner-a" || buffers[0].FrameID != 1 {
		t.Fatalf("first buffer = %+v, want submitted in frame 1", buffers[0])
	}
	if buffers[1].State != impl.BufferRecording || buffers[1].Owner != "owner-b" {
		t.Fatalf("second buffer = %+v, want recording", buffers[1])
	}
}

func TestConcurrentAcquireRespectsBudget(t *testing.T) {
	recycler := newBufferRecycler(t, 4)
	mustBeginFrame(t, recycler, 1)
	const workers = 24
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := recycler.Acquire("worker")
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	accepted := 0
	for err := range errs {
		switch {
		case err == nil:
			accepted++
		case errors.Is(err, impl.ErrBufferBudget):
		default:
			t.Fatalf("unexpected concurrent acquire error = %v", err)
		}
	}
	if accepted != 4 {
		t.Fatalf("accepted acquires = %d, want 4", accepted)
	}
	stats := recycler.Stats()
	if stats.Buffers != 4 || stats.Recording != 4 {
		t.Fatalf("stats = %+v, want four recording buffers", stats)
	}
}

func TestConcurrentSubmitHasSingleWinner(t *testing.T) {
	recycler := newBufferRecycler(t, 2)
	mustBeginFrame(t, recycler, 1)
	lease := mustAcquire(t, recycler, "owner-a")
	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- recycler.Submit(lease)
		}()
	}
	wg.Wait()
	close(errs)
	accepted := 0
	for err := range errs {
		switch {
		case err == nil:
			accepted++
		case errors.Is(err, impl.ErrBufferState):
		default:
			t.Fatalf("unexpected concurrent submit error = %v", err)
		}
	}
	if accepted != 1 {
		t.Fatalf("accepted submits = %d, want 1", accepted)
	}
	if buffer, ok := recycler.Buffer(lease); !ok || buffer.State != impl.BufferSubmitted {
		t.Fatalf("buffer after concurrent submit = %+v/%v", buffer, ok)
	}
	if stats := recycler.Stats(); stats.Submitted != 1 || stats.Recording != 0 {
		t.Fatalf("stats = %+v, want one submitted buffer", stats)
	}
}

func TestSnapshotRestorePreservesPool(t *testing.T) {
	recycler := newBufferRecycler(t, 4)
	mustBeginFrame(t, recycler, 1)
	first := mustAcquire(t, recycler, "owner-a")
	mustSubmit(t, recycler, first)
	mustBeginFrame(t, recycler, 2)
	second := mustAcquire(t, recycler, "owner-b")
	data, err := recycler.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newBufferRecycler(t, 1)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config().BufferBudget != 4 {
		t.Fatalf("restored budget = %d, want 4", restored.Config().BufferBudget)
	}
	if restored.CurrentFrame() != 2 || restored.LastFenced() != 0 {
		t.Fatalf("restored cursors = %d/%d, want frame 2 fence 0", restored.CurrentFrame(), restored.LastFenced())
	}
	buffers := restored.Buffers()
	if len(buffers) != 2 || buffers[0].State != impl.BufferSubmitted || buffers[1].State != impl.BufferRecording {
		t.Fatalf("restored buffers = %+v, want submitted then recording", buffers)
	}
	if count := mustFence(t, restored, 1); count != 1 {
		t.Fatalf("restored fence count = %d, want 1", count)
	}
	if err := restored.Release(first); err != nil {
		t.Fatalf("Release on restored pool failed: %v", err)
	}
	if err := restored.BeginFrame(3); !errors.Is(err, impl.ErrFrameBusy) {
		t.Fatalf("begin with restored recording error = %v, want ErrFrameBusy", err)
	}
	mustSubmit(t, restored, second)
	mustBeginFrame(t, restored, 3)
	reused := mustAcquire(t, restored, "owner-c")
	if reused.BufferID != first.BufferID || reused.Generation != first.Generation+1 {
		t.Fatalf("reused lease = %+v, want %q generation %d", reused, first.BufferID, first.Generation+1)
	}
	if stats := restored.Stats(); stats.Buffers != 2 || stats.Recording != 1 {
		t.Fatalf("stats = %+v, want two buffers with one recording", stats)
	}
}

func TestRestoreRejectsMalformedAndKeepsPool(t *testing.T) {
	recycler := newBufferRecycler(t, 2)
	mustBeginFrame(t, recycler, 1)
	lease := mustAcquire(t, recycler, "owner-a")
	mustSubmit(t, recycler, lease)
	if err := recycler.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := recycler.Restore([]byte("not-a-pool")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if recycler.CurrentFrame() != 1 {
		t.Fatalf("current frame after bad restore = %d, want 1", recycler.CurrentFrame())
	}
	if buffer, ok := recycler.Buffer(lease); !ok || buffer.State != impl.BufferSubmitted {
		t.Fatalf("buffer after bad restore = %+v/%v", buffer, ok)
	}
	mustFence(t, recycler, 1)
	if err := recycler.Release(lease); err != nil {
		t.Fatalf("Release after bad restore failed: %v", err)
	}
}

func TestResetClearsPoolAndRestartsIdentifiers(t *testing.T) {
	recycler := newBufferRecycler(t, 2)
	mustBeginFrame(t, recycler, 1)
	lease := mustAcquire(t, recycler, "owner-a")
	mustSubmit(t, recycler, lease)
	recycler.Reset()
	if recycler.CurrentFrame() != 0 || recycler.LastFenced() != 0 {
		t.Fatalf("cursors after reset = %d/%d, want 0/0", recycler.CurrentFrame(), recycler.LastFenced())
	}
	if stats := recycler.Stats(); stats != (impl.RecyclerStats{}) {
		t.Fatalf("stats after reset = %+v, want zero", stats)
	}
	if buffers := recycler.Buffers(); len(buffers) != 0 {
		t.Fatalf("buffers after reset = %+v, want empty", buffers)
	}
	if _, err := recycler.Acquire("owner-b"); !errors.Is(err, impl.ErrNoActiveFrame) {
		t.Fatalf("acquire after reset error = %v, want ErrNoActiveFrame", err)
	}
	mustBeginFrame(t, recycler, 1)
	fresh := mustAcquire(t, recycler, "owner-b")
	if fresh.BufferID != "cb-1" || fresh.Generation != 1 {
		t.Fatalf("fresh lease = %+v, want cb-1 generation 1", fresh)
	}
	if buffer, ok := recycler.Buffer(fresh); !ok || buffer.State != impl.BufferRecording || buffer.FrameID != 1 {
		t.Fatalf("fresh buffer = %+v/%v, want recording in frame 1", buffer, ok)
	}
}
