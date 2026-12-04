package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"
)

// Errors reported while tracking credentials and accepting or consuming time
// steps.
var (
	ErrInvalidRequest    = errors.New("invalid request")
	ErrCredentialUnknown = errors.New("credential unknown")
	ErrStepOutsideWindow = errors.New("step outside window")
	ErrStepFuture        = errors.New("step is in the future")
	ErrStepReplayed      = errors.New("step replayed")
	ErrStepNotAccepted   = errors.New("step not accepted")
	ErrStepConsumed      = errors.New("step already consumed")
	ErrBadSnapshot       = errors.New("malformed step snapshot")
)

// TotpConfig carries the step length and the accepted window around the
// current step.
type TotpConfig struct {
	StepDuration time.Duration
	WindowBefore int
	WindowAfter  int
}

// StepState is the lifecycle state of one accepted time step.
type StepState string

// Time step states.
const (
	StepAccepted StepState = "accepted"
	StepConsumed StepState = "consumed"
)

// StepRecord is one accepted time step of a credential.
type StepRecord struct {
	CredentialID string
	Step         int64
	State        StepState
	AcceptedAt   time.Time
	ConsumedAt   time.Time
}

// CredentialState reports the monotonic watermark and pending work of one
// credential.
type CredentialState struct {
	CredentialID string
	Watermark    int64
	Pending      int
	Consumed     int
}

// StepStats reports the current window occupancy.
type StepStats struct {
	Credentials   int
	Pending       int
	ConsumedSteps int
}

// initialWatermark stands for negative infinity: a credential that has never
// accepted a step only accepts steps strictly greater than this sentinel.
const initialWatermark int64 = math.MinInt64

const (
	snapshotKind    = "gsb/batch60-go-safety-auth-10/totp-step-window"
	snapshotVersion = 1
)

type credentialRecord struct {
	watermark int64
	pending   map[int64]StepRecord
	consumed  map[int64]bool
}

// TotpStepWindow owns per-credential time step windows and enforces that every
// step is accepted at most once and that anything at or below the monotonic
// watermark never succeeds.
type TotpStepWindow struct {
	cfg         TotpConfig
	now         time.Time
	mu          sync.Mutex
	credentials map[string]*credentialRecord
}

// NewTotpStepWindow builds an empty window with the given step length and
// window bounds. The configuration is stored verbatim and returned by Config.
// StepDuration must be positive and WindowBefore/WindowAfter non-negative.
func NewTotpStepWindow(cfg TotpConfig) *TotpStepWindow {
	return &TotpStepWindow{
		cfg:         cfg,
		credentials: make(map[string]*credentialRecord),
	}
}

// Config returns the step length and window bounds the window was built with.
func (t *TotpStepWindow) Config() TotpConfig {
	return t.cfg
}

// SetNow moves the module clock used to derive the current time step.
func (t *TotpStepWindow) SetNow(now time.Time) {
	t.mu.Lock()
	t.now = now
	t.mu.Unlock()
}

// clockLocked returns the clock value configured by SetNow, falling back to the
// wall clock when no fixed clock has been installed. Callers hold t.mu.
func (t *TotpStepWindow) clockLocked() time.Time {
	if t.now.IsZero() {
		return time.Now()
	}
	return t.now
}

// CurrentStep returns the time step of the current clock value: the Unix
// nanosecond timestamp divided by the configured step duration, truncated
// toward zero. For a fixed clock and step length the result is deterministic.
func (t *TotpStepWindow) CurrentStep() int64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.currentStepLocked()
}

func (t *TotpStepWindow) currentStepLocked() int64 {
	return t.clockLocked().UnixNano() / int64(t.cfg.StepDuration)
}

// normalizeCredentialID trims surrounding whitespace and rejects blank ids.
func normalizeCredentialID(credentialID string) (string, error) {
	id := strings.TrimSpace(credentialID)
	if id == "" {
		return "", ErrInvalidRequest
	}
	return id, nil
}

// Track registers a credential. Registering the same trimmed id again is a
// successful no-op.
func (t *TotpStepWindow) Track(credentialID string) error {
	id, err := normalizeCredentialID(credentialID)
	if err != nil {
		return err
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	if _, exists := t.credentials[id]; exists {
		return nil
	}
	t.credentials[id] = &credentialRecord{
		watermark: initialWatermark,
		pending:   make(map[int64]StepRecord),
		consumed:  make(map[int64]bool),
	}
	return nil
}

// Submit validates the step against the closed window and the credential's
// monotonic watermark, then atomically records the acceptance and advances the
// watermark. The window decision, watermark advance and acceptance record
// happen under one lock hold, so concurrent submissions of the same step have
// exactly one winner.
func (t *TotpStepWindow) Submit(credentialID string, step int64) (StepRecord, error) {
	id, err := normalizeCredentialID(credentialID)
	if err != nil {
		return StepRecord{}, err
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	cred, ok := t.credentials[id]
	if !ok {
		return StepRecord{}, ErrCredentialUnknown
	}

	current := t.currentStepLocked()
	lower := current - int64(t.cfg.WindowBefore)
	upper := current + int64(t.cfg.WindowAfter)

	// Fail closed on anything outside the accepted closed interval.
	if step < lower {
		return StepRecord{}, ErrStepOutsideWindow
	}
	if step > upper {
		return StepRecord{}, ErrStepFuture
	}

	// The watermark only moves forward on acceptance; equal or older steps
	// (including duplicates of accepted and consumed steps) are replays.
	if step <= cred.watermark {
		return StepRecord{}, ErrStepReplayed
	}
	if cred.pending[step] != (StepRecord{}) {
		return StepRecord{}, ErrStepReplayed
	}
	if cred.consumed[step] {
		return StepRecord{}, ErrStepReplayed
	}

	record := StepRecord{
		CredentialID: id,
		Step:         step,
		State:        StepAccepted,
		AcceptedAt:   t.clockLocked(),
	}
	cred.pending[step] = record
	cred.watermark = step
	return record, nil
}

// Verify consumes an accepted step that is still pending. It reports
// ErrStepNotAccepted when no acceptance record exists and ErrStepConsumed when
// the step was already consumed. Consuming does not move the watermark.
func (t *TotpStepWindow) Verify(credentialID string, step int64) (StepRecord, error) {
	id, err := normalizeCredentialID(credentialID)
	if err != nil {
		return StepRecord{}, err
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	cred, ok := t.credentials[id]
	if !ok {
		return StepRecord{}, ErrCredentialUnknown
	}

	record, accepted := cred.pending[step]
	if !accepted {
		if cred.consumed[step] {
			return StepRecord{}, ErrStepConsumed
		}
		return StepRecord{}, ErrStepNotAccepted
	}

	record.State = StepConsumed
	record.ConsumedAt = t.clockLocked()
	delete(cred.pending, step)
	cred.consumed[step] = true
	return record, nil
}

// Lookup reports the watermark, pending acceptance count and consumed count of
// one credential without changing state.
func (t *TotpStepWindow) Lookup(credentialID string) (CredentialState, bool) {
	id, err := normalizeCredentialID(credentialID)
	if err != nil {
		return CredentialState{}, false
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	cred, ok := t.credentials[id]
	if !ok {
		return CredentialState{}, false
	}
	return CredentialState{
		CredentialID: id,
		Watermark:    cred.watermark,
		Pending:      len(cred.pending),
		Consumed:     len(cred.consumed),
	}, true
}

// SweepExpired removes pending acceptances whose step has fallen strictly
// below the current window lower bound and returns the number removed. A
// repeated sweep returns zero.
func (t *TotpStepWindow) SweepExpired() int {
	t.mu.Lock()
	defer t.mu.Unlock()

	lower := t.currentStepLocked() - int64(t.cfg.WindowBefore)
	removed := 0
	for _, cred := range t.credentials {
		for step := range cred.pending {
			if step < lower {
				delete(cred.pending, step)
				removed++
			}
		}
	}
	return removed
}

// Stats returns aggregate credential, pending and consumed-step counts without
// changing state.
func (t *TotpStepWindow) Stats() StepStats {
	t.mu.Lock()
	defer t.mu.Unlock()

	stats := StepStats{Credentials: len(t.credentials)}
	for _, cred := range t.credentials {
		stats.Pending += len(cred.pending)
		stats.ConsumedSteps += len(cred.consumed)
	}
	return stats
}

type snapshotEnvelope struct {
	Kind        string               `json:"kind"`
	Version     int                  `json:"version"`
	Credentials []snapshotCredential `json:"credentials"`
}

type snapshotCredential struct {
	ID        string       `json:"id"`
	Watermark int64        `json:"watermark"`
	Pending   []StepRecord `json:"pending"`
	Consumed  []int64      `json:"consumed"`
}

// Snapshot serializes every credential's watermark, pending acceptance
// records and consumed step ids so the monotonic state survives a restart.
func (t *TotpStepWindow) Snapshot() ([]byte, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	env := snapshotEnvelope{Kind: snapshotKind, Version: snapshotVersion}
	ids := make([]string, 0, len(t.credentials))
	for id := range t.credentials {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	for _, id := range ids {
		cred := t.credentials[id]
		entry := snapshotCredential{ID: id, Watermark: cred.watermark}

		pendingSteps := make([]int64, 0, len(cred.pending))
		for step := range cred.pending {
			pendingSteps = append(pendingSteps, step)
		}
		sort.Slice(pendingSteps, func(i, j int) bool { return pendingSteps[i] < pendingSteps[j] })
		for _, step := range pendingSteps {
			entry.Pending = append(entry.Pending, cred.pending[step])
		}

		consumedSteps := make([]int64, 0, len(cred.consumed))
		for step := range cred.consumed {
			consumedSteps = append(consumedSteps, step)
		}
		sort.Slice(consumedSteps, func(i, j int) bool { return consumedSteps[i] < consumedSteps[j] })
		entry.Consumed = consumedSteps

		env.Credentials = append(env.Credentials, entry)
	}

	data, err := json.MarshalIndent(env, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal totp step window snapshot: %w", err)
	}
	return data, nil
}

// Restore replaces the whole window state from a Snapshot payload. The payload
// is decoded and validated into a brand-new state tree before the live state
// is swapped, so an empty, malformed or unrecognized payload returns
// ErrBadSnapshot and leaves the existing window unchanged.
func (t *TotpStepWindow) Restore(data []byte) error {
	if len(strings.TrimSpace(string(data))) == 0 {
		return ErrBadSnapshot
	}

	var env snapshotEnvelope
	if err := json.Unmarshal(data, &env); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	if env.Kind != snapshotKind || env.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	restored := make(map[string]*credentialRecord, len(env.Credentials))
	for _, entry := range env.Credentials {
		id := strings.TrimSpace(entry.ID)
		if id == "" {
			return ErrBadSnapshot
		}
		if _, duplicate := restored[id]; duplicate {
			return ErrBadSnapshot
		}

		cred := &credentialRecord{
			watermark: entry.Watermark,
			pending:   make(map[int64]StepRecord, len(entry.Pending)),
			consumed:  make(map[int64]bool, len(entry.Consumed)),
		}
		for _, record := range entry.Pending {
			record.CredentialID = id
			record.State = StepAccepted
			cred.pending[record.Step] = record
		}
		for _, step := range entry.Consumed {
			cred.consumed[step] = true
		}
		restored[id] = cred
	}

	t.mu.Lock()
	t.credentials = restored
	t.mu.Unlock()
	return nil
}
