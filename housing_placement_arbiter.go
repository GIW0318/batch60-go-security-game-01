package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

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
	cfg       HousingConfig
	mu        sync.Mutex
	objects   map[string]*housingObject
	occupancy map[cell]string
}

// NewHousingPlacementArbiter builds an empty arbiter for the given plot.
func NewHousingPlacementArbiter(cfg HousingConfig) *HousingPlacementArbiter {
	return &HousingPlacementArbiter{
		cfg:       cfg,
		objects:   make(map[string]*housingObject),
		occupancy: make(map[cell]string),
	}
}

// Config returns the plot dimensions the arbiter was built with.
func (a *HousingPlacementArbiter) Config() HousingConfig {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg
}

// Reserve holds a rectangle for one object without placing it yet.
func (a *HousingPlacementArbiter) Reserve(objectID string, x, y, w, h int) error {
	if strings.TrimSpace(objectID) == "" || w <= 0 || h <= 0 {
		return ErrInvalidRequest
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	if !a.rectInBoundsLocked(x, y, w, h) {
		return ErrOutOfBounds
	}
	if _, exists := a.objects[objectID]; exists {
		return ErrObjectExists
	}

	cells := rectCells(x, y, w, h)
	if a.conflictsLocked(cells, "") {
		return ErrCellOccupied
	}

	a.objects[objectID] = &housingObject{
		x:         x,
		y:         y,
		originalW: w,
		originalH: h,
		rotation:  0,
		state:     stateReserved,
	}
	for _, c := range cells {
		a.occupancy[c] = objectID
	}
	return nil
}

// CancelReserve discards a reservation and releases its cells.
func (a *HousingPlacementArbiter) CancelReserve(objectID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	obj, ok := a.objects[objectID]
	if !ok {
		return ErrObjectNotFound
	}
	if obj.state != stateReserved {
		return ErrInvalidState
	}

	a.releaseObjectCellsLocked(objectID, obj)
	delete(a.objects, objectID)
	return nil
}

// Place promotes a reservation into a placed object.
func (a *HousingPlacementArbiter) Place(objectID string) (Placement, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	obj, ok := a.objects[objectID]
	if !ok {
		return Placement{}, ErrObjectNotFound
	}
	if obj.state != stateReserved {
		return Placement{}, ErrInvalidState
	}

	obj.state = statePlaced
	return a.placementLocked(objectID, obj), nil
}

// Rotate turns a reserved or placed object by whole quarter turns around its
// origin.
func (a *HousingPlacementArbiter) Rotate(objectID string, quarterTurns int) (Placement, error) {
	if quarterTurns < 0 || quarterTurns > 3 {
		return Placement{}, ErrInvalidRequest
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	obj, ok := a.objects[objectID]
	if !ok {
		return Placement{}, ErrObjectNotFound
	}
	if obj.state != stateReserved && obj.state != statePlaced {
		return Placement{}, ErrInvalidState
	}

	w, h := rotatedDimensions(obj.originalW, obj.originalH, quarterTurns)
	if !a.rectInBoundsLocked(obj.x, obj.y, w, h) {
		return Placement{}, ErrOutOfBounds
	}
	newCells := rectCells(obj.x, obj.y, w, h)
	if a.conflictsLocked(newCells, objectID) {
		return Placement{}, ErrCellOccupied
	}

	a.releaseObjectCellsLocked(objectID, obj)
	obj.rotation = quarterTurns
	for _, c := range newCells {
		a.occupancy[c] = objectID
	}
	return a.placementLocked(objectID, obj), nil
}

// Remove tears down a placed object and releases its cells.
func (a *HousingPlacementArbiter) Remove(objectID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	obj, ok := a.objects[objectID]
	if !ok {
		return ErrObjectNotFound
	}
	if obj.state != statePlaced {
		return ErrInvalidState
	}

	a.releaseObjectCellsLocked(objectID, obj)
	obj.state = stateRemoved
	return nil
}

// Lookup returns the visible placement of one object.
func (a *HousingPlacementArbiter) Lookup(objectID string) (Placement, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	obj, ok := a.objects[objectID]
	if !ok {
		return Placement{}, false
	}
	return a.placementLocked(objectID, obj), true
}

// OccupantAt reports the object currently holding one cell.
func (a *HousingPlacementArbiter) OccupantAt(x, y int) (string, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if x < 0 || y < 0 || x >= a.cfg.Width || y >= a.cfg.Height {
		return "", false
	}
	objectID, ok := a.occupancy[cell{x: x, y: y}]
	return objectID, ok
}

// Stats reports objects by state and the number of occupied cells.
func (a *HousingPlacementArbiter) Stats() HousingStats {
	a.mu.Lock()
	defer a.mu.Unlock()

	var stats HousingStats
	for _, obj := range a.objects {
		switch obj.state {
		case stateReserved:
			stats.Reserved++
		case statePlaced:
			stats.Placed++
		case stateRemoved:
			stats.Removed++
		}
	}
	stats.OccupiedCells = len(a.occupancy)
	return stats
}

// Snapshot exports plot objects, rotations, states and occupancy.
func (a *HousingPlacementArbiter) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	objectIDs := make([]string, 0, len(a.objects))
	for objectID := range a.objects {
		objectIDs = append(objectIDs, objectID)
	}
	sort.Strings(objectIDs)

	snapshot := housingSnapshot{
		Version: snapshotVersion,
		Config:  a.cfg,
		Objects: make([]snapshotObject, 0, len(objectIDs)),
	}
	for _, objectID := range objectIDs {
		obj := a.objects[objectID]
		snapshot.Objects = append(snapshot.Objects, snapshotObject{
			ObjectID:  objectID,
			X:         obj.x,
			Y:         obj.y,
			OriginalW: obj.originalW,
			OriginalH: obj.originalH,
			Rotation:  obj.rotation,
			State:     obj.state,
		})
	}

	occupiedCells := make([]cell, 0, len(a.occupancy))
	for c := range a.occupancy {
		occupiedCells = append(occupiedCells, c)
	}
	sort.Slice(occupiedCells, func(i, j int) bool {
		if occupiedCells[i].y != occupiedCells[j].y {
			return occupiedCells[i].y < occupiedCells[j].y
		}
		return occupiedCells[i].x < occupiedCells[j].x
	})
	snapshot.Occupancy = make([]snapshotCell, 0, len(occupiedCells))
	for _, c := range occupiedCells {
		snapshot.Occupancy = append(snapshot.Occupancy, snapshotCell{
			X:        c.x,
			Y:        c.y,
			ObjectID: a.occupancy[c],
		})
	}

	return json.Marshal(snapshot)
}

// Restore replaces the whole arbiter state from a snapshot.
func (a *HousingPlacementArbiter) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snapshot housingSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil || snapshot.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	objects, occupancy, err := validateSnapshot(snapshot)
	if err != nil {
		return ErrBadSnapshot
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	a.cfg = snapshot.Config
	a.objects = objects
	a.occupancy = occupancy
	return nil
}

const (
	stateReserved = "reserved"
	statePlaced   = "placed"
	stateRemoved  = "removed"

	snapshotVersion = 1
)

type housingObject struct {
	x         int
	y         int
	originalW int
	originalH int
	rotation  int
	state     string
}

type cell struct {
	x int
	y int
}

type housingSnapshot struct {
	Version   int              `json:"version"`
	Config    HousingConfig    `json:"config"`
	Objects   []snapshotObject `json:"objects"`
	Occupancy []snapshotCell   `json:"occupancy"`
}

type snapshotObject struct {
	ObjectID  string `json:"object_id"`
	X         int    `json:"x"`
	Y         int    `json:"y"`
	OriginalW int    `json:"original_w"`
	OriginalH int    `json:"original_h"`
	Rotation  int    `json:"rotation"`
	State     string `json:"state"`
}

type snapshotCell struct {
	X        int    `json:"x"`
	Y        int    `json:"y"`
	ObjectID string `json:"object_id"`
}

func rotatedDimensions(originalW, originalH, quarterTurns int) (int, int) {
	if quarterTurns%2 == 1 {
		return originalH, originalW
	}
	return originalW, originalH
}

func rectCells(x, y, w, h int) []cell {
	cells := make([]cell, 0, w*h)
	for row := y; row < y+h; row++ {
		for col := x; col < x+w; col++ {
			cells = append(cells, cell{x: col, y: row})
		}
	}
	return cells
}

func (a *HousingPlacementArbiter) rectInBoundsLocked(x, y, w, h int) bool {
	if x < 0 || y < 0 || w <= 0 || h <= 0 || a.cfg.Width <= 0 || a.cfg.Height <= 0 {
		return false
	}
	return x <= a.cfg.Width-w && y <= a.cfg.Height-h
}

func (a *HousingPlacementArbiter) conflictsLocked(cells []cell, ignoredObjectID string) bool {
	for _, c := range cells {
		objectID, ok := a.occupancy[c]
		if ok && objectID != ignoredObjectID {
			return true
		}
	}
	return false
}

func (a *HousingPlacementArbiter) placementLocked(objectID string, obj *housingObject) Placement {
	w, h := rotatedDimensions(obj.originalW, obj.originalH, obj.rotation)
	return Placement{
		ObjectID: objectID,
		X:        obj.x,
		Y:        obj.y,
		W:        w,
		H:        h,
		Rotation: obj.rotation,
		State:    obj.state,
	}
}

func (a *HousingPlacementArbiter) releaseObjectCellsLocked(objectID string, obj *housingObject) {
	w, h := rotatedDimensions(obj.originalW, obj.originalH, obj.rotation)
	for _, c := range rectCells(obj.x, obj.y, w, h) {
		if a.occupancy[c] == objectID {
			delete(a.occupancy, c)
		}
	}
}

func validateSnapshot(snapshot housingSnapshot) (map[string]*housingObject, map[cell]string, error) {
	if snapshot.Config.Width <= 0 || snapshot.Config.Height <= 0 {
		return nil, nil, ErrBadSnapshot
	}

	objects := make(map[string]*housingObject, len(snapshot.Objects))
	expectedOccupancy := make(map[cell]string)
	for _, record := range snapshot.Objects {
		if strings.TrimSpace(record.ObjectID) == "" {
			return nil, nil, ErrBadSnapshot
		}
		if _, exists := objects[record.ObjectID]; exists {
			return nil, nil, ErrBadSnapshot
		}
		if record.OriginalW <= 0 || record.OriginalH <= 0 ||
			record.Rotation < 0 || record.Rotation > 3 {
			return nil, nil, ErrBadSnapshot
		}
		if record.State != stateReserved && record.State != statePlaced && record.State != stateRemoved {
			return nil, nil, ErrBadSnapshot
		}

		w, h := rotatedDimensions(record.OriginalW, record.OriginalH, record.Rotation)
		if !rectInBounds(snapshot.Config, record.X, record.Y, w, h) {
			return nil, nil, ErrBadSnapshot
		}

		obj := &housingObject{
			x:         record.X,
			y:         record.Y,
			originalW: record.OriginalW,
			originalH: record.OriginalH,
			rotation:  record.Rotation,
			state:     record.State,
		}
		objects[record.ObjectID] = obj

		if record.State == stateReserved || record.State == statePlaced {
			for _, c := range rectCells(record.X, record.Y, w, h) {
				if occupant, exists := expectedOccupancy[c]; exists && occupant != record.ObjectID {
					return nil, nil, ErrBadSnapshot
				}
				expectedOccupancy[c] = record.ObjectID
			}
		}
	}

	occupancy := make(map[cell]string, len(snapshot.Occupancy))
	for _, record := range snapshot.Occupancy {
		c := cell{x: record.X, y: record.Y}
		if _, exists := occupancy[c]; exists {
			return nil, nil, ErrBadSnapshot
		}
		if expectedOccupancy[c] != record.ObjectID {
			return nil, nil, ErrBadSnapshot
		}
		occupancy[c] = record.ObjectID
	}
	if len(occupancy) != len(expectedOccupancy) {
		return nil, nil, ErrBadSnapshot
	}
	for c, objectID := range expectedOccupancy {
		if occupancy[c] != objectID {
			return nil, nil, ErrBadSnapshot
		}
	}

	return objects, occupancy, nil
}

func rectInBounds(cfg HousingConfig, x, y, w, h int) bool {
	if x < 0 || y < 0 || w <= 0 || h <= 0 || cfg.Width <= 0 || cfg.Height <= 0 {
		return false
	}
	return x <= cfg.Width-w && y <= cfg.Height-h
}
