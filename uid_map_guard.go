package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while building and querying UID mappings.
var (
	ErrInvalidRequest    = errors.New("invalid request")
	ErrNamespaceExists   = errors.New("namespace already exists")
	ErrNamespaceNotFound = errors.New("namespace not found")
	ErrNamespaceBudget   = errors.New("namespace budget exhausted")
	ErrInvalidRange      = errors.New("invalid id range")
	ErrRangeBudget       = errors.New("range budget exhausted")
	ErrOutsideNotOwned   = errors.New("outside range is not owned by the parent")
	ErrInsideOverlap     = errors.New("inside ranges overlap")
	ErrOutsideOverlap    = errors.New("outside ranges overlap")
	ErrRangeNotFound     = errors.New("range not found")
	ErrRangeInUse        = errors.New("range is referenced by a child namespace")
	ErrRootNamespace     = errors.New("root namespace cannot be removed")
	ErrNamespaceInUse    = errors.New("namespace still has ranges or children")
	ErrBadSnapshot       = errors.New("malformed mapping snapshot")
)

// UidMapConfig carries the owner range and the limits enforced by the guard.
type UidMapConfig struct {
	MaxNamespaces int
	MaxRanges     int
	HostStart     uint32
	HostCount     uint32
}

// UidRange is one inside to outside interval mapping.
type UidRange struct {
	InsideStart  uint32
	OutsideStart uint32
	Count        uint32
}

// NamespaceInfo describes one user namespace.
type NamespaceInfo struct {
	ID     string
	Parent string
	Ranges int
	Mapped uint64
}

// Translation is one resolved identifier pair.
type Translation struct {
	Namespace string
	Inside    uint32
	Outside   uint32
}

// UidMapStats reports the namespace tree and mapping occupancy.
type UidMapStats struct {
	Namespaces int
	Ranges     int
	Mapped     uint64
	Rejected   int
}

// UidMapGuard owns user namespaces and their UID mappings.
type UidMapGuard struct {
	cfg UidMapConfig
	mu  sync.Mutex
}

// NewUidMapGuard builds a guard with the root namespace.
func NewUidMapGuard(cfg UidMapConfig) *UidMapGuard {
	return &UidMapGuard{cfg: cfg}
}

// Config returns the configuration the guard was built with.
func (g *UidMapGuard) Config() UidMapConfig {
	return g.cfg
}

// CreateNamespace registers one child namespace.
func (g *UidMapGuard) CreateNamespace(id, parent string) error {
	return errNotImplemented
}

// RemoveNamespace removes an empty, unreferenced child namespace.
func (g *UidMapGuard) RemoveNamespace(id string) error {
	return errNotImplemented
}

// MapRange adds one inside to outside interval mapping.
func (g *UidMapGuard) MapRange(nsID string, insideStart, outsideStart, count uint32) (UidRange, error) {
	return UidRange{}, errNotImplemented
}

// UnmapRange removes one exactly matching interval mapping.
func (g *UidMapGuard) UnmapRange(nsID string, insideStart, count uint32) error {
	return errNotImplemented
}

// LookupInside resolves one inside identifier to its outside identifier.
func (g *UidMapGuard) LookupInside(nsID string, inside uint32) (Translation, bool) {
	return Translation{}, false
}

// LookupOutside resolves one outside identifier back to its inside identifier.
func (g *UidMapGuard) LookupOutside(nsID string, outside uint32) (Translation, bool) {
	return Translation{}, false
}

// Ranges returns a copy of the mappings of one namespace.
func (g *UidMapGuard) Ranges(nsID string) ([]UidRange, bool) {
	return nil, false
}

// Namespace returns information about one namespace.
func (g *UidMapGuard) Namespace(id string) (NamespaceInfo, bool) {
	return NamespaceInfo{}, false
}

// Stats reports namespace and range occupancy.
func (g *UidMapGuard) Stats() UidMapStats {
	return UidMapStats{}
}

// Snapshot exports the namespace tree and all mappings.
func (g *UidMapGuard) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole mapping state from a snapshot.
func (g *UidMapGuard) Restore(data []byte) error {
	return errNotImplemented
}
