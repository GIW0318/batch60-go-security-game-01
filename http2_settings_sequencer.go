package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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
}

// NewHttp2SettingsSequencer builds an empty sequencer with the given bound.
func NewHttp2SettingsSequencer(cfg Http2SettingsConfig) *Http2SettingsSequencer {
	return &Http2SettingsSequencer{cfg: cfg}
}

// Config returns the limits the sequencer was built with.
func (s *Http2SettingsSequencer) Config() Http2SettingsConfig {
	return s.cfg
}

// Send validates and records one settings frame, returning its sequence.
func (s *Http2SettingsSequencer) Send(settings []Http2Setting) (uint64, error) {
	return 0, errNotImplemented
}

// Acknowledge applies the acknowledgement of one settings frame. Only the next
// unapplied sequence advances the watermark; duplicate acknowledgements of an
// applied frame are accepted without moving the watermark.
func (s *Http2SettingsSequencer) Acknowledge(sequence uint64) error {
	return errNotImplemented
}

// Frame returns one sent settings frame.
func (s *Http2SettingsSequencer) Frame(sequence uint64) (Http2SettingsFrame, bool) {
	return Http2SettingsFrame{}, false
}

// Watermark returns the highest contiguously acknowledged sequence.
func (s *Http2SettingsSequencer) Watermark() uint64 {
	return 0
}

// Effective returns the merged settings of every applied frame, ordered by
// identifier.
func (s *Http2SettingsSequencer) Effective() []Http2Setting {
	return nil
}

// Pending returns the number of frames still waiting for their acknowledgement.
func (s *Http2SettingsSequencer) Pending() int {
	return 0
}

// Stats reports the send, pending and applied counts and the effective setting
// count.
func (s *Http2SettingsSequencer) Stats() Http2SettingsStats {
	return Http2SettingsStats{}
}

// Snapshot exports the send order, the acknowledgement watermark and every
// frame state.
func (s *Http2SettingsSequencer) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole sequencer state from a snapshot.
func (s *Http2SettingsSequencer) Restore(data []byte) error {
	return errNotImplemented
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
