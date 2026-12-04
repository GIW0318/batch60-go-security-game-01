package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"sync"
)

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

// frameRecord keeps the append-time keyframe marker of one appended frame.
type frameRecord struct {
	FrameIndex int64
	Keyframe   bool
	Bytes      int64
}

// segmentState is the internal, mutable representation of a segment.
type segmentState struct {
	ID         uint64
	StartFrame int64
	EndFrame   int64
	LastFrame  int64
	Frames     int
	Bytes      int64
	State      SegmentState
	FramesLog  []frameRecord
}

func (s *segmentState) snapshot() RecordingSegment {
	return RecordingSegment{
		ID:         s.ID,
		StartFrame: s.StartFrame,
		EndFrame:   s.EndFrame,
		LastFrame:  s.LastFrame,
		Frames:     s.Frames,
		Bytes:      s.Bytes,
		State:      s.State,
	}
}

// isKeyframeAt reports whether frameIndex was recorded as a keyframe when it
// entered the segment. The start frame itself is the segment's first keyframe.
func (s *segmentState) isKeyframeAt(frameIndex int64) bool {
	if frameIndex == s.StartFrame {
		return true
	}
	for _, frame := range s.FramesLog {
		if frame.FrameIndex == frameIndex {
			return frame.Keyframe
		}
	}
	return false
}

// trimTo caps the segment at endFrame, keeping only appended frames up to and
// including endFrame. Frames and bytes are recomputed from the retained frames.
func (s *segmentState) trimTo(endFrame int64) {
	retained := make([]frameRecord, 0, len(s.FramesLog))
	var frames int
	var totalBytes int64
	for _, frame := range s.FramesLog {
		if frame.FrameIndex > endFrame {
			continue
		}
		retained = append(retained, frame)
		frames++
		totalBytes += frame.Bytes
	}
	s.FramesLog = retained
	s.Frames = frames
	s.Bytes = totalBytes
	s.EndFrame = endFrame
	s.LastFrame = endFrame
}

// rollerSnapshot is the on-wire representation of the roller state.
type rollerSnapshot struct {
	Magic    string         `json:"magic"`
	NextID   uint64         `json:"next_id"`
	Segments []segmentState `json:"segments"`
}

const snapshotMagic = "recording-segment-roller-v1"

// RecordingSegmentRoller owns the rolling segment list and its append cursor.
type RecordingSegmentRoller struct {
	cfg      RecordingConfig
	mu       sync.Mutex
	segments []*segmentState
	nextID   uint64
}

// NewRecordingSegmentRoller builds an empty roller with the given limits.
func NewRecordingSegmentRoller(cfg RecordingConfig) *RecordingSegmentRoller {
	return &RecordingSegmentRoller{
		cfg:    cfg,
		nextID: 1,
	}
}

// Config returns the limits the roller was built with.
func (r *RecordingSegmentRoller) Config() RecordingConfig {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cfg
}

// activeLocked returns the current unfinalized segment, if any.
func (r *RecordingSegmentRoller) activeLocked() *segmentState {
	if len(r.segments) == 0 {
		return nil
	}
	last := r.segments[len(r.segments)-1]
	if last.State == SegmentSealed {
		return nil
	}
	return last
}

// lastSealedEndLocked returns the end frame of the most recent sealed segment.
func (r *RecordingSegmentRoller) lastSealedEndLocked() (int64, bool) {
	for index := len(r.segments) - 1; index >= 0; index-- {
		segment := r.segments[index]
		if segment.State == SegmentSealed {
			return segment.EndFrame, true
		}
	}
	return 0, false
}

// StartSegment opens a new segment at a keyframe.
func (r *RecordingSegmentRoller) StartSegment(startFrame int64, keyframe bool) (RecordingSegment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if startFrame < 0 {
		return RecordingSegment{}, ErrInvalidRequest
	}
	if !keyframe {
		return RecordingSegment{}, ErrNotKeyframe
	}
	if active := r.activeLocked(); active != nil {
		return RecordingSegment{}, ErrSegmentOpen
	}
	if sealedEnd, ok := r.lastSealedEndLocked(); ok && startFrame <= sealedEnd {
		return RecordingSegment{}, ErrSegmentOverlap
	}

	segment := &segmentState{
		ID:         r.nextID,
		StartFrame: startFrame,
		LastFrame:  startFrame,
		State:      SegmentOpen,
	}
	r.nextID++
	r.segments = append(r.segments, segment)
	return segment.snapshot(), nil
}

// AppendFrame appends the next contiguous frame to the active segment.
func (r *RecordingSegmentRoller) AppendFrame(frameIndex int64, keyframe bool, bytes int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	active := r.activeLocked()
	if active == nil {
		return ErrNoActiveSegment
	}
	if active.State != SegmentOpen {
		return ErrNotOpen
	}
	expected := active.StartFrame + 1
	if active.Frames > 0 {
		expected = active.LastFrame + 1
	}
	if frameIndex != expected || bytes < 0 {
		return ErrInvalidRequest
	}

	active.FramesLog = append(active.FramesLog, frameRecord{
		FrameIndex: frameIndex,
		Keyframe:   keyframe,
		Bytes:      bytes,
	})
	active.Frames++
	active.Bytes += bytes
	active.LastFrame = frameIndex
	return nil
}

// BeginSeal records the boundary frame of the active segment and moves it to
// the sealing state.
func (r *RecordingSegmentRoller) BeginSeal(boundaryFrame int64) (RecordingSegment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	active := r.activeLocked()
	if active == nil {
		return RecordingSegment{}, ErrNoActiveSegment
	}
	if active.State != SegmentOpen {
		return RecordingSegment{}, ErrNotOpen
	}
	if boundaryFrame != active.LastFrame {
		return RecordingSegment{}, ErrInvalidRequest
	}
	if !active.isKeyframeAt(boundaryFrame) {
		return RecordingSegment{}, ErrNotKeyframe
	}

	active.EndFrame = boundaryFrame
	active.State = SegmentSealing
	return active.snapshot(), nil
}

// CommitSeal finishes the two-phase seal of the active segment.
func (r *RecordingSegmentRoller) CommitSeal() (RecordingSegment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	active := r.activeLocked()
	if active == nil {
		return RecordingSegment{}, ErrNoActiveSegment
	}
	if active.State != SegmentSealing {
		return RecordingSegment{}, ErrNotSealing
	}

	active.State = SegmentSealed
	return active.snapshot(), nil
}

// settleOverlapsLocked enforces non-overlapping sealed boundaries. Each sealed
// segment must end before the start frame of every segment following it; a
// segment that cannot keep its start frame is dropped entirely.
func (r *RecordingSegmentRoller) settleOverlapsLocked() RecoveryReport {
	report := RecoveryReport{}
	if len(r.segments) == 0 {
		return report
	}

	// minimumStart[i] is the smallest start frame among segments after i.
	minimumStart := make([]int64, len(r.segments))
	minimumStart[len(r.segments)-1] = r.segments[len(r.segments)-1].StartFrame
	for index := len(r.segments) - 2; index >= 0; index-- {
		candidate := r.segments[index+1].StartFrame
		if minimumStart[index+1] < candidate {
			candidate = minimumStart[index+1]
		}
		minimumStart[index] = candidate
	}

	kept := make([]*segmentState, 0, len(r.segments))
	for index, segment := range r.segments {
		if segment.State != SegmentSealed || index+1 >= len(r.segments) {
			kept = append(kept, segment)
			continue
		}
		nextStart := minimumStart[index+1]
		if segment.EndFrame < nextStart {
			kept = append(kept, segment)
			continue
		}
		newEnd := nextStart - 1
		if newEnd < segment.StartFrame {
			report.Dropped++
			continue
		}
		segment.trimTo(newEnd)
		report.Trimmed++
		kept = append(kept, segment)
	}
	r.segments = kept
	return report
}

// Recover settles a segment left in the sealing state.
func (r *RecordingSegmentRoller) Recover() (RecoveryReport, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	report := RecoveryReport{}
	for _, segment := range r.segments {
		if segment.State == SegmentSealing {
			segment.State = SegmentSealed
			report.Sealed++
		}
	}
	overlap := r.settleOverlapsLocked()
	report.Dropped = overlap.Dropped
	report.Trimmed = overlap.Trimmed
	return report, nil
}

// ActiveSegment returns the current unfinalized segment.
func (r *RecordingSegmentRoller) ActiveSegment() (RecordingSegment, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	active := r.activeLocked()
	if active == nil {
		return RecordingSegment{}, false
	}
	return active.snapshot(), true
}

// Segments returns every known segment in identifier order.
func (r *RecordingSegmentRoller) Segments() []RecordingSegment {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]RecordingSegment, 0, len(r.segments))
	for _, segment := range r.segments {
		out = append(out, segment.snapshot())
	}
	return out
}

// SegmentByID returns one segment by identifier.
func (r *RecordingSegmentRoller) SegmentByID(id uint64) (RecordingSegment, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, segment := range r.segments {
		if segment.ID == id {
			return segment.snapshot(), true
		}
	}
	return RecordingSegment{}, false
}

// Stats reports segment, frame and byte counters.
func (r *RecordingSegmentRoller) Stats() RecordingStats {
	r.mu.Lock()
	defer r.mu.Unlock()
	stats := RecordingStats{Segments: len(r.segments)}
	for _, segment := range r.segments {
		if segment.State == SegmentSealed {
			stats.Sealed++
		} else {
			stats.Open++
		}
		stats.Frames += int64(segment.Frames)
		stats.Bytes += segment.Bytes
	}
	return stats
}

// Snapshot exports the roller state.
func (r *RecordingSegmentRoller) Snapshot() ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	segments := make([]segmentState, 0, len(r.segments))
	for _, segment := range r.segments {
		segments = append(segments, *segment)
	}
	payload := rollerSnapshot{
		Magic:    snapshotMagic,
		NextID:   r.nextID,
		Segments: segments,
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the roller state from a snapshot.
func (r *RecordingSegmentRoller) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var payload rollerSnapshot
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(&payload); err != nil {
		return ErrBadSnapshot
	}
	var extra json.RawMessage
	if err := decoder.Decode(&extra); err != io.EOF {
		return ErrBadSnapshot
	}
	if payload.Magic != snapshotMagic || payload.NextID == 0 {
		return ErrBadSnapshot
	}

	segments := make([]*segmentState, 0, len(payload.Segments))
	ids := make(map[uint64]struct{}, len(payload.Segments))
	var lastID uint64
	for index := range payload.Segments {
		segment := payload.Segments[index]
		if segment.ID == 0 || segment.StartFrame < 0 || segment.EndFrame < 0 || segment.LastFrame < segment.StartFrame {
			return ErrBadSnapshot
		}
		if segment.Frames < 0 || segment.Bytes < 0 || segment.State < SegmentOpen || segment.State > SegmentSealed {
			return ErrBadSnapshot
		}
		if _, exists := ids[segment.ID]; exists {
			return ErrBadSnapshot
		}
		if segment.ID <= lastID {
			return ErrBadSnapshot
		}

		if len(segment.FramesLog) != segment.Frames {
			return ErrBadSnapshot
		}
		var summedBytes int64
		expectedFrame := segment.StartFrame
		for _, frame := range segment.FramesLog {
			expectedFrame++
			if frame.FrameIndex != expectedFrame || frame.Bytes < 0 {
				return ErrBadSnapshot
			}
			summedBytes += frame.Bytes
		}
		if summedBytes != segment.Bytes {
			return ErrBadSnapshot
		}
		expectedLast := segment.StartFrame
		if segment.Frames > 0 {
			expectedLast = segment.FramesLog[segment.Frames-1].FrameIndex
		}
		if segment.LastFrame != expectedLast {
			return ErrBadSnapshot
		}
		if segment.State != SegmentOpen {
			if segment.EndFrame < segment.StartFrame || segment.EndFrame > segment.LastFrame {
				return ErrBadSnapshot
			}
			if !segment.isKeyframeAt(segment.EndFrame) {
				return ErrBadSnapshot
			}
		}
		ids[segment.ID] = struct{}{}
		lastID = segment.ID
		segments = append(segments, &segment)
	}
	if payload.NextID <= lastID {
		return ErrBadSnapshot
	}

	r.mu.Lock()
	r.segments = segments
	r.nextID = payload.NextID
	r.mu.Unlock()
	return nil
}
