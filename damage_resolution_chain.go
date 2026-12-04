package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while configuring combatants and resolving damage packets.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrTargetExists   = errors.New("target already registered")
	ErrTargetNotFound = errors.New("target not found")
	ErrStalePacket    = errors.New("packet sequence is not newer than the last one")
	ErrBadSnapshot    = errors.New("malformed damage snapshot")
)

// DamageTarget is one combatant with its current health, shield, resistances
// and immunities.
type DamageTarget struct {
	TargetID    string
	MaxHealth   int
	Health      int
	Shield      int
	Resistances map[string]int
	Immunities  map[string]bool
}

// DamagePacket is one incoming damage event with a per-target sequence number.
type DamagePacket struct {
	TargetID string
	SourceID string
	Kind     string
	Amount   int
	Seq      int64
}

// DamageResult records every stage of one resolution.
type DamageResult struct {
	TargetID    string
	SourceID    string
	Kind        string
	Incoming    int
	Immune      bool
	Resisted    int
	Absorbed    int
	Applied     int
	Overkill    int
	HealthAfter int
	ShieldAfter int
}

// DamageStats reports totals over all resolved packets.
type DamageStats struct {
	Targets       int
	Packets       int
	ImmuneHits    int
	OverkillTotal int
	HealthTotal   int
}

// DamageResolutionChain owns targets and resolves packets through immunity,
// resistance, shield and health.
type DamageResolutionChain struct {
	mu sync.Mutex
}

// NewDamageResolutionChain builds an empty chain.
func NewDamageResolutionChain() *DamageResolutionChain {
	return &DamageResolutionChain{}
}

// AddTarget registers one combatant with full health and an initial shield.
func (c *DamageResolutionChain) AddTarget(targetID string, maxHealth, shield int) error {
	return errNotImplemented
}

// RemoveTarget drops one combatant and its sequence watermark.
func (c *DamageResolutionChain) RemoveTarget(targetID string) error {
	return errNotImplemented
}

// SetResistance sets one damage kind resistance in percent.
func (c *DamageResolutionChain) SetResistance(targetID, kind string, percent int) error {
	return errNotImplemented
}

// SetShield replaces the shield pool of one combatant.
func (c *DamageResolutionChain) SetShield(targetID string, shield int) error {
	return errNotImplemented
}

// GrantImmunity marks one damage kind as fully immune for one combatant.
func (c *DamageResolutionChain) GrantImmunity(targetID, kind string) error {
	return errNotImplemented
}

// RevokeImmunity removes one immunity mark.
func (c *DamageResolutionChain) RevokeImmunity(targetID, kind string) error {
	return errNotImplemented
}

// Resolve applies one packet and returns every intermediate value.
func (c *DamageResolutionChain) Resolve(packet DamagePacket) (DamageResult, error) {
	return DamageResult{}, errNotImplemented
}

// Target returns one combatant with copied maps.
func (c *DamageResolutionChain) Target(targetID string) (DamageTarget, bool) {
	return DamageTarget{}, false
}

// Stats reports targets, resolved packets, immune hits, overkill and total
// remaining health.
func (c *DamageResolutionChain) Stats() DamageStats {
	return DamageStats{}
}

// Snapshot exports targets, sequence watermarks and counters.
func (c *DamageResolutionChain) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole chain state from a snapshot.
func (c *DamageResolutionChain) Restore(data []byte) error {
	return errNotImplemented
}
