package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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

	mu sync.Mutex
}

// NewCraftSlotArbiter builds an empty bench with the given slot count.
func NewCraftSlotArbiter(cfg CraftConfig) *CraftSlotArbiter {
	return &CraftSlotArbiter{cfg: cfg}
}

// Config returns the bench the arbiter was built with.
func (a *CraftSlotArbiter) Config() CraftConfig {
	return a.cfg
}

// AddMaterials adds one material kind to one player.
func (a *CraftSlotArbiter) AddMaterials(playerID, kind string, qty int) error {
	return errNotImplemented
}

// Materials returns a copy of one player's materials.
func (a *CraftSlotArbiter) Materials(playerID string) (map[string]int, error) {
	return nil, errNotImplemented
}

// StartCraft reserves materials and the lowest free slot for one recipe.
func (a *CraftSlotArbiter) StartCraft(playerID, recipe string, materials map[string]int) (CraftJob, error) {
	return CraftJob{}, errNotImplemented
}

// Complete closes one running job and frees its slot.
func (a *CraftSlotArbiter) Complete(jobID int64) (CraftJob, error) {
	return CraftJob{}, errNotImplemented
}

// Cancel closes one running job, returns its materials and frees its slot.
func (a *CraftSlotArbiter) Cancel(jobID int64) (CraftJob, error) {
	return CraftJob{}, errNotImplemented
}

// Job returns one job with a copy of its material table.
func (a *CraftSlotArbiter) Job(jobID int64) (CraftJob, bool) {
	return CraftJob{}, false
}

// Jobs returns every job ordered by id.
func (a *CraftSlotArbiter) Jobs() []CraftJob {
	return nil
}

// FreeSlots returns the number of slots not held by running jobs.
func (a *CraftSlotArbiter) FreeSlots() int {
	return 0
}

// Stats reports players, jobs, running, completed and canceled counts and
// free slots.
func (a *CraftSlotArbiter) Stats() CraftStats {
	return CraftStats{}
}

// Snapshot exports materials, jobs and the slot count.
func (a *CraftSlotArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole bench state from a snapshot.
func (a *CraftSlotArbiter) Restore(data []byte) error {
	return errNotImplemented
}
