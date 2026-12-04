package task

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
)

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

const (
	stateOpened  = "opened"
	stateRolling = "rolling"
	stateSettled = "settled"
	stateVoided  = "voided"
)

const snapshotVersion = 1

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

type rollEntry struct {
	PlayerID string `json:"player_id"`
	Roll     int    `json:"roll"`
}

type sessionState struct {
	SessionID    string
	ItemID       string
	State        string
	Participants []string
	JoinIndex    map[string]int
	Rolls        []rollEntry
	Rolled       map[string]bool
	Winner       string
	WinningRoll  int
}

type sessionSnapshot struct {
	SessionID    string      `json:"session_id"`
	ItemID       string      `json:"item_id"`
	State        string      `json:"state"`
	Participants []string    `json:"participants"`
	Rolls        []rollEntry `json:"rolls"`
	Winner       string      `json:"winner"`
	WinningRoll  int         `json:"winning_roll"`
}

type arbiterSnapshot struct {
	Version  int               `json:"version"`
	Sessions []sessionSnapshot `json:"sessions"`
}

// LootRollArbiter owns sessions, participants and recorded rolls until one
// winner is settled per session.
type LootRollArbiter struct {
	cfg      LootRollConfig
	mu       sync.Mutex
	sessions map[string]*sessionState
}

// NewLootRollArbiter builds an empty arbiter with the given participant bound.
func NewLootRollArbiter(cfg LootRollConfig) *LootRollArbiter {
	return &LootRollArbiter{cfg: cfg, sessions: make(map[string]*sessionState)}
}

// Config returns the participant bound the arbiter was built with.
func (a *LootRollArbiter) Config() LootRollConfig {
	return a.cfg
}

// OpenSession registers one roll session with its initial participants.
func (a *LootRollArbiter) OpenSession(sessionID, itemID string, players []string) error {
	sessionID = strings.TrimSpace(sessionID)
	itemID = strings.TrimSpace(itemID)
	if sessionID == "" || itemID == "" || len(players) == 0 {
		return ErrInvalidRequest
	}
	joinIndex := make(map[string]int, len(players))
	ordered := make([]string, 0, len(players))
	for _, player := range players {
		player = strings.TrimSpace(player)
		if player == "" {
			return ErrInvalidRequest
		}
		if _, dup := joinIndex[player]; dup {
			return ErrInvalidRequest
		}
		joinIndex[player] = len(ordered)
		ordered = append(ordered, player)
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if _, exists := a.sessions[sessionID]; exists {
		return ErrSessionExists
	}
	a.sessions[sessionID] = &sessionState{
		SessionID:    sessionID,
		ItemID:       itemID,
		State:        stateOpened,
		Participants: ordered,
		JoinIndex:    joinIndex,
		Rolled:       make(map[string]bool),
	}
	return nil
}

// JoinSession adds one player to a session that is not settled or voided.
func (a *LootRollArbiter) JoinSession(sessionID, playerID string) error {
	playerID = strings.TrimSpace(playerID)
	if playerID == "" {
		return ErrInvalidRequest
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	session, ok := a.sessions[sessionID]
	if !ok {
		return ErrSessionNotFound
	}
	switch session.State {
	case stateSettled:
		return ErrSessionSettled
	case stateVoided:
		return ErrSessionVoided
	}
	if _, joined := session.JoinIndex[playerID]; joined {
		return nil
	}
	if a.cfg.MaxParticipants > 0 && len(session.Participants) >= a.cfg.MaxParticipants {
		return ErrSessionFull
	}
	session.JoinIndex[playerID] = len(session.Participants)
	session.Participants = append(session.Participants, playerID)
	return nil
}

// LeaveSession removes a player before settlement, discarding the player's
// pending roll.
func (a *LootRollArbiter) LeaveSession(sessionID, playerID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	session, ok := a.sessions[sessionID]
	if !ok {
		return ErrSessionNotFound
	}
	switch session.State {
	case stateSettled:
		return ErrSessionSettled
	case stateVoided:
		return ErrSessionVoided
	}
	if _, joined := session.JoinIndex[playerID]; !joined {
		return ErrPlayerNotJoined
	}
	delete(session.JoinIndex, playerID)
	delete(session.Rolled, playerID)
	kept := session.Participants[:0]
	for _, participant := range session.Participants {
		if participant != playerID {
			kept = append(kept, participant)
		}
	}
	session.Participants = kept
	rolls := session.Rolls[:0]
	for _, entry := range session.Rolls {
		if entry.PlayerID != playerID {
			rolls = append(rolls, entry)
		}
	}
	session.Rolls = rolls
	if len(session.Rolls) == 0 {
		session.State = stateOpened
	}
	return nil
}

// SubmitRoll records the first roll of one joined player.
func (a *LootRollArbiter) SubmitRoll(sessionID, playerID string, roll int) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	session, ok := a.sessions[sessionID]
	if !ok {
		return ErrSessionNotFound
	}
	switch session.State {
	case stateSettled:
		return ErrSessionSettled
	case stateVoided:
		return ErrSessionVoided
	}
	if _, joined := session.JoinIndex[playerID]; !joined {
		return ErrPlayerNotJoined
	}
	if roll < 1 || roll > 100 {
		return ErrRollOutOfRange
	}
	if session.Rolled[playerID] {
		return ErrDuplicateRoll
	}
	session.Rolled[playerID] = true
	session.Rolls = append(session.Rolls, rollEntry{PlayerID: playerID, Roll: roll})
	if session.State == stateOpened {
		session.State = stateRolling
	}
	return nil
}

// Settle resolves the session once and reports the winner.
func (a *LootRollArbiter) Settle(sessionID string) (LootResult, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	session, ok := a.sessions[sessionID]
	if !ok {
		return LootResult{}, ErrSessionNotFound
	}
	switch session.State {
	case stateSettled:
		return LootResult{}, ErrSessionSettled
	case stateVoided:
		return LootResult{}, ErrSessionVoided
	}
	if len(session.Rolls) == 0 {
		return LootResult{}, ErrNoRolls
	}
	winner := session.Rolls[0].PlayerID
	winningRoll := session.Rolls[0].Roll
	for _, entry := range session.Rolls[1:] {
		if entry.Roll > winningRoll ||
			(entry.Roll == winningRoll && session.JoinIndex[entry.PlayerID] < session.JoinIndex[winner]) {
			winner = entry.PlayerID
			winningRoll = entry.Roll
		}
	}
	session.State = stateSettled
	session.Winner = winner
	session.WinningRoll = winningRoll
	return LootResult{
		SessionID: session.SessionID,
		ItemID:    session.ItemID,
		PlayerID:  winner,
		Roll:      winningRoll,
	}, nil
}

// Lookup returns the visible state of one session.
func (a *LootRollArbiter) Lookup(sessionID string) (LootSession, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	session, ok := a.sessions[sessionID]
	if !ok {
		return LootSession{}, false
	}
	return LootSession{
		SessionID:    session.SessionID,
		ItemID:       session.ItemID,
		State:        session.State,
		Participants: len(session.Participants),
		Rolls:        len(session.Rolls),
		Winner:       session.Winner,
		WinningRoll:  session.WinningRoll,
	}, true
}

// VoidSession discards a session that has not been settled.
func (a *LootRollArbiter) VoidSession(sessionID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	session, ok := a.sessions[sessionID]
	if !ok {
		return ErrSessionNotFound
	}
	switch session.State {
	case stateSettled:
		return ErrSessionSettled
	case stateVoided:
		return ErrSessionVoided
	}
	session.State = stateVoided
	return nil
}

// Stats reports sessions by state and the total number of rolls.
func (a *LootRollArbiter) Stats() LootRollStats {
	a.mu.Lock()
	defer a.mu.Unlock()
	stats := LootRollStats{Sessions: len(a.sessions)}
	for _, session := range a.sessions {
		switch session.State {
		case stateOpened:
			stats.Opened++
		case stateRolling:
			stats.Rolling++
		case stateSettled:
			stats.Settled++
		case stateVoided:
			stats.Voided++
		}
		stats.Rolls += len(session.Rolls)
	}
	return stats
}

// Snapshot exports sessions, join order, rolls and settlement results.
func (a *LootRollArbiter) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	snapshot := arbiterSnapshot{Version: snapshotVersion, Sessions: []sessionSnapshot{}}
	for _, session := range a.sessions {
		participants := make([]string, len(session.Participants))
		copy(participants, session.Participants)
		rolls := make([]rollEntry, len(session.Rolls))
		copy(rolls, session.Rolls)
		snapshot.Sessions = append(snapshot.Sessions, sessionSnapshot{
			SessionID:    session.SessionID,
			ItemID:       session.ItemID,
			State:        session.State,
			Participants: participants,
			Rolls:        rolls,
			Winner:       session.Winner,
			WinningRoll:  session.WinningRoll,
		})
	}
	return json.Marshal(snapshot)
}

// Restore replaces the whole arbiter state from a snapshot.
func (a *LootRollArbiter) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var snapshot arbiterSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	restored := make(map[string]*sessionState, len(snapshot.Sessions))
	for _, entry := range snapshot.Sessions {
		if entry.SessionID == "" || entry.ItemID == "" {
			return ErrBadSnapshot
		}
		switch entry.State {
		case stateOpened, stateRolling, stateSettled, stateVoided:
		default:
			return ErrBadSnapshot
		}
		if _, dup := restored[entry.SessionID]; dup {
			return ErrBadSnapshot
		}
		joinIndex := make(map[string]int, len(entry.Participants))
		participants := make([]string, 0, len(entry.Participants))
		for _, player := range entry.Participants {
			if player == "" {
				return ErrBadSnapshot
			}
			if _, dup := joinIndex[player]; dup {
				return ErrBadSnapshot
			}
			joinIndex[player] = len(participants)
			participants = append(participants, player)
		}
		rolled := make(map[string]bool, len(entry.Rolls))
		rolls := make([]rollEntry, 0, len(entry.Rolls))
		for _, roll := range entry.Rolls {
			if _, joined := joinIndex[roll.PlayerID]; !joined {
				return ErrBadSnapshot
			}
			if roll.Roll < 1 || roll.Roll > 100 || rolled[roll.PlayerID] {
				return ErrBadSnapshot
			}
			rolled[roll.PlayerID] = true
			rolls = append(rolls, rollEntry{PlayerID: roll.PlayerID, Roll: roll.Roll})
		}
		restored[entry.SessionID] = &sessionState{
			SessionID:    entry.SessionID,
			ItemID:       entry.ItemID,
			State:        entry.State,
			Participants: participants,
			JoinIndex:    joinIndex,
			Rolls:        rolls,
			Rolled:       rolled,
			Winner:       entry.Winner,
			WinningRoll:  entry.WinningRoll,
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.sessions = restored
	return nil
}
