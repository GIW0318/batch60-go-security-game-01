package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering namespaces, publishing packages and
// resolving dependency paths.
var (
	ErrInvalidNamespace = errors.New("invalid namespace")
	ErrNamespaceExists  = errors.New("namespace already registered")
	ErrNamespaceOwned   = errors.New("namespace owned by another owner")
	ErrNamespaceUnknown = errors.New("namespace not registered")
	ErrInvalidPackage   = errors.New("invalid package spec")
	ErrInvalidVersion   = errors.New("invalid version")
	ErrPackageExists    = errors.New("package already exists")
	ErrPackageNotFound  = errors.New("package not found")
	ErrPackageBudget    = errors.New("package budget exhausted")
	ErrShadowBlocked    = errors.New("package blocked by namespace shadowing")
	ErrPackageBlocked   = errors.New("package blocked by policy")
	ErrAlreadyBlocked   = errors.New("package already blocked")
	ErrBadSnapshot      = errors.New("malformed namespace shadow snapshot")
)

// Config carries the hard bound on published package records. A non-positive
// value means no bound.
type Config struct {
	MaxPackages int
}

// NamespaceSpec describes one namespace registration.
type NamespaceSpec struct {
	Path     string
	Owner    string
	Official bool
}

// PackageSpec describes one package publication.
type PackageSpec struct {
	Namespace string
	Name      string
	Version   string
	Owner     string
	Scoped    bool
}

// PackageState is the lifecycle of one package record.
type PackageState int

// Package states.
const (
	StateAllowed PackageState = iota
	StateShadowed
	StateBlocked
)

// Package is one published package record.
type Package struct {
	Namespace   string
	Name        string
	Version     string
	Owner       string
	Scoped      bool
	State       PackageState
	BlockReason string
}

// Resolution is the outcome of resolving one dependency path.
type Resolution struct {
	Path    string
	Version string
	Package Package
}

// GuardStats reports namespace, package and resolution counters.
type GuardStats struct {
	OfficialNamespaces  int
	CommunityNamespaces int
	Packages            int
	Allowed             int
	Shadowed            int
	Blocked             int
	Resolutions         int
	Refusals            int
	Rejected            int
}

// NamespaceShadowGuard owns namespace registrations, package records and the
// shadowing decisions taken while resolving dependency paths.
type NamespaceShadowGuard struct {
	cfg Config
	mu  sync.Mutex
}

// NewNamespaceShadowGuard builds an empty guard with the given package bound.
func NewNamespaceShadowGuard(cfg Config) *NamespaceShadowGuard {
	return &NamespaceShadowGuard{cfg: cfg}
}

// Config returns the limits the guard was built with.
func (g *NamespaceShadowGuard) Config() Config {
	return g.cfg
}

// RegisterNamespace registers one community namespace or one official
// namespace. Registering the same path again with the same owner and the same
// official flag is accepted; an existing community namespace may be upgraded
// to official when the owner matches.
func (g *NamespaceShadowGuard) RegisterNamespace(spec NamespaceSpec) error {
	return errNotImplemented
}

// NamespaceOwner reports the owner and registration flag of one namespace.
func (g *NamespaceShadowGuard) NamespaceOwner(path string) (string, bool) {
	return "", false
}

// Publish records one package version and decides whether it shadows an
// official namespace.
func (g *NamespaceShadowGuard) Publish(spec PackageSpec) (Package, error) {
	return Package{}, errNotImplemented
}

// Resolve selects the most specific package for a dependency path, honouring
// the requested version when one is given.
func (g *NamespaceShadowGuard) Resolve(path, version string) (Resolution, error) {
	return Resolution{}, errNotImplemented
}

// Inspect returns one package record without changing guard state.
func (g *NamespaceShadowGuard) Inspect(path, version string) (Package, bool) {
	return Package{}, false
}

// StateOf returns the state of one package record.
func (g *NamespaceShadowGuard) StateOf(path, version string) (PackageState, bool) {
	return StateAllowed, false
}

// Block permanently blocks one package record for the given reason.
func (g *NamespaceShadowGuard) Block(path, version, reason string) error {
	return errNotImplemented
}

// Namespaces returns all registered namespace paths in ascending order.
func (g *NamespaceShadowGuard) Namespaces() []string {
	return nil
}

// Stats reports namespace, package and resolution counters.
func (g *NamespaceShadowGuard) Stats() GuardStats {
	return GuardStats{}
}

// Snapshot exports namespaces, package records, states and counters.
func (g *NamespaceShadowGuard) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole guard state from a snapshot.
func (g *NamespaceShadowGuard) Restore(data []byte) error {
	return errNotImplemented
}
