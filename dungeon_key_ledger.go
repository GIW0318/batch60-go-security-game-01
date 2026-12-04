package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
)

// Errors reported while issuing dungeon keys and driving party runs.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrKeyExists      = errors.New("key already issued")
	ErrKeyNotFound    = errors.New("key not found")
	ErrPartyNotFound  = errors.New("party not found")
	ErrPartyFull      = errors.New("party member limit reached")
	ErrMemberNotFound = errors.New("party member not found")
	ErrNotPartyMember = errors.New("player is not a party member")
	ErrKeyExpired     = errors.New("key expired")
	ErrKeyConsumed    = errors.New("key already consumed")
	ErrNoOpenRun      = errors.New("key has no open run")
	ErrRunClosed      = errors.New("run already closed")
	ErrBadSnapshot    = errors.New("malformed key snapshot")
)

const (
	keyStateIssued   = "issued"
	keyStateConsumed = "consumed"
	keyStateExpired  = "expired"
	runStateOpen     = "open"
	runStateClosed   = "closed"
	snapshotVersion  = 1
)

// KeyConfig carries the bound on party members. A non-positive value means no
// bound.
type KeyConfig struct {
	MaxPartySize int
}

// KeyRecord is the visible state of one dungeon key.
type KeyRecord struct {
	KeyID     string
	PartyID   string
	DungeonID string
	State     string
	RunID     string
	Members   int
}

// DungeonRun is one opened dungeon run.
type DungeonRun struct {
	RunID     string
	KeyID     string
	DungeonID string
	Leader    string
	State     string
	Members   int
}

// KeyStats reports keys by state and the number of open runs.
type KeyStats struct {
	Keys     int
	Issued   int
	Consumed int
	Expired  int
	OpenRuns int
}

type partyState struct {
	members   []string
	memberSet map[string]struct{}
}

type keyEntry struct {
	keyID     string
	partyID   string
	dungeonID string
	state     string
	runID     string
}

type runEntry struct {
	runID       string
	keyID       string
	dungeonID   string
	leader      string
	state       string
	memberCount int
}

type snapshotDocument struct {
	Version       int                      `json:"version"`
	NextRunNumber int                      `json:"next_run_number"`
	Keys          map[string]snapshotKey   `json:"keys"`
	Parties       map[string]snapshotParty `json:"parties"`
	Runs          map[string]snapshotRun   `json:"runs"`
}

type snapshotKey struct {
	KeyID     string `json:"key_id"`
	PartyID   string `json:"party_id"`
	DungeonID string `json:"dungeon_id"`
	State     string `json:"state"`
	RunID     string `json:"run_id"`
}

type snapshotParty struct {
	Members []string `json:"members"`
}

type snapshotRun struct {
	RunID     string `json:"run_id"`
	KeyID     string `json:"key_id"`
	DungeonID string `json:"dungeon_id"`
	Leader    string `json:"leader"`
	State     string `json:"state"`
	Members   int    `json:"members"`
}

type restoredSnapshot struct {
	keys          map[string]*keyEntry
	parties       map[string]*partyState
	runs          map[string]*runEntry
	nextRunNumber int
}

// DungeonKeyLedger owns keys, party membership and opened runs.
type DungeonKeyLedger struct {
	cfg           KeyConfig
	mu            sync.Mutex
	keys          map[string]*keyEntry
	parties       map[string]*partyState
	runs          map[string]*runEntry
	nextRunNumber int
}

// NewDungeonKeyLedger builds an empty ledger with the given party bound.
func NewDungeonKeyLedger(cfg KeyConfig) *DungeonKeyLedger {
	return &DungeonKeyLedger{
		cfg:           cfg,
		keys:          make(map[string]*keyEntry),
		parties:       make(map[string]*partyState),
		runs:          make(map[string]*runEntry),
		nextRunNumber: 1,
	}
}

// Config returns the party bound the ledger was built with.
func (l *DungeonKeyLedger) Config() KeyConfig {
	return l.cfg
}

// Issue registers one dungeon key for the given party.
func (l *DungeonKeyLedger) Issue(keyID, partyID, dungeonID string) error {
	if isBlankIdentifier(keyID) || isBlankIdentifier(partyID) || isBlankIdentifier(dungeonID) {
		return ErrInvalidRequest
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	l.ensureInitializedLocked()

	if _, exists := l.keys[keyID]; exists {
		return ErrKeyExists
	}

	party, exists := l.parties[partyID]
	if !exists {
		party = newPartyState()
		l.parties[partyID] = party
	}

	l.keys[keyID] = &keyEntry{
		keyID:     keyID,
		partyID:   partyID,
		dungeonID: dungeonID,
		state:     keyStateIssued,
	}
	return nil
}

// AddMember adds one player to a party.
func (l *DungeonKeyLedger) AddMember(partyID, playerID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ensureInitializedLocked()

	party, exists := l.parties[partyID]
	if !exists {
		return ErrPartyNotFound
	}
	if isBlankIdentifier(playerID) {
		return ErrInvalidRequest
	}
	if party.hasMember(playerID) {
		return nil
	}
	if l.cfg.MaxPartySize > 0 && len(party.members) >= l.cfg.MaxPartySize {
		return ErrPartyFull
	}

	party.addMember(playerID)
	return nil
}

// RemoveMember removes one player from a party.
func (l *DungeonKeyLedger) RemoveMember(partyID, playerID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ensureInitializedLocked()

	party, exists := l.parties[partyID]
	if !exists {
		return ErrPartyNotFound
	}
	if !party.hasMember(playerID) {
		return ErrMemberNotFound
	}

	party.removeMember(playerID)
	return nil
}

// Enter consumes an issued key and opens one run, or returns the existing run.
func (l *DungeonKeyLedger) Enter(keyID, playerID string) (DungeonRun, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ensureInitializedLocked()

	key, exists := l.keys[keyID]
	if !exists {
		return DungeonRun{}, ErrKeyNotFound
	}
	if isBlankIdentifier(playerID) {
		return DungeonRun{}, ErrInvalidRequest
	}

	party, exists := l.parties[key.partyID]
	if !exists || !party.hasMember(playerID) {
		return DungeonRun{}, ErrNotPartyMember
	}

	switch key.state {
	case keyStateExpired:
		return DungeonRun{}, ErrKeyExpired
	case keyStateIssued:
		runID := runIDForSequence(l.nextRunNumber)
		run := &runEntry{
			runID:       runID,
			keyID:       key.keyID,
			dungeonID:   key.dungeonID,
			leader:      playerID,
			state:       runStateOpen,
			memberCount: len(party.members),
		}
		l.runs[runID] = run
		l.nextRunNumber++

		key.state = keyStateConsumed
		key.runID = runID
		return runView(run), nil
	case keyStateConsumed:
		run, exists := l.runs[key.runID]
		if !exists {
			return DungeonRun{}, ErrNoOpenRun
		}
		if run.state == runStateClosed {
			return DungeonRun{}, ErrRunClosed
		}
		return runView(run), nil
	default:
		return DungeonRun{}, ErrInvalidRequest
	}
}

// Reconnect returns the open run of an already consumed key.
func (l *DungeonKeyLedger) Reconnect(keyID, playerID string) (DungeonRun, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ensureInitializedLocked()

	key, exists := l.keys[keyID]
	if !exists {
		return DungeonRun{}, ErrKeyNotFound
	}
	if key.state != keyStateConsumed {
		return DungeonRun{}, ErrNoOpenRun
	}

	run, exists := l.runs[key.runID]
	if !exists {
		return DungeonRun{}, ErrNoOpenRun
	}
	if run.state == runStateClosed {
		return DungeonRun{}, ErrRunClosed
	}
	return runView(run), nil
}

// CloseRun closes the open run of a consumed key.
func (l *DungeonKeyLedger) CloseRun(keyID string) (DungeonRun, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ensureInitializedLocked()

	key, exists := l.keys[keyID]
	if !exists {
		return DungeonRun{}, ErrKeyNotFound
	}
	if key.state != keyStateConsumed {
		return DungeonRun{}, ErrNoOpenRun
	}

	run, exists := l.runs[key.runID]
	if !exists {
		return DungeonRun{}, ErrNoOpenRun
	}
	if run.state == runStateClosed {
		return DungeonRun{}, ErrRunClosed
	}

	run.state = runStateClosed
	return runView(run), nil
}

// ExpireKey expires a key that has not been consumed.
func (l *DungeonKeyLedger) ExpireKey(keyID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ensureInitializedLocked()

	key, exists := l.keys[keyID]
	if !exists {
		return ErrKeyNotFound
	}

	switch key.state {
	case keyStateIssued:
		key.state = keyStateExpired
		return nil
	case keyStateConsumed:
		return ErrKeyConsumed
	case keyStateExpired:
		return ErrKeyExpired
	default:
		return ErrInvalidRequest
	}
}

// Lookup returns the visible state of one key.
func (l *DungeonKeyLedger) Lookup(keyID string) (KeyRecord, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()

	key, exists := l.keys[keyID]
	if !exists {
		return KeyRecord{}, false
	}

	memberCount := 0
	if party, exists := l.parties[key.partyID]; exists {
		memberCount = len(party.members)
	}

	return KeyRecord{
		KeyID:     key.keyID,
		PartyID:   key.partyID,
		DungeonID: key.dungeonID,
		State:     key.state,
		RunID:     key.runID,
		Members:   memberCount,
	}, true
}

// PartyMembers returns the members of a party in join order.
func (l *DungeonKeyLedger) PartyMembers(partyID string) ([]string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	party, exists := l.parties[partyID]
	if !exists {
		return nil, ErrPartyNotFound
	}
	return cloneStrings(party.members), nil
}

// Stats reports keys by state and the number of open runs.
func (l *DungeonKeyLedger) Stats() KeyStats {
	l.mu.Lock()
	defer l.mu.Unlock()

	stats := KeyStats{Keys: len(l.keys)}
	for _, key := range l.keys {
		switch key.state {
		case keyStateIssued:
			stats.Issued++
		case keyStateConsumed:
			stats.Consumed++
		case keyStateExpired:
			stats.Expired++
		}
	}
	for _, run := range l.runs {
		if run.state == runStateOpen {
			stats.OpenRuns++
		}
	}
	return stats
}

// Snapshot exports keys, party members, runs and the run sequence.
func (l *DungeonKeyLedger) Snapshot() ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ensureInitializedLocked()

	document := snapshotDocument{
		Version:       snapshotVersion,
		NextRunNumber: l.nextRunNumber,
		Keys:          make(map[string]snapshotKey, len(l.keys)),
		Parties:       make(map[string]snapshotParty, len(l.parties)),
		Runs:          make(map[string]snapshotRun, len(l.runs)),
	}

	for keyID, key := range l.keys {
		document.Keys[keyID] = snapshotKey{
			KeyID:     key.keyID,
			PartyID:   key.partyID,
			DungeonID: key.dungeonID,
			State:     key.state,
			RunID:     key.runID,
		}
	}
	for partyID, party := range l.parties {
		document.Parties[partyID] = snapshotParty{Members: cloneStrings(party.members)}
	}
	for runID, run := range l.runs {
		document.Runs[runID] = snapshotRun{
			RunID:     run.runID,
			KeyID:     run.keyID,
			DungeonID: run.dungeonID,
			Leader:    run.leader,
			State:     run.state,
			Members:   run.memberCount,
		}
	}

	data, err := json.Marshal(document)
	if err != nil {
		return nil, ErrBadSnapshot
	}
	return data, nil
}

// Restore replaces the whole ledger state from a snapshot.
func (l *DungeonKeyLedger) Restore(data []byte) error {
	if len(bytes.TrimSpace(data)) == 0 {
		return ErrBadSnapshot
	}

	document, err := decodeSnapshot(data)
	if err != nil {
		return ErrBadSnapshot
	}
	restored, err := parseSnapshot(document)
	if err != nil {
		return ErrBadSnapshot
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	l.keys = restored.keys
	l.parties = restored.parties
	l.runs = restored.runs
	l.nextRunNumber = restored.nextRunNumber
	return nil
}

func (l *DungeonKeyLedger) ensureInitializedLocked() {
	if l.keys == nil {
		l.keys = make(map[string]*keyEntry)
	}
	if l.parties == nil {
		l.parties = make(map[string]*partyState)
	}
	if l.runs == nil {
		l.runs = make(map[string]*runEntry)
	}
	if l.nextRunNumber == 0 {
		l.nextRunNumber = 1
	}
}

func newPartyState() *partyState {
	return &partyState{
		members:   make([]string, 0),
		memberSet: make(map[string]struct{}),
	}
}

func (p *partyState) hasMember(playerID string) bool {
	_, exists := p.memberSet[playerID]
	return exists
}

func (p *partyState) addMember(playerID string) {
	p.memberSet[playerID] = struct{}{}
	p.members = append(p.members, playerID)
}

func (p *partyState) removeMember(playerID string) {
	delete(p.memberSet, playerID)
	members := make([]string, 0, len(p.members)-1)
	for _, memberID := range p.members {
		if memberID != playerID {
			members = append(members, memberID)
		}
	}
	p.members = members
}

func runView(run *runEntry) DungeonRun {
	return DungeonRun{
		RunID:     run.runID,
		KeyID:     run.keyID,
		DungeonID: run.dungeonID,
		Leader:    run.leader,
		State:     run.state,
		Members:   run.memberCount,
	}
}

func cloneStrings(values []string) []string {
	return append(make([]string, 0, len(values)), values...)
}

func isBlankIdentifier(value string) bool {
	return strings.TrimSpace(value) == ""
}

func runIDForSequence(sequence int) string {
	return fmt.Sprintf("run-%04d", sequence)
}

func parseRunID(runID string) (int, bool) {
	const prefix = "run-"
	if !strings.HasPrefix(runID, prefix) {
		return 0, false
	}
	sequence, err := strconv.Atoi(strings.TrimPrefix(runID, prefix))
	if err != nil || sequence <= 0 || runIDForSequence(sequence) != runID {
		return 0, false
	}
	return sequence, true
}

func decodeSnapshot(data []byte) (snapshotDocument, error) {
	var document snapshotDocument
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(&document); err != nil {
		return document, err
	}

	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return document, fmt.Errorf("unexpected trailing JSON data")
		}
		return document, err
	}
	return document, nil
}

func parseSnapshot(document snapshotDocument) (*restoredSnapshot, error) {
	if document.Version != snapshotVersion || document.NextRunNumber < 1 {
		return nil, ErrBadSnapshot
	}

	state := &restoredSnapshot{
		keys:    make(map[string]*keyEntry, len(document.Keys)),
		parties: make(map[string]*partyState, len(document.Parties)),
		runs:    make(map[string]*runEntry, len(document.Runs)),
	}

	for partyID, partyDocument := range document.Parties {
		if !isValidSnapshotIdentifier(partyID) {
			return nil, ErrBadSnapshot
		}
		party := newPartyState()
		for _, memberID := range partyDocument.Members {
			if !isValidSnapshotIdentifier(memberID) || party.hasMember(memberID) {
				return nil, ErrBadSnapshot
			}
			party.addMember(memberID)
		}
		state.parties[partyID] = party
	}

	maxRunSequence := 0
	for runID, runDocument := range document.Runs {
		if !isValidSnapshotIdentifier(runID) || runDocument.RunID != runID {
			return nil, ErrBadSnapshot
		}
		sequence, valid := parseRunID(runID)
		if !valid {
			return nil, ErrBadSnapshot
		}
		if !isValidSnapshotIdentifier(runDocument.KeyID) ||
			!isValidSnapshotIdentifier(runDocument.DungeonID) ||
			!isValidSnapshotIdentifier(runDocument.Leader) ||
			runDocument.Members < 0 {
			return nil, ErrBadSnapshot
		}
		if runDocument.State != runStateOpen && runDocument.State != runStateClosed {
			return nil, ErrBadSnapshot
		}

		state.runs[runID] = &runEntry{
			runID:       runID,
			keyID:       runDocument.KeyID,
			dungeonID:   runDocument.DungeonID,
			leader:      runDocument.Leader,
			state:       runDocument.State,
			memberCount: runDocument.Members,
		}
		if sequence > maxRunSequence {
			maxRunSequence = sequence
		}
	}

	referencedRuns := make(map[string]struct{})
	for keyID, keyDocument := range document.Keys {
		if !isValidSnapshotIdentifier(keyID) || keyDocument.KeyID != keyID ||
			!isValidSnapshotIdentifier(keyDocument.PartyID) ||
			!isValidSnapshotIdentifier(keyDocument.DungeonID) {
			return nil, ErrBadSnapshot
		}
		if _, exists := state.parties[keyDocument.PartyID]; !exists {
			return nil, ErrBadSnapshot
		}

		key := &keyEntry{
			keyID:     keyID,
			partyID:   keyDocument.PartyID,
			dungeonID: keyDocument.DungeonID,
			state:     keyDocument.State,
			runID:     keyDocument.RunID,
		}

		switch keyDocument.State {
		case keyStateIssued, keyStateExpired:
			if keyDocument.RunID != "" {
				return nil, ErrBadSnapshot
			}
		case keyStateConsumed:
			if keyDocument.RunID == "" {
				return nil, ErrBadSnapshot
			}
			run, exists := state.runs[keyDocument.RunID]
			if !exists || run.keyID != keyID || run.dungeonID != keyDocument.DungeonID {
				return nil, ErrBadSnapshot
			}
			referencedRuns[keyDocument.RunID] = struct{}{}
		default:
			return nil, ErrBadSnapshot
		}

		state.keys[keyID] = key
	}

	for runID := range state.runs {
		if _, referenced := referencedRuns[runID]; !referenced {
			return nil, ErrBadSnapshot
		}
	}
	if len(state.runs) != maxRunSequence || document.NextRunNumber != maxRunSequence+1 {
		return nil, ErrBadSnapshot
	}

	state.nextRunNumber = document.NextRunNumber
	return state, nil
}

func isValidSnapshotIdentifier(value string) bool {
	return value != "" && strings.TrimSpace(value) != ""
}
