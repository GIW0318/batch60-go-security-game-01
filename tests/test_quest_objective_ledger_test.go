package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	impl "gsb/batch60-go-game-dev-08"
)

var ledgerNow = time.Date(2026, 10, 2, 9, 0, 0, 0, time.UTC)

func newLedger(maxObjectives, maxQuests int) *impl.QuestObjectiveLedger {
	l := impl.NewQuestObjectiveLedger(impl.LedgerConfig{
		MaxObjectivesPerQuest: maxObjectives,
		MaxTrackedQuests:      maxQuests,
	})
	l.SetNow(ledgerNow)
	return l
}

func ledgerObjectiveID(index int) string {
	return fmt.Sprintf("obj-%d", index+1)
}

func mustRegisterQuest(t *testing.T, l *impl.QuestObjectiveLedger, questID string, reward int, targets ...int) {
	t.Helper()
	spec := impl.QuestSpec{QuestID: questID, RewardXP: reward}
	for i, target := range targets {
		spec.Objectives = append(spec.Objectives, impl.ObjectiveSpec{
			ObjectiveID: ledgerObjectiveID(i),
			Target:      target,
		})
	}
	if err := l.RegisterQuest(spec); err != nil {
		t.Fatalf("RegisterQuest(%q) failed: %v", questID, err)
	}
}

func mustApplyObjective(t *testing.T, l *impl.QuestObjectiveLedger, questID string, index int, eventID string, amount int) impl.QuestState {
	t.Helper()
	state, err := l.ApplyEvent(questID, ledgerObjectiveID(index), eventID, amount)
	if err != nil {
		t.Fatalf("ApplyEvent(%q, %q, %q, %d) failed: %v", questID, ledgerObjectiveID(index), eventID, amount, err)
	}
	return state
}

func TestRegisterQuestValidatesSpec(t *testing.T) {
	l := newLedger(4, 4)
	if err := l.RegisterQuest(impl.QuestSpec{}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank quest error = %v, want ErrInvalidRequest", err)
	}
	if err := l.RegisterQuest(impl.QuestSpec{QuestID: "quest-1"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("quest without objectives error = %v, want ErrInvalidRequest", err)
	}
	if err := l.RegisterQuest(impl.QuestSpec{
		QuestID:    "quest-1",
		Objectives: []impl.ObjectiveSpec{{ObjectiveID: "obj-1", Target: 0}},
	}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero target error = %v, want ErrInvalidRequest", err)
	}
	if err := l.RegisterQuest(impl.QuestSpec{
		QuestID: "quest-1",
		Objectives: []impl.ObjectiveSpec{
			{ObjectiveID: "obj-1", Target: 2},
			{ObjectiveID: "obj-1", Target: 3},
		},
	}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("duplicate objective error = %v, want ErrInvalidRequest", err)
	}
	mustRegisterQuest(t, l, "quest-1", 10, 2)
	if err := l.RegisterQuest(impl.QuestSpec{
		QuestID:    "quest-1",
		Objectives: []impl.ObjectiveSpec{{ObjectiveID: "obj-1", Target: 2}},
	}); !errors.Is(err, impl.ErrQuestExists) {
		t.Fatalf("duplicate quest error = %v, want ErrQuestExists", err)
	}
}

func TestRegisterQuestLimits(t *testing.T) {
	l := newLedger(2, 1)
	tooMany := impl.QuestSpec{
		QuestID: "quest-1",
		Objectives: []impl.ObjectiveSpec{
			{ObjectiveID: "obj-1", Target: 1},
			{ObjectiveID: "obj-2", Target: 1},
			{ObjectiveID: "obj-3", Target: 1},
		},
	}
	if err := l.RegisterQuest(tooMany); !errors.Is(err, impl.ErrLimitExceeded) {
		t.Fatalf("too many objectives error = %v, want ErrLimitExceeded", err)
	}
	mustRegisterQuest(t, l, "quest-1", 0, 1)
	if err := l.RegisterQuest(impl.QuestSpec{
		QuestID:    "quest-2",
		Objectives: []impl.ObjectiveSpec{{ObjectiveID: "obj-1", Target: 1}},
	}); !errors.Is(err, impl.ErrLimitExceeded) {
		t.Fatalf("too many quests error = %v, want ErrLimitExceeded", err)
	}
}

func TestApplyEventRequiresKnownQuestAndObjective(t *testing.T) {
	l := newLedger(4, 4)
	if _, err := l.ApplyEvent("quest-missing", "obj-1", "event-1", 1); !errors.Is(err, impl.ErrQuestUnknown) {
		t.Fatalf("unknown quest error = %v, want ErrQuestUnknown", err)
	}
	mustRegisterQuest(t, l, "quest-1", 0, 3)
	if _, err := l.ApplyEvent("quest-1", "obj-missing", "event-1", 1); !errors.Is(err, impl.ErrObjectiveUnknown) {
		t.Fatalf("unknown objective error = %v, want ErrObjectiveUnknown", err)
	}
	if _, err := l.ApplyEvent("quest-1", "obj-1", " ", 1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank event error = %v, want ErrInvalidRequest", err)
	}
	if _, err := l.ApplyEvent("quest-1", "obj-1", "event-1", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero amount error = %v, want ErrInvalidRequest", err)
	}
	if _, err := l.ApplyEvent("quest-1", "obj-1", "event-1", -2); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative amount error = %v, want ErrInvalidRequest", err)
	}
}

func TestApplyEventAdvancesSingleObjective(t *testing.T) {
	l := newLedger(4, 4)
	mustRegisterQuest(t, l, "quest-1", 15, 5)
	state := mustApplyObjective(t, l, "quest-1", 0, "event-1", 3)
	if state.QuestID != "quest-1" || state.Status != impl.QuestActive || state.Completed {
		t.Fatalf("state = %+v, want active quest-1", state)
	}
	if len(state.Progress) != 1 || state.Progress[0] != 3 {
		t.Fatalf("progress = %v, want [3]", state.Progress)
	}
	stats := l.Stats()
	if stats.Quests != 1 || stats.Active != 1 || stats.AppliedEvents != 1 || stats.Completed != 0 {
		t.Fatalf("stats = %+v, want one active quest and one event", stats)
	}
}

func TestApplyEventClampsProgressAtTarget(t *testing.T) {
	l := newLedger(4, 4)
	mustRegisterQuest(t, l, "quest-1", 5, 5)
	state := mustApplyObjective(t, l, "quest-1", 0, "event-1", 9)
	if state.Progress[0] != 5 || !state.Completed || state.Status != impl.QuestCompleted {
		t.Fatalf("state = %+v, want clamped progress 5 and completed", state)
	}
	if !state.CompletedAt.Equal(ledgerNow) {
		t.Fatalf("completed at = %v, want %v", state.CompletedAt, ledgerNow)
	}
}

func TestQuestCompletesAllObjectives(t *testing.T) {
	l := newLedger(4, 4)
	mustRegisterQuest(t, l, "quest-1", 20, 2, 3)
	first := mustApplyObjective(t, l, "quest-1", 0, "event-1", 2)
	if first.Completed || first.Status != impl.QuestActive {
		t.Fatalf("after first objective = %+v, want still active", first)
	}
	second := mustApplyObjective(t, l, "quest-1", 1, "event-2", 3)
	if !second.Completed || second.Status != impl.QuestCompleted || len(second.Progress) != 2 || second.Progress[1] != 3 {
		t.Fatalf("after second objective = %+v, want completed with both progress values", second)
	}
	if stats := l.Stats(); stats.Completed != 1 || stats.Active != 0 {
		t.Fatalf("stats = %+v, want one completed quest", stats)
	}
}

func TestCompletedQuestRejectsFurtherEvents(t *testing.T) {
	l := newLedger(4, 4)
	mustRegisterQuest(t, l, "quest-1", 0, 1)
	mustApplyObjective(t, l, "quest-1", 0, "event-1", 1)
	if _, err := l.ApplyEvent("quest-1", "obj-1", "event-2", 1); !errors.Is(err, impl.ErrQuestCompleted) {
		t.Fatalf("event after completion error = %v, want ErrQuestCompleted", err)
	}
	if stats := l.Stats(); stats.AppliedEvents != 1 || stats.Completed != 1 {
		t.Fatalf("stats = %+v, want one accepted event", stats)
	}
}

func TestClaimPaysRewardOnce(t *testing.T) {
	l := newLedger(4, 4)
	mustRegisterQuest(t, l, "quest-1", 25, 2)
	if _, err := l.Claim("quest-1"); !errors.Is(err, impl.ErrNotComplete) {
		t.Fatalf("claim before completion error = %v, want ErrNotComplete", err)
	}
	mustApplyObjective(t, l, "quest-1", 0, "event-1", 2)
	reward, err := l.Claim("quest-1")
	if err != nil || reward != 25 {
		t.Fatalf("Claim = %d/%v, want 25", reward, err)
	}
	if _, err := l.Claim("quest-1"); !errors.Is(err, impl.ErrAlreadyClaimed) {
		t.Fatalf("second claim error = %v, want ErrAlreadyClaimed", err)
	}
	if stats := l.Stats(); stats.Claimed != 1 {
		t.Fatalf("claimed = %d, want 1", stats.Claimed)
	}
}

func TestResetQuestRestoresInactive(t *testing.T) {
	l := newLedger(4, 4)
	mustRegisterQuest(t, l, "quest-1", 0, 4)
	mustApplyObjective(t, l, "quest-1", 0, "event-1", 2)
	if err := l.ResetQuest("quest-1"); err != nil {
		t.Fatalf("ResetQuest failed: %v", err)
	}
	state, err := l.Progress("quest-1")
	if err != nil || state.Status != impl.QuestInactive || state.Progress[0] != 0 || state.Completed {
		t.Fatalf("state after reset = %+v/%v, want inactive with zero progress", state, err)
	}
	mustApplyObjective(t, l, "quest-1", 0, "event-2", 1)
	mustApplyObjective(t, l, "quest-1", 0, "event-3", 3)
	if _, err := l.Claim("quest-1"); err != nil {
		t.Fatalf("claim after reset failed: %v", err)
	}
	if err := l.ResetQuest("quest-1"); !errors.Is(err, impl.ErrAlreadyClaimed) {
		t.Fatalf("reset claimed quest error = %v, want ErrAlreadyClaimed", err)
	}
	if err := l.ResetQuest("quest-missing"); !errors.Is(err, impl.ErrQuestUnknown) {
		t.Fatalf("reset unknown quest error = %v, want ErrQuestUnknown", err)
	}
}

func TestProgressReturnsCopy(t *testing.T) {
	l := newLedger(4, 4)
	mustRegisterQuest(t, l, "quest-1", 0, 4)
	mustApplyObjective(t, l, "quest-1", 0, "event-1", 2)
	first, err := l.Progress("quest-1")
	if err != nil || first.Progress[0] != 2 {
		t.Fatalf("Progress = %+v/%v, want progress 2", first, err)
	}
	first.Progress[0] = 99
	second, err := l.Progress("quest-1")
	if err != nil || second.Progress[0] != 2 {
		t.Fatalf("progress after mutating copy = %+v/%v, want 2", second, err)
	}
	if _, err := l.Progress("quest-missing"); !errors.Is(err, impl.ErrQuestUnknown) {
		t.Fatalf("unknown progress error = %v, want ErrQuestUnknown", err)
	}
}

func TestStatsTracksCounts(t *testing.T) {
	l := newLedger(4, 4)
	mustRegisterQuest(t, l, "quest-1", 5, 1)
	mustRegisterQuest(t, l, "quest-2", 0, 2)
	mustApplyObjective(t, l, "quest-1", 0, "event-1", 1)
	mustApplyObjective(t, l, "quest-2", 0, "event-2", 1)
	if _, err := l.Claim("quest-1"); err != nil {
		t.Fatalf("Claim failed: %v", err)
	}
	stats := l.Stats()
	if stats.Quests != 2 || stats.Active != 1 || stats.Completed != 1 || stats.Claimed != 1 || stats.AppliedEvents != 2 {
		t.Fatalf("stats = %+v, want 2 quests, 1 active, 1 completed, 1 claimed, 2 events", stats)
	}
}

func TestSnapshotRestorePreservesLedger(t *testing.T) {
	l := newLedger(4, 4)
	mustRegisterQuest(t, l, "quest-1", 5, 2)
	mustRegisterQuest(t, l, "quest-2", 0, 3)
	mustApplyObjective(t, l, "quest-1", 0, "event-1", 2)
	if _, err := l.Claim("quest-1"); err != nil {
		t.Fatalf("Claim failed: %v", err)
	}
	mustApplyObjective(t, l, "quest-2", 0, "event-2", 1)
	data, err := l.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newLedger(4, 4)
	restored.SetNow(ledgerNow.Add(time.Hour))
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != l.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), l.Config())
	}
	first, err := restored.Progress("quest-1")
	if err != nil || !first.Completed || !first.Claimed || !first.CompletedAt.Equal(ledgerNow) {
		t.Fatalf("restored completed quest = %+v/%v, want completed and claimed at %v", first, err, ledgerNow)
	}
	second, err := restored.Progress("quest-2")
	if err != nil || second.Progress[0] != 1 || second.Status != impl.QuestActive {
		t.Fatalf("restored active quest = %+v/%v, want progress 1", second, err)
	}
	if restored.Stats() != l.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), l.Stats())
	}
	mustApplyObjective(t, restored, "quest-2", 0, "event-3", 2)
	completed, err := restored.Progress("quest-2")
	if err != nil || !completed.Completed {
		t.Fatalf("quest after restore = %+v/%v, want completed", completed, err)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	l := newLedger(4, 4)
	mustRegisterQuest(t, l, "quest-1", 0, 3)
	mustApplyObjective(t, l, "quest-1", 0, "event-1", 1)
	before := l.Stats()
	if err := l.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := l.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if after := l.Stats(); after != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", after, before)
	}
	state, err := l.Progress("quest-1")
	if err != nil || state.Progress[0] != 1 {
		t.Fatalf("progress after bad restore = %+v/%v, want 1", state, err)
	}
}

func TestConcurrentApplyOnSameQuest(t *testing.T) {
	l := newLedger(4, 4)
	mustRegisterQuest(t, l, "quest-1", 0, 64)
	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			_, err := l.ApplyEvent("quest-1", "obj-1", fmt.Sprintf("event-%d", index), 1)
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent apply error = %v, want nil", err)
		}
	}
	state, err := l.Progress("quest-1")
	if err != nil || state.Progress[0] != workers {
		t.Fatalf("progress = %+v/%v, want %d", state, err, workers)
	}
	if stats := l.Stats(); stats.AppliedEvents != workers {
		t.Fatalf("applied events = %d, want %d", stats.AppliedEvents, workers)
	}
}

func TestConfigAndClock(t *testing.T) {
	l := impl.NewQuestObjectiveLedger(impl.LedgerConfig{MaxObjectivesPerQuest: 3, MaxTrackedQuests: 7})
	if l.Config().MaxObjectivesPerQuest != 3 || l.Config().MaxTrackedQuests != 7 {
		t.Fatalf("Config = %+v, want bounds 3 and 7", l.Config())
	}
	start := ledgerNow.Add(-2 * time.Hour)
	l.SetNow(start)
	mustRegisterQuest(t, l, "quest-1", 0, 1)
	state := mustApplyObjective(t, l, "quest-1", 0, "event-1", 1)
	if !state.CompletedAt.Equal(start) {
		t.Fatalf("first completed at = %v, want %v", state.CompletedAt, start)
	}
	l.SetNow(ledgerNow)
	mustRegisterQuest(t, l, "quest-2", 0, 1)
	second := mustApplyObjective(t, l, "quest-2", 0, "event-2", 1)
	if !second.CompletedAt.Equal(ledgerNow) {
		t.Fatalf("second completed at = %v, want %v", second.CompletedAt, ledgerNow)
	}
}
