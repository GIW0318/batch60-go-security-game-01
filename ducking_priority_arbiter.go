package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

// Errors reported while registering tracks and while starting or ending a
// ducking interval.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrTrackExists    = errors.New("track already exists")
	ErrTrackNotFound  = errors.New("track not found")
	ErrTrackBudget    = errors.New("track budget exhausted")
	ErrAlreadyDucking = errors.New("track already ducking")
	ErrNotDucking     = errors.New("track is not ducking")
	ErrBadSnapshot    = errors.New("malformed ducking snapshot")
)

// Unknown identifiers are both lookup failures and invalid requests. The
// combined wrapping keeps the historical ErrTrackNotFound contract while also
// satisfying the request-level ErrInvalidRequest contract.
var errUnknownTrack = fmt.Errorf("%w: %w", ErrTrackNotFound, ErrInvalidRequest)

// TrackState is the lifecycle state of one track's ducking interval.
type TrackState int

const (
	TrackIdle TrackState = iota
	TrackDucked
	TrackRestored
)

// ArbiterState is the aggregate state of the arbiter.
type ArbiterState int

const (
	ArbiterIdle ArbiterState = iota
	ArbiterDucking
)

// DuckingConfig carries the registration bound, the ducking depth and the
// gain floor.
type DuckingConfig struct {
	MaxTracks       int
	DuckAmountMilli int32
	MinGainMilli    int32
}

// DuckChange is one gain transition caused by a ducking change.
type DuckChange struct {
	TrackID   string
	FromMilli int32
	ToMilli   int32
}

// DuckReport describes the outcome of one ducking change.
type DuckReport struct {
	TrackID  string
	State    TrackState
	Affected []DuckChange
	Active   []string
}

// DuckingStats reports the current arbiter occupancy.
type DuckingStats struct {
	Tracks       int
	ActiveDucks  int
	DuckedTracks int
	Restorations int
}

const (
	snapshotKind    = "gsb/batch60-go-game-av-03/ducking-priority-arbiter"
	snapshotVersion = 1
)

type track struct {
	id            string
	groupID       string
	priority      int
	baseGainMilli int32
	state         TrackState
	active        bool
}

type snapshotDocument struct {
	Kind         string          `json:"kind"`
	Version      int             `json:"version"`
	Config       DuckingConfig   `json:"config"`
	Restorations int             `json:"restorations"`
	Tracks       []trackSnapshot `json:"tracks"`
	ActiveDucks  []string        `json:"active_ducks"`
}

type trackSnapshot struct {
	ID            string     `json:"id"`
	GroupID       string     `json:"group_id"`
	Priority      int        `json:"priority"`
	BaseGainMilli int32      `json:"base_gain_milli"`
	State         TrackState `json:"state"`
	Active        bool       `json:"active"`
}

type restoredDuckingState struct {
	cfg          DuckingConfig
	tracks       map[string]*track
	restorations int
}

// DuckingPriorityArbiter owns grouped audio tracks and their ducking state.
type DuckingPriorityArbiter struct {
	cfg          DuckingConfig
	mu           sync.Mutex
	tracks       map[string]*track
	restorations int
}

// NewDuckingPriorityArbiter builds an empty arbiter with the given limits.
func NewDuckingPriorityArbiter(cfg DuckingConfig) *DuckingPriorityArbiter {
	return &DuckingPriorityArbiter{
		cfg:    cfg,
		tracks: make(map[string]*track),
	}
}

// Config returns the limits the arbiter was built with.
func (a *DuckingPriorityArbiter) Config() DuckingConfig {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg
}

// AddTrack registers one track in one group with a priority and base gain.
func (a *DuckingPriorityArbiter) AddTrack(trackID, groupID string, priority int, baseGainMilli int32) error {
	if strings.TrimSpace(trackID) == "" || strings.TrimSpace(groupID) == "" ||
		priority < 0 || baseGainMilli < 0 || baseGainMilli > 1000 {
		return ErrInvalidRequest
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureTracksLocked()

	if _, exists := a.tracks[trackID]; exists {
		return ErrTrackExists
	}
	if a.cfg.MaxTracks > 0 && len(a.tracks) >= a.cfg.MaxTracks {
		return ErrTrackBudget
	}

	a.tracks[trackID] = &track{
		id:            trackID,
		groupID:       groupID,
		priority:      priority,
		baseGainMilli: baseGainMilli,
		state:         TrackIdle,
	}
	return nil
}

// RemoveTrack unregisters one track. An active ducking interval is ended
// before the registration is deleted.
func (a *DuckingPriorityArbiter) RemoveTrack(trackID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureTracksLocked()

	removed, ok := a.tracks[trackID]
	if !ok {
		return ErrTrackNotFound
	}

	if removed.active {
		a.endDuckLocked(removed)
	}
	delete(a.tracks, trackID)
	return nil
}

// BeginDuck starts a ducking interval for one track.
func (a *DuckingPriorityArbiter) BeginDuck(trackID string) (DuckReport, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureTracksLocked()

	caller, ok := a.tracks[trackID]
	if !ok {
		return DuckReport{}, errUnknownTrack
	}
	if caller.active {
		return DuckReport{}, ErrAlreadyDucking
	}

	affected := a.lowerPriorityTracksLocked(caller)
	changes := make([]DuckChange, 0, len(affected))
	for _, target := range affected {
		from := a.currentGainLocked(target)
		to := a.duckedGainLocked(target.baseGainMilli)
		if from != to {
			changes = append(changes, DuckChange{
				TrackID:   target.id,
				FromMilli: from,
				ToMilli:   to,
			})
		}
	}

	caller.active = true
	caller.state = TrackDucked

	return DuckReport{
		TrackID:  caller.id,
		State:    TrackDucked,
		Affected: changes,
		Active:   a.activeDuckIDsLocked(),
	}, nil
}

// EndDuck ends a ducking interval for one track.
func (a *DuckingPriorityArbiter) EndDuck(trackID string) (DuckReport, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureTracksLocked()

	caller, ok := a.tracks[trackID]
	if !ok {
		return DuckReport{}, errUnknownTrack
	}
	if !caller.active {
		return DuckReport{}, ErrNotDucking
	}

	changes := a.endDuckLocked(caller)
	return DuckReport{
		TrackID:  caller.id,
		State:    TrackRestored,
		Affected: changes,
		Active:   a.activeDuckIDsLocked(),
	}, nil
}

// GainOf returns the current gain of one track.
func (a *DuckingPriorityArbiter) GainOf(trackID string) (int32, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	target, ok := a.tracks[trackID]
	if !ok {
		return 0, errUnknownTrack
	}
	return a.currentGainLocked(target), nil
}

// StateOf returns the lifecycle state of one track's ducking interval.
func (a *DuckingPriorityArbiter) StateOf(trackID string) (TrackState, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	target, ok := a.tracks[trackID]
	if !ok {
		return TrackIdle, errUnknownTrack
	}
	return target.state, nil
}

// ActiveDucks returns the sorted identifiers of tracks currently ducking.
func (a *DuckingPriorityArbiter) ActiveDucks() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.activeDuckIDsLocked()
}

// State returns the aggregate arbiter state.
func (a *DuckingPriorityArbiter) State() ArbiterState {
	a.mu.Lock()
	defer a.mu.Unlock()

	for _, target := range a.tracks {
		if target.active {
			return ArbiterDucking
		}
	}
	return ArbiterIdle
}

// Stats reports registered tracks and ducking counters.
func (a *DuckingPriorityArbiter) Stats() DuckingStats {
	a.mu.Lock()
	defer a.mu.Unlock()

	stats := DuckingStats{
		Tracks:       len(a.tracks),
		Restorations: a.restorations,
	}
	for _, target := range a.tracks {
		if target.active {
			stats.ActiveDucks++
		}
		if a.currentGainLocked(target) < target.baseGainMilli {
			stats.DuckedTracks++
		}
	}
	return stats
}

// Snapshot exports the arbiter state.
func (a *DuckingPriorityArbiter) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureTracksLocked()

	document := snapshotDocument{
		Kind:         snapshotKind,
		Version:      snapshotVersion,
		Config:       a.cfg,
		Restorations: a.restorations,
		Tracks:       make([]trackSnapshot, 0, len(a.tracks)),
		ActiveDucks:  a.activeDuckIDsLocked(),
	}
	for _, id := range sortedStringKeys(a.tracks) {
		target := a.tracks[id]
		document.Tracks = append(document.Tracks, trackSnapshot{
			ID:            target.id,
			GroupID:       target.groupID,
			Priority:      target.priority,
			BaseGainMilli: target.baseGainMilli,
			State:         target.state,
			Active:        target.active,
		})
	}

	return json.Marshal(document)
}

// Restore replaces the arbiter state from a valid snapshot. Invalid payloads
// leave the current arbiter untouched.
func (a *DuckingPriorityArbiter) Restore(data []byte) error {
	document, err := decodeDuckingSnapshot(data)
	if err != nil {
		return err
	}
	restored, err := buildRestoredDuckingState(document)
	if err != nil {
		return err
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	a.cfg = restored.cfg
	a.tracks = restored.tracks
	a.restorations = restored.restorations
	return nil
}

func (a *DuckingPriorityArbiter) ensureTracksLocked() {
	if a.tracks == nil {
		a.tracks = make(map[string]*track)
	}
}

func (a *DuckingPriorityArbiter) endDuckLocked(caller *track) []DuckChange {
	affected := a.lowerPriorityTracksLocked(caller)
	changes := make([]DuckChange, 0, len(affected))

	for _, target := range affected {
		from := a.currentGainLocked(target)
		to := target.baseGainMilli
		for _, source := range a.tracks {
			if source != caller && source.active &&
				source.groupID == target.groupID && source.priority > target.priority {
				to = a.duckedGainLocked(target.baseGainMilli)
				break
			}
		}
		if from != to {
			changes = append(changes, DuckChange{
				TrackID:   target.id,
				FromMilli: from,
				ToMilli:   to,
			})
		}
	}

	caller.active = false
	caller.state = TrackRestored

	for _, change := range changes {
		target := a.tracks[change.TrackID]
		if target != nil && change.ToMilli == target.baseGainMilli {
			a.restorations++
		}
	}
	return changes
}

func (a *DuckingPriorityArbiter) lowerPriorityTracksLocked(caller *track) []*track {
	affected := make([]*track, 0)
	for _, target := range a.tracks {
		if target.groupID == caller.groupID && target.priority < caller.priority {
			affected = append(affected, target)
		}
	}
	sort.Slice(affected, func(i, j int) bool {
		return affected[i].id < affected[j].id
	})
	return affected
}

func (a *DuckingPriorityArbiter) activeDuckIDsLocked() []string {
	active := make([]string, 0)
	for id, target := range a.tracks {
		if target.active {
			active = append(active, id)
		}
	}
	sort.Strings(active)
	return active
}

func (a *DuckingPriorityArbiter) currentGainLocked(target *track) int32 {
	for _, source := range a.tracks {
		if source.active && source.groupID == target.groupID && source.priority > target.priority {
			return a.duckedGainLocked(target.baseGainMilli)
		}
	}
	return target.baseGainMilli
}

func (a *DuckingPriorityArbiter) duckedGainLocked(baseGainMilli int32) int32 {
	ducked := int64(baseGainMilli) - int64(a.cfg.DuckAmountMilli)
	floor := int64(a.cfg.MinGainMilli)
	if ducked < floor {
		ducked = floor
	}
	return int32(ducked)
}

func sortedStringKeys[T any](values map[string]T) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func decodeDuckingSnapshot(data []byte) (snapshotDocument, error) {
	var document snapshotDocument
	if err := json.Unmarshal(data, &document); err != nil {
		return snapshotDocument{}, fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	return document, nil
}

func buildRestoredDuckingState(document snapshotDocument) (restoredDuckingState, error) {
	if document.Kind != snapshotKind || document.Version != snapshotVersion {
		return restoredDuckingState{}, ErrBadSnapshot
	}
	if document.Restorations < 0 {
		return restoredDuckingState{}, fmt.Errorf("%w: invalid restoration counter", ErrBadSnapshot)
	}

	activeDucks := make(map[string]struct{}, len(document.ActiveDucks))
	for _, trackID := range document.ActiveDucks {
		if strings.TrimSpace(trackID) == "" {
			return restoredDuckingState{}, fmt.Errorf("%w: empty active duck identifier", ErrBadSnapshot)
		}
		if _, exists := activeDucks[trackID]; exists {
			return restoredDuckingState{}, fmt.Errorf("%w: duplicate active duck %q", ErrBadSnapshot, trackID)
		}
		activeDucks[trackID] = struct{}{}
	}

	tracks := make(map[string]*track, len(document.Tracks))
	for _, item := range document.Tracks {
		if strings.TrimSpace(item.ID) == "" || strings.TrimSpace(item.GroupID) == "" ||
			item.Priority < 0 || item.BaseGainMilli < 0 || item.BaseGainMilli > 1000 {
			return restoredDuckingState{}, fmt.Errorf("%w: invalid track registration", ErrBadSnapshot)
		}
		if item.State < TrackIdle || item.State > TrackRestored {
			return restoredDuckingState{}, fmt.Errorf("%w: invalid track state", ErrBadSnapshot)
		}
		if _, exists := tracks[item.ID]; exists {
			return restoredDuckingState{}, fmt.Errorf("%w: duplicate track %q", ErrBadSnapshot, item.ID)
		}
		if item.Active && item.State != TrackDucked {
			return restoredDuckingState{}, fmt.Errorf("%w: active track has inconsistent state", ErrBadSnapshot)
		}
		if item.State == TrackDucked && !item.Active {
			return restoredDuckingState{}, fmt.Errorf("%w: ducked state without active interval", ErrBadSnapshot)
		}
		if _, listed := activeDucks[item.ID]; listed != item.Active {
			return restoredDuckingState{}, fmt.Errorf("%w: active duck list does not match track %q", ErrBadSnapshot, item.ID)
		}

		tracks[item.ID] = &track{
			id:            item.ID,
			groupID:       item.GroupID,
			priority:      item.Priority,
			baseGainMilli: item.BaseGainMilli,
			state:         item.State,
			active:        item.Active,
		}
	}

	for trackID := range activeDucks {
		if _, exists := tracks[trackID]; !exists {
			return restoredDuckingState{}, fmt.Errorf("%w: active duck %q is not registered", ErrBadSnapshot, trackID)
		}
	}
	if document.Config.MaxTracks > 0 && len(tracks) > document.Config.MaxTracks {
		return restoredDuckingState{}, fmt.Errorf("%w: track budget exceeded", ErrBadSnapshot)
	}

	return restoredDuckingState{
		cfg:          document.Config,
		tracks:       tracks,
		restorations: document.Restorations,
	}, nil
}
