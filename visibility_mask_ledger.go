package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while joining teams, moving players and transferring
// visibility state.
var (
	ErrInvalidRequest      = errors.New("invalid request")
	ErrOutOfBounds         = errors.New("coordinate outside the grid")
	ErrTeamNotFound        = errors.New("team not found")
	ErrPlayerNotFound      = errors.New("player not found")
	ErrPlayerInAnotherTeam = errors.New("player already joined another team")
	ErrPlayerOnline        = errors.New("player already online")
	ErrPlayerOffline       = errors.New("player already offline")
	ErrStaleFrame          = errors.New("frame number must strictly increase")
	ErrBadSnapshot         = errors.New("malformed visibility snapshot")
)

// VisibilityConfig is the rectangular fog grid the ledger works on.
type VisibilityConfig struct {
	Width  int
	Height int
}

// TileState is one tile as a team knows it.
type TileState int

// Tile states from never seen to currently seen.
const (
	TileUnexplored TileState = iota
	TileExplored
	TileVisible
)

// TileCoord is one grid coordinate.
type TileCoord struct {
	X int
	Y int
}

// VisibilityPlayer is one player and its current sight.
type VisibilityPlayer struct {
	PlayerID    string
	TeamID      string
	X           int
	Y           int
	SightRadius int
	Online      bool
}

// VisibilityStats reports the occupancy of the ledger.
type VisibilityStats struct {
	Teams         int
	Players       int
	OnlinePlayers int
	ExploredTiles int
	VisibleTiles  int
	Frame         int
}

// VisibilityMaskLedger owns teams, players and the per-team explored and
// currently visible tile sets.
type VisibilityMaskLedger struct {
	cfg VisibilityConfig

	mu sync.Mutex
}

// NewVisibilityMaskLedger builds an empty ledger for the given grid.
func NewVisibilityMaskLedger(cfg VisibilityConfig) *VisibilityMaskLedger {
	return &VisibilityMaskLedger{cfg: cfg}
}

// Config returns the grid the ledger was built with.
func (l *VisibilityMaskLedger) Config() VisibilityConfig {
	return l.cfg
}

// JoinTeam binds one player to one team. Joining the same team again is
// accepted.
func (l *VisibilityMaskLedger) JoinTeam(teamID, playerID string) error {
	return errNotImplemented
}

// MovePlayer places one player on a grid coordinate.
func (l *VisibilityMaskLedger) MovePlayer(playerID string, x, y int) error {
	return errNotImplemented
}

// SetSightRadius changes the sight radius of one player.
func (l *VisibilityMaskLedger) SetSightRadius(playerID string, radius int) error {
	return errNotImplemented
}

// BeginFrame opens the next visibility frame and clears current visibility.
func (l *VisibilityMaskLedger) BeginFrame(frame int) error {
	return errNotImplemented
}

// RevealForTeam recomputes the current visible set of one team from its online
// players and marks the result as explored.
func (l *VisibilityMaskLedger) RevealForTeam(teamID string) error {
	return errNotImplemented
}

// TileState reports how one team knows one tile.
func (l *VisibilityMaskLedger) TileState(teamID string, x, y int) (TileState, error) {
	return TileUnexplored, errNotImplemented
}

// VisibleTiles lists the currently visible tiles of one team ordered by x and
// then by y.
func (l *VisibilityMaskLedger) VisibleTiles(teamID string) ([]TileCoord, error) {
	return nil, errNotImplemented
}

// Player returns one player and its state.
func (l *VisibilityMaskLedger) Player(playerID string) (VisibilityPlayer, bool) {
	return VisibilityPlayer{}, false
}

// DisconnectPlayer marks one player offline.
func (l *VisibilityMaskLedger) DisconnectPlayer(playerID string) error {
	return errNotImplemented
}

// ReconnectPlayer brings one player back online at a grid coordinate.
func (l *VisibilityMaskLedger) ReconnectPlayer(playerID string, x, y int) error {
	return errNotImplemented
}

// Stats reports teams, players, online players, explored tiles, visible tiles
// and the current frame.
func (l *VisibilityMaskLedger) Stats() VisibilityStats {
	return VisibilityStats{}
}

// Snapshot exports teams, players and both tile sets.
func (l *VisibilityMaskLedger) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole ledger state from a snapshot.
func (l *VisibilityMaskLedger) Restore(data []byte) error {
	return errNotImplemented
}
