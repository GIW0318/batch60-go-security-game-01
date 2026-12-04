package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// Errors reported while issuing, delegating, authorizing and revoking grants.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrGrantNotFound   = errors.New("grant not found")
	ErrGrantRevoked    = errors.New("grant revoked")
	ErrNotGrantHolder  = errors.New("actor does not hold the grant")
	ErrNotGrantIssuer  = errors.New("actor did not issue the grant")
	ErrScopeNotCovered = errors.New("scope not covered by the parent grant")
	ErrDepthLimit      = errors.New("delegation depth limit reached")
	ErrBadSnapshot     = errors.New("malformed delegation snapshot")
)

const delegationSnapshotVersion = 1

// DelegationConfig carries the bound on how many times a grant may be passed
// down. A negative value means no bound; zero allows no further delegation.
type DelegationConfig struct {
	MaxDepth int
}

// DelegationState is the lifecycle position of one grant.
type DelegationState string

const (
	// DelegationStateGranted marks a grant that exists and is usable.
	DelegationStateGranted DelegationState = "granted"
	// DelegationStateDelegated marks a grant that was passed onward but is
	// still usable by its holder.
	DelegationStateDelegated DelegationState = "delegated"
	// DelegationStateRevoked marks a grant that is no longer usable.
	DelegationStateRevoked DelegationState = "revoked"
)

// Delegation is one link of a grant chain.
type Delegation struct {
	GrantID   string
	RootID    string
	GrantorID string
	GranteeID string
	Scope     string
	Depth     int
	State     DelegationState
	ParentID  string
	CreatedAt time.Time
	RevokedAt time.Time
}

// DelegationStats reports chain occupancy.
type DelegationStats struct {
	Grants    int
	Active    int
	Delegated int
	Revoked   int
	Roots     int
}

type rootGrantKey struct {
	grantorID string
	granteeID string
	scope     string
}

type childGrantKey struct {
	parentID  string
	granteeID string
	scope     string
}

type delegationSnapshot struct {
	Version int              `json:"version"`
	Config  DelegationConfig `json:"config"`
	NextID  uint64           `json:"next_id"`
	Grants  []Delegation     `json:"grants"`
}

type restoredChain struct {
	config     DelegationConfig
	nextID     uint64
	grants     map[string]*Delegation
	order      []string
	children   map[string][]string
	rootIndex  map[rootGrantKey]string
	childIndex map[childGrantKey]string
}

// DelegationGrantChain owns root grants, the links passed down from them and
// the revocation state of every link.
type DelegationGrantChain struct {
	cfg DelegationConfig
	now time.Time
	mu  sync.Mutex

	grants     map[string]*Delegation
	order      []string
	children   map[string][]string
	nextID     uint64
	rootIndex  map[rootGrantKey]string
	childIndex map[childGrantKey]string
}

// NewDelegationGrantChain builds an empty chain with the given depth bound.
func NewDelegationGrantChain(cfg DelegationConfig) *DelegationGrantChain {
	return &DelegationGrantChain{
		cfg:        cfg,
		grants:     make(map[string]*Delegation),
		children:   make(map[string][]string),
		rootIndex:  make(map[rootGrantKey]string),
		childIndex: make(map[childGrantKey]string),
	}
}

// Config returns the limits the chain was built with.
func (c *DelegationGrantChain) Config() DelegationConfig {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cfg
}

// SetNow moves the module clock used for grant timestamps.
func (c *DelegationGrantChain) SetNow(now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = now
}

// Grant issues a root grant from one principal to one grantee.
func (c *DelegationGrantChain) Grant(rootID, granteeID, scope string) (Delegation, error) {
	if isBlankIdentifier(rootID) || isBlankIdentifier(granteeID) || rootID == granteeID || !validScope(scope) {
		return Delegation{}, ErrInvalidRequest
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	key := rootGrantKey{grantorID: rootID, granteeID: granteeID, scope: scope}
	if existingID, ok := c.rootIndex[key]; ok {
		existing := c.grants[existingID]
		if existing.State != DelegationStateRevoked {
			return *existing, nil
		}
	}

	grant := &Delegation{
		GrantID:   c.newGrantIDLocked(),
		RootID:    rootID,
		GrantorID: rootID,
		GranteeID: granteeID,
		Scope:     scope,
		Depth:     0,
		State:     DelegationStateGranted,
		CreatedAt: c.currentTimeLocked(),
	}
	c.grants[grant.GrantID] = grant
	c.order = append(c.order, grant.GrantID)
	c.rootIndex[key] = grant.GrantID
	return *grant, nil
}

// Delegate passes an existing grant down one level with an equal or narrower
// scope.
func (c *DelegationGrantChain) Delegate(actorID, parentGrantID, granteeID, scope string) (Delegation, error) {
	if isBlankIdentifier(actorID) || isBlankIdentifier(parentGrantID) || isBlankIdentifier(granteeID) || scope == "" {
		return Delegation{}, ErrInvalidRequest
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	parent, ok := c.grants[parentGrantID]
	if !ok {
		return Delegation{}, ErrGrantNotFound
	}
	if err := c.checkChainActiveLocked(parentGrantID); err != nil {
		return Delegation{}, err
	}
	if parent.GranteeID != actorID {
		return Delegation{}, ErrNotGrantHolder
	}
	if !scopeCovered(parent.Scope, scope) {
		return Delegation{}, ErrScopeNotCovered
	}
	if c.cfg.MaxDepth >= 0 && parent.Depth+1 > c.cfg.MaxDepth {
		return Delegation{}, ErrDepthLimit
	}

	key := childGrantKey{parentID: parentGrantID, granteeID: granteeID, scope: scope}
	if existingID, ok := c.childIndex[key]; ok {
		existing := c.grants[existingID]
		if existing.State == DelegationStateRevoked {
			return Delegation{}, ErrGrantRevoked
		}
		return *existing, nil
	}

	child := &Delegation{
		GrantID:   c.newGrantIDLocked(),
		RootID:    parent.RootID,
		GrantorID: actorID,
		GranteeID: granteeID,
		Scope:     scope,
		Depth:     parent.Depth + 1,
		State:     DelegationStateGranted,
		ParentID:  parent.GrantID,
		CreatedAt: c.currentTimeLocked(),
	}
	c.grants[child.GrantID] = child
	c.order = append(c.order, child.GrantID)
	c.children[parent.GrantID] = append(c.children[parent.GrantID], child.GrantID)
	c.childIndex[key] = child.GrantID
	if parent.State == DelegationStateGranted {
		parent.State = DelegationStateDelegated
	}
	return *child, nil
}

// Authorize checks that a grant is active, that every ancestor is active and
// that the requested scope is covered.
func (c *DelegationGrantChain) Authorize(grantID, scope string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if _, ok := c.grants[grantID]; !ok {
		return ErrGrantNotFound
	}
	if err := c.checkChainActiveLocked(grantID); err != nil {
		return err
	}
	target := c.grants[grantID]
	if !scopeCovered(target.Scope, scope) {
		return ErrScopeNotCovered
	}
	return nil
}

// Revoke retires a grant and every grant passed down from it.
func (c *DelegationGrantChain) Revoke(actorID, grantID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	target, ok := c.grants[grantID]
	if !ok {
		return ErrGrantNotFound
	}
	if target.GrantorID != actorID {
		return ErrNotGrantIssuer
	}
	if target.State == DelegationStateRevoked {
		return nil
	}

	revokedAt := c.currentTimeLocked()
	queue := []string{grantID}
	for len(queue) > 0 {
		currentID := queue[0]
		queue = queue[1:]
		current := c.grants[currentID]
		if current.State != DelegationStateRevoked {
			current.State = DelegationStateRevoked
			current.RevokedAt = revokedAt
		}
		queue = append(queue, c.children[currentID]...)
	}
	return nil
}

// Lookup returns one stored grant.
func (c *DelegationGrantChain) Lookup(grantID string) (Delegation, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	grant, ok := c.grants[grantID]
	if !ok {
		return Delegation{}, false
	}
	return *grant, true
}

// Chain returns the ancestor path of a grant from its root to the grant
// itself.
func (c *DelegationGrantChain) Chain(grantID string) ([]Delegation, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if _, ok := c.grants[grantID]; !ok {
		return nil, ErrGrantNotFound
	}

	reversed := make([]Delegation, 0)
	for currentID := grantID; currentID != ""; {
		grant, ok := c.grants[currentID]
		if !ok {
			return nil, ErrGrantNotFound
		}
		reversed = append(reversed, *grant)
		currentID = grant.ParentID
	}

	path := make([]Delegation, len(reversed))
	for index, grant := range reversed {
		path[len(reversed)-1-index] = grant
	}
	return path, nil
}

// Stats reports grants, active grants, delegated grants, revoked grants and
// roots.
func (c *DelegationGrantChain) Stats() DelegationStats {
	c.mu.Lock()
	defer c.mu.Unlock()

	stats := DelegationStats{Grants: len(c.grants)}
	for _, grant := range c.grants {
		if grant.ParentID == "" {
			stats.Roots++
		}
		switch grant.State {
		case DelegationStateRevoked:
			stats.Revoked++
		case DelegationStateDelegated:
			stats.Delegated++
			stats.Active++
		case DelegationStateGranted:
			stats.Active++
		}
	}
	return stats
}

// Snapshot exports grants, parent links and configuration.
func (c *DelegationGrantChain) Snapshot() ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	payload := delegationSnapshot{
		Version: delegationSnapshotVersion,
		Config:  c.cfg,
		NextID:  c.nextID,
		Grants:  make([]Delegation, 0, len(c.order)),
	}
	for _, grantID := range c.order {
		grant := c.grants[grantID]
		if grant == nil {
			return nil, ErrBadSnapshot
		}
		payload.Grants = append(payload.Grants, *grant)
	}
	return json.Marshal(payload)
}

// Restore replaces the whole chain state from a snapshot.
func (c *DelegationGrantChain) Restore(data []byte) error {
	restored, err := parseDelegationSnapshot(data)
	if err != nil {
		return err
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.cfg = restored.config
	c.nextID = restored.nextID
	c.grants = restored.grants
	c.order = restored.order
	c.children = restored.children
	c.rootIndex = restored.rootIndex
	c.childIndex = restored.childIndex
	return nil
}

func (c *DelegationGrantChain) newGrantIDLocked() string {
	c.nextID++
	return fmt.Sprintf("grant-%d", c.nextID)
}

func (c *DelegationGrantChain) currentTimeLocked() time.Time {
	if c.now.IsZero() {
		return time.Now()
	}
	return c.now
}

func (c *DelegationGrantChain) checkChainActiveLocked(grantID string) error {
	for currentID := grantID; currentID != ""; {
		grant, ok := c.grants[currentID]
		if !ok {
			return ErrGrantNotFound
		}
		if grant.State == DelegationStateRevoked {
			return ErrGrantRevoked
		}
		currentID = grant.ParentID
	}
	return nil
}

func isBlankIdentifier(value string) bool {
	return strings.TrimSpace(value) == ""
}

func validScope(scope string) bool {
	if scope == "" {
		return false
	}
	for _, segment := range strings.Split(scope, "/") {
		if segment == "" {
			return false
		}
	}
	return true
}

func scopeCovered(parentScope, requestedScope string) bool {
	if !validScope(requestedScope) {
		return false
	}
	parentSegments := strings.Split(parentScope, "/")
	requestedSegments := strings.Split(requestedScope, "/")
	if len(requestedSegments) < len(parentSegments) {
		return false
	}
	for index, segment := range parentSegments {
		if segment != requestedSegments[index] {
			return false
		}
	}
	return true
}

func parseDelegationSnapshot(data []byte) (*restoredChain, error) {
	if len(data) == 0 {
		return nil, ErrBadSnapshot
	}

	var payload delegationSnapshot
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrBadSnapshot, err)
	}
	if payload.Version != delegationSnapshotVersion {
		return nil, fmt.Errorf("%w: unsupported snapshot version", ErrBadSnapshot)
	}

	restored := &restoredChain{
		config:     payload.Config,
		nextID:     payload.NextID,
		grants:     make(map[string]*Delegation, len(payload.Grants)),
		order:      make([]string, 0, len(payload.Grants)),
		children:   make(map[string][]string),
		rootIndex:  make(map[rootGrantKey]string),
		childIndex: make(map[childGrantKey]string),
	}

	for index := range payload.Grants {
		grant := &payload.Grants[index]
		if grant.GrantID == "" || isBlankIdentifier(grant.RootID) ||
			isBlankIdentifier(grant.GrantorID) || isBlankIdentifier(grant.GranteeID) ||
			!validScope(grant.Scope) || grant.Depth < 0 {
			return nil, fmt.Errorf("%w: invalid grant record", ErrBadSnapshot)
		}
		if _, exists := restored.grants[grant.GrantID]; exists {
			return nil, fmt.Errorf("%w: duplicate grant id", ErrBadSnapshot)
		}
		switch grant.State {
		case DelegationStateGranted, DelegationStateDelegated:
			if !grant.RevokedAt.IsZero() {
				return nil, fmt.Errorf("%w: active grant has revocation time", ErrBadSnapshot)
			}
		case DelegationStateRevoked:
			if grant.RevokedAt.IsZero() {
				return nil, fmt.Errorf("%w: revoked grant lacks revocation time", ErrBadSnapshot)
			}
		default:
			return nil, fmt.Errorf("%w: unknown grant state", ErrBadSnapshot)
		}

		restored.grants[grant.GrantID] = grant
		restored.order = append(restored.order, grant.GrantID)
	}

	for _, grant := range payload.Grants {
		if grant.ParentID == "" {
			if grant.Depth != 0 || grant.RootID != grant.GrantorID {
				return nil, fmt.Errorf("%w: invalid root chain", ErrBadSnapshot)
			}
			restored.rootIndex[rootGrantKey{
				grantorID: grant.GrantorID,
				granteeID: grant.GranteeID,
				scope:     grant.Scope,
			}] = grant.GrantID
			continue
		}

		parent := restored.grants[grant.ParentID]
		if parent == nil {
			return nil, fmt.Errorf("%w: missing parent", ErrBadSnapshot)
		}
		if grant.Depth != parent.Depth+1 || grant.RootID != parent.RootID ||
			grant.GrantorID != parent.GranteeID || !scopeCovered(parent.Scope, grant.Scope) {
			return nil, fmt.Errorf("%w: invalid parent chain", ErrBadSnapshot)
		}
		if parent.State == DelegationStateRevoked && grant.State != DelegationStateRevoked {
			return nil, fmt.Errorf("%w: revoked ancestor has active descendant", ErrBadSnapshot)
		}

		restored.children[grant.ParentID] = append(restored.children[grant.ParentID], grant.GrantID)
		restored.childIndex[childGrantKey{
			parentID:  grant.ParentID,
			granteeID: grant.GranteeID,
			scope:     grant.Scope,
		}] = grant.GrantID
	}

	return restored, nil
}
