package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch60-go-safety-net-11"
)

const axfrNow int64 = 2000

func newAxfrGuard(maxRules, maxPending int) *impl.AxfrAclGuard {
	g := impl.NewAxfrAclGuard(impl.AxfrAclConfig{MaxRules: maxRules, MaxPending: maxPending})
	g.SetNow(axfrNow)
	return g
}

func mustZone(t *testing.T, g *impl.AxfrAclGuard, zone string) {
	t.Helper()
	if err := g.AddZone(zone); err != nil {
		t.Fatalf("AddZone(%q) failed: %v", zone, err)
	}
}

func mustRule(t *testing.T, g *impl.AxfrAclGuard, id, zone, cidr string, allow bool) {
	t.Helper()
	if err := g.AddRule(impl.AxfrRule{ID: id, Zone: zone, CIDR: cidr, Allow: allow}); err != nil {
		t.Fatalf("AddRule(%q) failed: %v", id, err)
	}
}

func TestAddZoneNormalizesAndRejectsDuplicates(t *testing.T) {
	g := newAxfrGuard(8, 4)
	if err := g.AddZone(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank zone error = %v, want ErrInvalidRequest", err)
	}
	mustZone(t, g, " Example.COM. ")
	if err := g.AddZone("example.com"); !errors.Is(err, impl.ErrZoneExists) {
		t.Fatalf("duplicate zone error = %v, want ErrZoneExists", err)
	}
	if stats := g.Stats(); stats.Zones != 1 {
		t.Fatalf("zone count = %d, want 1", stats.Zones)
	}
	if err := g.RemoveZone("missing.example"); !errors.Is(err, impl.ErrZoneNotFound) {
		t.Fatalf("unknown zone removal error = %v, want ErrZoneNotFound", err)
	}
	if err := g.RemoveZone("example.com"); err != nil {
		t.Fatalf("RemoveZone failed: %v", err)
	}
	if _, err := g.Evaluate("example.com", "192.0.2.10"); !errors.Is(err, impl.ErrZoneNotFound) {
		t.Fatalf("evaluate removed zone error = %v, want ErrZoneNotFound", err)
	}
}

func TestAddRuleValidatesIdentityAndZone(t *testing.T) {
	g := newAxfrGuard(1, 4)
	mustZone(t, g, "example.com")
	mustZone(t, g, "other.example")
	if err := g.AddRule(impl.AxfrRule{Zone: "example.com", CIDR: "192.0.2.0/24", Allow: true}); !errors.Is(err, impl.ErrInvalidRule) {
		t.Fatalf("blank rule ID error = %v, want ErrInvalidRule", err)
	}
	if err := g.AddRule(impl.AxfrRule{ID: "r1", Zone: "missing.example", CIDR: "192.0.2.0/24", Allow: true}); !errors.Is(err, impl.ErrZoneNotFound) {
		t.Fatalf("unknown rule zone error = %v, want ErrZoneNotFound", err)
	}
	if err := g.AddRule(impl.AxfrRule{ID: "r1", Zone: "example.com", CIDR: "not-a-cidr", Allow: true}); !errors.Is(err, impl.ErrInvalidRule) {
		t.Fatalf("invalid cidr error = %v, want ErrInvalidRule", err)
	}
	mustRule(t, g, "r1", "example.com", "192.0.2.0/24", true)
	if err := g.AddRule(impl.AxfrRule{ID: "r1", Zone: "example.com", CIDR: "192.0.2.0/24", Allow: true}); !errors.Is(err, impl.ErrRuleExists) {
		t.Fatalf("duplicate rule error = %v, want ErrRuleExists", err)
	}
	if err := g.AddRule(impl.AxfrRule{ID: "r2", Zone: "other.example", CIDR: "192.0.2.0/24", Allow: true}); !errors.Is(err, impl.ErrRuleBudget) {
		t.Fatalf("rule budget error = %v, want ErrRuleBudget", err)
	}
}

func TestEvaluateDefaultsToDeny(t *testing.T) {
	g := newAxfrGuard(8, 4)
	mustZone(t, g, "example.com")
	decision, err := g.Evaluate("example.com", "192.0.2.10")
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if decision.Allowed || decision.RuleID != "" {
		t.Fatalf("default decision = %+v, want deny with no rule", decision)
	}
	if _, err := g.Evaluate("missing.example", "192.0.2.10"); !errors.Is(err, impl.ErrZoneNotFound) {
		t.Fatalf("unknown zone error = %v, want ErrZoneNotFound", err)
	}
	if _, err := g.Evaluate("example.com", "not-an-address"); !errors.Is(err, impl.ErrInvalidSource) {
		t.Fatalf("invalid source error = %v, want ErrInvalidSource", err)
	}
}

func TestEvaluateAllowsExplicitSubnet(t *testing.T) {
	g := newAxfrGuard(8, 4)
	mustZone(t, g, "example.com")
	mustRule(t, g, "allow-lab", "example.com", "10.0.0.0/24", true)
	decision, err := g.Evaluate("example.com", "10.0.0.7")
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if !decision.Allowed || decision.RuleID != "allow-lab" {
		t.Fatalf("allowed decision = %+v, want allow-lab", decision)
	}
	outsider, err := g.Evaluate("example.com", "10.0.1.7")
	if err != nil {
		t.Fatalf("Evaluate outsider failed: %v", err)
	}
	if outsider.Allowed || outsider.RuleID != "" {
		t.Fatalf("outsider decision = %+v, want deny", outsider)
	}
}

func TestEvaluateDenyOverridesAllow(t *testing.T) {
	g := newAxfrGuard(8, 4)
	mustZone(t, g, "example.com")
	mustRule(t, g, "allow-wide", "*", "10.0.0.0/8", true)
	mustRule(t, g, "deny-lab", "example.com", "10.1.0.0/16", false)
	decision, err := g.Evaluate("example.com", "10.1.2.3")
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if decision.Allowed || decision.RuleID != "deny-lab" {
		t.Fatalf("denied decision = %+v, want deny-lab", decision)
	}
	allowed, err := g.Evaluate("example.com", "10.2.3.4")
	if err != nil {
		t.Fatalf("Evaluate allowed failed: %v", err)
	}
	if !allowed.Allowed || allowed.RuleID != "allow-wide" {
		t.Fatalf("allowed decision = %+v, want allow-wide", allowed)
	}
}

func TestEvaluateWildcardZone(t *testing.T) {
	g := newAxfrGuard(8, 4)
	mustZone(t, g, "example.com")
	mustZone(t, g, "other.example")
	mustRule(t, g, "allow-fleet", "*", "192.168.0.0/16", true)
	for _, zone := range []string{"example.com", "other.example"} {
		decision, err := g.Evaluate(zone, "192.168.1.9")
		if err != nil {
			t.Fatalf("Evaluate(%q) failed: %v", zone, err)
		}
		if !decision.Allowed || decision.RuleID != "allow-fleet" {
			t.Fatalf("decision for %q = %+v, want allow-fleet", zone, decision)
		}
	}
	outsider, err := g.Evaluate("example.com", "192.169.0.1")
	if err != nil {
		t.Fatalf("Evaluate outsider failed: %v", err)
	}
	if outsider.Allowed {
		t.Fatalf("outsider decision = %+v, want deny", outsider)
	}
}

func TestEvaluateIPv6Rule(t *testing.T) {
	g := newAxfrGuard(8, 4)
	mustZone(t, g, "example.com")
	mustRule(t, g, "allow-v6", "example.com", "2001:db8::/32", true)
	decision, err := g.Evaluate("example.com", "2001:db8::1")
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if !decision.Allowed || decision.RuleID != "allow-v6" {
		t.Fatalf("ipv6 decision = %+v, want allow-v6", decision)
	}
	outsider, err := g.Evaluate("example.com", "2001:db9::1")
	if err != nil {
		t.Fatalf("Evaluate outsider failed: %v", err)
	}
	if outsider.Allowed {
		t.Fatalf("ipv6 outsider decision = %+v, want deny", outsider)
	}
}

func TestRemoveRuleRevokesPermission(t *testing.T) {
	g := newAxfrGuard(8, 4)
	mustZone(t, g, "example.com")
	mustRule(t, g, "allow-lab", "example.com", "10.0.0.0/24", true)
	if err := g.RemoveRule("allow-lab"); err != nil {
		t.Fatalf("RemoveRule failed: %v", err)
	}
	decision, err := g.Evaluate("example.com", "10.0.0.7")
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if decision.Allowed {
		t.Fatalf("decision after removal = %+v, want deny", decision)
	}
	if err := g.RemoveRule("allow-lab"); !errors.Is(err, impl.ErrRuleNotFound) {
		t.Fatalf("second removal error = %v, want ErrRuleNotFound", err)
	}
}

func TestBeginAndCompleteTransfer(t *testing.T) {
	g := newAxfrGuard(8, 4)
	mustZone(t, g, "example.com")
	mustRule(t, g, "allow-lab", "example.com", "10.0.0.0/24", true)
	transfer, err := g.Begin("example.com", "10.0.0.7")
	if err != nil {
		t.Fatalf("Begin failed: %v", err)
	}
	if transfer.ID == "" || transfer.State != impl.TransferPending {
		t.Fatalf("transfer = %+v, want a pending grant with an ID", transfer)
	}
	if transfer.Zone != "example.com" || transfer.Source != "10.0.0.7" {
		t.Fatalf("transfer identity = %+v, want example.com and 10.0.0.7", transfer)
	}
	if transfer.StartedAt != axfrNow || transfer.Revision < 1 {
		t.Fatalf("transfer clock/revision = %+v, want now and a revision", transfer)
	}
	stats := g.Stats()
	if stats.Pending != 1 || stats.Authorized != 1 || stats.Denied != 0 {
		t.Fatalf("stats after begin = %+v, want one pending and authorized", stats)
	}
	if err := g.Complete(transfer.ID); err != nil {
		t.Fatalf("Complete failed: %v", err)
	}
	stats = g.Stats()
	if stats.Pending != 0 || stats.Transferred != 1 {
		t.Fatalf("stats after complete = %+v, want zero pending and one transferred", stats)
	}
	if err := g.Complete(transfer.ID); err != nil {
		t.Fatalf("idempotent complete failed: %v", err)
	}
	if stats := g.Stats(); stats.Transferred != 1 {
		t.Fatalf("transferred count after idempotent complete = %d, want 1", stats.Transferred)
	}
}

func TestBeginDeniedDoesNotCreatePending(t *testing.T) {
	g := newAxfrGuard(8, 4)
	mustZone(t, g, "example.com")
	transfer, err := g.Begin("example.com", "10.0.0.7")
	if !errors.Is(err, impl.ErrTransferDenied) {
		t.Fatalf("denied begin error = %v, want ErrTransferDenied", err)
	}
	if transfer.State != impl.TransferDenied || transfer.ID != "" {
		t.Fatalf("denied transfer = %+v, want denied state without ID", transfer)
	}
	stats := g.Stats()
	if stats.Pending != 0 || stats.Authorized != 0 || stats.Denied != 1 {
		t.Fatalf("stats after denied begin = %+v, want one denial and no pending", stats)
	}
}

func TestTransferStateChecks(t *testing.T) {
	g := newAxfrGuard(8, 4)
	mustZone(t, g, "example.com")
	mustRule(t, g, "allow-lab", "example.com", "10.0.0.0/24", true)
	transfer, err := g.Begin("example.com", "10.0.0.7")
	if err != nil {
		t.Fatalf("Begin failed: %v", err)
	}
	if err := g.Abort(transfer.ID); err != nil {
		t.Fatalf("Abort failed: %v", err)
	}
	if stats := g.Stats(); stats.Pending != 0 || stats.Transferred != 0 {
		t.Fatalf("stats after abort = %+v, want no pending and no transfer", stats)
	}
	if err := g.Abort(transfer.ID); err != nil {
		t.Fatalf("idempotent abort failed: %v", err)
	}
	if err := g.Complete(transfer.ID); !errors.Is(err, impl.ErrTransferState) {
		t.Fatalf("complete after abort error = %v, want ErrTransferState", err)
	}
	if err := g.Complete("xfr-ghost"); !errors.Is(err, impl.ErrTransferNotFound) {
		t.Fatalf("unknown complete error = %v, want ErrTransferNotFound", err)
	}
	if err := g.Abort("xfr-ghost"); !errors.Is(err, impl.ErrTransferNotFound) {
		t.Fatalf("unknown abort error = %v, want ErrTransferNotFound", err)
	}
}

func TestPendingBudgetCapsGrants(t *testing.T) {
	g := newAxfrGuard(8, 2)
	mustZone(t, g, "example.com")
	mustRule(t, g, "allow-lab", "example.com", "10.0.0.0/24", true)
	first, err := g.Begin("example.com", "10.0.0.7")
	if err != nil {
		t.Fatalf("first Begin failed: %v", err)
	}
	if _, err := g.Begin("example.com", "10.0.0.8"); err != nil {
		t.Fatalf("second Begin failed: %v", err)
	}
	if _, err := g.Begin("example.com", "10.0.0.9"); !errors.Is(err, impl.ErrPendingBudget) {
		t.Fatalf("budget error = %v, want ErrPendingBudget", err)
	}
	if stats := g.Stats(); stats.Pending != 2 || stats.Authorized != 2 {
		t.Fatalf("stats at budget = %+v, want two pending", stats)
	}
	if err := g.Complete(first.ID); err != nil {
		t.Fatalf("Complete failed: %v", err)
	}
	if _, err := g.Begin("example.com", "10.0.0.9"); err != nil {
		t.Fatalf("Begin after freeing budget failed: %v", err)
	}
	if stats := g.Stats(); stats.Pending != 2 || stats.Authorized != 3 {
		t.Fatalf("stats after budget release = %+v, want two pending and three authorized", stats)
	}
}

func TestSnapshotRestorePreservesAclAndPending(t *testing.T) {
	g := newAxfrGuard(8, 4)
	mustZone(t, g, "example.com")
	mustRule(t, g, "allow-lab", "example.com", "10.0.0.0/24", true)
	transfer, err := g.Begin("example.com", "10.0.0.7")
	if err != nil {
		t.Fatalf("Begin failed: %v", err)
	}
	before := g.Stats()
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newAxfrGuard(8, 4)
	restored.SetNow(axfrNow + 500)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	decision, err := restored.Evaluate("example.com", "10.0.0.7")
	if err != nil || !decision.Allowed || decision.RuleID != "allow-lab" {
		t.Fatalf("restored decision = %+v/%v, want allow-lab", decision, err)
	}
	if restored.Stats() != before {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), before)
	}
	if err := restored.Complete(transfer.ID); err != nil {
		t.Fatalf("Complete after restore failed: %v", err)
	}
	if stats := restored.Stats(); stats.Transferred != 1 || stats.Pending != 0 {
		t.Fatalf("stats after restored complete = %+v, want one transferred", stats)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	g := newAxfrGuard(8, 4)
	mustZone(t, g, "example.com")
	mustRule(t, g, "allow-lab", "example.com", "10.0.0.0/24", true)
	transfer, err := g.Begin("example.com", "10.0.0.7")
	if err != nil {
		t.Fatalf("Begin failed: %v", err)
	}
	before := g.Stats()
	if err := g.Restore([]byte("not-an-acl-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if g.Stats() != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", g.Stats(), before)
	}
	if err := g.Complete(transfer.ID); err != nil {
		t.Fatalf("pending grant lost after bad restore: %v", err)
	}
}

func TestConcurrentBeginRespectsPendingBudget(t *testing.T) {
	g := newAxfrGuard(8, 5)
	mustZone(t, g, "example.com")
	mustRule(t, g, "allow-lab", "example.com", "10.0.0.0/24", true)

	const workers = 20
	var wg sync.WaitGroup
	results := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := g.Begin("example.com", "10.0.0.7")
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	granted := 0
	budgeted := 0
	for err := range results {
		switch {
		case err == nil:
			granted++
		case errors.Is(err, impl.ErrPendingBudget):
			budgeted++
		default:
			t.Fatalf("concurrent begin error = %v, want nil or ErrPendingBudget", err)
		}
	}
	if granted != 5 || budgeted != workers-5 {
		t.Fatalf("concurrent begin counts = %d/%d, want 5/%d", granted, budgeted, workers-5)
	}
	if stats := g.Stats(); stats.Pending != 5 || stats.Authorized != 5 {
		t.Fatalf("stats after concurrent begin = %+v, want five pending", stats)
	}
}
