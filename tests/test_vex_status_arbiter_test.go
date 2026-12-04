package task

import (
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch60-go-safety-vuln-02"
)

func newArbiter(max int) *impl.VexStatusArbiter {
	return impl.NewVexStatusArbiter(impl.ArbiterConfig{MaxStatements: max})
}

func mustStatement(t *testing.T, a *impl.VexStatusArbiter, id, component string, status impl.VexStatus) impl.VexStatement {
	t.Helper()
	stmt, err := a.AddStatement(id, component, status)
	if err != nil {
		t.Fatalf("AddStatement(%q, %q, %q) failed: %v", id, component, status, err)
	}
	return stmt
}

func mustWithdraw(t *testing.T, a *impl.VexStatusArbiter, id string) {
	t.Helper()
	if err := a.Withdraw(id); err != nil {
		t.Fatalf("Withdraw(%q) failed: %v", id, err)
	}
}

func TestAddStatementValidatesInput(t *testing.T) {
	a := newArbiter(4)
	if _, err := a.AddStatement(" ", "component-a", impl.VexAffected); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank statement id error = %v, want ErrInvalidRequest", err)
	}
	if _, err := a.AddStatement("s1", " ", impl.VexAffected); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank component error = %v, want ErrInvalidRequest", err)
	}
	if _, err := a.AddStatement("s1", "component-a", impl.VexStatus("bogus")); !errors.Is(err, impl.ErrInvalidVexStatus) {
		t.Fatalf("invalid status error = %v, want ErrInvalidVexStatus", err)
	}
	stmt := mustStatement(t, a, "s1", "component-a", impl.VexAffected)
	if stmt.Sequence != 1 || stmt.Withdrawn {
		t.Fatalf("first statement = %+v, want sequence 1 and active", stmt)
	}
}

func TestAddStatementRejectsDuplicates(t *testing.T) {
	a := newArbiter(4)
	mustStatement(t, a, "s1", "component-a", impl.VexAffected)
	if _, err := a.AddStatement("s1", "component-b", impl.VexFixed); !errors.Is(err, impl.ErrStatementExists) {
		t.Fatalf("duplicate statement error = %v, want ErrStatementExists", err)
	}
}

func TestAddStatementHonorsBudget(t *testing.T) {
	a := newArbiter(1)
	mustStatement(t, a, "s1", "component-a", impl.VexAffected)
	if _, err := a.AddStatement("s2", "component-b", impl.VexFixed); !errors.Is(err, impl.ErrStatementBudget) {
		t.Fatalf("second statement error = %v, want ErrStatementBudget", err)
	}
	mustWithdraw(t, a, "s1")
	stmt := mustStatement(t, a, "s2", "component-b", impl.VexFixed)
	if stmt.Sequence != 2 {
		t.Fatalf("statement after withdrawal sequence = %d, want 2", stmt.Sequence)
	}
}

func TestPriorityOrderIsFixed(t *testing.T) {
	a := newArbiter(4)
	if a.Priority(impl.VexFixed) <= a.Priority(impl.VexNotAffected) {
		t.Fatalf("fixed priority %d must be above not_affected %d", a.Priority(impl.VexFixed), a.Priority(impl.VexNotAffected))
	}
	if a.Priority(impl.VexNotAffected) <= a.Priority(impl.VexAffected) {
		t.Fatalf("not_affected priority %d must be above affected %d", a.Priority(impl.VexNotAffected), a.Priority(impl.VexAffected))
	}
	if a.Priority(impl.VexAffected) <= a.Priority(impl.VexUnknown) {
		t.Fatalf("affected priority %d must be above unknown %d", a.Priority(impl.VexAffected), a.Priority(impl.VexUnknown))
	}
	if a.Priority(impl.VexStatus("bogus")) != 0 {
		t.Fatalf("invalid status priority = %d, want 0", a.Priority(impl.VexStatus("bogus")))
	}
}

func TestResolveSingleStatementPerComponent(t *testing.T) {
	a := newArbiter(8)
	mustStatement(t, a, "s1", "component-a", impl.VexAffected)
	mustStatement(t, a, "s2", "component-b", impl.VexFixed)
	mustStatement(t, a, "s3", "component-c", impl.VexUnknown)
	cases := []struct {
		component string
		status    impl.VexStatus
		id        string
	}{
		{"component-a", impl.VexAffected, "s1"},
		{"component-b", impl.VexFixed, "s2"},
		{"component-c", impl.VexUnknown, "s3"},
	}
	for _, tc := range cases {
		got, ok := a.Resolve(tc.component)
		if !ok {
			t.Fatalf("Resolve(%q) missing", tc.component)
		}
		if got.Status != tc.status || got.StatementID != tc.id || got.Active != 1 || got.Withdrawn != 0 {
			t.Fatalf("Resolve(%q) = %+v, want status %q from %q", tc.component, got, tc.status, tc.id)
		}
	}
}

func TestResolveUnknownComponent(t *testing.T) {
	a := newArbiter(4)
	if _, ok := a.Resolve("component-ghost"); ok {
		t.Fatal("Resolve reported an unknown component")
	}
	if _, err := a.Recompute("component-ghost"); !errors.Is(err, impl.ErrStatementNotFound) {
		t.Fatalf("recompute unknown component error = %v, want ErrStatementNotFound", err)
	}
}

func TestLookupAndStatements(t *testing.T) {
	a := newArbiter(8)
	mustStatement(t, a, "s1", "component-a", impl.VexAffected)
	mustStatement(t, a, "s2", "component-b", impl.VexFixed)
	first, ok := a.Lookup("s1")
	if !ok || first.Component != "component-a" || first.Status != impl.VexAffected || first.Sequence != 1 || first.Withdrawn {
		t.Fatalf("Lookup(s1) = %+v/%v, want active affected statement with sequence 1", first, ok)
	}
	if _, ok := a.Lookup("ghost"); ok {
		t.Fatal("Lookup found an unknown statement")
	}
	if active := a.Statements("component-a"); len(active) != 1 || active[0].ID != "s1" {
		t.Fatalf("Statements(component-a) = %+v, want only s1", active)
	}
	if active := a.Statements("component-b"); len(active) != 1 || active[0].ID != "s2" {
		t.Fatalf("Statements(component-b) = %+v, want only s2", active)
	}
	if got := a.Statements("component-ghost"); len(got) != 0 {
		t.Fatalf("Statements(component-ghost) = %d, want 0", len(got))
	}
}

func TestWithdrawMarksStatementAndStats(t *testing.T) {
	a := newArbiter(4)
	mustStatement(t, a, "s1", "component-a", impl.VexAffected)
	mustWithdraw(t, a, "s1")
	stmt, ok := a.Lookup("s1")
	if !ok || !stmt.Withdrawn {
		t.Fatalf("Lookup after withdrawal = %+v/%v, want a withdrawn statement", stmt, ok)
	}
	if active := a.Statements("component-a"); len(active) != 0 {
		t.Fatalf("active statements after withdrawal = %d, want 0", len(active))
	}
	stats := a.Stats()
	if stats.ActiveStatements != 0 || stats.Withdrawn != 1 || stats.Sequence != 1 {
		t.Fatalf("stats after withdrawal = %+v, want zero active, one withdrawn and sequence 1", stats)
	}
}

func TestWithdrawErrors(t *testing.T) {
	a := newArbiter(4)
	if err := a.Withdraw("ghost"); !errors.Is(err, impl.ErrStatementNotFound) {
		t.Fatalf("unknown withdrawal error = %v, want ErrStatementNotFound", err)
	}
	mustStatement(t, a, "s1", "component-a", impl.VexAffected)
	mustWithdraw(t, a, "s1")
	if err := a.Withdraw("s1"); !errors.Is(err, impl.ErrStatementAlreadyWithdrawn) {
		t.Fatalf("second withdrawal error = %v, want ErrStatementAlreadyWithdrawn", err)
	}
}

func TestWithdrawFreesBudget(t *testing.T) {
	a := newArbiter(1)
	mustStatement(t, a, "s1", "component-a", impl.VexAffected)
	mustWithdraw(t, a, "s1")
	stmt := mustStatement(t, a, "s2", "component-b", impl.VexFixed)
	if stmt.Sequence != 2 || stmt.Withdrawn {
		t.Fatalf("statement after budget release = %+v, want sequence 2 and active", stmt)
	}
	stats := a.Stats()
	if stats.ActiveStatements != 1 || stats.Withdrawn != 1 || stats.Components != 2 {
		t.Fatalf("stats after budget release = %+v, want one active, one withdrawn and two components", stats)
	}
}

func TestSequenceContinuesAcrossSnapshot(t *testing.T) {
	a := newArbiter(8)
	mustStatement(t, a, "s1", "component-a", impl.VexAffected)
	mustStatement(t, a, "s2", "component-b", impl.VexFixed)
	mustWithdraw(t, a, "s2")
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newArbiter(8)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	stmt := mustStatement(t, restored, "s3", "component-c", impl.VexNotAffected)
	if stmt.Sequence != 3 {
		t.Fatalf("sequence after restore = %d, want 3", stmt.Sequence)
	}
}

func TestStatsCountsComponentsAndStatements(t *testing.T) {
	a := newArbiter(8)
	mustStatement(t, a, "s1", "component-a", impl.VexAffected)
	mustStatement(t, a, "s2", "component-b", impl.VexFixed)
	mustStatement(t, a, "s3", "component-c", impl.VexUnknown)
	mustWithdraw(t, a, "s3")
	stats := a.Stats()
	if stats.Components != 3 || stats.ActiveStatements != 2 || stats.Withdrawn != 1 || stats.Sequence != 3 {
		t.Fatalf("stats = %+v, want three components, two active, one withdrawn and sequence 3", stats)
	}
}

func TestConcurrentAddAssignsUniqueSequences(t *testing.T) {
	a := newArbiter(64)
	const workers = 24
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	sequences := make(chan int, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			stmt, err := a.AddStatement(fmt.Sprintf("s-%02d", n), "component-c", impl.VexAffected)
			if err != nil {
				errs <- err
				return
			}
			sequences <- stmt.Sequence
		}(i)
	}
	wg.Wait()
	close(errs)
	close(sequences)
	for err := range errs {
		t.Fatalf("concurrent statement error = %v, want nil", err)
	}
	seen := map[int]bool{}
	for seq := range sequences {
		if seq < 1 || seq > workers {
			t.Fatalf("sequence %d outside 1..%d", seq, workers)
		}
		if seen[seq] {
			t.Fatalf("sequence %d assigned twice", seq)
		}
		seen[seq] = true
	}
	if len(seen) != workers {
		t.Fatalf("distinct sequences = %d, want %d", len(seen), workers)
	}
	stats := a.Stats()
	if stats.ActiveStatements != workers || stats.Sequence != workers {
		t.Fatalf("stats after concurrent add = %+v, want %d active statements", stats, workers)
	}
}

func TestSnapshotRestorePreservesStatements(t *testing.T) {
	a := newArbiter(8)
	mustStatement(t, a, "s1", "component-a", impl.VexAffected)
	mustStatement(t, a, "s2", "component-b", impl.VexFixed)
	mustWithdraw(t, a, "s2")
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newArbiter(8)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if a.Stats() != restored.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), a.Stats())
	}
	if !reflect.DeepEqual(a.Statements("component-a"), restored.Statements("component-a")) {
		t.Fatalf("restored active statements = %+v, want %+v", restored.Statements("component-a"), a.Statements("component-a"))
	}
	second, ok := restored.Lookup("s2")
	if !ok || !second.Withdrawn {
		t.Fatalf("restored withdrawn statement = %+v/%v, want withdrawn", second, ok)
	}
	status, ok := restored.Resolve("component-a")
	if !ok || status.Status != impl.VexAffected || status.StatementID != "s1" {
		t.Fatalf("restored conclusion = %+v/%v, want affected from s1", status, ok)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	a := newArbiter(8)
	mustStatement(t, a, "s1", "component-a", impl.VexAffected)
	before := a.Stats()
	if err := a.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := a.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if after := a.Stats(); after != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", after, before)
	}
	stmt, ok := a.Lookup("s1")
	if !ok || stmt.Withdrawn {
		t.Fatalf("statement after bad restore = %+v/%v, want active", stmt, ok)
	}
}
