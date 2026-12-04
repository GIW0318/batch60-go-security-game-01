package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch60-go-game-dev-03"
)

func newCorridorArbiter(maxSpan int) *impl.PathCorridorArbiter {
	return impl.NewPathCorridorArbiter(impl.CorridorConfig{MaxReservedSpanPerUnit: maxSpan})
}

func mustCorridor(t *testing.T, a *impl.PathCorridorArbiter, corridorID string, length int64) {
	t.Helper()
	if err := a.RegisterCorridor(corridorID, length); err != nil {
		t.Fatalf("RegisterCorridor(%q, %d) failed: %v", corridorID, length, err)
	}
}

func mustReserve(t *testing.T, a *impl.PathCorridorArbiter, corridorID, unitID string, start, end int64) impl.Reservation {
	t.Helper()
	reservation, err := a.Reserve(corridorID, unitID, start, end)
	if err != nil {
		t.Fatalf("Reserve(%q, %q, %d, %d) failed: %v", corridorID, unitID, start, end, err)
	}
	return reservation
}

func TestRegisterCorridorValidatesAndRejectsDuplicates(t *testing.T) {
	a := newCorridorArbiter(20)
	if err := a.RegisterCorridor(" ", 10); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank corridor error = %v, want ErrInvalidRequest", err)
	}
	if err := a.RegisterCorridor("lane-a", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero length error = %v, want ErrInvalidRequest", err)
	}
	mustCorridor(t, a, "lane-a", 100)
	if err := a.RegisterCorridor("lane-a", 50); !errors.Is(err, impl.ErrCorridorExists) {
		t.Fatalf("duplicate corridor error = %v, want ErrCorridorExists", err)
	}
	if _, err := a.Reserve("lane-missing", "unit-1", 0, 5); !errors.Is(err, impl.ErrCorridorNotFound) {
		t.Fatalf("reserve on unknown corridor error = %v, want ErrCorridorNotFound", err)
	}
	info, ok := a.Corridor("lane-a")
	if !ok || info.CorridorID != "lane-a" || info.Length != 100 {
		t.Fatalf("Corridor = %+v/%v, want lane-a with length 100", info, ok)
	}
	if _, ok := a.Corridor("lane-missing"); ok {
		t.Fatal("Corridor reported an unregistered corridor")
	}
}

func TestReserveRejectsInvalidInterval(t *testing.T) {
	a := newCorridorArbiter(20)
	mustCorridor(t, a, "lane-a", 10)
	cases := []struct {
		start int64
		end   int64
	}{
		{-1, 3},
		{3, 3},
		{6, 4},
		{8, 11},
	}
	for _, c := range cases {
		if _, err := a.Reserve("lane-a", "unit-1", c.start, c.end); !errors.Is(err, impl.ErrInvalidInterval) {
			t.Fatalf("Reserve(%d, %d) error = %v, want ErrInvalidInterval", c.start, c.end, err)
		}
	}
	if stats := a.Stats(); stats.ActiveReservations != 0 || stats.ReservedSpan != 0 {
		t.Fatalf("stats after rejected intervals = %+v, want no occupancy", stats)
	}
}

func TestReserveCreatesActiveReservation(t *testing.T) {
	a := newCorridorArbiter(20)
	mustCorridor(t, a, "lane-a", 100)
	reservation := mustReserve(t, a, "lane-a", "unit-1", 10, 20)
	if reservation.ID <= 0 || !reservation.Active {
		t.Fatalf("reservation = %+v, want a positive id and active state", reservation)
	}
	if reservation.CorridorID != "lane-a" || reservation.UnitID != "unit-1" || reservation.Start != 10 || reservation.End != 20 {
		t.Fatalf("reservation identity = %+v, want lane-a/unit-1/[10,20)", reservation)
	}
	looked, ok := a.Lookup(reservation.ID)
	if !ok || looked != reservation {
		t.Fatalf("Lookup = %+v/%v, want %+v", looked, ok, reservation)
	}
	stats := a.Stats()
	if stats.Corridors != 1 || stats.Units != 1 || stats.ActiveReservations != 1 || stats.ReservedSpan != 10 || stats.ReleasedReservations != 0 {
		t.Fatalf("stats = %+v, want one corridor, one unit and a span of 10", stats)
	}
}

func TestReserveSameIntervalConflicts(t *testing.T) {
	a := newCorridorArbiter(20)
	mustCorridor(t, a, "lane-a", 100)
	first := mustReserve(t, a, "lane-a", "unit-1", 10, 20)
	if _, err := a.Reserve("lane-a", "unit-2", 10, 20); !errors.Is(err, impl.ErrCorridorConflict) {
		t.Fatalf("same interval error = %v, want ErrCorridorConflict", err)
	}
	stats := a.Stats()
	if stats.ActiveReservations != 1 || stats.ReservedSpan != 10 {
		t.Fatalf("stats after conflict = %+v, want the first reservation only", stats)
	}
	looked, ok := a.Lookup(first.ID)
	if !ok || looked.UnitID != "unit-1" {
		t.Fatalf("Lookup after conflict = %+v/%v, want the first reservation", looked, ok)
	}
}

func TestAdjacentIntervalsBothReserve(t *testing.T) {
	a := newCorridorArbiter(20)
	mustCorridor(t, a, "lane-a", 100)
	left := mustReserve(t, a, "lane-a", "unit-1", 0, 5)
	right := mustReserve(t, a, "lane-a", "unit-2", 5, 10)
	if left.End != right.Start {
		t.Fatalf("adjacent reservation bounds = %d and %d, want a shared boundary", left.End, right.Start)
	}
	if stats := a.Stats(); stats.ActiveReservations != 2 || stats.ReservedSpan != 10 || stats.Units != 2 {
		t.Fatalf("stats = %+v, want two adjacent reservations", stats)
	}
}

func TestSpanBudgetRejectsOverrun(t *testing.T) {
	a := newCorridorArbiter(10)
	mustCorridor(t, a, "lane-a", 100)
	first := mustReserve(t, a, "lane-a", "unit-1", 0, 6)
	if _, err := a.Reserve("lane-a", "unit-1", 10, 20); !errors.Is(err, impl.ErrSpanBudget) {
		t.Fatalf("over-budget error = %v, want ErrSpanBudget", err)
	}
	stats := a.Stats()
	if stats.ActiveReservations != 1 || stats.ReservedSpan != 6 || stats.Units != 1 {
		t.Fatalf("stats after budget rejection = %+v, want the first reservation only", stats)
	}
	if _, ok := a.Lookup(first.ID); !ok {
		t.Fatal("budget rejection dropped the existing reservation")
	}
	other := mustReserve(t, a, "lane-a", "unit-2", 20, 24)
	if other.UnitID != "unit-2" {
		t.Fatalf("second unit reservation = %+v, want unit-2", other)
	}
	if stats := a.Stats(); stats.Units != 2 || stats.ActiveReservations != 2 || stats.ReservedSpan != 10 {
		t.Fatalf("stats after second unit = %+v, want two active units", stats)
	}
}

func TestReleaseClosesReservation(t *testing.T) {
	a := newCorridorArbiter(20)
	mustCorridor(t, a, "lane-a", 100)
	reservation := mustReserve(t, a, "lane-a", "unit-1", 10, 20)
	if err := a.Release(reservation.ID); err != nil {
		t.Fatalf("Release failed: %v", err)
	}
	if _, ok := a.Lookup(reservation.ID); ok {
		t.Fatal("Lookup still reports a released reservation")
	}
	if err := a.Release(reservation.ID); !errors.Is(err, impl.ErrReservationClosed) {
		t.Fatalf("second release error = %v, want ErrReservationClosed", err)
	}
	if err := a.Release(99999); !errors.Is(err, impl.ErrReservationNotFound) {
		t.Fatalf("unknown release error = %v, want ErrReservationNotFound", err)
	}
	stats := a.Stats()
	if stats.ActiveReservations != 0 || stats.ReleasedReservations != 1 || stats.Units != 0 {
		t.Fatalf("stats after release = %+v, want no active reservation and one release", stats)
	}
}

func TestReleaseUnitReleasesAllReservations(t *testing.T) {
	a := newCorridorArbiter(20)
	mustCorridor(t, a, "lane-a", 100)
	mustReserve(t, a, "lane-a", "unit-1", 0, 5)
	mustReserve(t, a, "lane-a", "unit-1", 10, 15)
	mustReserve(t, a, "lane-a", "unit-2", 20, 25)
	if released := a.ReleaseUnit("unit-1"); released != 2 {
		t.Fatalf("ReleaseUnit(unit-1) = %d, want 2", released)
	}
	if released := a.ReleaseUnit("unit-1"); released != 0 {
		t.Fatalf("second ReleaseUnit(unit-1) = %d, want 0", released)
	}
	stats := a.Stats()
	if stats.ActiveReservations != 1 || stats.ReleasedReservations != 2 || stats.Units != 1 {
		t.Fatalf("stats after unit release = %+v, want one active reservation", stats)
	}
	if released := a.ReleaseUnit("unit-2"); released != 1 {
		t.Fatalf("ReleaseUnit(unit-2) = %d, want 1", released)
	}
	if stats := a.Stats(); stats.ActiveReservations != 0 || stats.ReleasedReservations != 3 {
		t.Fatalf("stats after all releases = %+v, want three releases", stats)
	}
}

func TestOverlapsOrdersActiveReservations(t *testing.T) {
	a := newCorridorArbiter(20)
	mustCorridor(t, a, "lane-a", 100)
	later := mustReserve(t, a, "lane-a", "unit-1", 30, 40)
	earliest := mustReserve(t, a, "lane-a", "unit-2", 0, 10)
	middle := mustReserve(t, a, "lane-a", "unit-3", 10, 20)
	active := a.Overlaps("lane-a")
	if len(active) != 3 {
		t.Fatalf("Overlaps returned %d reservations, want 3", len(active))
	}
	if active[0].ID != earliest.ID || active[1].ID != middle.ID || active[2].ID != later.ID {
		t.Fatalf("Overlaps order = %d,%d,%d, want %d,%d,%d", active[0].ID, active[1].ID, active[2].ID, earliest.ID, middle.ID, later.ID)
	}
	if len(a.Overlaps("lane-missing")) != 0 {
		t.Fatal("Overlaps reported reservations on an unknown corridor")
	}
}

func TestConcurrentSameIntervalSingleWinner(t *testing.T) {
	a := newCorridorArbiter(20)
	mustCorridor(t, a, "lane-a", 100)

	const workers = 8
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		unitID := "unit-" + string(rune('a'+i))
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := a.Reserve("lane-a", unitID, 10, 20)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	successes := 0
	conflicts := 0
	for err := range errs {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, impl.ErrCorridorConflict):
			conflicts++
		default:
			t.Fatalf("unexpected concurrent reserve error: %v", err)
		}
	}
	if successes != 1 || conflicts != workers-1 {
		t.Fatalf("concurrent result = %d successes and %d conflicts, want 1 and %d", successes, conflicts, workers-1)
	}
	if stats := a.Stats(); stats.ActiveReservations != 1 || stats.ReservedSpan != 10 {
		t.Fatalf("stats after concurrent reserve = %+v, want exactly one reservation", stats)
	}
}

func TestConcurrentAdjacentReservationsAllSucceed(t *testing.T) {
	a := newCorridorArbiter(60)
	mustCorridor(t, a, "lane-a", 100)

	const workers = 4
	results := make(chan impl.Reservation, workers)
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		index := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			reservation, err := a.Reserve("lane-a", "unit-"+string(rune('a'+index)), int64(index*5), int64(index*5+5))
			results <- reservation
			errs <- err
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent adjacent reserve error = %v, want nil", err)
		}
	}
	seen := map[int64]bool{}
	for reservation := range results {
		if seen[reservation.ID] {
			t.Fatalf("duplicate reservation id %d", reservation.ID)
		}
		seen[reservation.ID] = true
	}
	if stats := a.Stats(); stats.ActiveReservations != workers || stats.ReservedSpan != 20 {
		t.Fatalf("stats after concurrent adjacent reserves = %+v, want four reservations", stats)
	}
}

func TestSnapshotRestorePreservesReservations(t *testing.T) {
	a := newCorridorArbiter(20)
	mustCorridor(t, a, "lane-a", 100)
	kept := mustReserve(t, a, "lane-a", "unit-1", 0, 5)
	released := mustReserve(t, a, "lane-a", "unit-2", 10, 15)
	if err := a.Release(released.ID); err != nil {
		t.Fatalf("Release failed: %v", err)
	}
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newCorridorArbiter(20)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if _, ok := restored.Lookup(released.ID); ok {
		t.Fatal("restored arbiter revived a released reservation")
	}
	looked, ok := restored.Lookup(kept.ID)
	if !ok || looked.UnitID != "unit-1" || looked.Start != 0 || looked.End != 5 {
		t.Fatalf("restored reservation = %+v/%v, want the kept interval", looked, ok)
	}
	if restored.Stats() != a.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), a.Stats())
	}
	next := mustReserve(t, restored, "lane-a", "unit-3", 20, 25)
	if next.ID <= released.ID {
		t.Fatalf("reservation id after restore = %d, want greater than %d", next.ID, released.ID)
	}
	info, ok := restored.Corridor("lane-a")
	if !ok || info.Length != 100 {
		t.Fatalf("restored corridor = %+v/%v, want lane-a with length 100", info, ok)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	a := newCorridorArbiter(20)
	mustCorridor(t, a, "lane-a", 100)
	reservation := mustReserve(t, a, "lane-a", "unit-1", 10, 20)
	before := a.Stats()
	if err := a.Restore([]byte("not-a-corridor-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := a.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if after := a.Stats(); after != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", after, before)
	}
	looked, ok := a.Lookup(reservation.ID)
	if !ok || looked.UnitID != "unit-1" {
		t.Fatalf("Lookup after bad restore = %+v/%v, want the original reservation", looked, ok)
	}
}

func TestStatsTrackUnitsAndReleases(t *testing.T) {
	a := newCorridorArbiter(30)
	mustCorridor(t, a, "lane-a", 100)
	first := mustReserve(t, a, "lane-a", "unit-1", 0, 5)
	second := mustReserve(t, a, "lane-a", "unit-1", 10, 15)
	mustReserve(t, a, "lane-a", "unit-2", 20, 25)
	if stats := a.Stats(); stats.Units != 2 || stats.ActiveReservations != 3 || stats.ReleasedReservations != 0 {
		t.Fatalf("stats before release = %+v, want three active reservations of two units", stats)
	}
	if err := a.Release(first.ID); err != nil {
		t.Fatalf("Release failed: %v", err)
	}
	if stats := a.Stats(); stats.Units != 2 || stats.ActiveReservations != 2 || stats.ReleasedReservations != 1 {
		t.Fatalf("stats after first release = %+v, want unit-1 still active", stats)
	}
	if err := a.Release(second.ID); err != nil {
		t.Fatalf("Release failed: %v", err)
	}
	if stats := a.Stats(); stats.Units != 1 || stats.ActiveReservations != 1 || stats.ReleasedReservations != 2 {
		t.Fatalf("stats after second release = %+v, want only unit-2 active", stats)
	}
}

func TestCorridorConfigIsReported(t *testing.T) {
	a := newCorridorArbiter(7)
	if got := a.Config().MaxReservedSpanPerUnit; got != 7 {
		t.Fatalf("Config bound = %d, want 7", got)
	}
	mustCorridor(t, a, "lane-a", 40)
	reservation := mustReserve(t, a, "lane-a", "unit-1", 0, 7)
	if reservation.End != 7 {
		t.Fatalf("reservation end = %d, want 7", reservation.End)
	}
	if got := a.Config().MaxReservedSpanPerUnit; got != 7 {
		t.Fatalf("Config bound after reservation = %d, want 7", got)
	}
}
