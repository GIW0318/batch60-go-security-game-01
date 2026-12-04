package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch60-go-game-dev-11"
)

func newArbiter(slots, maxPlayers int) *impl.TournamentSeedArbiter {
	return impl.NewTournamentSeedArbiter(impl.ArbiterConfig{SlotCount: slots, MaxPlayers: maxPlayers})
}

func mustRegisterPlayer(t *testing.T, a *impl.TournamentSeedArbiter, playerID string, rank int, group string) {
	t.Helper()
	if err := a.RegisterPlayer(impl.SeedPlayer{PlayerID: playerID, Rank: rank, Group: group}); err != nil {
		t.Fatalf("RegisterPlayer(%q, %d, %q) failed: %v", playerID, rank, group, err)
	}
}

func mustAssignSlots(t *testing.T, a *impl.TournamentSeedArbiter) []impl.SeedAssignment {
	t.Helper()
	layout, err := a.AssignSlots()
	if err != nil {
		t.Fatalf("AssignSlots failed: %v", err)
	}
	return layout
}

func slotFor(t *testing.T, a *impl.TournamentSeedArbiter, playerID string) int {
	t.Helper()
	assignment, ok := a.Assignment(playerID)
	if !ok {
		t.Fatalf("Assignment(%q) missing", playerID)
	}
	return assignment.Slot
}

func TestRegisterPlayerValidates(t *testing.T) {
	a := newArbiter(8, 8)
	if err := a.RegisterPlayer(impl.SeedPlayer{}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank player error = %v, want ErrInvalidRequest", err)
	}
	if err := a.RegisterPlayer(impl.SeedPlayer{PlayerID: "p1", Rank: 0, Group: "g1"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero rank error = %v, want ErrInvalidRequest", err)
	}
	if err := a.RegisterPlayer(impl.SeedPlayer{PlayerID: "p1", Rank: 1}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank group error = %v, want ErrInvalidRequest", err)
	}
	mustRegisterPlayer(t, a, "p1", 1, "g1")
	if err := a.RegisterPlayer(impl.SeedPlayer{PlayerID: "p1", Rank: 2, Group: "g2"}); !errors.Is(err, impl.ErrPlayerExists) {
		t.Fatalf("duplicate player error = %v, want ErrPlayerExists", err)
	}
}

func TestRegisterPlayerLimit(t *testing.T) {
	a := newArbiter(8, 2)
	mustRegisterPlayer(t, a, "p1", 1, "g1")
	mustRegisterPlayer(t, a, "p2", 2, "g2")
	if err := a.RegisterPlayer(impl.SeedPlayer{PlayerID: "p3", Rank: 3, Group: "g3"}); !errors.Is(err, impl.ErrLimitExceeded) {
		t.Fatalf("third player error = %v, want ErrLimitExceeded", err)
	}
}

func TestRegisterAfterAssignRejected(t *testing.T) {
	a := newArbiter(8, 8)
	mustRegisterPlayer(t, a, "p1", 1, "g1")
	mustAssignSlots(t, a)
	if err := a.RegisterPlayer(impl.SeedPlayer{PlayerID: "p2", Rank: 2, Group: "g2"}); !errors.Is(err, impl.ErrState) {
		t.Fatalf("register after assign error = %v, want ErrState", err)
	}
}

func TestAssignSlotsPlacesDistinctRanks(t *testing.T) {
	a := newArbiter(8, 8)
	mustRegisterPlayer(t, a, "p1", 1, "g1")
	mustRegisterPlayer(t, a, "p2", 2, "g2")
	mustRegisterPlayer(t, a, "p3", 3, "g3")
	layout := mustAssignSlots(t, a)
	if len(layout) != 3 {
		t.Fatalf("layout = %+v, want three assignments", layout)
	}
	for i, playerID := range []string{"p1", "p2", "p3"} {
		if got := slotFor(t, a, playerID); got != i+1 {
			t.Fatalf("slot for %s = %d, want %d", playerID, got, i+1)
		}
	}
	if a.State() != impl.ArbiterAssigned {
		t.Fatalf("state = %q, want %q", a.State(), impl.ArbiterAssigned)
	}
}

func TestAssignSlotsHonorsGroupAvoidance(t *testing.T) {
	a := newArbiter(4, 8)
	mustRegisterPlayer(t, a, "p1", 1, "g1")
	mustRegisterPlayer(t, a, "p2", 2, "g1")
	mustAssignSlots(t, a)
	if got := slotFor(t, a, "p1"); got != 1 {
		t.Fatalf("slot for p1 = %d, want 1", got)
	}
	if got := slotFor(t, a, "p2"); got != 3 {
		t.Fatalf("slot for p2 = %d, want 3 to avoid the paired slot", got)
	}
}

func TestAssignSlotsAtomicOnSlotExhausted(t *testing.T) {
	a := newArbiter(2, 8)
	mustRegisterPlayer(t, a, "p1", 1, "g1")
	mustRegisterPlayer(t, a, "p2", 2, "g1")
	if _, err := a.AssignSlots(); !errors.Is(err, impl.ErrSlotExhausted) {
		t.Fatalf("exhausted assignment error = %v, want ErrSlotExhausted", err)
	}
	if layout := a.Layout(); len(layout) != 0 {
		t.Fatalf("layout after failed assignment = %+v, want empty", layout)
	}
	if a.State() != impl.ArbiterUnassigned {
		t.Fatalf("state after failed assignment = %q, want %q", a.State(), impl.ArbiterUnassigned)
	}
	if stats := a.Stats(); stats.Assigned != 0 {
		t.Fatalf("assigned after failure = %d, want 0", stats.Assigned)
	}
}

func TestAssignSlotsTwiceRejected(t *testing.T) {
	a := newArbiter(8, 8)
	mustRegisterPlayer(t, a, "p1", 1, "g1")
	mustAssignSlots(t, a)
	if _, err := a.AssignSlots(); !errors.Is(err, impl.ErrState) {
		t.Fatalf("second assignment error = %v, want ErrState", err)
	}
}

func TestLockTransitionsAndFreezes(t *testing.T) {
	a := newArbiter(8, 8)
	mustRegisterPlayer(t, a, "p1", 1, "g1")
	mustRegisterPlayer(t, a, "p2", 2, "g2")
	mustAssignSlots(t, a)
	if err := a.Lock(); err != nil {
		t.Fatalf("Lock failed: %v", err)
	}
	if a.State() != impl.ArbiterLocked {
		t.Fatalf("state = %q, want %q", a.State(), impl.ArbiterLocked)
	}
	assignment, ok := a.Assignment("p1")
	if !ok || !assignment.Locked {
		t.Fatalf("assignment after lock = %+v/%v, want locked", assignment, ok)
	}
	if err := a.RegisterPlayer(impl.SeedPlayer{PlayerID: "p3", Rank: 3, Group: "g3"}); !errors.Is(err, impl.ErrState) {
		t.Fatalf("register after lock error = %v, want ErrState", err)
	}
	if _, err := a.Withdraw("p2"); !errors.Is(err, impl.ErrState) {
		t.Fatalf("withdraw after lock error = %v, want ErrState", err)
	}
	if err := a.Lock(); !errors.Is(err, impl.ErrState) {
		t.Fatalf("second lock error = %v, want ErrState", err)
	}
}

func TestAssignmentUnknown(t *testing.T) {
	a := newArbiter(8, 8)
	if _, ok := a.Assignment("p-missing"); ok {
		t.Fatal("unknown player reported an assignment")
	}
	mustRegisterPlayer(t, a, "p1", 1, "g1")
	mustAssignSlots(t, a)
	if _, ok := a.Assignment("p-missing"); ok {
		t.Fatal("unknown player reported an assignment after layout")
	}
	assignment, ok := a.Assignment("p1")
	if !ok || assignment.Slot != 1 || assignment.PlayerID != "p1" {
		t.Fatalf("assignment = %+v/%v, want p1 in slot 1", assignment, ok)
	}
}

func TestLayoutSortedBySlot(t *testing.T) {
	a := newArbiter(4, 8)
	mustRegisterPlayer(t, a, "p1", 1, "g1")
	mustRegisterPlayer(t, a, "p2", 2, "g1")
	mustRegisterPlayer(t, a, "p3", 3, "g2")
	mustAssignSlots(t, a)
	layout := a.Layout()
	if len(layout) != 3 {
		t.Fatalf("layout = %+v, want three assignments", layout)
	}
	for i := 1; i < len(layout); i++ {
		if layout[i-1].Slot >= layout[i].Slot {
			t.Fatalf("layout not sorted by slot: %+v", layout)
		}
	}
	if layout[0].Slot != 1 || layout[1].Slot != 2 || layout[2].Slot != 3 {
		t.Fatalf("layout slots = %+v, want 1, 2, 3", layout)
	}
}

func TestStatsAfterWithdraw(t *testing.T) {
	a := newArbiter(8, 8)
	mustRegisterPlayer(t, a, "p1", 1, "g1")
	mustRegisterPlayer(t, a, "p2", 2, "g2")
	mustRegisterPlayer(t, a, "p3", 3, "g3")
	mustAssignSlots(t, a)
	layout, err := a.Withdraw("p2")
	if err != nil || len(layout) != 2 {
		t.Fatalf("Withdraw = %+v/%v, want two remaining assignments", layout, err)
	}
	stats := a.Stats()
	if stats.Players != 2 || stats.Assigned != 2 || stats.Withdrawn != 1 || stats.State != impl.ArbiterAssigned {
		t.Fatalf("stats after withdraw = %+v, want two players, two assigned and one withdrawal", stats)
	}
}

func TestSnapshotRestorePreservesArbiter(t *testing.T) {
	a := newArbiter(8, 8)
	mustRegisterPlayer(t, a, "p1", 1, "g1")
	mustRegisterPlayer(t, a, "p2", 2, "g1")
	mustRegisterPlayer(t, a, "p3", 3, "g2")
	mustAssignSlots(t, a)
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newArbiter(8, 8)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != a.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), a.Config())
	}
	if restored.State() != impl.ArbiterAssigned {
		t.Fatalf("restored state = %q, want %q", restored.State(), impl.ArbiterAssigned)
	}
	if !reflect.DeepEqual(restored.Layout(), a.Layout()) {
		t.Fatalf("restored layout = %+v, want %+v", restored.Layout(), a.Layout())
	}
	if err := restored.Lock(); err != nil {
		t.Fatalf("lock after restore failed: %v", err)
	}
	if restored.State() != impl.ArbiterLocked {
		t.Fatalf("state after restored lock = %q, want %q", restored.State(), impl.ArbiterLocked)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	a := newArbiter(8, 8)
	mustRegisterPlayer(t, a, "p1", 1, "g1")
	mustRegisterPlayer(t, a, "p2", 2, "g2")
	mustAssignSlots(t, a)
	before := a.Layout()
	if err := a.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := a.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if !reflect.DeepEqual(a.Layout(), before) {
		t.Fatalf("layout after bad restore = %+v, want %+v", a.Layout(), before)
	}
	if a.State() != impl.ArbiterAssigned {
		t.Fatalf("state after bad restore = %q, want %q", a.State(), impl.ArbiterAssigned)
	}
}

func TestConcurrentRegisterPlayers(t *testing.T) {
	a := newArbiter(32, 32)
	const players = 16
	var wg sync.WaitGroup
	errs := make(chan error, players)
	for i := 0; i < players; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			errs <- a.RegisterPlayer(impl.SeedPlayer{
				PlayerID: "player-" + string(rune('a'+index)),
				Rank:     index + 1,
				Group:    "group-" + string(rune('a'+index)),
			})
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent register error = %v, want nil", err)
		}
	}
	if stats := a.Stats(); stats.Players != players {
		t.Fatalf("players = %d, want %d", stats.Players, players)
	}
	layout := mustAssignSlots(t, a)
	if len(layout) != players {
		t.Fatalf("layout = %+v, want %d assignments", layout, players)
	}
}

func TestWithdrawUnknownPlayer(t *testing.T) {
	a := newArbiter(8, 8)
	mustRegisterPlayer(t, a, "p1", 1, "g1")
	mustAssignSlots(t, a)
	before := a.Layout()
	if _, err := a.Withdraw("p-missing"); !errors.Is(err, impl.ErrPlayerUnknown) {
		t.Fatalf("unknown withdraw error = %v, want ErrPlayerUnknown", err)
	}
	if !reflect.DeepEqual(a.Layout(), before) {
		t.Fatalf("layout after unknown withdraw = %+v, want %+v", a.Layout(), before)
	}
	if stats := a.Stats(); stats.Players != 1 || stats.Withdrawn != 0 {
		t.Fatalf("stats after unknown withdraw = %+v, want unchanged", stats)
	}
}
