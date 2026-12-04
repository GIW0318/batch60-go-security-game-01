package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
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

const (
	snapshotMagic   = "gsb/batch60-go-game-dev-04/visibility-mask-ledger"
	snapshotVersion = 1
)

// teamVisibility holds the two per-team masks: every tile ever lit
// (Explored) and the tiles lit during the most recent reveal (Visible).
type teamVisibility struct {
	Explored map[TileCoord]struct{}
	Visible  map[TileCoord]struct{}
}

// snapshotFile is the versioned, deterministic on-the-wire representation.
type snapshotFile struct {
	Magic   string             `json:"magic"`
	Version int                `json:"version"`
	Config  VisibilityConfig   `json:"config"`
	Frame   int                `json:"frame"`
	Teams   []snapshotTeam     `json:"teams"`
	Players []VisibilityPlayer `json:"players"`
}

type snapshotTeam struct {
	TeamID   string      `json:"team_id"`
	Explored []TileCoord `json:"explored"`
	Visible  []TileCoord `json:"visible"`
}

// VisibilityMaskLedger owns teams, players and the per-team explored and
// currently visible tile sets.
type VisibilityMaskLedger struct {
	cfg VisibilityConfig

	mu sync.Mutex

	frame   int
	teams   map[string]*teamVisibility
	players map[string]*VisibilityPlayer
}

// NewVisibilityMaskLedger builds an empty ledger for the given grid.
// The grid dimensions are validated when state-changing requests arrive,
// because the constructor has no error result.
func NewVisibilityMaskLedger(cfg VisibilityConfig) *VisibilityMaskLedger {
	return &VisibilityMaskLedger{
		cfg:     cfg,
		teams:   make(map[string]*teamVisibility),
		players: make(map[string]*VisibilityPlayer),
	}
}

// Config returns the grid the ledger was built with.
func (l *VisibilityMaskLedger) Config() VisibilityConfig {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.cfg
}

func (cfg VisibilityConfig) valid() bool {
	return cfg.Width > 0 && cfg.Height > 0
}

func (cfg VisibilityConfig) contains(x, y int) bool {
	return x >= 0 && y >= 0 && x < cfg.Width && y < cfg.Height
}

func nonBlank(value string) bool {
	return strings.TrimSpace(value) != ""
}

// sortCoords orders coordinates by x ascending and then y ascending.
func sortCoords(coords []TileCoord) {
	sort.Slice(coords, func(i, j int) bool {
		if coords[i].X != coords[j].X {
			return coords[i].X < coords[j].X
		}
		return coords[i].Y < coords[j].Y
	})
}

func sortedCoords(set map[TileCoord]struct{}) []TileCoord {
	coords := make([]TileCoord, 0, len(set))
	for coord := range set {
		coords = append(coords, coord)
	}
	sortCoords(coords)
	return coords
}

// sightRange returns the clipped inclusive coordinate range of a square
// sight radius around center, clamped to the grid. The overflow guards keep
// extreme (but legal) radius values from wrapping the arithmetic.
func sightRange(center, radius, limit int) (int, int) {
	lo := center - radius
	if lo < 0 {
		lo = 0
	}
	hi := center + radius
	if hi > limit || hi < center {
		hi = limit
	}
	if lo > limit {
		lo = limit
	}
	return lo, hi
}

// JoinTeam binds one player to one team. Joining the same team again is
// accepted.
func (l *VisibilityMaskLedger) JoinTeam(teamID, playerID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if !l.cfg.valid() || !nonBlank(teamID) || !nonBlank(playerID) {
		return ErrInvalidRequest
	}
	if player, exists := l.players[playerID]; exists {
		if player.TeamID == teamID {
			return nil
		}
		return ErrPlayerInAnotherTeam
	}

	team, exists := l.teams[teamID]
	if !exists {
		team = &teamVisibility{
			Explored: make(map[TileCoord]struct{}),
			Visible:  make(map[TileCoord]struct{}),
		}
		l.teams[teamID] = team
	}

	l.players[playerID] = &VisibilityPlayer{
		PlayerID:    playerID,
		TeamID:      teamID,
		X:           0,
		Y:           0,
		SightRadius: 0,
		Online:      true,
	}
	return nil
}

// MovePlayer places one player on a grid coordinate. Only the stored position
// changes; the current frame's visible mask is recomputed on the next reveal.
func (l *VisibilityMaskLedger) MovePlayer(playerID string, x, y int) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	player, exists := l.players[playerID]
	if !exists {
		return ErrPlayerNotFound
	}
	if !l.cfg.contains(x, y) {
		return ErrOutOfBounds
	}
	player.X = x
	player.Y = y
	return nil
}

// SetSightRadius changes the sight radius of one player. A radius of zero
// lights only the player's own tile.
func (l *VisibilityMaskLedger) SetSightRadius(playerID string, radius int) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	player, exists := l.players[playerID]
	if !exists {
		return ErrPlayerNotFound
	}
	if radius < 0 {
		return ErrInvalidRequest
	}
	player.SightRadius = radius
	return nil
}

// BeginFrame opens the next visibility frame and clears current visibility
// for every team. A frame number must be strictly greater than the current
// one; a rejected call leaves all state untouched.
func (l *VisibilityMaskLedger) BeginFrame(frame int) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if frame <= l.frame {
		return ErrStaleFrame
	}
	l.frame = frame
	for _, team := range l.teams {
		team.Visible = make(map[TileCoord]struct{})
	}
	return nil
}

// RevealForTeam recomputes the current visible set of one team from its
// online players' square sight areas and marks every lit tile explored.
// Offline players contribute nothing.
func (l *VisibilityMaskLedger) RevealForTeam(teamID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	team, exists := l.teams[teamID]
	if !exists {
		return ErrTeamNotFound
	}

	visible := make(map[TileCoord]struct{})
	for _, player := range l.players {
		if player.TeamID != teamID || !player.Online {
			continue
		}
		minX, maxX := sightRange(player.X, player.SightRadius, l.cfg.Width-1)
		minY, maxY := sightRange(player.Y, player.SightRadius, l.cfg.Height-1)
		for x := minX; x <= maxX; x++ {
			for y := minY; y <= maxY; y++ {
				coord := TileCoord{X: x, Y: y}
				visible[coord] = struct{}{}
				team.Explored[coord] = struct{}{}
			}
		}
	}
	team.Visible = visible
	return nil
}

// TileState reports how one team knows one tile.
func (l *VisibilityMaskLedger) TileState(teamID string, x, y int) (TileState, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	team, exists := l.teams[teamID]
	if !exists {
		return TileUnexplored, ErrTeamNotFound
	}
	if !l.cfg.contains(x, y) {
		return TileUnexplored, ErrOutOfBounds
	}
	coord := TileCoord{X: x, Y: y}
	if _, visible := team.Visible[coord]; visible {
		return TileVisible, nil
	}
	if _, explored := team.Explored[coord]; explored {
		return TileExplored, nil
	}
	return TileUnexplored, nil
}

// VisibleTiles lists the currently visible tiles of one team ordered by x
// ascending and then by y ascending.
func (l *VisibilityMaskLedger) VisibleTiles(teamID string) ([]TileCoord, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	team, exists := l.teams[teamID]
	if !exists {
		return nil, ErrTeamNotFound
	}
	return sortedCoords(team.Visible), nil
}

// Player returns one player and its state. The returned value is a copy.
func (l *VisibilityMaskLedger) Player(playerID string) (VisibilityPlayer, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()

	player, exists := l.players[playerID]
	if !exists {
		return VisibilityPlayer{}, false
	}
	return *player, true
}

// DisconnectPlayer marks one player offline. The current mask is not edited
// here; the player's contribution leaves the visible set at the next frame.
func (l *VisibilityMaskLedger) DisconnectPlayer(playerID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	player, exists := l.players[playerID]
	if !exists {
		return ErrPlayerNotFound
	}
	if !player.Online {
		return ErrPlayerOffline
	}
	player.Online = false
	return nil
}

// ReconnectPlayer brings one offline player back online at a grid coordinate.
// Accumulated exploration is untouched and the current visible set is not
// recomputed until the next reveal.
func (l *VisibilityMaskLedger) ReconnectPlayer(playerID string, x, y int) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	player, exists := l.players[playerID]
	if !exists {
		return ErrPlayerNotFound
	}
	if player.Online {
		return ErrPlayerOnline
	}
	if !l.cfg.contains(x, y) {
		return ErrOutOfBounds
	}
	player.Online = true
	player.X = x
	player.Y = y
	return nil
}

// Stats reports teams, players, online players, explored tiles, visible tiles
// and the current frame.
func (l *VisibilityMaskLedger) Stats() VisibilityStats {
	l.mu.Lock()
	defer l.mu.Unlock()

	stats := VisibilityStats{
		Frame:   l.frame,
		Teams:   len(l.teams),
		Players: len(l.players),
	}
	for _, player := range l.players {
		if player.Online {
			stats.OnlinePlayers++
		}
	}
	for _, team := range l.teams {
		stats.ExploredTiles += len(team.Explored)
		stats.VisibleTiles += len(team.Visible)
	}
	return stats
}

// Snapshot exports teams, players, both tile sets and the frame as a
// deterministic versioned byte payload.
func (l *VisibilityMaskLedger) Snapshot() ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	snap := snapshotFile{
		Magic:   snapshotMagic,
		Version: snapshotVersion,
		Config:  l.cfg,
		Frame:   l.frame,
		Teams:   make([]snapshotTeam, 0, len(l.teams)),
		Players: make([]VisibilityPlayer, 0, len(l.players)),
	}

	teamIDs := make([]string, 0, len(l.teams))
	for teamID := range l.teams {
		teamIDs = append(teamIDs, teamID)
	}
	sort.Strings(teamIDs)
	for _, teamID := range teamIDs {
		team := l.teams[teamID]
		snap.Teams = append(snap.Teams, snapshotTeam{
			TeamID:   teamID,
			Explored: sortedCoords(team.Explored),
			Visible:  sortedCoords(team.Visible),
		})
	}

	playerIDs := make([]string, 0, len(l.players))
	for playerID := range l.players {
		playerIDs = append(playerIDs, playerID)
	}
	sort.Strings(playerIDs)
	for _, playerID := range playerIDs {
		snap.Players = append(snap.Players, *l.players[playerID])
	}

	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the whole ledger state from a snapshot. Any unrecognized
// or malformed payload returns ErrBadSnapshot and leaves the current ledger
// untouched.
func (l *VisibilityMaskLedger) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snap snapshotFile
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Magic != snapshotMagic || snap.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if !snap.Config.valid() || snap.Frame < 0 {
		return ErrBadSnapshot
	}

	teams := make(map[string]*teamVisibility, len(snap.Teams))
	for _, entry := range snap.Teams {
		if entry.TeamID == "" {
			return ErrBadSnapshot
		}
		if _, duplicate := teams[entry.TeamID]; duplicate {
			return ErrBadSnapshot
		}
		team := &teamVisibility{
			Explored: make(map[TileCoord]struct{}, len(entry.Explored)),
			Visible:  make(map[TileCoord]struct{}, len(entry.Visible)),
		}
		for _, coord := range entry.Explored {
			if !snap.Config.contains(coord.X, coord.Y) {
				return ErrBadSnapshot
			}
			team.Explored[coord] = struct{}{}
		}
		for _, coord := range entry.Visible {
			if !snap.Config.contains(coord.X, coord.Y) {
				return ErrBadSnapshot
			}
			team.Visible[coord] = struct{}{}
			// Every currently visible tile is necessarily explored.
			team.Explored[coord] = struct{}{}
		}
		teams[entry.TeamID] = team
	}

	players := make(map[string]*VisibilityPlayer, len(snap.Players))
	for index := range snap.Players {
		player := snap.Players[index]
		if player.PlayerID == "" || player.TeamID == "" {
			return ErrBadSnapshot
		}
		if _, duplicate := players[player.PlayerID]; duplicate {
			return ErrBadSnapshot
		}
		if _, teamExists := teams[player.TeamID]; !teamExists {
			return ErrBadSnapshot
		}
		if player.SightRadius < 0 || !snap.Config.contains(player.X, player.Y) {
			return ErrBadSnapshot
		}
		copy := player
		players[player.PlayerID] = &copy
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	l.cfg = snap.Config
	l.frame = snap.Frame
	l.teams = teams
	l.players = players
	return nil
}
