package task

import (
	"errors"
	"testing"

	impl "gsb/batch60-go-game-render-02"
)

func newVariantCache(maxVariants int) *impl.MaterialVariantCache {
	return impl.NewMaterialVariantCache(impl.VariantCacheConfig{MaxVariants: maxVariants})
}

func mustVariantKey(t *testing.T, c *impl.MaterialVariantCache, fields impl.VariantFields) string {
	t.Helper()
	key, err := c.Key(fields)
	if err != nil {
		t.Fatalf("Key(%+v) failed: %v", fields, err)
	}
	return key
}

func mustRequestVariant(t *testing.T, c *impl.MaterialVariantCache, key string) impl.VariantEntry {
	t.Helper()
	entry, err := c.Request(key)
	if err != nil {
		t.Fatalf("Request(%q) failed: %v", key, err)
	}
	return entry
}

func mustCompileVariant(t *testing.T, c *impl.MaterialVariantCache, key string) impl.VariantEntry {
	t.Helper()
	entry, err := c.Compile(key)
	if err != nil {
		t.Fatalf("Compile(%q) failed: %v", key, err)
	}
	return entry
}

func TestKeyValidatesFields(t *testing.T) {
	c := newVariantCache(4)
	if _, err := c.Key(impl.VariantFields{MaterialID: " ", Quality: 1, Pass: "main"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank material error = %v, want ErrInvalidRequest", err)
	}
	if _, err := c.Key(impl.VariantFields{MaterialID: "m", Quality: 1, Pass: ""}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank pass error = %v, want ErrInvalidRequest", err)
	}
	if _, err := c.Key(impl.VariantFields{MaterialID: "m", Quality: -1, Pass: "main"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative quality error = %v, want ErrInvalidRequest", err)
	}
	if _, err := c.Key(impl.VariantFields{MaterialID: "m", Quality: 4, Pass: "main"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("large quality error = %v, want ErrInvalidRequest", err)
	}
	if _, err := c.Key(impl.VariantFields{MaterialID: "m", Quality: 1, Pass: "main", Keywords: []string{" "}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank keyword error = %v, want ErrInvalidRequest", err)
	}
}

func TestKeyIsDeterministicAndNormalizesKeywords(t *testing.T) {
	c := newVariantCache(4)
	fields := impl.VariantFields{MaterialID: "mat", Quality: 2, Pass: "shadow", Keywords: []string{"b", "a", "b"}}
	first := mustVariantKey(t, c, fields)
	second := mustVariantKey(t, c, fields)
	if first == "" || first != second {
		t.Fatalf("keys = %q/%q, want one non-empty stable key", first, second)
	}
	reordered := impl.VariantFields{MaterialID: "mat", Quality: 2, Pass: "shadow", Keywords: []string{"a", "b"}}
	if key := mustVariantKey(t, c, reordered); key != first {
		t.Fatalf("reordered key = %q, want %q", key, first)
	}
}

func TestRequestCreatesAndDeduplicates(t *testing.T) {
	c := newVariantCache(4)
	if err := c.SetFrame(2); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	key := mustVariantKey(t, c, impl.VariantFields{MaterialID: "mat", Quality: 1, Pass: "main"})
	entry := mustRequestVariant(t, c, key)
	if entry.Status != impl.VariantRequested || entry.RequestFrame != 2 {
		t.Fatalf("requested entry = %+v, want requested at frame 2", entry)
	}
	if err := c.SetFrame(5); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	again := mustRequestVariant(t, c, key)
	if again.RequestFrame != 2 {
		t.Fatalf("repeated request frame = %d, want 2", again.RequestFrame)
	}
	stats := c.Stats()
	if stats.Variants != 1 || stats.Requested != 1 {
		t.Fatalf("stats after duplicate request = %+v, want one requested variant", stats)
	}
}

func TestCompileRequiresRequestedState(t *testing.T) {
	c := newVariantCache(4)
	if err := c.SetFrame(2); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	key := mustVariantKey(t, c, impl.VariantFields{MaterialID: "mat", Quality: 0, Pass: "main"})
	if _, err := c.Compile(key); !errors.Is(err, impl.ErrVariantUnknown) {
		t.Fatalf("unknown compile error = %v, want ErrVariantUnknown", err)
	}
	mustRequestVariant(t, c, key)
	entry := mustCompileVariant(t, c, key)
	if entry.Status != impl.VariantCompiled || entry.CompileFrame != 2 || entry.CompileCount != 1 {
		t.Fatalf("compiled entry = %+v, want compiled at frame 2 with one compile", entry)
	}
	if _, err := c.Compile(key); !errors.Is(err, impl.ErrVariantState) {
		t.Fatalf("second compile error = %v, want ErrVariantState", err)
	}
}

func TestAcquirePinsCompiledVariant(t *testing.T) {
	c := newVariantCache(4)
	if err := c.SetFrame(3); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	key := mustVariantKey(t, c, impl.VariantFields{MaterialID: "mat", Quality: 2, Pass: "main"})
	if _, err := c.Acquire(key); !errors.Is(err, impl.ErrVariantUnknown) {
		t.Fatalf("unknown acquire error = %v, want ErrVariantUnknown", err)
	}
	mustRequestVariant(t, c, key)
	if _, err := c.Acquire(key); !errors.Is(err, impl.ErrVariantState) {
		t.Fatalf("acquire requested error = %v, want ErrVariantState", err)
	}
	mustCompileVariant(t, c, key)
	first, err := c.Acquire(key)
	if err != nil {
		t.Fatalf("Acquire failed: %v", err)
	}
	if first.Pins != 1 || first.LastUsedFrame != 3 {
		t.Fatalf("acquired entry = %+v, want one pin at frame 3", first)
	}
	second, err := c.Acquire(key)
	if err != nil || second.Pins != 2 {
		t.Fatalf("second acquire = %+v/%v, want two pins", second, err)
	}
	if stats := c.Stats(); stats.Pinned != 2 {
		t.Fatalf("pinned total = %d, want 2", stats.Pinned)
	}
}

func TestReleaseRequiresMatchingPins(t *testing.T) {
	c := newVariantCache(4)
	key := mustVariantKey(t, c, impl.VariantFields{MaterialID: "mat", Quality: 1, Pass: "main"})
	if err := c.Release(key); !errors.Is(err, impl.ErrVariantUnknown) {
		t.Fatalf("unknown release error = %v, want ErrVariantUnknown", err)
	}
	mustRequestVariant(t, c, key)
	mustCompileVariant(t, c, key)
	if err := c.Release(key); !errors.Is(err, impl.ErrNotInUse) {
		t.Fatalf("release unpinned error = %v, want ErrNotInUse", err)
	}
	if _, err := c.Acquire(key); err != nil {
		t.Fatalf("first acquire failed: %v", err)
	}
	if _, err := c.Acquire(key); err != nil {
		t.Fatalf("second acquire failed: %v", err)
	}
	if err := c.Release(key); err != nil {
		t.Fatalf("first release failed: %v", err)
	}
	if err := c.Release(key); err != nil {
		t.Fatalf("second release failed: %v", err)
	}
	if err := c.Release(key); !errors.Is(err, impl.ErrNotInUse) {
		t.Fatalf("third release error = %v, want ErrNotInUse", err)
	}
	if stats := c.Stats(); stats.Pinned != 0 {
		t.Fatalf("pinned total after releases = %d, want 0", stats.Pinned)
	}
}

func TestEvictWithinBudgetIsNoOp(t *testing.T) {
	c := newVariantCache(3)
	if err := c.SetFrame(1); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	first := mustVariantKey(t, c, impl.VariantFields{MaterialID: "mat-a", Quality: 1, Pass: "main"})
	mustRequestVariant(t, c, first)
	mustCompileVariant(t, c, first)
	second := mustVariantKey(t, c, impl.VariantFields{MaterialID: "mat-b", Quality: 1, Pass: "main"})
	mustRequestVariant(t, c, second)
	mustCompileVariant(t, c, second)
	evicted, err := c.Evict()
	if err != nil {
		t.Fatalf("Evict failed: %v", err)
	}
	if len(evicted) != 0 {
		t.Fatalf("evicted = %v, want none", evicted)
	}
	stats := c.Stats()
	if stats.Compiled != 2 || stats.Evicted != 0 {
		t.Fatalf("stats after no-op eviction = %+v, want two compiled and none evicted", stats)
	}
}

func TestEvictOldestCompiledVariant(t *testing.T) {
	c := newVariantCache(2)
	if err := c.SetFrame(1); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	first := mustVariantKey(t, c, impl.VariantFields{MaterialID: "mat-a", Quality: 1, Pass: "main"})
	mustRequestVariant(t, c, first)
	mustCompileVariant(t, c, first)
	if err := c.SetFrame(2); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	second := mustVariantKey(t, c, impl.VariantFields{MaterialID: "mat-b", Quality: 1, Pass: "main"})
	mustRequestVariant(t, c, second)
	mustCompileVariant(t, c, second)
	if err := c.SetFrame(3); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	third := mustVariantKey(t, c, impl.VariantFields{MaterialID: "mat-c", Quality: 1, Pass: "main"})
	mustRequestVariant(t, c, third)
	mustCompileVariant(t, c, third)
	evicted, err := c.Evict()
	if err != nil {
		t.Fatalf("Evict failed: %v", err)
	}
	if len(evicted) != 1 || evicted[0] != first {
		t.Fatalf("evicted = %v, want [%q]", evicted, first)
	}
	state, err := c.State(first)
	if err != nil || state.Status != impl.VariantEvicted {
		t.Fatalf("evicted state = %+v/%v, want evicted", state, err)
	}
	stats := c.Stats()
	if stats.Compiled != 2 || stats.Evicted != 1 {
		t.Fatalf("stats after eviction = %+v, want two compiled and one evicted", stats)
	}
}

func TestEvictTieBreaksByKey(t *testing.T) {
	c := newVariantCache(1)
	if err := c.SetFrame(1); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	keyB := mustVariantKey(t, c, impl.VariantFields{MaterialID: "mat-b", Quality: 1, Pass: "main"})
	mustRequestVariant(t, c, keyB)
	mustCompileVariant(t, c, keyB)
	keyA := mustVariantKey(t, c, impl.VariantFields{MaterialID: "mat-a", Quality: 1, Pass: "main"})
	mustRequestVariant(t, c, keyA)
	mustCompileVariant(t, c, keyA)
	smaller := keyA
	if keyB < smaller {
		smaller = keyB
	}
	evicted, err := c.Evict()
	if err != nil {
		t.Fatalf("Evict failed: %v", err)
	}
	if len(evicted) != 1 || evicted[0] != smaller {
		t.Fatalf("evicted = %v, want [%q]", evicted, smaller)
	}
}

func TestReRequestEvictedVariant(t *testing.T) {
	c := newVariantCache(1)
	if err := c.SetFrame(1); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	first := mustVariantKey(t, c, impl.VariantFields{MaterialID: "mat-a", Quality: 1, Pass: "main"})
	mustRequestVariant(t, c, first)
	mustCompileVariant(t, c, first)
	if err := c.SetFrame(2); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	second := mustVariantKey(t, c, impl.VariantFields{MaterialID: "mat-b", Quality: 1, Pass: "main"})
	mustRequestVariant(t, c, second)
	mustCompileVariant(t, c, second)
	evicted, err := c.Evict()
	if err != nil || len(evicted) != 1 || evicted[0] != first {
		t.Fatalf("Evict = %v/%v, want [%q]", evicted, err, first)
	}
	if err := c.SetFrame(3); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	entry := mustRequestVariant(t, c, first)
	if entry.Status != impl.VariantRequested || entry.RequestFrame != 3 || entry.CompileCount != 1 {
		t.Fatalf("re-requested entry = %+v, want requested at frame 3 with compile count 1", entry)
	}
	compiled := mustCompileVariant(t, c, first)
	if compiled.Status != impl.VariantCompiled || compiled.CompileCount != 2 {
		t.Fatalf("recompiled entry = %+v, want compiled with compile count 2", compiled)
	}
}

func TestSetFrameRejectsBackwardFrames(t *testing.T) {
	c := newVariantCache(4)
	if err := c.SetFrame(5); err != nil {
		t.Fatalf("SetFrame 5 failed: %v", err)
	}
	if err := c.SetFrame(4); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("backward frame error = %v, want ErrFrameOrder", err)
	}
	if err := c.SetFrame(5); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("same frame error = %v, want ErrFrameOrder", err)
	}
	if err := c.SetFrame(6); err != nil {
		t.Fatalf("forward frame failed: %v", err)
	}
}

func TestStatsAndStateReflectPins(t *testing.T) {
	c := newVariantCache(4)
	if err := c.SetFrame(2); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	key := mustVariantKey(t, c, impl.VariantFields{MaterialID: "mat", Quality: 3, Pass: "main", Keywords: []string{"wet"}})
	mustRequestVariant(t, c, key)
	mustCompileVariant(t, c, key)
	if _, err := c.Acquire(key); err != nil {
		t.Fatalf("Acquire failed: %v", err)
	}
	stats := c.Stats()
	if stats.Variants != 1 || stats.Requested != 0 || stats.Compiled != 1 || stats.Evicted != 0 || stats.Pinned != 1 || stats.Budget != 4 {
		t.Fatalf("stats = %+v, want one compiled pinned variant with budget 4", stats)
	}
	state, err := c.State(key)
	if err != nil {
		t.Fatalf("State failed: %v", err)
	}
	if state.Quality != 3 || len(state.Keywords) != 1 || state.Keywords[0] != "wet" || state.Pins != 1 {
		t.Fatalf("state = %+v, want quality 3, keyword wet and one pin", state)
	}
	if _, err := c.State("missing"); !errors.Is(err, impl.ErrVariantUnknown) {
		t.Fatalf("unknown state error = %v, want ErrVariantUnknown", err)
	}
}

func TestEvictionOrderSurvivesSnapshot(t *testing.T) {
	c := newVariantCache(2)
	if err := c.SetFrame(1); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	first := mustVariantKey(t, c, impl.VariantFields{MaterialID: "mat-a", Quality: 1, Pass: "main"})
	mustRequestVariant(t, c, first)
	mustCompileVariant(t, c, first)
	if err := c.SetFrame(2); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	second := mustVariantKey(t, c, impl.VariantFields{MaterialID: "mat-b", Quality: 1, Pass: "main"})
	mustRequestVariant(t, c, second)
	mustCompileVariant(t, c, second)
	if err := c.SetFrame(3); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	third := mustVariantKey(t, c, impl.VariantFields{MaterialID: "mat-c", Quality: 1, Pass: "main"})
	mustRequestVariant(t, c, third)
	mustCompileVariant(t, c, third)
	if evicted, err := c.Evict(); err != nil || len(evicted) != 1 || evicted[0] != first {
		t.Fatalf("first Evict = %v/%v, want [%q]", evicted, err, first)
	}
	data, err := c.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newVariantCache(2)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Stats() != c.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), c.Stats())
	}
	evicted, err := restored.Evict()
	if err != nil {
		t.Fatalf("restored Evict failed: %v", err)
	}
	if len(evicted) != 1 || evicted[0] != second {
		t.Fatalf("restored eviction = %v, want [%q]", evicted, second)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	c := newVariantCache(4)
	key := mustVariantKey(t, c, impl.VariantFields{MaterialID: "mat", Quality: 1, Pass: "main"})
	mustRequestVariant(t, c, key)
	mustCompileVariant(t, c, key)
	if err := c.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := c.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	state, err := c.State(key)
	if err != nil || state.Status != impl.VariantCompiled {
		t.Fatalf("state after bad restore = %+v/%v, want compiled", state, err)
	}
	if stats := c.Stats(); stats.Compiled != 1 || stats.Evicted != 0 {
		t.Fatalf("stats after bad restore = %+v, want one compiled variant", stats)
	}
}

func TestConfigAndUnboundedCache(t *testing.T) {
	c := newVariantCache(0)
	if c.Config().MaxVariants != 0 {
		t.Fatalf("Config = %+v, want MaxVariants 0", c.Config())
	}
	if err := c.SetFrame(1); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	first := mustVariantKey(t, c, impl.VariantFields{MaterialID: "mat-a", Quality: 1, Pass: "main"})
	mustRequestVariant(t, c, first)
	mustCompileVariant(t, c, first)
	second := mustVariantKey(t, c, impl.VariantFields{MaterialID: "mat-b", Quality: 1, Pass: "main"})
	mustRequestVariant(t, c, second)
	mustCompileVariant(t, c, second)
	evicted, err := c.Evict()
	if err != nil || len(evicted) != 0 {
		t.Fatalf("unbounded Evict = %v/%v, want no evictions", evicted, err)
	}
	if stats := c.Stats(); stats.Compiled != 2 || stats.Budget != 0 {
		t.Fatalf("stats = %+v, want two compiled with budget 0", stats)
	}
}
