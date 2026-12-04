package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch60-go-game-av-02"
)

func newAvDriftEstimator(window int) *impl.AvDriftEstimator {
	return impl.NewAvDriftEstimator(impl.AvDriftConfig{
		WindowSamples:       window,
		ThresholdMicros:     500,
		MaxCorrectionMicros: 800,
		MaxGapMicros:        5000,
	})
}

func TestObserveBeforeWindowFullIsNotReady(t *testing.T) {
	est := newAvDriftEstimator(3)
	if err := est.Observe(1000, 1200); err != nil {
		t.Fatalf("Observe failed: %v", err)
	}
	if got := est.Pending(); got != 1 {
		t.Fatalf("Pending = %d, want 1", got)
	}
	if _, err := est.Flush(); !errors.Is(err, impl.ErrWindowNotReady) {
		t.Fatalf("Flush error = %v, want ErrWindowNotReady", err)
	}
	if got := est.Pending(); got != 1 {
		t.Fatalf("Pending after rejected Flush = %d, want 1", got)
	}
	if stats := est.Stats(); stats.Windows != 0 || stats.Samples != 1 {
		t.Fatalf("stats = %+v, want one sample and no window", stats)
	}
}

func TestObserveRejectsNegativeTimestamps(t *testing.T) {
	est := newAvDriftEstimator(3)
	if err := est.Observe(-1, 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative media error = %v, want ErrInvalidRequest", err)
	}
	if err := est.Observe(0, -1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative reference error = %v, want ErrInvalidRequest", err)
	}
	if got := est.Pending(); got != 0 {
		t.Fatalf("Pending after rejected observations = %d, want 0", got)
	}
	if stats := est.Stats(); stats.Samples != 0 {
		t.Fatalf("stats after rejected observations = %+v, want zero samples", stats)
	}
}

func TestFlushWithinThresholdStaysSynced(t *testing.T) {
	est := newAvDriftEstimator(3)
	pairs := [][2]int64{{1000, 1200}, {2000, 2200}, {3000, 3200}}
	for _, pair := range pairs {
		if err := est.Observe(pair[0], pair[1]); err != nil {
			t.Fatalf("Observe(%d, %d) failed: %v", pair[0], pair[1], err)
		}
	}
	report, err := est.Flush()
	if err != nil {
		t.Fatalf("Flush failed: %v", err)
	}
	if report.Samples != 3 || report.MeanDriftMicros != 200 || report.CorrectionMicros != 0 {
		t.Fatalf("report = %+v, want three samples, mean 200 and no correction", report)
	}
	if report.State != impl.DriftSynced || est.State() != impl.DriftSynced {
		t.Fatalf("state = %v/%v, want synced", report.State, est.State())
	}
	if got := est.Pending(); got != 0 {
		t.Fatalf("Pending after Flush = %d, want 0", got)
	}
	if got := est.TotalCorrectionMicros(); got != 0 {
		t.Fatalf("TotalCorrectionMicros = %d, want 0", got)
	}
	stats := est.Stats()
	if stats.Windows != 1 || stats.Corrections != 0 || stats.OverThreshold != 0 {
		t.Fatalf("stats = %+v, want one window without correction", stats)
	}
}

func TestFlushAppliesPositiveCorrection(t *testing.T) {
	est := newAvDriftEstimator(2)
	if err := est.Observe(1000, 3000); err != nil {
		t.Fatalf("first Observe failed: %v", err)
	}
	if err := est.Observe(5000, 7000); err != nil {
		t.Fatalf("second Observe failed: %v", err)
	}
	report, err := est.Flush()
	if err != nil {
		t.Fatalf("Flush failed: %v", err)
	}
	if report.MeanDriftMicros != 2000 || report.CorrectionMicros != 800 {
		t.Fatalf("report = %+v, want mean 2000 and correction 800", report)
	}
	if report.State != impl.DriftCorrected || est.State() != impl.DriftCorrected {
		t.Fatalf("state = %v/%v, want corrected", report.State, est.State())
	}
	if got := est.TotalCorrectionMicros(); got != 800 {
		t.Fatalf("TotalCorrectionMicros = %d, want 800", got)
	}
	stats := est.Stats()
	if stats.OverThreshold != 1 || stats.Corrections != 1 || stats.Windows != 1 {
		t.Fatalf("stats = %+v, want one over-threshold correction", stats)
	}
}

func TestFlushAppliesNegativeCorrection(t *testing.T) {
	est := newAvDriftEstimator(2)
	if err := est.Observe(3000, 1000); err != nil {
		t.Fatalf("first Observe failed: %v", err)
	}
	if err := est.Observe(7000, 5000); err != nil {
		t.Fatalf("second Observe failed: %v", err)
	}
	report, err := est.Flush()
	if err != nil {
		t.Fatalf("Flush failed: %v", err)
	}
	if report.MeanDriftMicros != -2000 || report.CorrectionMicros != -800 {
		t.Fatalf("report = %+v, want mean -2000 and correction -800", report)
	}
	if got := est.TotalCorrectionMicros(); got != -800 {
		t.Fatalf("TotalCorrectionMicros = %d, want -800", got)
	}
	if report.State != impl.DriftCorrected {
		t.Fatalf("report state = %v, want corrected", report.State)
	}
}

func TestFlushUncappedWhenLimitNonPositive(t *testing.T) {
	est := impl.NewAvDriftEstimator(impl.AvDriftConfig{
		WindowSamples:       2,
		ThresholdMicros:     500,
		MaxCorrectionMicros: 0,
		MaxGapMicros:        5000,
	})
	if err := est.Observe(1000, 2200); err != nil {
		t.Fatalf("first Observe failed: %v", err)
	}
	if err := est.Observe(3000, 4200); err != nil {
		t.Fatalf("second Observe failed: %v", err)
	}
	report, err := est.Flush()
	if err != nil {
		t.Fatalf("Flush failed: %v", err)
	}
	if report.CorrectionMicros != 1200 {
		t.Fatalf("correction = %d, want the uncapped mean 1200", report.CorrectionMicros)
	}
	if got := est.TotalCorrectionMicros(); got != 1200 {
		t.Fatalf("TotalCorrectionMicros = %d, want 1200", got)
	}
}

func TestFlushConsumesWindow(t *testing.T) {
	est := newAvDriftEstimator(3)
	for i := int64(0); i < 3; i++ {
		if err := est.Observe(i*1000, i*1000+100); err != nil {
			t.Fatalf("Observe %d failed: %v", i, err)
		}
	}
	if _, err := est.Flush(); err != nil {
		t.Fatalf("first Flush failed: %v", err)
	}
	if _, err := est.Flush(); !errors.Is(err, impl.ErrWindowNotReady) {
		t.Fatalf("second Flush error = %v, want ErrWindowNotReady", err)
	}
	if err := est.Observe(10000, 10100); err != nil {
		t.Fatalf("Observe after Flush failed: %v", err)
	}
	if err := est.Observe(11000, 11100); err != nil {
		t.Fatalf("second Observe after Flush failed: %v", err)
	}
	if _, err := est.Flush(); !errors.Is(err, impl.ErrWindowNotReady) {
		t.Fatalf("short window Flush error = %v, want ErrWindowNotReady", err)
	}
	if err := est.Observe(12000, 12100); err != nil {
		t.Fatalf("third Observe after Flush failed: %v", err)
	}
	if _, err := est.Flush(); err != nil {
		t.Fatalf("second full Flush failed: %v", err)
	}
	if stats := est.Stats(); stats.Windows != 2 || stats.Samples != 6 {
		t.Fatalf("stats = %+v, want two windows and six samples", stats)
	}
}

func TestResetClearsPendingWindow(t *testing.T) {
	est := newAvDriftEstimator(3)
	if err := est.Observe(1000, 1200); err != nil {
		t.Fatalf("first Observe failed: %v", err)
	}
	if err := est.Observe(2000, 2200); err != nil {
		t.Fatalf("second Observe failed: %v", err)
	}
	if err := est.Reset(); err != nil {
		t.Fatalf("Reset failed: %v", err)
	}
	if got := est.Pending(); got != 0 {
		t.Fatalf("Pending after Reset = %d, want 0", got)
	}
	if est.State() != impl.DriftSynced {
		t.Fatalf("state after Reset = %v, want synced", est.State())
	}
	if _, err := est.Flush(); !errors.Is(err, impl.ErrWindowNotReady) {
		t.Fatalf("Flush after Reset error = %v, want ErrWindowNotReady", err)
	}
	if stats := est.Stats(); stats.Resets != 1 {
		t.Fatalf("reset count = %d, want 1", stats.Resets)
	}
}

func TestStatsCounters(t *testing.T) {
	est := newAvDriftEstimator(3)
	for i := int64(0); i < 3; i++ {
		if err := est.Observe(i*1000, i*1000+400); err != nil {
			t.Fatalf("within-threshold Observe failed: %v", err)
		}
	}
	if _, err := est.Flush(); err != nil {
		t.Fatalf("within-threshold Flush failed: %v", err)
	}
	for i := int64(10); i < 13; i++ {
		if err := est.Observe(i*1000, i*1000+1600); err != nil {
			t.Fatalf("over-threshold Observe failed: %v", err)
		}
	}
	if _, err := est.Flush(); err != nil {
		t.Fatalf("over-threshold Flush failed: %v", err)
	}
	stats := est.Stats()
	if stats.Samples != 6 || stats.Windows != 2 || stats.Corrections != 1 || stats.OverThreshold != 1 {
		t.Fatalf("stats = %+v, want six samples, two windows, one correction", stats)
	}
}

func TestTotalCorrectionAccumulates(t *testing.T) {
	est := newAvDriftEstimator(2)
	for window := int64(0); window < 2; window++ {
		base := window * 10000
		if err := est.Observe(base+1000, base+2000); err != nil {
			t.Fatalf("first Observe in window %d failed: %v", window, err)
		}
		if err := est.Observe(base+3000, base+4000); err != nil {
			t.Fatalf("second Observe in window %d failed: %v", window, err)
		}
		if _, err := est.Flush(); err != nil {
			t.Fatalf("Flush in window %d failed: %v", window, err)
		}
	}
	if got := est.TotalCorrectionMicros(); got != 1600 {
		t.Fatalf("TotalCorrectionMicros = %d, want 1600", got)
	}
	if stats := est.Stats(); stats.Corrections != 2 {
		t.Fatalf("correction count = %d, want 2", stats.Corrections)
	}
}

func TestSnapshotRestoreMidWindow(t *testing.T) {
	est := newAvDriftEstimator(3)
	if err := est.Observe(1000, 1200); err != nil {
		t.Fatalf("first Observe failed: %v", err)
	}
	if err := est.Observe(2000, 2200); err != nil {
		t.Fatalf("second Observe failed: %v", err)
	}
	data, err := est.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned an empty payload")
	}
	restored := newAvDriftEstimator(3)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got := restored.Pending(); got != 2 {
		t.Fatalf("Pending after Restore = %d, want 2", got)
	}
	if err := restored.Observe(3000, 3200); err != nil {
		t.Fatalf("Observe after Restore failed: %v", err)
	}
	report, err := restored.Flush()
	if err != nil {
		t.Fatalf("Flush after Restore failed: %v", err)
	}
	if report.Samples != 3 || report.MeanDriftMicros != 200 || report.State != impl.DriftSynced {
		t.Fatalf("report after Restore = %+v, want three samples and mean 200", report)
	}
	if stats := restored.Stats(); stats.Samples != 3 || stats.Windows != 1 {
		t.Fatalf("stats after Restore = %+v, want three samples and one window", stats)
	}
}

func TestRestoreRejectsMalformed(t *testing.T) {
	est := newAvDriftEstimator(3)
	if err := est.Observe(1000, 1200); err != nil {
		t.Fatalf("Observe failed: %v", err)
	}
	if err := est.Restore([]byte("not-a-drift-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed Restore error = %v, want ErrBadSnapshot", err)
	}
	if err := est.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil Restore error = %v, want ErrBadSnapshot", err)
	}
	if got := est.Pending(); got != 1 {
		t.Fatalf("Pending after rejected Restore = %d, want 1", got)
	}
	if stats := est.Stats(); stats.Samples != 1 {
		t.Fatalf("stats after rejected Restore = %+v, want one sample", stats)
	}
}

func TestConfigReturnsLimits(t *testing.T) {
	cfg := impl.AvDriftConfig{
		WindowSamples:       2,
		ThresholdMicros:     400,
		MaxCorrectionMicros: 900,
		MaxGapMicros:        7000,
	}
	est := impl.NewAvDriftEstimator(cfg)
	if est.Config() != cfg {
		t.Fatalf("Config = %+v, want %+v", est.Config(), cfg)
	}
	if err := est.Observe(100, 100); err != nil {
		t.Fatalf("Observe failed: %v", err)
	}
	if got := est.Pending(); got != 1 {
		t.Fatalf("Pending = %d, want 1", got)
	}
	if _, err := est.Flush(); !errors.Is(err, impl.ErrWindowNotReady) {
		t.Fatalf("Flush error = %v, want ErrWindowNotReady", err)
	}
}

func TestConcurrentObserveKeepsWindowCount(t *testing.T) {
	est := newAvDriftEstimator(8)
	const workers = 30
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			if err := est.Observe(int64(index)*1000, int64(index)*1000+100); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent Observe error = %v, want nil", err)
	}
	if got := est.Pending(); got != workers {
		t.Fatalf("Pending = %d, want %d", got, workers)
	}
	if stats := est.Stats(); stats.Samples != workers {
		t.Fatalf("sample count = %d, want %d", stats.Samples, workers)
	}
}

func TestGapValidation(t *testing.T) {
	est := newAvDriftEstimator(3)
	if err := est.NoteGap(0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero gap error = %v, want ErrInvalidRequest", err)
	}
	if err := est.NoteGap(-5); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative gap error = %v, want ErrInvalidRequest", err)
	}
	if err := est.Observe(1000, 1100); err != nil {
		t.Fatalf("Observe failed: %v", err)
	}
	if err := est.NoteGap(1000); err != nil {
		t.Fatalf("NoteGap failed: %v", err)
	}
	if err := est.NoteGap(9000); err != nil {
		t.Fatalf("large NoteGap failed: %v", err)
	}
	if stats := est.Stats(); stats.Discontinuities != 2 {
		t.Fatalf("discontinuity count = %d, want 2", stats.Discontinuities)
	}
}
