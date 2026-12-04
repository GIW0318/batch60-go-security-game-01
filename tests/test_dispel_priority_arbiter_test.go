package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch60-go-game-dev-06"
)

func newDispelArbiter(maxEffects int) *impl.DispelPriorityArbiter {
	return impl.NewDispelPriorityArbiter(impl.EffectConfig{MaxEffectsPerUnit: maxEffects})
}

func mustApply(t *testing.T, a *impl.DispelPriorityArbiter, targetID, kind string, priority int, protected bool, duration int) impl.Effect {
	t.Helper()
	effect, err := a.Apply(targetID, kind, priority, protected, duration)
	if err != nil {
		t.Fatalf("Apply(%q, %q, %d, %v, %d) failed: %v", targetID, kind, priority, protected, duration, err)
	}
	return effect
}

func TestApplyValidatesInputs(t *testing.T) {
	a := newDispelArbiter(0)
	if _, err := a.Apply(" ", "burn", 1, false, 3); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank target error = %v, want ErrInvalidRequest", err)
	}
	if _, err := a.Apply("target-1", "", 1, false, 3); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank kind error = %v, want ErrInvalidRequest", err)
	}
	if _, err := a.Apply("target-1", "burn", -1, false, 3); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative priority error = %v, want ErrInvalidRequest", err)
	}
	if _, err := a.Apply("target-1", "burn", 1, false, 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero duration error = %v, want ErrInvalidRequest", err)
	}
	effect := mustApply(t, a, "target-1", "burn", 2, false, 3)
	if effect.ID <= 0 || effect.AppliedSeq <= 0 || effect.State != impl.EffectActive {
		t.Fatalf("effect = %+v, want a positive id and active state", effect)
	}
	if effect.TargetID != "target-1" || effect.Kind != "burn" || effect.Priority != 2 || effect.Remaining != 3 {
		t.Fatalf("effect fields = %+v, want target-1/burn/priority 2/remaining 3", effect)
	}
	if count := a.EffectCount("target-1"); count != 1 {
		t.Fatalf("effect count = %d, want 1", count)
	}
}

func TestApplyAssignsIncreasingIdentifiers(t *testing.T) {
	a := newDispelArbiter(0)
	first := mustApply(t, a, "target-1", "burn", 1, false, 3)
	second := mustApply(t, a, "target-1", "chill", 2, false, 3)
	third := mustApply(t, a, "target-2", "poison", 3, false, 3)
	if !(first.ID < second.ID && second.ID < third.ID) {
		t.Fatalf("effect ids = %d,%d,%d, want strictly increasing", first.ID, second.ID, third.ID)
	}
	if !(first.AppliedSeq < second.AppliedSeq && second.AppliedSeq < third.AppliedSeq) {
		t.Fatalf("applied sequences = %d,%d,%d, want strictly increasing", first.AppliedSeq, second.AppliedSeq, third.AppliedSeq)
	}
}

func TestApplyEnforcesEffectBudget(t *testing.T) {
	a := newDispelArbiter(2)
	if got := a.Config().MaxEffectsPerUnit; got != 2 {
		t.Fatalf("config bound = %d, want 2", got)
	}
	mustApply(t, a, "target-1", "burn", 1, false, 3)
	mustApply(t, a, "target-1", "chill", 2, true, 3)
	if _, err := a.Apply("target-1", "poison", 3, false, 3); !errors.Is(err, impl.ErrEffectBudget) {
		t.Fatalf("over-budget error = %v, want ErrEffectBudget", err)
	}
	if count := a.EffectCount("target-1"); count != 2 {
		t.Fatalf("effect count = %d, want 2", count)
	}
	if stats := a.Stats(); stats.Active != 2 || stats.Dispelled != 0 || stats.Expired != 0 {
		t.Fatalf("stats = %+v, want two active effects", stats)
	}
}

func TestDispelValidatesArguments(t *testing.T) {
	a := newDispelArbiter(0)
	if _, err := a.Dispel("target-missing", 3, 1); !errors.Is(err, impl.ErrTargetNotFound) {
		t.Fatalf("unknown target dispel error = %v, want ErrTargetNotFound", err)
	}
	mustApply(t, a, "target-1", "burn", 2, false, 3)
	if _, err := a.Dispel("target-1", 3, 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero count error = %v, want ErrInvalidRequest", err)
	}
	if _, err := a.Dispel("target-1", 3, -1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative count error = %v, want ErrInvalidRequest", err)
	}
	if _, err := a.Dispel("target-1", -1, 1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative priority bound error = %v, want ErrInvalidRequest", err)
	}
}

func TestDispelTakesHighestPriorityFirst(t *testing.T) {
	a := newDispelArbiter(0)
	mustApply(t, a, "target-1", "low", 1, false, 3)
	mustApply(t, a, "target-1", "middle", 3, false, 3)
	mustApply(t, a, "target-1", "high", 5, false, 3)
	dispelled, err := a.Dispel("target-1", 5, 2)
	if err != nil {
		t.Fatalf("Dispel failed: %v", err)
	}
	if len(dispelled) != 2 {
		t.Fatalf("dispelled effects = %d, want 2", len(dispelled))
	}
	if dispelled[0].Kind != "high" || dispelled[1].Kind != "middle" {
		t.Fatalf("dispelled order = %q,%q, want high then middle", dispelled[0].Kind, dispelled[1].Kind)
	}
	if dispelled[0].State != impl.EffectDispelled || dispelled[1].State != impl.EffectDispelled {
		t.Fatalf("dispelled states = %v/%v, want EffectDispelled", dispelled[0].State, dispelled[1].State)
	}
	active := a.Active("target-1")
	if len(active) != 1 || active[0].Kind != "low" {
		t.Fatalf("active effects = %+v, want the low priority effect", active)
	}
	if stats := a.Stats(); stats.Active != 1 || stats.Dispelled != 2 {
		t.Fatalf("stats = %+v, want one active and two dispelled effects", stats)
	}
}

func TestDispelRespectsCountLimit(t *testing.T) {
	a := newDispelArbiter(0)
	mustApply(t, a, "target-1", "first", 4, false, 3)
	mustApply(t, a, "target-1", "second", 2, false, 3)
	dispelled, err := a.Dispel("target-1", 5, 1)
	if err != nil {
		t.Fatalf("Dispel failed: %v", err)
	}
	if len(dispelled) != 1 || dispelled[0].Kind != "first" {
		t.Fatalf("dispelled = %+v, want only the priority 4 effect", dispelled)
	}
	active := a.Active("target-1")
	if len(active) != 1 || active[0].Kind != "second" {
		t.Fatalf("active = %+v, want the priority 2 effect", active)
	}
}

func TestDispelSkipsEffectsAbovePriorityBound(t *testing.T) {
	a := newDispelArbiter(0)
	mustApply(t, a, "target-1", "weak", 1, false, 3)
	mustApply(t, a, "target-1", "strong", 5, false, 3)
	dispelled, err := a.Dispel("target-1", 2, 5)
	if err != nil {
		t.Fatalf("Dispel failed: %v", err)
	}
	if len(dispelled) != 1 || dispelled[0].Kind != "weak" {
		t.Fatalf("dispelled = %+v, want only the priority 1 effect", dispelled)
	}
	active := a.Active("target-1")
	if len(active) != 1 || active[0].Kind != "strong" {
		t.Fatalf("active = %+v, want the priority 5 effect", active)
	}
}

func TestExpireDecrementsRemaining(t *testing.T) {
	a := newDispelArbiter(0)
	mustApply(t, a, "target-1", "burn", 1, false, 5)
	expired, err := a.Expire("target-1", 2)
	if err != nil {
		t.Fatalf("Expire failed: %v", err)
	}
	if len(expired) != 0 {
		t.Fatalf("expired effects = %d, want 0", len(expired))
	}
	active := a.Active("target-1")
	if len(active) != 1 || active[0].Remaining != 3 {
		t.Fatalf("active = %+v, want remaining 3", active)
	}
	if stats := a.Stats(); stats.Expired != 0 {
		t.Fatalf("expired count = %d, want 0", stats.Expired)
	}
}

func TestExpireRemovesEffectsAtZero(t *testing.T) {
	a := newDispelArbiter(0)
	short := mustApply(t, a, "target-1", "short", 1, false, 2)
	mustApply(t, a, "target-1", "long", 2, false, 5)
	expired, err := a.Expire("target-1", 2)
	if err != nil {
		t.Fatalf("Expire failed: %v", err)
	}
	if len(expired) != 1 || expired[0].ID != short.ID {
		t.Fatalf("expired = %+v, want the short effect", expired)
	}
	if expired[0].State != impl.EffectExpired || expired[0].Remaining != 0 {
		t.Fatalf("expired effect = %+v, want expired with zero remaining", expired[0])
	}
	active := a.Active("target-1")
	if len(active) != 1 || active[0].Kind != "long" || active[0].Remaining != 3 {
		t.Fatalf("active = %+v, want the long effect with remaining 3", active)
	}
	if stats := a.Stats(); stats.Active != 1 || stats.Expired != 1 {
		t.Fatalf("stats = %+v, want one active and one expired effect", stats)
	}
}

func TestExpireValidatesArguments(t *testing.T) {
	a := newDispelArbiter(0)
	if _, err := a.Expire("target-missing", 1); !errors.Is(err, impl.ErrTargetNotFound) {
		t.Fatalf("unknown target expire error = %v, want ErrTargetNotFound", err)
	}
	mustApply(t, a, "target-1", "burn", 1, false, 5)
	if _, err := a.Expire("target-1", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero ticks error = %v, want ErrInvalidRequest", err)
	}
	if _, err := a.Expire("target-1", -2); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative ticks error = %v, want ErrInvalidRequest", err)
	}
	if count := a.EffectCount("target-1"); count != 1 {
		t.Fatalf("effect count after rejected expiries = %d, want 1", count)
	}
}

func TestLookupReportsDispelledAndActiveStates(t *testing.T) {
	a := newDispelArbiter(0)
	active := mustApply(t, a, "target-1", "keep", 1, false, 3)
	doomed := mustApply(t, a, "target-1", "remove", 4, false, 3)
	if _, err := a.Dispel("target-1", 5, 1); err != nil {
		t.Fatalf("Dispel failed: %v", err)
	}
	looked, ok := a.Lookup(doomed.ID)
	if !ok || looked.State != impl.EffectDispelled {
		t.Fatalf("Lookup dispelled = %+v/%v, want EffectDispelled", looked, ok)
	}
	looked, ok = a.Lookup(active.ID)
	if !ok || looked.State != impl.EffectActive || looked.Remaining != 3 {
		t.Fatalf("Lookup active = %+v/%v, want an active effect", looked, ok)
	}
	if _, ok := a.Lookup(99999); ok {
		t.Fatal("Lookup reported an effect that was never applied")
	}
}

func TestActiveOrdersByApplicationSequence(t *testing.T) {
	a := newDispelArbiter(0)
	first := mustApply(t, a, "target-1", "first", 3, false, 3)
	second := mustApply(t, a, "target-1", "second", 1, false, 3)
	third := mustApply(t, a, "target-1", "third", 2, false, 3)
	active := a.Active("target-1")
	if len(active) != 3 {
		t.Fatalf("active effects = %d, want 3", len(active))
	}
	if active[0].ID != first.ID || active[1].ID != second.ID || active[2].ID != third.ID {
		t.Fatalf("active order = %d,%d,%d, want application order", active[0].ID, active[1].ID, active[2].ID)
	}
	if count := a.EffectCount("target-1"); count != 3 {
		t.Fatalf("effect count = %d, want 3", count)
	}
	if len(a.Active("target-missing")) != 0 {
		t.Fatal("Active reported effects for an unknown target")
	}
}

func TestConcurrentApplyAssignsUniqueIdentifiers(t *testing.T) {
	a := newDispelArbiter(0)

	const workers = 16
	ids := make(chan int64, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		index := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			effect, err := a.Apply("target-1", "kind-"+string(rune('a'+index)), 1, false, 3)
			if err != nil {
				t.Errorf("concurrent apply failed: %v", err)
				return
			}
			ids <- effect.ID
		}()
	}
	wg.Wait()
	close(ids)
	seen := map[int64]bool{}
	for id := range ids {
		if seen[id] {
			t.Fatalf("duplicate effect id %d", id)
		}
		seen[id] = true
	}
	if len(seen) != workers {
		t.Fatalf("unique effect ids = %d, want %d", len(seen), workers)
	}
	if count := a.EffectCount("target-1"); count != workers {
		t.Fatalf("effect count = %d, want %d", count, workers)
	}
	if stats := a.Stats(); stats.Active != workers {
		t.Fatalf("stats = %+v, want %d active effects", stats, workers)
	}
}

func TestSnapshotRestorePreservesStack(t *testing.T) {
	a := newDispelArbiter(0)
	mustApply(t, a, "target-1", "first", 1, false, 5)
	second := mustApply(t, a, "target-1", "second", 3, false, 4)
	mustApply(t, a, "target-1", "third", 2, false, 5)
	if _, err := a.Dispel("target-1", 3, 1); err != nil {
		t.Fatalf("Dispel failed: %v", err)
	}
	if _, err := a.Expire("target-1", 2); err != nil {
		t.Fatalf("Expire failed: %v", err)
	}
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newDispelArbiter(0)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Stats() != a.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), a.Stats())
	}
	looked, ok := restored.Lookup(second.ID)
	if !ok || looked.State != impl.EffectDispelled {
		t.Fatalf("restored dispelled effect = %+v/%v, want EffectDispelled", looked, ok)
	}
	active := restored.Active("target-1")
	if len(active) != 2 {
		t.Fatalf("restored active effects = %d, want 2", len(active))
	}
	for _, effect := range active {
		if effect.Remaining != 3 {
			t.Fatalf("restored remaining = %d, want 3", effect.Remaining)
		}
	}
	fresh := mustApply(t, restored, "target-1", "fourth", 4, false, 3)
	if fresh.ID <= second.ID {
		t.Fatalf("new effect id = %d, want greater than %d", fresh.ID, second.ID)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	a := newDispelArbiter(0)
	mustApply(t, a, "target-1", "burn", 1, false, 4)
	before := a.Stats()
	if err := a.Restore([]byte("not-an-effect-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := a.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if after := a.Stats(); after != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", after, before)
	}
	active := a.Active("target-1")
	if len(active) != 1 || active[0].Remaining != 4 {
		t.Fatalf("active after bad restore = %+v, want the original effect", active)
	}
	mustApply(t, a, "target-1", "extra", 2, false, 3)
}
