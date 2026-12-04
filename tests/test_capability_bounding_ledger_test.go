package task

import (
	"errors"
	"strings"
	"sync"
	"testing"

	impl "gsb/batch60-go-safety-sys-02"
)

func newCapabilityLedger(maxProcesses int) *impl.CapabilityBoundingLedger {
	return impl.NewCapabilityBoundingLedger(impl.CapabilityConfig{MaxProcesses: maxProcesses})
}

func mustKnown(t *testing.T, l *impl.CapabilityBoundingLedger, names ...string) {
	t.Helper()
	if err := l.SetKnown(names); err != nil {
		t.Fatalf("SetKnown(%v) failed: %v", names, err)
	}
}

func mustCapProcess(t *testing.T, l *impl.CapabilityBoundingLedger, processID, image string, environment, initial []string) {
	t.Helper()
	if err := l.CreateProcess(processID, image, environment, initial); err != nil {
		t.Fatalf("CreateProcess(%q) failed: %v", processID, err)
	}
}

func TestSetKnownNormalizesAndLocks(t *testing.T) {
	l := newCapabilityLedger(4)
	if err := l.SetKnown(nil); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("nil known error = %v, want ErrInvalidRequest", err)
	}
	if err := l.SetKnown([]string{" "}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank known error = %v, want ErrInvalidRequest", err)
	}
	mustKnown(t, l, "Cap_Sys_Admin", "cap_net_bind", "CAP_SYS_ADMIN")
	if got := strings.Join(l.Known(), ","); got != "cap_net_bind,cap_sys_admin" {
		t.Fatalf("Known = %q, want cap_net_bind,cap_sys_admin", got)
	}
	if err := l.SetKnown([]string{"cap_other"}); !errors.Is(err, impl.ErrKnownLocked) {
		t.Fatalf("second SetKnown error = %v, want ErrKnownLocked", err)
	}
}

func TestCreateProcessValidatesAndBudgets(t *testing.T) {
	l := newCapabilityLedger(1)
	mustKnown(t, l, "cap_a", "cap_b")
	if err := l.CreateProcess("", "init", []string{"cap_a"}, nil); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank process error = %v, want ErrInvalidRequest", err)
	}
	if err := l.CreateProcess("p1", " ", []string{"cap_a"}, nil); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank image error = %v, want ErrInvalidRequest", err)
	}
	if err := l.CreateProcess("p1", "init", []string{"cap_ghost"}, nil); !errors.Is(err, impl.ErrUnknownCapability) {
		t.Fatalf("unknown environment error = %v, want ErrUnknownCapability", err)
	}
	if err := l.CreateProcess("p1", "init", []string{"cap_a"}, []string{"cap_ghost"}); !errors.Is(err, impl.ErrUnknownCapability) {
		t.Fatalf("unknown bounding error = %v, want ErrUnknownCapability", err)
	}
	mustCapProcess(t, l, "p1", "init", []string{"cap_a"}, nil)
	if err := l.CreateProcess("p1", "init", []string{"cap_a"}, nil); !errors.Is(err, impl.ErrProcessExists) {
		t.Fatalf("duplicate process error = %v, want ErrProcessExists", err)
	}
	if err := l.CreateProcess("p2", "init", []string{"cap_a"}, nil); !errors.Is(err, impl.ErrProcessBudget) {
		t.Fatalf("process budget error = %v, want ErrProcessBudget", err)
	}
	if stats := l.Stats(); stats.Processes != 1 {
		t.Fatalf("process count = %d, want 1", stats.Processes)
	}
}

func TestCreateProcessStartsFromFullBounding(t *testing.T) {
	l := newCapabilityLedger(4)
	mustKnown(t, l, "cap_a", "cap_b", "cap_c")
	mustCapProcess(t, l, "p1", "init", []string{"cap_b", "cap_a"}, nil)
	bounding, err := l.Bounding("p1")
	if err != nil || strings.Join(bounding, ",") != "cap_a,cap_b,cap_c" {
		t.Fatalf("Bounding = %v/%v, want the full known set", bounding, err)
	}
	effective, err := l.Effective("p1")
	if err != nil || strings.Join(effective, ",") != "cap_a,cap_b" {
		t.Fatalf("Effective = %v/%v, want cap_a,cap_b", effective, err)
	}
}

func TestCreateProcessHonorsInitialBounding(t *testing.T) {
	l := newCapabilityLedger(4)
	mustKnown(t, l, "cap_a", "cap_b", "cap_c")
	mustCapProcess(t, l, "p1", "init", []string{"cap_a"}, []string{"cap_b", "cap_a"})
	bounding, err := l.Bounding("p1")
	if err != nil || strings.Join(bounding, ",") != "cap_a,cap_b" {
		t.Fatalf("Bounding = %v/%v, want cap_a,cap_b", bounding, err)
	}
	effective, err := l.Effective("p1")
	if err != nil || strings.Join(effective, ",") != "cap_a" {
		t.Fatalf("Effective = %v/%v, want cap_a", effective, err)
	}
	if has, err := l.Has("p1", "cap_b"); err != nil || has {
		t.Fatalf("Has(cap_b) = %v/%v, want false", has, err)
	}
}

func TestDropShrinksBoundingAndEffective(t *testing.T) {
	l := newCapabilityLedger(4)
	mustKnown(t, l, "cap_a", "cap_b", "cap_c")
	mustCapProcess(t, l, "p1", "init", []string{"cap_a", "cap_b", "cap_c"}, nil)
	if err := l.Drop("p1", "cap_b"); err != nil {
		t.Fatalf("Drop failed: %v", err)
	}
	bounding, err := l.Bounding("p1")
	if err != nil || strings.Join(bounding, ",") != "cap_a,cap_c" {
		t.Fatalf("Bounding = %v/%v, want cap_a,cap_c", bounding, err)
	}
	effective, err := l.Effective("p1")
	if err != nil || strings.Join(effective, ",") != "cap_a,cap_c" {
		t.Fatalf("Effective = %v/%v, want cap_a,cap_c", effective, err)
	}
	if has, err := l.Has("p1", "cap_b"); err != nil || has {
		t.Fatalf("Has(cap_b) = %v/%v, want false", has, err)
	}
	if has, err := l.Has("p1", "cap_a"); err != nil || !has {
		t.Fatalf("Has(cap_a) = %v/%v, want true", has, err)
	}
	if err := l.Drop("p1", "cap_b"); err != nil {
		t.Fatalf("idempotent Drop failed: %v", err)
	}
	if stats := l.Stats(); stats.Dropped != 1 {
		t.Fatalf("dropped count = %d, want 1", stats.Dropped)
	}
}

func TestDropValidatesInputs(t *testing.T) {
	l := newCapabilityLedger(4)
	mustKnown(t, l, "cap_a")
	if err := l.Drop("p-ghost", "cap_a"); !errors.Is(err, impl.ErrProcessNotFound) {
		t.Fatalf("unknown process drop error = %v, want ErrProcessNotFound", err)
	}
	mustCapProcess(t, l, "p1", "init", []string{"cap_a"}, nil)
	if err := l.Drop("p1", "cap_ghost"); !errors.Is(err, impl.ErrUnknownCapability) {
		t.Fatalf("unknown capability drop error = %v, want ErrUnknownCapability", err)
	}
	if err := l.Drop("p1", "cap_a"); err != nil {
		t.Fatalf("Drop cap_a failed: %v", err)
	}
}

func TestDropAllDropsEverything(t *testing.T) {
	l := newCapabilityLedger(4)
	mustKnown(t, l, "cap_a", "cap_b", "cap_c")
	mustCapProcess(t, l, "p1", "init", []string{"cap_a", "cap_b", "cap_c"}, nil)
	dropped, err := l.DropAll("p1")
	if err != nil || dropped != 3 {
		t.Fatalf("DropAll = %d/%v, want 3", dropped, err)
	}
	again, err := l.DropAll("p1")
	if err != nil || again != 0 {
		t.Fatalf("second DropAll = %d/%v, want 0", again, err)
	}
	if bounding, err := l.Bounding("p1"); err != nil || len(bounding) != 0 {
		t.Fatalf("Bounding = %v/%v, want empty", bounding, err)
	}
	if effective, err := l.Effective("p1"); err != nil || len(effective) != 0 {
		t.Fatalf("Effective = %v/%v, want empty", effective, err)
	}
	if stats := l.Stats(); stats.Dropped != 3 {
		t.Fatalf("dropped count = %d, want 3", stats.Dropped)
	}
}

func TestExecGrantsRequestedCapabilities(t *testing.T) {
	l := newCapabilityLedger(4)
	mustKnown(t, l, "cap_a", "cap_b")
	mustCapProcess(t, l, "p1", "init", []string{"cap_a", "cap_b"}, nil)
	result, err := l.Exec("p1", "app2", []string{"cap_b"})
	if err != nil {
		t.Fatalf("Exec failed: %v", err)
	}
	if result.ProcessID != "p1" || result.Image != "app2" {
		t.Fatalf("exec result = %+v, want p1 and app2", result)
	}
	if strings.Join(result.Granted, ",") != "cap_b" || len(result.Suppressed) != 0 {
		t.Fatalf("exec result = %+v, want only cap_b granted", result)
	}
	effective, err := l.Effective("p1")
	if err != nil || strings.Join(effective, ",") != "cap_b" {
		t.Fatalf("Effective = %v/%v, want cap_b", effective, err)
	}
	if stats := l.Stats(); stats.Execs != 1 {
		t.Fatalf("exec count = %d, want 1", stats.Execs)
	}
}

func TestExecWithoutRequestClearsEffective(t *testing.T) {
	l := newCapabilityLedger(4)
	mustKnown(t, l, "cap_a", "cap_b")
	mustCapProcess(t, l, "p1", "init", []string{"cap_a", "cap_b"}, nil)
	result, err := l.Exec("p1", "app2", nil)
	if err != nil {
		t.Fatalf("Exec failed: %v", err)
	}
	if len(result.Granted) != 0 || len(result.Suppressed) != 0 {
		t.Fatalf("exec result = %+v, want no grants", result)
	}
	if effective, err := l.Effective("p1"); err != nil || len(effective) != 0 {
		t.Fatalf("Effective = %v/%v, want empty", effective, err)
	}
	if bounding, err := l.Bounding("p1"); err != nil || strings.Join(bounding, ",") != "cap_a,cap_b" {
		t.Fatalf("Bounding = %v/%v, want unchanged full set", bounding, err)
	}
}

func TestExecValidatesInputs(t *testing.T) {
	l := newCapabilityLedger(4)
	mustKnown(t, l, "cap_a", "cap_b")
	if _, err := l.Exec("p-ghost", "app", []string{"cap_a"}); !errors.Is(err, impl.ErrProcessNotFound) {
		t.Fatalf("unknown process exec error = %v, want ErrProcessNotFound", err)
	}
	mustCapProcess(t, l, "p1", "init", []string{"cap_a", "cap_b"}, nil)
	if _, err := l.Exec("p1", " ", []string{"cap_a"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank image error = %v, want ErrInvalidRequest", err)
	}
	if _, err := l.Exec("p1", "app2", []string{"cap_ghost"}); !errors.Is(err, impl.ErrUnknownCapability) {
		t.Fatalf("unknown request error = %v, want ErrUnknownCapability", err)
	}
	result, err := l.Exec("p1", "app2", []string{"cap_a", "cap_a"})
	if err != nil {
		t.Fatalf("duplicate request exec failed: %v", err)
	}
	if strings.Join(result.Granted, ",") != "cap_a" {
		t.Fatalf("granted = %v, want cap_a once", result.Granted)
	}
}

func TestKillRemovesProcess(t *testing.T) {
	l := newCapabilityLedger(4)
	mustKnown(t, l, "cap_a")
	mustCapProcess(t, l, "p1", "init", []string{"cap_a"}, nil)
	if err := l.Kill("p1"); err != nil {
		t.Fatalf("Kill failed: %v", err)
	}
	if _, err := l.Bounding("p1"); !errors.Is(err, impl.ErrProcessNotFound) {
		t.Fatalf("bounding after kill error = %v, want ErrProcessNotFound", err)
	}
	if err := l.Kill("p1"); !errors.Is(err, impl.ErrProcessNotFound) {
		t.Fatalf("second kill error = %v, want ErrProcessNotFound", err)
	}
	if stats := l.Stats(); stats.Processes != 0 {
		t.Fatalf("process count after kill = %d, want 0", stats.Processes)
	}
}

func TestStatsReportsCumulativeCounters(t *testing.T) {
	l := newCapabilityLedger(4)
	mustKnown(t, l, "cap_a", "cap_b")
	mustCapProcess(t, l, "p1", "init", []string{"cap_a", "cap_b"}, nil)
	mustCapProcess(t, l, "p2", "init", []string{"cap_b"}, nil)
	if err := l.Drop("p1", "cap_b"); err != nil {
		t.Fatalf("Drop failed: %v", err)
	}
	if _, err := l.Exec("p1", "app2", []string{"cap_a"}); err != nil {
		t.Fatalf("Exec failed: %v", err)
	}
	stats := l.Stats()
	if stats.Processes != 2 || stats.Dropped != 1 || stats.Execs != 1 || stats.Denied != 0 || stats.Suppressed != 0 {
		t.Fatalf("stats = %+v, want two processes, one drop and one exec", stats)
	}
}

func TestSnapshotRestorePreservesMonotonicState(t *testing.T) {
	l := newCapabilityLedger(4)
	mustKnown(t, l, "cap_a", "cap_b", "cap_c")
	mustCapProcess(t, l, "p1", "init", []string{"cap_a", "cap_b", "cap_c"}, nil)
	if err := l.Drop("p1", "cap_b"); err != nil {
		t.Fatalf("Drop failed: %v", err)
	}
	if _, err := l.Exec("p1", "app2", []string{"cap_a"}); err != nil {
		t.Fatalf("Exec failed: %v", err)
	}
	before := l.Stats()
	data, err := l.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newCapabilityLedger(4)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got := strings.Join(restored.Known(), ","); got != "cap_a,cap_b,cap_c" {
		t.Fatalf("restored Known = %q, want full set", got)
	}
	if bounding, err := restored.Bounding("p1"); err != nil || strings.Join(bounding, ",") != "cap_a,cap_c" {
		t.Fatalf("restored Bounding = %v/%v, want cap_a,cap_c", bounding, err)
	}
	if effective, err := restored.Effective("p1"); err != nil || strings.Join(effective, ",") != "cap_a" {
		t.Fatalf("restored Effective = %v/%v, want cap_a", effective, err)
	}
	if restored.Stats() != before {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), before)
	}
	if _, err := restored.Exec("p1", "app3", []string{"cap_a"}); err != nil {
		t.Fatalf("Exec after restore failed: %v", err)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	l := newCapabilityLedger(4)
	mustKnown(t, l, "cap_a", "cap_b")
	mustCapProcess(t, l, "p1", "init", []string{"cap_a", "cap_b"}, nil)
	if err := l.Drop("p1", "cap_b"); err != nil {
		t.Fatalf("Drop failed: %v", err)
	}
	before := l.Stats()
	if err := l.Restore([]byte("not-a-capability-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := l.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if l.Stats() != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", l.Stats(), before)
	}
	if bounding, err := l.Bounding("p1"); err != nil || strings.Join(bounding, ",") != "cap_a" {
		t.Fatalf("Bounding after bad restore = %v/%v, want cap_a", bounding, err)
	}
	if _, err := l.Exec("p1", "app2", []string{"cap_a"}); err != nil {
		t.Fatalf("Exec after bad restore failed: %v", err)
	}
}

func TestConcurrentDropIsIdempotentAndMonotonic(t *testing.T) {
	l := newCapabilityLedger(4)
	mustKnown(t, l, "cap_a", "cap_b")
	mustCapProcess(t, l, "p1", "init", []string{"cap_a", "cap_b"}, nil)

	const workers = 32
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- l.Drop("p1", "cap_b")
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent Drop error = %v, want nil", err)
		}
	}
	if stats := l.Stats(); stats.Dropped != 1 {
		t.Fatalf("dropped count = %d, want 1", stats.Dropped)
	}
	if has, err := l.Has("p1", "cap_b"); err != nil || has {
		t.Fatalf("Has(cap_b) = %v/%v, want false", has, err)
	}
	if bounding, err := l.Bounding("p1"); err != nil || strings.Join(bounding, ",") != "cap_a" {
		t.Fatalf("Bounding = %v/%v, want cap_a", bounding, err)
	}
}
