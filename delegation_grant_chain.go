package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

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

// DelegationGrantChain owns root grants, the links passed down from them and
// the revocation state of every link.
type DelegationGrantChain struct {
	cfg DelegationConfig
	now time.Time
	mu  sync.Mutex
}

// NewDelegationGrantChain builds an empty chain with the given depth bound.
func NewDelegationGrantChain(cfg DelegationConfig) *DelegationGrantChain {
	return &DelegationGrantChain{cfg: cfg}
}

// Config returns the limits the chain was built with.
func (c *DelegationGrantChain) Config() DelegationConfig {
	return c.cfg
}

// SetNow moves the module clock used for grant timestamps.
func (c *DelegationGrantChain) SetNow(now time.Time) {
	c.now = now
}

// Grant issues a root grant from one principal to one grantee.
func (c *DelegationGrantChain) Grant(rootID, granteeID, scope string) (Delegation, error) {
	return Delegation{}, errNotImplemented
}

// Delegate passes an existing grant down one level with an equal or narrower
// scope.
func (c *DelegationGrantChain) Delegate(actorID, parentGrantID, granteeID, scope string) (Delegation, error) {
	return Delegation{}, errNotImplemented
}

// Authorize checks that a grant is active, that every ancestor is active and
// that the requested scope is covered.
func (c *DelegationGrantChain) Authorize(grantID, scope string) error {
	return errNotImplemented
}

// Revoke retires a grant and every grant passed down from it.
func (c *DelegationGrantChain) Revoke(actorID, grantID string) error {
	return errNotImplemented
}

// Lookup returns one stored grant.
func (c *DelegationGrantChain) Lookup(grantID string) (Delegation, bool) {
	return Delegation{}, false
}

// Chain returns the ancestor path of a grant from its root to the grant
// itself.
func (c *DelegationGrantChain) Chain(grantID string) ([]Delegation, error) {
	return nil, errNotImplemented
}

// Stats reports grants, active grants, delegated grants, revoked grants and
// roots.
func (c *DelegationGrantChain) Stats() DelegationStats {
	return DelegationStats{}
}

// Snapshot exports grants, parent links and counters.
func (c *DelegationGrantChain) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole chain state from a snapshot.
func (c *DelegationGrantChain) Restore(data []byte) error {
	return errNotImplemented
}
