package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while driving pet life-cycle transitions.
var (
	ErrInvalidRequest    = errors.New("invalid request")
	ErrPetExists         = errors.New("pet already exists")
	ErrPetNotFound       = errors.New("pet not found")
	ErrPetLimit          = errors.New("pet limit reached")
	ErrInvalidTransition = errors.New("invalid state transition")
	ErrPetDown           = errors.New("pet is down")
	ErrOwnerNotFound     = errors.New("owner not found")
	ErrBadSnapshot       = errors.New("malformed pet snapshot")
)

// PetConfig carries the bound on how many pets may exist at once. A
// non-positive value means no bound.
type PetConfig struct {
	MaxPets int
}

// Pet is the visible state of one companion.
type Pet struct {
	PetID    string
	OwnerID  string
	State    string
	TargetID string
	HP       int
	MaxHP    int
}

// PetStats reports pets by state.
type PetStats struct {
	Total     int
	Idle      int
	Following int
	Attacking int
	Down      int
}

// PetStateMachine owns companion states, targets and owner assignment.
type PetStateMachine struct {
	cfg PetConfig
	mu  sync.Mutex
}

// NewPetStateMachine builds an empty machine with the given pet bound.
func NewPetStateMachine(cfg PetConfig) *PetStateMachine {
	return &PetStateMachine{cfg: cfg}
}

// Config returns the pet bound the machine was built with.
func (m *PetStateMachine) Config() PetConfig {
	return m.cfg
}

// Spawn registers one companion owned by the given player.
func (m *PetStateMachine) Spawn(petID, ownerID string, maxHP int) error {
	return errNotImplemented
}

// Lookup returns the visible state of one companion.
func (m *PetStateMachine) Lookup(petID string) (Pet, bool) {
	return Pet{}, false
}

// Follow moves an idle companion into the follow state.
func (m *PetStateMachine) Follow(petID string) error {
	return errNotImplemented
}

// Attack sends a following companion against one target.
func (m *PetStateMachine) Attack(petID, targetID string) error {
	return errNotImplemented
}

// Retarget changes the target of an attacking companion.
func (m *PetStateMachine) Retarget(petID, targetID string) error {
	return errNotImplemented
}

// TargetLost handles a vanished target for an attacking companion.
func (m *PetStateMachine) TargetLost(petID string) error {
	return errNotImplemented
}

// NotifyOwnerDown recalls the living companions of one owner.
func (m *PetStateMachine) NotifyOwnerDown(ownerID string) ([]string, error) {
	return nil, errNotImplemented
}

// ApplyDamage reduces companion health and downs a companion at zero.
func (m *PetStateMachine) ApplyDamage(petID string, amount int) (Pet, error) {
	return Pet{}, errNotImplemented
}

// Revive brings a downed companion back to idle with full health.
func (m *PetStateMachine) Revive(petID string) error {
	return errNotImplemented
}

// Despawn removes one companion from the machine.
func (m *PetStateMachine) Despawn(petID string) error {
	return errNotImplemented
}

// Stats reports companions by state.
func (m *PetStateMachine) Stats() PetStats {
	return PetStats{}
}

// Snapshot exports companions, owners, targets, health and spawn order.
func (m *PetStateMachine) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole machine state from a snapshot.
func (m *PetStateMachine) Restore(data []byte) error {
	return errNotImplemented
}
