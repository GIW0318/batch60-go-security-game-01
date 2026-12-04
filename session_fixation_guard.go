package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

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

// sessionSnapshot is the serialized form of the guard state.
type sessionSnapshot struct {
	Version   int           `json:"version"`
	Config    SessionConfig `json:"config"`
	Now       time.Time     `json:"now"`
	Sequence  uint64        `json:"sequence"`
	Sessions  []Session     `json:"sessions"`
	Logins    int           `json:"logins"`
	Rotations int           `json:"rotations"`
}

// SessionFixationGuard owns anonymous identifiers, their rotation at login
// and the single authenticated session kept per subject. All state changes
// happen under mu so login rotation and concurrent logins are atomic.
type SessionFixationGuard struct {
	cfg       SessionConfig
	now       time.Time
	mu        sync.Mutex
	sessions  map[string]Session
	sequence  uint64
	logins    int
	rotations int
}

// NewSessionFixationGuard builds an empty guard with the given bound.
func NewSessionFixationGuard(cfg SessionConfig) *SessionFixationGuard {
	return &SessionFixationGuard{
		cfg:      cfg,
		sessions: make(map[string]Session),
	}
}

// Config returns the limits the guard was built with.
func (g *SessionFixationGuard) Config() SessionConfig {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.cfg
}

// SetNow moves the module clock used for session timestamps.
func (g *SessionFixationGuard) SetNow(now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.now = now
}

// CreateAnonymous creates one new anonymous identifier.
func (g *SessionFixationGuard) CreateAnonymous() (Session, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.cfg.MaxAnonymousSessions > 0 {
		active := 0
		for _, rec := range g.sessions {
			if rec.State == SessionStateAnonymous {
				active++
			}
		}
		if active >= g.cfg.MaxAnonymousSessions {
			return Session{}, ErrAnonymousBudget
		}
	}

	session := Session{
		SessionID: g.nextIDLocked(),
		State:     SessionStateAnonymous,
		CreatedAt: g.now,
	}
	g.sessions[session.SessionID] = session
	return session, nil
}

// Login authenticates an anonymous identifier, retires it and returns the new
// authenticated identifier. The whole rotation, including superseding any
// prior authenticated session of the subject, is atomic.
func (g *SessionFixationGuard) Login(anonymousID, subjectID string) (Session, error) {
	if anonymousID == "" || strings.TrimSpace(subjectID) == "" {
		return Session{}, ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	anonymous, ok := g.sessions[anonymousID]
	if !ok {
		return Session{}, ErrSessionNotFound
	}
	if anonymous.State != SessionStateAnonymous {
		return Session{}, ErrSessionNotAnonymous
	}

	// A subject keeps at most one active authenticated session: revoke the
	// previous one before installing the new identifier.
	for id, rec := range g.sessions {
		if rec.State == SessionStateAuthenticated && rec.SubjectID == subjectID {
			rec.State = SessionStateRevoked
			rec.RevokedAt = g.now
			g.sessions[id] = rec
		}
	}

	anonymous.State = SessionStateRotated
	anonymous.RotatedAt = g.now
	g.sessions[anonymousID] = anonymous

	authenticated := Session{
		SessionID:       g.nextIDLocked(),
		SubjectID:       subjectID,
		State:           SessionStateAuthenticated,
		PreviousID:      anonymousID,
		CreatedAt:       g.now,
		AuthenticatedAt: g.now,
	}
	g.sessions[authenticated.SessionID] = authenticated
	g.logins++
	return authenticated, nil
}

// Use returns a session that is still active.
func (g *SessionFixationGuard) Use(sessionID string) (Session, error) {
	if sessionID == "" {
		return Session{}, ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	session, ok := g.sessions[sessionID]
	if !ok {
		return Session{}, ErrSessionNotFound
	}
	switch session.State {
	case SessionStateAnonymous, SessionStateAuthenticated:
		return session, nil
	default:
		return Session{}, ErrSessionInactive
	}
}

// Rotate replaces an authenticated identifier with a fresh one for the same
// subject. Only one concurrent rotation can win because the state transition
// runs atomically under the guard lock.
func (g *SessionFixationGuard) Rotate(sessionID string) (Session, error) {
	if sessionID == "" {
		return Session{}, ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	current, ok := g.sessions[sessionID]
	if !ok {
		return Session{}, ErrSessionNotFound
	}
	switch current.State {
	case SessionStateAuthenticated:
		// Continue with rotation below.
	case SessionStateAnonymous:
		return Session{}, ErrSessionNotAuthenticated
	default:
		return Session{}, ErrSessionInactive
	}

	current.State = SessionStateRotated
	current.RotatedAt = g.now
	g.sessions[sessionID] = current

	rotated := Session{
		SessionID:       g.nextIDLocked(),
		SubjectID:       current.SubjectID,
		State:           SessionStateAuthenticated,
		PreviousID:      sessionID,
		CreatedAt:       g.now,
		AuthenticatedAt: current.AuthenticatedAt,
	}
	g.sessions[rotated.SessionID] = rotated
	g.rotations++
	return rotated, nil
}

// Logout retires a session. Revoking an already revoked identifier is a
// no-op that reports success.
func (g *SessionFixationGuard) Logout(sessionID string) error {
	if sessionID == "" {
		return ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	session, ok := g.sessions[sessionID]
	if !ok {
		return ErrSessionNotFound
	}
	switch session.State {
	case SessionStateRevoked:
		return nil
	case SessionStateRotated:
		return ErrSessionInactive
	case SessionStateAnonymous, SessionStateAuthenticated:
		session.State = SessionStateRevoked
		session.RevokedAt = g.now
		g.sessions[sessionID] = session
		return nil
	default:
		return ErrSessionInactive
	}
}

// Lookup returns one stored session record.
func (g *SessionFixationGuard) Lookup(sessionID string) (Session, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	session, ok := g.sessions[sessionID]
	return session, ok
}

// ActiveFor returns the current authenticated session of one subject.
func (g *SessionFixationGuard) ActiveFor(subjectID string) (Session, bool) {
	if subjectID == "" {
		return Session{}, false
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	for _, rec := range g.sessions {
		if rec.State == SessionStateAuthenticated && rec.SubjectID == subjectID {
			return rec, true
		}
	}
	return Session{}, false
}

// Stats reports session states and counters.
func (g *SessionFixationGuard) Stats() SessionStats {
	g.mu.Lock()
	defer g.mu.Unlock()

	stats := SessionStats{
		Created:   len(g.sessions),
		Logins:    g.logins,
		Rotations: g.rotations,
	}
	subjects := make(map[string]struct{})
	for _, rec := range g.sessions {
		switch rec.State {
		case SessionStateAnonymous:
			stats.Anonymous++
		case SessionStateAuthenticated:
			stats.Authenticated++
		case SessionStateRotated:
			stats.Rotated++
		case SessionStateRevoked:
			stats.Revoked++
		}
		if rec.SubjectID != "" {
			subjects[rec.SubjectID] = struct{}{}
		}
	}
	stats.Subjects = len(subjects)
	return stats
}

// Snapshot exports session records, the identifier sequence and counters.
func (g *SessionFixationGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	sessions := make([]Session, 0, len(g.sessions))
	for _, rec := range g.sessions {
		sessions = append(sessions, rec)
	}
	snap := sessionSnapshot{
		Version:   1,
		Config:    g.cfg,
		Now:       g.now,
		Sequence:  g.sequence,
		Sessions:  sessions,
		Logins:    g.logins,
		Rotations: g.rotations,
	}
	data, err := json.Marshal(snap)
	if err != nil {
		return nil, fmt.Errorf("encode session snapshot: %w", err)
	}
	return data, nil
}

// Restore replaces the whole guard state from a snapshot. Malformed payloads
// leave the existing guard state untouched.
func (g *SessionFixationGuard) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snap sessionSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Version != 1 || snap.Sequence == 0 && len(snap.Sessions) > 0 {
		return ErrBadSnapshot
	}

	sessions := make(map[string]Session, len(snap.Sessions))
	for _, rec := range snap.Sessions {
		if rec.SessionID == "" || rec.State == "" {
			return ErrBadSnapshot
		}
		if _, exists := sessions[rec.SessionID]; exists {
			return ErrBadSnapshot
		}
		sessions[rec.SessionID] = rec
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.cfg = snap.Config
	g.now = snap.Now
	g.sequence = snap.Sequence
	g.sessions = sessions
	g.logins = snap.Logins
	g.rotations = snap.Rotations
	return nil
}

// nextIDLocked hands out deterministic, collision-free identifiers. The
// caller must hold mu.
func (g *SessionFixationGuard) nextIDLocked() string {
	g.sequence++
	return fmt.Sprintf("session-%d", g.sequence)
}
