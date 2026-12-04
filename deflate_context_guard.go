package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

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
	open     map[string]*openFrame
	sequence int
	frames   int
	resets   int
	rejected int
	mu       sync.Mutex
}

type directionContext struct {
	epoch      int
	dictionary string
	openToken  string
}

type sessionState struct {
	negotiated []string
	directions map[string]*directionContext
	committed  int
	resets     int
}

type openFrame struct {
	connID    string
	direction string
	epoch     int
	sequence  int
}

const snapshotKind = "deflate-context-guard/v1"

type snapshot struct {
	Kind     string            `json:"kind"`
	Config   DeflateConfig     `json:"config"`
	Sequence int               `json:"sequence"`
	Frames   int               `json:"frames"`
	Resets   int               `json:"resets"`
	Rejected int               `json:"rejected"`
	Sessions []snapshotSession `json:"sessions"`
}

type snapshotSession struct {
	ConnID     string          `json:"conn_id"`
	Negotiated []string        `json:"negotiated"`
	Epochs     map[string]int  `json:"epochs"`
	Committed  int             `json:"committed"`
	Resets     int             `json:"resets"`
	OpenFrames []snapshotFrame `json:"open_frames"`
}

type snapshotFrame struct {
	Token     string `json:"token"`
	Direction string `json:"direction"`
	Epoch     int    `json:"epoch"`
	Sequence  int    `json:"sequence"`
}

func validDirection(direction string) bool {
	return direction == string(DirectionClientToServer) || direction == string(DirectionServerToClient)
}

func normalizeNegotiated(negotiated []string) ([]string, error) {
	if len(negotiated) == 0 {
		return nil, ErrInvalidDirection
	}
	seen := make(map[string]bool, len(negotiated))
	for _, direction := range negotiated {
		if !validDirection(direction) || seen[direction] {
			return nil, ErrInvalidDirection
		}
		seen[direction] = true
	}
	dirs := make([]string, 0, len(seen))
	for direction := range seen {
		dirs = append(dirs, direction)
	}
	sort.Strings(dirs)
	return dirs, nil
}

func dictionaryFor(connID, direction string, epoch int) string {
	return fmt.Sprintf("dict:%s:%s:%d", connID, direction, epoch)
}

// NewDeflateContextGuard builds an empty guard with the given session bound.
func NewDeflateContextGuard(cfg DeflateConfig) *DeflateContextGuard {
	return &DeflateContextGuard{
		cfg:      cfg,
		sessions: make(map[string]*sessionState),
		open:     make(map[string]*openFrame),
	}
}

// Config returns the session bound the guard was built with.
func (g *DeflateContextGuard) Config() DeflateConfig {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.cfg
}

// OpenSession registers one connection with its negotiated directions.
func (g *DeflateContextGuard) OpenSession(connID string, negotiated []string) error {
	if strings.TrimSpace(connID) == "" {
		return ErrInvalidConn
	}
	dirs, err := normalizeNegotiated(negotiated)
	if err != nil {
		return err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.sessions[connID]; ok {
		return ErrSessionExists
	}
	if g.cfg.MaxSessions > 0 && len(g.sessions) >= g.cfg.MaxSessions {
		return ErrSessionBudget
	}
	sess := &sessionState{
		negotiated: dirs,
		directions: make(map[string]*directionContext, len(dirs)),
	}
	for _, direction := range dirs {
		sess.directions[direction] = &directionContext{
			epoch:      0,
			dictionary: dictionaryFor(connID, direction, 0),
		}
	}
	g.sessions[connID] = sess
	return nil
}

// CloseSession removes one session and invalidates its open frames.
func (g *DeflateContextGuard) CloseSession(connID string) error {
	if strings.TrimSpace(connID) == "" {
		return ErrInvalidConn
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	sess, ok := g.sessions[connID]
	if !ok {
		return ErrSessionNotFound
	}
	for _, dc := range sess.directions {
		if dc.openToken != "" {
			delete(g.open, dc.openToken)
		}
	}
	delete(g.sessions, connID)
	return nil
}

// BeginFrame opens one frame in a negotiated direction.
func (g *DeflateContextGuard) BeginFrame(connID string, direction string) (FrameToken, error) {
	if strings.TrimSpace(connID) == "" {
		return FrameToken{}, ErrInvalidConn
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	sess, ok := g.sessions[connID]
	if !ok {
		return FrameToken{}, ErrSessionNotFound
	}
	if !validDirection(direction) {
		return FrameToken{}, ErrInvalidDirection
	}
	dc, ok := sess.directions[direction]
	if !ok {
		return FrameToken{}, ErrDirectionNotNegotiated
	}
	if dc.openToken != "" {
		return FrameToken{}, ErrContextBusy
	}
	g.sequence++
	token := fmt.Sprintf("frame:%s:%s:%d", connID, direction, g.sequence)
	dc.openToken = token
	g.open[token] = &openFrame{
		connID:    connID,
		direction: direction,
		epoch:     dc.epoch,
		sequence:  g.sequence,
	}
	return FrameToken{
		Token:      token,
		ConnID:     connID,
		Direction:  direction,
		Epoch:      dc.epoch,
		Dictionary: dc.dictionary,
		Sequence:   g.sequence,
	}, nil
}

// CommitFrame commits one open frame and returns the direction generation it
// was built on.
func (g *DeflateContextGuard) CommitFrame(token string) (int, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	frame, ok := g.open[token]
	if !ok {
		g.rejected++
		return 0, ErrStaleToken
	}
	sess, ok := g.sessions[frame.connID]
	if !ok {
		delete(g.open, token)
		g.rejected++
		return 0, ErrStaleToken
	}
	dc, ok := sess.directions[frame.direction]
	if !ok || dc.openToken != token || dc.epoch != frame.epoch {
		g.rejected++
		return 0, ErrStaleToken
	}
	delete(g.open, token)
	dc.openToken = ""
	sess.committed++
	g.frames++
	return frame.epoch, nil
}

// ResetContext starts a new generation for one negotiated direction.
func (g *DeflateContextGuard) ResetContext(connID string, direction string) (int, error) {
	if strings.TrimSpace(connID) == "" {
		return 0, ErrInvalidConn
	}
	if !validDirection(direction) {
		return 0, ErrInvalidDirection
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	sess, ok := g.sessions[connID]
	if !ok {
		return 0, ErrSessionNotFound
	}
	dc, ok := sess.directions[direction]
	if !ok {
		return 0, ErrDirectionNotNegotiated
	}
	if dc.openToken != "" {
		return 0, ErrContextBusy
	}
	dc.epoch++
	dc.dictionary = dictionaryFor(connID, direction, dc.epoch)
	sess.resets++
	g.resets++
	return dc.epoch, nil
}

// State reports one session.
func (g *DeflateContextGuard) State(connID string) (SessionState, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	sess, ok := g.sessions[connID]
	if !ok {
		return SessionState{}, false
	}
	state := SessionState{
		ConnID:     connID,
		Negotiated: append([]string(nil), sess.negotiated...),
		Committed:  sess.committed,
		Resets:     sess.resets,
	}
	if dc, ok := sess.directions[string(DirectionClientToServer)]; ok {
		state.ClientEpoch = dc.epoch
		if dc.openToken != "" {
			state.OpenFrames++
		}
	}
	if dc, ok := sess.directions[string(DirectionServerToClient)]; ok {
		state.ServerEpoch = dc.epoch
		if dc.openToken != "" {
			state.OpenFrames++
		}
	}
	return state, true
}

// Stats reports session and frame counters.
func (g *DeflateContextGuard) Stats() DeflateStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	return DeflateStats{
		Sessions:   len(g.sessions),
		Frames:     g.frames,
		Resets:     g.resets,
		Rejected:   g.rejected,
		OpenFrames: len(g.open),
	}
}

// Snapshot exports sessions, open frames, generations and counters.
func (g *DeflateContextGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	snap := snapshot{
		Kind:     snapshotKind,
		Config:   g.cfg,
		Sequence: g.sequence,
		Frames:   g.frames,
		Resets:   g.resets,
		Rejected: g.rejected,
	}
	for connID, sess := range g.sessions {
		entry := snapshotSession{
			ConnID:     connID,
			Negotiated: append([]string(nil), sess.negotiated...),
			Epochs:     make(map[string]int, len(sess.directions)),
			Committed:  sess.committed,
			Resets:     sess.resets,
		}
		for direction, dc := range sess.directions {
			entry.Epochs[direction] = dc.epoch
			if dc.openToken != "" {
				frame := g.open[dc.openToken]
				entry.OpenFrames = append(entry.OpenFrames, snapshotFrame{
					Token:     dc.openToken,
					Direction: direction,
					Epoch:     dc.epoch,
					Sequence:  frame.sequence,
				})
			}
		}
		sort.Slice(entry.OpenFrames, func(i, j int) bool {
			return entry.OpenFrames[i].Sequence < entry.OpenFrames[j].Sequence
		})
		snap.Sessions = append(snap.Sessions, entry)
	}
	sort.Slice(snap.Sessions, func(i, j int) bool {
		return snap.Sessions[i].ConnID < snap.Sessions[j].ConnID
	})
	return json.Marshal(snap)
}

// Restore replaces the whole guard state from a snapshot.
func (g *DeflateContextGuard) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var snap snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Kind != snapshotKind {
		return ErrBadSnapshot
	}
	sessions := make(map[string]*sessionState, len(snap.Sessions))
	open := make(map[string]*openFrame)
	maxSequence := snap.Sequence
	for _, entry := range snap.Sessions {
		if strings.TrimSpace(entry.ConnID) == "" || entry.Committed < 0 || entry.Resets < 0 {
			return ErrBadSnapshot
		}
		if _, dup := sessions[entry.ConnID]; dup {
			return ErrBadSnapshot
		}
		dirs, err := normalizeNegotiated(entry.Negotiated)
		if err != nil {
			return ErrBadSnapshot
		}
		sess := &sessionState{
			negotiated: dirs,
			directions: make(map[string]*directionContext, len(dirs)),
			committed:  entry.Committed,
			resets:     entry.Resets,
		}
		for _, direction := range dirs {
			epoch, ok := entry.Epochs[direction]
			if !ok || epoch < 0 {
				return ErrBadSnapshot
			}
			sess.directions[direction] = &directionContext{
				epoch:      epoch,
				dictionary: dictionaryFor(entry.ConnID, direction, epoch),
			}
		}
		for _, frame := range entry.OpenFrames {
			if frame.Token == "" || frame.Sequence <= 0 {
				return ErrBadSnapshot
			}
			dc, ok := sess.directions[frame.Direction]
			if !ok || dc.openToken != "" || frame.Epoch != dc.epoch {
				return ErrBadSnapshot
			}
			if _, dup := open[frame.Token]; dup {
				return ErrBadSnapshot
			}
			dc.openToken = frame.Token
			open[frame.Token] = &openFrame{
				connID:    entry.ConnID,
				direction: frame.Direction,
				epoch:     frame.Epoch,
				sequence:  frame.Sequence,
			}
			if frame.Sequence > maxSequence {
				maxSequence = frame.Sequence
			}
		}
		sessions[entry.ConnID] = sess
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.cfg = snap.Config
	g.sessions = sessions
	g.open = open
	g.sequence = maxSequence
	g.frames = snap.Frames
	g.resets = snap.Resets
	g.rejected = snap.Rejected
	return nil
}
