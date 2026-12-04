package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch60-go-safety-net-08"
)

func newGuard(maxConnections, maxAudit int) *impl.AuthorityHeaderGuard {
	return impl.NewAuthorityHeaderGuard(impl.GuardConfig{
		MaxConnections: maxConnections,
		MaxAuditEvents: maxAudit,
	})
}

func mustPolicy(t *testing.T, g *impl.AuthorityHeaderGuard, hosts []string) {
	t.Helper()
	if err := g.ConfigurePolicy(hosts); err != nil {
		t.Fatalf("ConfigurePolicy(%v) failed: %v", hosts, err)
	}
}

func mustSNI(t *testing.T, g *impl.AuthorityHeaderGuard, connID, sni string) {
	t.Helper()
	if err := g.SetSNI(connID, sni); err != nil {
		t.Fatalf("SetSNI(%q, %q) failed: %v", connID, sni, err)
	}
}

func authorityRequest(host, target string) impl.Request {
	return impl.Request{Authority: []string{host}, Target: target}
}

func mustCheck(t *testing.T, g *impl.AuthorityHeaderGuard, connID string, req impl.Request) impl.Decision {
	t.Helper()
	decision, err := g.Check(connID, req)
	if err != nil {
		t.Fatalf("Check(%q) failed: %v", connID, err)
	}
	return decision
}

func TestConfigurePolicyValidatesHosts(t *testing.T) {
	g := newGuard(4, 8)
	invalid := [][]string{
		nil,
		{" "},
		{"https://example.com"},
		{"example.com:443"},
		{"bad host"},
		{"-example.com"},
		{"example..com"},
		{"Example.com", "example.com"},
	}
	for _, hosts := range invalid {
		if err := g.ConfigurePolicy(hosts); !errors.Is(err, impl.ErrInvalidPolicy) {
			t.Fatalf("ConfigurePolicy(%v) error = %v, want ErrInvalidPolicy", hosts, err)
		}
	}
	if got := g.PolicyHosts(); len(got) != 0 {
		t.Fatalf("PolicyHosts after invalid policies = %v, want empty", got)
	}
	if stats := g.Stats(); stats.PolicyVersion != 0 {
		t.Fatalf("policy version after invalid policies = %d, want 0", stats.PolicyVersion)
	}
	mustPolicy(t, g, []string{"Api.Example.com", "example.com"})
	got := g.PolicyHosts()
	want := []string{"api.example.com", "example.com"}
	if len(got) != len(want) {
		t.Fatalf("PolicyHosts = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("PolicyHosts = %v, want %v", got, want)
		}
	}
	if stats := g.Stats(); stats.PolicyVersion != 1 {
		t.Fatalf("policy version = %d, want 1", stats.PolicyVersion)
	}
	if err := g.ConfigurePolicy([]string{"bad host"}); !errors.Is(err, impl.ErrInvalidPolicy) {
		t.Fatalf("invalid replacement error = %v, want ErrInvalidPolicy", err)
	}
	after := g.PolicyHosts()
	if len(after) != len(want) || after[0] != want[0] || after[1] != want[1] {
		t.Fatalf("PolicyHosts after failed replacement = %v, want %v", after, want)
	}
	if stats := g.Stats(); stats.PolicyVersion != 1 {
		t.Fatalf("policy version after failed replacement = %d, want 1", stats.PolicyVersion)
	}
}

func TestCheckRequiresConfiguredPolicy(t *testing.T) {
	g := newGuard(4, 8)
	mustSNI(t, g, "conn-a", "example.com")
	if _, err := g.Check("conn-a", authorityRequest("example.com", "/")); !errors.Is(err, impl.ErrNotConfigured) {
		t.Fatalf("Check without policy error = %v, want ErrNotConfigured", err)
	}
	mustPolicy(t, g, []string{"example.com"})
	decision := mustCheck(t, g, "conn-a", authorityRequest("example.com", "/"))
	if !decision.Allowed || decision.Reason != "ok" {
		t.Fatalf("decision after policy = %+v, want allowed ok", decision)
	}
}

func TestSetSNIValidatesAndRejectsDuplicate(t *testing.T) {
	g := newGuard(4, 8)
	if err := g.SetSNI("", "example.com"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank connection error = %v, want ErrInvalidRequest", err)
	}
	if err := g.SetSNI("conn-a", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank SNI error = %v, want ErrInvalidRequest", err)
	}
	if err := g.SetSNI("conn-a", "https://example.com"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("SNI with scheme error = %v, want ErrInvalidRequest", err)
	}
	if err := g.SetSNI("conn-a", "example.com:443"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("SNI with port error = %v, want ErrInvalidRequest", err)
	}
	mustSNI(t, g, "conn-a", "example.com")
	if err := g.SetSNI("conn-a", "other.example.com"); !errors.Is(err, impl.ErrConnectionExists) {
		t.Fatalf("duplicate connection error = %v, want ErrConnectionExists", err)
	}
	state, ok := g.LookupConnection("conn-a")
	if !ok || state.SNI != "example.com" || state.Checks != 0 {
		t.Fatalf("LookupConnection = %+v/%v, want example.com with zero checks", state, ok)
	}
	if _, ok := g.LookupConnection("conn-ghost"); ok {
		t.Fatal("LookupConnection reported an unregistered connection")
	}
	if err := g.CloseConnection("conn-ghost"); !errors.Is(err, impl.ErrConnectionNotFound) {
		t.Fatalf("close unknown connection error = %v, want ErrConnectionNotFound", err)
	}
	if err := g.CloseConnection(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("close blank connection error = %v, want ErrInvalidRequest", err)
	}
}

func TestConnectionBudgetCapsConnections(t *testing.T) {
	g := newGuard(2, 8)
	mustSNI(t, g, "conn-a", "a.example.com")
	mustSNI(t, g, "conn-b", "b.example.com")
	if err := g.SetSNI("conn-c", "c.example.com"); !errors.Is(err, impl.ErrConnectionBudget) {
		t.Fatalf("over-budget connection error = %v, want ErrConnectionBudget", err)
	}
	if err := g.CloseConnection("conn-a"); err != nil {
		t.Fatalf("CloseConnection failed: %v", err)
	}
	mustSNI(t, g, "conn-c", "c.example.com")
	if stats := g.Stats(); stats.Connections != 2 {
		t.Fatalf("connections = %d, want 2", stats.Connections)
	}
}

func TestCheckRequiresConnection(t *testing.T) {
	g := newGuard(4, 8)
	mustPolicy(t, g, []string{"example.com"})
	if _, err := g.Check("conn-ghost", authorityRequest("example.com", "/")); !errors.Is(err, impl.ErrConnectionNotFound) {
		t.Fatalf("check unknown connection error = %v, want ErrConnectionNotFound", err)
	}
	if _, err := g.Check(" ", authorityRequest("example.com", "/")); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("check blank connection error = %v, want ErrInvalidRequest", err)
	}
	if decision, err := g.Check("conn-ghost", impl.Request{Target: "/"}); err == nil || decision.Allowed {
		t.Fatalf("check unknown connection = %+v/%v, want an error", decision, err)
	}
}

func TestCheckAllowsMatchingAuthority(t *testing.T) {
	g := newGuard(4, 8)
	mustPolicy(t, g, []string{"example.com"})
	mustSNI(t, g, "conn-a", "example.com")
	decision := mustCheck(t, g, "conn-a", authorityRequest("example.com", "/v1/items"))
	if !decision.Allowed || decision.Host != "example.com" || decision.Reason != "ok" {
		t.Fatalf("decision = %+v, want allowed example.com", decision)
	}
	stats := g.Stats()
	if stats.Connections != 1 || stats.Allowed != 1 || stats.Rejected != 0 || stats.PolicyVersion != 1 {
		t.Fatalf("stats = %+v, want one connection, one allowed and policy 1", stats)
	}
	state, ok := g.LookupConnection("conn-a")
	if !ok || state.Checks != 1 {
		t.Fatalf("connection = %+v/%v, want one check", state, ok)
	}
	audit := g.AuditLog()
	if len(audit) != 1 {
		t.Fatalf("audit events = %d, want 1", len(audit))
	}
	event := audit[0]
	if event.Seq != 1 || event.ConnID != "conn-a" || event.Host != "example.com" ||
		!event.Allowed || event.Reason != "ok" || event.PolicyVersion != 1 {
		t.Fatalf("audit event = %+v, want an allowed example.com event", event)
	}
}

func TestCheckAllowsHostFallback(t *testing.T) {
	g := newGuard(4, 8)
	mustPolicy(t, g, []string{"example.com"})
	mustSNI(t, g, "conn-a", "example.com")
	decision := mustCheck(t, g, "conn-a", impl.Request{Host: []string{"Example.COM"}, Target: "/"})
	if !decision.Allowed || decision.Host != "example.com" || decision.Reason != "ok" {
		t.Fatalf("decision = %+v, want allowed example.com through the Host header", decision)
	}
}

func TestCheckRejectsMissingAuthority(t *testing.T) {
	g := newGuard(4, 8)
	mustPolicy(t, g, []string{"example.com"})
	mustSNI(t, g, "conn-a", "example.com")
	decision := mustCheck(t, g, "conn-a", impl.Request{Target: "/"})
	if decision.Allowed || decision.Host != "" || decision.Reason != "missing_authority" {
		t.Fatalf("decision = %+v, want a missing_authority rejection", decision)
	}
	stats := g.Stats()
	if stats.Allowed != 0 || stats.Rejected != 1 {
		t.Fatalf("stats = %+v, want one rejection", stats)
	}
	audit := g.AuditLog()
	if len(audit) != 1 || audit[0].Allowed || audit[0].Reason != "missing_authority" {
		t.Fatalf("audit = %+v, want one missing_authority rejection", audit)
	}
}

func TestCheckRejectsUnlistedHost(t *testing.T) {
	g := newGuard(4, 8)
	mustPolicy(t, g, []string{"example.com"})
	mustSNI(t, g, "conn-a", "example.com")
	decision := mustCheck(t, g, "conn-a", authorityRequest("api.example.com", "/"))
	if decision.Allowed || decision.Host != "api.example.com" || decision.Reason != "host_not_allowed" {
		t.Fatalf("decision = %+v, want a host_not_allowed rejection", decision)
	}
	if stats := g.Stats(); stats.Rejected != 1 || stats.Allowed != 0 {
		t.Fatalf("stats = %+v, want one rejection", stats)
	}
}

func TestCheckRejectsSNIOutsidePolicy(t *testing.T) {
	g := newGuard(4, 8)
	mustPolicy(t, g, []string{"example.com"})
	mustSNI(t, g, "conn-a", "legacy.example.com")
	decision := mustCheck(t, g, "conn-a", authorityRequest("legacy.example.com", "/"))
	if decision.Allowed || decision.Reason != "sni_not_allowed" {
		t.Fatalf("decision = %+v, want a sni_not_allowed rejection", decision)
	}
}

func TestCheckRejectsSNIMismatch(t *testing.T) {
	g := newGuard(4, 8)
	mustPolicy(t, g, []string{"example.com", "other.example.com"})
	mustSNI(t, g, "conn-a", "example.com")
	decision := mustCheck(t, g, "conn-a", authorityRequest("other.example.com", "/"))
	if decision.Allowed || decision.Host != "other.example.com" || decision.Reason != "sni_mismatch" {
		t.Fatalf("decision = %+v, want a sni_mismatch rejection", decision)
	}
}

func TestCheckAllowsMatchingAbsoluteTarget(t *testing.T) {
	g := newGuard(4, 8)
	mustPolicy(t, g, []string{"example.com"})
	mustSNI(t, g, "conn-a", "example.com")
	decision := mustCheck(t, g, "conn-a", impl.Request{
		Authority: []string{"example.com:443"},
		Target:    "https://example.com/v1/items",
	})
	if !decision.Allowed || decision.Host != "example.com" || decision.Reason != "ok" {
		t.Fatalf("decision = %+v, want an allowed absolute target", decision)
	}
}

func TestPolicyTighteningUnderConcurrentChecks(t *testing.T) {
	g := newGuard(4, 64)
	mustPolicy(t, g, []string{"a.example.com", "b.example.com"})
	mustSNI(t, g, "conn-a", "a.example.com")

	const workers = 16
	start := make(chan struct{})
	var wg sync.WaitGroup
	decisions := make(chan impl.Decision, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			decision, err := g.Check("conn-a", authorityRequest("a.example.com", "/"))
			if err != nil {
				errs <- err
				return
			}
			decisions <- decision
		}()
	}
	close(start)
	if err := g.ConfigurePolicy([]string{"b.example.com"}); err != nil {
		t.Fatalf("ConfigurePolicy while checking failed: %v", err)
	}
	wg.Wait()
	close(errs)
	close(decisions)
	for err := range errs {
		t.Fatalf("concurrent check error = %v, want nil", err)
	}
	allowed := 0
	rejected := 0
	for decision := range decisions {
		if decision.Allowed {
			allowed++
			if decision.Reason != "ok" {
				t.Fatalf("allowed decision = %+v, want reason ok", decision)
			}
			continue
		}
		rejected++
		if decision.Reason != "sni_not_allowed" {
			t.Fatalf("rejected decision = %+v, want reason sni_not_allowed", decision)
		}
	}
	if allowed+rejected != workers {
		t.Fatalf("decisions = %d, want %d", allowed+rejected, workers)
	}
	final := mustCheck(t, g, "conn-a", authorityRequest("a.example.com", "/"))
	if final.Allowed || final.Reason != "sni_not_allowed" {
		t.Fatalf("final decision = %+v, want a sni_not_allowed rejection", final)
	}
	stats := g.Stats()
	if stats.PolicyVersion != 2 {
		t.Fatalf("policy version = %d, want 2", stats.PolicyVersion)
	}
	if stats.Allowed != allowed || stats.Rejected != rejected+1 {
		t.Fatalf("stats = %+v, want %d allowed and %d rejected", stats, allowed, rejected+1)
	}
}

func TestSnapshotRestorePreservesGuard(t *testing.T) {
	g := newGuard(4, 8)
	mustPolicy(t, g, []string{"a.example.com", "b.example.com"})
	mustSNI(t, g, "conn-a", "a.example.com")
	mustSNI(t, g, "conn-b", "b.example.com")
	if decision := mustCheck(t, g, "conn-a", authorityRequest("a.example.com", "/")); !decision.Allowed {
		t.Fatalf("first check = %+v, want allowed", decision)
	}
	if decision := mustCheck(t, g, "conn-a", authorityRequest("b.example.com", "/")); decision.Allowed || decision.Reason != "sni_mismatch" {
		t.Fatalf("second check = %+v, want sni_mismatch", decision)
	}
	if decision := mustCheck(t, g, "conn-b", authorityRequest("b.example.com", "/")); !decision.Allowed {
		t.Fatalf("third check = %+v, want allowed", decision)
	}
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newGuard(1, 1)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != g.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), g.Config())
	}
	if restored.Stats() != g.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), g.Stats())
	}
	policy := restored.PolicyHosts()
	if len(policy) != 2 || policy[0] != "a.example.com" || policy[1] != "b.example.com" {
		t.Fatalf("restored policy = %v, want the two allowed hosts", policy)
	}
	stateA, ok := restored.LookupConnection("conn-a")
	if !ok || stateA.SNI != "a.example.com" || stateA.Checks != 2 {
		t.Fatalf("restored conn-a = %+v/%v, want SNI a.example.com with two checks", stateA, ok)
	}
	stateB, ok := restored.LookupConnection("conn-b")
	if !ok || stateB.SNI != "b.example.com" || stateB.Checks != 1 {
		t.Fatalf("restored conn-b = %+v/%v, want SNI b.example.com with one check", stateB, ok)
	}
	audit := restored.AuditLog()
	if len(audit) != 3 {
		t.Fatalf("restored audit = %d events, want 3", len(audit))
	}
	if audit[2].Seq != 3 || audit[2].Reason != "sni_mismatch" || audit[2].Allowed {
		t.Fatalf("restored audit event = %+v, want the sni_mismatch rejection", audit[2])
	}
	if decision := mustCheck(t, restored, "conn-a", authorityRequest("a.example.com", "/")); !decision.Allowed {
		t.Fatalf("check after restore = %+v, want allowed", decision)
	}
	stats := restored.Stats()
	if stats.Allowed != 3 || stats.Rejected != 1 {
		t.Fatalf("stats after restored check = %+v, want three allowed and one rejected", stats)
	}
	if audit := restored.AuditLog(); len(audit) != 4 || audit[3].Seq != 4 {
		t.Fatalf("audit after restored check = %+v, want a fourth event", audit)
	}
	if err := restored.CloseConnection("conn-a"); err != nil {
		t.Fatalf("CloseConnection after restore failed: %v", err)
	}
	if stats := restored.Stats(); stats.Connections != 1 {
		t.Fatalf("connections after close = %d, want 1", stats.Connections)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	g := newGuard(4, 8)
	mustPolicy(t, g, []string{"example.com"})
	mustSNI(t, g, "conn-a", "example.com")
	if decision := mustCheck(t, g, "conn-a", authorityRequest("example.com", "/")); !decision.Allowed {
		t.Fatalf("check before restore = %+v, want allowed", decision)
	}
	before := g.Stats()
	policyBefore := g.PolicyHosts()
	for _, payload := range [][]byte{nil, []byte("not-a-snapshot"), []byte("{}")} {
		if err := g.Restore(payload); !errors.Is(err, impl.ErrBadSnapshot) {
			t.Fatalf("Restore(%q) error = %v, want ErrBadSnapshot", string(payload), err)
		}
	}
	if after := g.Stats(); after != before {
		t.Fatalf("stats after failed restore = %+v, want %+v", after, before)
	}
	policyAfter := g.PolicyHosts()
	if len(policyAfter) != len(policyBefore) || policyAfter[0] != policyBefore[0] {
		t.Fatalf("policy after failed restore = %v, want %v", policyAfter, policyBefore)
	}
	if state, ok := g.LookupConnection("conn-a"); !ok || state.SNI != "example.com" {
		t.Fatalf("connection after failed restore = %+v/%v, want example.com", state, ok)
	}
	if decision := mustCheck(t, g, "conn-a", authorityRequest("example.com", "/")); !decision.Allowed {
		t.Fatalf("check after failed restore = %+v, want allowed", decision)
	}
}
