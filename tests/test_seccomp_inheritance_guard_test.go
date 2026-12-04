package task

import (
	"errors"
	"strings"
	"sync"
	"testing"

	impl "gsb/batch60-go-safety-sys-01"
)

func newSeccompGuard(maxFilters, maxProcesses int) *impl.SeccompInheritanceGuard {
	return impl.NewSeccompInheritanceGuard(impl.SeccompConfig{MaxFiltersPerProcess: maxFilters, MaxProcesses: maxProcesses})
}

func mustSeccompProcess(t *testing.T, g *impl.SeccompInheritanceGuard, processID, image string) {
	t.Helper()
	if err := g.CreateProcess(processID, image); err != nil {
		t.Fatalf("CreateProcess(%q) failed: %v", processID, err)
	}
}

func mustSeccompFilter(t *testing.T, g *impl.SeccompInheritanceGuard, processID, filterID string, allowed ...string) {
	t.Helper()
	if err := g.Install(processID, filterID, allowed); err != nil {
		t.Fatalf("Install(%q, %q) failed: %v", processID, filterID, err)
	}
}

func TestCreateProcessValidatesAndBudgets(t *testing.T) {
	g := newSeccompGuard(2, 2)
	if err := g.CreateProcess("", "init"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank process error = %v, want ErrInvalidRequest", err)
	}
	if err := g.CreateProcess("p1", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank image error = %v, want ErrInvalidRequest", err)
	}
	mustSeccompProcess(t, g, "p1", "init")
	if err := g.CreateProcess("p1", "init"); !errors.Is(err, impl.ErrProcessExists) {
		t.Fatalf("duplicate process error = %v, want ErrProcessExists", err)
	}
	mustSeccompProcess(t, g, "p2", "init")
	if err := g.CreateProcess("p3", "init"); !errors.Is(err, impl.ErrProcessBudget) {
		t.Fatalf("process budget error = %v, want ErrProcessBudget", err)
	}
	if stats := g.Stats(); stats.Processes != 2 {
		t.Fatalf("process count = %d, want 2", stats.Processes)
	}
}

func TestInstallValidatesAndNormalizes(t *testing.T) {
	g := newSeccompGuard(3, 4)
	mustSeccompProcess(t, g, "p1", "init")
	if err := g.Install("p-ghost", "f1", []string{"read"}); !errors.Is(err, impl.ErrProcessNotFound) {
		t.Fatalf("unknown process install error = %v, want ErrProcessNotFound", err)
	}
	if err := g.Install("p1", " ", []string{"read"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank filter error = %v, want ErrInvalidRequest", err)
	}
	if err := g.Install("p1", "f1", []string{" "}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank syscall error = %v, want ErrInvalidRequest", err)
	}
	mustSeccompFilter(t, g, "p1", "f1", " read ", "WRITE", "read")
	chain, err := g.FilterChain("p1")
	if err != nil || len(chain) != 1 {
		t.Fatalf("FilterChain = %v/%v, want one filter", chain, err)
	}
	if chain[0].ID != "f1" || strings.Join(chain[0].Allowed, ",") != "read,write" {
		t.Fatalf("filter view = %+v, want f1 with read,write", chain[0])
	}
	view, ok := g.Process("p1")
	if !ok || view.Filters != 1 || view.Image != "init" || view.Generation != 0 {
		t.Fatalf("Process = %+v/%v, want one filter on init generation 0", view, ok)
	}
	if stats := g.Stats(); stats.Filters != 1 {
		t.Fatalf("filter count = %d, want 1", stats.Filters)
	}
}

func TestInstallRejectsConflictingDefinition(t *testing.T) {
	g := newSeccompGuard(3, 4)
	mustSeccompProcess(t, g, "p1", "init")
	mustSeccompFilter(t, g, "p1", "f1", "read")
	if err := g.Install("p1", "f1", []string{"read"}); err != nil {
		t.Fatalf("idempotent install failed: %v", err)
	}
	if err := g.Install("p1", "f1", []string{"write"}); !errors.Is(err, impl.ErrFilterExists) {
		t.Fatalf("conflicting filter error = %v, want ErrFilterExists", err)
	}
	chain, err := g.FilterChain("p1")
	if err != nil || len(chain) != 1 {
		t.Fatalf("FilterChain = %v/%v, want one filter", chain, err)
	}
	if stats := g.Stats(); stats.Filters != 1 {
		t.Fatalf("filter count after conflict = %d, want 1", stats.Filters)
	}
}

func TestInstallFilterBudget(t *testing.T) {
	g := newSeccompGuard(1, 4)
	mustSeccompProcess(t, g, "p1", "init")
	mustSeccompFilter(t, g, "p1", "f1", "read")
	if err := g.Install("p1", "f2", []string{"write"}); !errors.Is(err, impl.ErrFilterBudget) {
		t.Fatalf("filter budget error = %v, want ErrFilterBudget", err)
	}
	chain, err := g.FilterChain("p1")
	if err != nil || len(chain) != 1 || chain[0].ID != "f1" {
		t.Fatalf("chain after budget rejection = %v/%v, want only f1", chain, err)
	}
}

func TestForkCopiesParentChain(t *testing.T) {
	g := newSeccompGuard(3, 4)
	mustSeccompProcess(t, g, "p1", "init")
	mustSeccompFilter(t, g, "p1", "f1", "read", "write")
	if err := g.Fork("p1", "c1"); err != nil {
		t.Fatalf("Fork failed: %v", err)
	}
	view, ok := g.Process("c1")
	if !ok || view.Image != "init" || view.Filters != 1 || view.Generation != 0 {
		t.Fatalf("child view = %+v/%v, want init with one filter", view, ok)
	}
	chain, err := g.FilterChain("c1")
	if err != nil || len(chain) != 1 || chain[0].ID != "f1" {
		t.Fatalf("child chain = %v/%v, want f1", chain, err)
	}
	if allowed, err := g.Allowed("c1", "read"); err != nil || !allowed {
		t.Fatalf("Allowed(read) = %v/%v, want true", allowed, err)
	}
	if allowed, err := g.Allowed("c1", "write"); err != nil || !allowed {
		t.Fatalf("Allowed(write) = %v/%v, want true", allowed, err)
	}
	if stats := g.Stats(); stats.Forks != 1 {
		t.Fatalf("fork count = %d, want 1", stats.Forks)
	}
}

func TestForkRejectsBadInputs(t *testing.T) {
	g := newSeccompGuard(3, 4)
	if err := g.Fork("p-ghost", "c1"); !errors.Is(err, impl.ErrProcessNotFound) {
		t.Fatalf("unknown parent error = %v, want ErrProcessNotFound", err)
	}
	mustSeccompProcess(t, g, "p1", "init")
	if err := g.Fork("p1", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank child error = %v, want ErrInvalidRequest", err)
	}
	if err := g.Fork("p1", "c1"); err != nil {
		t.Fatalf("first Fork failed: %v", err)
	}
	if err := g.Fork("p1", "c1"); !errors.Is(err, impl.ErrProcessExists) {
		t.Fatalf("duplicate child error = %v, want ErrProcessExists", err)
	}
}

func TestExecAppliesStricterFilter(t *testing.T) {
	g := newSeccompGuard(4, 4)
	mustSeccompProcess(t, g, "p1", "init")
	mustSeccompFilter(t, g, "p1", "f1", "read", "write")
	if err := g.Exec("p1", "app2", "f2", []string{"read"}); err != nil {
		t.Fatalf("Exec failed: %v", err)
	}
	view, ok := g.Process("p1")
	if !ok || view.Image != "app2" || view.Generation != 1 || view.Filters != 2 {
		t.Fatalf("process after exec = %+v/%v, want app2 generation 1 with two filters", view, ok)
	}
	if allowed, err := g.Allowed("p1", "read"); err != nil || !allowed {
		t.Fatalf("Allowed(read) = %v/%v, want true", allowed, err)
	}
	if allowed, err := g.Allowed("p1", "write"); err != nil || allowed {
		t.Fatalf("Allowed(write) = %v/%v, want false", allowed, err)
	}
	if stats := g.Stats(); stats.Execs != 1 {
		t.Fatalf("exec count = %d, want 1", stats.Execs)
	}
}

func TestExecWithoutFilterKeepsChain(t *testing.T) {
	g := newSeccompGuard(4, 4)
	mustSeccompProcess(t, g, "p1", "init")
	mustSeccompFilter(t, g, "p1", "f1", "read")
	if err := g.Exec("p1", "app2", "", nil); err != nil {
		t.Fatalf("Exec failed: %v", err)
	}
	view, ok := g.Process("p1")
	if !ok || view.Image != "app2" || view.Generation != 1 || view.Filters != 1 {
		t.Fatalf("process after plain exec = %+v/%v, want app2 generation 1 with one filter", view, ok)
	}
	if allowed, err := g.Allowed("p1", "read"); err != nil || !allowed {
		t.Fatalf("Allowed(read) = %v/%v, want true", allowed, err)
	}
	if allowed, err := g.Allowed("p1", "write"); err != nil || allowed {
		t.Fatalf("Allowed(write) = %v/%v, want false", allowed, err)
	}
}

func TestExecRejectsBadInputs(t *testing.T) {
	g := newSeccompGuard(1, 4)
	mustSeccompProcess(t, g, "p1", "init")
	mustSeccompFilter(t, g, "p1", "f1", "read")
	if err := g.Exec("p-ghost", "app2", "", nil); !errors.Is(err, impl.ErrProcessNotFound) {
		t.Fatalf("unknown process exec error = %v, want ErrProcessNotFound", err)
	}
	if err := g.Exec("p1", " ", "", nil); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank image error = %v, want ErrInvalidRequest", err)
	}
	if err := g.Exec("p1", "app2", "", []string{"read"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("allows without filter error = %v, want ErrInvalidRequest", err)
	}
	if err := g.Exec("p1", "app2", "f2", []string{"read"}); !errors.Is(err, impl.ErrFilterBudget) {
		t.Fatalf("filter budget error = %v, want ErrFilterBudget", err)
	}
	view, ok := g.Process("p1")
	if !ok || view.Image != "init" || view.Generation != 0 || view.Filters != 1 {
		t.Fatalf("process after rejected exec = %+v/%v, want unchanged init generation 0", view, ok)
	}
}

func TestAllowedWithoutFiltersIsUnrestricted(t *testing.T) {
	g := newSeccompGuard(4, 4)
	mustSeccompProcess(t, g, "p1", "init")
	for _, name := range []string{"read", "write", "mount"} {
		allowed, err := g.Allowed("p1", name)
		if err != nil || !allowed {
			t.Fatalf("Allowed(%q) = %v/%v, want true without filters", name, allowed, err)
		}
	}
}

func TestAllowedValidatesInput(t *testing.T) {
	g := newSeccompGuard(4, 4)
	if _, err := g.Allowed("p-ghost", "read"); !errors.Is(err, impl.ErrProcessNotFound) {
		t.Fatalf("unknown process allowed error = %v, want ErrProcessNotFound", err)
	}
	mustSeccompProcess(t, g, "p1", "init")
	if _, err := g.Allowed("p1", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank syscall error = %v, want ErrInvalidRequest", err)
	}
	mustSeccompFilter(t, g, "p1", "f1", "read")
	if allowed, err := g.Allowed("p1", "read"); err != nil || !allowed {
		t.Fatalf("Allowed(read) = %v/%v, want true", allowed, err)
	}
	if allowed, err := g.Allowed("p1", "write"); err != nil || allowed {
		t.Fatalf("Allowed(write) = %v/%v, want false", allowed, err)
	}
}

func TestKillRemovesDescendants(t *testing.T) {
	g := newSeccompGuard(4, 8)
	mustSeccompProcess(t, g, "p1", "init")
	if err := g.Fork("p1", "c1"); err != nil {
		t.Fatalf("Fork c1 failed: %v", err)
	}
	if err := g.Fork("c1", "g1"); err != nil {
		t.Fatalf("Fork g1 failed: %v", err)
	}
	if err := g.Fork("p1", "c2"); err != nil {
		t.Fatalf("Fork c2 failed: %v", err)
	}
	if err := g.Kill("p1"); err != nil {
		t.Fatalf("Kill failed: %v", err)
	}
	for _, id := range []string{"p1", "c1", "g1", "c2"} {
		if _, ok := g.Process(id); ok {
			t.Fatalf("process %q survived the kill", id)
		}
	}
	stats := g.Stats()
	if stats.Processes != 0 || stats.Kills != 4 {
		t.Fatalf("stats after kill = %+v, want zero processes and four kills", stats)
	}
	if err := g.Kill("p1"); !errors.Is(err, impl.ErrProcessNotFound) {
		t.Fatalf("second kill error = %v, want ErrProcessNotFound", err)
	}
}

func TestSnapshotRestorePreservesProcessTree(t *testing.T) {
	g := newSeccompGuard(4, 8)
	mustSeccompProcess(t, g, "p1", "init")
	mustSeccompFilter(t, g, "p1", "f1", "read", "write")
	if err := g.Fork("p1", "c1"); err != nil {
		t.Fatalf("Fork failed: %v", err)
	}
	if err := g.Exec("c1", "app2", "f2", []string{"read"}); err != nil {
		t.Fatalf("Exec failed: %v", err)
	}
	before := g.Stats()
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newSeccompGuard(4, 8)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	view, ok := restored.Process("c1")
	if !ok || view.Image != "app2" || view.Generation != 1 || view.Filters != 2 {
		t.Fatalf("restored child = %+v/%v, want app2 generation 1 with two filters", view, ok)
	}
	if allowed, err := restored.Allowed("c1", "read"); err != nil || !allowed {
		t.Fatalf("restored Allowed(read) = %v/%v, want true", allowed, err)
	}
	if allowed, err := restored.Allowed("c1", "write"); err != nil || allowed {
		t.Fatalf("restored Allowed(write) = %v/%v, want false", allowed, err)
	}
	if restored.Stats() != before {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), before)
	}
	if err := restored.Fork("c1", "g1"); err != nil {
		t.Fatalf("Fork after restore failed: %v", err)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	g := newSeccompGuard(4, 8)
	mustSeccompProcess(t, g, "p1", "init")
	mustSeccompFilter(t, g, "p1", "f1", "read")
	before := g.Stats()
	if err := g.Restore([]byte("not-a-seccomp-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if g.Stats() != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", g.Stats(), before)
	}
	if allowed, err := g.Allowed("p1", "read"); err != nil || !allowed {
		t.Fatalf("Allowed(read) after bad restore = %v/%v, want true", allowed, err)
	}
	if _, ok := g.Process("p1"); !ok {
		t.Fatal("process p1 lost after bad restore")
	}
}

func TestConcurrentForkCreatesOneChild(t *testing.T) {
	g := newSeccompGuard(4, 8)
	mustSeccompProcess(t, g, "p1", "init")

	const workers = 24
	var wg sync.WaitGroup
	results := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results <- g.Fork("p1", "c1")
		}()
	}
	wg.Wait()
	close(results)
	created := 0
	rejected := 0
	for err := range results {
		switch {
		case err == nil:
			created++
		case errors.Is(err, impl.ErrProcessExists):
			rejected++
		default:
			t.Fatalf("concurrent fork error = %v, want nil or ErrProcessExists", err)
		}
	}
	if created != 1 || rejected != workers-1 {
		t.Fatalf("concurrent fork counts = %d/%d, want 1/%d", created, rejected, workers-1)
	}
	stats := g.Stats()
	if stats.Processes != 2 || stats.Forks != 1 {
		t.Fatalf("stats after concurrent fork = %+v, want two processes and one fork", stats)
	}
}
