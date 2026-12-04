package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch60-go-game-av-01"
)

func newCueResolver(t *testing.T, maxCues int) *impl.SubtitleCueResolver {
	t.Helper()
	resolver, err := impl.NewSubtitleCueResolver(impl.ResolverConfig{MaxCues: maxCues})
	if err != nil {
		t.Fatalf("NewSubtitleCueResolver(max=%d) failed: %v", maxCues, err)
	}
	return resolver
}

func mustAddCue(t *testing.T, resolver *impl.SubtitleCueResolver, cueID string, start, end int64, priority int, text string) {
	t.Helper()
	if err := resolver.AddCue(cueID, start, end, priority, text); err != nil {
		t.Fatalf("AddCue(%q, %d, %d, %d, %q) failed: %v", cueID, start, end, priority, text, err)
	}
}

func mustAdvance(t *testing.T, resolver *impl.SubtitleCueResolver, tick int64) impl.DisplayResult {
	t.Helper()
	result, err := resolver.AdvanceTo(tick)
	if err != nil {
		t.Fatalf("AdvanceTo(%d) failed: %v", tick, err)
	}
	return result
}

func mustJump(t *testing.T, resolver *impl.SubtitleCueResolver, tick int64) impl.DisplayResult {
	t.Helper()
	result, err := resolver.JumpTo(tick)
	if err != nil {
		t.Fatalf("JumpTo(%d) failed: %v", tick, err)
	}
	return result
}

func TestSubtitleCueResolverValidatesConfig(t *testing.T) {
	if _, err := impl.NewSubtitleCueResolver(impl.ResolverConfig{MaxCues: 0}); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("zero cue budget error = %v, want ErrInvalidConfig", err)
	}
	if _, err := impl.NewSubtitleCueResolver(impl.ResolverConfig{MaxCues: -2}); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("negative cue budget error = %v, want ErrInvalidConfig", err)
	}
	resolver := newCueResolver(t, 8)
	if resolver.Config().MaxCues != 8 {
		t.Fatalf("Config().MaxCues = %d, want 8", resolver.Config().MaxCues)
	}
	if resolver.CurrentTick() != -1 {
		t.Fatalf("initial tick = %d, want -1", resolver.CurrentTick())
	}
	if _, ok := resolver.Current(); ok {
		t.Fatal("Current reported a result before the first advance")
	}
	if stats := resolver.Stats(); stats != (impl.ResolverStats{}) {
		t.Fatalf("stats = %+v, want zero", stats)
	}
}

func TestAddCueValidatesAndRejectsDuplicates(t *testing.T) {
	resolver := newCueResolver(t, 8)
	if err := resolver.AddCue("", 0, 10, 0, "text"); !errors.Is(err, impl.ErrInvalidCue) {
		t.Fatalf("blank cue error = %v, want ErrInvalidCue", err)
	}
	if err := resolver.AddCue("a", 0, 10, 0, ""); !errors.Is(err, impl.ErrInvalidCue) {
		t.Fatalf("blank text error = %v, want ErrInvalidCue", err)
	}
	if err := resolver.AddCue("a", -1, 10, 0, "text"); !errors.Is(err, impl.ErrInvalidCue) {
		t.Fatalf("negative start error = %v, want ErrInvalidCue", err)
	}
	if err := resolver.AddCue("a", 10, 10, 0, "text"); !errors.Is(err, impl.ErrInvalidCue) {
		t.Fatalf("empty interval error = %v, want ErrInvalidCue", err)
	}
	if err := resolver.AddCue("a", 20, 10, 0, "text"); !errors.Is(err, impl.ErrInvalidCue) {
		t.Fatalf("reversed interval error = %v, want ErrInvalidCue", err)
	}
	if err := resolver.AddCue("a", 0, 10, -1, "text"); !errors.Is(err, impl.ErrInvalidCue) {
		t.Fatalf("negative priority error = %v, want ErrInvalidCue", err)
	}
	mustAddCue(t, resolver, "a", 10, 20, 1, "alpha")
	if err := resolver.AddCue("a", 30, 40, 1, "again"); !errors.Is(err, impl.ErrCueExists) {
		t.Fatalf("duplicate cue error = %v, want ErrCueExists", err)
	}
	if err := resolver.SetPriority("ghost", 1); !errors.Is(err, impl.ErrCueNotFound) {
		t.Fatalf("unknown priority error = %v, want ErrCueNotFound", err)
	}
	if err := resolver.SetPriority("a", -2); !errors.Is(err, impl.ErrInvalidCue) {
		t.Fatalf("negative priority change error = %v, want ErrInvalidCue", err)
	}
	if err := resolver.SetPriority("a", 4); err != nil {
		t.Fatalf("SetPriority failed: %v", err)
	}
	if cue, ok := resolver.Cue("a"); !ok || cue.Priority != 4 {
		t.Fatalf("cue after priority change = %+v/%v, want priority 4", cue, ok)
	}
}

func TestAddCueEnforcesBudget(t *testing.T) {
	resolver := newCueResolver(t, 2)
	mustAddCue(t, resolver, "a", 0, 10, 0, "alpha")
	mustAddCue(t, resolver, "b", 10, 20, 0, "beta")
	if err := resolver.AddCue("c", 20, 30, 0, "gamma"); !errors.Is(err, impl.ErrCueBudget) {
		t.Fatalf("over budget error = %v, want ErrCueBudget", err)
	}
	if stats := resolver.Stats(); stats.Cues != 2 {
		t.Fatalf("cues = %d, want 2", stats.Cues)
	}
}

func TestCuesSortedAndRemoved(t *testing.T) {
	resolver := newCueResolver(t, 8)
	mustAddCue(t, resolver, "c", 30, 40, 0, "gamma")
	mustAddCue(t, resolver, "a", 10, 20, 0, "alpha")
	mustAddCue(t, resolver, "b", 10, 15, 0, "beta")
	cues := resolver.Cues()
	if len(cues) != 3 || cues[0].CueID != "a" || cues[1].CueID != "b" || cues[2].CueID != "c" {
		t.Fatalf("cues = %+v, want [a b c]", cues)
	}
	if err := resolver.RemoveCue("b"); err != nil {
		t.Fatalf("RemoveCue failed: %v", err)
	}
	remaining := resolver.Cues()
	if len(remaining) != 2 || remaining[0].CueID != "a" || remaining[1].CueID != "c" {
		t.Fatalf("remaining cues = %+v, want [a c]", remaining)
	}
	if err := resolver.RemoveCue("ghost"); !errors.Is(err, impl.ErrCueNotFound) {
		t.Fatalf("unknown removal error = %v, want ErrCueNotFound", err)
	}
	if stats := resolver.Stats(); stats.Cues != 2 || stats.Scheduled != 2 {
		t.Fatalf("stats = %+v, want two scheduled cues", stats)
	}
}

func TestAdvanceShowsCueInsideInterval(t *testing.T) {
	resolver := newCueResolver(t, 8)
	mustAddCue(t, resolver, "a", 10, 20, 1, "alpha")
	result := mustAdvance(t, resolver, 10)
	if !result.Visible || result.Tick != 10 || result.CueID != "a" || result.Text != "alpha" {
		t.Fatalf("result = %+v, want visible alpha at tick 10", result)
	}
	if current, ok := resolver.Current(); !ok || current != result {
		t.Fatalf("Current = %+v/%v, want %+v", current, ok, result)
	}
	if resolver.CurrentTick() != 10 {
		t.Fatalf("current tick = %d, want 10", resolver.CurrentTick())
	}
	if cue, ok := resolver.Cue("a"); !ok || cue.State != impl.CueShowing {
		t.Fatalf("cue state = %+v/%v, want showing", cue, ok)
	}
	stats := resolver.Stats()
	if stats.Cues != 1 || stats.Scheduled != 0 || stats.Showing != 1 || stats.Expired != 0 || stats.Resolves != 1 {
		t.Fatalf("stats = %+v, want one showing cue and one resolve", stats)
	}
}

func TestAdvanceBeforeCueStartShowsNothing(t *testing.T) {
	resolver := newCueResolver(t, 8)
	mustAddCue(t, resolver, "a", 10, 20, 1, "alpha")
	result := mustAdvance(t, resolver, 5)
	if result.Visible || result.Tick != 5 || result.CueID != "" {
		t.Fatalf("result = %+v, want no visible cue at tick 5", result)
	}
	if cue, ok := resolver.Cue("a"); !ok || cue.State != impl.CueScheduled {
		t.Fatalf("cue state = %+v/%v, want scheduled", cue, ok)
	}
	if stats := resolver.Stats(); stats.Scheduled != 1 || stats.Showing != 0 {
		t.Fatalf("stats = %+v, want one scheduled cue", stats)
	}
}

func TestAdvancePastEndExpiresCue(t *testing.T) {
	resolver := newCueResolver(t, 8)
	mustAddCue(t, resolver, "a", 10, 20, 1, "alpha")
	mustAdvance(t, resolver, 15)
	result := mustAdvance(t, resolver, 20)
	if result.Visible || result.CueID != "" {
		t.Fatalf("result at end = %+v, want no visible cue", result)
	}
	cue, ok := resolver.Cue("a")
	if !ok || cue.State != impl.CueExpired {
		t.Fatalf("cue at end = %+v/%v, want expired", cue, ok)
	}
	if stats := resolver.Stats(); stats.Expired != 1 || stats.Showing != 0 {
		t.Fatalf("stats = %+v, want one expired cue", stats)
	}
	mustAdvance(t, resolver, 21)
	if cue, _ := resolver.Cue("a"); cue.State != impl.CueExpired {
		t.Fatalf("cue after end = %+v, want expired", cue)
	}
}

func TestAdvanceRejectsBackwardTick(t *testing.T) {
	resolver := newCueResolver(t, 8)
	mustAddCue(t, resolver, "a", 10, 20, 1, "alpha")
	mustAdvance(t, resolver, 10)
	if _, err := resolver.AdvanceTo(10); !errors.Is(err, impl.ErrTickOrder) {
		t.Fatalf("same tick error = %v, want ErrTickOrder", err)
	}
	if _, err := resolver.AdvanceTo(9); !errors.Is(err, impl.ErrTickOrder) {
		t.Fatalf("backward tick error = %v, want ErrTickOrder", err)
	}
	if resolver.CurrentTick() != 10 {
		t.Fatalf("current tick = %d, want 10", resolver.CurrentTick())
	}
	if stats := resolver.Stats(); stats.Resolves != 1 {
		t.Fatalf("resolves = %d, want 1", stats.Resolves)
	}
	if current, ok := resolver.Current(); !ok || !current.Visible || current.CueID != "a" {
		t.Fatalf("current = %+v/%v, want visible alpha", current, ok)
	}
}

func TestOverlapPicksHigherPriority(t *testing.T) {
	resolver := newCueResolver(t, 8)
	mustAddCue(t, resolver, "a", 0, 100, 1, "alpha")
	mustAddCue(t, resolver, "b", 10, 50, 5, "beta")
	result := mustAdvance(t, resolver, 20)
	if !result.Visible || result.CueID != "b" {
		t.Fatalf("result at 20 = %+v, want beta", result)
	}
	if err := resolver.SetPriority("a", 9); err != nil {
		t.Fatalf("SetPriority failed: %v", err)
	}
	result = mustAdvance(t, resolver, 25)
	if !result.Visible || result.CueID != "a" {
		t.Fatalf("result at 25 = %+v, want alpha after priority change", result)
	}
	if cue, ok := resolver.Cue("a"); !ok || cue.Priority != 9 || cue.State != impl.CueShowing {
		t.Fatalf("cue a = %+v/%v, want priority 9 showing", cue, ok)
	}
	if stats := resolver.Stats(); stats.Resolves != 2 {
		t.Fatalf("resolves = %d, want 2", stats.Resolves)
	}
}

func TestOverlapTieBreaksByStartThenID(t *testing.T) {
	resolver := newCueResolver(t, 8)
	mustAddCue(t, resolver, "b", 10, 50, 5, "beta")
	mustAddCue(t, resolver, "a", 10, 40, 5, "alpha")
	result := mustAdvance(t, resolver, 20)
	if !result.Visible || result.CueID != "a" {
		t.Fatalf("result at 20 = %+v, want alpha by identifier tie-break", result)
	}
	mustAddCue(t, resolver, "c", 5, 30, 5, "gamma")
	result = mustAdvance(t, resolver, 21)
	if !result.Visible || result.CueID != "c" {
		t.Fatalf("result at 21 = %+v, want gamma by earlier start", result)
	}
}

func TestJumpKeepsCoveringCue(t *testing.T) {
	resolver := newCueResolver(t, 8)
	mustAddCue(t, resolver, "long", 0, 100, 1, "long")
	mustAdvance(t, resolver, 10)
	if result := mustJump(t, resolver, 80); !result.Visible || result.CueID != "long" {
		t.Fatalf("jump forward result = %+v, want long", result)
	}
	if result := mustJump(t, resolver, 20); !result.Visible || result.CueID != "long" {
		t.Fatalf("jump backward result = %+v, want long", result)
	}
	if resolver.CurrentTick() != 20 {
		t.Fatalf("current tick = %d, want 20", resolver.CurrentTick())
	}
	if _, err := resolver.JumpTo(-1); !errors.Is(err, impl.ErrTickOrder) {
		t.Fatalf("negative jump error = %v, want ErrTickOrder", err)
	}
	if resolver.CurrentTick() != 20 {
		t.Fatalf("tick after rejected seek = %d, want 20", resolver.CurrentTick())
	}
	stats := resolver.Stats()
	if stats.Resolves != 1 || stats.Seeks != 2 {
		t.Fatalf("stats = %+v, want one advance and two seeks", stats)
	}
}

func TestConcurrentAdvanceHasSingleWinner(t *testing.T) {
	resolver := newCueResolver(t, 8)
	mustAddCue(t, resolver, "a", 0, 50, 1, "alpha")
	mustAdvance(t, resolver, 0)
	const workers = 16
	var wg sync.WaitGroup
	results := make(chan impl.DisplayResult, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := resolver.AdvanceTo(5)
			results <- result
			errs <- err
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	accepted := 0
	winnerTick := int64(-1)
	for err := range errs {
		switch {
		case err == nil:
			accepted++
		case errors.Is(err, impl.ErrTickOrder):
		default:
			t.Fatalf("unexpected concurrent advance error = %v", err)
		}
	}
	for result := range results {
		if result.Visible && result.Tick == 5 {
			winnerTick = result.Tick
		}
	}
	if accepted != 1 || winnerTick != 5 {
		t.Fatalf("accepted = %d winner tick = %d, want one advance to tick 5", accepted, winnerTick)
	}
	if resolver.CurrentTick() != 5 {
		t.Fatalf("current tick = %d, want 5", resolver.CurrentTick())
	}
	current, ok := resolver.Current()
	if !ok || current.Tick != 5 || current.CueID != "a" {
		t.Fatalf("current = %+v/%v, want alpha at tick 5", current, ok)
	}
	if stats := resolver.Stats(); stats.Resolves != 2 {
		t.Fatalf("resolves = %d, want 2", stats.Resolves)
	}
}

func TestSnapshotRestorePreservesTimeline(t *testing.T) {
	resolver := newCueResolver(t, 8)
	mustAddCue(t, resolver, "a", 10, 20, 1, "alpha")
	mustAddCue(t, resolver, "b", 30, 40, 2, "beta")
	mustAdvance(t, resolver, 15)
	mustAdvance(t, resolver, 35)
	before := resolver.Stats()
	data, err := resolver.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newCueResolver(t, 1)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config().MaxCues != 8 {
		t.Fatalf("restored MaxCues = %d, want 8", restored.Config().MaxCues)
	}
	if restored.CurrentTick() != 35 {
		t.Fatalf("restored tick = %d, want 35", restored.CurrentTick())
	}
	if current, ok := restored.Current(); !ok || !current.Visible || current.CueID != "b" {
		t.Fatalf("restored current = %+v/%v, want beta", current, ok)
	}
	if restored.Stats() != before {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), before)
	}
	if cue, ok := restored.Cue("a"); !ok || cue.State != impl.CueExpired {
		t.Fatalf("restored cue a = %+v/%v, want expired", cue, ok)
	}
	if cue, ok := restored.Cue("b"); !ok || cue.State != impl.CueShowing {
		t.Fatalf("restored cue b = %+v/%v, want showing", cue, ok)
	}
	if _, err := restored.AdvanceTo(35); !errors.Is(err, impl.ErrTickOrder) {
		t.Fatalf("restored duplicate tick error = %v, want ErrTickOrder", err)
	}
	result := mustAdvance(t, restored, 40)
	if result.Visible {
		t.Fatalf("result at 40 = %+v, want no visible cue", result)
	}
}

func TestRestoreRejectsMalformedAndKeepsTimeline(t *testing.T) {
	resolver := newCueResolver(t, 8)
	mustAddCue(t, resolver, "a", 0, 100, 1, "alpha")
	mustAdvance(t, resolver, 10)
	if err := resolver.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := resolver.Restore([]byte("not-a-timeline")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if len(resolver.Cues()) != 1 {
		t.Fatalf("cues after bad restore = %+v, want one", resolver.Cues())
	}
	if resolver.CurrentTick() != 10 {
		t.Fatalf("tick after bad restore = %d, want 10", resolver.CurrentTick())
	}
	if current, ok := resolver.Current(); !ok || !current.Visible || current.CueID != "a" {
		t.Fatalf("current after bad restore = %+v/%v", current, ok)
	}
	if result := mustAdvance(t, resolver, 20); !result.Visible || result.CueID != "a" {
		t.Fatalf("advance after bad restore = %+v, want alpha", result)
	}
}

func TestResetClearsTimeline(t *testing.T) {
	resolver := newCueResolver(t, 8)
	mustAddCue(t, resolver, "a", 0, 100, 1, "alpha")
	mustAdvance(t, resolver, 10)
	resolver.Reset()
	if stats := resolver.Stats(); stats != (impl.ResolverStats{}) {
		t.Fatalf("stats after reset = %+v, want zero", stats)
	}
	if resolver.CurrentTick() != -1 {
		t.Fatalf("tick after reset = %d, want -1", resolver.CurrentTick())
	}
	if _, ok := resolver.Current(); ok {
		t.Fatal("reset kept the current result")
	}
	if cues := resolver.Cues(); len(cues) != 0 {
		t.Fatalf("cues after reset = %+v, want empty", cues)
	}
	result := mustAdvance(t, resolver, 0)
	if result.Visible {
		t.Fatalf("empty timeline result = %+v, want invisible", result)
	}
	mustAddCue(t, resolver, "b", 0, 10, 1, "beta")
	if result := mustAdvance(t, resolver, 5); !result.Visible || result.CueID != "b" {
		t.Fatalf("result after reset = %+v, want beta", result)
	}
}
