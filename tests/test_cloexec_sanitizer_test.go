package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch60-go-safety-sys-03"
)

func newSanitizer(max int) *impl.CloexecSanitizer {
	return impl.NewCloexecSanitizer(impl.CloexecConfig{MaxFDs: max})
}

func mustOpen(t *testing.T, s *impl.CloexecSanitizer, fd int, name string, cloexec bool) {
	t.Helper()
	if err := s.Open(fd, name, cloexec); err != nil {
		t.Fatalf("Open(%d, %q, %v) failed: %v", fd, name, cloexec, err)
	}
}

func TestOpenValidatesDescriptorAndName(t *testing.T) {
	s := newSanitizer(4)
	if err := s.Open(0, "stdin", false); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero descriptor error = %v, want ErrInvalidRequest", err)
	}
	if err := s.Open(3, "   ", false); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank name error = %v, want ErrInvalidRequest", err)
	}
	mustOpen(t, s, 3, "log", false)
	if err := s.Open(3, "other", true); !errors.Is(err, impl.ErrFDExists) {
		t.Fatalf("duplicate descriptor error = %v, want ErrFDExists", err)
	}
	if stats := s.Stats(); stats.Open != 1 || stats.Marked != 0 {
		t.Fatalf("stats = %+v, want one open unmarked descriptor", stats)
	}
}

func TestBudgetLimitsOpenAndCloseReleases(t *testing.T) {
	s := newSanitizer(2)
	mustOpen(t, s, 3, "a", false)
	mustOpen(t, s, 4, "b", false)
	if err := s.Open(5, "c", false); !errors.Is(err, impl.ErrFDBudget) {
		t.Fatalf("third open error = %v, want ErrFDBudget", err)
	}
	if stats := s.Stats(); stats.Open != 2 {
		t.Fatalf("stats at budget = %+v, want two open descriptors", stats)
	}
	if err := s.Close(4); err != nil {
		t.Fatalf("Close(4) failed: %v", err)
	}
	mustOpen(t, s, 5, "c", false)
	if stats := s.Stats(); stats.Open != 2 {
		t.Fatalf("stats after reuse = %+v, want two open descriptors", stats)
	}
}

func TestMarkAndClearMarkAreIdempotent(t *testing.T) {
	s := newSanitizer(4)
	mustOpen(t, s, 3, "log", false)
	if err := s.Mark(3); err != nil {
		t.Fatalf("Mark(3) failed: %v", err)
	}
	if err := s.Mark(3); err != nil {
		t.Fatalf("second Mark(3) failed: %v", err)
	}
	if stats := s.Stats(); stats.Marked != 1 {
		t.Fatalf("marked count = %d, want 1", stats.Marked)
	}
	if err := s.ClearMark(3); err != nil {
		t.Fatalf("ClearMark(3) failed: %v", err)
	}
	if err := s.ClearMark(3); err != nil {
		t.Fatalf("second ClearMark(3) failed: %v", err)
	}
	if stats := s.Stats(); stats.Marked != 0 {
		t.Fatalf("marked count after clear = %d, want 0", stats.Marked)
	}
	if err := s.Mark(99); !errors.Is(err, impl.ErrFDNotFound) {
		t.Fatalf("unknown mark error = %v, want ErrFDNotFound", err)
	}
	if err := s.ClearMark(99); !errors.Is(err, impl.ErrFDNotFound) {
		t.Fatalf("unknown clear error = %v, want ErrFDNotFound", err)
	}
}

func TestCloseRemovesDescriptor(t *testing.T) {
	s := newSanitizer(4)
	mustOpen(t, s, 3, "first", false)
	if err := s.Close(3); err != nil {
		t.Fatalf("Close(3) failed: %v", err)
	}
	if err := s.Close(3); !errors.Is(err, impl.ErrFDNotFound) {
		t.Fatalf("second close error = %v, want ErrFDNotFound", err)
	}
	mustOpen(t, s, 3, "second", true)
	list, err := s.List(impl.ProcessSelf)
	if err != nil {
		t.Fatalf("List failed: %v", err)
	}
	if len(list) != 1 || list[0].FD != 3 || list[0].Name != "second" {
		t.Fatalf("list after reopen = %+v, want descriptor 3 named second", list)
	}
}

func TestDupCopiesDescriptorName(t *testing.T) {
	s := newSanitizer(4)
	mustOpen(t, s, 3, "data", false)
	if err := s.Dup(3, 5); err != nil {
		t.Fatalf("Dup(3, 5) failed: %v", err)
	}
	list, err := s.List(impl.ProcessSelf)
	if err != nil {
		t.Fatalf("List failed: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("descriptors after dup = %d, want 2", len(list))
	}
	names := map[int]string{}
	for _, info := range list {
		names[info.FD] = info.Name
	}
	if names[3] != "data" || names[5] != "data" {
		t.Fatalf("names after dup = %+v, want data on both descriptors", names)
	}
	if err := s.Dup(3, 5); !errors.Is(err, impl.ErrFDExists) {
		t.Fatalf("dup onto existing error = %v, want ErrFDExists", err)
	}
	if err := s.Dup(99, 7); !errors.Is(err, impl.ErrFDNotFound) {
		t.Fatalf("dup from unknown error = %v, want ErrFDNotFound", err)
	}
	if err := s.Dup(3, 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("dup to zero error = %v, want ErrInvalidRequest", err)
	}
	if stats := s.Stats(); stats.Open != 2 {
		t.Fatalf("stats after dup = %+v, want two descriptors", stats)
	}
}

func TestForkCopiesMarkedDescriptors(t *testing.T) {
	s := newSanitizer(4)
	mustOpen(t, s, 3, "config", true)
	if err := s.Fork("worker"); err != nil {
		t.Fatalf("Fork(worker) failed: %v", err)
	}
	list, err := s.List("worker")
	if err != nil {
		t.Fatalf("child list failed: %v", err)
	}
	if len(list) != 1 || list[0].FD != 3 || list[0].Name != "config" || !list[0].Cloexec {
		t.Fatalf("child list = %+v, want the marked descriptor 3", list)
	}
	if err := s.Close(3); err != nil {
		t.Fatalf("parent close failed: %v", err)
	}
	child, err := s.List("worker")
	if err != nil {
		t.Fatalf("child list after parent close failed: %v", err)
	}
	if len(child) != 1 {
		t.Fatalf("child descriptors after parent close = %d, want 1", len(child))
	}
	parent, err := s.List(impl.ProcessSelf)
	if err != nil {
		t.Fatalf("parent list failed: %v", err)
	}
	if len(parent) != 0 {
		t.Fatalf("parent descriptors after close = %d, want 0", len(parent))
	}
	if err := s.Fork("worker"); !errors.Is(err, impl.ErrProcessExists) {
		t.Fatalf("duplicate fork error = %v, want ErrProcessExists", err)
	}
	if err := s.Fork("   "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank fork error = %v, want ErrInvalidRequest", err)
	}
	if err := s.Fork(impl.ProcessSelf); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("self fork error = %v, want ErrInvalidRequest", err)
	}
}

func TestExecClosesUnmarkedDescriptors(t *testing.T) {
	s := newSanitizer(6)
	mustOpen(t, s, 3, "keep", true)
	mustOpen(t, s, 4, "leak-a", false)
	mustOpen(t, s, 6, "leak-b", false)
	closed, err := s.Exec(impl.ProcessSelf)
	if err != nil {
		t.Fatalf("Exec failed: %v", err)
	}
	if len(closed) != 2 || closed[0] != 4 || closed[1] != 6 {
		t.Fatalf("closed descriptors = %+v, want [4 6]", closed)
	}
	list, err := s.List(impl.ProcessSelf)
	if err != nil {
		t.Fatalf("List failed: %v", err)
	}
	if len(list) != 1 || list[0].FD != 3 || !list[0].Cloexec {
		t.Fatalf("list after exec = %+v, want only the marked descriptor 3", list)
	}
	if stats := s.Stats(); stats.Open != 1 || stats.Marked != 1 || stats.CleanedByExec != 2 {
		t.Fatalf("stats after exec = %+v, want one marked descriptor and two cleaned", stats)
	}
	again, err := s.Exec(impl.ProcessSelf)
	if err != nil {
		t.Fatalf("second Exec failed: %v", err)
	}
	if len(again) != 0 {
		t.Fatalf("second exec closed = %+v, want none", again)
	}
	if err := s.Close(4); !errors.Is(err, impl.ErrFDNotFound) {
		t.Fatalf("close cleaned descriptor error = %v, want ErrFDNotFound", err)
	}
}

func TestProcessOperationsRejectUnknownIdentifiers(t *testing.T) {
	s := newSanitizer(4)
	mustOpen(t, s, 3, "keep", true)
	if err := s.Fork("worker"); err != nil {
		t.Fatalf("Fork failed: %v", err)
	}
	if _, err := s.Exec("ghost"); !errors.Is(err, impl.ErrProcessNotFound) {
		t.Fatalf("exec unknown process error = %v, want ErrProcessNotFound", err)
	}
	if _, err := s.List("ghost"); !errors.Is(err, impl.ErrProcessNotFound) {
		t.Fatalf("list unknown process error = %v, want ErrProcessNotFound", err)
	}
	if err := s.Drop("ghost"); !errors.Is(err, impl.ErrProcessNotFound) {
		t.Fatalf("drop unknown process error = %v, want ErrProcessNotFound", err)
	}
	if err := s.Drop(impl.ProcessSelf); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("drop self error = %v, want ErrInvalidRequest", err)
	}
	if err := s.Drop("worker"); err != nil {
		t.Fatalf("Drop(worker) failed: %v", err)
	}
	if stats := s.Stats(); stats.Children != 0 || stats.ChildFDs != 0 {
		t.Fatalf("stats after drop = %+v, want no children", stats)
	}
}

func TestListIsSortedAndCopied(t *testing.T) {
	s := newSanitizer(8)
	mustOpen(t, s, 7, "seven", false)
	mustOpen(t, s, 3, "three", false)
	mustOpen(t, s, 5, "five", false)
	list, err := s.List(impl.ProcessSelf)
	if err != nil {
		t.Fatalf("List failed: %v", err)
	}
	if len(list) != 3 || list[0].FD != 3 || list[1].FD != 5 || list[2].FD != 7 {
		t.Fatalf("list order = %+v, want descriptors 3, 5, 7", list)
	}
	list[0].Name = "mutated"
	again, err := s.List(impl.ProcessSelf)
	if err != nil {
		t.Fatalf("second List failed: %v", err)
	}
	if again[0].Name != "three" {
		t.Fatalf("list copy mutated internal state to %q", again[0].Name)
	}
	if _, err := s.List("ghost"); !errors.Is(err, impl.ErrProcessNotFound) {
		t.Fatalf("list unknown process error = %v, want ErrProcessNotFound", err)
	}
}

func TestStatsCountParentAndChildren(t *testing.T) {
	s := newSanitizer(8)
	mustOpen(t, s, 3, "a", true)
	mustOpen(t, s, 4, "b", true)
	if err := s.Fork("worker"); err != nil {
		t.Fatalf("Fork failed: %v", err)
	}
	stats := s.Stats()
	if stats.Open != 2 || stats.Marked != 2 || stats.Children != 1 || stats.ChildFDs != 2 || stats.CleanedByExec != 0 {
		t.Fatalf("stats = %+v, want two marked parent descriptors and two child descriptors", stats)
	}
	if err := s.Close(3); err != nil {
		t.Fatalf("Close(3) failed: %v", err)
	}
	if stats := s.Stats(); stats.Open != 1 || stats.Marked != 1 {
		t.Fatalf("stats after close = %+v, want one marked parent descriptor", stats)
	}
	if err := s.ClearMark(4); err != nil {
		t.Fatalf("ClearMark(4) failed: %v", err)
	}
	closed, err := s.Exec(impl.ProcessSelf)
	if err != nil {
		t.Fatalf("Exec failed: %v", err)
	}
	if len(closed) != 1 || closed[0] != 4 {
		t.Fatalf("closed descriptors = %+v, want [4]", closed)
	}
	if stats := s.Stats(); stats.Open != 0 || stats.Marked != 0 || stats.CleanedByExec != 1 || stats.ChildFDs != 2 {
		t.Fatalf("stats after exec = %+v, want zero parent descriptors and two child descriptors", stats)
	}
}

func TestSnapshotRestorePreservesTables(t *testing.T) {
	s := newSanitizer(8)
	mustOpen(t, s, 3, "keep", true)
	mustOpen(t, s, 4, "leak", false)
	if _, err := s.Exec(impl.ProcessSelf); err != nil {
		t.Fatalf("Exec failed: %v", err)
	}
	if err := s.Fork("worker"); err != nil {
		t.Fatalf("Fork failed: %v", err)
	}
	before := s.Stats()
	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newSanitizer(8)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != s.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), s.Config())
	}
	if after := restored.Stats(); after != before {
		t.Fatalf("restored stats = %+v, want %+v", after, before)
	}
	parent, err := restored.List(impl.ProcessSelf)
	if err != nil {
		t.Fatalf("restored parent list failed: %v", err)
	}
	if len(parent) != 1 || parent[0].FD != 3 || !parent[0].Cloexec {
		t.Fatalf("restored parent list = %+v, want descriptor 3", parent)
	}
	child, err := restored.List("worker")
	if err != nil {
		t.Fatalf("restored child list failed: %v", err)
	}
	if len(child) != 1 || child[0].FD != 3 {
		t.Fatalf("restored child list = %+v, want descriptor 3", child)
	}
	mustOpen(t, restored, 5, "after", true)
	if stats := restored.Stats(); stats.Open != 2 {
		t.Fatalf("stats after reopen = %+v, want two parent descriptors", stats)
	}
}

func TestRestoreRejectsMalformedPayload(t *testing.T) {
	s := newSanitizer(4)
	mustOpen(t, s, 3, "keep", true)
	before := s.Stats()
	if err := s.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := s.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("garbage restore error = %v, want ErrBadSnapshot", err)
	}
	if after := s.Stats(); after != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", after, before)
	}
	list, err := s.List(impl.ProcessSelf)
	if err != nil {
		t.Fatalf("List failed: %v", err)
	}
	if len(list) != 1 || list[0].Name != "keep" {
		t.Fatalf("list after bad restore = %+v, want the original descriptor", list)
	}
}

func TestConcurrentOpenSameDescriptor(t *testing.T) {
	s := newSanitizer(8)
	const workers = 32
	var wg sync.WaitGroup
	var mu sync.Mutex
	success := 0
	conflicts := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := s.Open(9, "race", false)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				success++
			case errors.Is(err, impl.ErrFDExists):
				conflicts++
			}
		}()
	}
	wg.Wait()
	if success != 1 || conflicts != workers-1 {
		t.Fatalf("concurrent open success=%d conflicts=%d, want 1/%d", success, conflicts, workers-1)
	}
	if stats := s.Stats(); stats.Open != 1 {
		t.Fatalf("stats after concurrent open = %+v, want one descriptor", stats)
	}
}

func TestConcurrentOpenRespectsBudget(t *testing.T) {
	s := newSanitizer(8)
	const workers = 32
	var wg sync.WaitGroup
	var mu sync.Mutex
	success := 0
	budget := 0
	other := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(fd int) {
			defer wg.Done()
			err := s.Open(fd, "fd", false)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				success++
			case errors.Is(err, impl.ErrFDBudget):
				budget++
			default:
				other++
			}
		}(100 + i)
	}
	wg.Wait()
	if success != 8 || budget != workers-8 || other != 0 {
		t.Fatalf("concurrent open success=%d budget=%d other=%d, want 8/%d/0", success, budget, other, workers-8)
	}
	if stats := s.Stats(); stats.Open != 8 {
		t.Fatalf("stats after concurrent opens = %+v, want eight descriptors", stats)
	}
}

func TestConcurrentMarkAndExecKeepsInvariants(t *testing.T) {
	s := newSanitizer(8)
	for fd := 3; fd <= 5; fd++ {
		mustOpen(t, s, fd, "fd", false)
	}
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = s.Mark(3)
		}()
	}
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = s.Mark(4)
		}()
	}
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = s.Exec(impl.ProcessSelf)
		}()
	}
	wg.Wait()
	stats := s.Stats()
	if stats.CleanedByExec+stats.Open != 3 {
		t.Fatalf("cleaned=%d open=%d, want the three descriptors accounted for", stats.CleanedByExec, stats.Open)
	}
	if stats.Marked != stats.Open {
		t.Fatalf("marked=%d open=%d, want every survivor marked", stats.Marked, stats.Open)
	}
	list, err := s.List(impl.ProcessSelf)
	if err != nil {
		t.Fatalf("List failed: %v", err)
	}
	if len(list) != stats.Open {
		t.Fatalf("list length = %d, want %d", len(list), stats.Open)
	}
	for _, info := range list {
		if !info.Cloexec {
			t.Fatalf("surviving descriptor %d is not marked", info.FD)
		}
	}
	closed, err := s.Exec(impl.ProcessSelf)
	if err != nil {
		t.Fatalf("final Exec failed: %v", err)
	}
	if len(closed) != 0 {
		t.Fatalf("final exec closed = %+v, want none", closed)
	}
}
