package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch60-go-safety-vuln-03"
)

func newLedger(maxSymbols, maxEdges int) *impl.ReachabilityLedger {
	return impl.NewReachabilityLedger(impl.LedgerConfig{MaxSymbols: maxSymbols, MaxEdges: maxEdges})
}

func mustSymbol(t *testing.T, l *impl.ReachabilityLedger, name string) {
	t.Helper()
	if err := l.AddSymbol(name); err != nil {
		t.Fatalf("AddSymbol(%q) failed: %v", name, err)
	}
}

func mustSymbols(t *testing.T, l *impl.ReachabilityLedger, names ...string) {
	t.Helper()
	for _, name := range names {
		mustSymbol(t, l, name)
	}
}

func mustEdge(t *testing.T, l *impl.ReachabilityLedger, from, to string) {
	t.Helper()
	if err := l.AddEdge(from, to); err != nil {
		t.Fatalf("AddEdge(%q, %q) failed: %v", from, to, err)
	}
}

func mustEntry(t *testing.T, l *impl.ReachabilityLedger, name string) {
	t.Helper()
	if err := l.SetEntry(name); err != nil {
		t.Fatalf("SetEntry(%q) failed: %v", name, err)
	}
}

func mustRecompute(t *testing.T, l *impl.ReachabilityLedger, want int) {
	t.Helper()
	got, err := l.Recompute()
	if err != nil {
		t.Fatalf("Recompute failed: %v", err)
	}
	if got != want {
		t.Fatalf("Recompute = %d, want %d", got, want)
	}
}

func mustState(t *testing.T, l *impl.ReachabilityLedger, name string, want impl.SymbolState) {
	t.Helper()
	got, ok := l.State(name)
	if !ok {
		t.Fatalf("State(%q) missing", name)
	}
	if got != want {
		t.Fatalf("State(%q) = %q, want %q", name, got, want)
	}
}

func TestAddSymbolValidatesAndRejectsDuplicates(t *testing.T) {
	l := newLedger(8, 8)
	if err := l.AddSymbol(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank symbol error = %v, want ErrInvalidRequest", err)
	}
	mustSymbol(t, l, "main")
	if err := l.AddSymbol("main"); !errors.Is(err, impl.ErrSymbolExists) {
		t.Fatalf("duplicate symbol error = %v, want ErrSymbolExists", err)
	}
	if stats := l.Stats(); stats.Symbols != 1 {
		t.Fatalf("stats after duplicate = %+v, want one symbol", stats)
	}
}

func TestAddSymbolHonorsSymbolBudget(t *testing.T) {
	l := newLedger(2, 8)
	mustSymbols(t, l, "a", "b")
	if err := l.AddSymbol("c"); !errors.Is(err, impl.ErrSymbolBudget) {
		t.Fatalf("third symbol error = %v, want ErrSymbolBudget", err)
	}
	if stats := l.Stats(); stats.Symbols != 2 {
		t.Fatalf("stats at symbol budget = %+v, want two symbols", stats)
	}
}

func TestAddEdgeRequiresKnownSymbols(t *testing.T) {
	l := newLedger(8, 8)
	mustSymbols(t, l, "a", "b")
	if err := l.AddEdge(" ", "b"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank edge source error = %v, want ErrInvalidRequest", err)
	}
	if err := l.AddEdge("a", "ghost"); !errors.Is(err, impl.ErrSymbolNotFound) {
		t.Fatalf("unknown edge target error = %v, want ErrSymbolNotFound", err)
	}
	if err := l.AddEdge("ghost", "a"); !errors.Is(err, impl.ErrSymbolNotFound) {
		t.Fatalf("unknown edge source error = %v, want ErrSymbolNotFound", err)
	}
	if stats := l.Stats(); stats.Edges != 0 {
		t.Fatalf("stats after rejected edges = %+v, want no edges", stats)
	}
}

func TestAddEdgeIsIdempotentAndBudgeted(t *testing.T) {
	l := newLedger(8, 2)
	mustSymbols(t, l, "a", "b", "c")
	mustEdge(t, l, "a", "b")
	if err := l.AddEdge("a", "b"); err != nil {
		t.Fatalf("duplicate edge failed: %v", err)
	}
	if stats := l.Stats(); stats.Edges != 1 {
		t.Fatalf("stats after duplicate edge = %+v, want one edge", stats)
	}
	mustEdge(t, l, "a", "c")
	if stats := l.Stats(); stats.Edges != 2 {
		t.Fatalf("stats after second edge = %+v, want two edges", stats)
	}
	if err := l.AddEdge("b", "c"); !errors.Is(err, impl.ErrEdgeBudget) {
		t.Fatalf("third distinct edge error = %v, want ErrEdgeBudget", err)
	}
}

func TestRemoveEdge(t *testing.T) {
	l := newLedger(8, 8)
	mustSymbols(t, l, "a", "b")
	if err := l.RemoveEdge("a", "b"); !errors.Is(err, impl.ErrEdgeNotFound) {
		t.Fatalf("unknown edge removal error = %v, want ErrEdgeNotFound", err)
	}
	mustEdge(t, l, "a", "b")
	if err := l.RemoveEdge("a", "b"); err != nil {
		t.Fatalf("RemoveEdge failed: %v", err)
	}
	if stats := l.Stats(); stats.Edges != 0 {
		t.Fatalf("stats after edge removal = %+v, want no edges", stats)
	}
	if err := l.RemoveEdge("a", "b"); !errors.Is(err, impl.ErrEdgeNotFound) {
		t.Fatalf("second removal error = %v, want ErrEdgeNotFound", err)
	}
}

func TestSetEntryAndEntry(t *testing.T) {
	l := newLedger(8, 8)
	if err := l.SetEntry(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank entry error = %v, want ErrInvalidRequest", err)
	}
	if err := l.SetEntry("ghost"); !errors.Is(err, impl.ErrSymbolNotFound) {
		t.Fatalf("unknown entry error = %v, want ErrSymbolNotFound", err)
	}
	mustSymbols(t, l, "main", "other")
	mustEntry(t, l, "main")
	entry, ok := l.Entry()
	if !ok || entry != "main" {
		t.Fatalf("Entry = %q/%v, want main", entry, ok)
	}
	mustEntry(t, l, "other")
	entry, ok = l.Entry()
	if !ok || entry != "other" {
		t.Fatalf("Entry after replacement = %q/%v, want other", entry, ok)
	}
}

func TestRecomputeRequiresEntry(t *testing.T) {
	l := newLedger(8, 8)
	mustSymbol(t, l, "main")
	if _, err := l.Recompute(); !errors.Is(err, impl.ErrNoEntry) {
		t.Fatalf("recompute without entry error = %v, want ErrNoEntry", err)
	}
	if stats := l.Stats(); stats.Generation != 0 {
		t.Fatalf("generation after failed recompute = %d, want 0", stats.Generation)
	}
}

func TestRecomputeMarksReachableChain(t *testing.T) {
	l := newLedger(8, 8)
	mustSymbols(t, l, "main", "a", "b", "isolated")
	mustEdge(t, l, "main", "a")
	mustEdge(t, l, "a", "b")
	mustEntry(t, l, "main")
	mustRecompute(t, l, 3)
	mustState(t, l, "main", impl.SymbolReached)
	mustState(t, l, "a", impl.SymbolReached)
	mustState(t, l, "b", impl.SymbolReached)
	mustState(t, l, "isolated", impl.SymbolUnreached)
	stats := l.Stats()
	if stats.Symbols != 4 || stats.Edges != 2 || stats.Reached != 3 || stats.Unreached != 1 || stats.Generation != 1 {
		t.Fatalf("stats after chain recompute = %+v, want four symbols, two edges and three reached", stats)
	}
}

func TestRecomputeClearsUnreachableAfterEdgeRemoval(t *testing.T) {
	l := newLedger(8, 8)
	mustSymbols(t, l, "main", "a", "b")
	mustEdge(t, l, "main", "a")
	mustEdge(t, l, "a", "b")
	mustEntry(t, l, "main")
	mustRecompute(t, l, 3)
	if err := l.RemoveEdge("a", "b"); err != nil {
		t.Fatalf("RemoveEdge failed: %v", err)
	}
	mustState(t, l, "b", impl.SymbolReached)
	mustRecompute(t, l, 2)
	mustState(t, l, "b", impl.SymbolUnreached)
	stats := l.Stats()
	if stats.Reached != 2 || stats.Unreached != 1 || stats.Generation != 2 {
		t.Fatalf("stats after edge removal = %+v, want two reached and generation 2", stats)
	}
}

func TestConfirmOnlyReachedSymbols(t *testing.T) {
	l := newLedger(8, 8)
	mustSymbols(t, l, "main", "a")
	mustEdge(t, l, "main", "a")
	mustEntry(t, l, "main")
	if err := l.Confirm("ghost"); !errors.Is(err, impl.ErrSymbolNotFound) {
		t.Fatalf("confirm unknown symbol error = %v, want ErrSymbolNotFound", err)
	}
	if err := l.Confirm("a"); !errors.Is(err, impl.ErrSymbolNotReached) {
		t.Fatalf("confirm unreached symbol error = %v, want ErrSymbolNotReached", err)
	}
	mustRecompute(t, l, 2)
	if err := l.Confirm("a"); err != nil {
		t.Fatalf("Confirm(a) failed: %v", err)
	}
	mustState(t, l, "a", impl.SymbolConfirmed)
	if err := l.Confirm("a"); err != nil {
		t.Fatalf("repeated confirm failed: %v", err)
	}
}

func TestConfirmedSymbolSurvivesRecompute(t *testing.T) {
	l := newLedger(8, 8)
	mustSymbols(t, l, "main", "a")
	mustEdge(t, l, "main", "a")
	mustEntry(t, l, "main")
	mustRecompute(t, l, 2)
	if err := l.Confirm("a"); err != nil {
		t.Fatalf("Confirm(a) failed: %v", err)
	}
	mustRecompute(t, l, 2)
	mustState(t, l, "a", impl.SymbolConfirmed)
	if stats := l.Stats(); stats.Confirmed != 1 || stats.Reached != 1 || stats.Generation != 2 {
		t.Fatalf("stats after confirmed recompute = %+v, want one confirmed, one reached and generation 2", stats)
	}
}

func TestReachableAndStateQueries(t *testing.T) {
	l := newLedger(8, 8)
	mustSymbols(t, l, "main", "isolated")
	if _, err := l.Reachable("ghost"); !errors.Is(err, impl.ErrSymbolNotFound) {
		t.Fatalf("reachable unknown symbol error = %v, want ErrSymbolNotFound", err)
	}
	if _, ok := l.State("ghost"); ok {
		t.Fatal("State reported an unknown symbol")
	}
	ok, err := l.Reachable("isolated")
	if err != nil || ok {
		t.Fatalf("Reachable(isolated) = %v/%v, want false and nil", ok, err)
	}
	mustState(t, l, "isolated", impl.SymbolUnreached)
}

func TestConcurrentRecomputeAndConfirm(t *testing.T) {
	l := newLedger(8, 8)
	mustSymbols(t, l, "main", "a", "b")
	mustEdge(t, l, "main", "a")
	mustEdge(t, l, "a", "b")
	mustEntry(t, l, "main")
	mustRecompute(t, l, 3)
	if err := l.Confirm("a"); err != nil {
		t.Fatalf("Confirm(a) failed: %v", err)
	}
	const workers = 20
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			if n%2 == 0 {
				if _, err := l.Recompute(); err != nil {
					errs <- err
				}
				return
			}
			if err := l.Confirm("a"); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent operation error = %v, want nil", err)
	}
	mustState(t, l, "a", impl.SymbolConfirmed)
	stats := l.Stats()
	if stats.Reached != 2 || stats.Confirmed != 1 || stats.Generation != 11 {
		t.Fatalf("stats after concurrent operations = %+v, want two reached, one confirmed and generation 11", stats)
	}
}

func TestSnapshotRestorePreservesGraphAndStates(t *testing.T) {
	l := newLedger(8, 8)
	mustSymbols(t, l, "main", "a", "b")
	mustEdge(t, l, "main", "a")
	mustEdge(t, l, "a", "b")
	mustEntry(t, l, "main")
	mustRecompute(t, l, 3)
	if err := l.Confirm("b"); err != nil {
		t.Fatalf("Confirm(b) failed: %v", err)
	}
	data, err := l.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newLedger(8, 8)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	entry, ok := restored.Entry()
	if !ok || entry != "main" {
		t.Fatalf("restored entry = %q/%v, want main", entry, ok)
	}
	mustState(t, restored, "b", impl.SymbolConfirmed)
	if l.Stats() != restored.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), l.Stats())
	}
	mustRecompute(t, restored, 3)
	mustState(t, restored, "b", impl.SymbolConfirmed)
	if stats := restored.Stats(); stats.Generation != 2 {
		t.Fatalf("generation after restored recompute = %d, want 2", stats.Generation)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	l := newLedger(8, 8)
	mustSymbols(t, l, "main", "a")
	mustEdge(t, l, "main", "a")
	mustEntry(t, l, "main")
	mustRecompute(t, l, 2)
	before := l.Stats()
	if err := l.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := l.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if after := l.Stats(); after != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", after, before)
	}
	mustState(t, l, "main", impl.SymbolReached)
}
