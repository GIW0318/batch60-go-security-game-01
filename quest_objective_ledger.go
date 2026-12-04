package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"
)

const ledgerSnapshotVersion = 1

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
	cfg           LedgerConfig
	now           time.Time
	quests        map[string]*questRecord
	questOrder    []string
	appliedEvents int
	mu            sync.Mutex
}

type questRecord struct {
	spec        QuestSpec
	progress    []int
	status      string
	completed   bool
	claimed     bool
	completedAt time.Time
	events      []string
	eventIDs    map[string]struct{}
}

type ledgerSnapshot struct {
	Version       int             `json:"version"`
	Config        LedgerConfig    `json:"config"`
	Now           time.Time       `json:"now"`
	AppliedEvents int             `json:"appliedEvents"`
	Quests        []questSnapshot `json:"quests"`
}

type questSnapshot struct {
	QuestID     string          `json:"questID"`
	RewardXP    int             `json:"rewardXP"`
	Objectives  []ObjectiveSpec `json:"objectives"`
	Progress    []int           `json:"progress"`
	Status      string          `json:"status"`
	Completed   bool            `json:"completed"`
	Claimed     bool            `json:"claimed"`
	CompletedAt time.Time       `json:"completedAt"`
	Events      []string        `json:"events"`
}

// NewQuestObjectiveLedger builds an empty ledger with the given bounds.
func NewQuestObjectiveLedger(cfg LedgerConfig) *QuestObjectiveLedger {
	return &QuestObjectiveLedger{
		cfg:    cfg,
		quests: make(map[string]*questRecord),
	}
}

// Config returns the bounds the ledger was built with.
func (l *QuestObjectiveLedger) Config() LedgerConfig {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.cfg
}

// SetNow moves the module clock used for completion timestamps.
func (l *QuestObjectiveLedger) SetNow(now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.now = now
}

// RegisterQuest registers one quest and its ordered objectives.
func (l *QuestObjectiveLedger) RegisterQuest(spec QuestSpec) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if strings.TrimSpace(spec.QuestID) == "" {
		return ErrInvalidRequest
	}
	if _, exists := l.quests[spec.QuestID]; exists {
		return ErrQuestExists
	}
	if err := validateQuestSpec(spec); err != nil {
		return err
	}
	if l.cfg.MaxObjectivesPerQuest > 0 && len(spec.Objectives) > l.cfg.MaxObjectivesPerQuest {
		return ErrLimitExceeded
	}
	if l.cfg.MaxTrackedQuests > 0 && len(l.quests) >= l.cfg.MaxTrackedQuests {
		return ErrLimitExceeded
	}

	l.quests[spec.QuestID] = newQuestRecord(spec)
	l.questOrder = append(l.questOrder, spec.QuestID)
	return nil
}

// ApplyEvent applies one progress event to the currently unlocked objective.
func (l *QuestObjectiveLedger) ApplyEvent(questID, objectiveID, eventID string, amount int) (QuestState, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	rec, exists := l.quests[questID]
	if !exists {
		return QuestState{}, ErrQuestUnknown
	}
	objectiveIndex := objectiveIndex(rec.spec.Objectives, objectiveID)
	if objectiveIndex < 0 {
		return QuestState{}, ErrObjectiveUnknown
	}
	if strings.TrimSpace(eventID) == "" || amount <= 0 {
		return QuestState{}, ErrInvalidRequest
	}
	if _, replayed := rec.eventIDs[eventID]; replayed {
		return QuestState{}, ErrEventReplayed
	}
	if rec.completed {
		return QuestState{}, ErrQuestCompleted
	}

	next := nextUnfinishedObjective(rec)
	if next < 0 || objectiveIndex != next {
		return QuestState{}, ErrObjectiveLocked
	}

	remaining := rec.spec.Objectives[objectiveIndex].Target - rec.progress[objectiveIndex]
	if amount > remaining {
		amount = remaining
	}
	rec.progress[objectiveIndex] += amount
	rec.eventIDs[eventID] = struct{}{}
	rec.events = append(rec.events, eventID)
	l.appliedEvents++
	if rec.status == QuestInactive {
		rec.status = QuestActive
	}
	if allObjectivesComplete(rec) {
		rec.completed = true
		rec.status = QuestCompleted
		rec.completedAt = l.now
	}
	return copyQuestState(rec), nil
}

// Progress returns a copy of one quest's current state.
func (l *QuestObjectiveLedger) Progress(questID string) (QuestState, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	rec, exists := l.quests[questID]
	if !exists {
		return QuestState{}, ErrQuestUnknown
	}
	return copyQuestState(rec), nil
}

// Claim pays the reward of a completed and unclaimed quest.
func (l *QuestObjectiveLedger) Claim(questID string) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	rec, exists := l.quests[questID]
	if !exists {
		return 0, ErrQuestUnknown
	}
	if rec.claimed {
		return 0, ErrAlreadyClaimed
	}
	if !rec.completed {
		return 0, ErrNotComplete
	}
	rec.claimed = true
	return rec.spec.RewardXP, nil
}

// ResetQuest clears progress, completion and event records of one quest.
func (l *QuestObjectiveLedger) ResetQuest(questID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	rec, exists := l.quests[questID]
	if !exists {
		return ErrQuestUnknown
	}
	if rec.claimed {
		return ErrAlreadyClaimed
	}

	rec.progress = make([]int, len(rec.spec.Objectives))
	rec.status = QuestInactive
	rec.completed = false
	rec.completedAt = time.Time{}
	rec.events = nil
	rec.eventIDs = make(map[string]struct{})
	return nil
}

// Stats reports quest counts and the number of accepted events.
func (l *QuestObjectiveLedger) Stats() LedgerStats {
	l.mu.Lock()
	defer l.mu.Unlock()

	stats := LedgerStats{
		Quests:        len(l.quests),
		AppliedEvents: l.appliedEvents,
	}
	for _, rec := range l.quests {
		if rec.claimed {
			stats.Claimed++
		}
		if rec.completed {
			stats.Completed++
		} else if rec.status == QuestActive {
			stats.Active++
		}
	}
	return stats
}

// Snapshot exports quest definitions, progress, event records and flags.
func (l *QuestObjectiveLedger) Snapshot() ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	snapshot := ledgerSnapshot{
		Version:       ledgerSnapshotVersion,
		Config:        l.cfg,
		Now:           l.now,
		AppliedEvents: l.appliedEvents,
		Quests:        make([]questSnapshot, 0, len(l.questOrder)),
	}
	for _, questID := range l.questOrder {
		rec, exists := l.quests[questID]
		if !exists {
			continue
		}
		objectives := append([]ObjectiveSpec(nil), rec.spec.Objectives...)
		progress := append([]int(nil), rec.progress...)
		events := append([]string(nil), rec.events...)
		snapshot.Quests = append(snapshot.Quests, questSnapshot{
			QuestID:     rec.spec.QuestID,
			RewardXP:    rec.spec.RewardXP,
			Objectives:  objectives,
			Progress:    progress,
			Status:      rec.status,
			Completed:   rec.completed,
			Claimed:     rec.claimed,
			CompletedAt: rec.completedAt,
			Events:      events,
		})
	}
	return json.Marshal(snapshot)
}

// Restore replaces the whole ledger state from a snapshot.
func (l *QuestObjectiveLedger) Restore(data []byte) error {
	if len(bytes.TrimSpace(data)) == 0 {
		return ErrBadSnapshot
	}

	var snapshot ledgerSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Version != ledgerSnapshotVersion || snapshot.AppliedEvents < 0 {
		return ErrBadSnapshot
	}
	if snapshot.Config.MaxTrackedQuests > 0 && len(snapshot.Quests) > snapshot.Config.MaxTrackedQuests {
		return ErrBadSnapshot
	}

	quests := make(map[string]*questRecord, len(snapshot.Quests))
	order := make([]string, 0, len(snapshot.Quests))
	recordedEvents := 0
	for _, item := range snapshot.Quests {
		if _, exists := quests[item.QuestID]; exists {
			return ErrBadSnapshot
		}
		rec, err := restoreQuestRecord(item, snapshot.Config)
		if err != nil {
			return ErrBadSnapshot
		}
		quests[item.QuestID] = rec
		order = append(order, item.QuestID)
		recordedEvents += len(rec.events)
	}
	if recordedEvents > snapshot.AppliedEvents {
		return ErrBadSnapshot
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	l.cfg = snapshot.Config
	l.now = snapshot.Now
	l.quests = quests
	l.questOrder = order
	l.appliedEvents = snapshot.AppliedEvents
	return nil
}

func validateQuestSpec(spec QuestSpec) error {
	if strings.TrimSpace(spec.QuestID) == "" || len(spec.Objectives) == 0 {
		return ErrInvalidRequest
	}
	seen := make(map[string]struct{}, len(spec.Objectives))
	for _, objective := range spec.Objectives {
		if strings.TrimSpace(objective.ObjectiveID) == "" || objective.Target <= 0 {
			return ErrInvalidRequest
		}
		if _, exists := seen[objective.ObjectiveID]; exists {
			return ErrInvalidRequest
		}
		seen[objective.ObjectiveID] = struct{}{}
	}
	return nil
}

func newQuestRecord(spec QuestSpec) *questRecord {
	spec.Objectives = append([]ObjectiveSpec(nil), spec.Objectives...)
	return &questRecord{
		spec:     spec,
		progress: make([]int, len(spec.Objectives)),
		status:   QuestInactive,
		eventIDs: make(map[string]struct{}),
	}
}

func objectiveIndex(objectives []ObjectiveSpec, objectiveID string) int {
	for i, objective := range objectives {
		if objective.ObjectiveID == objectiveID {
			return i
		}
	}
	return -1
}

func nextUnfinishedObjective(rec *questRecord) int {
	for i, objective := range rec.spec.Objectives {
		if rec.progress[i] < objective.Target {
			return i
		}
	}
	return -1
}

func allObjectivesComplete(rec *questRecord) bool {
	return nextUnfinishedObjective(rec) < 0
}

func copyQuestState(rec *questRecord) QuestState {
	progress := append([]int(nil), rec.progress...)
	return QuestState{
		QuestID:     rec.spec.QuestID,
		Status:      rec.status,
		Progress:    progress,
		Completed:   rec.completed,
		Claimed:     rec.claimed,
		CompletedAt: rec.completedAt,
	}
}

func restoreQuestRecord(item questSnapshot, cfg LedgerConfig) (*questRecord, error) {
	spec := QuestSpec{
		QuestID:    item.QuestID,
		RewardXP:   item.RewardXP,
		Objectives: append([]ObjectiveSpec(nil), item.Objectives...),
	}
	if err := validateQuestSpec(spec); err != nil {
		return nil, err
	}
	if cfg.MaxObjectivesPerQuest > 0 && len(spec.Objectives) > cfg.MaxObjectivesPerQuest {
		return nil, ErrLimitExceeded
	}
	if len(item.Progress) != len(spec.Objectives) || len(item.Events) == 0 && item.Status == QuestActive {
		return nil, ErrBadSnapshot
	}

	rec := newQuestRecord(spec)
	for i, value := range item.Progress {
		if value < 0 || value > spec.Objectives[i].Target {
			return nil, ErrBadSnapshot
		}
		if i > 0 && value > 0 {
			for earlier := 0; earlier < i; earlier++ {
				if rec.progress[earlier] < spec.Objectives[earlier].Target {
					return nil, ErrBadSnapshot
				}
			}
		}
		rec.progress[i] = value
	}

	rec.status = item.Status
	rec.completed = item.Completed
	rec.claimed = item.Claimed
	rec.completedAt = item.CompletedAt
	rec.events = append([]string(nil), item.Events...)
	for _, eventID := range rec.events {
		if strings.TrimSpace(eventID) == "" {
			return nil, ErrBadSnapshot
		}
		if _, exists := rec.eventIDs[eventID]; exists {
			return nil, ErrBadSnapshot
		}
		rec.eventIDs[eventID] = struct{}{}
	}

	if !validQuestSnapshotState(rec) {
		return nil, ErrBadSnapshot
	}
	return rec, nil
}

func validQuestSnapshotState(rec *questRecord) bool {
	allComplete := allObjectivesComplete(rec)
	hasProgress := false
	for _, value := range rec.progress {
		if value > 0 {
			hasProgress = true
			break
		}
	}
	if rec.claimed && !rec.completed {
		return false
	}
	if rec.completed != allComplete || rec.status != questStatusFor(rec) {
		return false
	}
	if !rec.completed && !rec.completedAt.IsZero() {
		return false
	}
	if !hasProgress && (len(rec.events) > 0 || rec.status != QuestInactive) {
		return false
	}
	if hasProgress && len(rec.events) == 0 {
		return false
	}
	return true
}

func questStatusFor(rec *questRecord) string {
	if rec.completed {
		return QuestCompleted
	}
	if rec.status == QuestInactive && !hasQuestProgress(rec) {
		return QuestInactive
	}
	return QuestActive
}

func hasQuestProgress(rec *questRecord) bool {
	for _, value := range rec.progress {
		if value > 0 {
			return true
		}
	}
	return false
}
