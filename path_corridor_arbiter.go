package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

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

const (
	corridorSnapshotFormat  = "path-corridor-arbiter"
	corridorSnapshotVersion = 1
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

	mu sync.RWMutex

	corridors    map[string]CorridorInfo
	reservations map[int64]Reservation

	activeByCorridor map[string]map[int64]struct{}
	activeByUnit     map[string]map[int64]struct{}
	unitSpans        map[string]int64

	nextReservationID    int64
	activeReservations   int
	reservedSpan         int64
	releasedReservations int
}

// NewPathCorridorArbiter builds an empty arbiter with the given bound.
func NewPathCorridorArbiter(cfg CorridorConfig) *PathCorridorArbiter {
	return &PathCorridorArbiter{
		cfg:               cfg,
		corridors:         make(map[string]CorridorInfo),
		reservations:      make(map[int64]Reservation),
		activeByCorridor:  make(map[string]map[int64]struct{}),
		activeByUnit:      make(map[string]map[int64]struct{}),
		unitSpans:         make(map[string]int64),
		nextReservationID: 1,
	}
}

// Config returns the limit the arbiter was built with.
func (a *PathCorridorArbiter) Config() CorridorConfig {
	return a.cfg
}

// RegisterCorridor registers one corridor with a positive length.
func (a *PathCorridorArbiter) RegisterCorridor(corridorID string, length int64) error {
	if !validIdentifier(corridorID) || length <= 0 {
		return ErrInvalidRequest
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	if _, exists := a.corridors[corridorID]; exists {
		return ErrCorridorExists
	}
	a.corridors[corridorID] = CorridorInfo{CorridorID: corridorID, Length: length}
	return nil
}

// Corridor reports one registered corridor.
func (a *PathCorridorArbiter) Corridor(corridorID string) (CorridorInfo, bool) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	corridor, ok := a.corridors[corridorID]
	return corridor, ok
}

// Reserve claims the half-open interval [start, end) of one corridor for one
// unit when nothing overlaps it and the unit still fits its span bound.
func (a *PathCorridorArbiter) Reserve(corridorID, unitID string, start, end int64) (Reservation, error) {
	if !validIdentifier(corridorID) || !validIdentifier(unitID) {
		return Reservation{}, ErrInvalidRequest
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	corridor, ok := a.corridors[corridorID]
	if !ok {
		return Reservation{}, ErrCorridorNotFound
	}
	if start < 0 || start >= end || end > corridor.Length {
		return Reservation{}, ErrInvalidInterval
	}

	for reservationID := range a.activeByCorridor[corridorID] {
		existing := a.reservations[reservationID]
		if start < existing.End && end > existing.Start {
			return Reservation{}, ErrCorridorConflict
		}
	}

	span := end - start
	limit := int64(a.cfg.MaxReservedSpanPerUnit)
	currentSpan := a.unitSpans[unitID]
	if limit > 0 && currentSpan > limit-span {
		return Reservation{}, ErrSpanBudget
	}

	reservation := Reservation{
		ID:         a.nextReservationID,
		CorridorID: corridorID,
		UnitID:     unitID,
		Start:      start,
		End:        end,
		Active:     true,
	}
	a.nextReservationID++

	a.reservations[reservation.ID] = reservation
	addToIndex(a.activeByCorridor, corridorID, reservation.ID)
	addToIndex(a.activeByUnit, unitID, reservation.ID)
	a.unitSpans[unitID] = currentSpan + span
	a.activeReservations++
	a.reservedSpan += span

	return reservation, nil
}

// Release closes one active reservation.
func (a *PathCorridorArbiter) Release(reservationID int64) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	reservation, ok := a.reservations[reservationID]
	if !ok {
		return ErrReservationNotFound
	}
	if !reservation.Active {
		return ErrReservationClosed
	}

	a.closeReservationLocked(reservation)
	return nil
}

// ReleaseUnit closes every active reservation of one unit and reports how many
// were released.
func (a *PathCorridorArbiter) ReleaseUnit(unitID string) int {
	a.mu.Lock()
	defer a.mu.Unlock()

	activeIDs := a.activeByUnit[unitID]
	if len(activeIDs) == 0 {
		return 0
	}

	ids := make([]int64, 0, len(activeIDs))
	for reservationID := range activeIDs {
		ids = append(ids, reservationID)
	}
	for _, reservationID := range ids {
		a.closeReservationLocked(a.reservations[reservationID])
	}
	return len(ids)
}

// Lookup returns one active reservation.
func (a *PathCorridorArbiter) Lookup(reservationID int64) (Reservation, bool) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	reservation, ok := a.reservations[reservationID]
	if !ok || !reservation.Active {
		return Reservation{}, false
	}
	return reservation, true
}

// Overlaps returns the active reservations of one corridor ordered by start
// and then by reservation id.
func (a *PathCorridorArbiter) Overlaps(corridorID string) []Reservation {
	a.mu.RLock()
	activeIDs := a.activeByCorridor[corridorID]
	active := make([]Reservation, 0, len(activeIDs))
	for reservationID := range activeIDs {
		active = append(active, a.reservations[reservationID])
	}
	a.mu.RUnlock()

	sort.Slice(active, func(i, j int) bool {
		if active[i].Start != active[j].Start {
			return active[i].Start < active[j].Start
		}
		return active[i].ID < active[j].ID
	})
	return active
}

// Stats reports corridors, active units, active reservations, reserved span
// and released reservations.
func (a *PathCorridorArbiter) Stats() CorridorStats {
	a.mu.RLock()
	defer a.mu.RUnlock()

	return CorridorStats{
		Corridors:            len(a.corridors),
		Units:                len(a.activeByUnit),
		ActiveReservations:   a.activeReservations,
		ReservedSpan:         a.reservedSpan,
		ReleasedReservations: a.releasedReservations,
	}
}

type corridorSnapshot struct {
	Format            string         `json:"format"`
	Version           int            `json:"version"`
	Corridors         []CorridorInfo `json:"corridors"`
	NextReservationID int64          `json:"next_reservation_id"`
	Reservations      []Reservation  `json:"reservations"`
	Stats             CorridorStats  `json:"stats"`
}

// Snapshot exports corridors, reservations and counters.
func (a *PathCorridorArbiter) Snapshot() ([]byte, error) {
	a.mu.RLock()

	corridors := make([]CorridorInfo, 0, len(a.corridors))
	for _, corridor := range a.corridors {
		corridors = append(corridors, corridor)
	}
	reservations := make([]Reservation, 0, len(a.reservations))
	for _, reservation := range a.reservations {
		reservations = append(reservations, reservation)
	}
	stats := CorridorStats{
		Corridors:            len(a.corridors),
		Units:                len(a.activeByUnit),
		ActiveReservations:   a.activeReservations,
		ReservedSpan:         a.reservedSpan,
		ReleasedReservations: a.releasedReservations,
	}
	nextReservationID := a.nextReservationID
	a.mu.RUnlock()

	sort.Slice(corridors, func(i, j int) bool {
		return corridors[i].CorridorID < corridors[j].CorridorID
	})
	sort.Slice(reservations, func(i, j int) bool {
		return reservations[i].ID < reservations[j].ID
	})

	return json.Marshal(corridorSnapshot{
		Format:            corridorSnapshotFormat,
		Version:           corridorSnapshotVersion,
		Corridors:         corridors,
		NextReservationID: nextReservationID,
		Reservations:      reservations,
		Stats:             stats,
	})
}

// Restore replaces the whole arbiter state from a snapshot.
func (a *PathCorridorArbiter) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snapshot corridorSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Format != corridorSnapshotFormat || snapshot.Version != corridorSnapshotVersion {
		return ErrBadSnapshot
	}

	corridors := make(map[string]CorridorInfo, len(snapshot.Corridors))
	for _, corridor := range snapshot.Corridors {
		if !validIdentifier(corridor.CorridorID) || corridor.Length <= 0 {
			return ErrBadSnapshot
		}
		if _, exists := corridors[corridor.CorridorID]; exists {
			return ErrBadSnapshot
		}
		corridors[corridor.CorridorID] = corridor
	}

	reservations := make(map[int64]Reservation, len(snapshot.Reservations))
	activeByCorridor := make(map[string]map[int64]struct{})
	activeByUnit := make(map[string]map[int64]struct{})
	unitSpans := make(map[string]int64)
	var activeReservations int
	var reservedSpan int64
	var releasedReservations int
	var maxReservationID int64

	for _, reservation := range snapshot.Reservations {
		if reservation.ID <= 0 || !validIdentifier(reservation.UnitID) {
			return ErrBadSnapshot
		}
		if _, exists := reservations[reservation.ID]; exists {
			return ErrBadSnapshot
		}
		corridor, ok := corridors[reservation.CorridorID]
		if !ok || reservation.Start < 0 || reservation.Start >= reservation.End || reservation.End > corridor.Length {
			return ErrBadSnapshot
		}

		if reservation.Active {
			for existingID := range activeByCorridor[reservation.CorridorID] {
				existing := reservations[existingID]
				if reservation.Start < existing.End && reservation.End > existing.Start {
					return ErrBadSnapshot
				}
			}
			addToIndex(activeByCorridor, reservation.CorridorID, reservation.ID)
			addToIndex(activeByUnit, reservation.UnitID, reservation.ID)
			span := reservation.End - reservation.Start
			unitSpans[reservation.UnitID] += span
			activeReservations++
			reservedSpan += span
		} else {
			releasedReservations++
		}

		reservations[reservation.ID] = reservation
		if reservation.ID > maxReservationID {
			maxReservationID = reservation.ID
		}
	}

	if snapshot.NextReservationID <= maxReservationID {
		return ErrBadSnapshot
	}

	limit := int64(a.cfg.MaxReservedSpanPerUnit)
	if limit > 0 {
		for _, span := range unitSpans {
			if span > limit {
				return ErrBadSnapshot
			}
		}
	}

	if snapshot.Stats != (CorridorStats{
		Corridors:            len(corridors),
		Units:                len(activeByUnit),
		ActiveReservations:   activeReservations,
		ReservedSpan:         reservedSpan,
		ReleasedReservations: releasedReservations,
	}) {
		return ErrBadSnapshot
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	a.corridors = corridors
	a.reservations = reservations
	a.activeByCorridor = activeByCorridor
	a.activeByUnit = activeByUnit
	a.unitSpans = unitSpans
	a.nextReservationID = snapshot.NextReservationID
	a.activeReservations = activeReservations
	a.reservedSpan = reservedSpan
	a.releasedReservations = releasedReservations
	return nil
}

func validIdentifier(id string) bool {
	return strings.TrimSpace(id) != ""
}

func addToIndex(index map[string]map[int64]struct{}, key string, reservationID int64) {
	ids := index[key]
	if ids == nil {
		ids = make(map[int64]struct{})
		index[key] = ids
	}
	ids[reservationID] = struct{}{}
}

func (a *PathCorridorArbiter) closeReservationLocked(reservation Reservation) {
	span := reservation.End - reservation.Start
	reservation.Active = false
	a.reservations[reservation.ID] = reservation

	removeFromIndex(a.activeByCorridor, reservation.CorridorID, reservation.ID)
	removeFromIndex(a.activeByUnit, reservation.UnitID, reservation.ID)

	a.unitSpans[reservation.UnitID] -= span
	if a.unitSpans[reservation.UnitID] <= 0 {
		delete(a.unitSpans, reservation.UnitID)
	}
	a.activeReservations--
	a.reservedSpan -= span
	a.releasedReservations++
}

func removeFromIndex(index map[string]map[int64]struct{}, key string, reservationID int64) {
	ids := index[key]
	if ids == nil {
		return
	}
	delete(ids, reservationID)
	if len(ids) == 0 {
		delete(index, key)
	}
}
