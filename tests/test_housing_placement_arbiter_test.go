package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	impl "gsb/batch60-go-game-dev-16"
)

func newHousingArbiter(width, height int) *impl.HousingPlacementArbiter {
	return impl.NewHousingPlacementArbiter(impl.HousingConfig{Width: width, Height: height})
}

func mustReserveObject(t *testing.T, a *impl.HousingPlacementArbiter, objectID string, x, y, w, h int) {
	t.Helper()
	if err := a.Reserve(objectID, x, y, w, h); err != nil {
		t.Fatalf("Reserve(%q, %d, %d, %d, %d) failed: %v", objectID, x, y, w, h, err)
	}
}

func mustPlaceObject(t *testing.T, a *impl.HousingPlacementArbiter, objectID string) impl.Placement {
	t.Helper()
	placement, err := a.Place(objectID)
	if err != nil {
		t.Fatalf("Place(%q) failed: %v", objectID, err)
	}
	return placement
}

func mustRotateObject(t *testing.T, a *impl.HousingPlacementArbiter, objectID string, turns int) impl.Placement {
	t.Helper()
	placement, err := a.Rotate(objectID, turns)
	if err != nil {
		t.Fatalf("Rotate(%q, %d) failed: %v", objectID, turns, err)
	}
	return placement
}

func TestReserveValidatesBoundsAndDuplicates(t *testing.T) {
	a := newHousingArbiter(5, 5)
	if err := a.Reserve(" ", 0, 0, 1, 1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank object error = %v, want ErrInvalidRequest", err)
	}
	if err := a.Reserve("o1", 0, 0, 0, 1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero width error = %v, want ErrInvalidRequest", err)
	}
	if err := a.Reserve("o1", -1, 0, 1, 1); !errors.Is(err, impl.ErrOutOfBounds) {
		t.Fatalf("negative origin error = %v, want ErrOutOfBounds", err)
	}
	if err := a.Reserve("o1", 4, 4, 2, 2); !errors.Is(err, impl.ErrOutOfBounds) {
		t.Fatalf("oversized rectangle error = %v, want ErrOutOfBounds", err)
	}
	mustReserveObject(t, a, "o1", 0, 0, 1, 1)
	if err := a.Reserve("o1", 1, 1, 1, 1); !errors.Is(err, impl.ErrObjectExists) {
		t.Fatalf("duplicate object error = %v, want ErrObjectExists", err)
	}
	placement, ok := a.Lookup("o1")
	if !ok || placement.State != "reserved" || placement.W != 1 || placement.H != 1 || placement.Rotation != 0 {
		t.Fatalf("placement = %+v/%v, want reserved 1x1", placement, ok)
	}
}

func TestReserveRejectsCellConflicts(t *testing.T) {
	a := newHousingArbiter(5, 5)
	mustReserveObject(t, a, "a", 0, 0, 2, 2)
	if err := a.Reserve("b", 1, 1, 2, 2); !errors.Is(err, impl.ErrCellOccupied) {
		t.Fatalf("overlapping reserve error = %v, want ErrCellOccupied", err)
	}
	if _, ok := a.Lookup("b"); ok {
		t.Fatal("conflicting reservation created a partial object")
	}
	if occupant, ok := a.OccupantAt(1, 1); !ok || occupant != "a" {
		t.Fatalf("occupant at 1,1 = %q/%v, want a", occupant, ok)
	}
	mustReserveObject(t, a, "c", 2, 2, 2, 2)
	if stats := a.Stats(); stats.Reserved != 2 || stats.OccupiedCells != 8 {
		t.Fatalf("stats = %+v, want two reservations covering eight cells", stats)
	}
}

func TestPlacePromotesReservation(t *testing.T) {
	a := newHousingArbiter(5, 5)
	mustReserveObject(t, a, "a", 1, 1, 2, 1)
	placement := mustPlaceObject(t, a, "a")
	if placement.State != "placed" || placement.W != 2 || placement.H != 1 {
		t.Fatalf("placement = %+v, want placed 2x1", placement)
	}
	if _, err := a.Place("a"); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("second place error = %v, want ErrInvalidState", err)
	}
	if _, err := a.Place("ghost"); !errors.Is(err, impl.ErrObjectNotFound) {
		t.Fatalf("place unknown object error = %v, want ErrObjectNotFound", err)
	}
}

func TestPlaceRequiresReservation(t *testing.T) {
	a := newHousingArbiter(5, 5)
	if _, err := a.Place("ghost"); !errors.Is(err, impl.ErrObjectNotFound) {
		t.Fatalf("place unknown object error = %v, want ErrObjectNotFound", err)
	}
	mustReserveObject(t, a, "a", 0, 0, 1, 1)
	if err := a.CancelReserve("a"); err != nil {
		t.Fatalf("CancelReserve failed: %v", err)
	}
	if _, err := a.Place("a"); !errors.Is(err, impl.ErrObjectNotFound) {
		t.Fatalf("place canceled object error = %v, want ErrObjectNotFound", err)
	}
}

func TestCancelReserveRemovesReservation(t *testing.T) {
	a := newHousingArbiter(5, 5)
	mustReserveObject(t, a, "a", 0, 0, 2, 2)
	if err := a.CancelReserve("a"); err != nil {
		t.Fatalf("CancelReserve failed: %v", err)
	}
	if _, ok := a.Lookup("a"); ok {
		t.Fatal("canceled reservation is still visible")
	}
	if err := a.CancelReserve("a"); !errors.Is(err, impl.ErrObjectNotFound) {
		t.Fatalf("second cancel error = %v, want ErrObjectNotFound", err)
	}
	if stats := a.Stats(); stats.Reserved != 0 {
		t.Fatalf("stats after cancel = %+v, want no reservations", stats)
	}
}

func TestRotateUsesAbsoluteQuarters(t *testing.T) {
	a := newHousingArbiter(6, 6)
	mustReserveObject(t, a, "a", 1, 1, 2, 1)
	placement := mustRotateObject(t, a, "a", 1)
	if placement.W != 1 || placement.H != 2 || placement.Rotation != 1 || placement.X != 1 || placement.Y != 1 {
		t.Fatalf("placement after one quarter = %+v, want 1x2 at 1,1", placement)
	}
	placement = mustRotateObject(t, a, "a", 2)
	if placement.W != 2 || placement.H != 1 || placement.Rotation != 2 {
		t.Fatalf("placement after two quarters = %+v, want 2x1", placement)
	}
	placement = mustRotateObject(t, a, "a", 0)
	if placement.W != 2 || placement.H != 1 || placement.Rotation != 0 {
		t.Fatalf("placement after zero quarters = %+v, want 2x1", placement)
	}
}

func TestRotateRejectsInvalidQuarterTurns(t *testing.T) {
	a := newHousingArbiter(6, 6)
	mustReserveObject(t, a, "a", 0, 0, 2, 1)
	if _, err := a.Rotate("a", 4); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("four quarters error = %v, want ErrInvalidRequest", err)
	}
	if _, err := a.Rotate("a", -1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative quarters error = %v, want ErrInvalidRequest", err)
	}
	if placement, _ := a.Lookup("a"); placement.W != 2 || placement.H != 1 || placement.Rotation != 0 {
		t.Fatalf("placement after rejected rotations = %+v, want unchanged 2x1", placement)
	}
}

func TestRotateRequiresKnownObjectAndKeepsPlacedState(t *testing.T) {
	a := newHousingArbiter(6, 6)
	if _, err := a.Rotate("ghost", 1); !errors.Is(err, impl.ErrObjectNotFound) {
		t.Fatalf("rotate unknown object error = %v, want ErrObjectNotFound", err)
	}
	mustReserveObject(t, a, "a", 0, 0, 2, 1)
	mustPlaceObject(t, a, "a")
	placement := mustRotateObject(t, a, "a", 1)
	if placement.State != "placed" || placement.W != 1 || placement.H != 2 || placement.Rotation != 1 {
		t.Fatalf("placement after rotating placed object = %+v, want placed 1x2", placement)
	}
}

func TestRemoveMarksObjectRemoved(t *testing.T) {
	a := newHousingArbiter(4, 4)
	mustReserveObject(t, a, "a", 0, 0, 1, 1)
	mustPlaceObject(t, a, "a")
	if err := a.Remove("a"); err != nil {
		t.Fatalf("Remove failed: %v", err)
	}
	placement, ok := a.Lookup("a")
	if !ok || placement.State != "removed" {
		t.Fatalf("placement after remove = %+v/%v, want removed", placement, ok)
	}
	if err := a.Remove("a"); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("second remove error = %v, want ErrInvalidState", err)
	}
	if stats := a.Stats(); stats.Removed != 1 || stats.Placed != 0 {
		t.Fatalf("stats after remove = %+v, want one removed object", stats)
	}
}

func TestRemoveRequiresPlacedState(t *testing.T) {
	a := newHousingArbiter(4, 4)
	mustReserveObject(t, a, "a", 0, 0, 1, 1)
	if err := a.Remove("a"); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("remove reserved object error = %v, want ErrInvalidState", err)
	}
	if err := a.Remove("ghost"); !errors.Is(err, impl.ErrObjectNotFound) {
		t.Fatalf("remove unknown object error = %v, want ErrObjectNotFound", err)
	}
}

func TestOccupantAtReportsReservedAndPlacedCells(t *testing.T) {
	a := newHousingArbiter(4, 4)
	mustReserveObject(t, a, "a", 0, 0, 2, 2)
	if occupant, ok := a.OccupantAt(0, 0); !ok || occupant != "a" {
		t.Fatalf("occupant at 0,0 = %q/%v, want a", occupant, ok)
	}
	if occupant, ok := a.OccupantAt(1, 1); !ok || occupant != "a" {
		t.Fatalf("occupant at 1,1 = %q/%v, want a", occupant, ok)
	}
	if _, ok := a.OccupantAt(2, 2); ok {
		t.Fatal("OccupantAt reported an empty cell")
	}
	if _, ok := a.OccupantAt(-1, 0); ok {
		t.Fatal("OccupantAt reported a negative cell")
	}
	if _, ok := a.OccupantAt(4, 0); ok {
		t.Fatal("OccupantAt reported a cell outside the plot")
	}
	mustPlaceObject(t, a, "a")
	if occupant, ok := a.OccupantAt(1, 1); !ok || occupant != "a" {
		t.Fatalf("occupant after place = %q/%v, want a", occupant, ok)
	}
}

func TestStatsCountStatesAndOccupiedCells(t *testing.T) {
	a := newHousingArbiter(6, 6)
	mustReserveObject(t, a, "a", 0, 0, 2, 2)
	mustPlaceObject(t, a, "a")
	mustReserveObject(t, a, "b", 5, 5, 1, 1)
	stats := a.Stats()
	if stats.Reserved != 1 || stats.Placed != 1 || stats.Removed != 0 || stats.OccupiedCells != 5 {
		t.Fatalf("stats = %+v, want one reserved, one placed and five cells", stats)
	}
	mustReserveObject(t, a, "c", 3, 3, 1, 1)
	mustPlaceObject(t, a, "c")
	if err := a.Remove("c"); err != nil {
		t.Fatalf("Remove(c) failed: %v", err)
	}
	stats = a.Stats()
	if stats.Reserved != 1 || stats.Placed != 1 || stats.Removed != 1 {
		t.Fatalf("stats after removal = %+v, want one removed object", stats)
	}
}

func TestConcurrentReserveSameCellSingleWinner(t *testing.T) {
	a := newHousingArbiter(4, 4)
	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		objectID := fmt.Sprintf("o%d", i)
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- a.Reserve(objectID, 1, 1, 1, 1)
		}()
	}
	wg.Wait()
	close(errs)

	successes := 0
	conflicts := 0
	for err := range errs {
		if err == nil {
			successes++
			continue
		}
		if !errors.Is(err, impl.ErrCellOccupied) {
			t.Fatalf("concurrent reserve error = %v, want ErrCellOccupied", err)
		}
		conflicts++
	}
	if successes != 1 || conflicts != workers-1 {
		t.Fatalf("successes/conflicts = %d/%d, want 1/%d", successes, conflicts, workers-1)
	}
	if stats := a.Stats(); stats.Reserved != 1 || stats.OccupiedCells != 1 {
		t.Fatalf("stats after concurrent reserve = %+v, want one reserved cell", stats)
	}
}

func TestSnapshotRestorePreservesPlacements(t *testing.T) {
	a := newHousingArbiter(6, 6)
	mustReserveObject(t, a, "a", 0, 0, 2, 2)
	mustPlaceObject(t, a, "a")
	mustReserveObject(t, a, "b", 4, 4, 2, 1)
	mustRotateObject(t, a, "b", 1)
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}

	restored := newHousingArbiter(6, 6)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	for _, objectID := range []string{"a", "b"} {
		before, _ := a.Lookup(objectID)
		after, ok := restored.Lookup(objectID)
		if !ok || after != before {
			t.Fatalf("restored %q = %+v/%v, want %+v", objectID, after, ok, before)
		}
	}
	if restored.Stats() != a.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), a.Stats())
	}
	if err := restored.Reserve("c", 0, 0, 1, 1); !errors.Is(err, impl.ErrCellOccupied) {
		t.Fatalf("reserve on restored occupancy error = %v, want ErrCellOccupied", err)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	a := newHousingArbiter(4, 4)
	mustReserveObject(t, a, "a", 0, 0, 1, 1)
	if err := a.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := a.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if _, ok := a.Lookup("a"); !ok {
		t.Fatal("bad restore removed the existing object")
	}
	if err := a.Reserve("a", 1, 1, 1, 1); !errors.Is(err, impl.ErrObjectExists) {
		t.Fatalf("duplicate reserve after bad restore error = %v, want ErrObjectExists", err)
	}
	if cfg := a.Config(); cfg.Width != 4 || cfg.Height != 4 {
		t.Fatalf("Config = %+v, want a 4x4 plot", cfg)
	}
}
