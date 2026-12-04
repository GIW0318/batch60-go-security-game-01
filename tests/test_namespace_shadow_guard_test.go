package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch60-go-safety-vuln-06"
)

func newShadowGuard(max int) *impl.NamespaceShadowGuard {
	return impl.NewNamespaceShadowGuard(impl.Config{MaxPackages: max})
}

func mustNamespace(t *testing.T, g *impl.NamespaceShadowGuard, path, owner string, official bool) {
	t.Helper()
	if err := g.RegisterNamespace(impl.NamespaceSpec{Path: path, Owner: owner, Official: official}); err != nil {
		t.Fatalf("RegisterNamespace(%q) failed: %v", path, err)
	}
}

func mustShadowPackage(t *testing.T, g *impl.NamespaceShadowGuard, spec impl.PackageSpec, want impl.PackageState) impl.Package {
	t.Helper()
	pkg, err := g.Publish(spec)
	if err != nil {
		t.Fatalf("Publish(%+v) failed: %v", spec, err)
	}
	if pkg.State != want {
		t.Fatalf("Publish(%+v) state = %v, want %v", spec, pkg.State, want)
	}
	return pkg
}

func TestRegisterNamespaceValidatesAndKeepsOwner(t *testing.T) {
	g := newShadowGuard(8)
	if err := g.RegisterNamespace(impl.NamespaceSpec{Path: " ", Owner: "corp", Official: true}); !errors.Is(err, impl.ErrInvalidNamespace) {
		t.Fatalf("blank path error = %v, want ErrInvalidNamespace", err)
	}
	if err := g.RegisterNamespace(impl.NamespaceSpec{Path: "/corp", Owner: "corp", Official: true}); !errors.Is(err, impl.ErrInvalidNamespace) {
		t.Fatalf("leading slash error = %v, want ErrInvalidNamespace", err)
	}
	if err := g.RegisterNamespace(impl.NamespaceSpec{Path: "corp//security", Owner: "corp", Official: true}); !errors.Is(err, impl.ErrInvalidNamespace) {
		t.Fatalf("double slash error = %v, want ErrInvalidNamespace", err)
	}
	if err := g.RegisterNamespace(impl.NamespaceSpec{Path: "corp/security", Owner: " ", Official: true}); !errors.Is(err, impl.ErrInvalidNamespace) {
		t.Fatalf("blank owner error = %v, want ErrInvalidNamespace", err)
	}
	mustNamespace(t, g, "corp/security", "corp", true)
	if err := g.RegisterNamespace(impl.NamespaceSpec{Path: "corp/security", Owner: "corp", Official: true}); err != nil {
		t.Fatalf("idempotent namespace registration failed: %v", err)
	}
	if err := g.RegisterNamespace(impl.NamespaceSpec{Path: "corp/security", Owner: "other", Official: true}); !errors.Is(err, impl.ErrNamespaceOwned) {
		t.Fatalf("foreign owner error = %v, want ErrNamespaceOwned", err)
	}
	owner, ok := g.NamespaceOwner("corp/security")
	if !ok || owner != "corp" {
		t.Fatalf("NamespaceOwner = %q/%v, want corp/true", owner, ok)
	}
	if _, ok := g.NamespaceOwner("corp/other"); ok {
		t.Fatal("NamespaceOwner reported an unregistered namespace")
	}
	if stats := g.Stats(); stats.OfficialNamespaces != 1 || stats.CommunityNamespaces != 0 {
		t.Fatalf("stats = %+v, want exactly one official namespace", stats)
	}
	namespaces := g.Namespaces()
	if len(namespaces) != 1 || namespaces[0] != "corp/security" {
		t.Fatalf("Namespaces = %v, want [corp/security]", namespaces)
	}
}

func TestPublishValidatesPackageSpec(t *testing.T) {
	g := newShadowGuard(8)
	mustNamespace(t, g, "corp/security", "corp", true)
	base := impl.PackageSpec{Namespace: "corp/security", Name: "core", Version: "1.2.3", Owner: "corp"}
	bad := base
	bad.Name = " "
	if _, err := g.Publish(bad); !errors.Is(err, impl.ErrInvalidPackage) {
		t.Fatalf("blank name error = %v, want ErrInvalidPackage", err)
	}
	bad = base
	bad.Owner = " "
	if _, err := g.Publish(bad); !errors.Is(err, impl.ErrInvalidPackage) {
		t.Fatalf("blank owner error = %v, want ErrInvalidPackage", err)
	}
	for _, version := range []string{"1.2", "1.2.x", "1..2", ""} {
		bad = base
		bad.Version = version
		if _, err := g.Publish(bad); !errors.Is(err, impl.ErrInvalidVersion) {
			t.Fatalf("version %q error = %v, want ErrInvalidVersion", version, err)
		}
	}
	bad = base
	bad.Namespace = "corp/missing"
	if _, err := g.Publish(bad); !errors.Is(err, impl.ErrNamespaceUnknown) {
		t.Fatalf("unknown namespace error = %v, want ErrNamespaceUnknown", err)
	}
	mustShadowPackage(t, g, base, impl.StateAllowed)
	if _, err := g.Publish(base); !errors.Is(err, impl.ErrPackageExists) {
		t.Fatalf("duplicate package error = %v, want ErrPackageExists", err)
	}
	if stats := g.Stats(); stats.Packages != 1 || stats.Allowed != 1 {
		t.Fatalf("stats = %+v, want one allowed package", stats)
	}
}

func TestPublishAndInspectAllowedPackage(t *testing.T) {
	g := newShadowGuard(8)
	mustNamespace(t, g, "corp/security", "corp", true)
	spec := impl.PackageSpec{Namespace: "corp/security", Name: "core", Version: "1.2.3", Owner: "corp"}
	pkg := mustShadowPackage(t, g, spec, impl.StateAllowed)
	if pkg.Namespace != "corp/security" || pkg.Name != "core" || pkg.Version != "1.2.3" || pkg.Owner != "corp" {
		t.Fatalf("published package = %+v, want the submitted identity", pkg)
	}
	found, ok := g.Inspect("corp/security/core", "1.2.3")
	if !ok || found.Name != "core" || found.State != impl.StateAllowed {
		t.Fatalf("Inspect = %+v/%v, want the allowed package", found, ok)
	}
	state, ok := g.StateOf("corp/security/core", "1.2.3")
	if !ok || state != impl.StateAllowed {
		t.Fatalf("StateOf = %v/%v, want StateAllowed", state, ok)
	}
	res, err := g.Resolve("corp/security/core", "1.2.3")
	if err != nil {
		t.Fatalf("Resolve allowed package failed: %v", err)
	}
	if res.Package.Name != "core" || res.Package.Version != "1.2.3" || res.Version != "1.2.3" {
		t.Fatalf("resolution = %+v, want core at 1.2.3", res)
	}
	if stats := g.Stats(); stats.Resolutions != 1 || stats.Refusals != 0 {
		t.Fatalf("stats = %+v, want one resolution and no refusal", stats)
	}
}

func TestPublishAtOfficialNamespaceIsShadowed(t *testing.T) {
	g := newShadowGuard(8)
	mustNamespace(t, g, "corp", "other", false)
	mustNamespace(t, g, "corp/security", "corp", true)
	spec := impl.PackageSpec{Namespace: "corp", Name: "security", Version: "9.9.9", Owner: "other"}
	mustShadowPackage(t, g, spec, impl.StateShadowed)
	state, ok := g.StateOf("corp/security", "9.9.9")
	if !ok || state != impl.StateShadowed {
		t.Fatalf("StateOf = %v/%v, want StateShadowed", state, ok)
	}
	if _, err := g.Resolve("corp/security", "9.9.9"); !errors.Is(err, impl.ErrShadowBlocked) {
		t.Fatalf("resolve shadowed package error = %v, want ErrShadowBlocked", err)
	}
	state, ok = g.StateOf("corp/security", "9.9.9")
	if !ok || state != impl.StateBlocked {
		t.Fatalf("state after resolve = %v/%v, want StateBlocked", state, ok)
	}
	if stats := g.Stats(); stats.Shadowed != 0 || stats.Blocked != 1 || stats.Refusals != 1 {
		t.Fatalf("stats = %+v, want zero shadowed, one blocked and one refusal", stats)
	}
}

func TestPublishAboveOfficialNamespaceIsShadowed(t *testing.T) {
	g := newShadowGuard(8)
	mustNamespace(t, g, "corp", "other", false)
	mustNamespace(t, g, "corp/security/hmac", "corp", true)
	spec := impl.PackageSpec{Namespace: "corp", Name: "security", Version: "1.0.0", Owner: "other"}
	mustShadowPackage(t, g, spec, impl.StateShadowed)
	if _, err := g.Resolve("corp/security/hmac", "1.0.0"); !errors.Is(err, impl.ErrShadowBlocked) {
		t.Fatalf("resolve below shadowing package error = %v, want ErrShadowBlocked", err)
	}
	if stats := g.Stats(); stats.Blocked != 1 || stats.Refusals != 1 {
		t.Fatalf("stats = %+v, want one blocked package and one refusal", stats)
	}
}

func TestPublishInsideOfficialNamespaceChecksOwner(t *testing.T) {
	g := newShadowGuard(8)
	mustNamespace(t, g, "corp/security", "corp", true)
	allowed := impl.PackageSpec{Namespace: "corp/security", Name: "core", Version: "1.0.0", Owner: "corp"}
	mustShadowPackage(t, g, allowed, impl.StateAllowed)
	intruder := impl.PackageSpec{Namespace: "corp/security", Name: "probe", Version: "1.0.0", Owner: "other"}
	mustShadowPackage(t, g, intruder, impl.StateShadowed)
	if stats := g.Stats(); stats.Packages != 2 || stats.Allowed != 1 || stats.Shadowed != 1 {
		t.Fatalf("stats = %+v, want one allowed and one shadowed package", stats)
	}
}

func TestOfficialNamespaceRegistrationShadowsExistingPackages(t *testing.T) {
	g := newShadowGuard(8)
	mustNamespace(t, g, "corp", "corp", false)
	mustNamespace(t, g, "corp/security", "corp", false)
	spec := impl.PackageSpec{Namespace: "corp", Name: "security", Version: "1.0.0", Owner: "corp"}
	mustShadowPackage(t, g, spec, impl.StateAllowed)
	mustNamespace(t, g, "corp/security", "corp", true)
	state, ok := g.StateOf("corp/security", "1.0.0")
	if !ok || state != impl.StateShadowed {
		t.Fatalf("state after official registration = %v/%v, want StateShadowed", state, ok)
	}
	if stats := g.Stats(); stats.OfficialNamespaces != 1 || stats.CommunityNamespaces != 1 || stats.Shadowed != 1 {
		t.Fatalf("stats = %+v, want one official, one community and one shadowed", stats)
	}
}

func TestResolvePrefersExactNamespace(t *testing.T) {
	g := newShadowGuard(8)
	mustNamespace(t, g, "corp", "alpha", false)
	mustNamespace(t, g, "corp/security", "beta", false)
	mustShadowPackage(t, g, impl.PackageSpec{Namespace: "corp", Name: "security", Version: "1.0.0", Owner: "alpha"}, impl.StateAllowed)
	mustShadowPackage(t, g, impl.PackageSpec{Namespace: "corp/security", Name: "hmac", Version: "2.0.0", Owner: "beta"}, impl.StateAllowed)
	res, err := g.Resolve("corp/security/hmac", "2.0.0")
	if err != nil {
		t.Fatalf("Resolve exact namespace failed: %v", err)
	}
	if res.Package.Namespace != "corp/security" || res.Package.Name != "hmac" {
		t.Fatalf("resolution = %+v, want the package of the exact namespace", res.Package)
	}
}

func TestResolveSelectsHighestVersion(t *testing.T) {
	g := newShadowGuard(8)
	mustNamespace(t, g, "corp/security", "corp", false)
	for _, version := range []string{"1.2.0", "1.10.0", "1.9.9"} {
		mustShadowPackage(t, g, impl.PackageSpec{Namespace: "corp/security", Name: "core", Version: version, Owner: "corp"}, impl.StateAllowed)
	}
	res, err := g.Resolve("corp/security/core", "")
	if err != nil {
		t.Fatalf("Resolve without version failed: %v", err)
	}
	if res.Package.Version != "1.10.0" {
		t.Fatalf("highest version = %q, want 1.10.0", res.Package.Version)
	}
	res, err = g.Resolve("corp/security/core", "1.9.9")
	if err != nil || res.Package.Version != "1.9.9" {
		t.Fatalf("pinned resolution = %+v/%v, want 1.9.9", res.Package, err)
	}
}

func TestResolveRejectsUnknownAndInvalid(t *testing.T) {
	g := newShadowGuard(8)
	mustNamespace(t, g, "corp/security", "corp", false)
	if _, err := g.Resolve("other/core", "1.0.0"); !errors.Is(err, impl.ErrNamespaceUnknown) {
		t.Fatalf("unknown namespace error = %v, want ErrNamespaceUnknown", err)
	}
	if _, err := g.Resolve("corp/security/core", "1.0.0"); !errors.Is(err, impl.ErrPackageNotFound) {
		t.Fatalf("missing package error = %v, want ErrPackageNotFound", err)
	}
	if _, err := g.Resolve(" ", "1.0.0"); !errors.Is(err, impl.ErrInvalidPackage) {
		t.Fatalf("blank path error = %v, want ErrInvalidPackage", err)
	}
	if _, err := g.Resolve("corp/security/core", "1.2"); !errors.Is(err, impl.ErrInvalidVersion) {
		t.Fatalf("bad version error = %v, want ErrInvalidVersion", err)
	}
	if stats := g.Stats(); stats.Resolutions != 0 {
		t.Fatalf("resolution count = %d, want 0", stats.Resolutions)
	}
}

func TestResolveBlocksShadowedPackage(t *testing.T) {
	g := newShadowGuard(8)
	mustNamespace(t, g, "corp", "other", false)
	mustNamespace(t, g, "corp/security", "corp", true)
	mustShadowPackage(t, g, impl.PackageSpec{Namespace: "corp", Name: "security", Version: "1.0.0", Owner: "other"}, impl.StateShadowed)
	if _, err := g.Resolve("corp/security", "1.0.0"); !errors.Is(err, impl.ErrShadowBlocked) {
		t.Fatalf("first shadowed resolve error = %v, want ErrShadowBlocked", err)
	}
	if _, err := g.Resolve("corp/security", "1.0.0"); !errors.Is(err, impl.ErrShadowBlocked) {
		t.Fatalf("second shadowed resolve error = %v, want ErrShadowBlocked", err)
	}
	if stats := g.Stats(); stats.Blocked != 1 || stats.Refusals != 2 {
		t.Fatalf("stats = %+v, want one blocked and two refusals", stats)
	}
}

func TestBlockIsPermanent(t *testing.T) {
	g := newShadowGuard(8)
	mustNamespace(t, g, "corp/security", "corp", true)
	mustShadowPackage(t, g, impl.PackageSpec{Namespace: "corp/security", Name: "core", Version: "1.0.0", Owner: "corp"}, impl.StateAllowed)
	if err := g.Block("corp/security/core", "1.0.0", "manual hold"); err != nil {
		t.Fatalf("Block failed: %v", err)
	}
	state, ok := g.StateOf("corp/security/core", "1.0.0")
	if !ok || state != impl.StateBlocked {
		t.Fatalf("StateOf = %v/%v, want StateBlocked", state, ok)
	}
	if _, err := g.Resolve("corp/security/core", "1.0.0"); !errors.Is(err, impl.ErrPackageBlocked) {
		t.Fatalf("resolve blocked package error = %v, want ErrPackageBlocked", err)
	}
	if err := g.Block("corp/security/core", "1.0.0", "again"); !errors.Is(err, impl.ErrAlreadyBlocked) {
		t.Fatalf("second block error = %v, want ErrAlreadyBlocked", err)
	}
	if err := g.Block("corp/security/core", "9.9.9", "missing"); !errors.Is(err, impl.ErrPackageNotFound) {
		t.Fatalf("block missing version error = %v, want ErrPackageNotFound", err)
	}
}

func TestPackageBudgetCapsRegistrations(t *testing.T) {
	g := newShadowGuard(2)
	mustNamespace(t, g, "corp/security", "corp", true)
	mustShadowPackage(t, g, impl.PackageSpec{Namespace: "corp/security", Name: "core", Version: "1.0.0", Owner: "corp"}, impl.StateAllowed)
	mustShadowPackage(t, g, impl.PackageSpec{Namespace: "corp/security", Name: "core", Version: "1.1.0", Owner: "corp"}, impl.StateAllowed)
	if _, err := g.Publish(impl.PackageSpec{Namespace: "corp/security", Name: "core", Version: "1.2.0", Owner: "corp"}); !errors.Is(err, impl.ErrPackageBudget) {
		t.Fatalf("budget error = %v, want ErrPackageBudget", err)
	}
	if stats := g.Stats(); stats.Packages != 2 {
		t.Fatalf("package count = %d, want 2", stats.Packages)
	}
}

func TestConcurrentResolveAndBlockAreAtomic(t *testing.T) {
	g := newShadowGuard(8)
	mustNamespace(t, g, "corp/security", "corp", true)
	mustShadowPackage(t, g, impl.PackageSpec{Namespace: "corp/security", Name: "core", Version: "1.0.0", Owner: "corp"}, impl.StateAllowed)

	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	blockErr := make(chan error, 1)
	wg.Add(1)
	go func() {
		defer wg.Done()
		blockErr <- g.Block("corp/security/core", "1.0.0", "concurrent hold")
	}()
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := g.Resolve("corp/security/core", "1.0.0")
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	close(blockErr)
	if err := <-blockErr; err != nil {
		t.Fatalf("concurrent Block failed: %v", err)
	}
	allowed := 0
	for err := range errs {
		switch {
		case err == nil:
			allowed++
		case errors.Is(err, impl.ErrPackageBlocked):
		default:
			t.Fatalf("unexpected concurrent error = %v", err)
		}
	}
	if state, ok := g.StateOf("corp/security/core", "1.0.0"); !ok || state != impl.StateBlocked {
		t.Fatalf("final state = %v/%v, want StateBlocked", state, ok)
	}
	if stats := g.Stats(); stats.Resolutions != allowed || stats.Refusals != workers-allowed {
		t.Fatalf("stats = %+v, want resolutions=%d refusals=%d", stats, allowed, workers-allowed)
	}
}

func TestSnapshotRestorePreservesGuard(t *testing.T) {
	g := newShadowGuard(8)
	mustNamespace(t, g, "corp", "other", false)
	mustNamespace(t, g, "corp/security", "corp", true)
	mustShadowPackage(t, g, impl.PackageSpec{Namespace: "corp/security", Name: "core", Version: "1.0.0", Owner: "corp"}, impl.StateAllowed)
	mustShadowPackage(t, g, impl.PackageSpec{Namespace: "corp", Name: "security", Version: "1.0.0", Owner: "other"}, impl.StateShadowed)
	if _, err := g.Resolve("corp/security", "1.0.0"); !errors.Is(err, impl.ErrShadowBlocked) {
		t.Fatalf("shadowed resolve error = %v, want ErrShadowBlocked", err)
	}
	if err := g.Block("corp/security/core", "1.0.0", "hold"); err != nil {
		t.Fatalf("Block failed: %v", err)
	}
	before := g.Stats()
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newShadowGuard(8)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Stats() != before {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), before)
	}
	if state, ok := restored.StateOf("corp/security/core", "1.0.0"); !ok || state != impl.StateBlocked {
		t.Fatalf("restored manual block = %v/%v, want StateBlocked", state, ok)
	}
	if state, ok := restored.StateOf("corp/security", "1.0.0"); !ok || state != impl.StateBlocked {
		t.Fatalf("restored shadow block = %v/%v, want StateBlocked", state, ok)
	}
	if owner, ok := restored.NamespaceOwner("corp/security"); !ok || owner != "corp" {
		t.Fatalf("restored namespace owner = %q/%v, want corp/true", owner, ok)
	}
	if err := restored.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := restored.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if after := restored.Stats(); after != before {
		t.Fatalf("stats after rejected restore = %+v, want %+v", after, before)
	}
}
