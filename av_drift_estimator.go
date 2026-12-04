package task

import (
	"encoding/json"
	"errors"
	"sync"
)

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

// snapshotMagic identifies a serialized AvDriftEstimator payload.
const snapshotMagic = "av-drift-estimator-snapshot-v1"

type snapshotPayload struct {
	Magic           string        `json:"magic"`
	Config          AvDriftConfig `json:"config"`
	Samples         []int64       `json:"samples"`
	TotalSamples    int64         `json:"totalSamples"`
	Windows         int64         `json:"windows"`
	Corrections     int64         `json:"corrections"`
	OverThreshold   int64         `json:"overThreshold"`
	Discontinuities int64         `json:"discontinuities"`
	Resets          int64         `json:"resets"`
	TotalCorrection int64         `json:"totalCorrection"`
	State           DriftState    `json:"state"`
}

// AvDriftEstimator estimates media-clock drift against a reference clock over
// fixed sample windows. All exported operations take the same mutex so an
// observation can never straddle two windows and concurrent flushes can never
// consume the same samples.
type AvDriftEstimator struct {
	cfg             AvDriftConfig
	mu              sync.Mutex
	samples         []int64
	totalSamples    int64
	windows         int64
	corrections     int64
	overThreshold   int64
	discontinuities int64
	resets          int64
	totalCorrection int64
	state           DriftState
}

// NewAvDriftEstimator builds an empty estimator with the given configuration.
func NewAvDriftEstimator(cfg AvDriftConfig) *AvDriftEstimator {
	return &AvDriftEstimator{cfg: cfg, state: DriftSynced}
}

// Config returns the configuration the estimator was built with.
func (e *AvDriftEstimator) Config() AvDriftConfig {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.cfg
}

// Observe adds one clock pair to the current window. Drift is the signed
// reference-minus-media difference in microseconds.
func (e *AvDriftEstimator) Observe(mediaMicros, referenceMicros int64) error {
	if mediaMicros < 0 || referenceMicros < 0 {
		return ErrInvalidRequest
	}
	drift := referenceMicros - mediaMicros
	e.mu.Lock()
	defer e.mu.Unlock()
	e.samples = append(e.samples, drift)
	e.totalSamples++
	return nil
}

// Flush estimates drift over the full current window and reports the applied
// correction. Only one fixed-size window is consumed per call.
func (e *AvDriftEstimator) Flush() (DriftReport, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.cfg.WindowSamples <= 0 || len(e.samples) < e.cfg.WindowSamples {
		return DriftReport{}, ErrWindowNotReady
	}

	windowSize := e.cfg.WindowSamples
	var sum int64
	for _, drift := range e.samples[:windowSize] {
		sum += drift
	}
	mean := sum / int64(windowSize)

	report := DriftReport{
		Samples:         windowSize,
		MeanDriftMicros: mean,
	}
	e.windows++

	if absInt64(mean) <= e.cfg.ThresholdMicros {
		e.state = DriftSynced
		report.State = DriftSynced
	} else {
		e.overThreshold++
		correction := mean
		if e.cfg.MaxCorrectionMicros > 0 && absInt64(correction) > e.cfg.MaxCorrectionMicros {
			if correction > 0 {
				correction = e.cfg.MaxCorrectionMicros
			} else {
				correction = -e.cfg.MaxCorrectionMicros
			}
		}
		e.state = DriftCorrected
		e.corrections++
		e.totalCorrection += correction
		report.CorrectionMicros = correction
		report.State = DriftCorrected
	}

	remaining := make([]int64, len(e.samples)-windowSize)
	copy(remaining, e.samples[windowSize:])
	e.samples = remaining
	return report, nil
}

// Reset drops buffered samples without rewinding applied corrections or
// historical counters.
func (e *AvDriftEstimator) Reset() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.samples = nil
	e.state = DriftSynced
	e.resets++
	return nil
}

// NoteGap records a discontinuity and drops samples collected before it. Gaps
// beyond MaxGapMicros are still recorded as discontinuities.
func (e *AvDriftEstimator) NoteGap(gapMicros int64) error {
	if gapMicros <= 0 {
		return ErrInvalidRequest
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.samples = nil
	e.state = DriftSynced
	e.discontinuities++
	return nil
}

// Pending returns the number of samples buffered for the current window.
func (e *AvDriftEstimator) Pending() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.samples)
}

// State returns the current synchronization state.
func (e *AvDriftEstimator) State() DriftState {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.state
}

// TotalCorrectionMicros returns the sum of all reported corrections.
func (e *AvDriftEstimator) TotalCorrectionMicros() int64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.totalCorrection
}

// Stats returns cumulative counters.
func (e *AvDriftEstimator) Stats() DriftStats {
	e.mu.Lock()
	defer e.mu.Unlock()
	return DriftStats{
		Samples:         e.totalSamples,
		Windows:         e.windows,
		Corrections:     e.corrections,
		OverThreshold:   e.overThreshold,
		Discontinuities: e.discontinuities,
		Resets:          e.resets,
	}
}

// Snapshot exports the estimator state, including buffered samples, applied
// corrections, the current state and every cumulative counter.
func (e *AvDriftEstimator) Snapshot() ([]byte, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	samples := make([]int64, len(e.samples))
	copy(samples, e.samples)
	payload := snapshotPayload{
		Magic:           snapshotMagic,
		Config:          e.cfg,
		Samples:         samples,
		TotalSamples:    e.totalSamples,
		Windows:         e.windows,
		Corrections:     e.corrections,
		OverThreshold:   e.overThreshold,
		Discontinuities: e.discontinuities,
		Resets:          e.resets,
		TotalCorrection: e.totalCorrection,
		State:           e.state,
	}
	return json.Marshal(payload)
}

// Restore replaces the estimator state from a snapshot. Empty or unrecognized
// payloads are rejected without touching the current state.
func (e *AvDriftEstimator) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Magic != snapshotMagic {
		return ErrBadSnapshot
	}

	samples := make([]int64, len(payload.Samples))
	copy(samples, payload.Samples)

	e.mu.Lock()
	defer e.mu.Unlock()
	e.cfg = payload.Config
	e.samples = samples
	e.totalSamples = payload.TotalSamples
	e.windows = payload.Windows
	e.corrections = payload.Corrections
	e.overThreshold = payload.OverThreshold
	e.discontinuities = payload.Discontinuities
	e.resets = payload.Resets
	e.totalCorrection = payload.TotalCorrection
	e.state = payload.State
	return nil
}

func absInt64(value int64) int64 {
	if value < 0 {
		return -value
	}
	return value
}
