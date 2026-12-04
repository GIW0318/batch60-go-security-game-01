package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
	"time"
)

// Errors reported while issuing and exchanging delegation grants.
var (
	ErrInvalidRequest    = errors.New("invalid request")
	ErrGrantNotFound     = errors.New("grant not found")
	ErrGrantInactive     = errors.New("grant inactive")
	ErrScopeExpansion    = errors.New("scope expansion rejected")
	ErrLifetimeExpansion = errors.New("lifetime expansion rejected")
	ErrChainDepth        = errors.New("chain depth exceeded")
	ErrScopeBudget       = errors.New("scope budget exhausted")
	ErrBadSnapshot       = errors.New("malformed grant snapshot")
)

const (
	snapshotMagic   = "gsb-token-exchange-chain"
	snapshotVersion = 1
)

// ChainConfig carries the chain depth and per-grant scope bounds. A
// non-positive value means no bound.
type ChainConfig struct {
	MaxChainDepth int
	MaxScopeItems int
}

// GrantState is the lifecycle state of one delegated grant.
type GrantState string

// Grant states.
const (
	GrantActive  GrantState = "active"
	GrantRevoked GrantState = "revoked"
	GrantExpired GrantState = "expired"
)

// Grant is one node of a delegation chain.
type Grant struct {
	GrantID   string
	ParentID  string
	SubjectID string
	Scope     []string
	Depth     int
	State     GrantState
	IssuedAt  time.Time
	ExpiresAt time.Time
	RevokedAt time.Time
}

// ChainStats reports the current chain occupancy.
type ChainStats struct {
	Grants   int
	Active   int
	Revoked  int
	Expired  int
	MaxDepth int
}

type grantRecord struct {
	grant Grant
}

// TokenExchangeChain owns root grants, their descended exchanges and the
// monotonic narrowing of scope and lifetime along each chain.
type TokenExchangeChain struct {
	cfg    ChainConfig
	now    time.Time
	mu     sync.Mutex
	seq    int64
	grants map[string]*grantRecord
}

// NewTokenExchangeChain builds an empty chain with the given bounds.
func NewTokenExchangeChain(cfg ChainConfig) *TokenExchangeChain {
	return &TokenExchangeChain{
		cfg:    cfg,
		now:    time.Now(),
		grants: make(map[string]*grantRecord),
	}
}

// Config returns the limits the chain was built with.
func (c *TokenExchangeChain) Config() ChainConfig {
	return c.cfg
}

// SetNow moves the module clock used for issuance, exchange and expiry.
func (c *TokenExchangeChain) SetNow(now time.Time) {
	c.mu.Lock()
	c.now = now
	c.mu.Unlock()
}

// IssueRoot registers a root grant with an initial subject and scope.
func (c *TokenExchangeChain) IssueRoot(subjectID string, scope []string, lifetime time.Duration) (Grant, error) {
	subjectID = strings.TrimSpace(subjectID)
	if subjectID == "" || lifetime <= 0 {
		return Grant{}, ErrInvalidRequest
	}

	normalized, err := normalizeScope(scope)
	if err != nil {
		return Grant{}, err
	}
	if c.cfg.MaxScopeItems > 0 && len(normalized) > c.cfg.MaxScopeItems {
		return Grant{}, ErrScopeBudget
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	now := c.now
	grant := Grant{
		ParentID:  "",
		SubjectID: subjectID,
		Scope:     cloneScope(normalized),
		Depth:     0,
		State:     GrantActive,
		IssuedAt:  now,
		ExpiresAt: now.Add(lifetime),
	}
	grant.GrantID = c.allocateGrantIDLocked()
	c.grants[grant.GrantID] = &grantRecord{grant: grant}
	return cloneGrant(grant), nil
}

// Exchange derives a narrower child grant from an active parent grant.
func (c *TokenExchangeChain) Exchange(parentID, subjectID string, scope []string, lifetime time.Duration) (Grant, error) {
	if strings.TrimSpace(parentID) == "" {
		return Grant{}, ErrInvalidRequest
	}

	subjectID = strings.TrimSpace(subjectID)
	if subjectID == "" || lifetime <= 0 {
		return Grant{}, ErrInvalidRequest
	}

	normalized, err := normalizeScope(scope)
	if err != nil {
		return Grant{}, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	parent, ok := c.grants[parentID]
	if !ok {
		return Grant{}, ErrGrantNotFound
	}
	if parent.grant.State != GrantActive || !c.now.Before(parent.grant.ExpiresAt) {
		return Grant{}, ErrGrantInactive
	}

	if c.cfg.MaxScopeItems > 0 && len(normalized) > c.cfg.MaxScopeItems {
		return Grant{}, ErrScopeBudget
	}
	if !isScopeSubset(normalized, parent.grant.Scope) {
		return Grant{}, ErrScopeExpansion
	}

	remaining := parent.grant.ExpiresAt.Sub(c.now)
	if lifetime > remaining {
		return Grant{}, ErrLifetimeExpansion
	}

	childDepth := parent.grant.Depth + 1
	if c.cfg.MaxChainDepth > 0 && childDepth > c.cfg.MaxChainDepth {
		return Grant{}, ErrChainDepth
	}

	expiresAt := c.now.Add(lifetime)
	if expiresAt.After(parent.grant.ExpiresAt) {
		return Grant{}, ErrLifetimeExpansion
	}

	child := Grant{
		ParentID:  parentID,
		SubjectID: subjectID,
		Scope:     cloneScope(normalized),
		Depth:     childDepth,
		State:     GrantActive,
		IssuedAt:  c.now,
		ExpiresAt: expiresAt,
	}
	child.GrantID = c.allocateGrantIDLocked()
	c.grants[child.GrantID] = &grantRecord{grant: child}
	return cloneGrant(child), nil
}

// Revoke revokes one grant and every descendant, returning the number newly
// revoked.
func (c *TokenExchangeChain) Revoke(grantID string) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if _, ok := c.grants[grantID]; !ok {
		return 0, ErrGrantNotFound
	}

	children := make(map[string][]string, len(c.grants))
	for id, record := range c.grants {
		if record.grant.ParentID != "" {
			children[record.grant.ParentID] = append(children[record.grant.ParentID], id)
		}
	}

	count := 0
	stack := []string{grantID}
	for len(stack) > 0 {
		id := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		record, ok := c.grants[id]
		if !ok {
			continue
		}
		if record.grant.State != GrantRevoked {
			record.grant.State = GrantRevoked
			record.grant.RevokedAt = c.now
			count++
		}
		stack = append(stack, children[id]...)
	}
	return count, nil
}

// Lookup returns a copy of one grant.
func (c *TokenExchangeChain) Lookup(grantID string) (Grant, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	record, ok := c.grants[grantID]
	if !ok {
		return Grant{}, false
	}
	return cloneGrant(record.grant), true
}

// ScopeOf returns a copy of the scope carried by one grant.
func (c *TokenExchangeChain) ScopeOf(grantID string) ([]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	record, ok := c.grants[grantID]
	if !ok {
		return nil, ErrGrantNotFound
	}
	return cloneScope(record.grant.Scope), nil
}

// SweepExpired moves expired active grants into the expired tombstone state.
func (c *TokenExchangeChain) SweepExpired() int {
	c.mu.Lock()
	defer c.mu.Unlock()

	count := 0
	for _, record := range c.grants {
		if record.grant.State == GrantActive && !c.now.Before(record.grant.ExpiresAt) {
			record.grant.State = GrantExpired
			count++
		}
	}
	return count
}

// Stats reports grant counts and the deepest observed depth.
func (c *TokenExchangeChain) Stats() ChainStats {
	c.mu.Lock()
	defer c.mu.Unlock()

	stats := ChainStats{Grants: len(c.grants)}
	for _, record := range c.grants {
		switch record.grant.State {
		case GrantActive:
			stats.Active++
		case GrantRevoked:
			stats.Revoked++
		case GrantExpired:
			stats.Expired++
		}
		if record.grant.Depth > stats.MaxDepth {
			stats.MaxDepth = record.grant.Depth
		}
	}
	return stats
}

// Snapshot exports the sequence and all grants with their parent links.
func (c *TokenExchangeChain) Snapshot() ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	grants := make([]Grant, 0, len(c.grants))
	for _, record := range c.grants {
		grants = append(grants, cloneGrant(record.grant))
	}
	sort.Slice(grants, func(i, j int) bool {
		return grants[i].GrantID < grants[j].GrantID
	})

	envelope := snapshotEnvelope{
		Magic:   snapshotMagic,
		Version: snapshotVersion,
		Seq:     c.seq,
		Grants:  grants,
	}
	data, err := json.Marshal(envelope)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the whole chain state from a snapshot.
func (c *TokenExchangeChain) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var envelope snapshotEnvelope
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&envelope); err != nil {
		return ErrBadSnapshot
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return ErrBadSnapshot
	}
	if envelope.Magic != snapshotMagic || envelope.Version != snapshotVersion || envelope.Seq < 0 {
		return ErrBadSnapshot
	}

	restored := make(map[string]*grantRecord, len(envelope.Grants))
	for _, grant := range envelope.Grants {
		if err := validateSnapshotGrant(grant); err != nil {
			return ErrBadSnapshot
		}
		if _, exists := restored[grant.GrantID]; exists {
			return ErrBadSnapshot
		}
		restored[grant.GrantID] = &grantRecord{grant: cloneGrant(grant)}
	}

	for _, grant := range envelope.Grants {
		if grant.ParentID == "" {
			if grant.Depth != 0 {
				return ErrBadSnapshot
			}
			continue
		}
		parent, ok := restored[grant.ParentID]
		if !ok || parent.grant.Depth+1 != grant.Depth {
			return ErrBadSnapshot
		}
		if !isScopeSubset(grant.Scope, parent.grant.Scope) || grant.ExpiresAt.After(parent.grant.ExpiresAt) {
			return ErrBadSnapshot
		}
		if parent.grant.State == GrantRevoked && grant.State != GrantRevoked {
			return ErrBadSnapshot
		}
		if parent.grant.State == GrantExpired && grant.State == GrantActive {
			return ErrBadSnapshot
		}
	}

	c.mu.Lock()
	c.seq = envelope.Seq
	c.grants = restored
	c.mu.Unlock()
	return nil
}

type snapshotEnvelope struct {
	Magic   string  `json:"magic"`
	Version int     `json:"version"`
	Seq     int64   `json:"seq"`
	Grants  []Grant `json:"grants"`
}

func normalizeScope(scope []string) ([]string, error) {
	if len(scope) == 0 {
		return nil, ErrInvalidRequest
	}

	seen := make(map[string]struct{}, len(scope))
	normalized := make([]string, 0, len(scope))
	for _, raw := range scope {
		item := strings.TrimSpace(raw)
		if item == "" {
			return nil, ErrInvalidRequest
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		normalized = append(normalized, item)
	}
	sort.Strings(normalized)
	return normalized, nil
}

func isScopeSubset(child, parent []string) bool {
	parentScope := make(map[string]struct{}, len(parent))
	for _, item := range parent {
		parentScope[item] = struct{}{}
	}
	for _, item := range child {
		if _, ok := parentScope[item]; !ok {
			return false
		}
	}
	return true
}

func cloneScope(scope []string) []string {
	if scope == nil {
		return nil
	}
	copyOfScope := make([]string, len(scope))
	copy(copyOfScope, scope)
	return copyOfScope
}

func cloneGrant(grant Grant) Grant {
	grant.Scope = cloneScope(grant.Scope)
	return grant
}

func (c *TokenExchangeChain) allocateGrantIDLocked() string {
	for {
		c.seq++
		id := fmt.Sprintf("grant-%d", c.seq)
		if _, exists := c.grants[id]; !exists {
			return id
		}
	}
}

func validateSnapshotGrant(grant Grant) error {
	if grant.GrantID == "" || strings.TrimSpace(grant.SubjectID) == "" || grant.Depth < 0 {
		return ErrBadSnapshot
	}
	if len(grant.Scope) == 0 {
		return ErrBadSnapshot
	}
	for i, item := range grant.Scope {
		if strings.TrimSpace(item) == "" {
			return ErrBadSnapshot
		}
		if i > 0 && grant.Scope[i-1] >= item {
			return ErrBadSnapshot
		}
	}
	switch grant.State {
	case GrantActive, GrantRevoked, GrantExpired:
	default:
		return ErrBadSnapshot
	}
	if grant.ExpiresAt.Before(grant.IssuedAt) {
		return ErrBadSnapshot
	}
	return nil
}
