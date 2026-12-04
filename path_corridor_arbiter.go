package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering corridors, reserving intervals and moving
// snapshots across processes.
var (
	ErrInvalidRequest      = errors.New("invalid request")
	ErrCorridorExists      = errors.New("corridor already registered")
	ErrCorridorNotFound    = errors.New("corridor not found")
	ErrInvalidInterval     = errors.New("invalid corridor interval")
	ErrCorridorConflict    = errors.New("corridor interval already reserved")
	ErrSpanBudget          = errors.New("reserved span budget exhausted")
	ErrReservationNotFound = errors.New("reservation not found")
	ErrReservationClosed   = errors.New("reservation already released")
	ErrBadSnapshot         = errors.New("malformed corridor snapshot")
)

// CorridorConfig carries the bound on the total span one unit may reserve
// across active reservations. A non-positive value means no bound.
type CorridorConfig struct {
	MaxReservedSpanPerUnit int
}

// CorridorInfo describes one registered navigation corridor.
type CorridorInfo struct {
	CorridorID string
	Length     int64
}

// Reservation is one unit's claim on a half-open interval of one corridor.
type Reservation struct {
	ID         int64
	CorridorID string
	UnitID     string
	Start      int64
	End        int64
	Active     bool
}

// CorridorStats reports the current occupancy of the arbiter.
type CorridorStats struct {
	Corridors            int
	Units                int
	ActiveReservations   int
	ReservedSpan         int64
	ReleasedReservations int
}

// PathCorridorArbiter owns corridors and the intervals reserved on them.
type PathCorridorArbiter struct {
	cfg CorridorConfig

	mu sync.Mutex
}

// NewPathCorridorArbiter builds an empty arbiter with the given bound.
func NewPathCorridorArbiter(cfg CorridorConfig) *PathCorridorArbiter {
	return &PathCorridorArbiter{cfg: cfg}
}

// Config returns the limit the arbiter was built with.
func (a *PathCorridorArbiter) Config() CorridorConfig {
	return a.cfg
}

// RegisterCorridor registers one corridor with a positive length.
func (a *PathCorridorArbiter) RegisterCorridor(corridorID string, length int64) error {
	return errNotImplemented
}

// Corridor reports one registered corridor.
func (a *PathCorridorArbiter) Corridor(corridorID string) (CorridorInfo, bool) {
	return CorridorInfo{}, false
}

// Reserve claims the half-open interval [start, end) of one corridor for one
// unit when nothing overlaps it and the unit still fits its span bound.
func (a *PathCorridorArbiter) Reserve(corridorID, unitID string, start, end int64) (Reservation, error) {
	return Reservation{}, errNotImplemented
}

// Release closes one active reservation.
func (a *PathCorridorArbiter) Release(reservationID int64) error {
	return errNotImplemented
}

// ReleaseUnit closes every active reservation of one unit and reports how many
// were released.
func (a *PathCorridorArbiter) ReleaseUnit(unitID string) int {
	return 0
}

// Lookup returns one active reservation.
func (a *PathCorridorArbiter) Lookup(reservationID int64) (Reservation, bool) {
	return Reservation{}, false
}

// Overlaps returns the active reservations of one corridor ordered by start
// and then by reservation id.
func (a *PathCorridorArbiter) Overlaps(corridorID string) []Reservation {
	return nil
}

// Stats reports corridors, active units, active reservations, reserved span
// and released reservations.
func (a *PathCorridorArbiter) Stats() CorridorStats {
	return CorridorStats{}
}

// Snapshot exports corridors, reservations and counters.
func (a *PathCorridorArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole arbiter state from a snapshot.
func (a *PathCorridorArbiter) Restore(data []byte) error {
	return errNotImplemented
}
