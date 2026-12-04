package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch60-go-safety-sys-05"
)

func newProcGuard(t *testing.T) *impl.ProcVisibilityGuard {
	t.Helper()
	g := impl.NewProcVisibilityGuard()
	if g == nil {
		t.Fatal("NewProcVisibilityGuard returned nil")
	}
	return g
}

func mustNamespace(t *testing.T, g *impl.ProcVisibilityGuard, ns string) {
	t.Helper()
	if err := g.RegisterNamespace(ns); err != nil {
		t.Fatalf("RegisterNamespace(%q) failed: %v", ns, err)
	}
}

func mustProcess(t *testing.T, g *impl.ProcVisibilityGuard, pid int, namespace, owner, name string) {
	t.Helper()
	if err := g.AddProcess(pid, namespace, owner, name); err != nil {
		t.Fatalf("AddProcess(%d, %q) failed: %v", pid, namespace, err)
	}
}

func mustApply(t *testing.T, g *impl.ProcVisibilityGuard, namespace string, allowUsers []string) int {
	t.Helper()
	generation, err := g.ApplyPolicy(namespace, allowUsers)
	if err != nil {
		t.Fatalf("ApplyPolicy(%q) failed: %v", namespace, err)
	}
	return generation
}

func TestRegisterNamespaceValidatesAndRejectsDuplicates(t *testing.T) {
	g := newProcGuard(t)
	if err := g.RegisterNamespace("   "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank namespace error = %v, want ErrInvalidRequest", err)
	}
	mustNamespace(t, g, "ns-a")
	if err := g.RegisterNamespace("ns-a"); !errors.Is(err, impl.ErrNamespaceExists) {
		t.Fatalf("duplicate namespace error = %v, want ErrNamespaceExists", err)
	}
	stats := g.Stats()
	if stats.Namespaces != 1 || stats.Processes != 0 || stats.AppliedPolicies != 0 || stats.Checks != 0 || stats.Hits != 0 {
		t.Fatalf("stats = %+v, want one empty namespace", stats)
	}
}

func TestAddProcessValidatesInput(t *testing.T) {
	g := newProcGuard(t)
	mustNamespace(t, g, "ns-a")
	if err := g.AddProcess(0, "ns-a", "alice", "init"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero pid error = %v, want ErrInvalidRequest", err)
	}
	if err := g.AddProcess(10, "   ", "alice", "init"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank namespace error = %v, want ErrInvalidRequest", err)
	}
	if err := g.AddProcess(10, "ns-missing", "alice", "init"); !errors.Is(err, impl.ErrNamespaceNotFound) {
		t.Fatalf("unknown namespace error = %v, want ErrNamespaceNotFound", err)
	}
	if err := g.AddProcess(10, "ns-a", "   ", "init"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank owner error = %v, want ErrInvalidRequest", err)
	}
	if err := g.AddProcess(10, "ns-a", "alice", "   "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank process name error = %v, want ErrInvalidRequest", err)
	}
	mustProcess(t, g, 10, "ns-a", "alice", "init")
	if err := g.AddProcess(10, "ns-a", "bob", "other"); !errors.Is(err, impl.ErrProcessExists) {
		t.Fatalf("duplicate pid error = %v, want ErrProcessExists", err)
	}
	if stats := g.Stats(); stats.Processes != 1 {
		t.Fatalf("processes = %d, want 1", stats.Processes)
	}
}

func TestApplyPolicyValidatesInput(t *testing.T) {
	g := newProcGuard(t)
	mustNamespace(t, g, "ns-a")
	if _, err := g.ApplyPolicy("ns-missing", nil); !errors.Is(err, impl.ErrNamespaceNotFound) {
		t.Fatalf("unknown namespace error = %v, want ErrNamespaceNotFound", err)
	}
	if _, err := g.ApplyPolicy("ns-a", []string{"   "}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank allow user error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.ApplyPolicy("ns-a", []string{"bob", "  "}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("mixed blank allow user error = %v, want ErrInvalidRequest", err)
	}
	if generation := mustApply(t, g, "ns-a", nil); generation != 1 {
		t.Fatalf("generation = %d, want 1", generation)
	}
}

func TestApplyPolicyNormalizesUsersAndBumpsGeneration(t *testing.T) {
	g := newProcGuard(t)
	mustNamespace(t, g, "ns-a")
	generation := mustApply(t, g, "ns-a", []string{"bob", "alice", "bob", " alice "})
	if generation != 1 {
		t.Fatalf("generation = %d, want 1", generation)
	}
	policy, ok := g.Policy("ns-a")
	if !ok || policy.State != impl.PolicyApplied || policy.Generation != 1 {
		t.Fatalf("policy = %+v/%v, want applied generation 1", policy, ok)
	}
	if want := []string{"alice", "bob"}; !reflect.DeepEqual(policy.AllowUsers, want) {
		t.Fatalf("allow users = %v, want %v", policy.AllowUsers, want)
	}
	second := mustApply(t, g, "ns-a", []string{"carol"})
	if second != 2 {
		t.Fatalf("second generation = %d, want 2", second)
	}
	policy, ok = g.Policy("ns-a")
	if !ok || policy.Generation != 2 || !reflect.DeepEqual(policy.AllowUsers, []string{"carol"}) {
		t.Fatalf("second policy = %+v/%v, want generation 2 with carol", policy, ok)
	}
	policy.AllowUsers[0] = "mutated"
	again, ok := g.Policy("ns-a")
	if !ok || again.AllowUsers[0] != "carol" {
		t.Fatalf("policy copy mutated internal state to %q", again.AllowUsers[0])
	}
}

func TestVisibleBeforePolicyIsHidden(t *testing.T) {
	g := newProcGuard(t)
	mustNamespace(t, g, "ns-a")
	mustProcess(t, g, 42, "ns-a", "alice", "svc")
	info, shown, err := g.Visible("ns-a", "alice", 42)
	if err != nil {
		t.Fatalf("Visible failed: %v", err)
	}
	if shown {
		t.Fatal("process is visible before any policy is applied")
	}
	if info != (impl.ProcessInfo{}) {
		t.Fatalf("hidden process metadata = %+v, want zero value", info)
	}
	stats := g.Stats()
	if stats.Checks != 1 || stats.Hits != 0 {
		t.Fatalf("stats = %+v, want one check and no hit", stats)
	}
}

func TestVisibleAfterPolicyForOwner(t *testing.T) {
	g := newProcGuard(t)
	mustNamespace(t, g, "ns-a")
	mustProcess(t, g, 42, "ns-a", "alice", "svc")
	mustApply(t, g, "ns-a", nil)
	info, shown, err := g.Visible("ns-a", "alice", 42)
	if err != nil {
		t.Fatalf("Visible failed: %v", err)
	}
	if !shown {
		t.Fatal("owner cannot see the process after the policy is applied")
	}
	want := impl.ProcessInfo{PID: 42, Namespace: "ns-a", Owner: "alice", Name: "svc"}
	if info != want {
		t.Fatalf("process info = %+v, want %+v", info, want)
	}
	stats := g.Stats()
	if stats.Checks != 1 || stats.Hits != 1 {
		t.Fatalf("stats = %+v, want one check and one hit", stats)
	}
}

func TestRevokePolicyHidesImmediately(t *testing.T) {
	g := newProcGuard(t)
	mustNamespace(t, g, "ns-a")
	mustProcess(t, g, 42, "ns-a", "alice", "svc")
	mustApply(t, g, "ns-a", nil)
	if _, shown, err := g.Visible("ns-a", "alice", 42); err != nil || !shown {
		t.Fatalf("visible before revoke = %v/%v, want true", shown, err)
	}
	if err := g.RevokePolicy("ns-a"); err != nil {
		t.Fatalf("RevokePolicy failed: %v", err)
	}
	if _, shown, err := g.Visible("ns-a", "alice", 42); err != nil || shown {
		t.Fatalf("visible after revoke = %v/%v, want false", shown, err)
	}
	policy, ok := g.Policy("ns-a")
	if !ok || policy.State != impl.PolicyRevoked || policy.Generation != 1 {
		t.Fatalf("policy after revoke = %+v/%v, want revoked generation 1", policy, ok)
	}
	if err := g.RevokePolicy("ns-a"); err != nil {
		t.Fatalf("second revoke failed: %v", err)
	}
	stats := g.Stats()
	if stats.AppliedPolicies != 0 || stats.Checks != 2 || stats.Hits != 1 {
		t.Fatalf("stats = %+v, want no applied policy, two checks and one hit", stats)
	}
}

func TestPolicyLookup(t *testing.T) {
	g := newProcGuard(t)
	if _, ok := g.Policy("ns-missing"); ok {
		t.Fatal("Policy reported an unknown namespace")
	}
	mustNamespace(t, g, "ns-a")
	mustApply(t, g, "ns-a", []string{"bob"})
	policy, ok := g.Policy("ns-a")
	if !ok || policy.Namespace != "ns-a" || policy.State != impl.PolicyApplied || policy.Generation != 1 {
		t.Fatalf("policy = %+v/%v, want applied generation 1", policy, ok)
	}
	if !reflect.DeepEqual(policy.AllowUsers, []string{"bob"}) {
		t.Fatalf("allow users = %v, want [bob]", policy.AllowUsers)
	}
	if err := g.RevokePolicy("ns-a"); err != nil {
		t.Fatalf("RevokePolicy failed: %v", err)
	}
	policy, ok = g.Policy("ns-a")
	if !ok || policy.State != impl.PolicyRevoked || policy.Generation != 1 || !reflect.DeepEqual(policy.AllowUsers, []string{"bob"}) {
		t.Fatalf("revoked policy = %+v/%v, want revoked generation 1 with bob", policy, ok)
	}
	policy.AllowUsers[0] = "mutated"
	again, ok := g.Policy("ns-a")
	if !ok || again.AllowUsers[0] != "bob" {
		t.Fatalf("policy copy mutated internal state to %q", again.AllowUsers[0])
	}
}

func TestRemoveProcess(t *testing.T) {
	g := newProcGuard(t)
	mustNamespace(t, g, "ns-a")
	if err := g.RemoveProcess(99); !errors.Is(err, impl.ErrProcessNotFound) {
		t.Fatalf("unknown process remove error = %v, want ErrProcessNotFound", err)
	}
	mustProcess(t, g, 7, "ns-a", "alice", "svc")
	if err := g.RemoveProcess(7); err != nil {
		t.Fatalf("RemoveProcess(7) failed: %v", err)
	}
	if _, _, err := g.Visible("ns-a", "alice", 7); !errors.Is(err, impl.ErrProcessNotFound) {
		t.Fatalf("visible removed process error = %v, want ErrProcessNotFound", err)
	}
	if err := g.RemoveProcess(7); !errors.Is(err, impl.ErrProcessNotFound) {
		t.Fatalf("second remove error = %v, want ErrProcessNotFound", err)
	}
	if stats := g.Stats(); stats.Processes != 0 {
		t.Fatalf("processes after removal = %d, want 0", stats.Processes)
	}
}

func TestListVisibleSorted(t *testing.T) {
	g := newProcGuard(t)
	mustNamespace(t, g, "ns-a")
	mustProcess(t, g, 30, "ns-a", "alice", "c")
	mustProcess(t, g, 10, "ns-a", "alice", "a")
	mustProcess(t, g, 20, "ns-a", "alice", "b")
	empty, err := g.ListVisible("ns-a", "alice")
	if err != nil {
		t.Fatalf("ListVisible before policy failed: %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("list before policy = %+v, want empty", empty)
	}
	mustApply(t, g, "ns-a", nil)
	list, err := g.ListVisible("ns-a", "alice")
	if err != nil {
		t.Fatalf("ListVisible failed: %v", err)
	}
	if len(list) != 3 || list[0].PID != 10 || list[1].PID != 20 || list[2].PID != 30 {
		t.Fatalf("visible list = %+v, want pids 10, 20, 30", list)
	}
	if stats := g.Stats(); stats.Processes != 3 {
		t.Fatalf("processes = %d, want 3", stats.Processes)
	}
}

func TestListVisibleValidatesInput(t *testing.T) {
	g := newProcGuard(t)
	mustNamespace(t, g, "ns-a")
	if _, err := g.ListVisible("", "alice"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank namespace error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.ListVisible("ns-a", "   "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank user error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.ListVisible("ns-missing", "alice"); !errors.Is(err, impl.ErrNamespaceNotFound) {
		t.Fatalf("unknown namespace error = %v, want ErrNamespaceNotFound", err)
	}
	list, err := g.ListVisible("ns-a", "alice")
	if err != nil {
		t.Fatalf("empty namespace list failed: %v", err)
	}
	if len(list) != 0 {
		t.Fatalf("empty namespace list = %+v, want empty", list)
	}
}

func TestStatsCounts(t *testing.T) {
	g := newProcGuard(t)
	mustNamespace(t, g, "ns-a")
	mustNamespace(t, g, "ns-b")
	mustProcess(t, g, 1, "ns-a", "alice", "one")
	mustProcess(t, g, 2, "ns-a", "alice", "two")
	mustApply(t, g, "ns-a", nil)
	if _, shown, err := g.Visible("ns-a", "alice", 1); err != nil || !shown {
		t.Fatalf("first visible = %v/%v, want true", shown, err)
	}
	if _, shown, err := g.Visible("ns-a", "alice", 2); err != nil || !shown {
		t.Fatalf("second visible = %v/%v, want true", shown, err)
	}
	stats := g.Stats()
	if stats.Namespaces != 2 || stats.Processes != 2 || stats.AppliedPolicies != 1 || stats.Checks != 2 || stats.Hits != 2 {
		t.Fatalf("stats = %+v, want two namespaces, two processes, one applied policy and two hits", stats)
	}
	if err := g.RevokePolicy("ns-b"); !errors.Is(err, impl.ErrPolicyNotApplied) {
		t.Fatalf("revoke unapplied policy error = %v, want ErrPolicyNotApplied", err)
	}
	if err := g.RevokePolicy("ns-a"); err != nil {
		t.Fatalf("RevokePolicy failed: %v", err)
	}
	if stats := g.Stats(); stats.AppliedPolicies != 0 {
		t.Fatalf("applied policies after revoke = %d, want 0", stats.AppliedPolicies)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	g := newProcGuard(t)
	mustNamespace(t, g, "ns-a")
	mustProcess(t, g, 1, "ns-a", "alice", "one")
	mustProcess(t, g, 2, "ns-a", "alice", "two")
	mustApply(t, g, "ns-a", []string{"bob"})
	if _, shown, err := g.Visible("ns-a", "alice", 1); err != nil || !shown {
		t.Fatalf("visible before revoke = %v/%v, want true", shown, err)
	}
	if err := g.RevokePolicy("ns-a"); err != nil {
		t.Fatalf("RevokePolicy failed: %v", err)
	}
	if _, shown, err := g.Visible("ns-a", "alice", 1); err != nil || shown {
		t.Fatalf("visible after revoke = %v/%v, want false", shown, err)
	}
	before := g.Stats()
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newProcGuard(t)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if after := restored.Stats(); after != before {
		t.Fatalf("restored stats = %+v, want %+v", after, before)
	}
	policy, ok := restored.Policy("ns-a")
	if !ok || policy.State != impl.PolicyRevoked || policy.Generation != 1 || !reflect.DeepEqual(policy.AllowUsers, []string{"bob"}) {
		t.Fatalf("restored policy = %+v/%v, want revoked generation 1 with bob", policy, ok)
	}
	info, shown, err := restored.Visible("ns-a", "alice", 1)
	if err != nil {
		t.Fatalf("restored Visible failed: %v", err)
	}
	if shown || info != (impl.ProcessInfo{}) {
		t.Fatalf("restored revoked process = %+v/%v, want hidden", info, shown)
	}
	list, err := restored.ListVisible("ns-a", "alice")
	if err != nil {
		t.Fatalf("restored ListVisible failed: %v", err)
	}
	if len(list) != 0 {
		t.Fatalf("restored visible list = %+v, want empty", list)
	}
}

func TestRestoreRejectsMalformedPayload(t *testing.T) {
	g := newProcGuard(t)
	mustNamespace(t, g, "ns-a")
	mustProcess(t, g, 1, "ns-a", "alice", "one")
	mustApply(t, g, "ns-a", nil)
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
	if _, shown, err := g.Visible("ns-a", "alice", 1); err != nil || !shown {
		t.Fatalf("visible after bad restore = %v/%v, want true", shown, err)
	}
}

func TestConcurrentApplyAndVisible(t *testing.T) {
	g := newProcGuard(t)
	mustNamespace(t, g, "ns-a")
	mustProcess(t, g, 1, "ns-a", "alice", "one")
	mustApply(t, g, "ns-a", nil)
	var wg sync.WaitGroup
	errs := make(chan error, 24)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := g.ApplyPolicy("ns-a", nil); err != nil {
				errs <- err
			}
		}()
	}
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, shown, err := g.Visible("ns-a", "alice", 1)
			if err != nil {
				errs <- err
				return
			}
			if !shown {
				errs <- errors.New("process became invisible")
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent operation error = %v", err)
	}
	policy, ok := g.Policy("ns-a")
	if !ok || policy.Generation != 9 || policy.State != impl.PolicyApplied {
		t.Fatalf("policy after concurrent applies = %+v/%v, want applied generation 9", policy, ok)
	}
	stats := g.Stats()
	if stats.AppliedPolicies != 1 || stats.Checks != 16 || stats.Hits != 16 {
		t.Fatalf("stats = %+v, want one applied policy, 16 checks and 16 hits", stats)
	}
}
