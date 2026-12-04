package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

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

type credentialRecord struct {
	watermark int64
	pending   map[int64]StepRecord
	consumed  map[int64]bool
}

// TotpStepWindow owns per-credential time step windows and enforces that every
// step is accepted at most once and below the monotonic watermark never
// succeeds.
type TotpStepWindow struct {
	cfg         TotpConfig
	now         time.Time
	mu          sync.Mutex
	credentials map[string]*credentialRecord
}

// NewTotpStepWindow builds an empty window with the given step length and
// window bounds.
func NewTotpStepWindow(cfg TotpConfig) *TotpStepWindow {
	return &TotpStepWindow{cfg: cfg, credentials: make(map[string]*credentialRecord)}
}

// Config returns the step length and window bounds the window was built with.
func (t *TotpStepWindow) Config() TotpConfig {
	return t.cfg
}

// SetNow moves the module clock used to derive the current time step.
func (t *TotpStepWindow) SetNow(now time.Time) {
	t.now = now
}

// CurrentStep returns the time step of the current clock value.
func (t *TotpStepWindow) CurrentStep() int64 {
	return 0
}

// Track registers a credential with an initial watermark.
func (t *TotpStepWindow) Track(credentialID string) error {
	return errNotImplemented
}

// Submit accepts one time step inside the window above the watermark.
func (t *TotpStepWindow) Submit(credentialID string, step int64) (StepRecord, error) {
	return StepRecord{}, errNotImplemented
}

// Verify consumes one accepted time step.
func (t *TotpStepWindow) Verify(credentialID string, step int64) (StepRecord, error) {
	return StepRecord{}, errNotImplemented
}

// Lookup returns the watermark and pending counts of one credential.
func (t *TotpStepWindow) Lookup(credentialID string) (CredentialState, bool) {
	return CredentialState{}, false
}

// SweepExpired drops accepted steps that fell below the window lower bound.
func (t *TotpStepWindow) SweepExpired() int {
	return 0
}

// Stats reports credentials, pending acceptances and consumed steps.
func (t *TotpStepWindow) Stats() StepStats {
	return StepStats{}
}

// Snapshot exports watermarks, pending acceptances and consumed steps.
func (t *TotpStepWindow) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole window state from a snapshot.
func (t *TotpStepWindow) Restore(data []byte) error {
	return errNotImplemented
}
