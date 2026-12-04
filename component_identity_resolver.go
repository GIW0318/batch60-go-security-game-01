package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering components and resolving identities.
var (
	ErrInvalidComponent  = errors.New("invalid component")
	ErrInvalidVersion    = errors.New("invalid version")
	ErrComponentExists   = errors.New("component already exists")
	ErrComponentNotFound = errors.New("component not found")
	ErrIdentityNotFound  = errors.New("identity not found")
	ErrComponentBudget   = errors.New("component budget exhausted")
	ErrIdentityBudget    = errors.New("identity budget exhausted")
	ErrBadSnapshot       = errors.New("malformed component snapshot")
)

// ResolverConfig carries the bounds on components and identities.
type ResolverConfig struct {
	MaxComponents int
	MaxIdentities int
}

// IdentityState is the merge state of one component identity.
type IdentityState string

const (
	IdentityCandidate     IdentityState = "candidate"
	IdentityMerged        IdentityState = "merged"
	IdentityDistinguished IdentityState = "distinguished"
)

// Component is one component reported by a scanner with its version interval.
type Component struct {
	ID          string
	Namespace   string
	Name        string
	VersionLow  string
	VersionHigh string
}

// Identity is one resolved component identity.
type Identity struct {
	ID          string
	Namespace   string
	Name        string
	VersionLow  string
	VersionHigh string
	State       IdentityState
	Components  int
}

// ResolverStats reports components, identities and state counts.
type ResolverStats struct {
	Components    int
	Identities    int
	Candidate     int
	Merged        int
	Distinguished int
	Removed       int
}

// ComponentIdentityResolver owns components and the identities they resolve
// into.
type ComponentIdentityResolver struct {
	cfg ResolverConfig
	mu  sync.Mutex
}

// NewComponentIdentityResolver builds an empty resolver with the given bounds.
func NewComponentIdentityResolver(cfg ResolverConfig) *ComponentIdentityResolver {
	return &ComponentIdentityResolver{cfg: cfg}
}

// Config returns the limits the resolver was built with.
func (r *ComponentIdentityResolver) Config() ResolverConfig {
	return r.cfg
}

// AddComponent registers one component and returns its identity.
func (r *ComponentIdentityResolver) AddComponent(c Component) (Identity, error) {
	return Identity{}, errNotImplemented
}

// RemoveComponent removes one component from its identity.
func (r *ComponentIdentityResolver) RemoveComponent(componentID string) error {
	return errNotImplemented
}

// Lookup returns one identity by identifier.
func (r *ComponentIdentityResolver) Lookup(identityID string) (Identity, bool) {
	return Identity{}, false
}

// Identities returns every identity ordered by identifier.
func (r *ComponentIdentityResolver) Identities() []Identity {
	return nil
}

// Components returns every component ordered by identifier.
func (r *ComponentIdentityResolver) Components() []Component {
	return nil
}

// Distinguish marks one identity as explicitly distinct and closes automatic
// merging for it.
func (r *ComponentIdentityResolver) Distinguish(identityID string) error {
	return errNotImplemented
}

// CompareVersions compares two dotted numeric versions.
func (r *ComponentIdentityResolver) CompareVersions(a, b string) (int, error) {
	return 0, errNotImplemented
}

// Stats reports component, identity and state counts.
func (r *ComponentIdentityResolver) Stats() ResolverStats {
	return ResolverStats{}
}

// Snapshot exports components, identities and counters.
func (r *ComponentIdentityResolver) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole resolver state from a snapshot.
func (r *ComponentIdentityResolver) Restore(data []byte) error {
	return errNotImplemented
}
