package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch60-go-game-dev-09"
)

var mergerNow = time.Date(2026, 10, 3, 12, 0, 0, 0, time.UTC)

func newMerger(maxAchievements int) *impl.AchievementProgressMerger {
	m := impl.NewAchievementProgressMerger(impl.MergerConfig{MaxAchievements: maxAchievements})
	m.SetNow(mergerNow)
	return m
}

func mustDefineAchievement(t *testing.T, m *impl.AchievementProgressMerger, achievementID string, target, reward int) {
	t.Helper()
	if err := m.DefineAchievement(impl.AchievementDef{
		AchievementID: achievementID,
		Target:        target,
		RewardXP:      reward,
	}); err != nil {
		t.Fatalf("DefineAchievement(%q) failed: %v", achievementID, err)
	}
}

func mustMerge(t *testing.T, m *impl.AchievementProgressMerger, achievementID, eventID string, seq int64, amount int) impl.AchievementState {
	t.Helper()
	state, err := m.Merge(impl.MergeEvent{
		EventID:       eventID,
		AchievementID: achievementID,
		Seq:           seq,
		Amount:        amount,
	})
	if err != nil {
		t.Fatalf("Merge(%q, %q, seq %d, amount %d) failed: %v", achievementID, eventID, seq, amount, err)
	}
	return state
}

func TestDefineAchievementValidates(t *testing.T) {
	m := newMerger(4)
	if err := m.DefineAchievement(impl.AchievementDef{}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank achievement error = %v, want ErrInvalidRequest", err)
	}
	if err := m.DefineAchievement(impl.AchievementDef{AchievementID: "ach-1", Target: 0}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero target error = %v, want ErrInvalidRequest", err)
	}
	if err := m.DefineAchievement(impl.AchievementDef{AchievementID: "ach-1", Target: 5, RewardXP: -1}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative reward error = %v, want ErrInvalidRequest", err)
	}
	mustDefineAchievement(t, m, "ach-1", 5, 10)
	if err := m.DefineAchievement(impl.AchievementDef{AchievementID: "ach-1", Target: 5}); !errors.Is(err, impl.ErrAchievementExists) {
		t.Fatalf("duplicate achievement error = %v, want ErrAchievementExists", err)
	}
}

func TestDefineAchievementLimit(t *testing.T) {
	m := newMerger(1)
	mustDefineAchievement(t, m, "ach-1", 5, 10)
	if err := m.DefineAchievement(impl.AchievementDef{AchievementID: "ach-2", Target: 5}); !errors.Is(err, impl.ErrLimitExceeded) {
		t.Fatalf("second achievement error = %v, want ErrLimitExceeded", err)
	}
}

func TestMergeRequiresKnownAchievement(t *testing.T) {
	m := newMerger(4)
	if _, err := m.Merge(impl.MergeEvent{EventID: "event-1", AchievementID: "ach-missing", Seq: 1, Amount: 1}); !errors.Is(err, impl.ErrAchievementUnknown) {
		t.Fatalf("unknown achievement error = %v, want ErrAchievementUnknown", err)
	}
}

func TestMergeValidatesEvent(t *testing.T) {
	m := newMerger(4)
	mustDefineAchievement(t, m, "ach-1", 10, 0)
	if _, err := m.Merge(impl.MergeEvent{EventID: " ", AchievementID: "ach-1", Seq: 1, Amount: 1}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank event error = %v, want ErrInvalidRequest", err)
	}
	if _, err := m.Merge(impl.MergeEvent{EventID: "event-1", AchievementID: "ach-1", Seq: 0, Amount: 1}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero sequence error = %v, want ErrInvalidRequest", err)
	}
	if _, err := m.Merge(impl.MergeEvent{EventID: "event-1", AchievementID: "ach-1", Seq: 1, Amount: 0}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero amount error = %v, want ErrInvalidRequest", err)
	}
	if _, err := m.Merge(impl.MergeEvent{EventID: "event-1", AchievementID: "", Seq: 1, Amount: 1}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank achievement id error = %v, want ErrInvalidRequest", err)
	}
}

func TestMergeAdvancesProgress(t *testing.T) {
	m := newMerger(4)
	mustDefineAchievement(t, m, "ach-1", 10, 20)
	state := mustMerge(t, m, "ach-1", "event-1", 1, 3)
	if state.Progress != 3 || state.LastSeq != 1 || state.MergedEvents != 1 || state.Unlocked {
		t.Fatalf("state = %+v, want progress 3 at sequence 1 and locked", state)
	}
	if stats := m.Stats(); stats.MergedEvents != 1 || stats.IgnoredEvents != 0 || stats.Unlocked != 0 {
		t.Fatalf("stats = %+v, want one merged event", stats)
	}
}

func TestMergeClampsAtTarget(t *testing.T) {
	m := newMerger(4)
	mustDefineAchievement(t, m, "ach-1", 5, 20)
	state := mustMerge(t, m, "ach-1", "event-1", 1, 9)
	if state.Progress != 5 || state.LastSeq != 1 || !state.Unlocked {
		t.Fatalf("state = %+v, want clamped progress 5 and unlocked", state)
	}
	next := mustMerge(t, m, "ach-1", "event-2", 2, 4)
	if next.Progress != 5 || next.LastSeq != 2 {
		t.Fatalf("state after further merge = %+v, want progress 5 at sequence 2", next)
	}
}

func TestMergeUnlocksAtTarget(t *testing.T) {
	m := newMerger(4)
	mustDefineAchievement(t, m, "ach-1", 5, 20)
	first := mustMerge(t, m, "ach-1", "event-1", 1, 2)
	if first.Unlocked {
		t.Fatalf("achievement unlocked early: %+v", first)
	}
	second := mustMerge(t, m, "ach-1", "event-2", 2, 3)
	if !second.Unlocked || !second.UnlockedAt.Equal(mergerNow) {
		t.Fatalf("unlocked state = %+v, want unlock at %v", second, mergerNow)
	}
	unlocked := m.Unlocked()
	if len(unlocked) != 1 || unlocked[0].AchievementID != "ach-1" {
		t.Fatalf("Unlocked = %+v, want ach-1", unlocked)
	}
}

func TestStateUnknownAndValue(t *testing.T) {
	m := newMerger(4)
	if _, err := m.State("ach-missing"); !errors.Is(err, impl.ErrAchievementUnknown) {
		t.Fatalf("unknown state error = %v, want ErrAchievementUnknown", err)
	}
	mustDefineAchievement(t, m, "ach-1", 10, 5)
	mustMerge(t, m, "ach-1", "event-1", 2, 4)
	state, err := m.State("ach-1")
	if err != nil || state.Progress != 4 || state.LastSeq != 2 || state.MergedEvents != 1 {
		t.Fatalf("State = %+v/%v, want progress 4 at sequence 2", state, err)
	}
}

func TestUnlockedSortedByID(t *testing.T) {
	m := newMerger(4)
	mustDefineAchievement(t, m, "ach-2", 2, 0)
	mustDefineAchievement(t, m, "ach-1", 2, 0)
	mustMerge(t, m, "ach-2", "event-1", 1, 2)
	mustMerge(t, m, "ach-1", "event-2", 1, 2)
	unlocked := m.Unlocked()
	if len(unlocked) != 2 || unlocked[0].AchievementID != "ach-1" || unlocked[1].AchievementID != "ach-2" {
		t.Fatalf("Unlocked = %+v, want ach-1 then ach-2", unlocked)
	}
}

func TestMergeBatchAppliesAll(t *testing.T) {
	m := newMerger(4)
	mustDefineAchievement(t, m, "ach-1", 10, 0)
	mustDefineAchievement(t, m, "ach-2", 10, 0)
	states, err := m.MergeBatch([]impl.MergeEvent{
		{EventID: "event-1", AchievementID: "ach-2", Seq: 1, Amount: 2},
		{EventID: "event-2", AchievementID: "ach-1", Seq: 1, Amount: 3},
	})
	if err != nil || len(states) != 2 {
		t.Fatalf("MergeBatch = %+v/%v, want two states", states, err)
	}
	if states[0].AchievementID != "ach-1" || states[0].Progress != 3 {
		t.Fatalf("first state = %+v, want ach-1 progress 3", states[0])
	}
	if states[1].AchievementID != "ach-2" || states[1].Progress != 2 {
		t.Fatalf("second state = %+v, want ach-2 progress 2", states[1])
	}
	if stats := m.Stats(); stats.MergedEvents != 2 {
		t.Fatalf("merged events = %d, want 2", stats.MergedEvents)
	}
}

func TestMergeBatchAtomicOnInvalid(t *testing.T) {
	m := newMerger(4)
	mustDefineAchievement(t, m, "ach-1", 10, 0)
	mustMerge(t, m, "ach-1", "event-1", 1, 3)
	before := m.Stats()
	if _, err := m.MergeBatch([]impl.MergeEvent{
		{EventID: "event-2", AchievementID: "ach-1", Seq: 2, Amount: 2},
		{EventID: "event-3", AchievementID: "ach-missing", Seq: 1, Amount: 1},
	}); !errors.Is(err, impl.ErrAchievementUnknown) {
		t.Fatalf("invalid batch error = %v, want ErrAchievementUnknown", err)
	}
	state, err := m.State("ach-1")
	if err != nil || state.Progress != 3 || state.LastSeq != 1 {
		t.Fatalf("state after invalid batch = %+v/%v, want unchanged progress 3 at sequence 1", state, err)
	}
	if after := m.Stats(); after != before {
		t.Fatalf("stats after invalid batch = %+v, want %+v", after, before)
	}
}

func TestStatsCounts(t *testing.T) {
	m := newMerger(4)
	mustDefineAchievement(t, m, "ach-1", 2, 0)
	mustDefineAchievement(t, m, "ach-2", 10, 0)
	mustMerge(t, m, "ach-1", "event-1", 1, 2)
	mustMerge(t, m, "ach-2", "event-2", 1, 3)
	stats := m.Stats()
	if stats.Achievements != 2 || stats.Unlocked != 1 || stats.MergedEvents != 2 || stats.IgnoredEvents != 0 {
		t.Fatalf("stats = %+v, want 2 achievements, 1 unlocked and 2 merged", stats)
	}
}

func TestSnapshotRestorePreservesMerger(t *testing.T) {
	m := newMerger(4)
	mustDefineAchievement(t, m, "ach-1", 6, 10)
	mustMerge(t, m, "ach-1", "event-1", 1, 2)
	mustMerge(t, m, "ach-1", "event-2", 2, 2)
	data, err := m.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newMerger(4)
	restored.SetNow(mergerNow.Add(time.Hour))
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != m.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), m.Config())
	}
	state, err := restored.State("ach-1")
	if err != nil || state.Progress != 4 || state.LastSeq != 2 || state.Unlocked {
		t.Fatalf("restored state = %+v/%v, want progress 4 at sequence 2", state, err)
	}
	if restored.Stats() != m.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), m.Stats())
	}
	next := mustMerge(t, restored, "ach-1", "event-3", 3, 2)
	if !next.Unlocked || next.Progress != 6 || !next.UnlockedAt.Equal(mergerNow) {
		t.Fatalf("state after restored merge = %+v, want unlock at snapshot clock %v", next, mergerNow)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	m := newMerger(4)
	mustDefineAchievement(t, m, "ach-1", 5, 0)
	mustMerge(t, m, "ach-1", "event-1", 1, 2)
	before := m.Stats()
	if err := m.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := m.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if after := m.Stats(); after != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", after, before)
	}
	state, err := m.State("ach-1")
	if err != nil || state.Progress != 2 || state.LastSeq != 1 {
		t.Fatalf("state after bad restore = %+v/%v, want progress 2 at sequence 1", state, err)
	}
}

func TestConcurrentDefineAchievements(t *testing.T) {
	m := newMerger(64)
	const workers = 24
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			errs <- m.DefineAchievement(impl.AchievementDef{
				AchievementID: "ach-" + string(rune('a'+index)),
				Target:        5,
			})
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent define error = %v, want nil", err)
		}
	}
	if stats := m.Stats(); stats.Achievements != workers {
		t.Fatalf("achievements = %d, want %d", stats.Achievements, workers)
	}
}
