package task

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Errors reported while validating responses, storing variants and enforcing
// the private variant policy.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrNotCacheable   = errors.New("response is not cacheable")
	ErrBodyTooLarge   = errors.New("response body exceeds the cache budget")
	ErrPrivatePolicy  = errors.New("path is locked to the private variant policy")
	ErrEntryNotFound  = errors.New("cache entry not found")
	ErrBadSnapshot    = errors.New("malformed cache snapshot")
)

// CachePolicyConfig carries hard bounds on stored variants, body size, entry
// lifetime and retained audit events. Non-positive values disable the bound.
type CachePolicyConfig struct {
	MaxVariants    int
	MaxBodyBytes   int
	MaxTTL         int64
	MaxAuditEvents int
}

// CacheRequest is one lookup or store request.
type CacheRequest struct {
	Method  string
	Path    string
	Headers map[string][]string
}

// CacheResponse is one upstream result offered to the shared cache.
type CacheResponse struct {
	Status  int
	Headers map[string][]string
	Body    string
}

// CachePolicy reports the variant policy of one path.
type CachePolicy struct {
	Path       string
	Vary       []string
	Private    bool
	Generation int64
	Entries    int
}

// CacheEntry is one stored variant. Private entries are reachable only by a
// request carrying the same sensitive header fingerprint.
type CacheEntry struct {
	Key        string
	Path       string
	Vary       []string
	Status     int
	Body       string
	Private    bool
	StoredAt   int64
	ExpiresAt  int64
	Generation int64
}

// LookupResult is one cache lookup outcome.
type LookupResult struct {
	Hit    bool
	Entry  CacheEntry
	Key    string
	Reason string
}

// AuditEvent is one bounded audit record for a policy decision.
type AuditEvent struct {
	At     int64
	Path   string
	Action string
	Reason string
}

// CacheStats reports current entries and cumulative policy counters.
type CacheStats struct {
	Entries     int
	Hits        int
	Misses      int
	Stored      int
	Rejected    int
	Invalidated int
	Evicted     int
}

const (
	snapshotMagic   = "gsb/batch60-go-safety-net-12:cache-poison-guard"
	snapshotVersion = 1

	reasonMiss    = "miss"
	reasonExpired = "expired"
	reasonStale   = "stale"
	reasonPrivate = "private"

	actionStored      = "stored"
	actionRejected    = "rejected"
	actionHit         = "hit"
	actionMiss        = "miss"
	actionInvalidated = "invalidated"
)

// pathPolicy is the per-path variant declaration. Its Generation is folded
// into every variant key and advances whenever the declared Vary set changes,
// the path switches to the private policy, or the path is invalidated.
type pathPolicy struct {
	path       string
	vary       []string
	private    bool
	generation int64
}

// storedVariant is one live map entry. The credential fragments are the same
// canonical material folded into the key, kept for an explicit fail-closed
// fingerprint check on hit.
type storedVariant struct {
	entry          CacheEntry
	authMaterial   string
	cookieMaterial string
}

// snapshotEntry is one persisted variant together with the canonical
// credential fragments used by the fail-closed fingerprint check.
type snapshotEntry struct {
	CacheEntry
	AuthMaterial   string `json:"auth_material"`
	CookieMaterial string `json:"cookie_material"`
}

// snapshotFile is the versioned representation of the whole guard state.
type snapshotFile struct {
	Magic    string            `json:"magic"`
	Version  int               `json:"version"`
	Now      int64             `json:"now"`
	Config   CachePolicyConfig `json:"config"`
	Policies []CachePolicy     `json:"policies"`
	Entries  []snapshotEntry   `json:"entries"`
	Audit    []AuditEvent      `json:"audit"`
	Stats    CacheStats        `json:"stats"`
}

// CachePoisonGuard owns per-path variant policies, shared and private entries
// and the bounded audit trail. Every exported method serializes on mu so a
// lookup, store, invalidation or snapshot observes a complete state.
type CachePoisonGuard struct {
	cfg      CachePolicyConfig
	now      int64
	mu       sync.Mutex
	policies map[string]*pathPolicy
	entries  map[string]*storedVariant
	audit    []AuditEvent
	counters CacheStats
}

// NewCachePoisonGuard builds an empty guard with the given bounds.
func NewCachePoisonGuard(cfg CachePolicyConfig) *CachePoisonGuard {
	return &CachePoisonGuard{
		cfg:      cfg,
		policies: make(map[string]*pathPolicy),
		entries:  make(map[string]*storedVariant),
	}
}

// Config returns the bounds the guard was built with.
func (g *CachePoisonGuard) Config() CachePolicyConfig {
	return g.cfg
}

// SetNow moves the logical clock used for storage and expiry decisions.
func (g *CachePoisonGuard) SetNow(unixSeconds int64) {
	g.mu.Lock()
	g.now = unixSeconds
	g.mu.Unlock()
}

// Store evaluates one upstream response and stores it as a variant when the
// policy allows it.
func (g *CachePoisonGuard) Store(req CacheRequest, resp CacheResponse) (CacheEntry, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if (req.Method != "GET" && req.Method != "HEAD") || !strings.HasPrefix(req.Path, "/") {
		return g.rejectLocked(req.Path, ErrInvalidRequest, "invalid_request")
	}
	if resp.Status != 200 {
		return g.rejectLocked(req.Path, ErrNotCacheable, "status_not_cacheable")
	}

	varyFields, wildcard := normalizeVaryFields(resp.Headers)
	if wildcard {
		return g.rejectLocked(req.Path, ErrNotCacheable, "vary_wildcard")
	}

	ttl, ccPrivate, cacheable := parseCacheControl(resp.Headers, g.cfg.MaxTTL)
	if !cacheable {
		return g.rejectLocked(req.Path, ErrNotCacheable, "missing_or_invalid_max_age")
	}

	if g.cfg.MaxBodyBytes > 0 && len(resp.Body) > g.cfg.MaxBodyBytes {
		return g.rejectLocked(req.Path, ErrBodyTooLarge, "body_exceeds_budget")
	}

	requestCredential := headerKeyExists(req.Headers, "Authorization") ||
		headerKeyExists(req.Headers, "Cookie")
	responsePrivate := ccPrivate || headerKeyExists(resp.Headers, "Set-Cookie")
	isPrivate := requestCredential || responsePrivate

	// A private response may only enter the cache behind a credentialed
	// request; anonymous callers can never materialize a private variant.
	if responsePrivate && !requestCredential {
		return g.rejectLocked(req.Path, ErrNotCacheable, "private_response_requires_credential")
	}

	policy := g.policies[req.Path]
	// Once a path is locked to the private policy it can never downgrade to a
	// shared variant, even for an otherwise cacheable anonymous response.
	if policy != nil && policy.private && !isPrivate {
		return g.rejectLocked(req.Path, ErrPrivatePolicy, "path_locked_private")
	}

	generation := int64(1)
	if policy == nil {
		policy = &pathPolicy{
			path:       req.Path,
			vary:       cloneStrings(varyFields),
			private:    isPrivate,
			generation: 1,
		}
		g.policies[req.Path] = policy
	} else {
		varyChanged := !equalStringSlices(policy.vary, varyFields)
		privateChanged := policy.private != isPrivate
		if varyChanged || privateChanged {
			// Rule 6: retire every old variant of the path (counted as
			// invalidations) before bumping the generation and writing anew.
			g.invalidatePathEntriesLocked(req.Path, "policy_change")
			policy.generation++
			policy.vary = cloneStrings(varyFields)
			policy.private = isPrivate
		}
		generation = policy.generation
	}

	authMaterial := canonicalHeaderToken(req.Headers, "Authorization")
	cookieMaterial := canonicalHeaderToken(req.Headers, "Cookie")
	key := computeVariantKey(req.Path, generation, policy.vary, req.Headers)

	entry := CacheEntry{
		Key:        key,
		Path:       req.Path,
		Vary:       cloneStrings(policy.vary),
		Status:     resp.Status,
		Body:       resp.Body,
		Private:    isPrivate,
		StoredAt:   g.now,
		ExpiresAt:  g.now + ttl,
		Generation: generation,
	}
	g.entries[key] = &storedVariant{
		entry:          entry,
		authMaterial:   authMaterial,
		cookieMaterial: cookieMaterial,
	}
	g.counters.Stored++
	g.appendAuditLocked(g.now, req.Path, actionStored, "")

	// Hard variant budget: overflow evicts the oldest variant (tie: key).
	g.enforceBudgetLocked()

	return cloneEntry(entry), nil
}

// Lookup resolves one request against the current path policy. Every
// unsuccessful resolution is a miss; the Reason narrows the cause.
func (g *CachePoisonGuard) Lookup(req CacheRequest) (LookupResult, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if !strings.HasPrefix(req.Path, "/") {
		return LookupResult{}, ErrInvalidRequest
	}

	now := g.now
	policy := g.policies[req.Path]
	if policy == nil {
		g.countMissLocked(now, req.Path, reasonMiss)
		return LookupResult{Hit: false, Reason: reasonMiss}, nil
	}

	authMaterial := canonicalHeaderToken(req.Headers, "Authorization")
	cookieMaterial := canonicalHeaderToken(req.Headers, "Cookie")
	key := computeVariantKey(req.Path, policy.generation, policy.vary, req.Headers)

	variant := g.entries[key]
	if variant == nil {
		// On a private-locked path every unresolved key is a fail-closed
		// private rejection: anonymous callers and non-matching credentials
		// alike must not observe the credentialed variant.
		reason := reasonMiss
		if policy.private {
			reason = reasonPrivate
		}
		g.countMissLocked(now, req.Path, reason)
		return LookupResult{Hit: false, Key: key, Reason: reason}, nil
	}

	entry := variant.entry
	if entry.Generation != policy.generation {
		delete(g.entries, key)
		g.counters.Invalidated++
		g.appendAuditLocked(now, req.Path, actionInvalidated, reasonStale)
		g.countMissLocked(now, req.Path, reasonStale)
		return LookupResult{Hit: false, Key: key, Reason: reasonStale}, nil
	}

	if entry.ExpiresAt <= now {
		delete(g.entries, key)
		g.counters.Invalidated++
		g.appendAuditLocked(now, req.Path, actionInvalidated, reasonExpired)
		g.countMissLocked(now, req.Path, reasonExpired)
		return LookupResult{Hit: false, Key: key, Reason: reasonExpired}, nil
	}

	if entry.Private && (variant.authMaterial != authMaterial || variant.cookieMaterial != cookieMaterial) {
		// Defensive fingerprint check; the key already separates credentials.
		g.countMissLocked(now, req.Path, reasonPrivate)
		return LookupResult{Hit: false, Key: key, Reason: reasonPrivate}, nil
	}

	g.counters.Hits++
	g.appendAuditLocked(now, req.Path, actionHit, "")
	return LookupResult{Hit: true, Entry: cloneEntry(entry), Key: entry.Key, Reason: ""}, nil
}

// Invalidate removes every variant of one path and advances its generation.
// It returns the number of removed variants; an unknown path yields zero.
func (g *CachePoisonGuard) Invalidate(path string) int {
	g.mu.Lock()
	defer g.mu.Unlock()

	policy := g.policies[path]
	if policy == nil {
		return 0
	}
	removed := g.invalidatePathEntriesLocked(path, "path_invalidate")
	policy.generation++
	return removed
}

// InvalidateKey removes one stored variant by its key.
func (g *CachePoisonGuard) InvalidateKey(key string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if strings.TrimSpace(key) == "" {
		return ErrInvalidRequest
	}
	variant, ok := g.entries[key]
	if !ok {
		return ErrEntryNotFound
	}
	path := variant.entry.Path
	delete(g.entries, key)
	g.counters.Invalidated++
	g.appendAuditLocked(g.now, path, actionInvalidated, "key_invalidate")
	return nil
}

// Policy reports the current variant policy of one path. All slices are
// independent copies owned by the caller.
func (g *CachePoisonGuard) Policy(path string) (CachePolicy, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	policy, ok := g.policies[path]
	if !ok {
		return CachePolicy{}, false
	}
	return CachePolicy{
		Path:       policy.path,
		Vary:       cloneStrings(policy.vary),
		Private:    policy.private,
		Generation: policy.generation,
		Entries:    g.countPathEntriesLocked(path),
	}, true
}

// Audit returns the retained audit events from oldest to newest.
func (g *CachePoisonGuard) Audit() []AuditEvent {
	g.mu.Lock()
	defer g.mu.Unlock()
	events := make([]AuditEvent, len(g.audit))
	copy(events, g.audit)
	return events
}

// Stats reports current entries and cumulative counters.
func (g *CachePoisonGuard) Stats() CacheStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	return CacheStats{
		Entries:     len(g.entries),
		Hits:        g.counters.Hits,
		Misses:      g.counters.Misses,
		Stored:      g.counters.Stored,
		Rejected:    g.counters.Rejected,
		Invalidated: g.counters.Invalidated,
		Evicted:     g.counters.Evicted,
	}
}

// Snapshot exports policies, variants, the logical clock, cumulative counters
// and the audit trail as one versioned JSON payload.
func (g *CachePoisonGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	snap := snapshotFile{
		Magic:    snapshotMagic,
		Version:  snapshotVersion,
		Now:      g.now,
		Config:   g.cfg,
		Policies: make([]CachePolicy, 0, len(g.policies)),
		Entries:  make([]snapshotEntry, 0, len(g.entries)),
		Audit:    append([]AuditEvent(nil), g.audit...),
		Stats: CacheStats{
			Entries:     len(g.entries),
			Hits:        g.counters.Hits,
			Misses:      g.counters.Misses,
			Stored:      g.counters.Stored,
			Rejected:    g.counters.Rejected,
			Invalidated: g.counters.Invalidated,
			Evicted:     g.counters.Evicted,
		},
	}
	for _, policy := range g.policies {
		snap.Policies = append(snap.Policies, CachePolicy{
			Path:       policy.path,
			Vary:       cloneStrings(policy.vary),
			Private:    policy.private,
			Generation: policy.generation,
			Entries:    g.countPathEntriesLocked(policy.path),
		})
	}
	for _, variant := range g.entries {
		snap.Entries = append(snap.Entries, snapshotEntry{
			CacheEntry:     cloneEntry(variant.entry),
			AuthMaterial:   variant.authMaterial,
			CookieMaterial: variant.cookieMaterial,
		})
	}

	data, err := json.Marshal(snap)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the whole guard state from a snapshot. Any unrecognized or
// inconsistent payload returns ErrBadSnapshot and leaves the live state
// untouched.
func (g *CachePoisonGuard) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snap snapshotFile
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Magic != snapshotMagic || snap.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	policies := make(map[string]*pathPolicy, len(snap.Policies))
	for _, declared := range snap.Policies {
		if !strings.HasPrefix(declared.Path, "/") {
			return ErrBadSnapshot
		}
		policies[declared.Path] = &pathPolicy{
			path:       declared.Path,
			vary:       normalizeDeclaredVary(declared.Vary),
			private:    declared.Private,
			generation: declared.Generation,
		}
	}

	entries := make(map[string]*storedVariant, len(snap.Entries))
	for _, storedRecord := range snap.Entries {
		stored := storedRecord.CacheEntry
		if stored.Key == "" || !strings.HasPrefix(stored.Path, "/") {
			return ErrBadSnapshot
		}
		if _, exists := entries[stored.Key]; exists {
			return ErrBadSnapshot
		}
		stored.Vary = normalizeDeclaredVary(stored.Vary)
		entries[stored.Key] = &storedVariant{
			entry:          stored,
			authMaterial:   storedRecord.AuthMaterial,
			cookieMaterial: storedRecord.CookieMaterial,
		}
		if _, ok := policies[stored.Path]; !ok {
			policies[stored.Path] = &pathPolicy{
				path:       stored.Path,
				vary:       cloneStrings(stored.Vary),
				private:    stored.Private,
				generation: stored.Generation,
			}
		}
	}

	audit := append([]AuditEvent(nil), snap.Audit...)
	if g.cfg.MaxAuditEvents > 0 && len(audit) > g.cfg.MaxAuditEvents {
		audit = audit[len(audit)-g.cfg.MaxAuditEvents:]
	}

	counters := CacheStats{
		Hits:        snap.Stats.Hits,
		Misses:      snap.Stats.Misses,
		Stored:      snap.Stats.Stored,
		Rejected:    snap.Stats.Rejected,
		Invalidated: snap.Stats.Invalidated,
		Evicted:     snap.Stats.Evicted,
	}

	// Swap the complete state in one critical section so concurrent readers
	// observe either the old snapshot or the restored one, never a mix.
	g.mu.Lock()
	g.now = snap.Now
	g.policies = policies
	g.entries = entries
	g.audit = audit
	g.counters = counters
	g.mu.Unlock()
	return nil
}

// --- internal helpers; callers must hold g.mu where noted ---

func (g *CachePoisonGuard) rejectLocked(path string, err error, reason string) (CacheEntry, error) {
	g.counters.Rejected++
	g.appendAuditLocked(g.now, path, actionRejected, reason)
	return CacheEntry{}, err
}

func (g *CachePoisonGuard) countMissLocked(now int64, path, reason string) {
	g.counters.Misses++
	g.appendAuditLocked(now, path, actionMiss, reason)
}

func (g *CachePoisonGuard) appendAuditLocked(at int64, path, action, reason string) {
	if g.cfg.MaxAuditEvents <= 0 {
		g.audit = nil
		return
	}
	g.audit = append(g.audit, AuditEvent{At: at, Path: path, Action: action, Reason: reason})
	if len(g.audit) > g.cfg.MaxAuditEvents {
		g.audit = g.audit[len(g.audit)-g.cfg.MaxAuditEvents:]
	}
}

func (g *CachePoisonGuard) invalidatePathEntriesLocked(path, reason string) int {
	removed := 0
	for key, variant := range g.entries {
		if variant.entry.Path != path {
			continue
		}
		delete(g.entries, key)
		g.counters.Invalidated++
		g.appendAuditLocked(g.now, path, actionInvalidated, reason)
		removed++
	}
	return removed
}

func (g *CachePoisonGuard) countPathEntriesLocked(path string) int {
	count := 0
	for _, variant := range g.entries {
		if variant.entry.Path == path {
			count++
		}
	}
	return count
}

func (g *CachePoisonGuard) enforceBudgetLocked() {
	if g.cfg.MaxVariants <= 0 {
		return
	}
	for len(g.entries) > g.cfg.MaxVariants {
		g.evictOldestLocked()
	}
}

// evictOldestLocked removes the variant with the earliest StoredAt; ties are
// broken by the variant key in lexicographic order.
func (g *CachePoisonGuard) evictOldestLocked() {
	victimKey := ""
	var victim *storedVariant
	for key, variant := range g.entries {
		if victim == nil ||
			variant.entry.StoredAt < victim.entry.StoredAt ||
			(variant.entry.StoredAt == victim.entry.StoredAt && key < victimKey) {
			victim = variant
			victimKey = key
		}
	}
	if victim == nil {
		return
	}
	delete(g.entries, victimKey)
	g.counters.Evicted++
}

// normalizeVaryFields splits every Vary header value on commas, trims each
// token, lower-cases it, drops duplicates and sorts the result. A standalone
// wildcard token reports wildcard=true.
func normalizeVaryFields(headers map[string][]string) (fields []string, wildcard bool) {
	seen := make(map[string]struct{})
	for key, values := range headers {
		if !strings.EqualFold(key, "Vary") {
			continue
		}
		for _, raw := range values {
			for _, part := range strings.Split(raw, ",") {
				token := strings.ToLower(strings.TrimSpace(part))
				if token == "" {
					continue
				}
				if token == "*" {
					wildcard = true
					continue
				}
				if _, dup := seen[token]; dup {
					continue
				}
				seen[token] = struct{}{}
				fields = append(fields, token)
			}
		}
	}
	sort.Strings(fields)
	return fields, wildcard
}

// normalizeDeclaredVary applies the same trim/lower/dedupe/sort normalization
// to a persisted or reported Vary slice.
func normalizeDeclaredVary(values []string) []string {
	seen := make(map[string]struct{})
	fields := make([]string, 0, len(values))
	for _, raw := range values {
		for _, part := range strings.Split(raw, ",") {
			token := strings.ToLower(strings.TrimSpace(part))
			if token == "" || token == "*" {
				continue
			}
			if _, dup := seen[token]; dup {
				continue
			}
			seen[token] = struct{}{}
			fields = append(fields, token)
		}
	}
	sort.Strings(fields)
	return fields
}

// parseCacheControl extracts the smallest positive max-age across all
// Cache-Control values, applies the optional MaxTTL ceiling and reports the
// private directive. A no-store directive or a missing/non-positive/non-integer
// max-age makes the response non-cacheable.
func parseCacheControl(headers map[string][]string, maxTTL int64) (ttl int64, private bool, cacheable bool) {
	minAge := int64(-1)
	hasMaxAge := false
	for key, values := range headers {
		if !strings.EqualFold(key, "Cache-Control") {
			continue
		}
		for _, raw := range values {
			for _, directive := range strings.Split(raw, ",") {
				directive = strings.TrimSpace(directive)
				if directive == "" {
					continue
				}
				name := directive
				value := ""
				if eq := strings.IndexByte(directive, '='); eq >= 0 {
					name = strings.TrimSpace(directive[:eq])
					value = strings.TrimSpace(directive[eq+1:])
				}
				switch strings.ToLower(name) {
				case "no-store":
					return 0, false, false
				case "private":
					private = true
				case "max-age":
					seconds, err := strconv.ParseInt(value, 10, 64)
					if err != nil || seconds <= 0 {
						return 0, false, false
					}
					hasMaxAge = true
					if minAge < 0 || seconds < minAge {
						minAge = seconds
					}
				}
			}
		}
	}
	if !hasMaxAge {
		return 0, private, false
	}
	ttl = minAge
	if maxTTL > 0 && maxTTL < ttl {
		ttl = maxTTL
	}
	return ttl, private, true
}

// headerKeyExists reports whether a header name is present in the map using
// case-insensitive matching.
func headerKeyExists(headers map[string][]string, name string) bool {
	target := strings.ToLower(name)
	for key := range headers {
		if strings.ToLower(key) == target {
			return true
		}
	}
	return false
}

// canonicalHeaderToken renders a request header as a deterministic key
// fragment. A missing header is encoded differently from a present header
// with an empty value; multiple map keys that differ only by case are sorted
// so map iteration cannot change the key.
func canonicalHeaderToken(headers map[string][]string, name string) string {
	target := strings.ToLower(name)
	groups := make([]string, 0, 1)
	for key, values := range headers {
		if strings.ToLower(key) != target {
			continue
		}
		trimmed := make([]string, 0, len(values))
		for _, value := range values {
			trimmed = append(trimmed, strings.TrimSpace(value))
		}
		groups = append(groups, strings.Join(trimmed, ","))
	}
	if len(groups) == 0 {
		return "missing"
	}
	sort.Strings(groups)
	return "present:" + strings.Join(groups, "\x1f")
}

// computeVariantKey builds the canonical key material from the path,
// generation, the normalized declared Vary fields (with their request values)
// and the forced Authorization/Cookie fragments, then returns its SHA-256 hex
// digest. Only declared Vary fields plus the forced sensitive headers
// participate, and the normalized encoding is independent of map iteration
// and Vary token order.
func computeVariantKey(path string, generation int64, varyFields []string, headers map[string][]string) string {
	var material strings.Builder
	material.WriteString("cache-poison-guard/v1\n")
	fmt.Fprintf(&material, "path=%s\n", path)
	fmt.Fprintf(&material, "generation=%d\n", generation)
	fmt.Fprintf(&material, "vary-fields=%s\n", strings.Join(varyFields, ","))
	for _, field := range varyFields {
		fmt.Fprintf(&material, "vary:%s=%s\n", field, canonicalHeaderToken(headers, field))
	}
	fmt.Fprintf(&material, "authorization=%s\n", canonicalHeaderToken(headers, "Authorization"))
	fmt.Fprintf(&material, "cookie=%s\n", canonicalHeaderToken(headers, "Cookie"))
	sum := sha256.Sum256([]byte(material.String()))
	return hex.EncodeToString(sum[:])
}

func cloneStrings(values []string) []string {
	if len(values) == 0 {
		return []string{}
	}
	return append([]string(nil), values...)
}

func cloneEntry(entry CacheEntry) CacheEntry {
	entry.Vary = cloneStrings(entry.Vary)
	return entry
}

func equalStringSlices(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
