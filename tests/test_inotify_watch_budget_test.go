package task

import (
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch60-go-safety-sys-07"
)

func newBudget(max int) *impl.InotifyWatchBudget {
	return impl.NewInotifyWatchBudget(impl.WatchConfig{MaxWatches: max})
}

func mustAdd(t *testing.T, b *impl.InotifyWatchBudget, path, flags string) int {
	t.Helper()
	descriptor, err := b.Add(path, flags)
	if err != nil {
		t.Fatalf("Add(%q, %q) failed: %v", path, flags, err)
	}
	return descriptor
}

func TestConfigAndFirstDescriptor(t *testing.T) {
	b := newBudget(3)
	if b.Config().MaxWatches != 3 {
		t.Fatalf("config = %+v, want MaxWatches 3", b.Config())
	}
	stats := b.Stats()
	if stats.Watches != 0 || stats.MaxWatches != 3 || stats.NextDescriptor != 1 || stats.Dispatched != 0 {
		t.Fatalf("initial stats = %+v, want empty table with next descriptor 1", stats)
	}
	if descriptor := mustAdd(t, b, "/a", "create"); descriptor != 1 {
		t.Fatalf("first descriptor = %d, want 1", descriptor)
	}
	if stats := b.Stats(); stats.Watches != 1 || stats.NextDescriptor != 2 {
		t.Fatalf("stats after add = %+v, want one watch and next descriptor 2", stats)
	}
}

func TestAddValidatesPathAndFlags(t *testing.T) {
	b := newBudget(10)
	badPaths := []string{"", "rel", "/a/", "/a/../b", "/a//b"}
	for _, path := range badPaths {
		if _, err := b.Add(path, "create"); !errors.Is(err, impl.ErrInvalidRequest) {
			t.Fatalf("Add(%q) error = %v, want ErrInvalidRequest", path, err)
		}
	}
	badFlags := []string{"", "bogus", "create,,modify", "create,", "modify;create"}
	for _, flags := range badFlags {
		if _, err := b.Add("/a", flags); !errors.Is(err, impl.ErrInvalidRequest) {
			t.Fatalf("Add(/a, %q) error = %v, want ErrInvalidRequest", flags, err)
		}
	}
	if stats := b.Stats(); stats.Watches != 0 {
		t.Fatalf("watches after rejected adds = %d, want 0", stats.Watches)
	}
}

func TestAddAssignsIncreasingDescriptors(t *testing.T) {
	b := newBudget(10)
	if got := mustAdd(t, b, "/a", "create"); got != 1 {
		t.Fatalf("descriptor = %d, want 1", got)
	}
	if got := mustAdd(t, b, "/b", "delete"); got != 2 {
		t.Fatalf("descriptor = %d, want 2", got)
	}
	if got := mustAdd(t, b, "/c", "modify"); got != 3 {
		t.Fatalf("descriptor = %d, want 3", got)
	}
	stats := b.Stats()
	if stats.Watches != 3 || stats.NextDescriptor != 4 {
		t.Fatalf("stats = %+v, want three watches and next descriptor 4", stats)
	}
}

func TestWatchBudget(t *testing.T) {
	b := newBudget(2)
	mustAdd(t, b, "/a", "create")
	mustAdd(t, b, "/b", "delete")
	if _, err := b.Add("/c", "modify"); !errors.Is(err, impl.ErrWatchBudget) {
		t.Fatalf("over budget error = %v, want ErrWatchBudget", err)
	}
	stats := b.Stats()
	if stats.Watches != 2 || stats.NextDescriptor != 3 {
		t.Fatalf("stats at budget = %+v, want two watches and next descriptor 3", stats)
	}
	if _, ok := b.Get("/c"); ok {
		t.Fatal("rejected watch was registered")
	}
}

func TestFlagsAreNormalized(t *testing.T) {
	b := newBudget(10)
	if got := mustAdd(t, b, "/a", "modify, create ,modify"); got != 1 {
		t.Fatalf("descriptor = %d, want 1", got)
	}
	watch, ok := b.Get("/a")
	if !ok || watch.Flags != "create,modify" {
		t.Fatalf("watch = %+v/%v, want normalized flags create,modify", watch, ok)
	}
	if err := b.Update("/a", "move, attrib"); err != nil {
		t.Fatalf("Update failed: %v", err)
	}
	watch, ok = b.Get("/a")
	if !ok || watch.Flags != "attrib,move" || watch.Descriptor != 1 {
		t.Fatalf("updated watch = %+v/%v, want flags attrib,move and descriptor 1", watch, ok)
	}
}

func TestGetAndList(t *testing.T) {
	b := newBudget(10)
	mustAdd(t, b, "/c", "create")
	mustAdd(t, b, "/a", "modify")
	mustAdd(t, b, "/b", "delete")
	list := b.List()
	if len(list) != 3 || list[0].Path != "/a" || list[1].Path != "/b" || list[2].Path != "/c" {
		t.Fatalf("list = %+v, want paths /a, /b, /c", list)
	}
	list[0].Flags = "mutated"
	again := b.List()
	if again[0].Flags != "modify" {
		t.Fatalf("list copy mutated internal watch to %q", again[0].Flags)
	}
	if _, ok := b.Get("/ghost"); ok {
		t.Fatal("Get reported an unknown watch")
	}
}

func TestUpdateRules(t *testing.T) {
	b := newBudget(10)
	if err := b.Update("/ghost", "create"); !errors.Is(err, impl.ErrWatchNotFound) {
		t.Fatalf("unknown update error = %v, want ErrWatchNotFound", err)
	}
	mustAdd(t, b, "/a", "create")
	if err := b.Update("/a", "bogus"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("invalid update error = %v, want ErrInvalidRequest", err)
	}
	watch, ok := b.Get("/a")
	if !ok || watch.Flags != "create" {
		t.Fatalf("watch after rejected update = %+v/%v, want flags create", watch, ok)
	}
	if err := b.Update("/a", "create"); err != nil {
		t.Fatalf("idempotent update failed: %v", err)
	}
	if watch, _ := b.Get("/a"); watch.Descriptor != 1 {
		t.Fatalf("descriptor after update = %d, want 1", watch.Descriptor)
	}
}

func TestRemoveRules(t *testing.T) {
	b := newBudget(10)
	if err := b.Remove("/ghost"); !errors.Is(err, impl.ErrWatchNotFound) {
		t.Fatalf("unknown remove error = %v, want ErrWatchNotFound", err)
	}
	mustAdd(t, b, "/a", "create")
	mustAdd(t, b, "/b", "delete")
	if err := b.Remove("/a"); err != nil {
		t.Fatalf("Remove(/a) failed: %v", err)
	}
	if _, ok := b.Get("/a"); ok {
		t.Fatal("removed watch is still present")
	}
	if err := b.Remove("/a"); !errors.Is(err, impl.ErrWatchNotFound) {
		t.Fatalf("second remove error = %v, want ErrWatchNotFound", err)
	}
	if list := b.List(); len(list) != 1 || list[0].Path != "/b" {
		t.Fatalf("list after remove = %+v, want only /b", list)
	}
	if stats := b.Stats(); stats.Watches != 1 {
		t.Fatalf("watches after remove = %d, want 1", stats.Watches)
	}
}

func TestDispatchExactPathAndFlag(t *testing.T) {
	b := newBudget(10)
	etc := mustAdd(t, b, "/etc", "create,modify")
	other := mustAdd(t, b, "/var", "create")
	matches, err := b.Dispatch("/etc", "create")
	if err != nil {
		t.Fatalf("Dispatch failed: %v", err)
	}
	if !reflect.DeepEqual(matches, []int{etc}) {
		t.Fatalf("dispatch = %+v, want [%d]", matches, etc)
	}
	matches, err = b.Dispatch("/etc", "delete")
	if err != nil {
		t.Fatalf("Dispatch failed: %v", err)
	}
	if len(matches) != 0 {
		t.Fatalf("dispatch for missing flag = %+v, want none", matches)
	}
	matches, err = b.Dispatch("/var", "create")
	if err != nil {
		t.Fatalf("Dispatch failed: %v", err)
	}
	if !reflect.DeepEqual(matches, []int{other}) {
		t.Fatalf("dispatch = %+v, want [%d]", matches, other)
	}
	if stats := b.Stats(); stats.Dispatched != 2 {
		t.Fatalf("dispatched = %d, want 2", stats.Dispatched)
	}
}

func TestDispatchPrefixAndRoot(t *testing.T) {
	b := newBudget(10)
	etc := mustAdd(t, b, "/etc", "create")
	passwd := mustAdd(t, b, "/etc/passwd", "create")
	root := mustAdd(t, b, "/", "modify")
	matches, err := b.Dispatch("/etc/passwd", "create")
	if err != nil {
		t.Fatalf("Dispatch failed: %v", err)
	}
	if !reflect.DeepEqual(matches, []int{etc, passwd}) {
		t.Fatalf("prefix dispatch = %+v, want [%d %d]", matches, etc, passwd)
	}
	matches, err = b.Dispatch("/etcx", "create")
	if err != nil {
		t.Fatalf("Dispatch failed: %v", err)
	}
	if len(matches) != 0 {
		t.Fatalf("sibling prefix dispatch = %+v, want none", matches)
	}
	matches, err = b.Dispatch("/var/log", "modify")
	if err != nil {
		t.Fatalf("Dispatch failed: %v", err)
	}
	if !reflect.DeepEqual(matches, []int{root}) {
		t.Fatalf("root dispatch = %+v, want [%d]", matches, root)
	}
	matches, err = b.Dispatch("/etc", "create")
	if err != nil {
		t.Fatalf("Dispatch failed: %v", err)
	}
	if !reflect.DeepEqual(matches, []int{etc}) {
		t.Fatalf("exact dispatch = %+v, want [%d]", matches, etc)
	}
}

func TestDispatchValidatesInput(t *testing.T) {
	b := newBudget(10)
	cases := []struct {
		path string
		flag string
	}{
		{"", "create"},
		{"rel", "create"},
		{"/a/", "create"},
		{"/a", ""},
		{"/a", "bogus"},
	}
	for _, tc := range cases {
		if _, err := b.Dispatch(tc.path, tc.flag); !errors.Is(err, impl.ErrInvalidRequest) {
			t.Fatalf("Dispatch(%q, %q) error = %v, want ErrInvalidRequest", tc.path, tc.flag, err)
		}
	}
}

func TestStatsCounts(t *testing.T) {
	b := newBudget(5)
	first := mustAdd(t, b, "/a", "create")
	mustAdd(t, b, "/b", "delete")
	matches, err := b.Dispatch("/a", "create")
	if err != nil {
		t.Fatalf("Dispatch failed: %v", err)
	}
	if !reflect.DeepEqual(matches, []int{first}) {
		t.Fatalf("dispatch = %+v, want [%d]", matches, first)
	}
	if err := b.Update("/b", "modify"); err != nil {
		t.Fatalf("Update failed: %v", err)
	}
	if err := b.Remove("/b"); err != nil {
		t.Fatalf("Remove failed: %v", err)
	}
	stats := b.Stats()
	if stats.Watches != 1 || stats.MaxWatches != 5 || stats.NextDescriptor != 3 || stats.Dispatched != 1 {
		t.Fatalf("stats = %+v, want one watch, next 3 and one dispatch", stats)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	b := newBudget(10)
	mustAdd(t, b, "/a", "create")
	mustAdd(t, b, "/b", "delete")
	mustAdd(t, b, "/c", "modify")
	if err := b.Remove("/b"); err != nil {
		t.Fatalf("Remove failed: %v", err)
	}
	if _, err := b.Dispatch("/a", "create"); err != nil {
		t.Fatalf("Dispatch failed: %v", err)
	}
	before := b.Stats()
	data, err := b.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newBudget(10)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got, want := restored.List(), b.List(); !reflect.DeepEqual(got, want) {
		t.Fatalf("restored list = %+v, want %+v", got, want)
	}
	if after := restored.Stats(); after != before {
		t.Fatalf("restored stats = %+v, want %+v", after, before)
	}
	if _, ok := restored.Get("/b"); ok {
		t.Fatal("restored table revived the removed watch")
	}
	descriptor, err := restored.Add("/d", "attrib")
	if err != nil {
		t.Fatalf("Add after restore failed: %v", err)
	}
	if descriptor != 4 {
		t.Fatalf("descriptor after restore = %d, want 4", descriptor)
	}
	if stats := restored.Stats(); stats.Watches != 3 || stats.NextDescriptor != 5 {
		t.Fatalf("stats after restore add = %+v, want three watches and next descriptor 5", stats)
	}
}

func TestRestoreRejectsMalformedPayload(t *testing.T) {
	b := newBudget(10)
	mustAdd(t, b, "/a", "create")
	before := b.Stats()
	if err := b.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := b.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("garbage restore error = %v, want ErrBadSnapshot", err)
	}
	if after := b.Stats(); after != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", after, before)
	}
	if list := b.List(); len(list) != 1 || list[0].Path != "/a" {
		t.Fatalf("list after bad restore = %+v, want only /a", list)
	}
}

func TestConcurrentAddDistinctPaths(t *testing.T) {
	b := newBudget(64)
	const workers = 32
	var wg sync.WaitGroup
	descriptors := make(chan int, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			descriptor, err := b.Add(fmt.Sprintf("/w%d", n), "create")
			if err != nil {
				errs <- err
				return
			}
			descriptors <- descriptor
		}(i)
	}
	wg.Wait()
	close(descriptors)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent add error = %v", err)
	}
	seen := map[int]bool{}
	for descriptor := range descriptors {
		if seen[descriptor] {
			t.Fatalf("duplicate descriptor %d", descriptor)
		}
		seen[descriptor] = true
	}
	for descriptor := 1; descriptor <= workers; descriptor++ {
		if !seen[descriptor] {
			t.Fatalf("descriptor %d missing from %v", descriptor, seen)
		}
	}
	if stats := b.Stats(); stats.Watches != workers || stats.NextDescriptor != workers+1 {
		t.Fatalf("stats = %+v, want %d watches and next descriptor %d", stats, workers, workers+1)
	}
	if list := b.List(); len(list) != workers {
		t.Fatalf("list length = %d, want %d", len(list), workers)
	}
}
