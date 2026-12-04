package task

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
)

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

// Companion states.
const (
	petStateIdle   = "idle"
	petStateFollow = "follow"
	petStateAttack = "attack"
	petStateDown   = "down"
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
	cfg   PetConfig
	mu    sync.Mutex
	pets  map[string]*Pet
	order []string
}

// NewPetStateMachine builds an empty machine with the given pet bound.
func NewPetStateMachine(cfg PetConfig) *PetStateMachine {
	return &PetStateMachine{cfg: cfg, pets: make(map[string]*Pet)}
}

// Config returns the pet bound the machine was built with.
func (m *PetStateMachine) Config() PetConfig {
	return m.cfg
}

// Spawn registers one companion owned by the given player.
func (m *PetStateMachine) Spawn(petID, ownerID string, maxHP int) error {
	if strings.TrimSpace(petID) == "" || strings.TrimSpace(ownerID) == "" || maxHP <= 0 {
		return ErrInvalidRequest
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.pets[petID]; ok {
		return ErrPetExists
	}
	if m.cfg.MaxPets > 0 && len(m.order) >= m.cfg.MaxPets {
		return ErrPetLimit
	}
	m.pets[petID] = &Pet{
		PetID:   petID,
		OwnerID: ownerID,
		State:   petStateIdle,
		HP:      maxHP,
		MaxHP:   maxHP,
	}
	m.order = append(m.order, petID)
	return nil
}

// Lookup returns the visible state of one companion.
func (m *PetStateMachine) Lookup(petID string) (Pet, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	pet, ok := m.pets[petID]
	if !ok {
		return Pet{}, false
	}
	return *pet, true
}

// Follow moves an idle companion into the follow state.
func (m *PetStateMachine) Follow(petID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	pet, ok := m.pets[petID]
	if !ok {
		return ErrPetNotFound
	}
	switch pet.State {
	case petStateDown:
		return ErrPetDown
	case petStateFollow:
		return nil
	case petStateIdle:
		pet.State = petStateFollow
		return nil
	default:
		return ErrInvalidTransition
	}
}

// Attack sends a following companion against one target.
func (m *PetStateMachine) Attack(petID, targetID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	pet, ok := m.pets[petID]
	if !ok {
		return ErrPetNotFound
	}
	if pet.State == petStateDown {
		return ErrPetDown
	}
	if strings.TrimSpace(targetID) == "" {
		return ErrInvalidRequest
	}
	if pet.State != petStateFollow {
		return ErrInvalidTransition
	}
	pet.State = petStateAttack
	pet.TargetID = targetID
	return nil
}

// Retarget changes the target of an attacking companion.
func (m *PetStateMachine) Retarget(petID, targetID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	pet, ok := m.pets[petID]
	if !ok {
		return ErrPetNotFound
	}
	if pet.State != petStateAttack {
		return ErrInvalidTransition
	}
	if strings.TrimSpace(targetID) == "" {
		return ErrInvalidRequest
	}
	pet.TargetID = targetID
	return nil
}

// TargetLost handles a vanished target for an attacking companion.
func (m *PetStateMachine) TargetLost(petID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	pet, ok := m.pets[petID]
	if !ok {
		return ErrPetNotFound
	}
	if pet.State != petStateAttack {
		return ErrInvalidTransition
	}
	pet.State = petStateIdle
	pet.TargetID = ""
	return nil
}

// NotifyOwnerDown recalls the living companions of one owner.
func (m *PetStateMachine) NotifyOwnerDown(ownerID string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	found := false
	var recalled []string
	for _, petID := range m.order {
		pet := m.pets[petID]
		if pet.OwnerID != ownerID {
			continue
		}
		found = true
		if pet.State == petStateDown {
			continue
		}
		pet.State = petStateIdle
		pet.TargetID = ""
		recalled = append(recalled, petID)
	}
	if !found {
		return nil, ErrOwnerNotFound
	}
	return recalled, nil
}

// ApplyDamage reduces companion health and downs a companion at zero.
func (m *PetStateMachine) ApplyDamage(petID string, amount int) (Pet, error) {
	if amount <= 0 {
		return Pet{}, ErrInvalidRequest
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	pet, ok := m.pets[petID]
	if !ok {
		return Pet{}, ErrPetNotFound
	}
	if pet.State == petStateDown {
		return Pet{}, ErrPetDown
	}
	pet.HP -= amount
	if pet.HP <= 0 {
		pet.HP = 0
		pet.State = petStateDown
		pet.TargetID = ""
	}
	return *pet, nil
}

// Revive brings a downed companion back to idle with full health.
func (m *PetStateMachine) Revive(petID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	pet, ok := m.pets[petID]
	if !ok {
		return ErrPetNotFound
	}
	if pet.State != petStateDown {
		return ErrInvalidTransition
	}
	pet.State = petStateIdle
	pet.HP = pet.MaxHP
	pet.TargetID = ""
	return nil
}

// Despawn removes one companion from the machine.
func (m *PetStateMachine) Despawn(petID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.pets[petID]; !ok {
		return ErrPetNotFound
	}
	delete(m.pets, petID)
	for i, id := range m.order {
		if id == petID {
			m.order = append(m.order[:i], m.order[i+1:]...)
			break
		}
	}
	return nil
}

// Stats reports companions by state.
func (m *PetStateMachine) Stats() PetStats {
	m.mu.Lock()
	defer m.mu.Unlock()
	stats := PetStats{Total: len(m.order)}
	for _, petID := range m.order {
		switch m.pets[petID].State {
		case petStateIdle:
			stats.Idle++
		case petStateFollow:
			stats.Following++
		case petStateAttack:
			stats.Attacking++
		case petStateDown:
			stats.Down++
		}
	}
	return stats
}

// petSnapshot is the serialized form of the whole machine.
type petSnapshot struct {
	Pets []Pet `json:"pets"`
}

// Snapshot exports companions, owners, targets, health and spawn order.
func (m *PetStateMachine) Snapshot() ([]byte, error) {
	m.mu.Lock()
	snap := petSnapshot{Pets: make([]Pet, 0, len(m.order))}
	for _, petID := range m.order {
		snap.Pets = append(snap.Pets, *m.pets[petID])
	}
	m.mu.Unlock()
	return json.Marshal(snap)
}

// Restore replaces the whole machine state from a snapshot.
func (m *PetStateMachine) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var snap petSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	pets := make(map[string]*Pet, len(snap.Pets))
	order := make([]string, 0, len(snap.Pets))
	for _, pet := range snap.Pets {
		if strings.TrimSpace(pet.PetID) == "" || strings.TrimSpace(pet.OwnerID) == "" {
			return ErrBadSnapshot
		}
		switch pet.State {
		case petStateIdle, petStateFollow, petStateAttack, petStateDown:
		default:
			return ErrBadSnapshot
		}
		if pet.MaxHP <= 0 || pet.HP < 0 || pet.HP > pet.MaxHP {
			return ErrBadSnapshot
		}
		if _, ok := pets[pet.PetID]; ok {
			return ErrBadSnapshot
		}
		copy := pet
		pets[pet.PetID] = &copy
		order = append(order, pet.PetID)
	}
	m.mu.Lock()
	m.pets = pets
	m.order = order
	m.mu.Unlock()
	return nil
}
