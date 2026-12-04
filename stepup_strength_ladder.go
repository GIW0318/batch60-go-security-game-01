package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// Session status values kept by the ladder.
const (
	SessionStatusPending   = "pending"
	SessionStatusSatisfied = "satisfied"
	SessionStatusExpired   = "expired"
	SessionStatusRevoked   = "revoked"
)

// Errors reported while registering methods, setting policies and satisfying
// step-up requirements.
var (
	ErrInvalidRequest       = errors.New("invalid request")
	ErrMethodExists         = errors.New("authentication method already exists")
	ErrMethodUnknown        = errors.New("authentication method unknown")
	ErrPolicyUnknown        = errors.New("authentication policy unknown")
	ErrSessionExists        = errors.New("step-up session already exists")
	ErrSessionUnknown       = errors.New("step-up session unknown")
	ErrSessionRevoked       = errors.New("step-up session revoked")
	ErrInsufficientStrength = errors.New("authentication method below the policy minimum")
	ErrDowngrade            = errors.New("authentication method weaker than the current grant")
	ErrVersionConflict      = errors.New("version conflict")
	ErrBadSnapshot          = errors.New("malformed step-up snapshot")
)

// StepupConfig carries the strongest accepted method and the lifetime of one
// satisfaction grant.
type StepupConfig struct {
	MaxStrength int
	GrantTTL    time.Duration
}

// StepupMethod is one registered authentication method.
type StepupMethod struct {
	MethodID string
	Strength int
}

// StepupPolicy is one minimum-strength policy.
type StepupPolicy struct {
	PolicyID    string
	MinStrength int
	Revision    int
}

// StepupSession is one session that must satisfy a policy.
type StepupSession struct {
	SessionID   string
	PolicyID    string
	Status      string
	MethodID    string
	Strength    int
	Version     int
	SatisfiedAt time.Time
	ExpiresAt   time.Time
}

// StepupStats reports the current ladder occupancy.
type StepupStats struct {
	Methods   int
	Policies  int
	Sessions  int
	Pending   int
	Satisfied int
	Expired   int
	Revoked   int
}

// StepupStrengthLadder owns methods, minimum-strength policies and the
// sessions whose strength requirement they describe.
type StepupStrengthLadder struct {
	cfg StepupConfig
	now time.Time
	mu  sync.Mutex
}

// NewStepupStrengthLadder builds an empty ladder with the given limits.
func NewStepupStrengthLadder(cfg StepupConfig) *StepupStrengthLadder {
	return &StepupStrengthLadder{cfg: cfg}
}

// Config returns the limits the ladder was built with.
func (l *StepupStrengthLadder) Config() StepupConfig {
	return l.cfg
}

// SetNow moves the module clock used for grants and expiry checks.
func (l *StepupStrengthLadder) SetNow(now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.now = now
}

// RegisterMethod registers one authentication method with a fixed strength.
func (l *StepupStrengthLadder) RegisterMethod(methodID string, strength int) error {
	return errNotImplemented
}

// MethodStrength returns the strength of one method.
func (l *StepupStrengthLadder) MethodStrength(methodID string) (int, bool) {
	return 0, false
}

// AdjustPolicy creates one policy or changes its minimum strength.
func (l *StepupStrengthLadder) AdjustPolicy(policyID string, minStrength int) error {
	return errNotImplemented
}

// PolicyMin returns the current minimum strength of one policy.
func (l *StepupStrengthLadder) PolicyMin(policyID string) (int, bool) {
	return 0, false
}

// PolicyRevision returns the current revision of one policy.
func (l *StepupStrengthLadder) PolicyRevision(policyID string) int {
	return 0
}

// OpenSession creates one pending session bound to a policy.
func (l *StepupStrengthLadder) OpenSession(sessionID, policyID string) (StepupSession, error) {
	return StepupSession{}, errNotImplemented
}

// Satisfy presents one method for a session and records the grant when the
// method meets the policy minimum.
func (l *StepupStrengthLadder) Satisfy(sessionID, methodID string, version int) (StepupSession, error) {
	return StepupSession{}, errNotImplemented
}

// Check returns the current effective state of one session.
func (l *StepupStrengthLadder) Check(sessionID string) (StepupSession, bool) {
	return StepupSession{}, false
}

// Revoke permanently revokes one session. Revoking twice is accepted.
func (l *StepupStrengthLadder) Revoke(sessionID string) error {
	return errNotImplemented
}

// Stats reports method, policy and session counts by effective status.
func (l *StepupStrengthLadder) Stats() StepupStats {
	return StepupStats{}
}

// Snapshot exports methods, policies and sessions.
func (l *StepupStrengthLadder) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole ladder state from a snapshot.
func (l *StepupStrengthLadder) Restore(data []byte) error {
	return errNotImplemented
}
