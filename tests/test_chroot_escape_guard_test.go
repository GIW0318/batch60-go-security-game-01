package task

import (
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch60-go-safety-sys-04"
)

func newGuard(t *testing.T, root string, maxHops int) *impl.ChrootEscapeGuard {
	t.Helper()
	g, err := impl.NewChrootEscapeGuard(impl.ChrootConfig{Root: root, MaxSymlinkHops: maxHops})
	if err != nil {
		t.Fatalf("NewChrootEscapeGuard(%q, %d) failed: %v", root, maxHops, err)
	}
	if g == nil {
		t.Fatalf("NewChrootEscapeGuard(%q, %d) returned nil", root, maxHops)
	}
	return g
}

func mustDir(t *testing.T, g *impl.ChrootEscapeGuard, path string) {
	t.Helper()
	if err := g.AddDir(path); err != nil {
		t.Fatalf("AddDir(%q) failed: %v", path, err)
	}
}

func mustFile(t *testing.T, g *impl.ChrootEscapeGuard, path string) {
	t.Helper()
	if err := g.AddFile(path); err != nil {
		t.Fatalf("AddFile(%q) failed: %v", path, err)
	}
}

func mustLink(t *testing.T, g *impl.ChrootEscapeGuard, path, target string) {
	t.Helper()
	if err := g.AddSymlink(path, target); err != nil {
		t.Fatalf("AddSymlink(%q, %q) failed: %v", path, target, err)
	}
}

func TestNewGuardValidatesRoot(t *testing.T) {
	if _, err := impl.NewChrootEscapeGuard(impl.ChrootConfig{Root: "   "}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank root error = %v, want ErrInvalidRequest", err)
	}
	if _, err := impl.NewChrootEscapeGuard(impl.ChrootConfig{Root: "srv/jail"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("relative root error = %v, want ErrInvalidRequest", err)
	}
	g := newGuard(t, "/srv/jail", 0)
	cfg := g.Config()
	if cfg.Root != "/srv/jail" || cfg.MaxSymlinkHops != impl.DefaultSymlinkHops {
		t.Fatalf("config = %+v, want root /srv/jail and default hop budget", cfg)
	}
	other := newGuard(t, "/", 5)
	if other.Config().MaxSymlinkHops != 5 {
		t.Fatalf("hop budget = %d, want 5", other.Config().MaxSymlinkHops)
	}
}

func TestAddDirRequiresExistingParent(t *testing.T) {
	g := newGuard(t, "/jail", 0)
	mustDir(t, g, "/a")
	mustDir(t, g, "/a/b")
	if err := g.AddDir("/a/b"); !errors.Is(err, impl.ErrPathExists) {
		t.Fatalf("duplicate dir error = %v, want ErrPathExists", err)
	}
	if err := g.AddDir("/missing/x"); !errors.Is(err, impl.ErrPathNotFound) {
		t.Fatalf("missing parent error = %v, want ErrPathNotFound", err)
	}
	if err := g.AddDir("a"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("relative dir error = %v, want ErrInvalidRequest", err)
	}
	if err := g.AddDir("/a/../c"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("parent traversal error = %v, want ErrInvalidRequest", err)
	}
	if err := g.AddDir("/"); !errors.Is(err, impl.ErrPathExists) {
		t.Fatalf("root add error = %v, want ErrPathExists", err)
	}
	if stats := g.Stats(); stats.Dirs != 3 {
		t.Fatalf("dirs = %d, want root, a and a/b", stats.Dirs)
	}
}

func TestAddFileRules(t *testing.T) {
	g := newGuard(t, "/jail", 0)
	mustDir(t, g, "/d")
	mustFile(t, g, "/d/f")
	if err := g.AddFile("/d/f"); !errors.Is(err, impl.ErrPathExists) {
		t.Fatalf("duplicate file error = %v, want ErrPathExists", err)
	}
	if err := g.AddFile("/nope/f"); !errors.Is(err, impl.ErrPathNotFound) {
		t.Fatalf("missing parent error = %v, want ErrPathNotFound", err)
	}
	if err := g.AddFile(""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank file error = %v, want ErrInvalidRequest", err)
	}
	if err := g.AddFile("/d/f/child"); !errors.Is(err, impl.ErrNotDir) {
		t.Fatalf("file parent error = %v, want ErrNotDir", err)
	}
}

func TestAddSymlinkRules(t *testing.T) {
	g := newGuard(t, "/jail", 0)
	mustDir(t, g, "/d")
	mustLink(t, g, "/d/link", "../etc")
	if err := g.AddSymlink("/d/link", "../other"); !errors.Is(err, impl.ErrPathExists) {
		t.Fatalf("duplicate link error = %v, want ErrPathExists", err)
	}
	if err := g.AddSymlink("/d/blank", "   "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank target error = %v, want ErrInvalidRequest", err)
	}
	if err := g.AddSymlink("/nope/link", "target"); !errors.Is(err, impl.ErrPathNotFound) {
		t.Fatalf("missing parent error = %v, want ErrPathNotFound", err)
	}
	if err := g.AddSymlink("d/link", "target"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("relative link error = %v, want ErrInvalidRequest", err)
	}
	mustFile(t, g, "/d/f")
	if err := g.AddSymlink("/d/f/link", "target"); !errors.Is(err, impl.ErrNotDir) {
		t.Fatalf("file parent error = %v, want ErrNotDir", err)
	}
}

func TestResolveSimpleAndDotSegments(t *testing.T) {
	g := newGuard(t, "/jail", 0)
	mustDir(t, g, "/a")
	mustDir(t, g, "/a/b")
	mustFile(t, g, "/a/b/file.txt")
	cases := []struct {
		input string
		want  string
	}{
		{"/", "/"},
		{"a/b/file.txt", "/a/b/file.txt"},
		{"/a/./b//file.txt", "/a/b/file.txt"},
		{"/a/b/../b/file.txt", "/a/b/file.txt"},
	}
	for _, tc := range cases {
		got, err := g.Resolve(tc.input)
		if err != nil {
			t.Fatalf("Resolve(%q) failed: %v", tc.input, err)
		}
		if got != tc.want {
			t.Fatalf("Resolve(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
	if _, err := g.Resolve(""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank resolve error = %v, want ErrInvalidRequest", err)
	}
	stats := g.Stats()
	if stats.Resolves != 4 || stats.Rejects != 1 {
		t.Fatalf("stats = %+v, want four resolves and one reject", stats)
	}
}

func TestResolveThroughDirSymlink(t *testing.T) {
	g := newGuard(t, "/jail", 0)
	mustDir(t, g, "/etc")
	mustFile(t, g, "/etc/passwd")
	mustLink(t, g, "/link", "/etc")
	got, err := g.Resolve("/link/passwd")
	if err != nil {
		t.Fatalf("Resolve through absolute link failed: %v", err)
	}
	if got != "/etc/passwd" {
		t.Fatalf("resolved path = %q, want /etc/passwd", got)
	}
	dir, err := g.Resolve("/link")
	if err != nil {
		t.Fatalf("Resolve link itself failed: %v", err)
	}
	if dir != "/etc" {
		t.Fatalf("resolved link = %q, want /etc", dir)
	}
}

func TestResolveRelativeSymlink(t *testing.T) {
	g := newGuard(t, "/jail", 0)
	mustDir(t, g, "/srv")
	mustDir(t, g, "/srv/conf")
	mustFile(t, g, "/srv/conf/app.conf")
	mustLink(t, g, "/srv/current", "conf")
	mustLink(t, g, "/srv/conf/up", "../current")
	first, err := g.Resolve("/srv/current/app.conf")
	if err != nil {
		t.Fatalf("Resolve current link failed: %v", err)
	}
	if first != "/srv/conf/app.conf" {
		t.Fatalf("current link resolved to %q, want /srv/conf/app.conf", first)
	}
	second, err := g.Resolve("/srv/conf/up/app.conf")
	if err != nil {
		t.Fatalf("Resolve relative link failed: %v", err)
	}
	if second != "/srv/conf/app.conf" {
		t.Fatalf("relative link resolved to %q, want /srv/conf/app.conf", second)
	}
}

func TestResolveMissingAndFileTraversal(t *testing.T) {
	g := newGuard(t, "/jail", 0)
	mustFile(t, g, "/f")
	if _, err := g.Resolve("/ghost"); !errors.Is(err, impl.ErrPathNotFound) {
		t.Fatalf("missing path error = %v, want ErrPathNotFound", err)
	}
	if _, err := g.Resolve("/f/child"); !errors.Is(err, impl.ErrPathNotFound) {
		t.Fatalf("file traversal error = %v, want ErrPathNotFound", err)
	}
	if stats := g.Stats(); stats.Rejects != 2 || stats.Resolves != 0 {
		t.Fatalf("stats = %+v, want two rejects and no resolve", stats)
	}
}

func TestResolveSymlinkHopBudget(t *testing.T) {
	g := newGuard(t, "/jail", 4)
	mustDir(t, g, "/dir")
	mustLink(t, g, "/dir/a", "b")
	mustLink(t, g, "/dir/b", "a")
	if _, err := g.Resolve("/dir/a"); !errors.Is(err, impl.ErrSymlinkLoop) {
		t.Fatalf("loop resolve error = %v, want ErrSymlinkLoop", err)
	}
	if stats := g.Stats(); stats.Rejects != 1 {
		t.Fatalf("rejects = %d, want 1", stats.Rejects)
	}
}

func TestRemoveRules(t *testing.T) {
	g := newGuard(t, "/jail", 0)
	mustDir(t, g, "/d")
	mustFile(t, g, "/d/f")
	mustLink(t, g, "/d/l", "f")
	if err := g.Remove("/d"); !errors.Is(err, impl.ErrDirNotEmpty) {
		t.Fatalf("non-empty remove error = %v, want ErrDirNotEmpty", err)
	}
	if err := g.Remove("/d/f"); err != nil {
		t.Fatalf("Remove(/d/f) failed: %v", err)
	}
	if err := g.Remove("/d/f"); !errors.Is(err, impl.ErrPathNotFound) {
		t.Fatalf("second remove error = %v, want ErrPathNotFound", err)
	}
	if err := g.Remove("/"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("root remove error = %v, want ErrInvalidRequest", err)
	}
	if err := g.Remove("/d/l"); err != nil {
		t.Fatalf("Remove(/d/l) failed: %v", err)
	}
	if err := g.Remove("/d"); err != nil {
		t.Fatalf("Remove(/d) failed: %v", err)
	}
	if _, err := g.Resolve("/d"); !errors.Is(err, impl.ErrPathNotFound) {
		t.Fatalf("resolve removed dir error = %v, want ErrPathNotFound", err)
	}
}

func TestListAndStats(t *testing.T) {
	g := newGuard(t, "/jail", 0)
	mustDir(t, g, "/etc")
	mustDir(t, g, "/etc/conf")
	mustFile(t, g, "/etc/passwd")
	mustFile(t, g, "/etc/conf/app.conf")
	mustLink(t, g, "/etc/link", "conf")
	if _, err := g.Resolve("/etc/link/app.conf"); err != nil {
		t.Fatalf("resolve through link failed: %v", err)
	}
	if _, err := g.Resolve("/ghost"); !errors.Is(err, impl.ErrPathNotFound) {
		t.Fatalf("missing resolve error = %v, want ErrPathNotFound", err)
	}
	want := []string{"/", "/etc", "/etc/conf", "/etc/conf/app.conf", "/etc/link", "/etc/passwd"}
	if got := g.List(); !reflect.DeepEqual(got, want) {
		t.Fatalf("List = %v, want %v", got, want)
	}
	stats := g.Stats()
	if stats.Dirs != 3 || stats.Files != 2 || stats.Symlinks != 1 || stats.Resolves != 1 || stats.Rejects != 1 {
		t.Fatalf("stats = %+v, want 3 dirs, 2 files, 1 symlink, 1 resolve, 1 reject", stats)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	g := newGuard(t, "/jail", 6)
	mustDir(t, g, "/etc")
	mustFile(t, g, "/etc/passwd")
	mustLink(t, g, "/link", "/etc")
	if _, err := g.Resolve("/link/passwd"); err != nil {
		t.Fatalf("resolve before snapshot failed: %v", err)
	}
	if _, err := g.Resolve("/ghost"); !errors.Is(err, impl.ErrPathNotFound) {
		t.Fatalf("missing resolve error = %v, want ErrPathNotFound", err)
	}
	before := g.Stats()
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newGuard(t, "/jail", 6)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got, want := restored.List(), g.List(); !reflect.DeepEqual(got, want) {
		t.Fatalf("restored List = %v, want %v", got, want)
	}
	if after := restored.Stats(); after != before {
		t.Fatalf("restored stats = %+v, want %+v", after, before)
	}
	got, err := restored.Resolve("/link/passwd")
	if err != nil {
		t.Fatalf("resolve after restore failed: %v", err)
	}
	if got != "/etc/passwd" {
		t.Fatalf("resolve after restore = %q, want /etc/passwd", got)
	}
}

func TestRestoreRejectsMalformedPayload(t *testing.T) {
	g := newGuard(t, "/jail", 0)
	mustDir(t, g, "/a")
	before := g.Stats()
	if err := g.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("garbage restore error = %v, want ErrBadSnapshot", err)
	}
	if after := g.Stats(); after != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", after, before)
	}
	if _, err := g.Resolve("/a"); err != nil {
		t.Fatalf("resolve after bad restore failed: %v", err)
	}
}

func TestConcurrentResolveIsStable(t *testing.T) {
	g := newGuard(t, "/jail", 0)
	mustDir(t, g, "/a")
	mustDir(t, g, "/a/b")
	mustFile(t, g, "/a/b/c")
	const workers = 32
	var wg sync.WaitGroup
	results := make(chan string, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := g.Resolve("/a/b/c")
			if err != nil {
				errs <- err
				return
			}
			results <- got
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent resolve error = %v", err)
	}
	for got := range results {
		if got != "/a/b/c" {
			t.Fatalf("concurrent resolve = %q, want /a/b/c", got)
		}
	}
	if stats := g.Stats(); stats.Resolves != workers {
		t.Fatalf("resolves = %d, want %d", stats.Resolves, workers)
	}
}

func TestConcurrentAddDistinctDirs(t *testing.T) {
	g := newGuard(t, "/jail", 0)
	const workers = 24
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			if err := g.AddDir(fmt.Sprintf("/d%d", n)); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent AddDir error = %v", err)
	}
	if stats := g.Stats(); stats.Dirs != workers+1 {
		t.Fatalf("dirs = %d, want root plus %d children", stats.Dirs, workers)
	}
	if list := g.List(); len(list) != workers+1 {
		t.Fatalf("list length = %d, want %d", len(list), workers+1)
	}
}
