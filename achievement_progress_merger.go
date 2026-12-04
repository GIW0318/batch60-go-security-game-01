package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while defining achievements and merging progress events.
var (
	ErrInvalidRequest     = errors.New("invalid request")
	ErrAchievementExists  = errors.New("achievement already defined")
	ErrAchievementUnknown = errors.New("achievement unknown")
	ErrStaleEvent         = errors.New("stale achievement event")
	ErrLimitExceeded      = errors.New("achievement merger limit exceeded")
	ErrBadSnapshot        = errors.New("malformed achievement snapshot")
)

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

// AchievementProgressMerger merges sequenced achievement progress events.
type AchievementProgressMerger struct {
	cfg MergerConfig
	now time.Time
	mu  sync.Mutex
}

// NewAchievementProgressMerger builds an empty merger with the given bound.
func NewAchievementProgressMerger(cfg MergerConfig) *AchievementProgressMerger {
	return &AchievementProgressMerger{cfg: cfg}
}

// Config returns the bounds the merger was built with.
func (m *AchievementProgressMerger) Config() MergerConfig {
	return m.cfg
}

// SetNow moves the module clock used for unlock timestamps.
func (m *AchievementProgressMerger) SetNow(now time.Time) {
	m.now = now
}

// DefineAchievement registers one achievement definition.
func (m *AchievementProgressMerger) DefineAchievement(def AchievementDef) error {
	return errNotImplemented
}

// Merge merges one sequenced progress event into its achievement.
func (m *AchievementProgressMerger) Merge(event MergeEvent) (AchievementState, error) {
	return AchievementState{}, errNotImplemented
}

// MergeBatch merges a batch of events as one atomic step.
func (m *AchievementProgressMerger) MergeBatch(events []MergeEvent) ([]AchievementState, error) {
	return nil, errNotImplemented
}

// State returns a copy of one achievement's current state.
func (m *AchievementProgressMerger) State(achievementID string) (AchievementState, error) {
	return AchievementState{}, errNotImplemented
}

// Unlocked returns every unlocked achievement ordered by identifier.
func (m *AchievementProgressMerger) Unlocked() []AchievementState {
	return nil
}

// Stats reports achievement counts and merge counters.
func (m *AchievementProgressMerger) Stats() MergerStats {
	return MergerStats{}
}

// Snapshot exports definitions, progress, sequence and unlock state.
func (m *AchievementProgressMerger) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole merger state from a snapshot.
func (m *AchievementProgressMerger) Restore(data []byte) error {
	return errNotImplemented
}
