package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch60-go-safety-other-02"
)

func newAlgorithmGuard(max int) *impl.AlgorithmDeprecationGuard {
	return impl.NewAlgorithmDeprecationGuard(impl.Config{MaxAlgorithms: max})
}

func mustRegister(t *testing.T, g *impl.AlgorithmDeprecationGuard, spec impl.AlgorithmSpec) {
	t.Helper()
	if err := g.Register(spec); err != nil {
		t.Fatalf("Register(%+v) failed: %v", spec, err)
	}
}

func TestRegisterValidatesSpec(t *testing.T) {
	g := newAlgorithmGuard(8)
	if err := g.Register(impl.AlgorithmSpec{Name: " ", MinKeyBits: 256}); !errors.Is(err, impl.ErrInvalidSpec) {
		t.Fatalf("blank name error = %v, want ErrInvalidSpec", err)
	}
	if err := g.Register(impl.AlgorithmSpec{Name: "rsa", Aliases: []string{" "}, MinKeyBits: 2048}); !errors.Is(err, impl.ErrInvalidSpec) {
		t.Fatalf("blank alias error = %v, want ErrInvalidSpec", err)
	}
	if err := g.Register(impl.AlgorithmSpec{Name: "rsa", MinKeyBits: 0}); !errors.Is(err, impl.ErrInvalidSpec) {
		t.Fatalf("zero key floor error = %v, want ErrInvalidSpec", err)
	}
	mustRegister(t, g, impl.AlgorithmSpec{Name: "rsa", Aliases: []string{"sha1withrsa"}, MinKeyBits: 2048})
	policy, ok := g.Policy("rsa")
	if !ok || policy.Name != "rsa" || policy.MinKeyBits != 2048 || policy.State != impl.StateAllowed {
		t.Fatalf("policy = %+v/%v, want the allowed rsa policy", policy, ok)
	}
	if stats := g.Stats(); stats.Algorithms != 1 || stats.Aliases != 1 {
		t.Fatalf("stats = %+v, want one algorithm and one alias", stats)
	}
	if g.Config().MaxAlgorithms != 8 {
		t.Fatalf("Config = %+v, want MaxAlgorithms 8", g.Config())
	}
}

func TestRegisterRejectsDuplicateAndAliasConflicts(t *testing.T) {
	g := newAlgorithmGuard(8)
	mustRegister(t, g, impl.AlgorithmSpec{Name: "rsa", Aliases: []string{"sha1withrsa"}, MinKeyBits: 2048})
	if err := g.Register(impl.AlgorithmSpec{Name: "rsa", MinKeyBits: 2048}); !errors.Is(err, impl.ErrAlgorithmExists) {
		t.Fatalf("duplicate algorithm error = %v, want ErrAlgorithmExists", err)
	}
	if err := g.Register(impl.AlgorithmSpec{Name: "ecdsa", Aliases: []string{"rsa"}, MinKeyBits: 256}); !errors.Is(err, impl.ErrAliasConflict) {
		t.Fatalf("canonical alias conflict error = %v, want ErrAliasConflict", err)
	}
	if err := g.Register(impl.AlgorithmSpec{Name: "ed25519", Aliases: []string{"sha1withrsa"}, MinKeyBits: 256}); !errors.Is(err, impl.ErrAliasConflict) {
		t.Fatalf("shared alias conflict error = %v, want ErrAliasConflict", err)
	}
	if canonical, ok := g.Canonical("sha1withrsa"); !ok || canonical != "rsa" {
		t.Fatalf("Canonical = %q/%v, want rsa/true", canonical, ok)
	}
	if stats := g.Stats(); stats.Algorithms != 1 || stats.Aliases != 1 {
		t.Fatalf("stats = %+v, want no partial registration", stats)
	}
}

func TestRegisterRespectsAlgorithmBudget(t *testing.T) {
	g := newAlgorithmGuard(2)
	mustRegister(t, g, impl.AlgorithmSpec{Name: "rsa", MinKeyBits: 2048})
	mustRegister(t, g, impl.AlgorithmSpec{Name: "ecdsa", MinKeyBits: 256})
	if err := g.Register(impl.AlgorithmSpec{Name: "ed25519", MinKeyBits: 256}); !errors.Is(err, impl.ErrAlgorithmBudget) {
		t.Fatalf("budget error = %v, want ErrAlgorithmBudget", err)
	}
	if stats := g.Stats(); stats.Algorithms != 2 {
		t.Fatalf("algorithm count = %d, want 2", stats.Algorithms)
	}
}

func TestCanonicalResolvesAliases(t *testing.T) {
	g := newAlgorithmGuard(8)
	mustRegister(t, g, impl.AlgorithmSpec{Name: "rsa", Aliases: []string{"sha1withrsa", "rsa-legacy"}, MinKeyBits: 2048})
	for _, name := range []string{"rsa", "sha1withrsa", "rsa-legacy"} {
		canonical, ok := g.Canonical(name)
		if !ok || canonical != "rsa" {
			t.Fatalf("Canonical(%q) = %q/%v, want rsa/true", name, canonical, ok)
		}
	}
	if canonical, ok := g.Canonical("RSA"); ok || canonical != "" {
		t.Fatalf("case-sensitive lookup = %q/%v, want empty/false", canonical, ok)
	}
	if _, ok := g.Canonical("ghost"); ok {
		t.Fatal("Canonical reported an unknown algorithm")
	}
}

func TestDeprecateMovesToDeprecated(t *testing.T) {
	g := newAlgorithmGuard(8)
	mustRegister(t, g, impl.AlgorithmSpec{Name: "rsa", MinKeyBits: 2048})
	if err := g.Deprecate("rsa"); err != nil {
		t.Fatalf("Deprecate failed: %v", err)
	}
	state, ok := g.Status("rsa")
	if !ok || state != impl.StateDeprecated {
		t.Fatalf("status = %v/%v, want StateDeprecated", state, ok)
	}
	if err := g.Deprecate("rsa"); err != nil {
		t.Fatalf("repeated Deprecate failed: %v", err)
	}
	policy, ok := g.Policy("rsa")
	if !ok || policy.State != impl.StateDeprecated {
		t.Fatalf("policy = %+v/%v, want deprecated", policy, ok)
	}
	if stats := g.Stats(); stats.Deprecated != 1 {
		t.Fatalf("deprecated count = %d, want 1", stats.Deprecated)
	}
}

func TestDeprecateUnknownAlgorithm(t *testing.T) {
	g := newAlgorithmGuard(8)
	if err := g.Deprecate("ghost"); !errors.Is(err, impl.ErrAlgorithmUnknown) {
		t.Fatalf("unknown deprecate error = %v, want ErrAlgorithmUnknown", err)
	}
	if err := g.Block("ghost"); !errors.Is(err, impl.ErrAlgorithmUnknown) {
		t.Fatalf("unknown block error = %v, want ErrAlgorithmUnknown", err)
	}
	if _, ok := g.Status("ghost"); ok {
		t.Fatal("Status reported an unknown algorithm")
	}
	if stats := g.Stats(); stats.Rejected != 2 {
		t.Fatalf("rejection count = %d, want 2", stats.Rejected)
	}
}

func TestBlockRequiresDeprecated(t *testing.T) {
	g := newAlgorithmGuard(8)
	mustRegister(t, g, impl.AlgorithmSpec{Name: "rsa", MinKeyBits: 2048})
	if err := g.Block("rsa"); !errors.Is(err, impl.ErrInvalidTransition) {
		t.Fatalf("direct block error = %v, want ErrInvalidTransition", err)
	}
	if state, ok := g.Status("rsa"); !ok || state != impl.StateAllowed {
		t.Fatalf("status after rejected block = %v/%v, want StateAllowed", state, ok)
	}
	if err := g.Deprecate("rsa"); err != nil {
		t.Fatalf("Deprecate failed: %v", err)
	}
	if err := g.Block("rsa"); err != nil {
		t.Fatalf("Block after deprecate failed: %v", err)
	}
	if state, ok := g.Status("rsa"); !ok || state != impl.StateBlocked {
		t.Fatalf("status = %v/%v, want StateBlocked", state, ok)
	}
}

func TestBlockMovesToBlocked(t *testing.T) {
	g := newAlgorithmGuard(8)
	mustRegister(t, g, impl.AlgorithmSpec{Name: "rsa", Aliases: []string{"rsa-legacy"}, MinKeyBits: 2048})
	if err := g.Deprecate("rsa"); err != nil {
		t.Fatalf("Deprecate failed: %v", err)
	}
	if err := g.Block("rsa-legacy"); err != nil {
		t.Fatalf("Block by alias failed: %v", err)
	}
	if state, ok := g.Status("rsa-legacy"); !ok || state != impl.StateBlocked {
		t.Fatalf("status by alias = %v/%v, want StateBlocked", state, ok)
	}
	policy, ok := g.Policy("rsa-legacy")
	if !ok || policy.Name != "rsa" || policy.State != impl.StateBlocked || len(policy.Aliases) != 1 || policy.Aliases[0] != "rsa-legacy" {
		t.Fatalf("policy = %+v/%v, want blocked rsa with one alias", policy, ok)
	}
	if err := g.Block("rsa"); !errors.Is(err, impl.ErrAlreadyBlocked) {
		t.Fatalf("repeated block error = %v, want ErrAlreadyBlocked", err)
	}
	if stats := g.Stats(); stats.Blocked != 1 {
		t.Fatalf("blocked count = %d, want 1", stats.Blocked)
	}
}

func TestAuthorizeAllowsFreshAlgorithm(t *testing.T) {
	g := newAlgorithmGuard(8)
	mustRegister(t, g, impl.AlgorithmSpec{Name: "ed25519", Aliases: []string{"ed"}, MinKeyBits: 256})
	decision, err := g.Authorize("ed25519", 256)
	if err != nil {
		t.Fatalf("Authorize failed: %v", err)
	}
	if !decision.Allowed || decision.Algorithm != "ed25519" || decision.Requested != "ed25519" || decision.KeyBits != 256 || decision.State != impl.StateAllowed {
		t.Fatalf("decision = %+v, want an allowed ed25519 request", decision)
	}
	decision, err = g.Authorize("ed", 300)
	if err != nil || !decision.Allowed || decision.Algorithm != "ed25519" || decision.Requested != "ed" {
		t.Fatalf("alias decision = %+v/%v, want an allowed alias request", decision, err)
	}
	if stats := g.Stats(); stats.Authorized != 2 || stats.Refused != 0 {
		t.Fatalf("stats = %+v, want two authorized decisions", stats)
	}
}

func TestAuthorizeRejectsUnknownAndBadKeyBits(t *testing.T) {
	g := newAlgorithmGuard(8)
	if _, err := g.Authorize("ghost", 256); !errors.Is(err, impl.ErrAlgorithmUnknown) {
		t.Fatalf("unknown authorize error = %v, want ErrAlgorithmUnknown", err)
	}
	mustRegister(t, g, impl.AlgorithmSpec{Name: "ed25519", MinKeyBits: 256})
	if _, err := g.Authorize("ed25519", 0); !errors.Is(err, impl.ErrInvalidKeyBits) {
		t.Fatalf("zero key bits error = %v, want ErrInvalidKeyBits", err)
	}
	if _, err := g.Authorize("ed25519", -1); !errors.Is(err, impl.ErrInvalidKeyBits) {
		t.Fatalf("negative key bits error = %v, want ErrInvalidKeyBits", err)
	}
	if stats := g.Stats(); stats.Refused != 3 || stats.Authorized != 0 {
		t.Fatalf("stats = %+v, want three refusals", stats)
	}
}

func TestAuthorizeRejectsDeprecatedAlgorithm(t *testing.T) {
	g := newAlgorithmGuard(8)
	mustRegister(t, g, impl.AlgorithmSpec{Name: "rsa", MinKeyBits: 2048})
	if err := g.Deprecate("rsa"); err != nil {
		t.Fatalf("Deprecate failed: %v", err)
	}
	if _, err := g.Authorize("rsa", 2048); !errors.Is(err, impl.ErrAlgorithmDeprecated) {
		t.Fatalf("deprecated authorize error = %v, want ErrAlgorithmDeprecated", err)
	}
	if _, err := g.Authorize("rsa", 4096); !errors.Is(err, impl.ErrAlgorithmDeprecated) {
		t.Fatalf("deprecated authorize with longer key error = %v, want ErrAlgorithmDeprecated", err)
	}
	if stats := g.Stats(); stats.Refused != 2 || stats.Authorized != 0 {
		t.Fatalf("stats = %+v, want two refusals", stats)
	}
}

func TestAuthorizeRejectsBlockedAlgorithm(t *testing.T) {
	g := newAlgorithmGuard(8)
	mustRegister(t, g, impl.AlgorithmSpec{Name: "rsa", MinKeyBits: 2048})
	if err := g.Deprecate("rsa"); err != nil {
		t.Fatalf("Deprecate failed: %v", err)
	}
	if err := g.Block("rsa"); err != nil {
		t.Fatalf("Block failed: %v", err)
	}
	if _, err := g.Authorize("rsa", 4096); !errors.Is(err, impl.ErrAlgorithmBlocked) {
		t.Fatalf("blocked authorize error = %v, want ErrAlgorithmBlocked", err)
	}
	if stats := g.Stats(); stats.Refused != 1 {
		t.Fatalf("refusal count = %d, want 1", stats.Refused)
	}
}

func TestAliasesAndStatsAreDeterministic(t *testing.T) {
	g := newAlgorithmGuard(8)
	mustRegister(t, g, impl.AlgorithmSpec{Name: "rsa", Aliases: []string{"rsa2", "rsa1"}, MinKeyBits: 2048})
	aliases := g.Aliases("rsa")
	if len(aliases) != 2 || aliases[0] != "rsa1" || aliases[1] != "rsa2" {
		t.Fatalf("aliases = %v, want [rsa1 rsa2]", aliases)
	}
	again := g.Aliases("rsa")
	if len(again) != len(aliases) || again[0] != aliases[0] || again[1] != aliases[1] {
		t.Fatalf("aliases are not deterministic: %v vs %v", aliases, again)
	}
	if stats := g.Stats(); stats.Algorithms != 1 || stats.Aliases != 2 {
		t.Fatalf("stats = %+v, want one algorithm and two aliases", stats)
	}
}

func TestConcurrentAuthorizeAndDeprecateIsAtomic(t *testing.T) {
	g := newAlgorithmGuard(8)
	mustRegister(t, g, impl.AlgorithmSpec{Name: "rsa", MinKeyBits: 2048})

	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	deprecateErr := make(chan error, 1)
	wg.Add(1)
	go func() {
		defer wg.Done()
		deprecateErr <- g.Deprecate("rsa")
	}()
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := g.Authorize("rsa", 2048)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	close(deprecateErr)
	if err := <-deprecateErr; err != nil {
		t.Fatalf("concurrent Deprecate failed: %v", err)
	}
	authorized := 0
	refused := 0
	for err := range errs {
		switch {
		case err == nil:
			authorized++
		case errors.Is(err, impl.ErrAlgorithmDeprecated):
			refused++
		default:
			t.Fatalf("unexpected concurrent error = %v", err)
		}
	}
	if authorized+refused != workers {
		t.Fatalf("decisions = %d authorized + %d refused, want %d total", authorized, refused, workers)
	}
	if state, ok := g.Status("rsa"); !ok || state != impl.StateDeprecated {
		t.Fatalf("final status = %v/%v, want StateDeprecated", state, ok)
	}
	if stats := g.Stats(); stats.Authorized != authorized || stats.Refused != refused {
		t.Fatalf("stats = %+v, want authorized=%d refused=%d", stats, authorized, refused)
	}
}

func TestSnapshotRestorePreservesPolicies(t *testing.T) {
	g := newAlgorithmGuard(8)
	mustRegister(t, g, impl.AlgorithmSpec{Name: "rsa", Aliases: []string{"rsa-legacy"}, MinKeyBits: 2048})
	mustRegister(t, g, impl.AlgorithmSpec{Name: "ecdsa", Aliases: []string{"ec"}, MinKeyBits: 256})
	if err := g.Deprecate("rsa"); err != nil {
		t.Fatalf("Deprecate failed: %v", err)
	}
	if err := g.Block("rsa-legacy"); err != nil {
		t.Fatalf("Block failed: %v", err)
	}
	if _, err := g.Authorize("ec", 256); err != nil {
		t.Fatalf("Authorize failed: %v", err)
	}
	before := g.Stats()
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newAlgorithmGuard(8)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Stats() != before {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), before)
	}
	if state, ok := restored.Status("rsa"); !ok || state != impl.StateBlocked {
		t.Fatalf("restored rsa status = %v/%v, want StateBlocked", state, ok)
	}
	if state, ok := restored.Status("ec"); !ok || state != impl.StateAllowed {
		t.Fatalf("restored ecdsa status = %v/%v, want StateAllowed", state, ok)
	}
	if _, err := restored.Authorize("rsa", 4096); !errors.Is(err, impl.ErrAlgorithmBlocked) {
		t.Fatalf("restored blocked authorize error = %v, want ErrAlgorithmBlocked", err)
	}
	if stats := restored.Stats(); stats.Refused != before.Refused+1 || stats.Authorized != before.Authorized {
		t.Fatalf("stats after restored refusal = %+v, want one more refusal than %+v", stats, before)
	}
	aliases := restored.Aliases("rsa")
	if len(aliases) != 1 || aliases[0] != "rsa-legacy" {
		t.Fatalf("restored aliases = %v, want [rsa-legacy]", aliases)
	}
	settled := restored.Stats()
	if err := restored.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := restored.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if after := restored.Stats(); after != settled {
		t.Fatalf("stats after rejected restore = %+v, want %+v", after, settled)
	}
}
