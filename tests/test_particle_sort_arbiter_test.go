package task

import (
	"errors"
	"testing"

	impl "gsb/batch60-go-game-render-04"
)

func newArbiter(maxBatches, maxParticles int) *impl.ParticleSortArbiter {
	return impl.NewParticleSortArbiter(impl.SortConfig{
		MaxBatches:           maxBatches,
		MaxParticlesPerBatch: maxParticles,
	})
}

func mustBeginBatch(t *testing.T, a *impl.ParticleSortArbiter, batchID string) {
	t.Helper()
	if err := a.BeginBatch(batchID); err != nil {
		t.Fatalf("BeginBatch(%q) failed: %v", batchID, err)
	}
}

func mustSubmitParticle(t *testing.T, a *impl.ParticleSortArbiter, batchID, particleID string, depth int64) {
	t.Helper()
	if err := a.Submit(batchID, particleID, depth); err != nil {
		t.Fatalf("Submit(%q, %q, %d) failed: %v", batchID, particleID, depth, err)
	}
}

func mustSortBatch(t *testing.T, a *impl.ParticleSortArbiter, batchID string) []impl.Particle {
	t.Helper()
	order, err := a.Sort(batchID)
	if err != nil {
		t.Fatalf("Sort(%q) failed: %v", batchID, err)
	}
	return order
}

func assertParticleOrder(t *testing.T, got []impl.Particle, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("order = %+v, want %v", got, want)
	}
	for i := range want {
		if got[i].ParticleID != want[i] {
			t.Fatalf("order = %+v, want %v", got, want)
		}
	}
}

func TestBeginBatchValidatesAndRejectsDuplicates(t *testing.T) {
	a := newArbiter(8, 8)
	if err := a.BeginBatch(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank batch error = %v, want ErrInvalidRequest", err)
	}
	mustBeginBatch(t, a, "b1")
	if err := a.BeginBatch("b1"); !errors.Is(err, impl.ErrBatchExists) {
		t.Fatalf("duplicate batch error = %v, want ErrBatchExists", err)
	}
}

func TestMaxBatchesLimit(t *testing.T) {
	a := newArbiter(2, 8)
	mustBeginBatch(t, a, "b1")
	mustBeginBatch(t, a, "b2")
	if err := a.BeginBatch("b3"); !errors.Is(err, impl.ErrLimitExceeded) {
		t.Fatalf("third batch error = %v, want ErrLimitExceeded", err)
	}
	unbounded := newArbiter(0, 0)
	mustBeginBatch(t, unbounded, "b1")
	mustBeginBatch(t, unbounded, "b2")
	mustBeginBatch(t, unbounded, "b3")
	if stats := unbounded.Stats(); stats.Batches != 3 {
		t.Fatalf("unbounded batch count = %d, want 3", stats.Batches)
	}
}

func TestSubmitValidatesBatchAndDepth(t *testing.T) {
	a := newArbiter(8, 8)
	if err := a.Submit("ghost", "p1", 10); !errors.Is(err, impl.ErrBatchUnknown) {
		t.Fatalf("unknown batch error = %v, want ErrBatchUnknown", err)
	}
	mustBeginBatch(t, a, "b1")
	if err := a.Submit("b1", " ", 10); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank particle error = %v, want ErrInvalidRequest", err)
	}
	if err := a.Submit("b1", "p1", 1000001); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("high depth error = %v, want ErrInvalidRequest", err)
	}
	if err := a.Submit("b1", "p1", -1000001); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("low depth error = %v, want ErrInvalidRequest", err)
	}
}

func TestSubmitAssignsSequence(t *testing.T) {
	a := newArbiter(8, 8)
	mustBeginBatch(t, a, "b1")
	mustSubmitParticle(t, a, "b1", "p1", 10)
	mustSubmitParticle(t, a, "b1", "p2", 5)
	order := mustSortBatch(t, a, "b1")
	assertParticleOrder(t, order, "p1", "p2")
	if order[0].Sequence != 1 || order[1].Sequence != 2 {
		t.Fatalf("sequences = %d/%d, want 1/2", order[0].Sequence, order[1].Sequence)
	}
	stats := a.Stats()
	if stats.Batches != 1 || stats.Particles != 2 || stats.Sorted != 1 {
		t.Fatalf("stats = %+v, want one sorted batch with two particles", stats)
	}
}

func TestSubmitRejectsDuplicateParticle(t *testing.T) {
	a := newArbiter(8, 8)
	mustBeginBatch(t, a, "b1")
	mustSubmitParticle(t, a, "b1", "p1", 10)
	if err := a.Submit("b1", "p1", 20); !errors.Is(err, impl.ErrParticleExists) {
		t.Fatalf("duplicate particle error = %v, want ErrParticleExists", err)
	}
	if stats := a.Stats(); stats.Particles != 1 {
		t.Fatalf("particle count = %d, want 1", stats.Particles)
	}
}

func TestMaxParticlesPerBatchLimit(t *testing.T) {
	a := newArbiter(8, 2)
	mustBeginBatch(t, a, "b1")
	mustSubmitParticle(t, a, "b1", "p1", 10)
	mustSubmitParticle(t, a, "b1", "p2", 20)
	if err := a.Submit("b1", "p3", 30); !errors.Is(err, impl.ErrLimitExceeded) {
		t.Fatalf("third particle error = %v, want ErrLimitExceeded", err)
	}
	stats := a.Stats()
	if stats.Particles != 2 {
		t.Fatalf("particle count = %d, want 2", stats.Particles)
	}
	order := mustSortBatch(t, a, "b1")
	assertParticleOrder(t, order, "p2", "p1")
	if order[0].Sequence != 2 || order[1].Sequence != 1 {
		t.Fatalf("sequences = %d/%d, want 2/1", order[0].Sequence, order[1].Sequence)
	}
}

func TestSubmitAfterSortRejected(t *testing.T) {
	a := newArbiter(8, 8)
	mustBeginBatch(t, a, "b1")
	mustSubmitParticle(t, a, "b1", "p1", 10)
	mustSortBatch(t, a, "b1")
	if err := a.Submit("b1", "p2", 20); !errors.Is(err, impl.ErrBatchState) {
		t.Fatalf("submit after sort error = %v, want ErrBatchState", err)
	}
	if err := a.UpdateDepth("b1", "p1", 20); !errors.Is(err, impl.ErrBatchState) {
		t.Fatalf("update after sort error = %v, want ErrBatchState", err)
	}
}

func TestSortEmptyBatchRejected(t *testing.T) {
	a := newArbiter(8, 8)
	mustBeginBatch(t, a, "b1")
	if _, err := a.Sort("b1"); !errors.Is(err, impl.ErrEmptyBatch) {
		t.Fatalf("empty sort error = %v, want ErrEmptyBatch", err)
	}
}

func TestSortOrdersByDepthDescending(t *testing.T) {
	a := newArbiter(8, 8)
	mustBeginBatch(t, a, "b1")
	mustSubmitParticle(t, a, "b1", "near", 10)
	mustSubmitParticle(t, a, "b1", "far", 30)
	mustSubmitParticle(t, a, "b1", "middle", 20)
	order := mustSortBatch(t, a, "b1")
	assertParticleOrder(t, order, "far", "middle", "near")
	state, err := a.State("b1")
	if err != nil || state.Status != impl.BatchSorted {
		t.Fatalf("state = %+v/%v, want sorted", state, err)
	}
}

func TestSortIsIdempotentAndShiftKeepsOrder(t *testing.T) {
	a := newArbiter(8, 8)
	if err := a.SetFrame(2); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	mustBeginBatch(t, a, "b1")
	mustSubmitParticle(t, a, "b1", "p1", 10)
	mustSubmitParticle(t, a, "b1", "p2", 30)
	first := mustSortBatch(t, a, "b1")
	assertParticleOrder(t, first, "p2", "p1")
	second := mustSortBatch(t, a, "b1")
	assertParticleOrder(t, second, "p2", "p1")
	state, err := a.State("b1")
	if err != nil || state.SortedFrame != 2 {
		t.Fatalf("sorted state = %+v/%v, want sorted frame 2", state, err)
	}
	if err := a.ShiftDepths("b1", 100); err != nil {
		t.Fatalf("ShiftDepths failed: %v", err)
	}
	order, err := a.Order("b1")
	if err != nil {
		t.Fatalf("Order failed: %v", err)
	}
	assertParticleOrder(t, order, "p2", "p1")
	if state, err := a.State("b1"); err != nil || state.Status != impl.BatchSorted {
		t.Fatalf("state after shift = %+v/%v, want sorted", state, err)
	}
}

func TestUpdateDepthBeforeSort(t *testing.T) {
	a := newArbiter(8, 8)
	mustBeginBatch(t, a, "b1")
	mustSubmitParticle(t, a, "b1", "p1", 10)
	mustSubmitParticle(t, a, "b1", "p2", 20)
	if err := a.UpdateDepth("b1", "ghost", 1); !errors.Is(err, impl.ErrParticleUnknown) {
		t.Fatalf("unknown particle error = %v, want ErrParticleUnknown", err)
	}
	if err := a.UpdateDepth("b1", "p1", 1000001); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("out-of-range depth error = %v, want ErrInvalidRequest", err)
	}
	if err := a.UpdateDepth("b1", "p2", 5); err != nil {
		t.Fatalf("UpdateDepth failed: %v", err)
	}
	order := mustSortBatch(t, a, "b1")
	assertParticleOrder(t, order, "p1", "p2")
}

func TestDrawRequiresSortedBatch(t *testing.T) {
	a := newArbiter(8, 8)
	if err := a.SetFrame(2); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	mustBeginBatch(t, a, "b1")
	mustSubmitParticle(t, a, "b1", "p1", 10)
	if err := a.Draw("b1"); !errors.Is(err, impl.ErrBatchState) {
		t.Fatalf("draw unsorted error = %v, want ErrBatchState", err)
	}
	mustSortBatch(t, a, "b1")
	if err := a.Draw("b1"); err != nil {
		t.Fatalf("Draw failed: %v", err)
	}
	state, err := a.State("b1")
	if err != nil || state.Status != impl.BatchDrawn || state.DrawnFrame != 2 {
		t.Fatalf("drawn state = %+v/%v, want drawn at frame 2", state, err)
	}
	if err := a.Draw("b1"); !errors.Is(err, impl.ErrBatchState) {
		t.Fatalf("second draw error = %v, want ErrBatchState", err)
	}
}

func TestOrderAndState(t *testing.T) {
	a := newArbiter(8, 8)
	mustBeginBatch(t, a, "b1")
	mustSubmitParticle(t, a, "b1", "p1", 10)
	mustSubmitParticle(t, a, "b1", "p2", 20)
	if _, err := a.Order("b1"); !errors.Is(err, impl.ErrBatchState) {
		t.Fatalf("order before sort error = %v, want ErrBatchState", err)
	}
	if _, err := a.State("ghost"); !errors.Is(err, impl.ErrBatchUnknown) {
		t.Fatalf("unknown state error = %v, want ErrBatchUnknown", err)
	}
	mustSortBatch(t, a, "b1")
	order, err := a.Order("b1")
	if err != nil {
		t.Fatalf("Order failed: %v", err)
	}
	assertParticleOrder(t, order, "p2", "p1")
	order[0].Depth = 999999
	again, err := a.Order("b1")
	if err != nil || again[0].Depth != 20 {
		t.Fatalf("order after mutation = %+v/%v, want depth 20", again, err)
	}
	stats := a.Stats()
	if stats.Batches != 1 || stats.Particles != 2 || stats.Unsorted != 0 || stats.Sorted != 1 {
		t.Fatalf("stats = %+v, want one sorted batch with two particles", stats)
	}
}

func TestSetFrameRejectsBackwardFrames(t *testing.T) {
	a := newArbiter(8, 8)
	if err := a.SetFrame(2); err != nil {
		t.Fatalf("SetFrame 2 failed: %v", err)
	}
	if err := a.SetFrame(1); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("backward frame error = %v, want ErrFrameOrder", err)
	}
	if err := a.SetFrame(2); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("same frame error = %v, want ErrFrameOrder", err)
	}
	if err := a.SetFrame(3); err != nil {
		t.Fatalf("forward frame failed: %v", err)
	}
}

func TestSnapshotRestorePreservesBatch(t *testing.T) {
	a := newArbiter(8, 8)
	if err := a.SetFrame(2); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	mustBeginBatch(t, a, "b1")
	mustSubmitParticle(t, a, "b1", "p1", 10)
	mustSubmitParticle(t, a, "b1", "p2", 20)
	original := mustSortBatch(t, a, "b1")
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newArbiter(8, 8)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	state, err := restored.State("b1")
	if err != nil || state.Status != impl.BatchSorted || state.SortedFrame != 2 {
		t.Fatalf("restored state = %+v/%v, want sorted at frame 2", state, err)
	}
	order, err := restored.Order("b1")
	if err != nil || len(order) != len(original) {
		t.Fatalf("restored order = %+v/%v, want %+v", order, err, original)
	}
	for i := range original {
		if order[i].ParticleID != original[i].ParticleID || order[i].Sequence != original[i].Sequence {
			t.Fatalf("restored order = %+v, want %+v", order, original)
		}
	}
	if err := restored.SetFrame(3); err != nil {
		t.Fatalf("SetFrame 3 failed: %v", err)
	}
	if err := restored.Draw("b1"); err != nil {
		t.Fatalf("Draw after restore failed: %v", err)
	}
	if err := restored.Restore([]byte("broken")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	state, err = restored.State("b1")
	if err != nil || state.Status != impl.BatchDrawn {
		t.Fatalf("state after bad restore = %+v/%v, want drawn", state, err)
	}
}
