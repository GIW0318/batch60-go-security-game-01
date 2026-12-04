package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

// Errors reported while building seasons and compressing ratings.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrSeasonExists   = errors.New("season already exists")
	ErrSeasonUnknown  = errors.New("season unknown")
	ErrSeasonState    = errors.New("season in wrong state")
	ErrPlayerExists   = errors.New("player already enrolled")
	ErrPlayerUnknown  = errors.New("player unknown")
	ErrLimitExceeded  = errors.New("season resetter limit exceeded")
	ErrBadSnapshot    = errors.New("malformed season snapshot")
)

// Season status values reported by SeasonInfo.
const (
	SeasonActive      = "active"
	SeasonCompressing = "compressing"
	SeasonSettled     = "settled"
)

const snapshotVersion = 1

// ResetterConfig carries the per-season player bound. A non-positive value
// means no bound.
type ResetterConfig struct {
	MaxPlayers int
}

// SeasonInfo describes one season and its enrollment size.
type SeasonInfo struct {
	SeasonID string
	State    string
	Players  int
}

// RatingEntry is one player's rating record inside a season.
type RatingEntry struct {
	PlayerID string
	Rank     int
	MMR      int
	Matches  int
	Active   bool
	Slot     int
}

// RatingChange reports one applied compression result.
type RatingChange struct {
	PlayerID string
	Slot     int
	OldRank  int
	NewRank  int
	OldMMR   int
	NewMMR   int
	Active   bool
	Matches  int
}

// ResetterStats reports season and player counters.
type ResetterStats struct {
	Seasons            int
	ActiveSeasons      int
	CompressingSeasons int
	SettledSeasons     int
	Players            int
}

type playerRecord struct {
	PlayerID string `json:"player_id"`
	Rank     int    `json:"rank"`
	MMR      int    `json:"mmr"`
	Matches  int    `json:"matches"`
	Active   bool   `json:"active"`
	Slot     int    `json:"slot"`
}

type seasonRecord struct {
	ID       string                   `json:"id"`
	State    string                   `json:"state"`
	NextSlot int                      `json:"next_slot"`
	Players  map[string]*playerRecord `json:"players"`
	Order    []string                 `json:"order"`
	Pending  []RatingChange           `json:"pending,omitempty"`
}

type snapshotData struct {
	Version int             `json:"version"`
	Config  ResetterConfig  `json:"config"`
	Now     time.Time       `json:"now"`
	Seasons []*seasonRecord `json:"seasons"`
}

// SeasonRatingResetter owns season enrollment, activity marks and rating
// compression results.
type SeasonRatingResetter struct {
	cfg     ResetterConfig
	now     time.Time
	mu      sync.Mutex
	seasons map[string]*seasonRecord
}

// NewSeasonRatingResetter builds an empty resetter with the given bound.
func NewSeasonRatingResetter(cfg ResetterConfig) *SeasonRatingResetter {
	return &SeasonRatingResetter{
		cfg:     cfg,
		seasons: make(map[string]*seasonRecord),
	}
}

// Config returns the bounds the resetter was built with.
func (r *SeasonRatingResetter) Config() ResetterConfig {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cfg
}

// SetNow moves the module clock used for rating records.
func (r *SeasonRatingResetter) SetNow(now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.now = now
}

// CreateSeason registers one season in the active state.
func (r *SeasonRatingResetter) CreateSeason(seasonID string) error {
	if strings.TrimSpace(seasonID) == "" {
		return ErrInvalidRequest
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.seasons[seasonID]; exists {
		return ErrSeasonExists
	}

	r.seasons[seasonID] = &seasonRecord{
		ID:       seasonID,
		State:    SeasonActive,
		NextSlot: 1,
		Players:  make(map[string]*playerRecord),
		Order:    make([]string, 0),
	}
	return nil
}

// Enroll adds one player to an active season.
func (r *SeasonRatingResetter) Enroll(seasonID, playerID string, rank, mmr int) error {
	if strings.TrimSpace(seasonID) == "" ||
		strings.TrimSpace(playerID) == "" ||
		rank < 1 || mmr < 0 {
		return ErrInvalidRequest
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	season, ok := r.seasons[seasonID]
	if !ok {
		return ErrSeasonUnknown
	}
	if season.State != SeasonActive {
		return ErrSeasonState
	}
	if _, exists := season.Players[playerID]; exists {
		return ErrPlayerExists
	}
	if r.cfg.MaxPlayers > 0 && len(season.Order) >= r.cfg.MaxPlayers {
		return ErrLimitExceeded
	}

	slot := season.NextSlot
	season.NextSlot++
	season.Players[playerID] = &playerRecord{
		PlayerID: playerID,
		Rank:     rank,
		MMR:      mmr,
		Slot:     slot,
	}
	season.Order = append(season.Order, playerID)
	return nil
}

// RecordMatch marks one player active and counts one more match.
func (r *SeasonRatingResetter) RecordMatch(seasonID, playerID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	season, ok := r.seasons[seasonID]
	if !ok {
		return ErrSeasonUnknown
	}
	if season.State != SeasonActive {
		return ErrSeasonState
	}
	player, ok := season.Players[playerID]
	if !ok {
		return ErrPlayerUnknown
	}

	player.Active = true
	player.Matches++
	return nil
}

// BeginCompression moves an active season to compressing and fixes the
// compressed ranks.
func (r *SeasonRatingResetter) BeginCompression(seasonID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	season, ok := r.seasons[seasonID]
	if !ok {
		return ErrSeasonUnknown
	}
	if season.State != SeasonActive {
		return ErrSeasonState
	}

	changes := make([]RatingChange, 0, len(season.Order))
	for _, playerID := range season.Order {
		player := season.Players[playerID]
		changes = append(changes, RatingChange{
			PlayerID: player.PlayerID,
			Slot:     player.Slot,
			OldRank:  player.Rank,
			NewRank:  compressedRank(player.Rank, player.Active),
			OldMMR:   player.MMR,
			NewMMR:   player.MMR,
			Active:   player.Active,
			Matches:  player.Matches,
		})
	}

	season.Pending = changes
	season.State = SeasonCompressing
	return nil
}

// ApplyCompression writes the fixed compressed ranks and settles the season.
func (r *SeasonRatingResetter) ApplyCompression(seasonID string) ([]RatingChange, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	season, ok := r.seasons[seasonID]
	if !ok {
		return nil, ErrSeasonUnknown
	}
	if season.State != SeasonCompressing {
		return nil, ErrSeasonState
	}
	if len(season.Pending) != len(season.Order) {
		return nil, ErrBadSnapshot
	}

	changes := make([]RatingChange, 0, len(season.Pending))
	changes = append(changes, season.Pending...)
	for _, change := range season.Pending {
		player := season.Players[change.PlayerID]
		if player == nil {
			return nil, ErrBadSnapshot
		}
		player.Rank = change.NewRank
		player.MMR = change.NewMMR
		player.Active = change.Active
		player.Matches = change.Matches
	}

	season.State = SeasonSettled
	season.Pending = nil
	return changes, nil
}

// SeasonState returns one season's state and enrollment size.
func (r *SeasonRatingResetter) SeasonState(seasonID string) (SeasonInfo, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	season, ok := r.seasons[seasonID]
	if !ok {
		return SeasonInfo{}, ErrSeasonUnknown
	}
	return SeasonInfo{
		SeasonID: season.ID,
		State:    season.State,
		Players:  len(season.Order),
	}, nil
}

// Rating returns a copy of one player's rating record in a season.
func (r *SeasonRatingResetter) Rating(seasonID, playerID string) (RatingEntry, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	season, ok := r.seasons[seasonID]
	if !ok {
		return RatingEntry{}, ErrSeasonUnknown
	}
	player, ok := season.Players[playerID]
	if !ok {
		return RatingEntry{}, ErrPlayerUnknown
	}
	return RatingEntry{
		PlayerID: player.PlayerID,
		Rank:     player.Rank,
		MMR:      player.MMR,
		Matches:  player.Matches,
		Active:   player.Active,
		Slot:     player.Slot,
	}, nil
}

// Stats reports season state counts and the player total.
func (r *SeasonRatingResetter) Stats() ResetterStats {
	r.mu.Lock()
	defer r.mu.Unlock()

	stats := ResetterStats{Seasons: len(r.seasons)}
	for _, season := range r.seasons {
		stats.Players += len(season.Order)
		switch season.State {
		case SeasonActive:
			stats.ActiveSeasons++
		case SeasonCompressing:
			stats.CompressingSeasons++
		case SeasonSettled:
			stats.SettledSeasons++
		}
	}
	return stats
}

// Snapshot exports seasons, enrollments, activity marks and pending results.
func (r *SeasonRatingResetter) Snapshot() ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	seasonIDs := make([]string, 0, len(r.seasons))
	for seasonID := range r.seasons {
		seasonIDs = append(seasonIDs, seasonID)
	}
	sort.Strings(seasonIDs)

	snapshot := snapshotData{
		Version: snapshotVersion,
		Config:  r.cfg,
		Now:     r.now,
		Seasons: make([]*seasonRecord, 0, len(seasonIDs)),
	}
	for _, seasonID := range seasonIDs {
		snapshot.Seasons = append(snapshot.Seasons, r.seasons[seasonID])
	}

	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, ErrBadSnapshot
	}
	return data, nil
}

// Restore replaces the whole resetter state from a snapshot.
func (r *SeasonRatingResetter) Restore(data []byte) error {
	if len(bytes.TrimSpace(data)) == 0 {
		return ErrBadSnapshot
	}

	var snapshot snapshotData
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if err := validateSnapshot(&snapshot); err != nil {
		return ErrBadSnapshot
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	seasons := make(map[string]*seasonRecord, len(snapshot.Seasons))
	for _, season := range snapshot.Seasons {
		seasons[season.ID] = season
	}
	r.cfg = snapshot.Config
	r.now = snapshot.Now
	r.seasons = seasons
	return nil
}

func compressedRank(oldRank int, active bool) int {
	newRank := oldRank / 2
	if newRank < 1 {
		newRank = 1
	}
	if !active {
		newRank--
		if newRank < 1 {
			newRank = 1
		}
	}
	return newRank
}

func validateSnapshot(snapshot *snapshotData) error {
	if snapshot.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if snapshot.Seasons == nil {
		return ErrBadSnapshot
	}

	seasonIDs := make(map[string]struct{}, len(snapshot.Seasons))
	for _, season := range snapshot.Seasons {
		if season == nil || strings.TrimSpace(season.ID) == "" {
			return ErrBadSnapshot
		}
		if _, exists := seasonIDs[season.ID]; exists {
			return ErrBadSnapshot
		}
		seasonIDs[season.ID] = struct{}{}

		switch season.State {
		case SeasonActive, SeasonCompressing, SeasonSettled:
		default:
			return ErrBadSnapshot
		}
		if season.Players == nil {
			season.Players = make(map[string]*playerRecord)
		}
		if season.NextSlot != len(season.Order)+1 {
			return ErrBadSnapshot
		}

		playerIDs := make(map[string]struct{}, len(season.Order))
		for index, playerID := range season.Order {
			if strings.TrimSpace(playerID) == "" {
				return ErrBadSnapshot
			}
			if _, exists := playerIDs[playerID]; exists {
				return ErrBadSnapshot
			}
			playerIDs[playerID] = struct{}{}

			player := season.Players[playerID]
			if player == nil || player.PlayerID != playerID || player.Slot != index+1 {
				return ErrBadSnapshot
			}
			if player.Rank < 1 || player.MMR < 0 || player.Matches < 0 {
				return ErrBadSnapshot
			}
		}
		if len(season.Players) != len(season.Order) {
			return ErrBadSnapshot
		}

		switch season.State {
		case SeasonActive:
			if len(season.Pending) != 0 {
				return ErrBadSnapshot
			}
		case SeasonCompressing:
			if len(season.Pending) != len(season.Order) {
				return ErrBadSnapshot
			}
			for index, change := range season.Pending {
				playerID := season.Order[index]
				player := season.Players[playerID]
				if change.PlayerID != playerID ||
					change.Slot != player.Slot ||
					change.OldRank != player.Rank ||
					change.NewRank != compressedRank(player.Rank, player.Active) ||
					change.OldMMR != player.MMR ||
					change.NewMMR != player.MMR ||
					change.Active != player.Active ||
					change.Matches != player.Matches {
					return ErrBadSnapshot
				}
			}
		case SeasonSettled:
			if len(season.Pending) != 0 {
				return ErrBadSnapshot
			}
		}
	}
	return nil
}
