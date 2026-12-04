package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch60-go-game-dev-12"
)

func newScheduler(maxUnitsPerFrame, maxWaves int) *impl.SpawnWaveScheduler {
	return impl.NewSpawnWaveScheduler(impl.SchedulerConfig{
		MaxUnitsPerFrame: maxUnitsPerFrame,
		MaxWaves:         maxWaves,
	})
}

func mustAddWave(t *testing.T, s *impl.SpawnWaveScheduler, waveID string, frame int64, units int) {
	t.Helper()
	if err := s.AddWave(impl.WaveSpec{WaveID: waveID, Frame: frame, UnitCount: units}); err != nil {
		t.Fatalf("AddWave(%q, %d, %d) failed: %v", waveID, frame, units, err)
	}
}

func mustTick(t *testing.T, s *impl.SpawnWaveScheduler, frame int64) impl.TickReport {
	t.Helper()
	report, err := s.Tick(frame)
	if err != nil {
		t.Fatalf("Tick(%d) failed: %v", frame, err)
	}
	return report
}

func TestAddWaveValidates(t *testing.T) {
	s := newScheduler(4, 8)
	if err := s.AddWave(impl.WaveSpec{}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank wave error = %v, want ErrInvalidRequest", err)
	}
	if err := s.AddWave(impl.WaveSpec{WaveID: "w1", Frame: -1, UnitCount: 2}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative frame error = %v, want ErrInvalidRequest", err)
	}
	if err := s.AddWave(impl.WaveSpec{WaveID: "w1", Frame: 1, UnitCount: 0}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero units error = %v, want ErrInvalidRequest", err)
	}
	mustAddWave(t, s, "w1", 1, 2)
	if err := s.AddWave(impl.WaveSpec{WaveID: "w1", Frame: 2, UnitCount: 2}); !errors.Is(err, impl.ErrWaveExists) {
		t.Fatalf("duplicate wave error = %v, want ErrWaveExists", err)
	}
}

func TestAddWaveLimit(t *testing.T) {
	s := newScheduler(4, 1)
	mustAddWave(t, s, "w1", 1, 2)
	if err := s.AddWave(impl.WaveSpec{WaveID: "w2", Frame: 1, UnitCount: 2}); !errors.Is(err, impl.ErrLimitExceeded) {
		t.Fatalf("second wave error = %v, want ErrLimitExceeded", err)
	}
}

func TestAddWavePastFrameRejected(t *testing.T) {
	s := newScheduler(4, 8)
	mustAddWave(t, s, "w1", 2, 2)
	mustTick(t, s, 2)
	if err := s.AddWave(impl.WaveSpec{WaveID: "w2", Frame: 2, UnitCount: 2}); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("wave on processed frame error = %v, want ErrFrameOrder", err)
	}
	mustAddWave(t, s, "w3", 3, 2)
}

func TestTickFrameOrder(t *testing.T) {
	s := newScheduler(4, 8)
	first := mustTick(t, s, 0)
	if first.Frame != 0 || first.AdvancedWave != "" {
		t.Fatalf("first tick = %+v, want frame 0 without a wave", first)
	}
	if _, err := s.Tick(0); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("repeated frame error = %v, want ErrFrameOrder", err)
	}
	if _, err := s.Tick(-1); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("backward frame error = %v, want ErrFrameOrder", err)
	}
	if s.Frame() != 0 {
		t.Fatalf("frame = %d, want 0", s.Frame())
	}
}

func TestTickWithoutDueWaves(t *testing.T) {
	s := newScheduler(4, 8)
	mustAddWave(t, s, "w1", 5, 3)
	report := mustTick(t, s, 3)
	if report.Frame != 3 || report.AdvancedWave != "" || report.DueWaves != 0 || report.Spawned != 0 {
		t.Fatalf("tick report = %+v, want an empty frame", report)
	}
	if s.Frame() != 3 {
		t.Fatalf("frame = %d, want 3", s.Frame())
	}
	status, err := s.WaveState("w1")
	if err != nil || status.State != impl.WavePending || status.Spawned != 0 {
		t.Fatalf("wave state = %+v/%v, want pending", status, err)
	}
}

func TestTickCompletesWaveWithinBudget(t *testing.T) {
	s := newScheduler(5, 8)
	mustAddWave(t, s, "w1", 2, 3)
	report := mustTick(t, s, 2)
	if report.AdvancedWave != "w1" || report.Spawned != 3 || !report.Completed || report.DueWaves != 1 {
		t.Fatalf("tick report = %+v, want w1 completed with three units", report)
	}
	status, err := s.WaveState("w1")
	if err != nil || status.State != impl.WaveCompleted || status.Spawned != 3 {
		t.Fatalf("wave state = %+v/%v, want completed with three units", status, err)
	}
	units, err := s.Units("w1")
	if err != nil || len(units) != 3 {
		t.Fatalf("units = %+v/%v, want three units", units, err)
	}
}

func TestTickSpreadsWaveAcrossFrames(t *testing.T) {
	s := newScheduler(3, 8)
	mustAddWave(t, s, "w1", 1, 7)
	first := mustTick(t, s, 1)
	if first.Spawned != 3 || first.Completed {
		t.Fatalf("first tick = %+v, want three spawned and running", first)
	}
	second := mustTick(t, s, 2)
	if second.Spawned != 3 || second.Completed {
		t.Fatalf("second tick = %+v, want three more spawned and running", second)
	}
	third := mustTick(t, s, 3)
	if third.Spawned != 1 || !third.Completed {
		t.Fatalf("third tick = %+v, want the last unit and completion", third)
	}
	status, err := s.WaveState("w1")
	if err != nil || status.State != impl.WaveCompleted || status.Spawned != 7 {
		t.Fatalf("wave state = %+v/%v, want completed with seven units", status, err)
	}
}

func TestUnitIdentifiers(t *testing.T) {
	s := newScheduler(8, 8)
	mustAddWave(t, s, "wave-a", 0, 2)
	mustTick(t, s, 0)
	units, err := s.Units("wave-a")
	if err != nil || len(units) != 2 {
		t.Fatalf("units = %+v/%v, want two units", units, err)
	}
	if units[0].UnitID != "wave-a#1" || units[0].Index != 1 || units[0].Frame != 0 {
		t.Fatalf("first unit = %+v, want wave-a#1 at frame 0", units[0])
	}
	if units[1].UnitID != "wave-a#2" || units[1].Index != 2 {
		t.Fatalf("second unit = %+v, want wave-a#2", units[1])
	}
}

func TestUnitsUnknownAndPending(t *testing.T) {
	s := newScheduler(4, 8)
	mustAddWave(t, s, "w1", 5, 2)
	units, err := s.Units("w1")
	if err != nil || len(units) != 0 {
		t.Fatalf("pending units = %+v/%v, want empty", units, err)
	}
	if _, err := s.Units("w-missing"); !errors.Is(err, impl.ErrWaveUnknown) {
		t.Fatalf("unknown units error = %v, want ErrWaveUnknown", err)
	}
}

func TestWaveStateTransitions(t *testing.T) {
	s := newScheduler(8, 8)
	mustAddWave(t, s, "w1", 1, 2)
	status, err := s.WaveState("w1")
	if err != nil || status.State != impl.WavePending || status.UnitCount != 2 {
		t.Fatalf("initial wave state = %+v/%v, want pending with two units", status, err)
	}
	mustTick(t, s, 1)
	status, err = s.WaveState("w1")
	if err != nil || status.State != impl.WaveCompleted || status.Spawned != 2 {
		t.Fatalf("completed wave state = %+v/%v, want completed", status, err)
	}
	if _, err := s.WaveState("w-missing"); !errors.Is(err, impl.ErrWaveUnknown) {
		t.Fatalf("unknown wave state error = %v, want ErrWaveUnknown", err)
	}
}

func TestCancelPendingWave(t *testing.T) {
	s := newScheduler(4, 8)
	mustAddWave(t, s, "w1", 5, 2)
	if err := s.CancelWave("w1"); err != nil {
		t.Fatalf("CancelWave failed: %v", err)
	}
	status, err := s.WaveState("w1")
	if err != nil || status.State != impl.WaveCanceled {
		t.Fatalf("wave state after cancel = %+v/%v, want canceled", status, err)
	}
	if pending := s.PendingWaves(); len(pending) != 0 {
		t.Fatalf("pending waves = %+v, want none", pending)
	}
	if stats := s.Stats(); stats.Canceled != 1 || stats.Units != 0 {
		t.Fatalf("stats after cancel = %+v, want one canceled wave and no units", stats)
	}
}

func TestCancelRejectsCompletedAndUnknown(t *testing.T) {
	s := newScheduler(8, 8)
	mustAddWave(t, s, "w1", 1, 1)
	mustTick(t, s, 1)
	if err := s.CancelWave("w1"); !errors.Is(err, impl.ErrWaveState) {
		t.Fatalf("cancel completed error = %v, want ErrWaveState", err)
	}
	if err := s.CancelWave("w-missing"); !errors.Is(err, impl.ErrWaveUnknown) {
		t.Fatalf("cancel unknown error = %v, want ErrWaveUnknown", err)
	}
}

func TestSnapshotRestoreMidWave(t *testing.T) {
	s := newScheduler(2, 8)
	mustAddWave(t, s, "w1", 1, 5)
	first := mustTick(t, s, 1)
	if first.Spawned != 2 || first.Completed {
		t.Fatalf("first tick = %+v, want two units and running", first)
	}
	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newScheduler(2, 8)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != s.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), s.Config())
	}
	if restored.Frame() != 1 {
		t.Fatalf("restored frame = %d, want 1", restored.Frame())
	}
	status, err := restored.WaveState("w1")
	if err != nil || status.State != impl.WaveRunning || status.Spawned != 2 {
		t.Fatalf("restored wave state = %+v/%v, want running with two units", status, err)
	}
	second := mustTick(t, restored, 2)
	if second.Spawned != 2 || second.Completed {
		t.Fatalf("second tick = %+v, want two more units and running", second)
	}
	third := mustTick(t, restored, 3)
	if third.Spawned != 1 || !third.Completed {
		t.Fatalf("third tick = %+v, want the last unit and completion", third)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	s := newScheduler(8, 8)
	mustAddWave(t, s, "w1", 1, 2)
	mustTick(t, s, 1)
	before := s.Stats()
	if err := s.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := s.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if s.Frame() != 1 {
		t.Fatalf("frame after bad restore = %d, want 1", s.Frame())
	}
	if after := s.Stats(); after != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", after, before)
	}
	units, err := s.Units("w1")
	if err != nil || len(units) != 2 {
		t.Fatalf("units after bad restore = %+v/%v, want two units", units, err)
	}
}

func TestConcurrentAddWaves(t *testing.T) {
	s := newScheduler(4, 32)
	const waves = 16
	var wg sync.WaitGroup
	errs := make(chan error, waves)
	for i := 0; i < waves; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			errs <- s.AddWave(impl.WaveSpec{
				WaveID:    "wave-" + string(rune('a'+index)),
				Frame:     int64(index + 1),
				UnitCount: 2,
			})
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent add error = %v, want nil", err)
		}
	}
	if stats := s.Stats(); stats.Waves != waves || stats.Pending != waves {
		t.Fatalf("stats = %+v, want %d pending waves", stats, waves)
	}
}
