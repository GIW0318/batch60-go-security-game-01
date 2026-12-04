package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while scheduling waves and advancing logical frames.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrWaveExists     = errors.New("wave already scheduled")
	ErrWaveUnknown    = errors.New("wave unknown")
	ErrWaveState      = errors.New("wave in wrong state")
	ErrFrameOrder     = errors.New("frame order violated")
	ErrLimitExceeded  = errors.New("wave scheduler limit exceeded")
	ErrBadSnapshot    = errors.New("malformed wave snapshot")
)

// Wave status values reported by WaveStatus.
const (
	WavePending   = "pending"
	WaveRunning   = "running"
	WaveCompleted = "completed"
	WaveCanceled  = "canceled"
)

// SchedulerConfig carries the per-frame unit budget and the wave bound. A
// non-positive MaxUnitsPerFrame means no budget and a non-positive MaxWaves
// means no bound.
type SchedulerConfig struct {
	MaxUnitsPerFrame int
	MaxWaves         int
}

// WaveSpec describes one scheduled spawn wave.
type WaveSpec struct {
	WaveID    string
	Frame     int64
	UnitCount int
}

// TickReport describes what one frame advanced.
type TickReport struct {
	Frame        int64
	AdvancedWave string
	Spawned      int
	Completed    bool
	DueWaves     int
}

// SpawnedUnit is one unit created by a wave.
type SpawnedUnit struct {
	UnitID string
	WaveID string
	Index  int
	Frame  int64
}

// WaveStatus is a copy of one wave's observable state.
type WaveStatus struct {
	WaveID    string
	Frame     int64
	State     string
	UnitCount int
	Spawned   int
}

// SchedulerStats reports wave and unit counters.
type SchedulerStats struct {
	Waves     int
	Pending   int
	Running   int
	Completed int
	Canceled  int
	Units     int
}

// SpawnWaveScheduler owns wave plans, logical frame progress and spawned
// units.
type SpawnWaveScheduler struct {
	cfg SchedulerConfig
	mu  sync.Mutex
}

// NewSpawnWaveScheduler builds an empty scheduler with the given bounds.
func NewSpawnWaveScheduler(cfg SchedulerConfig) *SpawnWaveScheduler {
	return &SpawnWaveScheduler{cfg: cfg}
}

// Config returns the bounds the scheduler was built with.
func (s *SpawnWaveScheduler) Config() SchedulerConfig {
	return s.cfg
}

// AddWave schedules one wave on a future logical frame.
func (s *SpawnWaveScheduler) AddWave(spec WaveSpec) error {
	return errNotImplemented
}

// Tick advances the scheduler by exactly one logical frame.
func (s *SpawnWaveScheduler) Tick(frame int64) (TickReport, error) {
	return TickReport{}, errNotImplemented
}

// CancelWave cancels a pending or running wave and discards its units.
func (s *SpawnWaveScheduler) CancelWave(waveID string) error {
	return errNotImplemented
}

// WaveState returns a copy of one wave's state.
func (s *SpawnWaveScheduler) WaveState(waveID string) (WaveStatus, error) {
	return WaveStatus{}, errNotImplemented
}

// PendingWaves returns pending and running waves in frame order.
func (s *SpawnWaveScheduler) PendingWaves() []WaveStatus {
	return nil
}

// Units returns the units created by one wave ordered by index.
func (s *SpawnWaveScheduler) Units(waveID string) ([]SpawnedUnit, error) {
	return nil, errNotImplemented
}

// Frame returns the most recently processed logical frame.
func (s *SpawnWaveScheduler) Frame() int64 {
	return 0
}

// Stats reports wave state counts and the live unit total.
func (s *SpawnWaveScheduler) Stats() SchedulerStats {
	return SchedulerStats{}
}

// Snapshot exports the frame clock, wave states and spawned units.
func (s *SpawnWaveScheduler) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole scheduler state from a snapshot.
func (s *SpawnWaveScheduler) Restore(data []byte) error {
	return errNotImplemented
}
