package task

import (
	"encoding/json"
	"errors"
	"sort"
	"sync"
)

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

	players     []playerRecord
	assignments map[string]SeedAssignment
	layout      []SeedAssignment
	state       string
	nextOrder   int
	withdrawn   int
}

type playerRecord struct {
	PlayerID string
	Rank     int
	Group    string
	Order    int
}

const seedSnapshotVersion = 1

type seedSnapshotPlayer struct {
	PlayerID string `json:"player_id"`
	Rank     int    `json:"rank"`
	Group    string `json:"group"`
	Order    int    `json:"order"`
}

type seedSnapshot struct {
	Version     int                  `json:"version"`
	State       string               `json:"state"`
	Withdrawn   int                  `json:"withdrawn"`
	NextOrder   int                  `json:"next_order"`
	Players     []seedSnapshotPlayer `json:"players"`
	Assignments []SeedAssignment     `json:"assignments"`
}

// NewTournamentSeedArbiter builds an empty arbiter with the given config.
func NewTournamentSeedArbiter(cfg ArbiterConfig) *TournamentSeedArbiter {
	return &TournamentSeedArbiter{
		cfg:         cfg,
		assignments: make(map[string]SeedAssignment),
		state:       ArbiterUnassigned,
		nextOrder:   1,
	}
}

// Config returns the configuration the arbiter was built with.
func (a *TournamentSeedArbiter) Config() ArbiterConfig {
	return a.cfg
}

// RegisterPlayer registers one player and its registration order.
func (a *TournamentSeedArbiter) RegisterPlayer(player SeedPlayer) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.currentStateLocked() != ArbiterUnassigned {
		return ErrState
	}
	if player.PlayerID == "" || player.Group == "" || player.Rank < 1 {
		return ErrInvalidRequest
	}
	if a.playerIndexLocked(player.PlayerID) >= 0 {
		return ErrPlayerExists
	}
	if a.cfg.MaxPlayers > 0 && len(a.players) >= a.cfg.MaxPlayers {
		return ErrLimitExceeded
	}

	order := a.nextOrder
	if order < 1 {
		order = 1
	}
	a.players = append(a.players, playerRecord{
		PlayerID: player.PlayerID,
		Rank:     player.Rank,
		Group:    player.Group,
		Order:    order,
	})
	a.nextOrder = order + 1
	return nil
}

// AssignSlots assigns every registered player to a compatible seed slot.
func (a *TournamentSeedArbiter) AssignSlots() ([]SeedAssignment, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.currentStateLocked() != ArbiterUnassigned {
		return nil, ErrState
	}

	layout, assignments, err := a.assignLocked(a.players)
	if err != nil {
		return nil, err
	}
	a.commitLayoutLocked(layout, assignments)
	a.state = ArbiterAssigned
	return cloneLayout(layout), nil
}

// Withdraw removes one player and re-packs the remaining seed slots.
func (a *TournamentSeedArbiter) Withdraw(playerID string) ([]SeedAssignment, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.currentStateLocked() != ArbiterAssigned {
		return nil, ErrState
	}
	index := a.playerIndexLocked(playerID)
	if index < 0 {
		return nil, ErrPlayerUnknown
	}

	remaining := make([]playerRecord, 0, len(a.players)-1)
	remaining = append(remaining, a.players[:index]...)
	remaining = append(remaining, a.players[index+1:]...)

	layout, assignments, err := a.assignLocked(remaining)
	if err != nil {
		return nil, err
	}

	a.players = remaining
	a.commitLayoutLocked(layout, assignments)
	a.withdrawn++
	return cloneLayout(layout), nil
}

// Lock freezes the assigned layout.
func (a *TournamentSeedArbiter) Lock() error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.currentStateLocked() != ArbiterAssigned {
		return ErrState
	}
	for i := range a.layout {
		a.layout[i].Locked = true
		a.assignments[a.layout[i].PlayerID] = a.layout[i]
	}
	a.state = ArbiterLocked
	return nil
}

// Assignment returns one player's assigned slot.
func (a *TournamentSeedArbiter) Assignment(playerID string) (SeedAssignment, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.currentStateLocked() == ArbiterUnassigned {
		return SeedAssignment{}, false
	}
	assignment, ok := a.assignments[playerID]
	return assignment, ok
}

// Layout returns every assignment ordered by slot number.
func (a *TournamentSeedArbiter) Layout() []SeedAssignment {
	a.mu.Lock()
	defer a.mu.Unlock()

	return cloneLayout(a.layout)
}

// State returns the current arbiter state.
func (a *TournamentSeedArbiter) State() string {
	a.mu.Lock()
	defer a.mu.Unlock()

	return a.currentStateLocked()
}

// Stats reports player, assignment and withdrawal counters.
func (a *TournamentSeedArbiter) Stats() ArbiterStats {
	a.mu.Lock()
	defer a.mu.Unlock()

	return ArbiterStats{
		Players:   len(a.players),
		Assigned:  len(a.assignments),
		Withdrawn: a.withdrawn,
		State:     a.currentStateLocked(),
	}
}

// Snapshot exports registration order, assignments and arbiter state.
func (a *TournamentSeedArbiter) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	players := make([]seedSnapshotPlayer, 0, len(a.players))
	for _, player := range a.players {
		players = append(players, seedSnapshotPlayer{
			PlayerID: player.PlayerID,
			Rank:     player.Rank,
			Group:    player.Group,
			Order:    player.Order,
		})
	}
	snapshot := seedSnapshot{
		Version:     seedSnapshotVersion,
		State:       a.currentStateLocked(),
		Withdrawn:   a.withdrawn,
		NextOrder:   a.nextOrder,
		Players:     players,
		Assignments: cloneLayout(a.layout),
	}
	if snapshot.NextOrder < 1 {
		snapshot.NextOrder = 1
	}
	return json.Marshal(snapshot)
}

// Restore replaces the whole arbiter state from a snapshot.
func (a *TournamentSeedArbiter) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snapshot seedSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	players, assignments, layout, err := a.validateSnapshotLocked(&snapshot)
	if err != nil {
		return ErrBadSnapshot
	}

	a.players = players
	a.assignments = assignments
	a.layout = layout
	a.state = snapshot.State
	a.withdrawn = snapshot.Withdrawn
	a.nextOrder = snapshot.NextOrder
	return nil
}

func (a *TournamentSeedArbiter) currentStateLocked() string {
	if a.state == "" {
		return ArbiterUnassigned
	}
	return a.state
}

func (a *TournamentSeedArbiter) playerIndexLocked(playerID string) int {
	for index := range a.players {
		if a.players[index].PlayerID == playerID {
			return index
		}
	}
	return -1
}

func (a *TournamentSeedArbiter) assignLocked(players []playerRecord) ([]SeedAssignment, map[string]SeedAssignment, error) {
	ordered := append([]playerRecord(nil), players...)
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].Rank != ordered[j].Rank {
			return ordered[i].Rank < ordered[j].Rank
		}
		return ordered[i].Order < ordered[j].Order
	})

	slotCount := a.cfg.SlotCount
	if slotCount < 0 {
		slotCount = 0
	}
	usedSlots := make([]bool, slotCount+1)
	pairedGroups := make([]string, (slotCount+1)/2)
	assignments := make(map[string]SeedAssignment, len(ordered))
	layout := make([]SeedAssignment, 0, len(ordered))

	for _, player := range ordered {
		placed := false
		for slot := 1; slot <= slotCount; slot++ {
			if usedSlots[slot] {
				continue
			}
			pair := (slot - 1) / 2
			if pairedGroups[pair] == player.Group {
				continue
			}

			assignment := SeedAssignment{
				PlayerID: player.PlayerID,
				Slot:     slot,
				Rank:     player.Rank,
				Group:    player.Group,
			}
			usedSlots[slot] = true
			if pairedGroups[pair] == "" {
				pairedGroups[pair] = player.Group
			}
			assignments[player.PlayerID] = assignment
			layout = append(layout, assignment)
			placed = true
			break
		}
		if !placed {
			return nil, nil, ErrSlotExhausted
		}
	}

	sort.Slice(layout, func(i, j int) bool {
		return layout[i].Slot < layout[j].Slot
	})
	return layout, assignments, nil
}

func (a *TournamentSeedArbiter) commitLayoutLocked(layout []SeedAssignment, assignments map[string]SeedAssignment) {
	a.layout = layout
	a.assignments = assignments
}

func cloneLayout(layout []SeedAssignment) []SeedAssignment {
	cloned := make([]SeedAssignment, len(layout))
	copy(cloned, layout)
	return cloned
}

func (a *TournamentSeedArbiter) validateSnapshotLocked(snapshot *seedSnapshot) ([]playerRecord, map[string]SeedAssignment, []SeedAssignment, error) {
	if snapshot.Version != seedSnapshotVersion {
		return nil, nil, nil, ErrBadSnapshot
	}
	if snapshot.State != ArbiterUnassigned && snapshot.State != ArbiterAssigned && snapshot.State != ArbiterLocked {
		return nil, nil, nil, ErrBadSnapshot
	}
	if snapshot.Withdrawn < 0 || snapshot.NextOrder < 1 {
		return nil, nil, nil, ErrBadSnapshot
	}

	players := make([]playerRecord, 0, len(snapshot.Players))
	playerByID := make(map[string]playerRecord, len(snapshot.Players))
	orders := make(map[int]struct{}, len(snapshot.Players))
	maxOrder := 0
	for _, player := range snapshot.Players {
		if player.PlayerID == "" || player.Group == "" || player.Rank < 1 || player.Order < 1 {
			return nil, nil, nil, ErrBadSnapshot
		}
		if _, exists := playerByID[player.PlayerID]; exists {
			return nil, nil, nil, ErrBadSnapshot
		}
		if _, exists := orders[player.Order]; exists {
			return nil, nil, nil, ErrBadSnapshot
		}
		record := playerRecord{
			PlayerID: player.PlayerID,
			Rank:     player.Rank,
			Group:    player.Group,
			Order:    player.Order,
		}
		players = append(players, record)
		playerByID[player.PlayerID] = record
		orders[player.Order] = struct{}{}
		if player.Order > maxOrder {
			maxOrder = player.Order
		}
	}
	if snapshot.NextOrder <= maxOrder {
		return nil, nil, nil, ErrBadSnapshot
	}
	if a.cfg.MaxPlayers > 0 && len(players) > a.cfg.MaxPlayers {
		return nil, nil, nil, ErrBadSnapshot
	}
	sort.Slice(players, func(i, j int) bool {
		return players[i].Order < players[j].Order
	})

	if snapshot.State == ArbiterUnassigned && len(snapshot.Assignments) != 0 {
		return nil, nil, nil, ErrBadSnapshot
	}

	assignments := make(map[string]SeedAssignment, len(snapshot.Assignments))
	layout := make([]SeedAssignment, 0, len(snapshot.Assignments))
	slots := make(map[int]struct{}, len(snapshot.Assignments))
	pairedGroups := make(map[int]string, len(snapshot.Assignments))
	for _, assignment := range snapshot.Assignments {
		if assignment.PlayerID == "" || assignment.Slot < 1 {
			return nil, nil, nil, ErrBadSnapshot
		}
		if a.cfg.SlotCount <= 0 || assignment.Slot > a.cfg.SlotCount {
			return nil, nil, nil, ErrBadSnapshot
		}
		player, exists := playerByID[assignment.PlayerID]
		if !exists {
			return nil, nil, nil, ErrBadSnapshot
		}
		if assignment.Rank != player.Rank || assignment.Group != player.Group {
			return nil, nil, nil, ErrBadSnapshot
		}
		if _, exists := assignments[assignment.PlayerID]; exists {
			return nil, nil, nil, ErrBadSnapshot
		}
		if _, exists := slots[assignment.Slot]; exists {
			return nil, nil, nil, ErrBadSnapshot
		}
		switch snapshot.State {
		case ArbiterAssigned:
			if assignment.Locked {
				return nil, nil, nil, ErrBadSnapshot
			}
		case ArbiterLocked:
			if !assignment.Locked {
				return nil, nil, nil, ErrBadSnapshot
			}
		}

		pair := (assignment.Slot - 1) / 2
		if group, exists := pairedGroups[pair]; exists && group == assignment.Group {
			return nil, nil, nil, ErrBadSnapshot
		}
		if _, exists := pairedGroups[pair]; !exists {
			pairedGroups[pair] = assignment.Group
		}

		assignments[assignment.PlayerID] = assignment
		slots[assignment.Slot] = struct{}{}
		layout = append(layout, assignment)
	}

	if snapshot.State == ArbiterAssigned || snapshot.State == ArbiterLocked {
		if len(assignments) != len(players) {
			return nil, nil, nil, ErrBadSnapshot
		}
	}
	if len(layout) > 0 {
		if _, exists := slots[1]; !exists {
			return nil, nil, nil, ErrBadSnapshot
		}
	}

	sort.Slice(layout, func(i, j int) bool {
		return layout[i].Slot < layout[j].Slot
	})
	return players, assignments, layout, nil
}
