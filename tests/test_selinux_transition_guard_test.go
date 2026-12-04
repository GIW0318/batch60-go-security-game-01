package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch60-go-safety-sys-11"
)

func newSelinuxGuard(maxDomains, maxRules, maxPending int) *impl.SelinuxTransitionGuard {
	return impl.NewSelinuxTransitionGuard(impl.SelinuxConfig{MaxDomains: maxDomains, MaxRules: maxRules, MaxPending: maxPending})
}

func mustDomain(t *testing.T, g *impl.SelinuxTransitionGuard, name string) {
	t.Helper()
	if err := g.DefineDomain(name); err != nil {
		t.Fatalf("DefineDomain(%q) failed: %v", name, err)
	}
}

func mustBoolean(t *testing.T, g *impl.SelinuxTransitionGuard, name string, value bool) {
	t.Helper()
	if err := g.DefineBoolean(name, value); err != nil {
		t.Fatalf("DefineBoolean(%q, %v) failed: %v", name, value, err)
	}
}

func mustAllow(t *testing.T, g *impl.SelinuxTransitionGuard, source, target string) {
	t.Helper()
	if err := g.Allow(source, target); err != nil {
		t.Fatalf("Allow(%q, %q) failed: %v", source, target, err)
	}
}

func mustBegin(t *testing.T, g *impl.SelinuxTransitionGuard, source, target string) impl.Transition {
	t.Helper()
	tr, err := g.Begin(source, target)
	if err != nil {
		t.Fatalf("Begin(%q, %q) failed: %v", source, target, err)
	}
	return tr
}

func TestDefineDomainValidatesAndEnforcesBudget(t *testing.T) {
	g := newSelinuxGuard(2, 8, 8)
	if err := g.DefineDomain(""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank domain error = %v, want ErrInvalidRequest", err)
	}
	if err := g.DefineDomain("bad name"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("spaced domain error = %v, want ErrInvalidRequest", err)
	}
	mustDomain(t, g, "alpha")
	if err := g.DefineDomain("alpha"); !errors.Is(err, impl.ErrDomainExists) {
		t.Fatalf("duplicate domain error = %v, want ErrDomainExists", err)
	}
	mustDomain(t, g, "beta")
	if err := g.DefineDomain("gamma"); !errors.Is(err, impl.ErrDomainBudget) {
		t.Fatalf("domain over budget error = %v, want ErrDomainBudget", err)
	}
	if stats := g.Stats(); stats.Domains != 2 {
		t.Fatalf("stats = %+v, want two domains", stats)
	}
}

func TestDefineBooleanAndSetBoolean(t *testing.T) {
	g := newSelinuxGuard(8, 8, 8)
	if err := g.DefineBoolean("", true); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank boolean error = %v, want ErrInvalidRequest", err)
	}
	mustBoolean(t, g, "gate", false)
	if err := g.DefineBoolean("gate", true); !errors.Is(err, impl.ErrBooleanExists) {
		t.Fatalf("duplicate boolean error = %v, want ErrBooleanExists", err)
	}
	if err := g.SetBoolean("missing", true); !errors.Is(err, impl.ErrBooleanNotFound) {
		t.Fatalf("unknown boolean error = %v, want ErrBooleanNotFound", err)
	}
	info, ok := g.Boolean("gate")
	if !ok || info.Value {
		t.Fatalf("Boolean(gate) = %+v/%v, want false", info, ok)
	}
	if err := g.SetBoolean("gate", true); err != nil {
		t.Fatalf("SetBoolean failed: %v", err)
	}
	info, ok = g.Boolean("gate")
	if !ok || !info.Value {
		t.Fatalf("Boolean(gate) = %+v/%v, want true", info, ok)
	}
	if _, ok := g.Boolean("missing"); ok {
		t.Fatal("Boolean reported an unknown boolean")
	}
}

func TestAllowValidatesDomainsAndDuplicates(t *testing.T) {
	g := newSelinuxGuard(8, 8, 8)
	if err := g.Allow("ghost", "alpha"); !errors.Is(err, impl.ErrUnknownDomain) {
		t.Fatalf("unknown source error = %v, want ErrUnknownDomain", err)
	}
	mustDomain(t, g, "alpha")
	mustDomain(t, g, "beta")
	if err := g.Allow("alpha", "alpha"); !errors.Is(err, impl.ErrSelfTransition) {
		t.Fatalf("self transition error = %v, want ErrSelfTransition", err)
	}
	mustAllow(t, g, "alpha", "beta")
	if err := g.Allow("alpha", "beta"); !errors.Is(err, impl.ErrRuleExists) {
		t.Fatalf("duplicate rule error = %v, want ErrRuleExists", err)
	}
	if stats := g.Stats(); stats.Rules != 1 {
		t.Fatalf("stats = %+v, want one rule", stats)
	}

	capped := newSelinuxGuard(8, 1, 8)
	mustDomain(t, capped, "alpha")
	mustDomain(t, capped, "beta")
	mustDomain(t, capped, "gamma")
	mustAllow(t, capped, "alpha", "beta")
	if err := capped.Allow("alpha", "gamma"); !errors.Is(err, impl.ErrRuleBudget) {
		t.Fatalf("rule over budget error = %v, want ErrRuleBudget", err)
	}
}

func TestAllowWhenRequiresBooleanAndGatesCheck(t *testing.T) {
	g := newSelinuxGuard(8, 8, 8)
	mustDomain(t, g, "alpha")
	mustDomain(t, g, "beta")
	if err := g.AllowWhen("alpha", "beta", "gate"); !errors.Is(err, impl.ErrBooleanNotFound) {
		t.Fatalf("unknown boolean rule error = %v, want ErrBooleanNotFound", err)
	}
	mustBoolean(t, g, "gate", true)
	if err := g.AllowWhen("alpha", "beta", "gate"); err != nil {
		t.Fatalf("AllowWhen failed: %v", err)
	}
	if err := g.Check("alpha", "beta"); err != nil {
		t.Fatalf("Check with true boolean failed: %v", err)
	}
	if err := g.SetBoolean("gate", false); err != nil {
		t.Fatalf("SetBoolean failed: %v", err)
	}
	if err := g.Check("alpha", "beta"); !errors.Is(err, impl.ErrBooleanDenied) {
		t.Fatalf("Check with false boolean error = %v, want ErrBooleanDenied", err)
	}
	if err := g.SetBoolean("gate", true); err != nil {
		t.Fatalf("SetBoolean failed: %v", err)
	}
	if err := g.Check("alpha", "beta"); err != nil {
		t.Fatalf("Check after re-enable failed: %v", err)
	}
	if err := g.Allow("alpha", "beta"); !errors.Is(err, impl.ErrRuleExists) {
		t.Fatalf("unconditional rule over conditional error = %v, want ErrRuleExists", err)
	}
}

func TestCheckAllowsUnconditionalRuleAndRejectsBadInput(t *testing.T) {
	g := newSelinuxGuard(8, 8, 8)
	mustDomain(t, g, "alpha")
	mustDomain(t, g, "beta")
	mustAllow(t, g, "alpha", "beta")
	if err := g.Check("alpha", "beta"); err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if err := g.Check("alpha", "ghost"); !errors.Is(err, impl.ErrUnknownDomain) {
		t.Fatalf("unknown target error = %v, want ErrUnknownDomain", err)
	}
	if err := g.Check("ghost", "beta"); !errors.Is(err, impl.ErrUnknownDomain) {
		t.Fatalf("unknown source error = %v, want ErrUnknownDomain", err)
	}
	if err := g.Check("beta", "beta"); !errors.Is(err, impl.ErrSelfTransition) {
		t.Fatalf("self check error = %v, want ErrSelfTransition", err)
	}
}

func TestBeginCreatesPendingTransition(t *testing.T) {
	g := newSelinuxGuard(8, 8, 8)
	mustDomain(t, g, "alpha")
	mustDomain(t, g, "beta")
	mustAllow(t, g, "alpha", "beta")
	tr := mustBegin(t, g, "alpha", "beta")
	if tr.ID == "" || tr.State != impl.TransitionPending || tr.Source != "alpha" || tr.Target != "beta" {
		t.Fatalf("transition = %+v, want a pending alpha to beta transition", tr)
	}
	if tr.Seq != 1 {
		t.Fatalf("sequence = %d, want 1", tr.Seq)
	}
	if stats := g.Stats(); stats.Pending != 1 || stats.Committed != 0 {
		t.Fatalf("stats = %+v, want one pending transition", stats)
	}
}

func TestBeginEnforcesPendingBudget(t *testing.T) {
	g := newSelinuxGuard(8, 8, 1)
	mustDomain(t, g, "alpha")
	mustDomain(t, g, "beta")
	mustAllow(t, g, "alpha", "beta")
	first := mustBegin(t, g, "alpha", "beta")
	if _, err := g.Begin("alpha", "beta"); !errors.Is(err, impl.ErrPendingBudget) {
		t.Fatalf("second begin error = %v, want ErrPendingBudget", err)
	}
	if stats := g.Stats(); stats.Pending != 1 {
		t.Fatalf("stats = %+v, want one pending transition", stats)
	}
	if err := g.Abort(first.ID); err != nil {
		t.Fatalf("Abort failed: %v", err)
	}
	mustBegin(t, g, "alpha", "beta")
	if stats := g.Stats(); stats.Pending != 1 || stats.Aborted != 1 {
		t.Fatalf("stats after abort and begin = %+v, want one pending and one aborted", stats)
	}
}

func TestCommitCompletesPendingTransition(t *testing.T) {
	g := newSelinuxGuard(8, 8, 8)
	mustDomain(t, g, "alpha")
	mustDomain(t, g, "beta")
	mustAllow(t, g, "alpha", "beta")
	tr := mustBegin(t, g, "alpha", "beta")
	committed, err := g.Commit(tr.ID)
	if err != nil {
		t.Fatalf("Commit failed: %v", err)
	}
	if committed.State != impl.TransitionCommitted {
		t.Fatalf("state = %q, want committed", committed.State)
	}
	if _, err := g.Commit(tr.ID); !errors.Is(err, impl.ErrAlreadyCommitted) {
		t.Fatalf("second commit error = %v, want ErrAlreadyCommitted", err)
	}
	if _, err := g.Commit("tr-ghost"); !errors.Is(err, impl.ErrTransitionNotFound) {
		t.Fatalf("unknown commit error = %v, want ErrTransitionNotFound", err)
	}
	if stats := g.Stats(); stats.Committed != 1 || stats.Pending != 0 {
		t.Fatalf("stats = %+v, want one committed and no pending", stats)
	}
}

func TestAbortOnlyPendingTransitions(t *testing.T) {
	g := newSelinuxGuard(8, 8, 8)
	mustDomain(t, g, "alpha")
	mustDomain(t, g, "beta")
	mustAllow(t, g, "alpha", "beta")
	pending := mustBegin(t, g, "alpha", "beta")
	if err := g.Abort(pending.ID); err != nil {
		t.Fatalf("Abort failed: %v", err)
	}
	if _, err := g.Commit(pending.ID); !errors.Is(err, impl.ErrTransitionAborted) {
		t.Fatalf("commit aborted error = %v, want ErrTransitionAborted", err)
	}
	if err := g.Abort(pending.ID); !errors.Is(err, impl.ErrTransitionNotPending) {
		t.Fatalf("second abort error = %v, want ErrTransitionNotPending", err)
	}
	if err := g.Abort("tr-ghost"); !errors.Is(err, impl.ErrTransitionNotFound) {
		t.Fatalf("unknown abort error = %v, want ErrTransitionNotFound", err)
	}
	committed := mustBegin(t, g, "alpha", "beta")
	if _, err := g.Commit(committed.ID); err != nil {
		t.Fatalf("Commit failed: %v", err)
	}
	if err := g.Abort(committed.ID); !errors.Is(err, impl.ErrTransitionNotPending) {
		t.Fatalf("abort committed error = %v, want ErrTransitionNotPending", err)
	}
}

func TestConcurrentCommitHasOneWinner(t *testing.T) {
	g := newSelinuxGuard(8, 8, 8)
	mustDomain(t, g, "alpha")
	mustDomain(t, g, "beta")
	mustAllow(t, g, "alpha", "beta")
	tr := mustBegin(t, g, "alpha", "beta")

	const workers = 32
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := g.Commit(tr.ID)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	success, already := 0, 0
	for err := range errs {
		switch {
		case err == nil:
			success++
		case errors.Is(err, impl.ErrAlreadyCommitted):
			already++
		default:
			t.Fatalf("concurrent commit error = %v, want nil or ErrAlreadyCommitted", err)
		}
	}
	if success != 1 || already != workers-1 {
		t.Fatalf("commit outcomes = %d success / %d already, want 1/%d", success, already, workers-1)
	}
	if stats := g.Stats(); stats.Committed != 1 || stats.Pending != 0 {
		t.Fatalf("stats after concurrent commit = %+v, want one committed", stats)
	}
}

func TestSnapshotRestorePreservesRulesAndTransitions(t *testing.T) {
	g := newSelinuxGuard(8, 8, 8)
	mustDomain(t, g, "alpha")
	mustDomain(t, g, "beta")
	mustBoolean(t, g, "gate", true)
	if err := g.AllowWhen("alpha", "beta", "gate"); err != nil {
		t.Fatalf("AllowWhen failed: %v", err)
	}
	mustAllow(t, g, "beta", "alpha")
	first := mustBegin(t, g, "alpha", "beta")
	if _, err := g.Commit(first.ID); err != nil {
		t.Fatalf("Commit failed: %v", err)
	}
	pending := mustBegin(t, g, "beta", "alpha")
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newSelinuxGuard(8, 8, 8)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Stats() != g.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), g.Stats())
	}
	if err := restored.Check("alpha", "beta"); err != nil {
		t.Fatalf("restored conditional rule failed: %v", err)
	}
	if _, err := restored.Commit(pending.ID); err != nil {
		t.Fatalf("commit restored pending transition failed: %v", err)
	}
	if _, err := restored.Commit(first.ID); !errors.Is(err, impl.ErrAlreadyCommitted) {
		t.Fatalf("commit restored committed transition error = %v, want ErrAlreadyCommitted", err)
	}
	info, ok := restored.Boolean("gate")
	if !ok || !info.Value {
		t.Fatalf("restored boolean = %+v/%v, want true", info, ok)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	g := newSelinuxGuard(8, 8, 8)
	mustDomain(t, g, "alpha")
	mustDomain(t, g, "beta")
	mustAllow(t, g, "alpha", "beta")
	tr := mustBegin(t, g, "alpha", "beta")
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
	if err := g.Check("alpha", "beta"); err != nil {
		t.Fatalf("rule after bad restore failed: %v", err)
	}
	if _, err := g.Commit(tr.ID); err != nil {
		t.Fatalf("pending transition after bad restore failed: %v", err)
	}
}

func TestStatsCountsTransitions(t *testing.T) {
	g := newSelinuxGuard(8, 8, 8)
	mustDomain(t, g, "alpha")
	mustDomain(t, g, "beta")
	mustDomain(t, g, "gamma")
	mustBoolean(t, g, "gate", true)
	mustBoolean(t, g, "audit", true)
	mustAllow(t, g, "alpha", "beta")
	if err := g.AllowWhen("beta", "gamma", "gate"); err != nil {
		t.Fatalf("AllowWhen failed: %v", err)
	}
	committed := mustBegin(t, g, "alpha", "beta")
	if _, err := g.Commit(committed.ID); err != nil {
		t.Fatalf("Commit failed: %v", err)
	}
	aborted := mustBegin(t, g, "beta", "gamma")
	if err := g.Abort(aborted.ID); err != nil {
		t.Fatalf("Abort failed: %v", err)
	}
	mustBegin(t, g, "alpha", "beta")
	if _, err := g.Commit(committed.ID); !errors.Is(err, impl.ErrAlreadyCommitted) {
		t.Fatalf("double commit error = %v, want ErrAlreadyCommitted", err)
	}
	stats := g.Stats()
	if stats.Domains != 3 || stats.Booleans != 2 || stats.Rules != 2 {
		t.Fatalf("rule stats = %+v, want three domains, two booleans and two rules", stats)
	}
	if stats.Pending != 1 || stats.Committed != 1 || stats.Aborted != 1 || stats.Denied != 0 {
		t.Fatalf("transition stats = %+v, want one pending, one committed and one aborted", stats)
	}
	if stats.Rejected != 1 {
		t.Fatalf("rejected count = %d, want 1", stats.Rejected)
	}
}

func TestDenyRemovesRule(t *testing.T) {
	g := newSelinuxGuard(8, 8, 8)
	mustDomain(t, g, "alpha")
	mustDomain(t, g, "beta")
	mustAllow(t, g, "alpha", "beta")
	if stats := g.Stats(); stats.Rules != 1 {
		t.Fatalf("rules before deny = %d, want 1", stats.Rules)
	}
	if err := g.Deny("alpha", "beta"); err != nil {
		t.Fatalf("Deny failed: %v", err)
	}
	if stats := g.Stats(); stats.Rules != 0 {
		t.Fatalf("rules after deny = %d, want 0", stats.Rules)
	}
	if err := g.Deny("alpha", "beta"); !errors.Is(err, impl.ErrRuleNotFound) {
		t.Fatalf("second deny error = %v, want ErrRuleNotFound", err)
	}
	if err := g.Deny("ghost", "beta"); !errors.Is(err, impl.ErrUnknownDomain) {
		t.Fatalf("unknown deny domain error = %v, want ErrUnknownDomain", err)
	}
}

func TestBeginRejectsUnknownDomainAndSelf(t *testing.T) {
	g := newSelinuxGuard(8, 8, 8)
	mustDomain(t, g, "alpha")
	mustDomain(t, g, "beta")
	mustAllow(t, g, "alpha", "beta")
	if _, err := g.Begin("alpha", "ghost"); !errors.Is(err, impl.ErrUnknownDomain) {
		t.Fatalf("unknown begin target error = %v, want ErrUnknownDomain", err)
	}
	if _, err := g.Begin("beta", "beta"); !errors.Is(err, impl.ErrSelfTransition) {
		t.Fatalf("self begin error = %v, want ErrSelfTransition", err)
	}
	if stats := g.Stats(); stats.Pending != 0 {
		t.Fatalf("pending after rejected begins = %d, want 0", stats.Pending)
	}
}
