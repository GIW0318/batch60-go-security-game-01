package task

import (
	"testing"

	impl "gsb/batch60-go-game-dev-06"
)

func newPriorityTestArbiter(maxEffects int) *impl.DispelPriorityArbiter {
	return impl.NewDispelPriorityArbiter(impl.EffectConfig{MaxEffectsPerUnit: maxEffects})
}

func applyPriorityTestEffect(t *testing.T, a *impl.DispelPriorityArbiter, targetID, kind string, priority int, protected bool, duration int) impl.Effect {
	t.Helper()
	effect, err := a.Apply(targetID, kind, priority, protected, duration)
	if err != nil {
		t.Fatalf("Apply(%q, %q, %d, %v, %d) failed: %v", targetID, kind, priority, protected, duration, err)
	}
	return effect
}

func TestDispelPriorityTieProtectedAndExpireAccounting(t *testing.T) {
	a := newPriorityTestArbiter(0)

	guard := applyPriorityTestEffect(t, a, "unit", "guard", 2, true, 4)
	first := applyPriorityTestEffect(t, a, "unit", "same-first", 2, false, 3)
	second := applyPriorityTestEffect(t, a, "unit", "same-second", 2, false, 3)
	low := applyPriorityTestEffect(t, a, "unit", "low", 1, false, 2)
	high := applyPriorityTestEffect(t, a, "unit", "high", 4, false, 5)

	before := a.Active("unit")
	wantBefore := []int64{guard.ID, first.ID, second.ID, low.ID, high.ID}
	if len(before) != len(wantBefore) {
		t.Fatalf("active before dispel = %+v, want %d effects", before, len(wantBefore))
	}
	for index, id := range wantBefore {
		if before[index].ID != id {
			t.Fatalf("active before dispel id[%d] = %d, want %d", index, before[index].ID, id)
		}
	}

	dispelled, err := a.Dispel("unit", 2, 2)
	if err != nil {
		t.Fatalf("Dispel failed: %v", err)
	}
	if len(dispelled) != 2 || dispelled[0].ID != first.ID || dispelled[1].ID != second.ID {
		t.Fatalf("dispelled = %+v, want same-first then same-second", dispelled)
	}

	after := a.Active("unit")
	wantAfter := []int64{guard.ID, low.ID, high.ID}
	if len(after) != len(wantAfter) {
		t.Fatalf("active after dispel = %+v, want %d effects", after, len(wantAfter))
	}
	for index, id := range wantAfter {
		if after[index].ID != id {
			t.Fatalf("active after dispel id[%d] = %d, want %d", index, after[index].ID, id)
		}
	}
	if stats := a.Stats(); stats != (impl.DispelStats{Units: 1, Active: 3, Dispelled: 2, Expired: 0}) {
		t.Fatalf("stats after dispel = %+v", stats)
	}

	partial := applyPriorityTestEffect(t, a, "unit", "partial", 3, false, 7)
	expired, err := a.Expire("unit", 2)
	if err != nil {
		t.Fatalf("Expire failed: %v", err)
	}
	if len(expired) != 1 || expired[0].ID != low.ID || expired[0].State != impl.EffectExpired || expired[0].Remaining != 0 {
		t.Fatalf("expired = %+v, want only low at zero", expired)
	}

	active := a.Active("unit")
	remaining := map[int64]int{guard.ID: 2, high.ID: 3, partial.ID: 5}
	if len(active) != len(remaining) {
		t.Fatalf("active after expire = %+v, want %d effects", active, len(remaining))
	}
	for _, effect := range active {
		if effect.Remaining != remaining[effect.ID] {
			t.Fatalf("effect %d remaining = %d, want %d", effect.ID, effect.Remaining, remaining[effect.ID])
		}
	}
	if stats := a.Stats(); stats != (impl.DispelStats{Units: 1, Active: 3, Dispelled: 2, Expired: 1}) {
		t.Fatalf("stats after expire = %+v", stats)
	}
}
