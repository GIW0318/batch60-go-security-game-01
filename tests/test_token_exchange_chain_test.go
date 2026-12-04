package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	impl "gsb/batch60-go-safety-auth-08"
)

var chainNow = time.Date(2026, 11, 3, 11, 0, 0, 0, time.UTC)

func newChain(maxDepth, maxScope int) *impl.TokenExchangeChain {
	c := impl.NewTokenExchangeChain(impl.ChainConfig{MaxChainDepth: maxDepth, MaxScopeItems: maxScope})
	c.SetNow(chainNow)
	return c
}

func mustRoot(t *testing.T, c *impl.TokenExchangeChain, subjectID string, scope []string, lifetime time.Duration) impl.Grant {
	t.Helper()
	grant, err := c.IssueRoot(subjectID, scope, lifetime)
	if err != nil {
		t.Fatalf("IssueRoot(%q, %v, %v) failed: %v", subjectID, scope, lifetime, err)
	}
	return grant
}

func mustExchange(t *testing.T, c *impl.TokenExchangeChain, parentID, subjectID string, scope []string, lifetime time.Duration) impl.Grant {
	t.Helper()
	grant, err := c.Exchange(parentID, subjectID, scope, lifetime)
	if err != nil {
		t.Fatalf("Exchange(%q, %q, %v, %v) failed: %v", parentID, subjectID, scope, lifetime, err)
	}
	return grant
}

func TestIssueRootValidates(t *testing.T) {
	c := newChain(4, 4)
	if _, err := c.IssueRoot("", []string{"read"}, time.Minute); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank subject error = %v, want ErrInvalidRequest", err)
	}
	if _, err := c.IssueRoot("subject-1", nil, time.Minute); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty scope error = %v, want ErrInvalidRequest", err)
	}
	if _, err := c.IssueRoot("subject-1", []string{"read", " "}, time.Minute); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank scope item error = %v, want ErrInvalidRequest", err)
	}
	if _, err := c.IssueRoot("subject-1", []string{"read"}, 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero lifetime error = %v, want ErrInvalidRequest", err)
	}
	if _, err := c.IssueRoot("subject-1", []string{"read"}, -time.Minute); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative lifetime error = %v, want ErrInvalidRequest", err)
	}
}

func TestIssueRootNormalizesScope(t *testing.T) {
	c := newChain(4, 8)
	root := mustRoot(t, c, "subject-1", []string{"write", "read", "read"}, 10*time.Minute)
	if root.GrantID == "" || root.SubjectID != "subject-1" {
		t.Fatalf("root = %+v, want a non-empty grant id for subject-1", root)
	}
	if root.Depth != 0 || root.State != impl.GrantActive {
		t.Fatalf("root state = %+v, want active depth 0", root)
	}
	if !reflect.DeepEqual(root.Scope, []string{"read", "write"}) {
		t.Fatalf("scope = %v, want sorted deduplicated [read write]", root.Scope)
	}
	if !root.IssuedAt.Equal(chainNow) || !root.ExpiresAt.Equal(chainNow.Add(10*time.Minute)) {
		t.Fatalf("timestamps = %v/%v, want %v/%v", root.IssuedAt, root.ExpiresAt, chainNow, chainNow.Add(10*time.Minute))
	}
	got, ok := c.Lookup(root.GrantID)
	if !ok || !reflect.DeepEqual(got.Scope, []string{"read", "write"}) {
		t.Fatalf("Lookup = %+v/%v, want the normalized scope", got, ok)
	}
}

func TestIssueRootBudget(t *testing.T) {
	c := newChain(4, 2)
	if _, err := c.IssueRoot("subject-1", []string{"read", "write", "admin"}, time.Minute); !errors.Is(err, impl.ErrScopeBudget) {
		t.Fatalf("over budget error = %v, want ErrScopeBudget", err)
	}
	if stats := c.Stats(); stats.Grants != 0 {
		t.Fatalf("grants after budget rejection = %d, want 0", stats.Grants)
	}
	mustRoot(t, c, "subject-1", []string{"read", "write"}, time.Minute)
	if _, err := c.IssueRoot("subject-1", []string{"read"}, time.Minute); err != nil {
		t.Fatalf("issue at budget failed: %v", err)
	}
	unbounded := newChain(4, 0)
	if _, err := unbounded.IssueRoot("subject-2", []string{"a", "b", "c", "d"}, time.Minute); err != nil {
		t.Fatalf("unbounded scope issue failed: %v", err)
	}
}

func TestIssueRootGeneratesDistinctGrants(t *testing.T) {
	c := newChain(4, 4)
	first := mustRoot(t, c, "subject-1", []string{"read"}, time.Minute)
	second := mustRoot(t, c, "subject-2", []string{"write"}, time.Minute)
	if first.GrantID == "" || second.GrantID == "" {
		t.Fatal("issued grant id is empty")
	}
	if first.GrantID == second.GrantID {
		t.Fatalf("two roots reused grant id %q", first.GrantID)
	}
	if _, ok := c.Lookup(second.GrantID); !ok {
		t.Fatal("Lookup missed the second root")
	}
}

func TestExchangeNarrowsScope(t *testing.T) {
	c := newChain(4, 8)
	root := mustRoot(t, c, "subject-1", []string{"read", "write", "admin"}, 10*time.Minute)
	child := mustExchange(t, c, root.GrantID, "subject-2", []string{"write", "read"}, 5*time.Minute)
	if child.ParentID != root.GrantID || child.SubjectID != "subject-2" {
		t.Fatalf("child = %+v, want parent %q and subject-2", child, root.GrantID)
	}
	if child.Depth != 1 || child.State != impl.GrantActive {
		t.Fatalf("child state = %+v, want active depth 1", child)
	}
	if !reflect.DeepEqual(child.Scope, []string{"read", "write"}) {
		t.Fatalf("child scope = %v, want [read write]", child.Scope)
	}
	if !child.ExpiresAt.Equal(chainNow.Add(5 * time.Minute)) {
		t.Fatalf("child expiry = %v, want %v", child.ExpiresAt, chainNow.Add(5*time.Minute))
	}
	if child.ExpiresAt.After(root.ExpiresAt) {
		t.Fatal("child outlived its parent")
	}
	same := mustExchange(t, c, root.GrantID, "subject-3", []string{"read", "write", "admin"}, time.Minute)
	if !reflect.DeepEqual(same.Scope, []string{"admin", "read", "write"}) {
		t.Fatalf("equal scope exchange = %v, want the parent scope", same.Scope)
	}
	if same.Depth != 1 {
		t.Fatalf("second child depth = %d, want 1", same.Depth)
	}
}

func TestExchangeRejectsUnknownParent(t *testing.T) {
	c := newChain(4, 4)
	if _, err := c.Exchange("", "subject-1", []string{"read"}, time.Minute); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank parent error = %v, want ErrInvalidRequest", err)
	}
	if _, err := c.Exchange("grant-missing", "subject-1", []string{"read"}, time.Minute); !errors.Is(err, impl.ErrGrantNotFound) {
		t.Fatalf("unknown parent error = %v, want ErrGrantNotFound", err)
	}
}

func TestExchangeRejectsInactiveParent(t *testing.T) {
	c := newChain(4, 4)
	root := mustRoot(t, c, "subject-1", []string{"read"}, 10*time.Minute)
	if _, err := c.Revoke(root.GrantID); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	if _, err := c.Exchange(root.GrantID, "subject-2", []string{"read"}, time.Minute); !errors.Is(err, impl.ErrGrantInactive) {
		t.Fatalf("revoked parent exchange error = %v, want ErrGrantInactive", err)
	}
	expiring := mustRoot(t, c, "subject-3", []string{"read"}, time.Minute)
	c.SetNow(chainNow.Add(time.Minute))
	if _, err := c.Exchange(expiring.GrantID, "subject-4", []string{"read"}, time.Second); !errors.Is(err, impl.ErrGrantInactive) {
		t.Fatalf("expired parent exchange error = %v, want ErrGrantInactive", err)
	}
}

func TestExchangeRejectsLifetimeExpansion(t *testing.T) {
	c := newChain(4, 4)
	root := mustRoot(t, c, "subject-1", []string{"read"}, 10*time.Minute)
	if _, err := c.Exchange(root.GrantID, "subject-2", []string{"read"}, 11*time.Minute); !errors.Is(err, impl.ErrLifetimeExpansion) {
		t.Fatalf("lifetime expansion error = %v, want ErrLifetimeExpansion", err)
	}
	if stats := c.Stats(); stats.Grants != 1 {
		t.Fatalf("grants after rejected exchange = %d, want 1", stats.Grants)
	}
}

func TestExchangeValidatesInput(t *testing.T) {
	c := newChain(4, 4)
	root := mustRoot(t, c, "subject-1", []string{"read"}, 10*time.Minute)
	if _, err := c.Exchange(root.GrantID, " ", []string{"read"}, time.Minute); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank subject error = %v, want ErrInvalidRequest", err)
	}
	if _, err := c.Exchange(root.GrantID, "subject-2", nil, time.Minute); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty scope error = %v, want ErrInvalidRequest", err)
	}
	if _, err := c.Exchange(root.GrantID, "subject-2", []string{"read"}, 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero lifetime error = %v, want ErrInvalidRequest", err)
	}
}

func TestRevokePropagatesAndIsIdempotent(t *testing.T) {
	c := newChain(6, 4)
	root := mustRoot(t, c, "subject-1", []string{"read", "write"}, 10*time.Minute)
	child := mustExchange(t, c, root.GrantID, "subject-2", []string{"read"}, 9*time.Minute)
	grandchild := mustExchange(t, c, child.GrantID, "subject-3", []string{"read"}, 8*time.Minute)
	revoked, err := c.Revoke(child.GrantID)
	if err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	if revoked != 2 {
		t.Fatalf("revoked = %d, want 2 (child and grandchild)", revoked)
	}
	if got, _ := c.Lookup(child.GrantID); got.State != impl.GrantRevoked {
		t.Fatalf("child state = %q, want revoked", got.State)
	}
	if got, _ := c.Lookup(grandchild.GrantID); got.State != impl.GrantRevoked {
		t.Fatalf("grandchild state = %q, want revoked", got.State)
	}
	if got, _ := c.Lookup(root.GrantID); got.State != impl.GrantActive {
		t.Fatalf("root state = %q, want active", got.State)
	}
	again, err := c.Revoke(child.GrantID)
	if err != nil || again != 0 {
		t.Fatalf("second revoke = %d/%v, want 0 and nil", again, err)
	}
	if _, err := c.Revoke("grant-missing"); !errors.Is(err, impl.ErrGrantNotFound) {
		t.Fatalf("unknown revoke error = %v, want ErrGrantNotFound", err)
	}
}

func TestSweepExpired(t *testing.T) {
	c := newChain(4, 4)
	root := mustRoot(t, c, "subject-1", []string{"read"}, 5*time.Minute)
	mustExchange(t, c, root.GrantID, "subject-2", []string{"read"}, 2*time.Minute)
	c.SetNow(chainNow.Add(6 * time.Minute))
	if swept := c.SweepExpired(); swept != 2 {
		t.Fatalf("first sweep = %d, want 2", swept)
	}
	if swept := c.SweepExpired(); swept != 0 {
		t.Fatalf("second sweep = %d, want 0", swept)
	}
	if stats := c.Stats(); stats.Expired != 2 || stats.Active != 0 {
		t.Fatalf("stats = %+v, want two expired grants", stats)
	}
}

func TestStatsCounts(t *testing.T) {
	c := newChain(6, 4)
	root := mustRoot(t, c, "subject-1", []string{"read", "write"}, 10*time.Minute)
	child := mustExchange(t, c, root.GrantID, "subject-2", []string{"read"}, 5*time.Minute)
	mustRoot(t, c, "subject-3", []string{"admin"}, 10*time.Minute)
	if _, err := c.Revoke(child.GrantID); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	stats := c.Stats()
	if stats.Grants != 3 || stats.Active != 2 || stats.Revoked != 1 || stats.Expired != 0 {
		t.Fatalf("stats = %+v, want three grants split across active and revoked", stats)
	}
	if stats.MaxDepth != 1 {
		t.Fatalf("max depth = %d, want 1", stats.MaxDepth)
	}
}

func TestSnapshotRestorePreservesChainAndRevocation(t *testing.T) {
	c := newChain(6, 4)
	root := mustRoot(t, c, "subject-1", []string{"read", "write"}, 10*time.Minute)
	child := mustExchange(t, c, root.GrantID, "subject-2", []string{"read"}, 9*time.Minute)
	grandchild := mustExchange(t, c, child.GrantID, "subject-3", []string{"read"}, 8*time.Minute)
	data, err := c.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newChain(6, 4)
	restored.SetNow(chainNow.Add(time.Minute))
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Stats() != c.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), c.Stats())
	}
	if got, ok := restored.Lookup(grandchild.GrantID); !ok || got.ParentID != child.GrantID || got.Depth != 2 {
		t.Fatalf("restored grandchild = %+v/%v, want parent %q at depth 2", got, ok, child.GrantID)
	}
	revoked, err := restored.Revoke(root.GrantID)
	if err != nil {
		t.Fatalf("revoke after restore failed: %v", err)
	}
	if revoked != 3 {
		t.Fatalf("revoked after restore = %d, want 3", revoked)
	}
	for _, id := range []string{root.GrantID, child.GrantID, grandchild.GrantID} {
		if got, _ := restored.Lookup(id); got.State != impl.GrantRevoked {
			t.Fatalf("grant %q state = %q, want revoked", id, got.State)
		}
	}
	next := mustRoot(t, restored, "subject-4", []string{"read"}, time.Minute)
	for _, id := range []string{root.GrantID, child.GrantID, grandchild.GrantID} {
		if next.GrantID == id {
			t.Fatalf("restored chain reused grant id %q", id)
		}
	}
}

func TestRestoreRejectsMalformed(t *testing.T) {
	c := newChain(4, 4)
	root := mustRoot(t, c, "subject-1", []string{"read", "write"}, 10*time.Minute)
	if err := c.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := c.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if got, ok := c.Lookup(root.GrantID); !ok || got.State != impl.GrantActive {
		t.Fatalf("root after bad restore = %+v/%v, want active", got, ok)
	}
	if _, err := c.Exchange(root.GrantID, "subject-2", []string{"read"}, time.Minute); err != nil {
		t.Fatalf("exchange after bad restore failed: %v", err)
	}
}

func TestConcurrentExchangeDistinctGrants(t *testing.T) {
	c := newChain(6, 4)
	root := mustRoot(t, c, "subject-1", []string{"read", "write"}, 10*time.Minute)

	const workers = 16
	var wg sync.WaitGroup
	var mu sync.Mutex
	ids := make(map[string]bool, workers)
	errs := make([]error, 0)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			grant, err := c.Exchange(root.GrantID, "subject-2", []string{"read"}, 5*time.Minute)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, err)
				return
			}
			ids[grant.GrantID] = true
		}()
	}
	wg.Wait()
	if len(errs) != 0 {
		t.Fatalf("concurrent exchange errors: %v", errs)
	}
	if len(ids) != workers {
		t.Fatalf("distinct child ids = %d, want %d", len(ids), workers)
	}
	if stats := c.Stats(); stats.Grants != workers+1 || stats.MaxDepth != 1 {
		t.Fatalf("stats = %+v, want %d grants at depth 1", stats, workers+1)
	}
}
