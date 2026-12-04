package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	impl "gsb/batch60-go-game-av-05"
)

func newFrameReorderGuard(window int) *impl.FrameReorderGuard {
	return impl.NewFrameReorderGuard(impl.ReorderConfig{Window: window})
}

func mustReceive(t *testing.T, g *impl.FrameReorderGuard, seq int64, payload string) {
	t.Helper()
	if _, err := g.Receive(seq, payload); err != nil {
		t.Fatalf("Receive(%d, %q) failed: %v", seq, payload, err)
	}
}

func TestReceiveValidatesInput(t *testing.T) {
	g := newFrameReorderGuard(8)
	if _, err := g.Receive(-1, "frame"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative sequence error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.Receive(0, ""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank payload error = %v, want ErrInvalidRequest", err)
	}
	if got := g.Pending(); got != 0 {
		t.Fatalf("Pending after rejected receives = %d, want 0", got)
	}
	if stats := g.Stats(); stats.Received != 0 {
		t.Fatalf("received count = %d, want 0", stats.Received)
	}
}

func TestReceiveBuffersAndReportsPending(t *testing.T) {
	g := newFrameReorderGuard(8)
	mustReceive(t, g, 2, "p2")
	mustReceive(t, g, 0, "p0")
	result, err := g.Receive(1, "p1")
	if err != nil {
		t.Fatalf("Receive(1) failed: %v", err)
	}
	if result.Seq != 1 || result.Buffered != 3 || result.Pending != 3 {
		t.Fatalf("result = %+v, want three buffered frames", result)
	}
	if got := g.Pending(); got != 3 {
		t.Fatalf("Pending = %d, want 3", got)
	}
	seqs := g.BufferedSeqs()
	if len(seqs) != 3 || seqs[0] != 0 || seqs[1] != 1 || seqs[2] != 2 {
		t.Fatalf("BufferedSeqs = %v, want [0 1 2]", seqs)
	}
}

func TestNextDeliversInOrder(t *testing.T) {
	g := newFrameReorderGuard(8)
	mustReceive(t, g, 0, "p0")
	mustReceive(t, g, 1, "p1")
	mustReceive(t, g, 2, "p2")
	for i := int64(0); i < 3; i++ {
		frame, ok := g.Next()
		if !ok {
			t.Fatalf("Next %d returned no frame", i)
		}
		if frame.Seq != i || frame.Payload != fmt.Sprintf("p%d", i) {
			t.Fatalf("frame = %+v, want seq %d payload p%d", frame, i, i)
		}
	}
	if _, ok := g.Next(); ok {
		t.Fatal("Next returned a frame after the buffer drained")
	}
	if got := g.Expected(); got != 3 {
		t.Fatalf("Expected = %d, want 3", got)
	}
	if stats := g.Stats(); stats.Delivered != 3 || stats.Received != 3 {
		t.Fatalf("stats = %+v, want three received and three delivered", stats)
	}
}

func TestNextOnEmptyReturnsFalse(t *testing.T) {
	g := newFrameReorderGuard(8)
	if frame, ok := g.Next(); ok {
		t.Fatalf("Next returned %+v on an empty guard", frame)
	}
	if got := g.Expected(); got != 0 {
		t.Fatalf("Expected = %d, want 0", got)
	}
	if got := g.Pending(); got != 0 {
		t.Fatalf("Pending = %d, want 0", got)
	}
	if err := g.Reset(); err != nil {
		t.Fatalf("Reset on an empty guard failed: %v", err)
	}
	if got := g.Expected(); got != 0 {
		t.Fatalf("Expected after Reset = %d, want 0", got)
	}
}

func TestReceiveStaleSeqRejected(t *testing.T) {
	g := newFrameReorderGuard(8)
	mustReceive(t, g, 0, "p0")
	mustReceive(t, g, 1, "p1")
	if frame, ok := g.Next(); !ok || frame.Seq != 0 {
		t.Fatalf("Next = %+v/%v, want seq 0", frame, ok)
	}
	if _, err := g.Receive(0, "again"); !errors.Is(err, impl.ErrFrameStale) {
		t.Fatalf("stale receive error = %v, want ErrFrameStale", err)
	}
	if got := g.Pending(); got != 1 {
		t.Fatalf("Pending = %d, want 1", got)
	}
	if stats := g.Stats(); stats.Stale != 1 {
		t.Fatalf("stale count = %d, want 1", stats.Stale)
	}
}

func TestWindowBudgetRejectsBeyondLimit(t *testing.T) {
	g := newFrameReorderGuard(2)
	mustReceive(t, g, 0, "p0")
	mustReceive(t, g, 2, "p2")
	if got := g.Pending(); got != 2 {
		t.Fatalf("Pending = %d, want 2", got)
	}
	if _, err := g.Receive(3, "p3"); !errors.Is(err, impl.ErrWindowFull) {
		t.Fatalf("over-window receive error = %v, want ErrWindowFull", err)
	}
	frame, ok := g.Next()
	if !ok || frame.Seq != 0 {
		t.Fatalf("Next = %+v/%v, want seq 0", frame, ok)
	}
	if got := g.Pending(); got != 1 {
		t.Fatalf("Pending after delivery = %d, want 1", got)
	}
	mustReceive(t, g, 1, "p1")
	if frame, ok := g.Next(); !ok || frame.Seq != 1 {
		t.Fatalf("Next = %+v/%v, want seq 1", frame, ok)
	}
	if frame, ok := g.Next(); !ok || frame.Seq != 2 {
		t.Fatalf("Next = %+v/%v, want seq 2", frame, ok)
	}
}

func TestSkipToAdvancesAndDrops(t *testing.T) {
	g := newFrameReorderGuard(8)
	mustReceive(t, g, 0, "p0")
	mustReceive(t, g, 2, "p2")
	mustReceive(t, g, 3, "p3")
	report, err := g.SkipTo(2)
	if err != nil {
		t.Fatalf("SkipTo failed: %v", err)
	}
	if report.From != 0 || report.To != 2 || report.Dropped != 1 || report.Skipped != 1 {
		t.Fatalf("report = %+v, want one dropped and one skipped before 2", report)
	}
	if got := g.Expected(); got != 2 {
		t.Fatalf("Expected = %d, want 2", got)
	}
	seqs := g.BufferedSeqs()
	if len(seqs) != 2 || seqs[0] != 2 || seqs[1] != 3 {
		t.Fatalf("BufferedSeqs = %v, want [2 3]", seqs)
	}
	for _, want := range []int64{2, 3} {
		frame, ok := g.Next()
		if !ok || frame.Seq != want {
			t.Fatalf("Next = %+v/%v, want seq %d", frame, ok, want)
		}
	}
	stats := g.Stats()
	if stats.Dropped != 1 || stats.Skipped != 1 {
		t.Fatalf("stats = %+v, want one dropped and one skipped", stats)
	}
}

func TestSkipToEqualIsNoop(t *testing.T) {
	g := newFrameReorderGuard(8)
	mustReceive(t, g, 0, "p0")
	report, err := g.SkipTo(0)
	if err != nil {
		t.Fatalf("SkipTo failed: %v", err)
	}
	if report != (impl.SkipReport{}) {
		t.Fatalf("report = %+v, want zero report", report)
	}
	if got := g.Pending(); got != 1 {
		t.Fatalf("Pending = %d, want 1", got)
	}
	if frame, ok := g.Next(); !ok || frame.Seq != 0 {
		t.Fatalf("Next = %+v/%v, want seq 0", frame, ok)
	}
}

func TestSkipToBackwardsRejected(t *testing.T) {
	g := newFrameReorderGuard(8)
	if _, err := g.SkipTo(-1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative target error = %v, want ErrInvalidRequest", err)
	}
	mustReceive(t, g, 0, "p0")
	if frame, ok := g.Next(); !ok || frame.Seq != 0 {
		t.Fatalf("Next = %+v/%v, want seq 0", frame, ok)
	}
	if _, err := g.SkipTo(0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("backwards target error = %v, want ErrInvalidRequest", err)
	}
}

func TestResetClearsState(t *testing.T) {
	g := newFrameReorderGuard(8)
	mustReceive(t, g, 0, "p0")
	mustReceive(t, g, 1, "p1")
	if frame, ok := g.Next(); !ok || frame.Seq != 0 {
		t.Fatalf("Next = %+v/%v, want seq 0", frame, ok)
	}
	if err := g.Reset(); err != nil {
		t.Fatalf("Reset failed: %v", err)
	}
	if got := g.Expected(); got != 0 {
		t.Fatalf("Expected after Reset = %d, want 0", got)
	}
	if got := g.Pending(); got != 0 {
		t.Fatalf("Pending after Reset = %d, want 0", got)
	}
	if got := len(g.BufferedSeqs()); got != 0 {
		t.Fatalf("BufferedSeqs after Reset = %d, want 0", got)
	}
	if stats := g.Stats(); stats != (impl.ReorderStats{}) {
		t.Fatalf("stats after Reset = %+v, want zero", stats)
	}
}

func TestStatsCounts(t *testing.T) {
	g := newFrameReorderGuard(8)
	for i := int64(0); i < 4; i++ {
		mustReceive(t, g, i, fmt.Sprintf("p%d", i))
	}
	for i := 0; i < 2; i++ {
		if frame, ok := g.Next(); !ok || frame.Seq != int64(i) {
			t.Fatalf("Next = %+v/%v, want seq %d", frame, ok, i)
		}
	}
	stats := g.Stats()
	if stats.Received != 4 || stats.Buffered != 4 || stats.Delivered != 2 {
		t.Fatalf("stats = %+v, want four received, four buffered and two delivered", stats)
	}
	if got := g.Pending(); got != 2 {
		t.Fatalf("Pending = %d, want 2", got)
	}
	if got := g.Expected(); got != 2 {
		t.Fatalf("Expected = %d, want 2", got)
	}
}

func TestSnapshotRestorePreservesBuffer(t *testing.T) {
	g := newFrameReorderGuard(8)
	mustReceive(t, g, 0, "p0")
	mustReceive(t, g, 2, "p2")
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newFrameReorderGuard(8)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got := restored.Expected(); got != 0 {
		t.Fatalf("Expected after Restore = %d, want 0", got)
	}
	if got := restored.Pending(); got != 2 {
		t.Fatalf("Pending after Restore = %d, want 2", got)
	}
	seqs := restored.BufferedSeqs()
	if len(seqs) != 2 || seqs[0] != 0 || seqs[1] != 2 {
		t.Fatalf("BufferedSeqs after Restore = %v, want [0 2]", seqs)
	}
	mustReceive(t, restored, 1, "p1")
	for _, want := range []int64{0, 1, 2} {
		frame, ok := restored.Next()
		if !ok || frame.Seq != want {
			t.Fatalf("Next = %+v/%v, want seq %d", frame, ok, want)
		}
	}
	if stats := restored.Stats(); stats.Delivered != 3 {
		t.Fatalf("delivered count = %d, want 3", stats.Delivered)
	}
}

func TestRestoreRejectsMalformed(t *testing.T) {
	g := newFrameReorderGuard(8)
	mustReceive(t, g, 0, "p0")
	if err := g.Restore([]byte("not-a-reorder-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed Restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil Restore error = %v, want ErrBadSnapshot", err)
	}
	if got := g.Pending(); got != 1 {
		t.Fatalf("Pending after rejected Restore = %d, want 1", got)
	}
	if got := g.Expected(); got != 0 {
		t.Fatalf("Expected after rejected Restore = %d, want 0", got)
	}
}

func TestConcurrentReceiveDistinctSeqs(t *testing.T) {
	g := newFrameReorderGuard(32)
	const workers = 20
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			if _, err := g.Receive(int64(index), fmt.Sprintf("p%d", index)); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent Receive error = %v, want nil", err)
	}
	if got := g.Pending(); got != workers {
		t.Fatalf("Pending = %d, want %d", got, workers)
	}
	if got := len(g.BufferedSeqs()); got != workers {
		t.Fatalf("buffered sequences = %d, want %d", got, workers)
	}
	if stats := g.Stats(); stats.Received != workers {
		t.Fatalf("received count = %d, want %d", stats.Received, workers)
	}
}

func TestConfigReturnsWindow(t *testing.T) {
	cfg := impl.ReorderConfig{Window: 4}
	g := impl.NewFrameReorderGuard(cfg)
	if g.Config() != cfg {
		t.Fatalf("Config = %+v, want %+v", g.Config(), cfg)
	}
	mustReceive(t, g, 0, "p0")
	if got := g.Pending(); got != 1 {
		t.Fatalf("Pending = %d, want 1", got)
	}
}
