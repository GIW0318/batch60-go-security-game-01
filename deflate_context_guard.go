package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while opening sessions and advancing compression context
// generations.
var (
	ErrInvalidConn            = errors.New("invalid connection")
	ErrSessionExists          = errors.New("session already exists")
	ErrSessionNotFound        = errors.New("session not found")
	ErrSessionBudget          = errors.New("session budget exhausted")
	ErrInvalidDirection       = errors.New("invalid direction")
	ErrDirectionNotNegotiated = errors.New("direction not negotiated")
	ErrContextBusy            = errors.New("context already has an open frame")
	ErrStaleToken             = errors.New("stale frame token")
	ErrBadSnapshot            = errors.New("malformed deflate session snapshot")
)

// Direction names one side of a connection.
type Direction string

// The two directions a session may negotiate.
const (
	DirectionClientToServer Direction = "client_to_server"
	DirectionServerToClient Direction = "server_to_client"
)

// DeflateConfig carries the upper bound on open sessions. A non-positive
// value means no bound.
type DeflateConfig struct {
	MaxSessions int
}

// FrameToken identifies one started compression frame.
type FrameToken struct {
	Token      string
	ConnID     string
	Direction  string
	Epoch      int
	Dictionary string
	Sequence   int
}

// SessionState is the current context state of one connection.
type SessionState struct {
	ConnID      string
	Negotiated  []string
	ClientEpoch int
	ServerEpoch int
	OpenFrames  int
	Committed   int
	Resets      int
}

// DeflateStats reports sessions and frame counters.
type DeflateStats struct {
	Sessions   int
	Frames     int
	Resets     int
	Rejected   int
	OpenFrames int
}

// DeflateContextGuard owns per-session compression context generations and
// only lets negotiated directions advance.
type DeflateContextGuard struct {
	cfg      DeflateConfig
	sessions map[string]*sessionState
	sequence int
	frames   int
	resets   int
	rejected int
	mu       sync.Mutex
}

type sessionState struct {
	negotiated  []string
	clientEpoch int
	serverEpoch int
	open        map[string]string
	committed   int
	resets      int
}

// NewDeflateContextGuard builds an empty guard with the given session bound.
func NewDeflateContextGuard(cfg DeflateConfig) *DeflateContextGuard {
	return &DeflateContextGuard{cfg: cfg, sessions: make(map[string]*sessionState)}
}

// Config returns the session bound the guard was built with.
func (g *DeflateContextGuard) Config() DeflateConfig {
	return g.cfg
}

// OpenSession registers one connection with its negotiated directions.
func (g *DeflateContextGuard) OpenSession(connID string, negotiated []string) error {
	return errNotImplemented
}

// CloseSession removes one session and invalidates its open frames.
func (g *DeflateContextGuard) CloseSession(connID string) error {
	return errNotImplemented
}

// BeginFrame opens one frame in a negotiated direction.
func (g *DeflateContextGuard) BeginFrame(connID string, direction string) (FrameToken, error) {
	return FrameToken{}, errNotImplemented
}

// CommitFrame commits one open frame and returns the direction generation it
// was built on.
func (g *DeflateContextGuard) CommitFrame(token string) (int, error) {
	return 0, errNotImplemented
}

// ResetContext starts a new generation for one negotiated direction.
func (g *DeflateContextGuard) ResetContext(connID string, direction string) (int, error) {
	return 0, errNotImplemented
}

// State reports one session.
func (g *DeflateContextGuard) State(connID string) (SessionState, bool) {
	return SessionState{}, false
}

// Stats reports session and frame counters.
func (g *DeflateContextGuard) Stats() DeflateStats {
	return DeflateStats{}
}

// Snapshot exports sessions, open frames, generations and counters.
func (g *DeflateContextGuard) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole guard state from a snapshot.
func (g *DeflateContextGuard) Restore(data []byte) error {
	return errNotImplemented
}
