package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering players and assigning seed slots.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrPlayerExists   = errors.New("player already registered")
	ErrPlayerUnknown  = errors.New("player unknown")
	ErrState          = errors.New("arbiter in wrong state")
	ErrSlotExhausted  = errors.New("no compatible seed slot")
	ErrLimitExceeded  = errors.New("seed arbiter limit exceeded")
	ErrBadSnapshot    = errors.New("malformed seed snapshot")
)

// Arbiter status values reported by State.
const (
	ArbiterUnassigned = "unassigned"
	ArbiterAssigned   = "assigned"
	ArbiterLocked     = "locked"
)

// ArbiterConfig carries the slot count and the player bound. A non-positive
// MaxPlayers means no bound.
type ArbiterConfig struct {
	SlotCount  int
	MaxPlayers int
}

// SeedPlayer describes one registered player.
type SeedPlayer struct {
	PlayerID string
	Rank     int
	Group    string
}

// SeedAssignment is one occupied seed slot.
type SeedAssignment struct {
	PlayerID string
	Slot     int
	Rank     int
	Group    string
	Locked   bool
}

// ArbiterStats reports registration and layout counters.
type ArbiterStats struct {
	Players   int
	Assigned  int
	Withdrawn int
	State     string
}

// TournamentSeedArbiter owns player registration, seed slot assignment and
// the locked bracket layout.
type TournamentSeedArbiter struct {
	cfg ArbiterConfig
	mu  sync.Mutex
}

// NewTournamentSeedArbiter builds an empty arbiter with the given config.
func NewTournamentSeedArbiter(cfg ArbiterConfig) *TournamentSeedArbiter {
	return &TournamentSeedArbiter{cfg: cfg}
}

// Config returns the configuration the arbiter was built with.
func (a *TournamentSeedArbiter) Config() ArbiterConfig {
	return a.cfg
}

// RegisterPlayer registers one player and its registration order.
func (a *TournamentSeedArbiter) RegisterPlayer(player SeedPlayer) error {
	return errNotImplemented
}

// AssignSlots assigns every registered player to a compatible seed slot.
func (a *TournamentSeedArbiter) AssignSlots() ([]SeedAssignment, error) {
	return nil, errNotImplemented
}

// Withdraw removes one player and re-packs the remaining seed slots.
func (a *TournamentSeedArbiter) Withdraw(playerID string) ([]SeedAssignment, error) {
	return nil, errNotImplemented
}

// Lock freezes the assigned layout.
func (a *TournamentSeedArbiter) Lock() error {
	return errNotImplemented
}

// Assignment returns one player's assigned slot.
func (a *TournamentSeedArbiter) Assignment(playerID string) (SeedAssignment, bool) {
	return SeedAssignment{}, false
}

// Layout returns every assignment ordered by slot number.
func (a *TournamentSeedArbiter) Layout() []SeedAssignment {
	return nil
}

// State returns the current arbiter state.
func (a *TournamentSeedArbiter) State() string {
	return ""
}

// Stats reports player, assignment and withdrawal counters.
func (a *TournamentSeedArbiter) Stats() ArbiterStats {
	return ArbiterStats{}
}

// Snapshot exports registration order, assignments and arbiter state.
func (a *TournamentSeedArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole arbiter state from a snapshot.
func (a *TournamentSeedArbiter) Restore(data []byte) error {
	return errNotImplemented
}
