package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while creating, rotating, using and retiring sessions.
var (
	ErrInvalidRequest          = errors.New("invalid request")
	ErrSessionNotFound         = errors.New("session not found")
	ErrSessionNotAnonymous     = errors.New("session is not anonymous")
	ErrSessionNotAuthenticated = errors.New("session is not authenticated")
	ErrSessionInactive         = errors.New("session is no longer active")
	ErrAnonymousBudget         = errors.New("anonymous session budget exhausted")
	ErrBadSnapshot             = errors.New("malformed session snapshot")
)

// SessionConfig carries the bound on active anonymous sessions. A
// non-positive value means no bound.
type SessionConfig struct {
	MaxAnonymousSessions int
}

// SessionState is the lifecycle position of one session identifier.
type SessionState string

const (
	// SessionStateAnonymous marks a pre-login identifier.
	SessionStateAnonymous SessionState = "anonymous"
	// SessionStateAuthenticated marks the live identifier after login.
	SessionStateAuthenticated SessionState = "authenticated"
	// SessionStateRotated marks an identifier replaced by login or rotation.
	SessionStateRotated SessionState = "rotated"
	// SessionStateRevoked marks an identifier retired by logout or
	// supersession.
	SessionStateRevoked SessionState = "revoked"
)

// Session is one session identifier record.
type Session struct {
	SessionID       string
	SubjectID       string
	State           SessionState
	PreviousID      string
	CreatedAt       time.Time
	AuthenticatedAt time.Time
	RotatedAt       time.Time
	RevokedAt       time.Time
}

// SessionStats reports session state occupancy.
type SessionStats struct {
	Anonymous     int
	Authenticated int
	Rotated       int
	Revoked       int
	Subjects      int
	Created       int
	Logins        int
	Rotations     int
}

// SessionFixationGuard owns anonymous identifiers, their rotation at login
// and the single authenticated session kept per subject.
type SessionFixationGuard struct {
	cfg SessionConfig
	now time.Time
	mu  sync.Mutex
}

// NewSessionFixationGuard builds an empty guard with the given bound.
func NewSessionFixationGuard(cfg SessionConfig) *SessionFixationGuard {
	return &SessionFixationGuard{cfg: cfg}
}

// Config returns the limits the guard was built with.
func (g *SessionFixationGuard) Config() SessionConfig {
	return g.cfg
}

// SetNow moves the module clock used for session timestamps.
func (g *SessionFixationGuard) SetNow(now time.Time) {
	g.now = now
}

// CreateAnonymous creates one new anonymous identifier.
func (g *SessionFixationGuard) CreateAnonymous() (Session, error) {
	return Session{}, errNotImplemented
}

// Login authenticates an anonymous identifier, retires it and returns the new
// authenticated identifier.
func (g *SessionFixationGuard) Login(anonymousID, subjectID string) (Session, error) {
	return Session{}, errNotImplemented
}

// Use returns a session that is still active.
func (g *SessionFixationGuard) Use(sessionID string) (Session, error) {
	return Session{}, errNotImplemented
}

// Rotate replaces an authenticated identifier with a fresh one for the same
// subject.
func (g *SessionFixationGuard) Rotate(sessionID string) (Session, error) {
	return Session{}, errNotImplemented
}

// Logout retires a session.
func (g *SessionFixationGuard) Logout(sessionID string) error {
	return errNotImplemented
}

// Lookup returns one stored session record.
func (g *SessionFixationGuard) Lookup(sessionID string) (Session, bool) {
	return Session{}, false
}

// ActiveFor returns the current authenticated session of one subject.
func (g *SessionFixationGuard) ActiveFor(subjectID string) (Session, bool) {
	return Session{}, false
}

// Stats reports session states and counters.
func (g *SessionFixationGuard) Stats() SessionStats {
	return SessionStats{}
}

// Snapshot exports session records, the identifier sequence and counters.
func (g *SessionFixationGuard) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole guard state from a snapshot.
func (g *SessionFixationGuard) Restore(data []byte) error {
	return errNotImplemented
}
