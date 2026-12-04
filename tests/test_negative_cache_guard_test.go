package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	impl "gsb/batch60-go-safety-net-03"
)

var negativeBase = time.Date(2026, 10, 6, 7, 15, 0, 0, time.UTC)

func newNegativeGuard(maxEntries int, maxTTL time.Duration) *impl.NegativeCacheGuard {
	g := impl.NewNegativeCacheGuard(impl.NegativeCacheConfig{MaxEntries: maxEntries, MaxTTL: maxTTL})
	g.SetNow(negativeBase)
	return g
}

func mustStoreNegative(t *testing.T, g *impl.NegativeCacheGuard, name string, qtype uint16, kind impl.NegativeKind, fingerprint string, ttl time.Duration) impl.NegativeEntry {
	t.Helper()
	entry, err := g.Store(name, qtype, kind, fingerprint, ttl)
	if err != nil {
		t.Fatalf("Store(%q, %d) failed: %v", name, qtype, err)
	}
	return entry
}

func TestStoreValidatesInput(t *testing.T) {
	g := newNegativeGuard(4, 0)
	if _, err := g.Store("", 1, impl.NegativeNXDomain, "chain-a", 5*time.Minute); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank name error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.Store("a.example", 0, impl.NegativeNXDomain, "chain-a", 5*time.Minute); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero qtype error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.Store("a.example", 1, impl.NegativeKind("bogus"), "chain-a", 5*time.Minute); !errors.Is(err, impl.ErrInvalidKind) {
		t.Fatalf("invalid kind error = %v, want ErrInvalidKind", err)
	}
	if _, err := g.Store("a.example", 1, impl.NegativeNXDomain, "", 5*time.Minute); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank fingerprint error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.Store("a.example", 1, impl.NegativeNXDomain, "chain-a", -time.Second); !errors.Is(err, impl.ErrInvalidTTL) {
		t.Fatalf("negative ttl error = %v, want ErrInvalidTTL", err)
	}
	if stats := g.Stats(); stats.Entries != 0 {
		t.Fatalf("stats after rejected stores = %+v, want empty", stats)
	}
}

func TestStoreAndLookup(t *testing.T) {
	g := newNegativeGuard(4, 0)
	entry := mustStoreNegative(t, g, "a.example", 1, impl.NegativeNXDomain, "chain-a", 5*time.Minute)
	if entry.Name != "a.example" || entry.QType != 1 || entry.Kind != impl.NegativeNXDomain || entry.Fingerprint != "chain-a" {
		t.Fatalf("entry identity = %+v, want a.example/1/nxdomain/chain-a", entry)
	}
	if entry.State != impl.NegativeCached || entry.Generation != 1 {
		t.Fatalf("entry state/generation = %q/%d, want cached/1", entry.State, entry.Generation)
	}
	if !entry.StoredAt.Equal(negativeBase) || !entry.ExpiresAt.Equal(negativeBase.Add(5*time.Minute)) {
		t.Fatalf("entry times = %v/%v, want %v/%v", entry.StoredAt, entry.ExpiresAt, negativeBase, negativeBase.Add(5*time.Minute))
	}
	got, ok := g.Lookup("a.example", 1)
	if !ok || got.Fingerprint != "chain-a" || got.State != impl.NegativeCached {
		t.Fatalf("Lookup = %+v/%v, want the cached entry", got, ok)
	}
	if _, ok := g.Lookup("a.example", 2); ok {
		t.Fatal("Lookup matched a different query type")
	}
	stats := g.Stats()
	if stats.Entries != 1 || stats.Cached != 1 || stats.Expired != 0 || stats.Refreshed != 0 {
		t.Fatalf("stats = %+v, want one cached entry", stats)
	}
}

func TestLookupExpiresAtDeadline(t *testing.T) {
	g := newNegativeGuard(4, 0)
	mustStoreNegative(t, g, "a.example", 1, impl.NegativeNXDomain, "chain-a", 5*time.Minute)
	g.SetNow(negativeBase.Add(4 * time.Minute))
	if _, ok := g.Lookup("a.example", 1); !ok {
		t.Fatal("Lookup missed the entry before its deadline")
	}
	g.SetNow(negativeBase.Add(5 * time.Minute))
	if _, ok := g.Lookup("a.example", 1); ok {
		t.Fatal("Lookup returned an entry at its deadline")
	}
	entry, ok := g.Inspect("a.example", 1)
	if !ok || entry.State != impl.NegativeExpired {
		t.Fatalf("Inspect = %+v/%v, want an expired entry", entry, ok)
	}
	stats := g.Stats()
	if stats.Entries != 1 || stats.Expired != 1 || stats.Cached != 0 {
		t.Fatalf("stats = %+v, want one expired entry", stats)
	}
}

func TestRefreshRenewsExpiredEntry(t *testing.T) {
	g := newNegativeGuard(4, 0)
	mustStoreNegative(t, g, "a.example", 1, impl.NegativeNXDomain, "chain-a", 5*time.Minute)
	g.SetNow(negativeBase.Add(10 * time.Minute))
	entry, err := g.Refresh("a.example", 1, "chain-b", 10*time.Minute)
	if err != nil {
		t.Fatalf("Refresh failed: %v", err)
	}
	if entry.Generation != 2 || entry.State != impl.NegativeRefreshed || entry.Fingerprint != "chain-b" {
		t.Fatalf("refreshed entry = %+v, want generation 2, refreshed, chain-b", entry)
	}
	if !entry.StoredAt.Equal(negativeBase.Add(10*time.Minute)) || !entry.ExpiresAt.Equal(negativeBase.Add(20*time.Minute)) {
		t.Fatalf("refreshed times = %v/%v, want %v/%v", entry.StoredAt, entry.ExpiresAt, negativeBase.Add(10*time.Minute), negativeBase.Add(20*time.Minute))
	}
	if got, ok := g.Lookup("a.example", 1); !ok || got.Fingerprint != "chain-b" {
		t.Fatalf("Lookup after refresh = %+v/%v, want chain-b", got, ok)
	}
	stats := g.Stats()
	if stats.Refreshed != 1 || stats.Expired != 0 || stats.Entries != 1 {
		t.Fatalf("stats = %+v, want one refreshed entry", stats)
	}
}

func TestRefreshValidationAndUnknownEntry(t *testing.T) {
	g := newNegativeGuard(4, 0)
	if _, err := g.Refresh("ghost.example", 1, "chain-a", time.Minute); !errors.Is(err, impl.ErrEntryNotFound) {
		t.Fatalf("unknown refresh error = %v, want ErrEntryNotFound", err)
	}
	mustStoreNegative(t, g, "a.example", 1, impl.NegativeNXDomain, "chain-a", 5*time.Minute)
	if _, err := g.Refresh("a.example", 1, "", time.Minute); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank fingerprint refresh error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.Refresh("a.example", 1, "chain-b", -time.Second); !errors.Is(err, impl.ErrInvalidTTL) {
		t.Fatalf("negative ttl refresh error = %v, want ErrInvalidTTL", err)
	}
	entry, ok := g.Inspect("a.example", 1)
	if !ok || entry.Generation != 1 || entry.Fingerprint != "chain-a" || entry.State != impl.NegativeCached {
		t.Fatalf("entry after rejected refresh = %+v/%v, want the original cached entry", entry, ok)
	}
}

func TestStoreReplacesExistingEntry(t *testing.T) {
	g := newNegativeGuard(4, 0)
	mustStoreNegative(t, g, "a.example", 1, impl.NegativeNXDomain, "chain-a", 5*time.Minute)
	entry := mustStoreNegative(t, g, "a.example", 1, impl.NegativeNoData, "chain-b", 10*time.Minute)
	if entry.Generation != 2 || entry.Kind != impl.NegativeNoData || entry.Fingerprint != "chain-b" || entry.State != impl.NegativeCached {
		t.Fatalf("replacement entry = %+v, want generation 2, nodata, chain-b and cached", entry)
	}
	stats := g.Stats()
	if stats.Entries != 1 || stats.Cached != 1 {
		t.Fatalf("stats = %+v, want one cached entry", stats)
	}
}

func TestStoreBudgetAndExpiredCleanup(t *testing.T) {
	g := newNegativeGuard(2, 0)
	mustStoreNegative(t, g, "a.example", 1, impl.NegativeNXDomain, "chain-a", 5*time.Minute)
	mustStoreNegative(t, g, "b.example", 1, impl.NegativeNoData, "chain-b", time.Hour)
	if _, err := g.Store("c.example", 1, impl.NegativeNXDomain, "chain-c", 5*time.Minute); !errors.Is(err, impl.ErrCacheBudget) {
		t.Fatalf("over-budget store error = %v, want ErrCacheBudget", err)
	}
	if stats := g.Stats(); stats.Entries != 2 {
		t.Fatalf("entries at budget = %d, want 2", stats.Entries)
	}
	g.SetNow(negativeBase.Add(10 * time.Minute))
	mustStoreNegative(t, g, "c.example", 1, impl.NegativeNXDomain, "chain-c", 5*time.Minute)
	stats := g.Stats()
	if stats.Entries != 2 || stats.Cached != 2 || stats.Expired != 0 {
		t.Fatalf("stats after expired cleanup = %+v, want two cached entries", stats)
	}
}

func TestMaxTTLCapsExpiry(t *testing.T) {
	g := newNegativeGuard(4, 10*time.Minute)
	entry := mustStoreNegative(t, g, "a.example", 1, impl.NegativeNXDomain, "chain-a", time.Hour)
	if !entry.ExpiresAt.Equal(negativeBase.Add(10 * time.Minute)) {
		t.Fatalf("expires at = %v, want the ttl ceiling %v", entry.ExpiresAt, negativeBase.Add(10*time.Minute))
	}
	g.SetNow(negativeBase.Add(10 * time.Minute))
	if _, ok := g.Lookup("a.example", 1); ok {
		t.Fatal("Lookup returned an entry beyond the ttl ceiling")
	}
}

func TestObserveSameFingerprintKeepsEntry(t *testing.T) {
	g := newNegativeGuard(4, 0)
	mustStoreNegative(t, g, "a.example", 1, impl.NegativeNXDomain, "chain-a", 5*time.Minute)
	g.SetNow(negativeBase.Add(time.Minute))
	if err := g.Observe("a.example", 1, "chain-a"); err != nil {
		t.Fatalf("Observe failed: %v", err)
	}
	if _, ok := g.Lookup("a.example", 1); !ok {
		t.Fatal("Observe with the same fingerprint dropped the entry")
	}
	if stats := g.Stats(); stats.Invalidated != 0 || stats.Entries != 1 {
		t.Fatalf("stats = %+v, want one entry and no invalidation", stats)
	}
}

func TestObserveUnknownNameIsNoop(t *testing.T) {
	g := newNegativeGuard(4, 0)
	if err := g.Observe("ghost.example", 1, "chain-a"); err != nil {
		t.Fatalf("Observe of unknown name failed: %v", err)
	}
	if stats := g.Stats(); stats.Entries != 0 || stats.Invalidated != 0 {
		t.Fatalf("stats = %+v, want an empty guard", stats)
	}
}

func TestInvalidateRemovesEntry(t *testing.T) {
	g := newNegativeGuard(4, 0)
	mustStoreNegative(t, g, "a.example", 1, impl.NegativeNXDomain, "chain-a", 5*time.Minute)
	if err := g.Invalidate("a.example", 1); err != nil {
		t.Fatalf("Invalidate failed: %v", err)
	}
	if _, ok := g.Lookup("a.example", 1); ok {
		t.Fatal("invalidated entry is still a valid hit")
	}
	if _, ok := g.Inspect("a.example", 1); ok {
		t.Fatal("invalidated entry is still inspectable")
	}
	if err := g.Invalidate("a.example", 1); !errors.Is(err, impl.ErrEntryNotFound) {
		t.Fatalf("second invalidation error = %v, want ErrEntryNotFound", err)
	}
	stats := g.Stats()
	if stats.Entries != 0 || stats.Invalidated != 1 {
		t.Fatalf("stats = %+v, want no entries and one invalidation", stats)
	}
}

func TestPurgeRemovesOnlyExpiredEntries(t *testing.T) {
	g := newNegativeGuard(4, 0)
	mustStoreNegative(t, g, "a.example", 1, impl.NegativeNXDomain, "chain-a", 5*time.Minute)
	mustStoreNegative(t, g, "b.example", 1, impl.NegativeNoData, "chain-b", time.Hour)
	g.SetNow(negativeBase.Add(10 * time.Minute))
	if removed := g.Purge(); removed != 1 {
		t.Fatalf("Purge removed %d entries, want 1", removed)
	}
	stats := g.Stats()
	if stats.Entries != 1 || stats.Cached != 1 || stats.Expired != 0 {
		t.Fatalf("stats after purge = %+v, want one cached entry", stats)
	}
	if _, ok := g.Lookup("b.example", 1); !ok {
		t.Fatal("Purge removed the live entry")
	}
	if removed := g.Purge(); removed != 0 {
		t.Fatalf("second Purge removed %d entries, want 0", removed)
	}
}

func TestSnapshotRestorePreservesGuard(t *testing.T) {
	g := newNegativeGuard(4, time.Hour)
	mustStoreNegative(t, g, "a.example", 1, impl.NegativeNXDomain, "chain-a", 10*time.Minute)
	mustStoreNegative(t, g, "b.example", 1, impl.NegativeNoData, "chain-b", time.Minute)
	g.SetNow(negativeBase.Add(time.Minute))
	if _, err := g.Refresh("b.example", 1, "chain-b2", 10*time.Minute); err != nil {
		t.Fatalf("Refresh failed: %v", err)
	}
	mustStoreNegative(t, g, "c.example", 1, impl.NegativeNXDomain, "chain-c", time.Minute)
	g.SetNow(negativeBase.Add(5 * time.Minute))
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewNegativeCacheGuard(impl.NegativeCacheConfig{MaxEntries: 3, MaxTTL: 30 * time.Minute})
	restored.SetNow(negativeBase.Add(5 * time.Minute))
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config().MaxEntries != 4 || restored.Config().MaxTTL != time.Hour {
		t.Fatalf("restored config = %+v, want the original bounds", restored.Config())
	}
	if restored.Stats() != g.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), g.Stats())
	}
	refreshed, ok := restored.Inspect("b.example", 1)
	if !ok || refreshed.State != impl.NegativeRefreshed || refreshed.Generation != 2 || refreshed.Fingerprint != "chain-b2" {
		t.Fatalf("restored refreshed entry = %+v/%v, want generation 2 with chain-b2", refreshed, ok)
	}
	expired, ok := restored.Inspect("c.example", 1)
	if !ok || expired.State != impl.NegativeExpired {
		t.Fatalf("restored expired entry = %+v/%v, want expired", expired, ok)
	}
	if _, ok := restored.Lookup("a.example", 1); !ok {
		t.Fatal("restored guard missed the cached entry")
	}
	if err := restored.Invalidate("a.example", 1); err != nil {
		t.Fatalf("Invalidate after restore failed: %v", err)
	}
	mustStoreNegative(t, restored, "d.example", 1, impl.NegativeNXDomain, "chain-d", 5*time.Minute)
	if stats := restored.Stats(); stats.Entries != 3 || stats.Invalidated != 1 {
		t.Fatalf("stats after restored transitions = %+v, want three entries and one invalidation", stats)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	g := newNegativeGuard(4, 0)
	mustStoreNegative(t, g, "a.example", 1, impl.NegativeNXDomain, "chain-a", 5*time.Minute)
	if err := g.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("garbage restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore([]byte(`{"version":2,"config":{},"invalidated":0,"entries":[]}`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("version restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore([]byte(`{"version":1,"config":{},"invalidated":0,"entries":[{"name":"","qtype":1,"kind":"nxdomain","fingerprint":"chain-a","storedAt":"2026-10-06T07:15:00Z","expiresAt":"2026-10-06T07:20:00Z","generation":1}]}`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("empty name restore error = %v, want ErrBadSnapshot", err)
	}
	if _, ok := g.Lookup("a.example", 1); !ok {
		t.Fatal("state after malformed restore lost the cached entry")
	}
	if stats := g.Stats(); stats.Entries != 1 || stats.Cached != 1 {
		t.Fatalf("stats after malformed restore = %+v, want the original cached entry", stats)
	}
}

func TestConcurrentStoreDistinctNames(t *testing.T) {
	g := newNegativeGuard(0, 0)
	const workers = 40
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := g.Store(fmt.Sprintf("host-%02d.example", i), 1, impl.NegativeNXDomain, "chain-shared", 5*time.Minute)
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent store error = %v, want nil", err)
		}
	}
	stats := g.Stats()
	if stats.Entries != workers || stats.Cached != workers {
		t.Fatalf("stats after concurrent store = %+v, want %d cached entries", stats, workers)
	}
}
