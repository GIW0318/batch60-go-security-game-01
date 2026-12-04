package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"sync"
)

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

const snapshotVersion = 1

// wave is the internal mutable record for one scheduled wave.
type wave struct {
	waveID    string
	frame     int64
	unitCount int
	state     string
	units     []SpawnedUnit
}

func (w *wave) status() WaveStatus {
	return WaveStatus{
		WaveID:    w.waveID,
		Frame:     w.frame,
		State:     w.state,
		UnitCount: w.unitCount,
		Spawned:   len(w.units),
	}
}

// snapshotWave is the persisted view of one wave.
type snapshotWave struct {
	WaveID    string        `json:"wave_id"`
	Frame     int64         `json:"frame"`
	UnitCount int           `json:"unit_count"`
	State     string        `json:"state"`
	Units     []SpawnedUnit `json:"units"`
}

// snapshotFormat is the on-disk representation of the scheduler.
type snapshotFormat struct {
	Version int             `json:"version"`
	Config  SchedulerConfig `json:"config"`
	Frame   int64           `json:"frame"`
	Waves   []snapshotWave  `json:"waves"`
}

// SpawnWaveScheduler owns wave plans, logical frame progress and spawned
// units.
type SpawnWaveScheduler struct {
	cfg       SchedulerConfig
	mu        sync.Mutex
	lastFrame int64
	waves     map[string]*wave
}

// NewSpawnWaveScheduler builds an empty scheduler with the given bounds.
func NewSpawnWaveScheduler(cfg SchedulerConfig) *SpawnWaveScheduler {
	return &SpawnWaveScheduler{
		cfg:       cfg,
		lastFrame: -1,
		waves:     make(map[string]*wave),
	}
}

// Config returns the bounds the scheduler was built with.
func (s *SpawnWaveScheduler) Config() SchedulerConfig {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}

// AddWave schedules one wave on a future logical frame.
func (s *SpawnWaveScheduler) AddWave(spec WaveSpec) error {
	if spec.WaveID == "" || spec.Frame < 0 || spec.UnitCount <= 0 {
		return ErrInvalidRequest
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.waves[spec.WaveID]; ok {
		return ErrWaveExists
	}
	if spec.Frame <= s.lastFrame {
		return ErrFrameOrder
	}
	if s.cfg.MaxWaves > 0 && len(s.waves) >= s.cfg.MaxWaves {
		return ErrLimitExceeded
	}
	s.waves[spec.WaveID] = &wave{
		waveID:    spec.WaveID,
		frame:     spec.Frame,
		unitCount: spec.UnitCount,
		state:     WavePending,
	}
	return nil
}

// dueWavesLocked returns pending/running waves whose scheduled frame is not
// later than frame, ordered by scheduled frame and then wave id.
func (s *SpawnWaveScheduler) dueWavesLocked(frame int64) []*wave {
	due := make([]*wave, 0)
	for _, w := range s.waves {
		if w.frame <= frame && (w.state == WavePending || w.state == WaveRunning) {
			due = append(due, w)
		}
	}
	sort.Slice(due, func(i, j int) bool {
		if due[i].frame != due[j].frame {
			return due[i].frame < due[j].frame
		}
		return due[i].waveID < due[j].waveID
	})
	return due
}

// activeWavesLocked returns all pending/running waves in the canonical order.
func (s *SpawnWaveScheduler) activeWavesLocked() []*wave {
	active := make([]*wave, 0)
	for _, w := range s.waves {
		if w.state == WavePending || w.state == WaveRunning {
			active = append(active, w)
		}
	}
	sort.Slice(active, func(i, j int) bool {
		if active[i].frame != active[j].frame {
			return active[i].frame < active[j].frame
		}
		return active[i].waveID < active[j].waveID
	})
	return active
}

// Tick advances the scheduler by exactly one logical frame.
func (s *SpawnWaveScheduler) Tick(frame int64) (TickReport, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if frame <= s.lastFrame {
		return TickReport{}, ErrFrameOrder
	}
	due := s.dueWavesLocked(frame)
	report := TickReport{Frame: frame, DueWaves: len(due)}
	s.lastFrame = frame
	if len(due) == 0 {
		return report, nil
	}
	target := due[0]
	remaining := target.unitCount - len(target.units)
	spawn := remaining
	if s.cfg.MaxUnitsPerFrame > 0 && spawn > s.cfg.MaxUnitsPerFrame {
		spawn = s.cfg.MaxUnitsPerFrame
	}
	for i := 0; i < spawn; i++ {
		index := len(target.units) + 1
		target.units = append(target.units, SpawnedUnit{
			UnitID: target.waveID + "#" + strconv.Itoa(index),
			WaveID: target.waveID,
			Index:  index,
			Frame:  frame,
		})
	}
	if target.state == WavePending {
		target.state = WaveRunning
	}
	if len(target.units) >= target.unitCount {
		target.state = WaveCompleted
		report.Completed = true
	}
	report.AdvancedWave = target.waveID
	report.Spawned = spawn
	return report, nil
}

// CancelWave cancels a pending or running wave and discards its units.
func (s *SpawnWaveScheduler) CancelWave(waveID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, ok := s.waves[waveID]
	if !ok {
		return ErrWaveUnknown
	}
	if w.state != WavePending && w.state != WaveRunning {
		return ErrWaveState
	}
	w.state = WaveCanceled
	w.units = nil
	return nil
}

// WaveState returns a copy of one wave's state.
func (s *SpawnWaveScheduler) WaveState(waveID string) (WaveStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, ok := s.waves[waveID]
	if !ok {
		return WaveStatus{}, ErrWaveUnknown
	}
	return w.status(), nil
}

// PendingWaves returns pending and running waves in frame order.
func (s *SpawnWaveScheduler) PendingWaves() []WaveStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	active := s.activeWavesLocked()
	out := make([]WaveStatus, 0, len(active))
	for _, w := range active {
		out = append(out, w.status())
	}
	return out
}

// Units returns the units created by one wave ordered by index.
func (s *SpawnWaveScheduler) Units(waveID string) ([]SpawnedUnit, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, ok := s.waves[waveID]
	if !ok {
		return nil, ErrWaveUnknown
	}
	out := make([]SpawnedUnit, len(w.units))
	copy(out, w.units)
	return out, nil
}

// Frame returns the most recently processed logical frame.
func (s *SpawnWaveScheduler) Frame() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastFrame
}

// Stats reports wave state counts and the live unit total.
func (s *SpawnWaveScheduler) Stats() SchedulerStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	stats := SchedulerStats{Waves: len(s.waves)}
	for _, w := range s.waves {
		switch w.state {
		case WavePending:
			stats.Pending++
		case WaveRunning:
			stats.Running++
		case WaveCompleted:
			stats.Completed++
		case WaveCanceled:
			stats.Canceled++
		}
		stats.Units += len(w.units)
	}
	return stats
}

// Snapshot exports the frame clock, wave states and spawned units.
func (s *SpawnWaveScheduler) Snapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := make([]string, 0, len(s.waves))
	for id := range s.waves {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	snap := snapshotFormat{
		Version: snapshotVersion,
		Config:  s.cfg,
		Frame:   s.lastFrame,
		Waves:   make([]snapshotWave, 0, len(ids)),
	}
	for _, id := range ids {
		w := s.waves[id]
		units := make([]SpawnedUnit, len(w.units))
		copy(units, w.units)
		snap.Waves = append(snap.Waves, snapshotWave{
			WaveID:    w.waveID,
			Frame:     w.frame,
			UnitCount: w.unitCount,
			State:     w.state,
			Units:     units,
		})
	}
	data, err := json.Marshal(snap)
	if err != nil {
		return nil, ErrBadSnapshot
	}
	return data, nil
}

func validWaveState(state string) bool {
	switch state {
	case WavePending, WaveRunning, WaveCompleted, WaveCanceled:
		return true
	default:
		return false
	}
}

// Restore replaces the whole scheduler state from a snapshot.
func (s *SpawnWaveScheduler) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var snap snapshotFormat
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Version != snapshotVersion || snap.Frame < -1 {
		return ErrBadSnapshot
	}
	restored := make(map[string]*wave, len(snap.Waves))
	for _, sw := range snap.Waves {
		if sw.WaveID == "" || sw.Frame < 0 || sw.UnitCount <= 0 || !validWaveState(sw.State) {
			return ErrBadSnapshot
		}
		if _, duplicate := restored[sw.WaveID]; duplicate {
			return ErrBadSnapshot
		}
		if len(sw.Units) > sw.UnitCount {
			return ErrBadSnapshot
		}
		for position, unit := range sw.Units {
			index := position + 1
			expectedID := sw.WaveID + "#" + strconv.Itoa(index)
			if unit.UnitID != expectedID || unit.WaveID != sw.WaveID || unit.Index != index ||
				unit.Frame < 0 || unit.Frame > snap.Frame {
				return ErrBadSnapshot
			}
		}
		switch sw.State {
		case WavePending, WaveCanceled:
			if len(sw.Units) != 0 {
				return ErrBadSnapshot
			}
		case WaveRunning:
			if len(sw.Units) == 0 || len(sw.Units) >= sw.UnitCount {
				return ErrBadSnapshot
			}
		case WaveCompleted:
			if len(sw.Units) != sw.UnitCount {
				return ErrBadSnapshot
			}
		}
		units := make([]SpawnedUnit, len(sw.Units))
		copy(units, sw.Units)
		restored[sw.WaveID] = &wave{
			waveID:    sw.WaveID,
			frame:     sw.Frame,
			unitCount: sw.UnitCount,
			state:     sw.State,
			units:     units,
		}
	}
	if snap.Config.MaxWaves > 0 && len(restored) > snap.Config.MaxWaves {
		return ErrBadSnapshot
	}
	s.mu.Lock()
	s.cfg = snap.Config
	s.lastFrame = snap.Frame
	s.waves = restored
	s.mu.Unlock()
	return nil
}
