package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"sort"
	"strings"
	"sync"
	"time"
)

// Errors reported while defining achievements and merging progress events.
var (
	ErrInvalidRequest     = errors.New("invalid request")
	ErrAchievementExists  = errors.New("achievement already defined")
	ErrAchievementUnknown = errors.New("achievement unknown")
	ErrStaleEvent         = errors.New("stale achievement event")
	ErrLimitExceeded      = errors.New("achievement merger limit exceeded")
	ErrBadSnapshot        = errors.New("malformed achievement snapshot")
)

const snapshotVersion = 1

// MergerConfig carries the bound on defined achievements. A non-positive
// value means no bound.
type MergerConfig struct {
	MaxAchievements int
}

// AchievementDef describes one achievement.
type AchievementDef struct {
	AchievementID string
	Target        int
	RewardXP      int
}

// MergeEvent is one progress report carrying a per-achievement sequence.
type MergeEvent struct {
	EventID       string
	AchievementID string
	Seq           int64
	Amount        int
}

// AchievementState is a copy of one achievement's observable progress.
type AchievementState struct {
	AchievementID string
	Progress      int
	LastSeq       int64
	MergedEvents  int
	Unlocked      bool
	UnlockedAt    time.Time
}

// MergerStats reports defined, unlocked and merged counters.
type MergerStats struct {
	Achievements  int
	Unlocked      int
	MergedEvents  int
	IgnoredEvents int
}

type achievementRecord struct {
	AchievementID string
	Target        int
	RewardXP      int
	Progress      int
	LastSeq       int64
	MergedEvents  int
	Unlocked      bool
	UnlockedAt    time.Time
}

func (r *achievementRecord) state() AchievementState {
	return AchievementState{
		AchievementID: r.AchievementID,
		Progress:      r.Progress,
		LastSeq:       r.LastSeq,
		MergedEvents:  r.MergedEvents,
		Unlocked:      r.Unlocked,
		UnlockedAt:    r.UnlockedAt,
	}
}

type snapshotAchievement struct {
	AchievementID string    `json:"achievement_id"`
	Target        int       `json:"target"`
	RewardXP      int       `json:"reward_xp"`
	Progress      int       `json:"progress"`
	LastSeq       int64     `json:"last_seq"`
	MergedEvents  int       `json:"merged_events"`
	Unlocked      bool      `json:"unlocked"`
	UnlockedAt    time.Time `json:"unlocked_at"`
}

type snapshotDocument struct {
	Version       int                   `json:"version"`
	Config        MergerConfig          `json:"config"`
	Now           time.Time             `json:"now"`
	Achievements  []snapshotAchievement `json:"achievements"`
	MergedEvents  int                   `json:"merged_events"`
	IgnoredEvents int                   `json:"ignored_events"`
}

// AchievementProgressMerger merges sequenced achievement progress events.
type AchievementProgressMerger struct {
	cfg           MergerConfig
	now           time.Time
	mu            sync.Mutex
	achievements  map[string]*achievementRecord
	mergedEvents  int
	ignoredEvents int
}

// NewAchievementProgressMerger builds an empty merger with the given bound.
func NewAchievementProgressMerger(cfg MergerConfig) *AchievementProgressMerger {
	return &AchievementProgressMerger{
		cfg:          cfg,
		achievements: make(map[string]*achievementRecord),
	}
}

// Config returns the bounds the merger was built with.
func (m *AchievementProgressMerger) Config() MergerConfig {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cfg
}

// SetNow moves the module clock used for unlock timestamps.
func (m *AchievementProgressMerger) SetNow(now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.now = now
}

// DefineAchievement registers one achievement definition.
func (m *AchievementProgressMerger) DefineAchievement(def AchievementDef) error {
	if !nonBlank(def.AchievementID) || def.Target <= 0 || def.RewardXP < 0 {
		return ErrInvalidRequest
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.achievements[def.AchievementID]; ok {
		return ErrAchievementExists
	}
	if m.cfg.MaxAchievements > 0 && len(m.achievements) >= m.cfg.MaxAchievements {
		return ErrLimitExceeded
	}

	m.achievements[def.AchievementID] = &achievementRecord{
		AchievementID: def.AchievementID,
		Target:        def.Target,
		RewardXP:      def.RewardXP,
	}
	return nil
}

// Merge merges one sequenced progress event into its achievement.
func (m *AchievementProgressMerger) Merge(event MergeEvent) (AchievementState, error) {
	if err := validateEvent(event); err != nil {
		return AchievementState{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	record, ok := m.achievements[event.AchievementID]
	if !ok {
		return AchievementState{}, ErrAchievementUnknown
	}
	if err := mergeIntoRecord(record, event, m.now); err != nil {
		if errors.Is(err, ErrStaleEvent) {
			m.ignoredEvents++
		}
		return AchievementState{}, err
	}
	m.mergedEvents++
	return record.state(), nil
}

// MergeBatch merges a batch of events as one atomic step.
func (m *AchievementProgressMerger) MergeBatch(events []MergeEvent) ([]AchievementState, error) {
	for _, event := range events {
		if err := validateEvent(event); err != nil {
			return nil, err
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	for _, event := range events {
		if _, ok := m.achievements[event.AchievementID]; !ok {
			return nil, ErrAchievementUnknown
		}
	}

	if len(events) == 0 {
		return []AchievementState{}, nil
	}

	working := make(map[string]*achievementRecord, len(m.achievements))
	for id, record := range m.achievements {
		cloned := *record
		working[id] = &cloned
	}

	mergedEvents := m.mergedEvents
	affected := make(map[string]struct{})
	for _, event := range events {
		if err := mergeIntoRecord(working[event.AchievementID], event, m.now); err != nil {
			return nil, err
		}
		mergedEvents++
		affected[event.AchievementID] = struct{}{}
	}

	m.achievements = working
	m.mergedEvents = mergedEvents

	ids := make([]string, 0, len(affected))
	for id := range affected {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	states := make([]AchievementState, 0, len(ids))
	for _, id := range ids {
		states = append(states, m.achievements[id].state())
	}
	return states, nil
}

// State returns a copy of one achievement's current state.
func (m *AchievementProgressMerger) State(achievementID string) (AchievementState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	record, ok := m.achievements[achievementID]
	if !ok {
		return AchievementState{}, ErrAchievementUnknown
	}
	return record.state(), nil
}

// Unlocked returns every unlocked achievement ordered by identifier.
func (m *AchievementProgressMerger) Unlocked() []AchievementState {
	m.mu.Lock()
	defer m.mu.Unlock()

	ids := make([]string, 0)
	for id, record := range m.achievements {
		if record.Unlocked {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)

	states := make([]AchievementState, 0, len(ids))
	for _, id := range ids {
		states = append(states, m.achievements[id].state())
	}
	return states
}

// Stats reports achievement counts and merge counters.
func (m *AchievementProgressMerger) Stats() MergerStats {
	m.mu.Lock()
	defer m.mu.Unlock()

	unlocked := 0
	for _, record := range m.achievements {
		if record.Unlocked {
			unlocked++
		}
	}
	return MergerStats{
		Achievements:  len(m.achievements),
		Unlocked:      unlocked,
		MergedEvents:  m.mergedEvents,
		IgnoredEvents: m.ignoredEvents,
	}
}

// Snapshot exports definitions, progress, sequence and unlock state.
func (m *AchievementProgressMerger) Snapshot() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	ids := make([]string, 0, len(m.achievements))
	for id := range m.achievements {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	achievements := make([]snapshotAchievement, 0, len(ids))
	for _, id := range ids {
		record := m.achievements[id]
		achievements = append(achievements, snapshotAchievement{
			AchievementID: record.AchievementID,
			Target:        record.Target,
			RewardXP:      record.RewardXP,
			Progress:      record.Progress,
			LastSeq:       record.LastSeq,
			MergedEvents:  record.MergedEvents,
			Unlocked:      record.Unlocked,
			UnlockedAt:    record.UnlockedAt,
		})
	}

	document := snapshotDocument{
		Version:       snapshotVersion,
		Config:        m.cfg,
		Now:           m.now,
		Achievements:  achievements,
		MergedEvents:  m.mergedEvents,
		IgnoredEvents: m.ignoredEvents,
	}
	data, err := json.Marshal(document)
	if err != nil {
		return nil, ErrBadSnapshot
	}
	return data, nil
}

// Restore replaces the whole merger state from a snapshot.
func (m *AchievementProgressMerger) Restore(data []byte) error {
	if len(bytes.TrimSpace(data)) == 0 {
		return ErrBadSnapshot
	}

	var document snapshotDocument
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&document); err != nil {
		return ErrBadSnapshot
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return ErrBadSnapshot
	}
	if document.Version != snapshotVersion || document.Achievements == nil || document.MergedEvents < 0 || document.IgnoredEvents < 0 {
		return ErrBadSnapshot
	}

	restored := make(map[string]*achievementRecord, len(document.Achievements))
	totalMerged := 0
	for _, entry := range document.Achievements {
		if !nonBlank(entry.AchievementID) || entry.Target <= 0 || entry.RewardXP < 0 {
			return ErrBadSnapshot
		}
		if _, ok := restored[entry.AchievementID]; ok {
			return ErrBadSnapshot
		}
		if entry.Progress < 0 || entry.Progress > entry.Target || entry.LastSeq < 0 || entry.MergedEvents < 0 {
			return ErrBadSnapshot
		}
		if entry.MergedEvents == 0 && entry.LastSeq != 0 {
			return ErrBadSnapshot
		}
		if entry.MergedEvents > 0 && entry.LastSeq < 1 {
			return ErrBadSnapshot
		}
		if entry.Progress > 0 && entry.MergedEvents == 0 {
			return ErrBadSnapshot
		}
		if entry.Progress == 0 && entry.MergedEvents > 0 {
			return ErrBadSnapshot
		}
		if entry.Unlocked {
			if entry.Progress != entry.Target {
				return ErrBadSnapshot
			}
		} else if entry.Progress == entry.Target || !entry.UnlockedAt.IsZero() {
			return ErrBadSnapshot
		}
		if entry.MergedEvents > document.MergedEvents {
			return ErrBadSnapshot
		}
		if entry.MergedEvents > 0 && totalMerged > math.MaxInt-entry.MergedEvents {
			return ErrBadSnapshot
		}
		totalMerged += entry.MergedEvents
		restored[entry.AchievementID] = &achievementRecord{
			AchievementID: entry.AchievementID,
			Target:        entry.Target,
			RewardXP:      entry.RewardXP,
			Progress:      entry.Progress,
			LastSeq:       entry.LastSeq,
			MergedEvents:  entry.MergedEvents,
			Unlocked:      entry.Unlocked,
			UnlockedAt:    entry.UnlockedAt,
		}
	}
	if totalMerged != document.MergedEvents {
		return ErrBadSnapshot
	}
	if document.Config.MaxAchievements > 0 && len(restored) > document.Config.MaxAchievements {
		return ErrBadSnapshot
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.cfg = document.Config
	m.now = document.Now
	m.achievements = restored
	m.mergedEvents = document.MergedEvents
	m.ignoredEvents = document.IgnoredEvents
	return nil
}

func validateEvent(event MergeEvent) error {
	if !nonBlank(event.EventID) || !nonBlank(event.AchievementID) || event.Seq < 1 || event.Amount <= 0 {
		return ErrInvalidRequest
	}
	return nil
}

func nonBlank(value string) bool {
	return strings.TrimSpace(value) != ""
}

func mergeIntoRecord(record *achievementRecord, event MergeEvent, now time.Time) error {
	if event.Seq <= record.LastSeq {
		return ErrStaleEvent
	}

	remaining := record.Target - record.Progress
	if event.Amount > remaining {
		record.Progress = record.Target
	} else {
		record.Progress += event.Amount
	}
	if record.Progress == record.Target && !record.Unlocked {
		record.Unlocked = true
		record.UnlockedAt = now
	}
	record.LastSeq = event.Seq
	record.MergedEvents++
	return nil
}
