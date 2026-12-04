package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while collecting drift samples, flushing a window and
// restoring a snapshot.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrWindowNotReady = errors.New("drift window not ready")
	ErrBadSnapshot    = errors.New("malformed drift snapshot")
)

// DriftState is the synchronization state of the estimator.
type DriftState int

const (
	DriftSynced DriftState = iota
	DriftDrifting
	DriftCorrected
)

// AvDriftConfig carries the fixed sample window, the correction threshold, the
// per-window correction bound and the large-gap bound.
type AvDriftConfig struct {
	WindowSamples       int
	ThresholdMicros     int64
	MaxCorrectionMicros int64
	MaxGapMicros        int64
}

// DriftReport is the result of one full window.
type DriftReport struct {
	Samples          int
	MeanDriftMicros  int64
	CorrectionMicros int64
	State            DriftState
}

// DriftStats reports cumulative estimator counters.
type DriftStats struct {
	Samples         int64
	Windows         int64
	Corrections     int64
	OverThreshold   int64
	Discontinuities int64
	Resets          int64
}

// AvDriftEstimator estimates media-clock drift against a reference clock over
// fixed sample windows.
type AvDriftEstimator struct {
	cfg AvDriftConfig
	mu  sync.Mutex
}

// NewAvDriftEstimator builds an empty estimator with the given configuration.
func NewAvDriftEstimator(cfg AvDriftConfig) *AvDriftEstimator {
	return &AvDriftEstimator{cfg: cfg}
}

// Config returns the configuration the estimator was built with.
func (e *AvDriftEstimator) Config() AvDriftConfig {
	return e.cfg
}

// Observe adds one clock pair to the current window.
func (e *AvDriftEstimator) Observe(mediaMicros, referenceMicros int64) error {
	return errNotImplemented
}

// Flush estimates drift over the full current window and reports the applied
// correction.
func (e *AvDriftEstimator) Flush() (DriftReport, error) {
	return DriftReport{}, errNotImplemented
}

// Reset drops buffered samples without rewinding applied corrections.
func (e *AvDriftEstimator) Reset() error {
	return errNotImplemented
}

// NoteGap records a discontinuity and drops samples collected before it.
func (e *AvDriftEstimator) NoteGap(gapMicros int64) error {
	return errNotImplemented
}

// Pending returns the number of samples buffered for the current window.
func (e *AvDriftEstimator) Pending() int {
	return 0
}

// State returns the current synchronization state.
func (e *AvDriftEstimator) State() DriftState {
	return DriftSynced
}

// TotalCorrectionMicros returns the sum of all reported corrections.
func (e *AvDriftEstimator) TotalCorrectionMicros() int64 {
	return 0
}

// Stats returns cumulative counters.
func (e *AvDriftEstimator) Stats() DriftStats {
	return DriftStats{}
}

// Snapshot exports the estimator state.
func (e *AvDriftEstimator) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the estimator state from a snapshot.
func (e *AvDriftEstimator) Restore(data []byte) error {
	return errNotImplemented
}
