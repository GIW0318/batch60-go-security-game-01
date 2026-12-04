package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	impl "gsb/batch60-go-game-other-01"
)

func newInputArbiter(maxBindings int) *impl.InputBindingArbiter {
	return impl.NewInputBindingArbiter(impl.BindingConfig{MaxBindings: maxBindings})
}

func keyboardCombo(key string) impl.InputCombo {
	return impl.InputCombo{Device: "keyboard", Key: key}
}

func mustBind(t *testing.T, a *impl.InputBindingArbiter, combo impl.InputCombo, actionID string) {
	t.Helper()
	if err := a.Bind(combo, actionID); err != nil {
		t.Fatalf("Bind(%+v, %q) failed: %v", combo, actionID, err)
	}
}

func TestBindValidatesInput(t *testing.T) {
	a := newInputArbiter(8)
	if err := a.Bind(impl.InputCombo{Device: "keyboard", Key: ""}, "jump"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank key error = %v, want ErrInvalidRequest", err)
	}
	if err := a.Bind(impl.InputCombo{Device: "", Key: "K"}, "jump"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank device error = %v, want ErrInvalidRequest", err)
	}
	if err := a.Bind(keyboardCombo("K"), ""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank action error = %v, want ErrInvalidRequest", err)
	}
	if err := a.Bind(impl.InputCombo{Device: "keyboard", Key: "K", Modifiers: []string{""}}, "jump"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank modifier error = %v, want ErrInvalidRequest", err)
	}
	if stats := a.Stats(); stats.Bindings != 0 {
		t.Fatalf("binding count after rejected binds = %d, want 0", stats.Bindings)
	}
}

func TestBindConflictRejectsDifferentAction(t *testing.T) {
	a := newInputArbiter(8)
	mustBind(t, a, keyboardCombo("K"), "jump")
	if err := a.Bind(keyboardCombo("K"), "dash"); !errors.Is(err, impl.ErrBindingConflict) {
		t.Fatalf("conflicting bind error = %v, want ErrBindingConflict", err)
	}
	action, ok := a.Resolve(keyboardCombo("K"))
	if !ok || action != "jump" {
		t.Fatalf("Resolve = %q/%v, want jump", action, ok)
	}
	if a.State() != impl.ArbiterConflicted {
		t.Fatalf("state = %v, want conflicted", a.State())
	}
	stats := a.Stats()
	if stats.Bindings != 1 || stats.Actions != 1 || stats.Conflicts != 1 {
		t.Fatalf("stats = %+v, want one binding, one action and one conflict", stats)
	}
}

func TestBindIdempotentSameAction(t *testing.T) {
	a := newInputArbiter(8)
	if err := a.Bind(keyboardCombo("K"), "jump"); err != nil {
		t.Fatalf("first Bind failed: %v", err)
	}
	if err := a.Bind(keyboardCombo("K"), "jump"); err != nil {
		t.Fatalf("second Bind failed: %v", err)
	}
	stats := a.Stats()
	if stats.Bindings != 1 || stats.Actions != 1 || stats.Conflicts != 0 {
		t.Fatalf("stats = %+v, want one binding and no conflict", stats)
	}
	if a.State() != impl.ArbiterBound {
		t.Fatalf("state = %v, want bound", a.State())
	}
}

func TestBindBudget(t *testing.T) {
	a := newInputArbiter(1)
	mustBind(t, a, keyboardCombo("K"), "jump")
	if err := a.Bind(keyboardCombo("L"), "dash"); !errors.Is(err, impl.ErrBindingBudget) {
		t.Fatalf("over-budget bind error = %v, want ErrBindingBudget", err)
	}
	if err := a.Bind(keyboardCombo("K"), "jump"); err != nil {
		t.Fatalf("idempotent bind at budget failed: %v", err)
	}
	if stats := a.Stats(); stats.Bindings != 1 {
		t.Fatalf("binding count = %d, want 1", stats.Bindings)
	}
}

func TestBindMultipleCombosForSameAction(t *testing.T) {
	a := newInputArbiter(8)
	mustBind(t, a, keyboardCombo("K"), "jump")
	mustBind(t, a, keyboardCombo("L"), "jump")
	for _, combo := range []impl.InputCombo{keyboardCombo("K"), keyboardCombo("L")} {
		action, ok := a.Resolve(combo)
		if !ok || action != "jump" {
			t.Fatalf("Resolve(%+v) = %q/%v, want jump", combo, action, ok)
		}
	}
	stats := a.Stats()
	if stats.Bindings != 2 || stats.Actions != 1 {
		t.Fatalf("stats = %+v, want two bindings for one action", stats)
	}
}

func TestBindDistinctDeviceSameKey(t *testing.T) {
	a := newInputArbiter(8)
	mustBind(t, a, keyboardCombo("K"), "jump")
	mustBind(t, a, impl.InputCombo{Device: "gamepad", Key: "K"}, "dash")
	action, ok := a.Resolve(keyboardCombo("K"))
	if !ok || action != "jump" {
		t.Fatalf("keyboard Resolve = %q/%v, want jump", action, ok)
	}
	action, ok = a.Resolve(impl.InputCombo{Device: "gamepad", Key: "K"})
	if !ok || action != "dash" {
		t.Fatalf("gamepad Resolve = %q/%v, want dash", action, ok)
	}
	stats := a.Stats()
	if stats.Bindings != 2 || stats.Actions != 2 {
		t.Fatalf("stats = %+v, want two bindings and two actions", stats)
	}
}

func TestUnbind(t *testing.T) {
	a := newInputArbiter(8)
	mustBind(t, a, keyboardCombo("K"), "jump")
	if err := a.Unbind(keyboardCombo("L")); !errors.Is(err, impl.ErrBindingNotFound) {
		t.Fatalf("unknown unbind error = %v, want ErrBindingNotFound", err)
	}
	if err := a.Unbind(impl.InputCombo{Device: "keyboard", Key: ""}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank unbind error = %v, want ErrInvalidRequest", err)
	}
	if err := a.Unbind(keyboardCombo("K")); err != nil {
		t.Fatalf("Unbind failed: %v", err)
	}
	if _, ok := a.Resolve(keyboardCombo("K")); ok {
		t.Fatal("Resolve returned a binding after Unbind")
	}
	if stats := a.Stats(); stats.Bindings != 0 {
		t.Fatalf("binding count = %d, want 0", stats.Bindings)
	}
}

func TestResolveUnknownAndBound(t *testing.T) {
	a := newInputArbiter(8)
	if action, ok := a.Resolve(keyboardCombo("K")); ok || action != "" {
		t.Fatalf("unknown Resolve = %q/%v, want empty/false", action, ok)
	}
	if action, ok := a.Resolve(impl.InputCombo{Device: "keyboard", Key: ""}); ok || action != "" {
		t.Fatalf("invalid Resolve = %q/%v, want empty/false", action, ok)
	}
	mustBind(t, a, keyboardCombo("K"), "jump")
	if action, ok := a.Resolve(keyboardCombo("K")); !ok || action != "jump" {
		t.Fatalf("bound Resolve = %q/%v, want jump", action, ok)
	}
}

func TestBindingsListingSorted(t *testing.T) {
	a := newInputArbiter(8)
	mustBind(t, a, keyboardCombo("b"), "dash")
	mustBind(t, a, keyboardCombo("a"), "jump")
	mustBind(t, a, impl.InputCombo{Device: "gamepad", Key: "k"}, "duck")
	bindings := a.Bindings()
	if len(bindings) != 3 {
		t.Fatalf("bindings = %d, want 3", len(bindings))
	}
	want := []string{"duck", "jump", "dash"}
	for i, binding := range bindings {
		if binding.ActionID != want[i] {
			t.Fatalf("binding %d action = %q, want %q", i, binding.ActionID, want[i])
		}
	}
}

func TestStatsCounts(t *testing.T) {
	a := newInputArbiter(8)
	mustBind(t, a, keyboardCombo("K"), "jump")
	mustBind(t, a, keyboardCombo("L"), "dash")
	if err := a.Bind(keyboardCombo("K"), "other"); !errors.Is(err, impl.ErrBindingConflict) {
		t.Fatalf("conflict error = %v, want ErrBindingConflict", err)
	}
	stats := a.Stats()
	if stats.Bindings != 2 || stats.Actions != 2 || stats.Conflicts != 1 {
		t.Fatalf("stats = %+v, want two bindings, two actions and one conflict", stats)
	}
}

func TestSnapshotRestorePreservesBindings(t *testing.T) {
	a := newInputArbiter(8)
	mustBind(t, a, keyboardCombo("K"), "jump")
	mustBind(t, a, keyboardCombo("L"), "dash")
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newInputArbiter(8)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if action, ok := restored.Resolve(keyboardCombo("K")); !ok || action != "jump" {
		t.Fatalf("restored Resolve(K) = %q/%v, want jump", action, ok)
	}
	if action, ok := restored.Resolve(keyboardCombo("L")); !ok || action != "dash" {
		t.Fatalf("restored Resolve(L) = %q/%v, want dash", action, ok)
	}
	if restored.Stats() != a.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), a.Stats())
	}
}

func TestRestoreRejectsMalformed(t *testing.T) {
	a := newInputArbiter(8)
	mustBind(t, a, keyboardCombo("K"), "jump")
	if err := a.Restore([]byte("not-a-binding-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed Restore error = %v, want ErrBadSnapshot", err)
	}
	if err := a.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil Restore error = %v, want ErrBadSnapshot", err)
	}
	if action, ok := a.Resolve(keyboardCombo("K")); !ok || action != "jump" {
		t.Fatalf("Resolve after rejected Restore = %q/%v, want jump", action, ok)
	}
}

func TestResetCountsCumulative(t *testing.T) {
	a := newInputArbiter(8)
	if err := a.Reset(); err != nil {
		t.Fatalf("first Reset failed: %v", err)
	}
	if err := a.Reset(); err != nil {
		t.Fatalf("second Reset failed: %v", err)
	}
	if stats := a.Stats(); stats.Resets != 2 {
		t.Fatalf("reset count = %d, want 2", stats.Resets)
	}
	if a.State() != impl.ArbiterIdle {
		t.Fatalf("state after Reset = %v, want idle", a.State())
	}
}

func TestConcurrentBindSameComboDifferentActions(t *testing.T) {
	a := newInputArbiter(8)
	const workers = 24
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	wins := make(chan string, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			actionID := fmt.Sprintf("action-%02d", index)
			if err := a.Bind(keyboardCombo("K"), actionID); err != nil {
				errs <- err
				return
			}
			wins <- actionID
		}(i)
	}
	wg.Wait()
	close(errs)
	close(wins)
	for err := range errs {
		if !errors.Is(err, impl.ErrBindingConflict) {
			t.Fatalf("concurrent Bind error = %v, want ErrBindingConflict", err)
		}
	}
	winner := ""
	count := 0
	for actionID := range wins {
		winner = actionID
		count++
	}
	if count != 1 {
		t.Fatalf("successful binds = %d, want 1", count)
	}
	action, ok := a.Resolve(keyboardCombo("K"))
	if !ok || action != winner {
		t.Fatalf("Resolve = %q/%v, want %q", action, ok, winner)
	}
	stats := a.Stats()
	if stats.Bindings != 1 || stats.Conflicts != workers-1 {
		t.Fatalf("stats = %+v, want one binding and %d conflicts", stats, workers-1)
	}
}

func TestConfigReturnsLimits(t *testing.T) {
	cfg := impl.BindingConfig{MaxBindings: 2}
	a := impl.NewInputBindingArbiter(cfg)
	if a.Config() != cfg {
		t.Fatalf("Config = %+v, want %+v", a.Config(), cfg)
	}
	mustBind(t, a, keyboardCombo("K"), "jump")
	mustBind(t, a, keyboardCombo("L"), "dash")
	if err := a.Bind(keyboardCombo("M"), "duck"); !errors.Is(err, impl.ErrBindingBudget) {
		t.Fatalf("over-budget bind error = %v, want ErrBindingBudget", err)
	}
}
