package task

import (
	"errors"
	"testing"

	impl "gsb/batch60-go-safety-net-02"
)

func newQpackGuard(max int) *impl.QpackBlockedGuard {
	return impl.NewQpackBlockedGuard(impl.QpackGuardConfig{MaxBlockedStreams: max})
}

func mustBlockStream(t *testing.T, g *impl.QpackBlockedGuard, streamID, required uint64) {
	t.Helper()
	if err := g.Block(streamID, required); err != nil {
		t.Fatalf("Block(%d, %d) failed: %v", streamID, required, err)
	}
}

func mustAdvanceInserts(t *testing.T, g *impl.QpackBlockedGuard, count uint64) {
	t.Helper()
	if err := g.Advance(count); err != nil {
		t.Fatalf("Advance(%d) failed: %v", count, err)
	}
}

func TestBlockValidatesInput(t *testing.T) {
	g := newQpackGuard(4)
	if err := g.Block(0, 5); !errors.Is(err, impl.ErrInvalidStream) {
		t.Fatalf("zero stream error = %v, want ErrInvalidStream", err)
	}
	if err := g.Block(1, 0); !errors.Is(err, impl.ErrNoBlockNeeded) {
		t.Fatalf("zero required count error = %v, want ErrNoBlockNeeded", err)
	}
	mustBlockStream(t, g, 1, 1)
	info, ok := g.State(1)
	if !ok || info.State != impl.QpackBlocked || info.RequiredInsertCount != 1 {
		t.Fatalf("State(1) = %+v/%v, want blocked with required 1", info, ok)
	}
}

func TestBlockAndLists(t *testing.T) {
	g := newQpackGuard(4)
	mustBlockStream(t, g, 2, 3)
	mustBlockStream(t, g, 1, 1)
	blocked := g.Blocked()
	if len(blocked) != 2 || blocked[0] != 1 || blocked[1] != 2 {
		t.Fatalf("Blocked = %v, want [1 2]", blocked)
	}
	if ready := g.Ready(); len(ready) != 0 {
		t.Fatalf("Ready = %v, want empty", ready)
	}
	stats := g.Stats()
	if stats.InsertCount != 0 || stats.Blocked != 2 || stats.Ready != 0 || stats.Released != 0 {
		t.Fatalf("stats = %+v, want two blocked streams at insert count 0", stats)
	}
}

func TestBlockRejectsUnneededRequirement(t *testing.T) {
	g := newQpackGuard(4)
	mustAdvanceInserts(t, g, 3)
	if err := g.Block(1, 3); !errors.Is(err, impl.ErrNoBlockNeeded) {
		t.Fatalf("satisfied block error = %v, want ErrNoBlockNeeded", err)
	}
	mustBlockStream(t, g, 1, 4)
	if blocked := g.Blocked(); len(blocked) != 1 || blocked[0] != 1 {
		t.Fatalf("Blocked = %v, want [1]", blocked)
	}
}

func TestBudgetFreesAfterAdvance(t *testing.T) {
	g := newQpackGuard(2)
	mustBlockStream(t, g, 1, 1)
	mustBlockStream(t, g, 2, 2)
	if err := g.Block(3, 3); !errors.Is(err, impl.ErrBlockedBudget) {
		t.Fatalf("over-budget block error = %v, want ErrBlockedBudget", err)
	}
	mustAdvanceInserts(t, g, 1)
	mustBlockStream(t, g, 3, 3)
	blocked := g.Blocked()
	if len(blocked) != 2 || blocked[0] != 2 || blocked[1] != 3 {
		t.Fatalf("Blocked after budget release = %v, want [2 3]", blocked)
	}
	if ready := g.Ready(); len(ready) != 1 || ready[0] != 1 {
		t.Fatalf("Ready = %v, want [1]", ready)
	}
}

func TestAdvanceMovesSatisfiedStreamsReady(t *testing.T) {
	g := newQpackGuard(4)
	mustBlockStream(t, g, 1, 1)
	mustBlockStream(t, g, 2, 3)
	mustBlockStream(t, g, 3, 2)
	mustAdvanceInserts(t, g, 2)
	ready := g.Ready()
	if len(ready) != 2 || ready[0] != 1 || ready[1] != 3 {
		t.Fatalf("Ready = %v, want [1 3]", ready)
	}
	if blocked := g.Blocked(); len(blocked) != 1 || blocked[0] != 2 {
		t.Fatalf("Blocked = %v, want [2]", blocked)
	}
	info, ok := g.State(1)
	if !ok || info.State != impl.QpackReady {
		t.Fatalf("State(1) = %+v/%v, want ready", info, ok)
	}
	stats := g.Stats()
	if stats.InsertCount != 2 || stats.Blocked != 1 || stats.Ready != 2 || stats.Released != 0 {
		t.Fatalf("stats = %+v, want insert 2 with one blocked and two ready", stats)
	}
}

func TestAdvanceRequiresStrictlyIncreasingCount(t *testing.T) {
	g := newQpackGuard(4)
	mustAdvanceInserts(t, g, 2)
	if err := g.Advance(2); !errors.Is(err, impl.ErrInsertCount) {
		t.Fatalf("equal insert count error = %v, want ErrInsertCount", err)
	}
	if err := g.Advance(1); !errors.Is(err, impl.ErrInsertCount) {
		t.Fatalf("decreasing insert count error = %v, want ErrInsertCount", err)
	}
	if stats := g.Stats(); stats.InsertCount != 2 {
		t.Fatalf("insert count after rejected advances = %d, want 2", stats.InsertCount)
	}
}

func TestReleaseReadyStream(t *testing.T) {
	g := newQpackGuard(4)
	mustBlockStream(t, g, 1, 1)
	mustAdvanceInserts(t, g, 1)
	if err := g.Release(1); err != nil {
		t.Fatalf("Release(1) failed: %v", err)
	}
	if _, ok := g.State(1); ok {
		t.Fatal("released stream is still tracked")
	}
	if ready := g.Ready(); len(ready) != 0 {
		t.Fatalf("Ready = %v, want empty", ready)
	}
	if err := g.Release(1); !errors.Is(err, impl.ErrStreamNotFound) {
		t.Fatalf("second release error = %v, want ErrStreamNotFound", err)
	}
	stats := g.Stats()
	if stats.Released != 1 || stats.Ready != 0 || stats.Blocked != 0 {
		t.Fatalf("stats = %+v, want one released stream", stats)
	}
}

func TestReleaseBlockedStreamRemovesTracking(t *testing.T) {
	g := newQpackGuard(4)
	mustBlockStream(t, g, 1, 5)
	if err := g.Release(1); err != nil {
		t.Fatalf("Release(1) failed: %v", err)
	}
	if _, ok := g.State(1); ok {
		t.Fatal("released blocked stream is still tracked")
	}
	if blocked := g.Blocked(); len(blocked) != 0 {
		t.Fatalf("Blocked = %v, want empty", blocked)
	}
	stats := g.Stats()
	if stats.Released != 1 || stats.Blocked != 0 {
		t.Fatalf("stats = %+v, want one released and no blocked stream", stats)
	}
}

func TestReleaseUnknownStream(t *testing.T) {
	g := newQpackGuard(4)
	if err := g.Release(99); !errors.Is(err, impl.ErrStreamNotFound) {
		t.Fatalf("unknown release error = %v, want ErrStreamNotFound", err)
	}
	if stats := g.Stats(); stats.Released != 0 || stats.Blocked != 0 || stats.Ready != 0 {
		t.Fatalf("stats after unknown release = %+v, want empty", stats)
	}
}

func TestStateLookup(t *testing.T) {
	g := newQpackGuard(4)
	if _, ok := g.State(1); ok {
		t.Fatal("State(1) found an untracked stream")
	}
	mustBlockStream(t, g, 1, 4)
	if info, ok := g.State(1); !ok || info.State != impl.QpackBlocked || info.StreamID != 1 || info.RequiredInsertCount != 4 {
		t.Fatalf("blocked state = %+v/%v, want stream 1 blocked at 4", info, ok)
	}
	mustAdvanceInserts(t, g, 4)
	if info, ok := g.State(1); !ok || info.State != impl.QpackReady {
		t.Fatalf("ready state = %+v/%v, want ready", info, ok)
	}
	if err := g.Release(1); err != nil {
		t.Fatalf("Release failed: %v", err)
	}
	if _, ok := g.State(1); ok {
		t.Fatal("State(1) found a released stream")
	}
}

func TestStatsAfterTransitions(t *testing.T) {
	g := newQpackGuard(4)
	mustBlockStream(t, g, 1, 1)
	mustBlockStream(t, g, 2, 2)
	mustAdvanceInserts(t, g, 1)
	if err := g.Release(1); err != nil {
		t.Fatalf("Release failed: %v", err)
	}
	mustBlockStream(t, g, 3, 3)
	stats := g.Stats()
	if stats.InsertCount != 1 || stats.Blocked != 1 || stats.Ready != 0 || stats.Released != 1 {
		t.Fatalf("stats = %+v, want insert 1 with one blocked and one released", stats)
	}
	mustAdvanceInserts(t, g, 3)
	stats = g.Stats()
	if stats.Blocked != 0 || stats.Ready != 2 || stats.Released != 1 {
		t.Fatalf("stats after second advance = %+v, want two ready and one released", stats)
	}
}

func TestSnapshotRestorePreservesGuard(t *testing.T) {
	g := newQpackGuard(3)
	mustBlockStream(t, g, 1, 1)
	mustBlockStream(t, g, 2, 4)
	mustBlockStream(t, g, 3, 5)
	mustAdvanceInserts(t, g, 2)
	if err := g.Release(3); err != nil {
		t.Fatalf("Release failed: %v", err)
	}
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewQpackBlockedGuard(impl.QpackGuardConfig{MaxBlockedStreams: 99})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config().MaxBlockedStreams != 3 {
		t.Fatalf("restored bound = %d, want 3", restored.Config().MaxBlockedStreams)
	}
	if restored.Stats() != g.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), g.Stats())
	}
	if ready := restored.Ready(); len(ready) != 1 || ready[0] != 1 {
		t.Fatalf("restored ready = %v, want [1]", ready)
	}
	if blocked := restored.Blocked(); len(blocked) != 1 || blocked[0] != 2 {
		t.Fatalf("restored blocked = %v, want [2]", blocked)
	}
	mustAdvanceInserts(t, restored, 4)
	info, ok := restored.State(2)
	if !ok || info.State != impl.QpackReady {
		t.Fatalf("restored stream 2 = %+v/%v, want ready after insert 4", info, ok)
	}
	mustBlockStream(t, restored, 4, 6)
	if err := restored.Release(1); err != nil {
		t.Fatalf("Release after restore failed: %v", err)
	}
	if stats := restored.Stats(); stats.InsertCount != 4 || stats.Blocked != 1 || stats.Ready != 1 || stats.Released != 2 {
		t.Fatalf("stats after restored transitions = %+v, want insert 4 with one blocked, one ready and two released", stats)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	g := newQpackGuard(4)
	mustBlockStream(t, g, 1, 5)
	if err := g.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("garbage restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore([]byte(`{"version":2,"config":{},"insertCount":0,"released":0,"streams":[]}`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("version restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore([]byte(`{"version":1,"config":{},"insertCount":5,"released":0,"streams":[{"streamID":1,"requiredInsertCount":4,"state":"blocked"}]}`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("inconsistent stream restore error = %v, want ErrBadSnapshot", err)
	}
	info, ok := g.State(1)
	if !ok || info.State != impl.QpackBlocked || info.RequiredInsertCount != 5 {
		t.Fatalf("state after malformed restore = %+v/%v, want blocked at 5", info, ok)
	}
}

func TestConfigUnlimitedBlockedStreams(t *testing.T) {
	g := newQpackGuard(0)
	for i := uint64(1); i <= 50; i++ {
		mustBlockStream(t, g, i, i)
	}
	if stats := g.Stats(); stats.Blocked != 50 || stats.InsertCount != 0 {
		t.Fatalf("stats = %+v, want 50 blocked streams at insert count 0", stats)
	}
	if g.Config().MaxBlockedStreams != 0 {
		t.Fatalf("Config = %+v, want an unbounded guard", g.Config())
	}
}

func TestSnapshotRestoreKeepsBudget(t *testing.T) {
	g := newQpackGuard(1)
	mustBlockStream(t, g, 1, 5)
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewQpackBlockedGuard(impl.QpackGuardConfig{MaxBlockedStreams: 0})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if err := restored.Block(2, 6); !errors.Is(err, impl.ErrBlockedBudget) {
		t.Fatalf("restored budget error = %v, want ErrBlockedBudget", err)
	}
	mustAdvanceInserts(t, restored, 5)
	mustBlockStream(t, restored, 2, 6)
	stats := restored.Stats()
	if stats.InsertCount != 5 || stats.Blocked != 1 || stats.Ready != 1 {
		t.Fatalf("stats after restored budget release = %+v, want one blocked and one ready at insert 5", stats)
	}
}
