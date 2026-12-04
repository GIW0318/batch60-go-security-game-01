package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while rolling recording segments and while recovering a
// partially sealed segment.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrNoActiveSegment = errors.New("no active segment")
	ErrSegmentOpen     = errors.New("segment already open")
	ErrNotOpen         = errors.New("segment is not open")
	ErrNotSealing      = errors.New("segment is not sealing")
	ErrNotKeyframe     = errors.New("frame is not a keyframe")
	ErrSegmentOverlap  = errors.New("segment overlaps a sealed segment")
	ErrBadSnapshot     = errors.New("malformed segment snapshot")
)

// SegmentState is the sealing state of one recording segment.
type SegmentState int

const (
	SegmentOpen SegmentState = iota
	SegmentSealing
	SegmentSealed
)

// RecordingConfig carries the retention bound for sealed segments.
type RecordingConfig struct {
	MaxSealedSegments int
}

// RecordingSegment is one rolled recording segment.
type RecordingSegment struct {
	ID         uint64
	StartFrame int64
	EndFrame   int64
	LastFrame  int64
	Frames     int
	Bytes      int64
	State      SegmentState
}

// RecoveryReport describes the changes made while recovering a snapshot.
type RecoveryReport struct {
	Sealed  int
	Dropped int
	Trimmed int
}

// RecordingStats reports the current segment occupancy.
type RecordingStats struct {
	Segments int
	Sealed   int
	Open     int
	Frames   int64
	Bytes    int64
}

// RecordingSegmentRoller owns the rolling segment list and its append cursor.
type RecordingSegmentRoller struct {
	cfg RecordingConfig
	mu  sync.Mutex
}

// NewRecordingSegmentRoller builds an empty roller with the given limits.
func NewRecordingSegmentRoller(cfg RecordingConfig) *RecordingSegmentRoller {
	return &RecordingSegmentRoller{cfg: cfg}
}

// Config returns the limits the roller was built with.
func (r *RecordingSegmentRoller) Config() RecordingConfig {
	return r.cfg
}

// StartSegment opens a new segment at a keyframe.
func (r *RecordingSegmentRoller) StartSegment(startFrame int64, keyframe bool) (RecordingSegment, error) {
	return RecordingSegment{}, errNotImplemented
}

// AppendFrame appends the next contiguous frame to the active segment.
func (r *RecordingSegmentRoller) AppendFrame(frameIndex int64, keyframe bool, bytes int64) error {
	return errNotImplemented
}

// BeginSeal records the boundary frame of the active segment and moves it to
// the sealing state.
func (r *RecordingSegmentRoller) BeginSeal(boundaryFrame int64) (RecordingSegment, error) {
	return RecordingSegment{}, errNotImplemented
}

// CommitSeal finishes the two-phase seal of the active segment.
func (r *RecordingSegmentRoller) CommitSeal() (RecordingSegment, error) {
	return RecordingSegment{}, errNotImplemented
}

// Recover settles a segment left in the sealing state.
func (r *RecordingSegmentRoller) Recover() (RecoveryReport, error) {
	return RecoveryReport{}, errNotImplemented
}

// ActiveSegment returns the current unfinalized segment.
func (r *RecordingSegmentRoller) ActiveSegment() (RecordingSegment, bool) {
	return RecordingSegment{}, false
}

// Segments returns every known segment in identifier order.
func (r *RecordingSegmentRoller) Segments() []RecordingSegment {
	return nil
}

// SegmentByID returns one segment by identifier.
func (r *RecordingSegmentRoller) SegmentByID(id uint64) (RecordingSegment, bool) {
	return RecordingSegment{}, false
}

// Stats reports segment, frame and byte counters.
func (r *RecordingSegmentRoller) Stats() RecordingStats {
	return RecordingStats{}
}

// Snapshot exports the roller state.
func (r *RecordingSegmentRoller) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the roller state from a snapshot.
func (r *RecordingSegmentRoller) Restore(data []byte) error {
	return errNotImplemented
}
