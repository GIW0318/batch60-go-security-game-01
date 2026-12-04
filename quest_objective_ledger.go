package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering quests and applying objective events.
var (
	ErrInvalidRequest   = errors.New("invalid request")
	ErrQuestExists      = errors.New("quest already exists")
	ErrQuestUnknown     = errors.New("quest unknown")
	ErrObjectiveUnknown = errors.New("objective unknown")
	ErrObjectiveLocked  = errors.New("objective locked")
	ErrEventReplayed    = errors.New("event replayed")
	ErrQuestCompleted   = errors.New("quest already completed")
	ErrAlreadyClaimed   = errors.New("quest already claimed")
	ErrNotComplete      = errors.New("quest not complete")
	ErrLimitExceeded    = errors.New("quest ledger limit exceeded")
	ErrBadSnapshot      = errors.New("malformed quest ledger snapshot")
)

// Quest status values reported by QuestState.
const (
	QuestInactive  = "inactive"
	QuestActive    = "active"
	QuestCompleted = "completed"
)

// LedgerConfig carries the per-quest objective bound and the total quest
// bound. A non-positive value means no bound.
type LedgerConfig struct {
	MaxObjectivesPerQuest int
	MaxTrackedQuests      int
}

// ObjectiveSpec describes one objective of a quest.
type ObjectiveSpec struct {
	ObjectiveID string
	Target      int
}

// QuestSpec describes one quest and its ordered objectives.
type QuestSpec struct {
	QuestID    string
	RewardXP   int
	Objectives []ObjectiveSpec
}

// QuestState is a copy of one quest's observable progress.
type QuestState struct {
	QuestID     string
	Status      string
	Progress    []int
	Completed   bool
	Claimed     bool
	CompletedAt time.Time
}

// LedgerStats reports the current ledger occupancy.
type LedgerStats struct {
	Quests        int
	Active        int
	Completed     int
	Claimed       int
	AppliedEvents int
}

// QuestObjectiveLedger tracks objective progress, event de-duplication,
// completion and reward claiming for registered quests.
type QuestObjectiveLedger struct {
	cfg LedgerConfig
	now time.Time
	mu  sync.Mutex
}

// NewQuestObjectiveLedger builds an empty ledger with the given bounds.
func NewQuestObjectiveLedger(cfg LedgerConfig) *QuestObjectiveLedger {
	return &QuestObjectiveLedger{cfg: cfg}
}

// Config returns the bounds the ledger was built with.
func (l *QuestObjectiveLedger) Config() LedgerConfig {
	return l.cfg
}

// SetNow moves the module clock used for completion timestamps.
func (l *QuestObjectiveLedger) SetNow(now time.Time) {
	l.now = now
}

// RegisterQuest registers one quest and its ordered objectives.
func (l *QuestObjectiveLedger) RegisterQuest(spec QuestSpec) error {
	return errNotImplemented
}

// ApplyEvent applies one progress event to the currently unlocked objective.
func (l *QuestObjectiveLedger) ApplyEvent(questID, objectiveID, eventID string, amount int) (QuestState, error) {
	return QuestState{}, errNotImplemented
}

// Progress returns a copy of one quest's current state.
func (l *QuestObjectiveLedger) Progress(questID string) (QuestState, error) {
	return QuestState{}, errNotImplemented
}

// Claim pays the reward of a completed and unclaimed quest.
func (l *QuestObjectiveLedger) Claim(questID string) (int, error) {
	return 0, errNotImplemented
}

// ResetQuest clears progress, completion and event records of one quest.
func (l *QuestObjectiveLedger) ResetQuest(questID string) error {
	return errNotImplemented
}

// Stats reports quest counts and the number of accepted events.
func (l *QuestObjectiveLedger) Stats() LedgerStats {
	return LedgerStats{}
}

// Snapshot exports quest definitions, progress, event records and flags.
func (l *QuestObjectiveLedger) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole ledger state from a snapshot.
func (l *QuestObjectiveLedger) Restore(data []byte) error {
	return errNotImplemented
}
