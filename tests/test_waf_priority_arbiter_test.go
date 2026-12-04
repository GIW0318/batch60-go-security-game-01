package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch60-go-safety-vuln-04"
)

func newWaf(max int) *impl.WafPriorityArbiter {
	return impl.NewWafPriorityArbiter(impl.WafConfig{MaxRules: max})
}

func mustRule(t *testing.T, a *impl.WafPriorityArbiter, rule impl.Rule) {
	t.Helper()
	if err := a.AddRule(rule); err != nil {
		t.Fatalf("AddRule(%q) failed: %v", rule.ID, err)
	}
}

func blockRule(id string, priority int, path string, score int) impl.Rule {
	return impl.Rule{ID: id, Priority: priority, Action: impl.ActionBlock, PathPrefix: path, Score: score}
}

func TestAddRuleValidatesFields(t *testing.T) {
	a := newWaf(8)
	cases := []impl.Rule{
		{ID: " ", Priority: 1, Action: impl.ActionBlock, PathPrefix: "/api"},
		{ID: "r1", Priority: 0, Action: impl.ActionBlock, PathPrefix: "/api"},
		{ID: "r1", Priority: 1, Action: impl.RuleAction("drop"), PathPrefix: "/api"},
		{ID: "r1", Priority: 1, Action: impl.ActionBlock},
		{ID: "r1", Priority: 1, Action: impl.ActionBlock, PathPrefix: "/api", Score: -1},
	}
	for i, rule := range cases {
		if err := a.AddRule(rule); !errors.Is(err, impl.ErrInvalidRule) {
			t.Fatalf("case %d error = %v, want ErrInvalidRule", i, err)
		}
	}
	if stats := a.Stats(); stats.Rules != 0 {
		t.Fatalf("stats after rejected rules = %+v, want no rules", stats)
	}
}

func TestAddRuleRejectsDuplicatesAndBudget(t *testing.T) {
	a := newWaf(2)
	mustRule(t, a, blockRule("r1", 5, "/api", 1))
	if err := a.AddRule(blockRule("r1", 9, "/other", 2)); !errors.Is(err, impl.ErrRuleExists) {
		t.Fatalf("duplicate rule error = %v, want ErrRuleExists", err)
	}
	mustRule(t, a, blockRule("r2", 1, "/other", 1))
	if err := a.AddRule(blockRule("r3", 1, "/third", 1)); !errors.Is(err, impl.ErrRuleBudget) {
		t.Fatalf("third rule error = %v, want ErrRuleBudget", err)
	}
	if err := a.RemoveRule("r1"); err != nil {
		t.Fatalf("RemoveRule failed: %v", err)
	}
	mustRule(t, a, blockRule("r3", 1, "/third", 1))
}

func TestRemoveRule(t *testing.T) {
	a := newWaf(8)
	if err := a.RemoveRule("ghost"); !errors.Is(err, impl.ErrRuleNotFound) {
		t.Fatalf("unknown removal error = %v, want ErrRuleNotFound", err)
	}
	mustRule(t, a, blockRule("r1", 5, "/api", 2))
	if err := a.RemoveRule("r1"); err != nil {
		t.Fatalf("RemoveRule failed: %v", err)
	}
	if _, ok := a.Lookup("r1"); ok {
		t.Fatal("removed rule is still visible")
	}
	stats := a.Stats()
	if stats.Rules != 0 || stats.Removed != 1 {
		t.Fatalf("stats after removal = %+v, want no rules and one removal", stats)
	}
}

func TestRulesSortedByPriority(t *testing.T) {
	a := newWaf(8)
	mustRule(t, a, blockRule("r-low", 1, "/low", 1))
	mustRule(t, a, blockRule("r-mid", 5, "/mid", 1))
	mustRule(t, a, blockRule("r-high", 9, "/high", 1))
	got := a.Rules()
	want := []string{"r-high", "r-mid", "r-low"}
	if len(got) != len(want) {
		t.Fatalf("rules = %d, want %d", len(got), len(want))
	}
	for i, id := range want {
		if got[i].ID != id {
			t.Fatalf("rule[%d] = %q, want %q", i, got[i].ID, id)
		}
	}
}

func TestEvaluateWithoutMatchPasses(t *testing.T) {
	a := newWaf(8)
	mustRule(t, a, blockRule("r1", 5, "/admin", 9))
	got, err := a.Evaluate(impl.WafRequest{Method: "GET", Path: "/public"})
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if got.Action != impl.ActionPass || got.RuleID != "" || got.Score != 0 || len(got.Matched) != 0 {
		t.Fatalf("decision = %+v, want pass with no score and no matches", got)
	}
	stats := a.Stats()
	if stats.Evaluated != 1 || stats.Passed != 1 || stats.Blocked != 0 {
		t.Fatalf("stats after pass = %+v, want one evaluated and one passed", stats)
	}
}

func TestEvaluateMatchesPathPrefix(t *testing.T) {
	a := newWaf(8)
	mustRule(t, a, blockRule("r1", 5, "/admin", 7))
	got, err := a.Evaluate(impl.WafRequest{Method: "GET", Path: "/admin/users"})
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if got.Action != impl.ActionBlock || got.RuleID != "r1" || got.Priority != 5 || got.Score != 7 {
		t.Fatalf("decision = %+v, want block from r1 with priority 5 and score 7", got)
	}
	if !reflect.DeepEqual(got.Matched, []string{"r1"}) {
		t.Fatalf("matched = %v, want [r1]", got.Matched)
	}
}

func TestEvaluateRequiresAllConfiguredMatchers(t *testing.T) {
	a := newWaf(8)
	mustRule(t, a, impl.Rule{ID: "r1", Priority: 3, Action: impl.ActionBlock, PathPrefix: "/admin", BodyContains: "union select", Score: 4})
	partial, err := a.Evaluate(impl.WafRequest{Path: "/admin/users", Body: "select * from users"})
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if partial.Action != impl.ActionPass {
		t.Fatalf("partial match action = %q, want pass", partial.Action)
	}
	full, err := a.Evaluate(impl.WafRequest{Path: "/admin/users", Body: "id=1 union select password"})
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if full.Action != impl.ActionBlock || full.RuleID != "r1" {
		t.Fatalf("full match decision = %+v, want block from r1", full)
	}
}

func TestEvaluatePicksHighestPriorityBlock(t *testing.T) {
	a := newWaf(8)
	mustRule(t, a, blockRule("r-low", 1, "/api", 2))
	mustRule(t, a, blockRule("r-high", 9, "/api", 3))
	got, err := a.Evaluate(impl.WafRequest{Path: "/api/orders"})
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if got.Action != impl.ActionBlock || got.RuleID != "r-high" || got.Priority != 9 {
		t.Fatalf("decision = %+v, want block from r-high", got)
	}
}

func TestEvaluateReportsAnomalyScore(t *testing.T) {
	a := newWaf(8)
	mustRule(t, a, impl.Rule{ID: "r1", Priority: 5, Action: impl.ActionLog, PathPrefix: "/api", Score: 3})
	mustRule(t, a, impl.Rule{ID: "r2", Priority: 3, Action: impl.ActionLog, PathPrefix: "/api", Score: 4})
	got, err := a.Evaluate(impl.WafRequest{Path: "/api/items"})
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if got.Action != impl.ActionLog || got.RuleID != "r1" || got.Score != 7 {
		t.Fatalf("decision = %+v, want log from r1 with score 7", got)
	}
	if !reflect.DeepEqual(got.Matched, []string{"r1", "r2"}) {
		t.Fatalf("matched = %v, want [r1 r2]", got.Matched)
	}
}

func TestEvaluateCountsActions(t *testing.T) {
	a := newWaf(8)
	mustRule(t, a, blockRule("r-block", 5, "/block", 1))
	mustRule(t, a, impl.Rule{ID: "r-allow", Priority: 5, Action: impl.ActionAllow, PathPrefix: "/allow"})
	mustRule(t, a, impl.Rule{ID: "r-log", Priority: 5, Action: impl.ActionLog, PathPrefix: "/log"})
	requests := []impl.WafRequest{
		{Path: "/block/x"},
		{Path: "/allow/x"},
		{Path: "/log/x"},
		{Path: "/other"},
	}
	for _, req := range requests {
		if _, err := a.Evaluate(req); err != nil {
			t.Fatalf("Evaluate(%q) failed: %v", req.Path, err)
		}
	}
	stats := a.Stats()
	if stats.Evaluated != 4 || stats.Blocked != 1 || stats.Allowed != 1 || stats.Logged != 1 || stats.Passed != 1 {
		t.Fatalf("stats = %+v, want one of each action and one pass", stats)
	}
}

func TestRemoveRuleChangesEvaluation(t *testing.T) {
	a := newWaf(8)
	mustRule(t, a, blockRule("r-high", 9, "/api", 2))
	mustRule(t, a, blockRule("r-low", 1, "/api", 1))
	first, err := a.Evaluate(impl.WafRequest{Path: "/api/x"})
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if first.RuleID != "r-high" {
		t.Fatalf("first decision = %+v, want r-high", first)
	}
	if err := a.RemoveRule("r-high"); err != nil {
		t.Fatalf("RemoveRule failed: %v", err)
	}
	second, err := a.Evaluate(impl.WafRequest{Path: "/api/x"})
	if err != nil {
		t.Fatalf("Evaluate after removal failed: %v", err)
	}
	if second.RuleID != "r-low" || second.Priority != 1 {
		t.Fatalf("second decision = %+v, want r-low", second)
	}
}

func TestLookupReturnsStoredRule(t *testing.T) {
	a := newWaf(8)
	rule := impl.Rule{ID: "r1", Priority: 4, Action: impl.ActionAllow, PathPrefix: "/health", BodyContains: "probe", Score: 2}
	mustRule(t, a, rule)
	got, ok := a.Lookup("r1")
	if !ok || !reflect.DeepEqual(got, rule) {
		t.Fatalf("Lookup = %+v/%v, want %+v", got, ok, rule)
	}
	if _, ok := a.Lookup("ghost"); ok {
		t.Fatal("Lookup found an unknown rule")
	}
	if stats := a.Stats(); stats.Rules != 1 {
		t.Fatalf("stats = %+v, want one rule", stats)
	}
}

func TestConcurrentEvaluateCountsExactly(t *testing.T) {
	a := newWaf(8)
	mustRule(t, a, blockRule("r1", 5, "/api", 3))
	const workers = 40
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := a.Evaluate(impl.WafRequest{Path: "/api/items"})
			if err != nil {
				errs <- err
				return
			}
			if got.Action != impl.ActionBlock {
				errs <- errors.New("unexpected action")
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent evaluation error = %v, want block", err)
	}
	stats := a.Stats()
	if stats.Evaluated != workers || stats.Blocked != workers || stats.Allowed != 0 || stats.Passed != 0 {
		t.Fatalf("stats after concurrent evaluation = %+v, want %d blocked", stats, workers)
	}
}

func TestSnapshotRestorePreservesRulesAndCounters(t *testing.T) {
	a := newWaf(8)
	mustRule(t, a, blockRule("r1", 5, "/api", 3))
	mustRule(t, a, impl.Rule{ID: "r2", Priority: 2, Action: impl.ActionLog, PathPrefix: "/api", Score: 2})
	first, err := a.Evaluate(impl.WafRequest{Path: "/api/items"})
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newWaf(8)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if !reflect.DeepEqual(a.Rules(), restored.Rules()) {
		t.Fatalf("restored rules = %+v, want %+v", restored.Rules(), a.Rules())
	}
	if a.Stats() != restored.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), a.Stats())
	}
	second, err := restored.Evaluate(impl.WafRequest{Path: "/api/items"})
	if err != nil {
		t.Fatalf("Evaluate after restore failed: %v", err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("restored decision = %+v, want %+v", second, first)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	a := newWaf(8)
	mustRule(t, a, blockRule("r1", 5, "/api", 3))
	if _, err := a.Evaluate(impl.WafRequest{Path: "/api/x"}); err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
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
	if _, ok := a.Lookup("r1"); !ok {
		t.Fatal("rule disappeared after bad restore")
	}
}
