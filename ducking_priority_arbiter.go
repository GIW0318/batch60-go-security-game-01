package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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

// TrackState is the per-track ducking state.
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

// DuckingPriorityArbiter owns grouped audio tracks and their ducking state.
type DuckingPriorityArbiter struct {
	cfg DuckingConfig
	mu  sync.Mutex
}

// NewDuckingPriorityArbiter builds an empty arbiter with the given limits.
func NewDuckingPriorityArbiter(cfg DuckingConfig) *DuckingPriorityArbiter {
	return &DuckingPriorityArbiter{cfg: cfg}
}

// Config returns the limits the arbiter was built with.
func (a *DuckingPriorityArbiter) Config() DuckingConfig {
	return a.cfg
}

// AddTrack registers one track in one group with a priority and base gain.
func (a *DuckingPriorityArbiter) AddTrack(trackID, groupID string, priority int, baseGainMilli int32) error {
	return errNotImplemented
}

// RemoveTrack unregisters one track.
func (a *DuckingPriorityArbiter) RemoveTrack(trackID string) error {
	return errNotImplemented
}

// BeginDuck starts a ducking interval for one track.
func (a *DuckingPriorityArbiter) BeginDuck(trackID string) (DuckReport, error) {
	return DuckReport{}, errNotImplemented
}

// EndDuck ends a ducking interval for one track.
func (a *DuckingPriorityArbiter) EndDuck(trackID string) (DuckReport, error) {
	return DuckReport{}, errNotImplemented
}

// GainOf returns the current gain of one track.
func (a *DuckingPriorityArbiter) GainOf(trackID string) (int32, error) {
	return 0, errNotImplemented
}

// StateOf returns the ducking state of one track.
func (a *DuckingPriorityArbiter) StateOf(trackID string) (TrackState, error) {
	return TrackIdle, errNotImplemented
}

// ActiveDucks returns the sorted identifiers of tracks currently ducking.
func (a *DuckingPriorityArbiter) ActiveDucks() []string {
	return nil
}

// State returns the aggregate arbiter state.
func (a *DuckingPriorityArbiter) State() ArbiterState {
	return ArbiterIdle
}

// Stats reports registered tracks and ducking counters.
func (a *DuckingPriorityArbiter) Stats() DuckingStats {
	return DuckingStats{}
}

// Snapshot exports the arbiter state.
func (a *DuckingPriorityArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the arbiter state from a snapshot.
func (a *DuckingPriorityArbiter) Restore(data []byte) error {
	return errNotImplemented
}
