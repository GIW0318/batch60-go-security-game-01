package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch60-go-game-av-03"
)

func newDuckingArbiter(maxTracks int) *impl.DuckingPriorityArbiter {
	return impl.NewDuckingPriorityArbiter(impl.DuckingConfig{
		MaxTracks:       maxTracks,
		DuckAmountMilli: 100,
		MinGainMilli:    0,
	})
}

func mustAddTrack(t *testing.T, a *impl.DuckingPriorityArbiter, trackID, groupID string, priority int, gain int32) {
	t.Helper()
	if err := a.AddTrack(trackID, groupID, priority, gain); err != nil {
		t.Fatalf("AddTrack(%q, %q, %d, %d) failed: %v", trackID, groupID, priority, gain, err)
	}
}

func mustGain(t *testing.T, a *impl.DuckingPriorityArbiter, trackID string, want int32) {
	t.Helper()
	got, err := a.GainOf(trackID)
	if err != nil {
		t.Fatalf("GainOf(%q) failed: %v", trackID, err)
	}
	if got != want {
		t.Fatalf("GainOf(%q) = %d, want %d", trackID, got, want)
	}
}

func TestAddTrackValidation(t *testing.T) {
	a := newDuckingArbiter(8)
	if err := a.AddTrack("", "group-a", 1, 500); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank track error = %v, want ErrInvalidRequest", err)
	}
	if err := a.AddTrack("voice", "", 1, 500); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank group error = %v, want ErrInvalidRequest", err)
	}
	if err := a.AddTrack("voice", "group-a", -1, 500); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative priority error = %v, want ErrInvalidRequest", err)
	}
	if err := a.AddTrack("voice", "group-a", 1, -1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative gain error = %v, want ErrInvalidRequest", err)
	}
	if err := a.AddTrack("voice", "group-a", 1, 1001); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("oversized gain error = %v, want ErrInvalidRequest", err)
	}
	mustAddTrack(t, a, "voice", "group-a", 1, 500)
	if err := a.AddTrack("voice", "group-a", 2, 600); !errors.Is(err, impl.ErrTrackExists) {
		t.Fatalf("duplicate track error = %v, want ErrTrackExists", err)
	}
}

func TestAddTrackBudget(t *testing.T) {
	a := newDuckingArbiter(1)
	mustAddTrack(t, a, "voice", "group-a", 1, 500)
	if err := a.AddTrack("music", "group-a", 2, 500); !errors.Is(err, impl.ErrTrackBudget) {
		t.Fatalf("second track error = %v, want ErrTrackBudget", err)
	}
	if stats := a.Stats(); stats.Tracks != 1 {
		t.Fatalf("track count = %d, want 1", stats.Tracks)
	}
}

func TestRemoveTrack(t *testing.T) {
	a := newDuckingArbiter(4)
	if err := a.RemoveTrack("ghost"); !errors.Is(err, impl.ErrTrackNotFound) {
		t.Fatalf("unknown removal error = %v, want ErrTrackNotFound", err)
	}
	mustAddTrack(t, a, "voice", "group-a", 1, 500)
	if err := a.RemoveTrack("voice"); err != nil {
		t.Fatalf("RemoveTrack failed: %v", err)
	}
	if _, err := a.GainOf("voice"); !errors.Is(err, impl.ErrTrackNotFound) {
		t.Fatalf("gain after removal error = %v, want ErrTrackNotFound", err)
	}
	if stats := a.Stats(); stats.Tracks != 0 {
		t.Fatalf("track count after removal = %d, want 0", stats.Tracks)
	}
}

func TestBeginDuckErrors(t *testing.T) {
	a := newDuckingArbiter(4)
	if _, err := a.BeginDuck("ghost"); !errors.Is(err, impl.ErrTrackNotFound) {
		t.Fatalf("unknown begin error = %v, want ErrTrackNotFound", err)
	}
	mustAddTrack(t, a, "voice", "group-a", 10, 800)
	if _, err := a.BeginDuck("voice"); err != nil {
		t.Fatalf("first BeginDuck failed: %v", err)
	}
	if _, err := a.BeginDuck("voice"); !errors.Is(err, impl.ErrAlreadyDucking) {
		t.Fatalf("second BeginDuck error = %v, want ErrAlreadyDucking", err)
	}
	if got := len(a.ActiveDucks()); got != 1 {
		t.Fatalf("active ducks = %d, want 1", got)
	}
}

func TestBeginDuckLowersLowerPriorityGains(t *testing.T) {
	a := newDuckingArbiter(8)
	mustAddTrack(t, a, "voice", "scene", 10, 800)
	mustAddTrack(t, a, "music", "scene", 5, 700)
	mustAddTrack(t, a, "ambience", "scene", 1, 600)
	report, err := a.BeginDuck("voice")
	if err != nil {
		t.Fatalf("BeginDuck failed: %v", err)
	}
	if report.TrackID != "voice" || report.State != impl.TrackDucked {
		t.Fatalf("report = %+v, want voice in ducked state", report)
	}
	if len(report.Affected) != 2 {
		t.Fatalf("affected tracks = %d, want 2", len(report.Affected))
	}
	mustGain(t, a, "voice", 800)
	mustGain(t, a, "music", 600)
	mustGain(t, a, "ambience", 500)
	if state, err := a.StateOf("voice"); err != nil || state != impl.TrackDucked {
		t.Fatalf("voice state = %v/%v, want ducked", state, err)
	}
	stats := a.Stats()
	if stats.Tracks != 3 || stats.ActiveDucks != 1 || stats.DuckedTracks != 2 {
		t.Fatalf("stats = %+v, want three tracks, one active duck and two ducked", stats)
	}
}

func TestDuckingRespectsHigherPriorityAndGroupBoundary(t *testing.T) {
	a := newDuckingArbiter(8)
	mustAddTrack(t, a, "voice", "scene", 10, 800)
	mustAddTrack(t, a, "ambience", "scene", 1, 600)
	mustAddTrack(t, a, "music", "menu", 1, 600)
	if _, err := a.BeginDuck("ambience"); err != nil {
		t.Fatalf("BeginDuck(ambience) failed: %v", err)
	}
	mustGain(t, a, "voice", 800)
	mustGain(t, a, "music", 600)
	if stats := a.Stats(); stats.DuckedTracks != 0 {
		t.Fatalf("ducked tracks after low-priority duck = %d, want 0", stats.DuckedTracks)
	}
	if _, err := a.BeginDuck("voice"); err != nil {
		t.Fatalf("BeginDuck(voice) failed: %v", err)
	}
	mustGain(t, a, "voice", 800)
	mustGain(t, a, "ambience", 500)
	mustGain(t, a, "music", 600)
	if got := a.ActiveDucks(); len(got) != 2 || got[0] != "ambience" || got[1] != "voice" {
		t.Fatalf("active ducks = %v, want [ambience voice]", got)
	}
}

func TestEndDuckRestoresTrackState(t *testing.T) {
	a := newDuckingArbiter(8)
	mustAddTrack(t, a, "voice", "scene", 10, 800)
	mustAddTrack(t, a, "music", "scene", 5, 700)
	if _, err := a.BeginDuck("voice"); err != nil {
		t.Fatalf("BeginDuck failed: %v", err)
	}
	report, err := a.EndDuck("voice")
	if err != nil {
		t.Fatalf("EndDuck failed: %v", err)
	}
	if report.TrackID != "voice" || report.State != impl.TrackRestored {
		t.Fatalf("report = %+v, want voice restored", report)
	}
	if state, err := a.StateOf("voice"); err != nil || state != impl.TrackRestored {
		t.Fatalf("voice state = %v/%v, want restored", state, err)
	}
	if got := a.ActiveDucks(); len(got) != 0 {
		t.Fatalf("active ducks = %v, want none", got)
	}
	if a.State() != impl.ArbiterIdle {
		t.Fatalf("arbiter state = %v, want idle", a.State())
	}
}

func TestEndDuckWithoutActive(t *testing.T) {
	a := newDuckingArbiter(4)
	mustAddTrack(t, a, "voice", "scene", 10, 800)
	if _, err := a.EndDuck("voice"); !errors.Is(err, impl.ErrNotDucking) {
		t.Fatalf("idle EndDuck error = %v, want ErrNotDucking", err)
	}
	if _, err := a.EndDuck("ghost"); !errors.Is(err, impl.ErrTrackNotFound) {
		t.Fatalf("unknown EndDuck error = %v, want ErrTrackNotFound", err)
	}
}

func TestOverlapDucking(t *testing.T) {
	a := newDuckingArbiter(8)
	mustAddTrack(t, a, "voice", "scene", 10, 800)
	mustAddTrack(t, a, "music", "scene", 5, 700)
	mustAddTrack(t, a, "ambience", "scene", 1, 600)
	if _, err := a.BeginDuck("voice"); err != nil {
		t.Fatalf("BeginDuck(voice) failed: %v", err)
	}
	if _, err := a.BeginDuck("music"); err != nil {
		t.Fatalf("BeginDuck(music) failed: %v", err)
	}
	mustGain(t, a, "voice", 800)
	mustGain(t, a, "music", 600)
	mustGain(t, a, "ambience", 500)
	if got := a.ActiveDucks(); len(got) != 2 || got[0] != "music" || got[1] != "voice" {
		t.Fatalf("active ducks after overlap = %v, want [music voice]", got)
	}
	if _, err := a.EndDuck("voice"); err != nil {
		t.Fatalf("EndDuck(voice) failed: %v", err)
	}
	mustGain(t, a, "ambience", 500)
	if got := a.ActiveDucks(); len(got) != 1 || got[0] != "music" {
		t.Fatalf("active ducks after one release = %v, want [music]", got)
	}
	if a.State() != impl.ArbiterDucking {
		t.Fatalf("arbiter state = %v, want ducking", a.State())
	}
	if _, err := a.EndDuck("music"); err != nil {
		t.Fatalf("EndDuck(music) failed: %v", err)
	}
	if got := a.ActiveDucks(); len(got) != 0 {
		t.Fatalf("active ducks after final release = %v, want none", got)
	}
	if a.State() != impl.ArbiterIdle {
		t.Fatalf("arbiter state = %v, want idle", a.State())
	}
}

func TestGainOfUnknownTrack(t *testing.T) {
	a := newDuckingArbiter(4)
	if _, err := a.GainOf("ghost"); !errors.Is(err, impl.ErrTrackNotFound) {
		t.Fatalf("unknown gain error = %v, want ErrTrackNotFound", err)
	}
	if _, err := a.StateOf("ghost"); !errors.Is(err, impl.ErrTrackNotFound) {
		t.Fatalf("unknown state error = %v, want ErrTrackNotFound", err)
	}
}

func TestStatsCountsTracksAndDucks(t *testing.T) {
	a := newDuckingArbiter(8)
	mustAddTrack(t, a, "voice", "scene", 10, 800)
	mustAddTrack(t, a, "music", "scene", 5, 700)
	mustAddTrack(t, a, "ambience", "scene", 1, 600)
	stats := a.Stats()
	if stats.Tracks != 3 || stats.ActiveDucks != 0 || stats.DuckedTracks != 0 {
		t.Fatalf("initial stats = %+v, want three idle tracks", stats)
	}
	if _, err := a.BeginDuck("voice"); err != nil {
		t.Fatalf("BeginDuck failed: %v", err)
	}
	stats = a.Stats()
	if stats.Tracks != 3 || stats.ActiveDucks != 1 || stats.DuckedTracks != 2 {
		t.Fatalf("stats after duck = %+v, want one active and two ducked", stats)
	}
	if a.State() != impl.ArbiterDucking {
		t.Fatalf("arbiter state = %v, want ducking", a.State())
	}
}

func TestSnapshotRestorePreservesActiveDucks(t *testing.T) {
	a := newDuckingArbiter(8)
	mustAddTrack(t, a, "voice", "scene", 10, 800)
	mustAddTrack(t, a, "music", "scene", 5, 700)
	mustAddTrack(t, a, "ambience", "scene", 1, 600)
	if _, err := a.BeginDuck("voice"); err != nil {
		t.Fatalf("BeginDuck(voice) failed: %v", err)
	}
	if _, err := a.BeginDuck("music"); err != nil {
		t.Fatalf("BeginDuck(music) failed: %v", err)
	}
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newDuckingArbiter(8)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	got := restored.ActiveDucks()
	if len(got) != 2 || got[0] != "music" || got[1] != "voice" {
		t.Fatalf("restored active ducks = %v, want [music voice]", got)
	}
	mustGain(t, restored, "music", 600)
	mustGain(t, restored, "ambience", 500)
	if restored.Stats() != a.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), a.Stats())
	}
}

func TestRestoreRejectsMalformed(t *testing.T) {
	a := newDuckingArbiter(8)
	mustAddTrack(t, a, "voice", "scene", 10, 800)
	mustAddTrack(t, a, "ambience", "scene", 1, 600)
	if _, err := a.BeginDuck("voice"); err != nil {
		t.Fatalf("BeginDuck failed: %v", err)
	}
	if err := a.Restore([]byte("not-a-ducking-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed Restore error = %v, want ErrBadSnapshot", err)
	}
	if err := a.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil Restore error = %v, want ErrBadSnapshot", err)
	}
	if got := a.ActiveDucks(); len(got) != 1 || got[0] != "voice" {
		t.Fatalf("active ducks after rejected Restore = %v, want [voice]", got)
	}
	mustGain(t, a, "ambience", 500)
}

func TestConcurrentBeginSameTrack(t *testing.T) {
	a := newDuckingArbiter(8)
	mustAddTrack(t, a, "voice", "scene", 10, 800)
	mustAddTrack(t, a, "music", "scene", 5, 700)
	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := a.BeginDuck("voice"); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	success := workers
	for err := range errs {
		if !errors.Is(err, impl.ErrAlreadyDucking) {
			t.Fatalf("concurrent BeginDuck error = %v, want ErrAlreadyDucking", err)
		}
		success--
	}
	if success != 1 {
		t.Fatalf("successful BeginDuck calls = %d, want 1", success)
	}
	if got := a.ActiveDucks(); len(got) != 1 {
		t.Fatalf("active ducks = %v, want one", got)
	}
	if stats := a.Stats(); stats.ActiveDucks != 1 {
		t.Fatalf("active duck count = %d, want 1", stats.ActiveDucks)
	}
}

func TestConcurrentBeginEndDistinctTracks(t *testing.T) {
	a := newDuckingArbiter(16)
	const workers = 8
	for i := 0; i < workers; i++ {
		mustAddTrack(t, a, "track-"+string(rune('a'+i)), "scene", i+1, int32(600+i*20))
	}
	var wg sync.WaitGroup
	errs := make(chan error, workers*2)
	for i := 0; i < workers; i++ {
		trackID := "track-" + string(rune('a'+i))
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := a.BeginDuck(trackID); err != nil {
				errs <- err
				return
			}
			if _, err := a.EndDuck(trackID); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent ducking error = %v, want nil", err)
	}
	if got := a.ActiveDucks(); len(got) != 0 {
		t.Fatalf("active ducks after concurrent run = %v, want none", got)
	}
	if stats := a.Stats(); stats.Tracks != workers || stats.ActiveDucks != 0 {
		t.Fatalf("stats = %+v, want %d tracks and no active ducks", stats, workers)
	}
}
