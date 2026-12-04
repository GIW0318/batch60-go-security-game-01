package task

import (
	"encoding/json"
	"errors"
	"sync"
)

const http2SettingsSnapshotVersion = 1

// Errors reported while sequencing HTTP/2 settings frames and their
// acknowledgements.
var (
	ErrInvalidSetting  = errors.New("invalid setting")
	ErrUnknownSequence = errors.New("unknown settings sequence")
	ErrOutOfOrder      = errors.New("settings acknowledgement out of order")
	ErrSettingsBudget  = errors.New("pending settings budget exhausted")
	ErrBadSnapshot     = errors.New("malformed settings snapshot")
)

// Http2Setting is one identifier and value pair carried by a settings frame.
type Http2Setting struct {
	ID    uint16 `json:"id"`
	Value uint32 `json:"value"`
}

// Http2SettingsConfig carries the bound on settings frames that may stay
// pending at the same time. A non-positive value means no bound.
type Http2SettingsConfig struct {
	MaxPending int
}

// SettingsFrameState is the acknowledgement state of one settings frame.
type SettingsFrameState string

// Settings frame states.
const (
	SettingsPending SettingsFrameState = "pending"
	SettingsApplied SettingsFrameState = "applied"
)

// Http2SettingsFrame is one sent settings frame and its acknowledgement state.
type Http2SettingsFrame struct {
	Sequence uint64
	Settings []Http2Setting
	State    SettingsFrameState
}

// Http2SettingsStats reports the sent, pending and applied frame counts and the
// number of effective settings.
type Http2SettingsStats struct {
	Sent              int
	Pending           int
	Applied           int
	EffectiveSettings int
}

// Http2SettingsSequencer owns the send order of local settings frames, the
// acknowledgement watermark and the effective settings map.
type Http2SettingsSequencer struct {
	cfg Http2SettingsConfig
	mu  sync.Mutex

	nextSequence uint64
	watermark    uint64
	frames       map[uint64]Http2SettingsFrame
	effective    map[uint16]uint32
	pending      int
	applied      int
}

// NewHttp2SettingsSequencer builds an empty sequencer with the given bound.
func NewHttp2SettingsSequencer(cfg Http2SettingsConfig) *Http2SettingsSequencer {
	return &Http2SettingsSequencer{
		cfg:          cfg,
		nextSequence: 1,
		frames:       make(map[uint64]Http2SettingsFrame),
		effective:    make(map[uint16]uint32),
	}
}

// Config returns the limits the sequencer was built with.
func (s *Http2SettingsSequencer) Config() Http2SettingsConfig {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}

// Send validates and records one settings frame, returning its sequence.
func (s *Http2SettingsSequencer) Send(settings []Http2Setting) (uint64, error) {
	if err := validateHttp2Settings(settings); err != nil {
		return 0, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.initialize()

	if s.cfg.MaxPending > 0 && s.pending >= s.cfg.MaxPending {
		return 0, ErrSettingsBudget
	}

	sequence := s.nextSequence
	s.nextSequence++
	s.frames[sequence] = Http2SettingsFrame{
		Sequence: sequence,
		Settings: cloneHttp2Settings(settings),
		State:    SettingsPending,
	}
	s.pending++
	return sequence, nil
}

// Acknowledge applies the acknowledgement of one settings frame. Only the next
// unapplied sequence advances the watermark; duplicate acknowledgements of an
// applied frame are accepted without moving the watermark.
func (s *Http2SettingsSequencer) Acknowledge(sequence uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if sequence == 0 || sequence >= s.nextSequence {
		return ErrUnknownSequence
	}
	frame, ok := s.frames[sequence]
	if !ok {
		return ErrUnknownSequence
	}
	if frame.State == SettingsApplied {
		return nil
	}
	if sequence != s.watermark+1 {
		return ErrOutOfOrder
	}

	frame.State = SettingsApplied
	s.frames[sequence] = frame
	s.watermark = sequence
	s.pending--
	s.applied++
	for _, setting := range frame.Settings {
		s.effective[setting.ID] = setting.Value
	}
	return nil
}

// Frame returns one sent settings frame.
func (s *Http2SettingsSequencer) Frame(sequence uint64) (Http2SettingsFrame, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	frame, ok := s.frames[sequence]
	if !ok {
		return Http2SettingsFrame{}, false
	}
	return Http2SettingsFrame{
		Sequence: frame.Sequence,
		Settings: cloneHttp2Settings(frame.Settings),
		State:    frame.State,
	}, true
}

// Watermark returns the highest contiguously acknowledged sequence.
func (s *Http2SettingsSequencer) Watermark() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.watermark
}

// Effective returns the merged settings of every applied frame, ordered by
// identifier.
func (s *Http2SettingsSequencer) Effective() []Http2Setting {
	s.mu.Lock()
	defer s.mu.Unlock()

	effective := make([]Http2Setting, 0, len(s.effective))
	for id := uint16(1); id <= 6; id++ {
		if value, ok := s.effective[id]; ok {
			effective = append(effective, Http2Setting{ID: id, Value: value})
		}
	}
	return effective
}

// Pending returns the number of frames still waiting for their acknowledgement.
func (s *Http2SettingsSequencer) Pending() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pending
}

// Stats reports the send, pending and applied counts and the effective setting
// count.
func (s *Http2SettingsSequencer) Stats() Http2SettingsStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Http2SettingsStats{
		Sent:              len(s.frames),
		Pending:           s.pending,
		Applied:           s.applied,
		EffectiveSettings: len(s.effective),
	}
}

// Snapshot exports the send order, the acknowledgement watermark and every
// frame state.
func (s *Http2SettingsSequencer) Snapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initialize()

	frames := make([]http2SettingsSnapshotFrame, 0, len(s.frames))
	for sequence := uint64(1); sequence < s.nextSequence; sequence++ {
		frame, ok := s.frames[sequence]
		if !ok {
			return nil, ErrBadSnapshot
		}
		frames = append(frames, http2SettingsSnapshotFrame{
			Sequence: frame.Sequence,
			Settings: cloneHttp2Settings(frame.Settings),
			State:    frame.State,
		})
	}
	snapshot := http2SettingsSnapshot{
		Version:      http2SettingsSnapshotVersion,
		Config:       s.cfg,
		NextSequence: s.nextSequence,
		Watermark:    s.watermark,
		Frames:       frames,
	}
	return json.Marshal(snapshot)
}

// Restore replaces the whole sequencer state from a snapshot.
func (s *Http2SettingsSequencer) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snapshot http2SettingsSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Version != http2SettingsSnapshotVersion {
		return ErrBadSnapshot
	}
	if snapshot.NextSequence != uint64(len(snapshot.Frames))+1 {
		return ErrBadSnapshot
	}
	if snapshot.Watermark > uint64(len(snapshot.Frames)) {
		return ErrBadSnapshot
	}

	for index, frame := range snapshot.Frames {
		expectedSequence := uint64(index + 1)
		if frame.Sequence != expectedSequence {
			return ErrBadSnapshot
		}
		if err := validateHttp2Settings(frame.Settings); err != nil {
			return ErrBadSnapshot
		}
		switch frame.State {
		case SettingsApplied:
			if frame.Sequence > snapshot.Watermark {
				return ErrBadSnapshot
			}
		case SettingsPending:
			if frame.Sequence <= snapshot.Watermark {
				return ErrBadSnapshot
			}
		default:
			return ErrBadSnapshot
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.cfg = snapshot.Config
	s.nextSequence = snapshot.NextSequence
	s.watermark = snapshot.Watermark
	s.frames = make(map[uint64]Http2SettingsFrame, len(snapshot.Frames))
	s.effective = make(map[uint16]uint32)
	s.pending = 0
	s.applied = 0

	for _, frame := range snapshot.Frames {
		settings := cloneHttp2Settings(frame.Settings)
		s.frames[frame.Sequence] = Http2SettingsFrame{
			Sequence: frame.Sequence,
			Settings: settings,
			State:    frame.State,
		}
		if frame.State == SettingsApplied {
			s.applied++
			for _, setting := range settings {
				s.effective[setting.ID] = setting.Value
			}
		} else {
			s.pending++
		}
	}
	return nil
}

func (s *Http2SettingsSequencer) initialize() {
	if s.nextSequence == 0 {
		s.nextSequence = 1
	}
	if s.frames == nil {
		s.frames = make(map[uint64]Http2SettingsFrame)
	}
	if s.effective == nil {
		s.effective = make(map[uint16]uint32)
	}
}

func validateHttp2Settings(settings []Http2Setting) error {
	if len(settings) == 0 {
		return ErrInvalidSetting
	}

	seen := make(map[uint16]struct{}, len(settings))
	for _, setting := range settings {
		if setting.ID < 1 || setting.ID > 6 {
			return ErrInvalidSetting
		}
		if _, ok := seen[setting.ID]; ok {
			return ErrInvalidSetting
		}
		seen[setting.ID] = struct{}{}

		switch setting.ID {
		case 2:
			if setting.Value > 1 {
				return ErrInvalidSetting
			}
		case 4:
			if setting.Value > 2147483647 {
				return ErrInvalidSetting
			}
		case 5:
			if setting.Value < 16384 || setting.Value > 16777215 {
				return ErrInvalidSetting
			}
		}
	}
	return nil
}

func cloneHttp2Settings(settings []Http2Setting) []Http2Setting {
	return append([]Http2Setting(nil), settings...)
}

// http2SettingsSnapshot is the serialized form of the sequencer.
type http2SettingsSnapshot struct {
	Version      int                          `json:"version"`
	Config       Http2SettingsConfig          `json:"config"`
	NextSequence uint64                       `json:"nextSequence"`
	Watermark    uint64                       `json:"watermark"`
	Frames       []http2SettingsSnapshotFrame `json:"frames"`
}

// http2SettingsSnapshotFrame is one serialized settings frame.
type http2SettingsSnapshotFrame struct {
	Sequence uint64             `json:"sequence"`
	Settings []Http2Setting     `json:"settings"`
	State    SettingsFrameState `json:"state"`
}
