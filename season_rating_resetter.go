package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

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

// SeasonRatingResetter owns season enrollment, activity marks and rating
// compression results.
type SeasonRatingResetter struct {
	cfg ResetterConfig
	now time.Time
	mu  sync.Mutex
}

// NewSeasonRatingResetter builds an empty resetter with the given bound.
func NewSeasonRatingResetter(cfg ResetterConfig) *SeasonRatingResetter {
	return &SeasonRatingResetter{cfg: cfg}
}

// Config returns the bounds the resetter was built with.
func (r *SeasonRatingResetter) Config() ResetterConfig {
	return r.cfg
}

// SetNow moves the module clock used for rating records.
func (r *SeasonRatingResetter) SetNow(now time.Time) {
	r.now = now
}

// CreateSeason registers one season in the active state.
func (r *SeasonRatingResetter) CreateSeason(seasonID string) error {
	return errNotImplemented
}

// Enroll adds one player to an active season.
func (r *SeasonRatingResetter) Enroll(seasonID, playerID string, rank, mmr int) error {
	return errNotImplemented
}

// RecordMatch marks one player active and counts one more match.
func (r *SeasonRatingResetter) RecordMatch(seasonID, playerID string) error {
	return errNotImplemented
}

// BeginCompression moves an active season to compressing and fixes the
// compressed ranks.
func (r *SeasonRatingResetter) BeginCompression(seasonID string) error {
	return errNotImplemented
}

// ApplyCompression writes the fixed compressed ranks and settles the season.
func (r *SeasonRatingResetter) ApplyCompression(seasonID string) ([]RatingChange, error) {
	return nil, errNotImplemented
}

// SeasonState returns one season's state and enrollment size.
func (r *SeasonRatingResetter) SeasonState(seasonID string) (SeasonInfo, error) {
	return SeasonInfo{}, errNotImplemented
}

// Rating returns a copy of one player's rating record in a season.
func (r *SeasonRatingResetter) Rating(seasonID, playerID string) (RatingEntry, error) {
	return RatingEntry{}, errNotImplemented
}

// Stats reports season state counts and the player total.
func (r *SeasonRatingResetter) Stats() ResetterStats {
	return ResetterStats{}
}

// Snapshot exports seasons, enrollments, activity marks and pending results.
func (r *SeasonRatingResetter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole resetter state from a snapshot.
func (r *SeasonRatingResetter) Restore(data []byte) error {
	return errNotImplemented
}
