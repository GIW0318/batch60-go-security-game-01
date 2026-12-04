package task

import (
	"errors"
	"strings"
	"sync"
	"testing"

	impl "gsb/batch60-go-safety-net-12"
)

const cacheNow int64 = 5000

func newCacheGuard(maxVariants, maxBody int, maxTTL int64) *impl.CachePoisonGuard {
	g := impl.NewCachePoisonGuard(impl.CachePolicyConfig{
		MaxVariants:    maxVariants,
		MaxBodyBytes:   maxBody,
		MaxTTL:         maxTTL,
		MaxAuditEvents: 64,
	})
	g.SetNow(cacheNow)
	return g
}

func cacheGET(path string, headers map[string][]string) impl.CacheRequest {
	if headers == nil {
		headers = map[string][]string{}
	}
	return impl.CacheRequest{Method: "GET", Path: path, Headers: headers}
}

func cacheResponse(status int, headers map[string][]string, body string) impl.CacheResponse {
	if headers == nil {
		headers = map[string][]string{}
	}
	return impl.CacheResponse{Status: status, Headers: headers, Body: body}
}

func cacheVaryResponse(vary, cacheControl, body string) impl.CacheResponse {
	headers := map[string][]string{}
	if vary != "" {
		headers["Vary"] = []string{vary}
	}
	if cacheControl != "" {
		headers["Cache-Control"] = []string{cacheControl}
	}
	return cacheResponse(200, headers, body)
}

func TestStoreValidatesInput(t *testing.T) {
	g := newCacheGuard(8, 8, 60)
	if _, err := g.Store(impl.CacheRequest{Method: "POST", Path: "/a", Headers: map[string][]string{}}, cacheVaryResponse("", "max-age=60", "ok")); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("POST store error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.Store(cacheGET("", nil), cacheVaryResponse("", "max-age=60", "ok")); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank path error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.Store(cacheGET("relative", nil), cacheVaryResponse("", "max-age=60", "ok")); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("relative path error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.Store(cacheGET("/a", nil), cacheResponse(500, map[string][]string{"Cache-Control": {"max-age=60"}}, "fail")); !errors.Is(err, impl.ErrNotCacheable) {
		t.Fatalf("500 response error = %v, want ErrNotCacheable", err)
	}
	if _, err := g.Store(cacheGET("/a", nil), cacheVaryResponse("*", "max-age=60", "ok")); !errors.Is(err, impl.ErrNotCacheable) {
		t.Fatalf("wildcard vary error = %v, want ErrNotCacheable", err)
	}
	if _, err := g.Store(cacheGET("/a", nil), cacheVaryResponse("", "", "ok")); !errors.Is(err, impl.ErrNotCacheable) {
		t.Fatalf("missing policy error = %v, want ErrNotCacheable", err)
	}
	if _, err := g.Store(cacheGET("/a", nil), cacheVaryResponse("", "max-age=60", "123456789")); !errors.Is(err, impl.ErrBodyTooLarge) {
		t.Fatalf("oversized body error = %v, want ErrBodyTooLarge", err)
	}
	entry, err := g.Store(cacheGET("/a", nil), cacheVaryResponse("", "max-age=60", "ok"))
	if err != nil {
		t.Fatalf("valid store failed: %v", err)
	}
	if entry.Key == "" || entry.Path != "/a" || entry.Status != 200 || entry.Body != "ok" {
		t.Fatalf("stored entry = %+v, want key, path, status and body", entry)
	}
	if stats := g.Stats(); stats.Entries != 1 {
		t.Fatalf("entries = %d, want 1", stats.Entries)
	}
}

func TestStoreHonorsCacheControlAndTTL(t *testing.T) {
	g := newCacheGuard(8, 64, 30)
	entry, err := g.Store(cacheGET("/a", nil), cacheVaryResponse("", "max-age=60", "body"))
	if err != nil {
		t.Fatalf("store with max-age failed: %v", err)
	}
	if entry.ExpiresAt != cacheNow+30 {
		t.Fatalf("expires at = %d, want %d", entry.ExpiresAt, cacheNow+30)
	}
	if _, err := g.Store(cacheGET("/a", nil), cacheVaryResponse("", "max-age=0", "body")); !errors.Is(err, impl.ErrNotCacheable) {
		t.Fatalf("max-age=0 error = %v, want ErrNotCacheable", err)
	}
	if _, err := g.Store(cacheGET("/a", nil), cacheVaryResponse("", "no-store, max-age=60", "body")); !errors.Is(err, impl.ErrNotCacheable) {
		t.Fatalf("no-store error = %v, want ErrNotCacheable", err)
	}
	if _, err := g.Store(cacheGET("/a", nil), cacheVaryResponse("", "max-age=abc", "body")); !errors.Is(err, impl.ErrNotCacheable) {
		t.Fatalf("invalid max-age error = %v, want ErrNotCacheable", err)
	}
	short, err := g.Store(cacheGET("/b", nil), cacheVaryResponse("", "max-age=60, max-age=20", "body"))
	if err != nil {
		t.Fatalf("store with two max-age failed: %v", err)
	}
	if short.ExpiresAt != cacheNow+20 {
		t.Fatalf("two max-age expires at = %d, want %d", short.ExpiresAt, cacheNow+20)
	}
}

func TestLookupMissesUnknownPath(t *testing.T) {
	g := newCacheGuard(8, 64, 60)
	result, err := g.Lookup(cacheGET("/missing", nil))
	if err != nil {
		t.Fatalf("Lookup failed: %v", err)
	}
	if result.Hit || result.Reason != "miss" {
		t.Fatalf("lookup result = %+v, want miss", result)
	}
	if stats := g.Stats(); stats.Misses != 1 || stats.Entries != 0 {
		t.Fatalf("stats = %+v, want one miss and no entries", stats)
	}
	if _, err := g.Lookup(cacheGET("", nil)); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank path lookup error = %v, want ErrInvalidRequest", err)
	}
}

func TestLookupHitsMatchingVariantAndMissesOthers(t *testing.T) {
	g := newCacheGuard(8, 64, 60)
	req := cacheGET("/a", map[string][]string{"Accept-Encoding": {"gzip"}})
	entry, err := g.Store(req, cacheVaryResponse("Accept-Encoding", "max-age=60", "gzip-body"))
	if err != nil {
		t.Fatalf("Store failed: %v", err)
	}
	result, err := g.Lookup(req)
	if err != nil || !result.Hit {
		t.Fatalf("Lookup = %+v/%v, want a hit", result, err)
	}
	if result.Entry.Body != "gzip-body" || result.Key != entry.Key {
		t.Fatalf("lookup entry = %+v, want body and key", result.Entry)
	}
	other, err := g.Lookup(cacheGET("/a", map[string][]string{"Accept-Encoding": {"br"}}))
	if err != nil || other.Hit {
		t.Fatalf("different encoding lookup = %+v/%v, want a miss", other, err)
	}
	missing, err := g.Lookup(cacheGET("/a", nil))
	if err != nil || missing.Hit {
		t.Fatalf("missing header lookup = %+v/%v, want a miss", missing, err)
	}
	if stats := g.Stats(); stats.Entries != 1 || stats.Hits != 1 || stats.Misses != 2 {
		t.Fatalf("stats = %+v, want one entry, one hit and two misses", stats)
	}
}

func TestVaryPolicyChangeInvalidatesOldVariants(t *testing.T) {
	g := newCacheGuard(8, 64, 60)
	if _, err := g.Store(cacheGET("/a", map[string][]string{"Accept-Encoding": {"gzip"}}), cacheVaryResponse("Accept-Encoding", "max-age=60", "gzip")); err != nil {
		t.Fatalf("first Store failed: %v", err)
	}
	policy, ok := g.Policy("/a")
	if !ok || policy.Generation != 1 || strings.Join(policy.Vary, ",") != "accept-encoding" || policy.Entries != 1 {
		t.Fatalf("first policy = %+v/%v, want generation 1 with accept-encoding", policy, ok)
	}
	if _, err := g.Store(cacheGET("/a", map[string][]string{"Accept-Language": {"en"}}), cacheVaryResponse("Accept-Language", "max-age=60", "english")); err != nil {
		t.Fatalf("second Store failed: %v", err)
	}
	updated, ok := g.Policy("/a")
	if !ok || updated.Generation != 2 || strings.Join(updated.Vary, ",") != "accept-language" || updated.Entries != 1 {
		t.Fatalf("updated policy = %+v/%v, want generation 2 with accept-language", updated, ok)
	}
	old, err := g.Lookup(cacheGET("/a", map[string][]string{"Accept-Encoding": {"gzip"}}))
	if err != nil || old.Hit {
		t.Fatalf("old variant lookup = %+v/%v, want a miss", old, err)
	}
	current, err := g.Lookup(cacheGET("/a", map[string][]string{"Accept-Language": {"en"}}))
	if err != nil || !current.Hit || current.Entry.Body != "english" {
		t.Fatalf("new variant lookup = %+v/%v, want the english body", current, err)
	}
	if stats := g.Stats(); stats.Invalidated < 1 || stats.Entries != 1 {
		t.Fatalf("stats = %+v, want the old variant invalidated", stats)
	}
}

func TestAuthorizationResponseStaysPrivate(t *testing.T) {
	g := newCacheGuard(8, 64, 60)
	if _, err := g.Store(cacheGET("/a", map[string][]string{"Accept-Encoding": {"gzip"}}), cacheVaryResponse("Accept-Encoding", "max-age=60", "shared")); err != nil {
		t.Fatalf("shared Store failed: %v", err)
	}
	auth := map[string][]string{"Authorization": {"Bearer s1"}, "Accept-Encoding": {"gzip"}}
	entry, err := g.Store(cacheGET("/a", auth), cacheVaryResponse("Accept-Encoding", "max-age=60", "private"))
	if err != nil {
		t.Fatalf("private Store failed: %v", err)
	}
	if !entry.Private {
		t.Fatalf("entry = %+v, want a private entry", entry)
	}
	policy, ok := g.Policy("/a")
	if !ok || !policy.Private || policy.Generation != 2 {
		t.Fatalf("policy = %+v/%v, want private generation 2", policy, ok)
	}
	anonymous, err := g.Lookup(cacheGET("/a", map[string][]string{"Accept-Encoding": {"gzip"}}))
	if err != nil || anonymous.Hit {
		t.Fatalf("anonymous lookup = %+v/%v, want a miss", anonymous, err)
	}
	same, err := g.Lookup(cacheGET("/a", auth))
	if err != nil || !same.Hit || same.Entry.Body != "private" || !same.Entry.Private {
		t.Fatalf("authenticated lookup = %+v/%v, want the private body", same, err)
	}
	other := map[string][]string{"Authorization": {"Bearer s2"}, "Accept-Encoding": {"gzip"}}
	otherResult, err := g.Lookup(cacheGET("/a", other))
	if err != nil || otherResult.Hit {
		t.Fatalf("other credential lookup = %+v/%v, want a miss", otherResult, err)
	}
	if _, err := g.Store(cacheGET("/a", map[string][]string{"Accept-Encoding": {"gzip"}}), cacheVaryResponse("Accept-Encoding", "max-age=60", "downgrade")); !errors.Is(err, impl.ErrPrivatePolicy) {
		t.Fatalf("downgrade store error = %v, want ErrPrivatePolicy", err)
	}
	if stats := g.Stats(); stats.Invalidated < 1 {
		t.Fatalf("stats = %+v, want the shared variant invalidated", stats)
	}
}

func TestCookieResponseStaysPrivate(t *testing.T) {
	g := newCacheGuard(8, 64, 60)
	cookie := map[string][]string{"Cookie": {"sid=abc"}, "Accept-Language": {"en"}}
	entry, err := g.Store(cacheGET("/account", cookie), cacheVaryResponse("Accept-Language", "max-age=60", "cookie-body"))
	if err != nil {
		t.Fatalf("cookie Store failed: %v", err)
	}
	if !entry.Private {
		t.Fatalf("entry = %+v, want a private entry", entry)
	}
	if result, err := g.Lookup(cacheGET("/account", map[string][]string{"Accept-Language": {"en"}})); err != nil || result.Hit {
		t.Fatalf("anonymous cookie lookup = %+v/%v, want a miss", result, err)
	}
	if result, err := g.Lookup(cacheGET("/account", cookie)); err != nil || !result.Hit || result.Entry.Body != "cookie-body" {
		t.Fatalf("same cookie lookup = %+v/%v, want the cookie body", result, err)
	}
	other := map[string][]string{"Cookie": {"sid=xyz"}, "Accept-Language": {"en"}}
	if result, err := g.Lookup(cacheGET("/account", other)); err != nil || result.Hit {
		t.Fatalf("other cookie lookup = %+v/%v, want a miss", result, err)
	}
}

func TestPrivateResponseRequiresCredential(t *testing.T) {
	g := newCacheGuard(8, 64, 60)
	if _, err := g.Store(cacheGET("/a", nil), cacheVaryResponse("", "private, max-age=60", "secret")); !errors.Is(err, impl.ErrNotCacheable) {
		t.Fatalf("anonymous private error = %v, want ErrNotCacheable", err)
	}
	setCookie := cacheResponse(200, map[string][]string{
		"Cache-Control": {"max-age=60"},
		"Set-Cookie":    {"sid=1; HttpOnly"},
	}, "secret")
	if _, err := g.Store(cacheGET("/a", nil), setCookie); !errors.Is(err, impl.ErrNotCacheable) {
		t.Fatalf("anonymous set-cookie error = %v, want ErrNotCacheable", err)
	}
	auth := map[string][]string{"Authorization": {"Bearer s1"}}
	entry, err := g.Store(cacheGET("/a", auth), cacheVaryResponse("", "private, max-age=60", "secret"))
	if err != nil {
		t.Fatalf("authenticated private Store failed: %v", err)
	}
	if !entry.Private {
		t.Fatalf("entry = %+v, want a private entry", entry)
	}
	if stats := g.Stats(); stats.Rejected != 2 || stats.Entries != 1 {
		t.Fatalf("stats = %+v, want two rejections and one entry", stats)
	}
	rejected := 0
	for _, event := range g.Audit() {
		if event.Action == "rejected" {
			rejected++
		}
	}
	if rejected != 2 {
		t.Fatalf("rejected audit events = %d, want 2", rejected)
	}
}

func TestInvalidatePathRemovesVariants(t *testing.T) {
	g := newCacheGuard(8, 64, 60)
	for _, encoding := range []string{"gzip", "br"} {
		req := cacheGET("/a", map[string][]string{"Accept-Encoding": {encoding}})
		if _, err := g.Store(req, cacheVaryResponse("Accept-Encoding", "max-age=60", encoding)); err != nil {
			t.Fatalf("Store(%q) failed: %v", encoding, err)
		}
	}
	if removed := g.Invalidate("/a"); removed != 2 {
		t.Fatalf("Invalidate = %d, want 2", removed)
	}
	for _, encoding := range []string{"gzip", "br"} {
		result, err := g.Lookup(cacheGET("/a", map[string][]string{"Accept-Encoding": {encoding}}))
		if err != nil || result.Hit {
			t.Fatalf("lookup after invalidate (%q) = %+v/%v, want a miss", encoding, result, err)
		}
	}
	policy, ok := g.Policy("/a")
	if !ok || policy.Entries != 0 || policy.Generation != 2 {
		t.Fatalf("policy after invalidate = %+v/%v, want empty generation 2", policy, ok)
	}
	if removed := g.Invalidate("/missing"); removed != 0 {
		t.Fatalf("unknown invalidate = %d, want 0", removed)
	}
	if stats := g.Stats(); stats.Invalidated != 2 || stats.Entries != 0 {
		t.Fatalf("stats = %+v, want two invalidated entries", stats)
	}
}

func TestInvalidateKeyRemovesOneVariant(t *testing.T) {
	g := newCacheGuard(8, 64, 60)
	entry, err := g.Store(cacheGET("/a", nil), cacheVaryResponse("", "max-age=60", "body"))
	if err != nil {
		t.Fatalf("Store failed: %v", err)
	}
	if err := g.InvalidateKey(entry.Key); err != nil {
		t.Fatalf("InvalidateKey failed: %v", err)
	}
	if result, err := g.Lookup(cacheGET("/a", nil)); err != nil || result.Hit {
		t.Fatalf("lookup after key invalidation = %+v/%v, want a miss", result, err)
	}
	if err := g.InvalidateKey(entry.Key); !errors.Is(err, impl.ErrEntryNotFound) {
		t.Fatalf("second InvalidateKey error = %v, want ErrEntryNotFound", err)
	}
	if err := g.InvalidateKey(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank InvalidateKey error = %v, want ErrInvalidRequest", err)
	}
}

func TestVariantBudgetEvictsOldest(t *testing.T) {
	g := newCacheGuard(2, 64, 60)
	for i, encoding := range []string{"gzip", "br", "deflate"} {
		g.SetNow(cacheNow + int64(i))
		req := cacheGET("/a", map[string][]string{"Accept-Encoding": {encoding}})
		if _, err := g.Store(req, cacheVaryResponse("Accept-Encoding", "max-age=60", encoding)); err != nil {
			t.Fatalf("Store(%q) failed: %v", encoding, err)
		}
	}
	if stats := g.Stats(); stats.Entries != 2 || stats.Evicted != 1 {
		t.Fatalf("stats = %+v, want two entries and one eviction", stats)
	}
	if policy, ok := g.Policy("/a"); !ok || policy.Entries != 2 {
		t.Fatalf("policy = %+v/%v, want two entries", policy, ok)
	}
	if result, err := g.Lookup(cacheGET("/a", map[string][]string{"Accept-Encoding": {"gzip"}})); err != nil || result.Hit {
		t.Fatalf("oldest lookup = %+v/%v, want a miss", result, err)
	}
	if result, err := g.Lookup(cacheGET("/a", map[string][]string{"Accept-Encoding": {"deflate"}})); err != nil || !result.Hit {
		t.Fatalf("newest lookup = %+v/%v, want a hit", result, err)
	}
}

func TestBodyBudgetRejectsOversizedResponse(t *testing.T) {
	g := newCacheGuard(8, 4, 60)
	if _, err := g.Store(cacheGET("/a", nil), cacheVaryResponse("", "max-age=60", "12345")); !errors.Is(err, impl.ErrBodyTooLarge) {
		t.Fatalf("oversized body error = %v, want ErrBodyTooLarge", err)
	}
	if stats := g.Stats(); stats.Rejected != 1 || stats.Entries != 0 {
		t.Fatalf("stats after oversized body = %+v, want one rejection and no entries", stats)
	}
	if _, err := g.Store(cacheGET("/a", nil), cacheVaryResponse("", "max-age=60", "1234")); err != nil {
		t.Fatalf("boundary body Store failed: %v", err)
	}
}

func TestSnapshotRestorePreservesState(t *testing.T) {
	g := newCacheGuard(8, 64, 120)
	auth := map[string][]string{"Authorization": {"Bearer s1"}, "Accept-Encoding": {"gzip"}}
	if _, err := g.Store(cacheGET("/a", auth), cacheVaryResponse("Accept-Encoding", "max-age=60", "private")); err != nil {
		t.Fatalf("Store failed: %v", err)
	}
	before := g.Stats()
	policyBefore, ok := g.Policy("/a")
	if !ok {
		t.Fatal("policy missing before snapshot")
	}
	auditBefore := len(g.Audit())
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newCacheGuard(8, 64, 120)
	restored.SetNow(cacheNow + 1000)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Stats() != before {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), before)
	}
	policyAfter, ok := restored.Policy("/a")
	if !ok || policyAfter.Private != policyBefore.Private || policyAfter.Generation != policyBefore.Generation || strings.Join(policyAfter.Vary, ",") != "accept-encoding" {
		t.Fatalf("restored policy = %+v/%v, want %+v", policyAfter, ok, policyBefore)
	}
	if len(restored.Audit()) != auditBefore {
		t.Fatalf("restored audit length = %d, want %d", len(restored.Audit()), auditBefore)
	}
	if result, err := restored.Lookup(cacheGET("/a", map[string][]string{"Accept-Encoding": {"gzip"}})); err != nil || result.Hit {
		t.Fatalf("anonymous restored lookup = %+v/%v, want a miss", result, err)
	}
	result, err := restored.Lookup(cacheGET("/a", auth))
	if err != nil || !result.Hit || result.Entry.Body != "private" {
		t.Fatalf("authenticated restored lookup = %+v/%v, want the private body", result, err)
	}
	if result.Entry.ExpiresAt != cacheNow+60 {
		t.Fatalf("restored expiry = %d, want %d", result.Entry.ExpiresAt, cacheNow+60)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	g := newCacheGuard(8, 64, 60)
	if _, err := g.Store(cacheGET("/a", nil), cacheVaryResponse("", "max-age=60", "body")); err != nil {
		t.Fatalf("Store failed: %v", err)
	}
	before := g.Stats()
	if err := g.Restore([]byte("not-a-cache-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if g.Stats() != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", g.Stats(), before)
	}
	result, err := g.Lookup(cacheGET("/a", nil))
	if err != nil || !result.Hit || result.Entry.Body != "body" {
		t.Fatalf("lookup after bad restore = %+v/%v, want the original body", result, err)
	}
}

func TestConcurrentStoreSameVariant(t *testing.T) {
	g := newCacheGuard(8, 64, 60)
	req := cacheGET("/a", map[string][]string{"Accept-Encoding": {"gzip"}})
	resp := cacheVaryResponse("Accept-Encoding", "max-age=60", "body")

	const workers = 32
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := g.Store(req, resp)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent Store error = %v, want nil", err)
		}
	}
	if stats := g.Stats(); stats.Entries != 1 {
		t.Fatalf("entries after concurrent store = %d, want 1", stats.Entries)
	}
	if policy, ok := g.Policy("/a"); !ok || policy.Entries != 1 {
		t.Fatalf("policy after concurrent store = %+v/%v, want one entry", policy, ok)
	}
	result, err := g.Lookup(req)
	if err != nil || !result.Hit || result.Entry.Body != "body" {
		t.Fatalf("lookup after concurrent store = %+v/%v, want a hit", result, err)
	}
}
