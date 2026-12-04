package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

// Errors reported while filling the craft bench and moving jobs through their
// states.
var (
	ErrInvalidRequest        = errors.New("invalid request")
	ErrPlayerNotFound        = errors.New("player not found")
	ErrMaterialsInsufficient = errors.New("crafting materials insufficient")
	ErrNoSlotAvailable       = errors.New("no craft slot available")
	ErrJobNotFound           = errors.New("craft job not found")
	ErrJobClosed             = errors.New("craft job already closed")
	ErrBadSnapshot           = errors.New("malformed craft snapshot")
)

// CraftConfig is the number of craft slots on the bench.
type CraftConfig struct {
	Slots int
}

// CraftState is the life state of one craft job.
type CraftState int

// Craft states from running to closed.
const (
	CraftRunning CraftState = iota
	CraftCompleted
	CraftCanceled
)

// CraftJob is one crafting job and the materials it reserved.
type CraftJob struct {
	ID        int64
	PlayerID  string
	Recipe    string
	Materials map[string]int
	Slot      int
	State     CraftState
}

// CraftStats reports the bench occupancy.
type CraftStats struct {
	Players   int
	Jobs      int
	Running   int
	Completed int
	Canceled  int
	FreeSlots int
}

// CraftSlotArbiter owns players, their materials and the craft slots.
type CraftSlotArbiter struct {
	cfg CraftConfig

	mu      sync.Mutex
	nextID  int64
	players map[string]map[string]int
	jobs    map[int64]CraftJob
}

// NewCraftSlotArbiter builds an empty bench with the given slot count.
func NewCraftSlotArbiter(cfg CraftConfig) *CraftSlotArbiter {
	return &CraftSlotArbiter{
		cfg:     cfg,
		nextID:  1,
		players: make(map[string]map[string]int),
		jobs:    make(map[int64]CraftJob),
	}
}

// Config returns the bench the arbiter was built with.
func (a *CraftSlotArbiter) Config() CraftConfig {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg
}

// AddMaterials adds one material kind to one player.
func (a *CraftSlotArbiter) AddMaterials(playerID, kind string, qty int) error {
	if strings.TrimSpace(playerID) == "" || strings.TrimSpace(kind) == "" || qty <= 0 {
		return ErrInvalidRequest
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	materials := a.players[playerID]
	if materials == nil {
		materials = make(map[string]int)
		a.players[playerID] = materials
	}
	if qty > maxInt()-materials[kind] {
		return ErrInvalidRequest
	}
	materials[kind] += qty
	return nil
}

// Materials returns a copy of one player's materials.
func (a *CraftSlotArbiter) Materials(playerID string) (map[string]int, error) {
	if strings.TrimSpace(playerID) == "" {
		return nil, ErrInvalidRequest
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	materials, ok := a.players[playerID]
	if !ok {
		return nil, ErrPlayerNotFound
	}
	return copyMaterials(materials), nil
}

// StartCraft reserves materials and the lowest free slot for one recipe.
func (a *CraftSlotArbiter) StartCraft(playerID, recipe string, materials map[string]int) (CraftJob, error) {
	if strings.TrimSpace(playerID) == "" || strings.TrimSpace(recipe) == "" || len(materials) == 0 {
		return CraftJob{}, ErrInvalidRequest
	}
	for kind, qty := range materials {
		if strings.TrimSpace(kind) == "" || qty <= 0 {
			return CraftJob{}, ErrInvalidRequest
		}
	}

	reserved := copyMaterials(materials)
	a.mu.Lock()
	defer a.mu.Unlock()

	playerMaterials := a.players[playerID]
	for kind, qty := range reserved {
		if playerMaterials[kind] < qty {
			return CraftJob{}, ErrMaterialsInsufficient
		}
	}

	slot := a.lowestFreeSlotLocked()
	if slot < 0 {
		return CraftJob{}, ErrNoSlotAvailable
	}

	// All validation is complete. Commit the material reservation, slot
	// allocation and job creation while still holding the lock.
	for kind, qty := range reserved {
		playerMaterials[kind] -= qty
		if playerMaterials[kind] == 0 {
			delete(playerMaterials, kind)
		}
	}

	job := CraftJob{
		ID:        a.nextID,
		PlayerID:  playerID,
		Recipe:    recipe,
		Materials: reserved,
		Slot:      slot,
		State:     CraftRunning,
	}
	a.nextID++
	a.jobs[job.ID] = job
	return copyJob(job), nil
}

// Complete closes one running job and frees its slot.
func (a *CraftSlotArbiter) Complete(jobID int64) (CraftJob, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	job, ok := a.jobs[jobID]
	if !ok {
		return CraftJob{}, ErrJobNotFound
	}
	if job.State != CraftRunning {
		return CraftJob{}, ErrJobClosed
	}

	job.State = CraftCompleted
	a.jobs[jobID] = job
	return copyJob(job), nil
}

// Cancel closes one running job, returns its materials and frees its slot.
func (a *CraftSlotArbiter) Cancel(jobID int64) (CraftJob, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	job, ok := a.jobs[jobID]
	if !ok {
		return CraftJob{}, ErrJobNotFound
	}
	if job.State != CraftRunning {
		return CraftJob{}, ErrJobClosed
	}

	playerMaterials := a.players[job.PlayerID]
	if playerMaterials == nil {
		playerMaterials = make(map[string]int)
		a.players[job.PlayerID] = playerMaterials
	}
	for kind, qty := range job.Materials {
		playerMaterials[kind] += qty
	}

	job.State = CraftCanceled
	a.jobs[jobID] = job
	return copyJob(job), nil
}

// Job returns one job with a copy of its material table.
func (a *CraftSlotArbiter) Job(jobID int64) (CraftJob, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	job, ok := a.jobs[jobID]
	if !ok {
		return CraftJob{}, false
	}
	return copyJob(job), true
}

// Jobs returns every job ordered by id.
func (a *CraftSlotArbiter) Jobs() []CraftJob {
	a.mu.Lock()
	defer a.mu.Unlock()

	jobs := make([]CraftJob, 0, len(a.jobs))
	for _, job := range a.jobs {
		jobs = append(jobs, copyJob(job))
	}
	sort.Slice(jobs, func(i, j int) bool { return jobs[i].ID < jobs[j].ID })
	return jobs
}

// FreeSlots returns the number of slots not held by running jobs.
func (a *CraftSlotArbiter) FreeSlots() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.freeSlotsLocked()
}

// Stats reports players, jobs, running, completed and canceled counts and
// free slots.
func (a *CraftSlotArbiter) Stats() CraftStats {
	a.mu.Lock()
	defer a.mu.Unlock()

	stats := CraftStats{
		Players:   len(a.players),
		Jobs:      len(a.jobs),
		FreeSlots: a.freeSlotsLocked(),
	}
	for _, job := range a.jobs {
		switch job.State {
		case CraftRunning:
			stats.Running++
		case CraftCompleted:
			stats.Completed++
		case CraftCanceled:
			stats.Canceled++
		}
	}
	return stats
}

// Snapshot exports materials, jobs and the slot count.
func (a *CraftSlotArbiter) Snapshot() ([]byte, error) {
	a.mu.Lock()

	snapshot := craftSnapshot{
		Version: craftSnapshotVersion,
		Slots:   a.cfg.Slots,
		NextID:  a.nextID,
		Jobs:    make([]CraftJob, 0, len(a.jobs)),
		Players: make(map[string]map[string]int, len(a.players)),
	}
	for _, job := range a.jobs {
		snapshot.Jobs = append(snapshot.Jobs, copyJob(job))
	}
	sort.Slice(snapshot.Jobs, func(i, j int) bool { return snapshot.Jobs[i].ID < snapshot.Jobs[j].ID })
	for playerID, materials := range a.players {
		snapshot.Players[playerID] = copyMaterials(materials)
	}
	a.mu.Unlock()

	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the whole bench state from a snapshot.
func (a *CraftSlotArbiter) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snapshot craftSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Version != craftSnapshotVersion || snapshot.NextID < 1 {
		return ErrBadSnapshot
	}

	jobs := make(map[int64]CraftJob, len(snapshot.Jobs))
	occupied := make(map[int]struct{})
	var maxID int64
	for _, job := range snapshot.Jobs {
		if !validJob(job, snapshot.Slots) {
			return ErrBadSnapshot
		}
		if _, exists := jobs[job.ID]; exists {
			return ErrBadSnapshot
		}
		if _, exists := snapshot.Players[job.PlayerID]; !exists {
			return ErrBadSnapshot
		}
		if job.State == CraftRunning {
			if _, exists := occupied[job.Slot]; exists {
				return ErrBadSnapshot
			}
			occupied[job.Slot] = struct{}{}
		}
		jobs[job.ID] = copyJob(job)
		if job.ID > maxID {
			maxID = job.ID
		}
	}
	if snapshot.NextID <= maxID || snapshot.NextID <= 0 {
		return ErrBadSnapshot
	}

	for playerID, materials := range snapshot.Players {
		if strings.TrimSpace(playerID) == "" || materials == nil {
			return ErrBadSnapshot
		}
		for kind, qty := range materials {
			if strings.TrimSpace(kind) == "" || qty <= 0 {
				return ErrBadSnapshot
			}
		}
		snapshot.Players[playerID] = copyMaterials(materials)
	}

	a.mu.Lock()
	a.cfg = CraftConfig{Slots: snapshot.Slots}
	a.nextID = snapshot.NextID
	a.players = snapshot.Players
	a.jobs = jobs
	a.mu.Unlock()
	return nil
}

const craftSnapshotVersion = "craft-slot-arbiter-v1"

type craftSnapshot struct {
	Version string                    `json:"version"`
	Slots   int                       `json:"slots"`
	NextID  int64                     `json:"next_id"`
	Jobs    []CraftJob                `json:"jobs"`
	Players map[string]map[string]int `json:"players"`
}

func validJob(job CraftJob, slots int) bool {
	if job.ID <= 0 || strings.TrimSpace(job.PlayerID) == "" || strings.TrimSpace(job.Recipe) == "" {
		return false
	}
	if job.State < CraftRunning || job.State > CraftCanceled {
		return false
	}
	if job.Slot < 0 || slots <= 0 || job.Slot >= slots {
		return false
	}
	if len(job.Materials) == 0 {
		return false
	}
	for kind, qty := range job.Materials {
		if strings.TrimSpace(kind) == "" || qty <= 0 {
			return false
		}
	}
	return true
}

func (a *CraftSlotArbiter) lowestFreeSlotLocked() int {
	if a.cfg.Slots <= 0 {
		return -1
	}
	occupied := make(map[int]struct{})
	for _, job := range a.jobs {
		if job.State == CraftRunning {
			occupied[job.Slot] = struct{}{}
		}
	}
	for slot := 0; slot < a.cfg.Slots; slot++ {
		if _, used := occupied[slot]; !used {
			return slot
		}
	}
	return -1
}

func (a *CraftSlotArbiter) freeSlotsLocked() int {
	if a.cfg.Slots <= 0 {
		return 0
	}
	running := 0
	for _, job := range a.jobs {
		if job.State == CraftRunning {
			running++
		}
	}
	free := a.cfg.Slots - running
	if free < 0 {
		return 0
	}
	return free
}

func copyMaterials(materials map[string]int) map[string]int {
	copied := make(map[string]int, len(materials))
	for kind, qty := range materials {
		copied[kind] = qty
	}
	return copied
}

func copyJob(job CraftJob) CraftJob {
	job.Materials = copyMaterials(job.Materials)
	return job
}

func maxInt() int {
	return int(^uint(0) >> 1)
}
