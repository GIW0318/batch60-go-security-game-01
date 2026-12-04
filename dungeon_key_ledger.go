package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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

// DungeonKeyLedger owns keys, party membership and opened runs.
type DungeonKeyLedger struct {
	cfg KeyConfig
	mu  sync.Mutex
}

// NewDungeonKeyLedger builds an empty ledger with the given party bound.
func NewDungeonKeyLedger(cfg KeyConfig) *DungeonKeyLedger {
	return &DungeonKeyLedger{cfg: cfg}
}

// Config returns the party bound the ledger was built with.
func (l *DungeonKeyLedger) Config() KeyConfig {
	return l.cfg
}

// Issue registers one dungeon key for the given party.
func (l *DungeonKeyLedger) Issue(keyID, partyID, dungeonID string) error {
	return errNotImplemented
}

// AddMember adds one player to a party.
func (l *DungeonKeyLedger) AddMember(partyID, playerID string) error {
	return errNotImplemented
}

// RemoveMember removes one player from a party.
func (l *DungeonKeyLedger) RemoveMember(partyID, playerID string) error {
	return errNotImplemented
}

// Enter consumes an issued key and opens one run, or returns the existing run.
func (l *DungeonKeyLedger) Enter(keyID, playerID string) (DungeonRun, error) {
	return DungeonRun{}, errNotImplemented
}

// Reconnect returns the open run of an already consumed key.
func (l *DungeonKeyLedger) Reconnect(keyID, playerID string) (DungeonRun, error) {
	return DungeonRun{}, errNotImplemented
}

// CloseRun closes the open run of a consumed key.
func (l *DungeonKeyLedger) CloseRun(keyID string) (DungeonRun, error) {
	return DungeonRun{}, errNotImplemented
}

// ExpireKey expires a key that has not been consumed.
func (l *DungeonKeyLedger) ExpireKey(keyID string) error {
	return errNotImplemented
}

// Lookup returns the visible state of one key.
func (l *DungeonKeyLedger) Lookup(keyID string) (KeyRecord, bool) {
	return KeyRecord{}, false
}

// PartyMembers returns the members of a party in join order.
func (l *DungeonKeyLedger) PartyMembers(partyID string) ([]string, error) {
	return nil, errNotImplemented
}

// Stats reports keys by state and the number of open runs.
func (l *DungeonKeyLedger) Stats() KeyStats {
	return KeyStats{}
}

// Snapshot exports keys, party members, runs and the run sequence.
func (l *DungeonKeyLedger) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole ledger state from a snapshot.
func (l *DungeonKeyLedger) Restore(data []byte) error {
	return errNotImplemented
}
