package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch60-go-safety-sys-09"
)

func newGuard(policy impl.MountPolicy) *impl.RemountPolicyGuard {
	return impl.NewRemountPolicyGuard(policy)
}

func mustRegister(t *testing.T, g *impl.RemountPolicyGuard, req impl.MountRequest) impl.MountEntry {
	t.Helper()
	entry, err := g.RegisterMount(req)
	if err != nil {
		t.Fatalf("RegisterMount(%+v) failed: %v", req, err)
	}
	return entry
}

func plainMount(target, source string, flags impl.MountFlags) impl.MountRequest {
	return impl.MountRequest{Target: target, Source: source, Flags: flags}
}

func bindMount(target, source string, flags impl.MountFlags) impl.MountRequest {
	return impl.MountRequest{Target: target, Source: source, Flags: flags | impl.MountBind, Bind: true}
}

func TestRegisterMountValidatesTargetSourceAndFlags(t *testing.T) {
	g := newGuard(impl.MountPolicy{MaxMounts: 0})
	if _, err := g.RegisterMount(impl.MountRequest{Target: "", Source: "/dev/sda"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank target error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.RegisterMount(impl.MountRequest{Target: "relative", Source: "/dev/sda"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("relative target error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.RegisterMount(impl.MountRequest{Target: "/mnt/a", Source: ""}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank source error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.RegisterMount(impl.MountRequest{Target: "/mnt/a", Source: "/dev/sda", Flags: impl.MountFlags(1 << 20)}); !errors.Is(err, impl.ErrInvalidFlags) {
		t.Fatalf("unknown flag error = %v, want ErrInvalidFlags", err)
	}
	if _, err := g.RegisterMount(impl.MountRequest{Target: "/mnt/a", Source: "/dev/sda", Bind: true}); !errors.Is(err, impl.ErrInvalidFlags) {
		t.Fatalf("bind without flag error = %v, want ErrInvalidFlags", err)
	}
	if _, err := g.RegisterMount(impl.MountRequest{Target: "/mnt/a", Source: "/dev/sda", Flags: impl.MountBind}); !errors.Is(err, impl.ErrInvalidFlags) {
		t.Fatalf("bind flag without field error = %v, want ErrInvalidFlags", err)
	}
	if _, err := g.RegisterMount(impl.MountRequest{Target: "/mnt/a", Source: "/dev/sda", Flags: impl.MountBind, Bind: true, Recursive: true}); !errors.Is(err, impl.ErrInvalidFlags) {
		t.Fatalf("recursive without flag error = %v, want ErrInvalidFlags", err)
	}
	if _, err := g.RegisterMount(impl.MountRequest{Target: "/mnt/a", Source: "/dev/sda", Flags: impl.MountRecursive, Recursive: true}); !errors.Is(err, impl.ErrInvalidFlags) {
		t.Fatalf("recursive without bind error = %v, want ErrInvalidFlags", err)
	}
	entry := mustRegister(t, g, plainMount("/mnt/a", "/dev/sda", 0))
	if entry.Target != "/mnt/a" || entry.ReadOnly {
		t.Fatalf("entry = %+v, want a read-write mount at /mnt/a", entry)
	}
}

func TestRegisterMountRejectsDuplicateTarget(t *testing.T) {
	g := newGuard(impl.MountPolicy{MaxMounts: 0})
	mustRegister(t, g, plainMount("/mnt/a", "/dev/sda", 0))
	_, err := g.RegisterMount(plainMount("/mnt/a", "/dev/sdb", impl.MountNoExec))
	if !errors.Is(err, impl.ErrMountExists) {
		t.Fatalf("duplicate target error = %v, want ErrMountExists", err)
	}
	if stats := g.Stats(); stats.Mounts != 1 || stats.Rejected != 1 {
		t.Fatalf("stats = %+v, want one mount and one rejection", stats)
	}
}

func TestRegisterMountAppliesReadOnlyPolicyPrefix(t *testing.T) {
	g := newGuard(impl.MountPolicy{MaxMounts: 0, ReadOnlyPrefixes: []string{"/etc"}})
	if _, err := g.RegisterMount(plainMount("/etc/passwd", "/src/passwd", 0)); !errors.Is(err, impl.ErrPolicyViolation) {
		t.Fatalf("missing read-only error = %v, want ErrPolicyViolation", err)
	}
	if _, err := g.RegisterMount(plainMount("/etc", "/src/etc", 0)); !errors.Is(err, impl.ErrPolicyViolation) {
		t.Fatalf("exact prefix error = %v, want ErrPolicyViolation", err)
	}
	if _, err := g.RegisterMount(plainMount("/etc/passwd", "/src/passwd", impl.MountReadOnly)); err != nil {
		t.Fatalf("read-only mount failed: %v", err)
	}
	if _, err := g.RegisterMount(plainMount("/etcetera/x", "/src/x", 0)); err != nil {
		t.Fatalf("string-prefix neighbour rejected: %v", err)
	}
}

func TestRegisterMountAppliesNoExecAndNoSuidPrefixes(t *testing.T) {
	g := newGuard(impl.MountPolicy{MaxMounts: 0, NoExecPrefixes: []string{"/usr"}, NoSuidPrefixes: []string{"/home"}})
	if _, err := g.RegisterMount(plainMount("/usr/bin", "/src/bin", 0)); !errors.Is(err, impl.ErrPolicyViolation) {
		t.Fatalf("missing noexec error = %v, want ErrPolicyViolation", err)
	}
	if _, err := g.RegisterMount(plainMount("/usr/bin", "/src/bin", impl.MountNoExec)); err != nil {
		t.Fatalf("noexec mount failed: %v", err)
	}
	if _, err := g.RegisterMount(plainMount("/home/user", "/src/user", impl.MountNoExec)); !errors.Is(err, impl.ErrPolicyViolation) {
		t.Fatalf("missing nosuid error = %v, want ErrPolicyViolation", err)
	}
	if _, err := g.RegisterMount(plainMount("/home/user", "/src/user", impl.MountNoExec|impl.MountNoSuid)); err != nil {
		t.Fatalf("noexec nosuid mount failed: %v", err)
	}
	if _, err := g.RegisterMount(plainMount("/opt/app", "/src/app", 0)); err != nil {
		t.Fatalf("unrestricted mount failed: %v", err)
	}
}

func TestRegisterMountEnforcesBudget(t *testing.T) {
	g := newGuard(impl.MountPolicy{MaxMounts: 2})
	mustRegister(t, g, plainMount("/a", "/src/a", 0))
	mustRegister(t, g, plainMount("/b", "/src/b", 0))
	if _, err := g.RegisterMount(plainMount("/c", "/src/c", 0)); !errors.Is(err, impl.ErrMountBudget) {
		t.Fatalf("third mount error = %v, want ErrMountBudget", err)
	}
	if stats := g.Stats(); stats.Mounts != 2 || stats.Rejected != 1 {
		t.Fatalf("stats = %+v, want two mounts and one rejection", stats)
	}
	unlimited := newGuard(impl.MountPolicy{MaxMounts: 0})
	for _, target := range []string{"/a", "/b", "/c"} {
		mustRegister(t, unlimited, plainMount(target, "/src", 0))
	}
	if stats := unlimited.Stats(); stats.Mounts != 3 {
		t.Fatalf("unlimited stats = %+v, want three mounts", stats)
	}
}

func TestRegisterBindRequiresSourceAndRestrictions(t *testing.T) {
	g := newGuard(impl.MountPolicy{MaxMounts: 0})
	mustRegister(t, g, plainMount("/srv/data", "/dev/sda", impl.MountNoExec))
	entry := mustRegister(t, g, bindMount("/mnt/bind", "/srv/data", impl.MountNoExec))
	if !entry.Bind || entry.ReadOnly || entry.Source != "/srv/data" {
		t.Fatalf("bind entry = %+v, want a non-read-only bind of /srv/data", entry)
	}
	if _, err := g.RegisterMount(bindMount("/mnt/ghost", "/srv/ghost", 0)); !errors.Is(err, impl.ErrSourceNotFound) {
		t.Fatalf("unknown bind source error = %v, want ErrSourceNotFound", err)
	}

	policy := newGuard(impl.MountPolicy{MaxMounts: 0, ReadOnlyPrefixes: []string{"/ro"}})
	mustRegister(t, policy, plainMount("/srv/plain", "/dev/sdb", 0))
	if _, err := policy.RegisterMount(bindMount("/ro/bind", "/srv/plain", 0)); !errors.Is(err, impl.ErrPolicyViolation) {
		t.Fatalf("bind target under read-only prefix error = %v, want ErrPolicyViolation", err)
	}
}

func TestRemountAddsRestrictionsAndIsIdempotent(t *testing.T) {
	g := newGuard(impl.MountPolicy{MaxMounts: 0})
	mustRegister(t, g, plainMount("/data", "/dev/sda", 0))
	entry, err := g.Remount("/data", impl.MountReadOnly)
	if err != nil {
		t.Fatalf("Remount failed: %v", err)
	}
	if !entry.ReadOnly || entry.Flags != impl.MountReadOnly || entry.Remounts != 1 {
		t.Fatalf("entry after remount = %+v, want read-only with one remount", entry)
	}
	again, err := g.Remount("/data", impl.MountReadOnly)
	if err != nil {
		t.Fatalf("idempotent Remount failed: %v", err)
	}
	if again.Remounts != 1 {
		t.Fatalf("idempotent remount count = %d, want 1", again.Remounts)
	}
	if _, err := g.Remount("/ghost", impl.MountReadOnly); !errors.Is(err, impl.ErrMountNotFound) {
		t.Fatalf("unknown remount error = %v, want ErrMountNotFound", err)
	}
	if stats := g.Stats(); stats.Remounts != 1 || stats.ReadOnly != 1 {
		t.Fatalf("stats = %+v, want one remount and one read-only mount", stats)
	}
}

func TestRemountRejectsWidening(t *testing.T) {
	g := newGuard(impl.MountPolicy{MaxMounts: 0})
	mustRegister(t, g, plainMount("/data", "/dev/sda", impl.MountReadOnly|impl.MountNoExec))
	if _, err := g.Remount("/data", impl.MountReadOnly); !errors.Is(err, impl.ErrWidening) {
		t.Fatalf("drop noexec error = %v, want ErrWidening", err)
	}
	if _, err := g.Remount("/data", impl.MountNoExec); !errors.Is(err, impl.ErrWidening) {
		t.Fatalf("drop read-only error = %v, want ErrWidening", err)
	}
	if _, err := g.Remount("/data", 0); !errors.Is(err, impl.ErrWidening) {
		t.Fatalf("drop all flags error = %v, want ErrWidening", err)
	}
	entry, ok := g.Lookup("/data")
	if !ok || entry.Flags != impl.MountReadOnly|impl.MountNoExec || entry.Remounts != 0 {
		t.Fatalf("entry after rejected remounts = %+v/%v, want unchanged flags", entry, ok)
	}
	if stats := g.Stats(); stats.Rejected != 3 || stats.Remounts != 0 {
		t.Fatalf("stats = %+v, want three rejections and no remount", stats)
	}
}

func TestRemountRejectsShapeFlags(t *testing.T) {
	g := newGuard(impl.MountPolicy{MaxMounts: 0})
	mustRegister(t, g, plainMount("/data", "/dev/sda", 0))
	if _, err := g.Remount("/data", impl.MountReadOnly|impl.MountBind); !errors.Is(err, impl.ErrInvalidFlags) {
		t.Fatalf("bind flag in remount error = %v, want ErrInvalidFlags", err)
	}
	if _, err := g.Remount("/data", impl.MountNoExec|impl.MountRecursive); !errors.Is(err, impl.ErrInvalidFlags) {
		t.Fatalf("recursive flag in remount error = %v, want ErrInvalidFlags", err)
	}
	entry, ok := g.Lookup("/data")
	if !ok || entry.Flags != 0 || entry.Remounts != 0 {
		t.Fatalf("entry after rejected shape remounts = %+v/%v, want unchanged", entry, ok)
	}
}

func TestRemountPreservesExistingRestrictions(t *testing.T) {
	g := newGuard(impl.MountPolicy{MaxMounts: 0})
	mustRegister(t, g, plainMount("/data", "/dev/sda", 0))
	if _, err := g.Remount("/data", impl.MountReadOnly); err != nil {
		t.Fatalf("first remount failed: %v", err)
	}
	entry, err := g.Remount("/data", impl.MountReadOnly|impl.MountNoExec|impl.MountNoSuid)
	if err != nil {
		t.Fatalf("second remount failed: %v", err)
	}
	want := impl.MountReadOnly | impl.MountNoExec | impl.MountNoSuid
	if entry.Flags != want || !entry.ReadOnly || entry.Remounts != 2 {
		t.Fatalf("entry after narrowing = %+v, want %v with two remounts", entry, want)
	}
}

func TestLookupReturnsCopyAndListIsSorted(t *testing.T) {
	g := newGuard(impl.MountPolicy{MaxMounts: 0})
	mustRegister(t, g, plainMount("/z", "/dev/sdz", impl.MountReadOnly))
	mustRegister(t, g, plainMount("/a", "/dev/sda", impl.MountNoExec))
	list := g.List()
	if len(list) != 2 || list[0].Target != "/a" || list[1].Target != "/z" {
		t.Fatalf("list = %+v, want /a then /z", list)
	}
	entry, ok := g.Lookup("/z")
	if !ok {
		t.Fatal("Lookup missed /z")
	}
	entry.Flags = 0
	entry.Target = "/hacked"
	entry.Remounts = 99
	again, ok := g.Lookup("/z")
	if !ok || again.Target != "/z" || again.Flags != impl.MountReadOnly || again.Remounts != 0 {
		t.Fatalf("lookup after mutation = %+v/%v, want the original entry", again, ok)
	}
}

func TestUnmountRemovesEntryAndRejectsUnknown(t *testing.T) {
	g := newGuard(impl.MountPolicy{MaxMounts: 0})
	mustRegister(t, g, plainMount("/data", "/dev/sda", impl.MountReadOnly))
	if err := g.Unmount("/ghost"); !errors.Is(err, impl.ErrMountNotFound) {
		t.Fatalf("unknown unmount error = %v, want ErrMountNotFound", err)
	}
	if err := g.Unmount("/data"); err != nil {
		t.Fatalf("Unmount failed: %v", err)
	}
	if _, ok := g.Lookup("/data"); ok {
		t.Fatal("Lookup still reports the unmounted entry")
	}
	if stats := g.Stats(); stats.Mounts != 0 || stats.ReadOnly != 0 || stats.Rejected != 1 {
		t.Fatalf("stats after unmount = %+v, want no mounts and one rejection", stats)
	}
}

func TestConcurrentRegisterDistinctTargets(t *testing.T) {
	g := newGuard(impl.MountPolicy{MaxMounts: 0})
	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := g.RegisterMount(plainMount("/mnt/"+string(rune('a'+i)), "/src", 0))
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent register error = %v, want nil", err)
		}
	}
	if stats := g.Stats(); stats.Mounts != workers {
		t.Fatalf("stats after concurrent register = %+v, want %d mounts", stats, workers)
	}
	if list := g.List(); len(list) != workers {
		t.Fatalf("list length = %d, want %d", len(list), workers)
	}
}

func TestSnapshotRestorePreservesMountsAndFlags(t *testing.T) {
	policy := impl.MountPolicy{MaxMounts: 10, ReadOnlyPrefixes: []string{"/ro"}, NoExecPrefixes: []string{"/usr"}}
	g := newGuard(policy)
	mustRegister(t, g, plainMount("/ro/a", "/src/a", impl.MountReadOnly))
	mustRegister(t, g, plainMount("/usr/b", "/src/b", impl.MountNoExec))
	mustRegister(t, g, plainMount("/data", "/src/data", 0))
	if _, err := g.Remount("/data", impl.MountReadOnly); err != nil {
		t.Fatalf("Remount failed: %v", err)
	}
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newGuard(policy)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Stats() != g.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), g.Stats())
	}
	entry, ok := restored.Lookup("/data")
	if !ok || !entry.ReadOnly || entry.Remounts != 1 {
		t.Fatalf("restored /data = %+v/%v, want read-only with one remount", entry, ok)
	}
	if list := restored.List(); len(list) != 3 || list[0].Target != "/data" || list[2].Target != "/usr/b" {
		t.Fatalf("restored list = %+v, want sorted mounts", list)
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	g := newGuard(impl.MountPolicy{MaxMounts: 0})
	mustRegister(t, g, plainMount("/data", "/dev/sda", impl.MountReadOnly))
	before := g.Stats()
	if err := g.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if after := g.Stats(); after != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", after, before)
	}
	entry, ok := g.Lookup("/data")
	if !ok || entry.Flags != impl.MountReadOnly {
		t.Fatalf("entry after bad restore = %+v/%v, want unchanged", entry, ok)
	}
}
