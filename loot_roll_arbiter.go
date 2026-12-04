package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while opening roll sessions, recording rolls and settling.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrSessionExists   = errors.New("session already exists")
	ErrSessionNotFound = errors.New("session not found")
	ErrPlayerNotJoined = errors.New("player not joined")
	ErrSessionFull     = errors.New("session participant limit reached")
	ErrRollOutOfRange  = errors.New("roll out of range")
	ErrDuplicateRoll   = errors.New("roll already submitted")
	ErrNoRolls         = errors.New("no rolls submitted")
	ErrSessionSettled  = errors.New("session already settled")
	ErrSessionVoided   = errors.New("session voided")
	ErrBadSnapshot     = errors.New("malformed loot snapshot")
)

// LootRollConfig carries the participant bound of one roll session. A
// non-positive value means no bound.
type LootRollConfig struct {
	MaxParticipants int
}

// LootSession is the visible state of one loot roll session.
type LootSession struct {
	SessionID    string
	ItemID       string
	State        string
	Participants int
	Rolls        int
	Winner       string
	WinningRoll  int
}

// LootResult is the outcome of one settled session.
type LootResult struct {
	SessionID string
	ItemID    string
	PlayerID  string
	Roll      int
}

// LootRollStats reports current session occupancy.
type LootRollStats struct {
	Sessions int
	Opened   int
	Rolling  int
	Settled  int
	Voided   int
	Rolls    int
}

// LootRollArbiter owns sessions, participants and recorded rolls until one
// winner is settled per session.
type LootRollArbiter struct {
	cfg LootRollConfig
	mu  sync.Mutex
}

// NewLootRollArbiter builds an empty arbiter with the given participant bound.
func NewLootRollArbiter(cfg LootRollConfig) *LootRollArbiter {
	return &LootRollArbiter{cfg: cfg}
}

// Config returns the participant bound the arbiter was built with.
func (a *LootRollArbiter) Config() LootRollConfig {
	return a.cfg
}

// OpenSession registers one roll session with its initial participants.
func (a *LootRollArbiter) OpenSession(sessionID, itemID string, players []string) error {
	return errNotImplemented
}

// JoinSession adds one player to a session that is not settled or voided.
func (a *LootRollArbiter) JoinSession(sessionID, playerID string) error {
	return errNotImplemented
}

// LeaveSession removes a player before settlement, discarding the player's
// pending roll.
func (a *LootRollArbiter) LeaveSession(sessionID, playerID string) error {
	return errNotImplemented
}

// SubmitRoll records the first roll of one joined player.
func (a *LootRollArbiter) SubmitRoll(sessionID, playerID string, roll int) error {
	return errNotImplemented
}

// Settle resolves the session once and reports the winner.
func (a *LootRollArbiter) Settle(sessionID string) (LootResult, error) {
	return LootResult{}, errNotImplemented
}

// Lookup returns the visible state of one session.
func (a *LootRollArbiter) Lookup(sessionID string) (LootSession, bool) {
	return LootSession{}, false
}

// VoidSession discards a session that has not been settled.
func (a *LootRollArbiter) VoidSession(sessionID string) error {
	return errNotImplemented
}

// Stats reports sessions by state and the total number of rolls.
func (a *LootRollArbiter) Stats() LootRollStats {
	return LootRollStats{}
}

// Snapshot exports sessions, join order, rolls and settlement results.
func (a *LootRollArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole arbiter state from a snapshot.
func (a *LootRollArbiter) Restore(data []byte) error {
	return errNotImplemented
}
