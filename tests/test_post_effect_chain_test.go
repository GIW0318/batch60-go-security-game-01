package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch60-go-game-render-07"
)

func newEffectChain(t *testing.T, maxEffects int) *impl.PostEffectChain {
	t.Helper()
	chain, err := impl.NewPostEffectChain(impl.ChainConfig{MaxEffects: maxEffects})
	if err != nil {
		t.Fatalf("NewPostEffectChain(max=%d) failed: %v", maxEffects, err)
	}
	return chain
}

func mustAddEffect(t *testing.T, chain *impl.PostEffectChain, effectID string, kind impl.EffectKind, order, param int) {
	t.Helper()
	if err := chain.AddEffect(effectID, kind, order, param); err != nil {
		t.Fatalf("AddEffect(%q, %v, %d, %d) failed: %v", effectID, kind, order, param, err)
	}
}

func mustProcess(t *testing.T, chain *impl.PostEffectChain, frameID int64, input int) impl.FrameResult {
	t.Helper()
	result, err := chain.Process(frameID, input)
	if err != nil {
		t.Fatalf("Process(%d, %d) failed: %v", frameID, input, err)
	}
	return result
}

func TestPostEffectChainValidatesConfig(t *testing.T) {
	if _, err := impl.NewPostEffectChain(impl.ChainConfig{MaxEffects: 0}); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("zero effect budget error = %v, want ErrInvalidConfig", err)
	}
	if _, err := impl.NewPostEffectChain(impl.ChainConfig{MaxEffects: -2}); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("negative effect budget error = %v, want ErrInvalidConfig", err)
	}
	chain := newEffectChain(t, 8)
	if chain.Config().MaxEffects != 8 {
		t.Fatalf("Config().MaxEffects = %d, want 8", chain.Config().MaxEffects)
	}
	if stats := chain.Stats(); stats != (impl.ChainStats{}) {
		t.Fatalf("stats = %+v, want zero", stats)
	}
}

func TestAddEffectValidates(t *testing.T) {
	chain := newEffectChain(t, 8)
	if err := chain.AddEffect("", impl.EffectBrightness, 1, 0); !errors.Is(err, impl.ErrInvalidEffect) {
		t.Fatalf("blank effect error = %v, want ErrInvalidEffect", err)
	}
	if err := chain.AddEffect("a", impl.EffectKind(0), 1, 0); !errors.Is(err, impl.ErrInvalidEffect) {
		t.Fatalf("unknown kind error = %v, want ErrInvalidEffect", err)
	}
	if err := chain.AddEffect("a", impl.EffectBrightness, 0, 0); !errors.Is(err, impl.ErrInvalidEffect) {
		t.Fatalf("zero order error = %v, want ErrInvalidEffect", err)
	}
	badParams := []struct {
		kind  impl.EffectKind
		param int
	}{
		{impl.EffectBrightness, 2000},
		{impl.EffectContrast, -1},
		{impl.EffectInvert, 1},
		{impl.EffectScale, 3000},
	}
	for _, tc := range badParams {
		if err := chain.AddEffect("a", tc.kind, 1, tc.param); !errors.Is(err, impl.ErrBadParam) {
			t.Fatalf("kind %v param %d error = %v, want ErrBadParam", tc.kind, tc.param, err)
		}
	}
	mustAddEffect(t, chain, "a", impl.EffectBrightness, 10, 100)
	if err := chain.AddEffect("a", impl.EffectBrightness, 20, 0); !errors.Is(err, impl.ErrEffectExists) {
		t.Fatalf("duplicate effect error = %v, want ErrEffectExists", err)
	}
	view, ok := chain.View("a")
	if !ok || view.Order != 10 || view.Param != 100 || !view.Enabled || view.State != impl.EffectPending || view.Applied != 0 {
		t.Fatalf("view = %+v/%v, want a pending enabled effect", view, ok)
	}
}

func TestAddEffectEnforcesBudget(t *testing.T) {
	chain := newEffectChain(t, 2)
	mustAddEffect(t, chain, "a", impl.EffectBrightness, 1, 0)
	mustAddEffect(t, chain, "b", impl.EffectScale, 2, 1000)
	if err := chain.AddEffect("c", impl.EffectInvert, 3, 0); !errors.Is(err, impl.ErrEffectBudget) {
		t.Fatalf("over budget error = %v, want ErrEffectBudget", err)
	}
	if stats := chain.Stats(); stats.Effects != 2 {
		t.Fatalf("effects = %d, want 2", stats.Effects)
	}
}

func TestSetParamValidatesRange(t *testing.T) {
	chain := newEffectChain(t, 8)
	mustAddEffect(t, chain, "a", impl.EffectBrightness, 1, 100)
	mustAddEffect(t, chain, "inv", impl.EffectInvert, 2, 0)
	if err := chain.SetParam("ghost", 0); !errors.Is(err, impl.ErrEffectNotFound) {
		t.Fatalf("unknown effect error = %v, want ErrEffectNotFound", err)
	}
	if err := chain.SetParam("a", 2000); !errors.Is(err, impl.ErrBadParam) {
		t.Fatalf("over range error = %v, want ErrBadParam", err)
	}
	if err := chain.SetParam("a", -2000); !errors.Is(err, impl.ErrBadParam) {
		t.Fatalf("under range error = %v, want ErrBadParam", err)
	}
	if view, _ := chain.View("a"); view.Param != 100 {
		t.Fatalf("rejected param changed the effect to %d", view.Param)
	}
	if err := chain.SetParam("a", 150); err != nil {
		t.Fatalf("SetParam failed: %v", err)
	}
	if view, _ := chain.View("a"); view.Param != 150 {
		t.Fatalf("param after change = %d, want 150", view.Param)
	}
	if err := chain.SetParam("inv", 1); !errors.Is(err, impl.ErrBadParam) {
		t.Fatalf("invert param error = %v, want ErrBadParam", err)
	}
}

func TestSetEnabledTogglesState(t *testing.T) {
	chain := newEffectChain(t, 8)
	mustAddEffect(t, chain, "a", impl.EffectBrightness, 1, 0)
	mustAddEffect(t, chain, "b", impl.EffectScale, 2, 1000)
	if err := chain.SetEnabled("ghost", false); !errors.Is(err, impl.ErrEffectNotFound) {
		t.Fatalf("unknown effect error = %v, want ErrEffectNotFound", err)
	}
	if err := chain.SetEnabled("a", false); err != nil {
		t.Fatalf("disable failed: %v", err)
	}
	view, _ := chain.View("a")
	if view.Enabled || view.State != impl.EffectBypassed {
		t.Fatalf("disabled view = %+v, want bypassed", view)
	}
	stats := chain.Stats()
	if stats.Effects != 2 || stats.Enabled != 1 || stats.Bypassed != 1 {
		t.Fatalf("stats = %+v, want two effects with one bypassed", stats)
	}
	if err := chain.SetEnabled("a", true); err != nil {
		t.Fatalf("re-enable failed: %v", err)
	}
	view, _ = chain.View("a")
	if !view.Enabled || view.State != impl.EffectPending {
		t.Fatalf("re-enabled view = %+v, want pending", view)
	}
	if stats := chain.Stats(); stats.Enabled != 2 || stats.Bypassed != 0 {
		t.Fatalf("stats after re-enable = %+v, want two enabled", stats)
	}
	if err := chain.SetEnabled("a", true); err != nil {
		t.Fatalf("idempotent enable failed: %v", err)
	}
}

func TestProcessAppliesEffectsInOrder(t *testing.T) {
	chain := newEffectChain(t, 8)
	mustAddEffect(t, chain, "late", impl.EffectBrightness, 20, 100)
	mustAddEffect(t, chain, "early", impl.EffectInvert, 10, 0)
	result := mustProcess(t, chain, 1, 400)
	if result.FrameID != 1 || result.Input != 400 || result.Output != 700 {
		t.Fatalf("result = %+v, want frame 1 input 400 output 700", result)
	}
	if len(result.Applied) != 2 || result.Applied[0] != "early" || result.Applied[1] != "late" {
		t.Fatalf("applied = %v, want [early late]", result.Applied)
	}
	if len(result.Bypassed) != 0 {
		t.Fatalf("bypassed = %v, want empty", result.Bypassed)
	}
	for _, id := range []string{"early", "late"} {
		view, ok := chain.View(id)
		if !ok || view.State != impl.EffectApplied || view.Applied != 1 {
			t.Fatalf("%s view = %+v/%v, want applied once", id, view, ok)
		}
	}
	if last, ok := chain.LastFrame(); !ok || last.Output != 700 {
		t.Fatalf("LastFrame = %+v/%v, want output 700", last, ok)
	}
	if stats := chain.Stats(); stats.Frames != 1 || stats.RejectedFrames != 0 {
		t.Fatalf("stats = %+v, want one frame", stats)
	}
}

func TestProcessTieBreaksByEffectID(t *testing.T) {
	chain := newEffectChain(t, 8)
	mustAddEffect(t, chain, "b", impl.EffectBrightness, 10, 100)
	mustAddEffect(t, chain, "a", impl.EffectScale, 10, 500)
	result := mustProcess(t, chain, 1, 400)
	if result.Output != 300 {
		t.Fatalf("output = %d, want 300", result.Output)
	}
	if len(result.Applied) != 2 || result.Applied[0] != "a" || result.Applied[1] != "b" {
		t.Fatalf("applied = %v, want [a b]", result.Applied)
	}
}

func TestProcessClampsAndAppliesContrast(t *testing.T) {
	contrastChain := newEffectChain(t, 4)
	mustAddEffect(t, contrastChain, "contrast", impl.EffectContrast, 1, 500)
	if result := mustProcess(t, contrastChain, 1, 700); result.Output != 600 {
		t.Fatalf("contrast output = %d, want 600", result.Output)
	}
	highChain := newEffectChain(t, 4)
	mustAddEffect(t, highChain, "bright", impl.EffectBrightness, 1, 900)
	if result := mustProcess(t, highChain, 1, 400); result.Output != 1000 {
		t.Fatalf("high clamp output = %d, want 1000", result.Output)
	}
	lowChain := newEffectChain(t, 4)
	mustAddEffect(t, lowChain, "dark", impl.EffectBrightness, 1, -900)
	if result := mustProcess(t, lowChain, 1, 400); result.Output != 0 {
		t.Fatalf("low clamp output = %d, want 0", result.Output)
	}
}

func TestProcessRejectsInvalidInputAndFrame(t *testing.T) {
	chain := newEffectChain(t, 8)
	mustAddEffect(t, chain, "a", impl.EffectBrightness, 1, 100)
	if _, err := chain.Process(1, -1); !errors.Is(err, impl.ErrBadInput) {
		t.Fatalf("negative input error = %v, want ErrBadInput", err)
	}
	if _, err := chain.Process(1, 1001); !errors.Is(err, impl.ErrBadInput) {
		t.Fatalf("over range input error = %v, want ErrBadInput", err)
	}
	if _, ok := chain.LastFrame(); ok {
		t.Fatal("rejected inputs produced a frame result")
	}
	if stats := chain.Stats(); stats.RejectedFrames != 2 || stats.Frames != 0 {
		t.Fatalf("stats after rejected inputs = %+v, want two rejections", stats)
	}
	if result := mustProcess(t, chain, 1, 400); result.Output != 500 {
		t.Fatalf("output = %d, want 500", result.Output)
	}
	if _, err := chain.Process(1, 400); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("duplicate frame error = %v, want ErrFrameOrder", err)
	}
	if _, err := chain.Process(0, 400); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("backward frame error = %v, want ErrFrameOrder", err)
	}
	if stats := chain.Stats(); stats.Frames != 1 || stats.RejectedFrames != 4 {
		t.Fatalf("final stats = %+v, want one frame and four rejections", stats)
	}
}

func TestRemoveEffectStopsParticipation(t *testing.T) {
	chain := newEffectChain(t, 8)
	mustAddEffect(t, chain, "a", impl.EffectBrightness, 10, 100)
	mustAddEffect(t, chain, "b", impl.EffectScale, 20, 500)
	if err := chain.RemoveEffect("ghost"); !errors.Is(err, impl.ErrEffectNotFound) {
		t.Fatalf("unknown removal error = %v, want ErrEffectNotFound", err)
	}
	if err := chain.RemoveEffect("a"); err != nil {
		t.Fatalf("RemoveEffect failed: %v", err)
	}
	if _, ok := chain.View("a"); ok {
		t.Fatal("removed effect is still visible")
	}
	if order := chain.Order(); len(order) != 1 || order[0] != "b" {
		t.Fatalf("order = %v, want [b]", order)
	}
	if result := mustProcess(t, chain, 1, 100); result.Output != 50 {
		t.Fatalf("output after removal = %d, want 50", result.Output)
	}
	if stats := chain.Stats(); stats.Effects != 1 {
		t.Fatalf("effects = %d, want 1", stats.Effects)
	}
}

func TestSnapshotRestorePreservesChain(t *testing.T) {
	chain := newEffectChain(t, 8)
	mustAddEffect(t, chain, "a", impl.EffectBrightness, 20, 100)
	mustAddEffect(t, chain, "b", impl.EffectInvert, 10, 0)
	mustAddEffect(t, chain, "c", impl.EffectScale, 15, 500)
	first := mustProcess(t, chain, 1, 400)
	if first.Output != 400 {
		t.Fatalf("first output = %d, want 400", first.Output)
	}
	if err := chain.SetEnabled("c", false); err != nil {
		t.Fatalf("disable failed: %v", err)
	}
	before := chain.Stats()
	data, err := chain.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newEffectChain(t, 1)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config().MaxEffects != 8 {
		t.Fatalf("restored MaxEffects = %d, want 8", restored.Config().MaxEffects)
	}
	if restored.Stats() != before {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), before)
	}
	view, ok := restored.View("c")
	if !ok || view.Enabled || view.State != impl.EffectBypassed || view.Applied != 1 {
		t.Fatalf("restored effect c = %+v/%v, want bypassed with one earlier application", view, ok)
	}
	last, ok := restored.LastFrame()
	if !ok || last.FrameID != 1 || last.Output != 400 || len(last.Applied) != 3 {
		t.Fatalf("restored LastFrame = %+v/%v, want the frame 1 result", last, ok)
	}
	if err := restored.SetEnabled("c", true); err != nil {
		t.Fatalf("re-enable after restore failed: %v", err)
	}
	next := mustProcess(t, restored, 2, 400)
	if next.Output != 400 || len(next.Applied) != 3 {
		t.Fatalf("next result = %+v, want the full chain at 400", next)
	}
}

func TestRestoreRejectsMalformedAndKeepsChain(t *testing.T) {
	chain := newEffectChain(t, 8)
	mustAddEffect(t, chain, "a", impl.EffectBrightness, 1, 100)
	mustProcess(t, chain, 1, 100)
	if err := chain.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := chain.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if view, ok := chain.View("a"); !ok || view.Param != 100 {
		t.Fatalf("effect after bad restore = %+v/%v", view, ok)
	}
	if last, ok := chain.LastFrame(); !ok || last.Output != 200 {
		t.Fatalf("last frame after bad restore = %+v/%v, want 200", last, ok)
	}
	if next := mustProcess(t, chain, 2, 100); next.Output != 200 {
		t.Fatalf("next output = %d, want 200", next.Output)
	}
}

func TestResetClearsChainAndFrames(t *testing.T) {
	chain := newEffectChain(t, 8)
	mustAddEffect(t, chain, "a", impl.EffectBrightness, 1, 100)
	mustProcess(t, chain, 1, 100)
	chain.Reset()
	if stats := chain.Stats(); stats != (impl.ChainStats{}) {
		t.Fatalf("stats after reset = %+v, want zero", stats)
	}
	if order := chain.Order(); len(order) != 0 {
		t.Fatalf("order after reset = %v, want empty", order)
	}
	if _, ok := chain.LastFrame(); ok {
		t.Fatal("reset kept the last frame")
	}
	if _, ok := chain.View("a"); ok {
		t.Fatal("reset kept an effect")
	}
	mustAddEffect(t, chain, "fresh", impl.EffectBrightness, 1, 50)
	if result := mustProcess(t, chain, 1, 100); result.Output != 150 {
		t.Fatalf("output after reset = %d, want 150", result.Output)
	}
}

func TestConcurrentProcessHasSingleWinner(t *testing.T) {
	chain := newEffectChain(t, 8)
	mustAddEffect(t, chain, "a", impl.EffectBrightness, 1, 100)
	type outcome struct {
		result impl.FrameResult
		err    error
	}
	const workers = 16
	var wg sync.WaitGroup
	outcomes := make(chan outcome, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := chain.Process(1, 400)
			outcomes <- outcome{result: result, err: err}
		}()
	}
	wg.Wait()
	close(outcomes)
	accepted := 0
	for out := range outcomes {
		switch {
		case out.err == nil:
			accepted++
			if out.result.Output != 500 {
				t.Fatalf("accepted output = %d, want 500", out.result.Output)
			}
		case errors.Is(out.err, impl.ErrFrameOrder):
		default:
			t.Fatalf("unexpected concurrent process error = %v", out.err)
		}
	}
	if accepted != 1 {
		t.Fatalf("accepted processes = %d, want 1", accepted)
	}
	if view, _ := chain.View("a"); view.Applied != 1 {
		t.Fatalf("applied count = %d, want 1", view.Applied)
	}
	if stats := chain.Stats(); stats.Frames != 1 || stats.RejectedFrames != workers-1 {
		t.Fatalf("stats = %+v, want one frame and %d rejections", stats, workers-1)
	}
}

func TestOrderAndViewAreStable(t *testing.T) {
	chain := newEffectChain(t, 8)
	mustAddEffect(t, chain, "c", impl.EffectInvert, 20, 0)
	mustAddEffect(t, chain, "a", impl.EffectBrightness, 10, 100)
	mustAddEffect(t, chain, "b", impl.EffectScale, 10, 500)
	order := chain.Order()
	if len(order) != 3 || order[0] != "a" || order[1] != "b" || order[2] != "c" {
		t.Fatalf("order = %v, want [a b c]", order)
	}
	view, ok := chain.View("a")
	if !ok || view.Kind != impl.EffectBrightness || view.Order != 10 || view.Param != 100 || !view.Enabled || view.State != impl.EffectPending {
		t.Fatalf("view a = %+v/%v", view, ok)
	}
	if _, ok := chain.View("ghost"); ok {
		t.Fatal("View reported an unknown effect")
	}
	if err := chain.SetEnabled("c", false); err != nil {
		t.Fatalf("disable failed: %v", err)
	}
	if order := chain.Order(); len(order) != 3 || order[2] != "c" {
		t.Fatalf("order after bypass = %v, want c retained in execution order", order)
	}
	stats := chain.Stats()
	if stats.Effects != 3 || stats.Enabled != 2 || stats.Bypassed != 1 {
		t.Fatalf("stats = %+v, want three effects with one bypassed", stats)
	}
}
