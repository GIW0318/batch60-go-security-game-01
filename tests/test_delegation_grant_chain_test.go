package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch60-go-safety-auth-12"
)

var delegationNow = time.Date(2026, 10, 7, 10, 20, 0, 0, time.UTC)

func newChain(maxDepth int) *impl.DelegationGrantChain {
	c := impl.NewDelegationGrantChain(impl.DelegationConfig{MaxDepth: maxDepth})
	c.SetNow(delegationNow)
	return c
}

func mustGrant(t *testing.T, c *impl.DelegationGrantChain, rootID, granteeID, scope string) impl.Delegation {
	t.Helper()
	g, err := c.Grant(rootID, granteeID, scope)
	if err != nil {
		t.Fatalf("Grant(%q, %q, %q) failed: %v", rootID, granteeID, scope, err)
	}
	return g
}

func mustDelegate(t *testing.T, c *impl.DelegationGrantChain, actorID, parentID, granteeID, scope string) impl.Delegation {
	t.Helper()
	g, err := c.Delegate(actorID, parentID, granteeID, scope)
	if err != nil {
		t.Fatalf("Delegate(%q, %q, %q, %q) failed: %v", actorID, parentID, granteeID, scope, err)
	}
	return g
}

func TestGrantValidatesAndCreatesRoot(t *testing.T) {
	c := newChain(3)
	if _, err := c.Grant("", "bob", "org/team"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank root error = %v, want ErrInvalidRequest", err)
	}
	if _, err := c.Grant("alice", " ", "org/team"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank grantee error = %v, want ErrInvalidRequest", err)
	}
	if _, err := c.Grant("alice", "alice", "org/team"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("self grant error = %v, want ErrInvalidRequest", err)
	}
	if _, err := c.Grant("alice", "bob", "org//team"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("invalid scope error = %v, want ErrInvalidRequest", err)
	}
	g := mustGrant(t, c, "alice", "bob", "org/team")
	if g.RootID != "alice" || g.GrantorID != "alice" || g.GranteeID != "bob" || g.Scope != "org/team" {
		t.Fatalf("root grant = %+v, want alice to bob on org/team", g)
	}
	if g.Depth != 0 || g.State != impl.DelegationStateGranted || g.ParentID != "" {
		t.Fatalf("root position = %+v, want depth 0 granted without parent", g)
	}
	if !g.CreatedAt.Equal(delegationNow) {
		t.Fatalf("created at = %v, want %v", g.CreatedAt, delegationNow)
	}
	if stats := c.Stats(); stats.Grants != 1 || stats.Active != 1 || stats.Roots != 1 {
		t.Fatalf("stats = %+v, want one active root", stats)
	}
}

func TestGrantIsIdempotentForSameTriple(t *testing.T) {
	c := newChain(3)
	first := mustGrant(t, c, "alice", "bob", "org/team")
	c.SetNow(delegationNow.Add(time.Hour))
	second := mustGrant(t, c, "alice", "bob", "org/team")
	if second.GrantID != first.GrantID {
		t.Fatalf("repeat grant id = %q, want %q", second.GrantID, first.GrantID)
	}
	if !second.CreatedAt.Equal(first.CreatedAt) {
		t.Fatalf("repeat created at = %v, want %v", second.CreatedAt, first.CreatedAt)
	}
	other := mustGrant(t, c, "alice", "bob", "org/team/docs")
	if other.GrantID == first.GrantID || other.Scope != "org/team/docs" {
		t.Fatalf("different scope grant = %+v, want a separate grant", other)
	}
	if stats := c.Stats(); stats.Grants != 2 || stats.Roots != 2 {
		t.Fatalf("stats = %+v, want two roots", stats)
	}
}

func TestDelegateCreatesNarrowedChild(t *testing.T) {
	c := newChain(3)
	root := mustGrant(t, c, "alice", "bob", "org/team")
	child := mustDelegate(t, c, "bob", root.GrantID, "carol", "org/team/docs")
	if child.GrantID == root.GrantID || child.ParentID != root.GrantID {
		t.Fatalf("child identity = %+v, want a new grant under %q", child, root.GrantID)
	}
	if child.RootID != "alice" || child.GrantorID != "bob" || child.GranteeID != "carol" {
		t.Fatalf("child parties = %+v, want alice/bob/carol", child)
	}
	if child.Depth != 1 || child.State != impl.DelegationStateGranted || child.Scope != "org/team/docs" {
		t.Fatalf("child position = %+v, want depth 1 granted on org/team/docs", child)
	}
	parent, ok := c.Lookup(root.GrantID)
	if !ok || parent.State != impl.DelegationStateDelegated {
		t.Fatalf("parent after delegation = %+v/%v, want delegated", parent, ok)
	}
	if stats := c.Stats(); stats.Grants != 2 || stats.Active != 2 || stats.Delegated != 1 || stats.Roots != 1 {
		t.Fatalf("stats = %+v, want two active grants and one delegated", stats)
	}
}

func TestDelegateRejectsBroadenedOrUnrelatedScope(t *testing.T) {
	c := newChain(3)
	root := mustGrant(t, c, "alice", "bob", "org/team")
	before := c.Stats()
	if _, err := c.Delegate("bob", root.GrantID, "carol", "org"); !errors.Is(err, impl.ErrScopeNotCovered) {
		t.Fatalf("broadened scope error = %v, want ErrScopeNotCovered", err)
	}
	if _, err := c.Delegate("bob", root.GrantID, "carol", "other/team"); !errors.Is(err, impl.ErrScopeNotCovered) {
		t.Fatalf("unrelated scope error = %v, want ErrScopeNotCovered", err)
	}
	if _, err := c.Delegate("bob", root.GrantID, "carol", ""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank scope error = %v, want ErrInvalidRequest", err)
	}
	if after := c.Stats(); after != before {
		t.Fatalf("stats after rejected delegation = %+v, want %+v", after, before)
	}
}

func TestDelegateEnforcesDepthLimit(t *testing.T) {
	c := newChain(1)
	root := mustGrant(t, c, "alice", "bob", "org/team")
	child := mustDelegate(t, c, "bob", root.GrantID, "carol", "org/team/docs")
	if child.Depth != 1 {
		t.Fatalf("child depth = %d, want 1", child.Depth)
	}
	if _, err := c.Delegate("carol", child.GrantID, "dave", "org/team/docs"); !errors.Is(err, impl.ErrDepthLimit) {
		t.Fatalf("depth limit error = %v, want ErrDepthLimit", err)
	}
	if stats := c.Stats(); stats.Grants != 2 {
		t.Fatalf("stats at depth limit = %+v, want two grants", stats)
	}
}

func TestDelegateIsIdempotent(t *testing.T) {
	c := newChain(3)
	root := mustGrant(t, c, "alice", "bob", "org/team")
	first := mustDelegate(t, c, "bob", root.GrantID, "carol", "org/team/docs")
	c.SetNow(delegationNow.Add(time.Hour))
	second := mustDelegate(t, c, "bob", root.GrantID, "carol", "org/team/docs")
	if second.GrantID != first.GrantID {
		t.Fatalf("repeat delegation id = %q, want %q", second.GrantID, first.GrantID)
	}
	if !second.CreatedAt.Equal(first.CreatedAt) {
		t.Fatalf("repeat delegation created at = %v, want %v", second.CreatedAt, first.CreatedAt)
	}
	other := mustDelegate(t, c, "bob", root.GrantID, "carol", "org/team/ops")
	if other.GrantID == first.GrantID {
		t.Fatal("a different scope reused the first delegation")
	}
	if stats := c.Stats(); stats.Grants != 3 || stats.Delegated != 1 {
		t.Fatalf("stats = %+v, want three grants and one delegated parent", stats)
	}
}

func TestDelegateRejectsUnknownOrRevokedParent(t *testing.T) {
	c := newChain(3)
	if _, err := c.Delegate("bob", "grant-missing", "carol", "org/team"); !errors.Is(err, impl.ErrGrantNotFound) {
		t.Fatalf("unknown parent error = %v, want ErrGrantNotFound", err)
	}
	if _, err := c.Delegate("", "grant-missing", "carol", "org/team"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank actor error = %v, want ErrInvalidRequest", err)
	}
	root := mustGrant(t, c, "alice", "bob", "org/team")
	child := mustDelegate(t, c, "bob", root.GrantID, "carol", "org/team/docs")
	if err := c.Revoke("bob", child.GrantID); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	if _, err := c.Delegate("carol", child.GrantID, "dave", "org/team/docs"); !errors.Is(err, impl.ErrGrantRevoked) {
		t.Fatalf("revoked parent error = %v, want ErrGrantRevoked", err)
	}
}

func TestAuthorizeChecksScopeAndState(t *testing.T) {
	c := newChain(3)
	root := mustGrant(t, c, "alice", "bob", "org/team")
	if err := c.Authorize(root.GrantID, "org/team"); err != nil {
		t.Fatalf("exact scope authorize failed: %v", err)
	}
	if err := c.Authorize(root.GrantID, "org/team/docs"); err != nil {
		t.Fatalf("narrower scope authorize failed: %v", err)
	}
	if err := c.Authorize(root.GrantID, "org"); !errors.Is(err, impl.ErrScopeNotCovered) {
		t.Fatalf("broad scope authorize error = %v, want ErrScopeNotCovered", err)
	}
	if err := c.Authorize("grant-missing", "org/team"); !errors.Is(err, impl.ErrGrantNotFound) {
		t.Fatalf("unknown grant authorize error = %v, want ErrGrantNotFound", err)
	}
	child := mustDelegate(t, c, "bob", root.GrantID, "carol", "org/team/docs")
	if err := c.Authorize(child.GrantID, "org/team/docs"); err != nil {
		t.Fatalf("child authorize failed: %v", err)
	}
	if err := c.Revoke("bob", child.GrantID); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	if err := c.Authorize(child.GrantID, "org/team/docs"); !errors.Is(err, impl.ErrGrantRevoked) {
		t.Fatalf("revoked authorize error = %v, want ErrGrantRevoked", err)
	}
}

func TestRevokeRequiresIssuerAndIsIdempotent(t *testing.T) {
	c := newChain(3)
	root := mustGrant(t, c, "alice", "bob", "org/team")
	child := mustDelegate(t, c, "bob", root.GrantID, "carol", "org/team/docs")
	if err := c.Revoke("carol", child.GrantID); !errors.Is(err, impl.ErrNotGrantIssuer) {
		t.Fatalf("grantee revoke error = %v, want ErrNotGrantIssuer", err)
	}
	if err := c.Revoke("alice", child.GrantID); !errors.Is(err, impl.ErrNotGrantIssuer) {
		t.Fatalf("non-issuer revoke error = %v, want ErrNotGrantIssuer", err)
	}
	if err := c.Revoke("bob", child.GrantID); err != nil {
		t.Fatalf("issuer revoke failed: %v", err)
	}
	if err := c.Revoke("bob", child.GrantID); err != nil {
		t.Fatalf("repeat revoke failed: %v", err)
	}
	rec, ok := c.Lookup(child.GrantID)
	if !ok || rec.State != impl.DelegationStateRevoked {
		t.Fatalf("revoked grant = %+v/%v, want revoked", rec, ok)
	}
	if stats := c.Stats(); stats.Revoked != 1 {
		t.Fatalf("stats = %+v, want one revoked grant", stats)
	}
}

func TestRevokeRootBlocksRoot(t *testing.T) {
	c := newChain(3)
	root := mustGrant(t, c, "alice", "bob", "org/team")
	if err := c.Revoke("alice", root.GrantID); err != nil {
		t.Fatalf("root revoke failed: %v", err)
	}
	if err := c.Authorize(root.GrantID, "org/team"); !errors.Is(err, impl.ErrGrantRevoked) {
		t.Fatalf("root authorize after revoke error = %v, want ErrGrantRevoked", err)
	}
	rec, ok := c.Lookup(root.GrantID)
	if !ok || rec.State != impl.DelegationStateRevoked {
		t.Fatalf("root after revoke = %+v/%v, want revoked", rec, ok)
	}
}

func TestChainReturnsAncestorOrder(t *testing.T) {
	c := newChain(3)
	root := mustGrant(t, c, "alice", "bob", "org/team")
	child := mustDelegate(t, c, "bob", root.GrantID, "carol", "org/team/docs")
	grand := mustDelegate(t, c, "carol", child.GrantID, "dave", "org/team/docs/api")
	path, err := c.Chain(grand.GrantID)
	if err != nil {
		t.Fatalf("Chain failed: %v", err)
	}
	if len(path) != 3 {
		t.Fatalf("chain length = %d, want 3", len(path))
	}
	if path[0].GrantID != root.GrantID || path[1].GrantID != child.GrantID || path[2].GrantID != grand.GrantID {
		t.Fatalf("chain order = %+v, want root, child, grand", path)
	}
	if path[0].Depth != 0 || path[1].Depth != 1 || path[2].Depth != 2 {
		t.Fatalf("chain depths = %d/%d/%d, want 0/1/2", path[0].Depth, path[1].Depth, path[2].Depth)
	}
	short, err := c.Chain(root.GrantID)
	if err != nil || len(short) != 1 || short[0].GrantID != root.GrantID {
		t.Fatalf("root chain = %+v/%v, want only the root", short, err)
	}
	if _, err := c.Chain("grant-missing"); !errors.Is(err, impl.ErrGrantNotFound) {
		t.Fatalf("unknown chain error = %v, want ErrGrantNotFound", err)
	}
}

func TestConcurrentDelegationFromOneParent(t *testing.T) {
	c := newChain(3)
	root := mustGrant(t, c, "alice", "bob", "org/team")
	const workers = 12
	var wg sync.WaitGroup
	grants := make(chan impl.Delegation, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		granteeID := "grantee-" + string(rune('a'+i))
		go func() {
			defer wg.Done()
			g, err := c.Delegate("bob", root.GrantID, granteeID, "org/team/docs")
			if err != nil {
				errs <- err
				return
			}
			grants <- g
		}()
	}
	wg.Wait()
	close(grants)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent delegation error = %v, want nil", err)
	}
	seen := make(map[string]bool)
	for g := range grants {
		if g.GrantID == "" || g.Depth != 1 {
			t.Fatalf("delegated grant = %+v, want depth 1 with an id", g)
		}
		if seen[g.GrantID] {
			t.Fatalf("duplicate delegated grant id %q", g.GrantID)
		}
		seen[g.GrantID] = true
	}
	if len(seen) != workers {
		t.Fatalf("delegated grants = %d, want %d", len(seen), workers)
	}
	parent, ok := c.Lookup(root.GrantID)
	if !ok || parent.State != impl.DelegationStateDelegated {
		t.Fatalf("parent after concurrent delegation = %+v/%v, want delegated", parent, ok)
	}
	if stats := c.Stats(); stats.Grants != workers+1 || stats.Active != workers+1 {
		t.Fatalf("stats = %+v, want %d active grants", stats, workers+1)
	}
}

func TestConcurrentRevokeAndAuthorizeLeaf(t *testing.T) {
	c := newChain(3)
	root := mustGrant(t, c, "alice", "bob", "org/team")
	child := mustDelegate(t, c, "bob", root.GrantID, "carol", "org/team/docs")
	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	wg.Add(1)
	go func() {
		defer wg.Done()
		if err := c.Revoke("bob", child.GrantID); err != nil {
			t.Errorf("Revoke failed: %v", err)
		}
	}()
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- c.Authorize(child.GrantID, "org/team/docs")
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		switch {
		case err == nil:
		case errors.Is(err, impl.ErrGrantRevoked):
		default:
			t.Fatalf("concurrent authorize error = %v", err)
		}
	}
	if err := c.Authorize(child.GrantID, "org/team/docs"); !errors.Is(err, impl.ErrGrantRevoked) {
		t.Fatalf("authorize after revoke error = %v, want ErrGrantRevoked", err)
	}
}

func TestSnapshotRestorePreservesChain(t *testing.T) {
	c := newChain(3)
	root := mustGrant(t, c, "alice", "bob", "org/team")
	child := mustDelegate(t, c, "bob", root.GrantID, "carol", "org/team/docs")
	grand := mustDelegate(t, c, "carol", child.GrantID, "dave", "org/team/docs/api")
	if err := c.Revoke("carol", grand.GrantID); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	data, err := c.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewDelegationGrantChain(impl.DelegationConfig{MaxDepth: 0})
	restored.SetNow(delegationNow.Add(4 * time.Hour))
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != c.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), c.Config())
	}
	path, err := restored.Chain(grand.GrantID)
	if err != nil || len(path) != 3 {
		t.Fatalf("restored chain = %+v/%v, want three links", path, err)
	}
	if rec, ok := restored.Lookup(grand.GrantID); !ok || rec.State != impl.DelegationStateRevoked {
		t.Fatalf("restored revoked grant = %+v/%v", rec, ok)
	}
	if err := restored.Authorize(root.GrantID, "org/team"); err != nil {
		t.Fatalf("root authorize after restore failed: %v", err)
	}
	if err := restored.Authorize(child.GrantID, "org/team/docs"); err != nil {
		t.Fatalf("child authorize after restore failed: %v", err)
	}
	if err := restored.Authorize(grand.GrantID, "org/team/docs/api"); !errors.Is(err, impl.ErrGrantRevoked) {
		t.Fatalf("revoked grant after restore error = %v, want ErrGrantRevoked", err)
	}
	if restored.Stats() != c.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), c.Stats())
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	c := newChain(3)
	root := mustGrant(t, c, "alice", "bob", "org/team")
	if err := c.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := c.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := c.Authorize(root.GrantID, "org/team"); err != nil {
		t.Fatalf("authorize after bad restore failed: %v", err)
	}
	if rec, ok := c.Lookup(root.GrantID); !ok || rec.State != impl.DelegationStateGranted {
		t.Fatalf("root after bad restore = %+v/%v, want granted", rec, ok)
	}
}
