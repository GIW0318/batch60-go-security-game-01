package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch60-go-game-av-04"
)

func newSegmentRoller() *impl.RecordingSegmentRoller {
	return impl.NewRecordingSegmentRoller(impl.RecordingConfig{MaxSealedSegments: 0})
}

func mustStartSegment(t *testing.T, r *impl.RecordingSegmentRoller, startFrame int64) impl.RecordingSegment {
	t.Helper()
	seg, err := r.StartSegment(startFrame, true)
	if err != nil {
		t.Fatalf("StartSegment(%d) failed: %v", startFrame, err)
	}
	return seg
}

func mustAppendFrame(t *testing.T, r *impl.RecordingSegmentRoller, frameIndex int64, keyframe bool, bytes int64) {
	t.Helper()
	if err := r.AppendFrame(frameIndex, keyframe, bytes); err != nil {
		t.Fatalf("AppendFrame(%d, %v, %d) failed: %v", frameIndex, keyframe, bytes, err)
	}
}

func TestStartSegmentValidatesKeyframeAndFrame(t *testing.T) {
	r := newSegmentRoller()
	if _, err := r.StartSegment(-1, true); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative start error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.StartSegment(10, false); !errors.Is(err, impl.ErrNotKeyframe) {
		t.Fatalf("non-keyframe start error = %v, want ErrNotKeyframe", err)
	}
	seg := mustStartSegment(t, r, 10)
	if seg.ID != 1 || seg.StartFrame != 10 || seg.State != impl.SegmentOpen {
		t.Fatalf("segment = %+v, want id 1 starting at 10 and open", seg)
	}
	active, ok := r.ActiveSegment()
	if !ok || active.ID != seg.ID {
		t.Fatalf("ActiveSegment = %+v/%v, want id %d", active, ok, seg.ID)
	}
}

func TestStartSegmentRejectsSecondActive(t *testing.T) {
	r := newSegmentRoller()
	mustStartSegment(t, r, 10)
	if _, err := r.StartSegment(20, true); !errors.Is(err, impl.ErrSegmentOpen) {
		t.Fatalf("second start error = %v, want ErrSegmentOpen", err)
	}
	if stats := r.Stats(); stats.Segments != 1 || stats.Open != 1 {
		t.Fatalf("stats = %+v, want one open segment", stats)
	}
}

func TestAppendFrameEnforcesContiguity(t *testing.T) {
	r := newSegmentRoller()
	mustStartSegment(t, r, 10)
	if err := r.AppendFrame(12, true, 100); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("skipped frame error = %v, want ErrInvalidRequest", err)
	}
	mustAppendFrame(t, r, 11, true, 100)
	active, ok := r.ActiveSegment()
	if !ok || active.Frames != 1 || active.LastFrame != 11 || active.Bytes != 100 {
		t.Fatalf("active segment = %+v/%v, want one frame through 11 and 100 bytes", active, ok)
	}
	if err := r.AppendFrame(12, false, -1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative byte error = %v, want ErrInvalidRequest", err)
	}
	if stats := r.Stats(); stats.Frames != 1 || stats.Bytes != 100 {
		t.Fatalf("stats after rejected append = %+v, want one frame and 100 bytes", stats)
	}
}

func TestAppendWithoutActiveSegment(t *testing.T) {
	r := newSegmentRoller()
	if err := r.AppendFrame(0, true, 10); !errors.Is(err, impl.ErrNoActiveSegment) {
		t.Fatalf("append without segment error = %v, want ErrNoActiveSegment", err)
	}
	mustStartSegment(t, r, 10)
	mustAppendFrame(t, r, 11, true, 10)
}

func TestBeginSealRequiresSealingBoundary(t *testing.T) {
	r := newSegmentRoller()
	if _, err := r.BeginSeal(0); !errors.Is(err, impl.ErrNoActiveSegment) {
		t.Fatalf("seal without segment error = %v, want ErrNoActiveSegment", err)
	}
	mustStartSegment(t, r, 10)
	mustAppendFrame(t, r, 11, true, 10)
	if _, err := r.BeginSeal(12); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("ahead boundary error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.BeginSeal(9); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("behind boundary error = %v, want ErrInvalidRequest", err)
	}
	if active, ok := r.ActiveSegment(); !ok || active.State != impl.SegmentOpen {
		t.Fatalf("active segment = %+v/%v, want still open", active, ok)
	}
	mustAppendFrame(t, r, 12, true, 10)
}

func TestBeginSealMovesToSealing(t *testing.T) {
	r := newSegmentRoller()
	mustStartSegment(t, r, 10)
	mustAppendFrame(t, r, 11, true, 10)
	seg, err := r.BeginSeal(11)
	if err != nil {
		t.Fatalf("BeginSeal failed: %v", err)
	}
	if seg.State != impl.SegmentSealing || seg.EndFrame != 11 {
		t.Fatalf("segment = %+v, want sealing through 11", seg)
	}
	active, ok := r.ActiveSegment()
	if !ok || active.State != impl.SegmentSealing {
		t.Fatalf("ActiveSegment = %+v/%v, want sealing", active, ok)
	}
}

func TestAppendDuringSealingRejected(t *testing.T) {
	r := newSegmentRoller()
	mustStartSegment(t, r, 10)
	mustAppendFrame(t, r, 11, true, 10)
	if _, err := r.BeginSeal(11); err != nil {
		t.Fatalf("BeginSeal failed: %v", err)
	}
	if err := r.AppendFrame(12, true, 10); !errors.Is(err, impl.ErrNotOpen) {
		t.Fatalf("append during sealing error = %v, want ErrNotOpen", err)
	}
}

func TestCommitSealRequiresSealing(t *testing.T) {
	r := newSegmentRoller()
	mustStartSegment(t, r, 10)
	mustAppendFrame(t, r, 11, true, 10)
	if _, err := r.CommitSeal(); !errors.Is(err, impl.ErrNotSealing) {
		t.Fatalf("commit while open error = %v, want ErrNotSealing", err)
	}
	if _, err := r.BeginSeal(11); err != nil {
		t.Fatalf("BeginSeal failed: %v", err)
	}
	seg, err := r.CommitSeal()
	if err != nil {
		t.Fatalf("CommitSeal failed: %v", err)
	}
	if seg.State != impl.SegmentSealed {
		t.Fatalf("segment state = %v, want sealed", seg.State)
	}
	if _, ok := r.ActiveSegment(); ok {
		t.Fatal("ActiveSegment returned a sealed segment")
	}
	if stats := r.Stats(); stats.Sealed != 1 || stats.Open != 0 {
		t.Fatalf("stats = %+v, want one sealed segment", stats)
	}
}

func TestStartAfterSealRejectsOverlap(t *testing.T) {
	r := newSegmentRoller()
	mustStartSegment(t, r, 5)
	mustAppendFrame(t, r, 6, true, 10)
	if _, err := r.BeginSeal(6); err != nil {
		t.Fatalf("BeginSeal failed: %v", err)
	}
	if _, err := r.CommitSeal(); err != nil {
		t.Fatalf("CommitSeal failed: %v", err)
	}
	if _, err := r.StartSegment(6, true); !errors.Is(err, impl.ErrSegmentOverlap) {
		t.Fatalf("overlapping start error = %v, want ErrSegmentOverlap", err)
	}
	seg := mustStartSegment(t, r, 7)
	if seg.ID != 2 || seg.StartFrame != 7 {
		t.Fatalf("segment = %+v, want id 2 starting at 7", seg)
	}
}

func TestSegmentByIDAndStats(t *testing.T) {
	r := newSegmentRoller()
	mustStartSegment(t, r, 10)
	mustAppendFrame(t, r, 11, true, 150)
	mustAppendFrame(t, r, 12, true, 50)
	if _, err := r.BeginSeal(12); err != nil {
		t.Fatalf("BeginSeal failed: %v", err)
	}
	if _, err := r.CommitSeal(); err != nil {
		t.Fatalf("CommitSeal failed: %v", err)
	}
	stats := r.Stats()
	if stats.Segments != 1 || stats.Sealed != 1 || stats.Open != 0 || stats.Frames != 2 || stats.Bytes != 200 {
		t.Fatalf("stats = %+v, want one sealed segment with two frames and 200 bytes", stats)
	}
	seg, ok := r.SegmentByID(1)
	if !ok || seg.EndFrame != 12 || seg.Frames != 2 || seg.Bytes != 200 {
		t.Fatalf("SegmentByID(1) = %+v/%v, want sealed through 12", seg, ok)
	}
	if _, ok := r.SegmentByID(99); ok {
		t.Fatal("SegmentByID returned an unknown segment")
	}
}

func TestSnapshotRestorePreservesSegmentsAndCursor(t *testing.T) {
	r := newSegmentRoller()
	mustStartSegment(t, r, 10)
	mustAppendFrame(t, r, 11, true, 10)
	if _, err := r.BeginSeal(11); err != nil {
		t.Fatalf("first BeginSeal failed: %v", err)
	}
	if _, err := r.CommitSeal(); err != nil {
		t.Fatalf("first CommitSeal failed: %v", err)
	}
	mustStartSegment(t, r, 20)
	mustAppendFrame(t, r, 21, true, 30)
	mustAppendFrame(t, r, 22, false, 40)
	data, err := r.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newSegmentRoller()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got := len(restored.Segments()); got != 2 {
		t.Fatalf("restored segments = %d, want 2", got)
	}
	active, ok := restored.ActiveSegment()
	if !ok || active.ID != 2 || active.State != impl.SegmentOpen || active.LastFrame != 22 {
		t.Fatalf("restored active segment = %+v/%v, want open segment 2 through 22", active, ok)
	}
	if restored.Stats() != r.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), r.Stats())
	}
	mustAppendFrame(t, restored, 23, true, 10)
	// Stats accumulate every segment record: the sealed segment contributes
	// one frame/10 bytes and the open segment now holds three frames/80 bytes.
	if stats := restored.Stats(); stats.Frames != 4 || stats.Bytes != 90 {
		t.Fatalf("stats after restored append = %+v, want four frames and 90 bytes", stats)
	}
}

func TestRestoreRejectsMalformed(t *testing.T) {
	r := newSegmentRoller()
	mustStartSegment(t, r, 10)
	mustAppendFrame(t, r, 11, true, 10)
	if err := r.Restore([]byte("not-a-segment-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed Restore error = %v, want ErrBadSnapshot", err)
	}
	if err := r.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil Restore error = %v, want ErrBadSnapshot", err)
	}
	if got := len(r.Segments()); got != 1 {
		t.Fatalf("segments after rejected Restore = %d, want 1", got)
	}
	if active, ok := r.ActiveSegment(); !ok || active.StartFrame != 10 {
		t.Fatalf("active segment after rejected Restore = %+v/%v", active, ok)
	}
}

func TestRecoverCommitsSealingSegment(t *testing.T) {
	r := newSegmentRoller()
	mustStartSegment(t, r, 10)
	mustAppendFrame(t, r, 11, true, 10)
	if _, err := r.BeginSeal(11); err != nil {
		t.Fatalf("BeginSeal failed: %v", err)
	}
	report, err := r.Recover()
	if err != nil {
		t.Fatalf("Recover failed: %v", err)
	}
	if report.Sealed != 1 {
		t.Fatalf("recovery report = %+v, want one sealed segment", report)
	}
	if _, ok := r.ActiveSegment(); ok {
		t.Fatal("ActiveSegment returned a recovered segment")
	}
	if stats := r.Stats(); stats.Sealed != 1 || stats.Open != 0 {
		t.Fatalf("stats after Recover = %+v, want one sealed segment", stats)
	}
	second, err := r.Recover()
	if err != nil || second.Sealed != 0 {
		t.Fatalf("second Recover = %+v/%v, want a no-op", second, err)
	}
}

func TestConcurrentAppendSameFrame(t *testing.T) {
	r := newSegmentRoller()
	mustStartSegment(t, r, 10)
	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := r.AppendFrame(11, true, 10); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	success := workers
	for err := range errs {
		if !errors.Is(err, impl.ErrInvalidRequest) {
			t.Fatalf("concurrent append error = %v, want ErrInvalidRequest", err)
		}
		success--
	}
	if success != 1 {
		t.Fatalf("successful appends = %d, want 1", success)
	}
	active, ok := r.ActiveSegment()
	if !ok || active.Frames != 1 || active.LastFrame != 11 {
		t.Fatalf("active segment = %+v/%v, want one frame through 11", active, ok)
	}
	if stats := r.Stats(); stats.Frames != 1 {
		t.Fatalf("frame count = %d, want 1", stats.Frames)
	}
}

func TestConfigReturnsLimits(t *testing.T) {
	cfg := impl.RecordingConfig{MaxSealedSegments: 3}
	r := impl.NewRecordingSegmentRoller(cfg)
	if r.Config() != cfg {
		t.Fatalf("Config = %+v, want %+v", r.Config(), cfg)
	}
	seg := mustStartSegment(t, r, 0)
	if seg.StartFrame != 0 {
		t.Fatalf("start frame = %d, want 0", seg.StartFrame)
	}
	if stats := r.Stats(); stats.Segments != 1 {
		t.Fatalf("segments = %d, want 1", stats.Segments)
	}
}
