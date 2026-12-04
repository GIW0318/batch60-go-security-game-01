package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while reserving, placing, rotating and removing objects.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrObjectExists   = errors.New("object already exists")
	ErrObjectNotFound = errors.New("object not found")
	ErrOutOfBounds    = errors.New("object exceeds the plot bounds")
	ErrCellOccupied   = errors.New("cell already occupied")
	ErrInvalidState   = errors.New("invalid object state")
	ErrBadSnapshot    = errors.New("malformed placement snapshot")
)

// HousingConfig is the rectangular plot the arbiter manages.
type HousingConfig struct {
	Width  int
	Height int
}

// Placement is the visible state of one reserved, placed or removed object.
type Placement struct {
	ObjectID string
	X        int
	Y        int
	W        int
	H        int
	Rotation int
	State    string
}

// HousingStats reports objects by state and currently occupied cells.
type HousingStats struct {
	Reserved      int
	Placed        int
	Removed       int
	OccupiedCells int
}

// HousingPlacementArbiter owns plot cells and the objects holding them.
type HousingPlacementArbiter struct {
	cfg HousingConfig
	mu  sync.Mutex
}

// NewHousingPlacementArbiter builds an empty arbiter for the given plot.
func NewHousingPlacementArbiter(cfg HousingConfig) *HousingPlacementArbiter {
	return &HousingPlacementArbiter{cfg: cfg}
}

// Config returns the plot dimensions the arbiter was built with.
func (a *HousingPlacementArbiter) Config() HousingConfig {
	return a.cfg
}

// Reserve holds a rectangle for one object without placing it yet.
func (a *HousingPlacementArbiter) Reserve(objectID string, x, y, w, h int) error {
	return errNotImplemented
}

// CancelReserve discards a reservation and releases its cells.
func (a *HousingPlacementArbiter) CancelReserve(objectID string) error {
	return errNotImplemented
}

// Place promotes a reservation into a placed object.
func (a *HousingPlacementArbiter) Place(objectID string) (Placement, error) {
	return Placement{}, errNotImplemented
}

// Rotate turns a reserved or placed object by whole quarter turns around its
// origin.
func (a *HousingPlacementArbiter) Rotate(objectID string, quarterTurns int) (Placement, error) {
	return Placement{}, errNotImplemented
}

// Remove tears down a placed object and releases its cells.
func (a *HousingPlacementArbiter) Remove(objectID string) error {
	return errNotImplemented
}

// Lookup returns the visible placement of one object.
func (a *HousingPlacementArbiter) Lookup(objectID string) (Placement, bool) {
	return Placement{}, false
}

// OccupantAt reports the object currently holding one cell.
func (a *HousingPlacementArbiter) OccupantAt(x, y int) (string, bool) {
	return "", false
}

// Stats reports objects by state and the number of occupied cells.
func (a *HousingPlacementArbiter) Stats() HousingStats {
	return HousingStats{}
}

// Snapshot exports plot objects, rotations, states and occupancy.
func (a *HousingPlacementArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole arbiter state from a snapshot.
func (a *HousingPlacementArbiter) Restore(data []byte) error {
	return errNotImplemented
}
