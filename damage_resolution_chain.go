package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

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

// chainTarget is the internal, lock-protected combatant state. The per-target
// sequence watermark lives here so removing a target drops it as well.
type chainTarget struct {
	targetID    string
	maxHealth   int
	health      int
	shield      int
	resistances map[string]int
	immunities  map[string]bool
	lastSeq     int64
}

func newChainTarget(targetID string, maxHealth, shield int) *chainTarget {
	return &chainTarget{
		targetID:    targetID,
		maxHealth:   maxHealth,
		health:      maxHealth,
		shield:      shield,
		resistances: make(map[string]int),
		immunities:  make(map[string]bool),
	}
}

func (t *chainTarget) publicCopy() DamageTarget {
	resistances := make(map[string]int, len(t.resistances))
	for kind, percent := range t.resistances {
		resistances[kind] = percent
	}
	immunities := make(map[string]bool, len(t.immunities))
	for kind, immune := range t.immunities {
		immunities[kind] = immune
	}
	return DamageTarget{
		TargetID:    t.targetID,
		MaxHealth:   t.maxHealth,
		Health:      t.health,
		Shield:      t.shield,
		Resistances: resistances,
		Immunities:  immunities,
	}
}

// DamageResolutionChain owns targets and resolves packets through immunity,
// resistance, shield and health.
type DamageResolutionChain struct {
	mu            sync.Mutex
	targets       map[string]*chainTarget
	packets       int
	immuneHits    int
	overkillTotal int
}

// NewDamageResolutionChain builds an empty chain.
func NewDamageResolutionChain() *DamageResolutionChain {
	return &DamageResolutionChain{targets: make(map[string]*chainTarget)}
}

func isBlank(value string) bool {
	return strings.TrimSpace(value) == ""
}

// AddTarget registers one combatant with full health and an initial shield.
func (c *DamageResolutionChain) AddTarget(targetID string, maxHealth, shield int) error {
	if isBlank(targetID) || maxHealth <= 0 || shield < 0 {
		return ErrInvalidRequest
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.targets[targetID]; ok {
		return ErrTargetExists
	}
	c.targets[targetID] = newChainTarget(targetID, maxHealth, shield)
	return nil
}

// RemoveTarget drops one combatant and its sequence watermark.
func (c *DamageResolutionChain) RemoveTarget(targetID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.targets[targetID]; !ok {
		return ErrTargetNotFound
	}
	delete(c.targets, targetID)
	return nil
}

// SetResistance sets one damage kind resistance in percent.
func (c *DamageResolutionChain) SetResistance(targetID, kind string, percent int) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	target, ok := c.targets[targetID]
	if !ok {
		return ErrTargetNotFound
	}
	if isBlank(kind) || percent < 0 || percent > 100 {
		return ErrInvalidRequest
	}
	target.resistances[kind] = percent
	return nil
}

// SetShield replaces the shield pool of one combatant.
func (c *DamageResolutionChain) SetShield(targetID string, shield int) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	target, ok := c.targets[targetID]
	if !ok {
		return ErrTargetNotFound
	}
	if shield < 0 {
		return ErrInvalidRequest
	}
	target.shield = shield
	return nil
}

// GrantImmunity marks one damage kind as fully immune for one combatant.
func (c *DamageResolutionChain) GrantImmunity(targetID, kind string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	target, ok := c.targets[targetID]
	if !ok {
		return ErrTargetNotFound
	}
	if isBlank(kind) {
		return ErrInvalidRequest
	}
	target.immunities[kind] = true
	return nil
}

// RevokeImmunity removes one immunity mark.
func (c *DamageResolutionChain) RevokeImmunity(targetID, kind string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	target, ok := c.targets[targetID]
	if !ok {
		return ErrTargetNotFound
	}
	if isBlank(kind) {
		return ErrInvalidRequest
	}
	delete(target.immunities, kind)
	return nil
}

// Resolve applies one packet and returns every intermediate value. The fixed
// stage order is immunity, resistance, shield, health; a single mutex makes
// the whole resolution atomic, including the sequence watermark check.
func (c *DamageResolutionChain) Resolve(packet DamagePacket) (DamageResult, error) {
	if isBlank(packet.SourceID) || isBlank(packet.Kind) || packet.Amount <= 0 || packet.Seq <= 0 {
		return DamageResult{}, ErrInvalidRequest
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	target, ok := c.targets[packet.TargetID]
	if !ok {
		return DamageResult{}, ErrTargetNotFound
	}
	if packet.Seq <= target.lastSeq {
		return DamageResult{}, ErrStalePacket
	}

	result := DamageResult{
		TargetID: packet.TargetID,
		SourceID: packet.SourceID,
		Kind:     packet.Kind,
		Incoming: packet.Amount,
	}

	// Stage 1: immunity short-circuits resistance, shield and health.
	if target.immunities[packet.Kind] {
		result.Immune = true
		result.HealthAfter = target.health
		result.ShieldAfter = target.shield
		target.lastSeq = packet.Seq
		c.packets++
		c.immuneHits++
		return result, nil
	}

	// Stage 2: resistance, rounded down on integer division.
	remaining := packet.Amount
	if percent := target.resistances[packet.Kind]; percent > 0 {
		result.Resisted = packet.Amount * percent / 100
		remaining -= result.Resisted
	}

	// Stage 3: the shield pool absorbs damage before health is touched.
	if target.shield > 0 && remaining > 0 {
		absorbed := target.shield
		if absorbed > remaining {
			absorbed = remaining
		}
		result.Absorbed = absorbed
		target.shield -= absorbed
		remaining -= absorbed
	}

	// Stage 4: health never goes below zero; the excess becomes overkill.
	if remaining > 0 {
		if remaining >= target.health {
			result.Applied = target.health
			result.Overkill = remaining - target.health
			target.health = 0
		} else {
			result.Applied = remaining
			target.health -= remaining
		}
	}
	result.HealthAfter = target.health
	result.ShieldAfter = target.shield

	target.lastSeq = packet.Seq
	c.packets++
	c.overkillTotal += result.Overkill
	return result, nil
}

// Target returns one combatant with copied maps.
func (c *DamageResolutionChain) Target(targetID string) (DamageTarget, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	target, ok := c.targets[targetID]
	if !ok {
		return DamageTarget{}, false
	}
	return target.publicCopy(), true
}

// Stats reports targets, resolved packets, immune hits, overkill and total
// remaining health.
func (c *DamageResolutionChain) Stats() DamageStats {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.statsLocked()
}

func (c *DamageResolutionChain) statsLocked() DamageStats {
	stats := DamageStats{
		Targets:       len(c.targets),
		Packets:       c.packets,
		ImmuneHits:    c.immuneHits,
		OverkillTotal: c.overkillTotal,
	}
	for _, target := range c.targets {
		stats.HealthTotal += target.health
	}
	return stats
}

const snapshotFormat = "damage-resolution-chain/v1"

type snapshotEnvelope struct {
	Format  string           `json:"format"`
	Targets []snapshotTarget `json:"targets"`
	Stats   DamageStats      `json:"stats"`
}

type snapshotTarget struct {
	TargetID    string          `json:"target_id"`
	MaxHealth   int             `json:"max_health"`
	Health      int             `json:"health"`
	Shield      int             `json:"shield"`
	Resistances map[string]int  `json:"resistances,omitempty"`
	Immunities  map[string]bool `json:"immunities,omitempty"`
	LastSeq     int64           `json:"last_seq"`
}

// Snapshot exports targets, sequence watermarks and counters.
func (c *DamageResolutionChain) Snapshot() ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	ids := make([]string, 0, len(c.targets))
	for id := range c.targets {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	envelope := snapshotEnvelope{
		Format:  snapshotFormat,
		Targets: make([]snapshotTarget, 0, len(c.targets)),
		Stats:   c.statsLocked(),
	}
	for _, id := range ids {
		target := c.targets[id]
		entry := snapshotTarget{
			TargetID:  target.targetID,
			MaxHealth: target.maxHealth,
			Health:    target.health,
			Shield:    target.shield,
			LastSeq:   target.lastSeq,
		}
		if len(target.resistances) > 0 {
			entry.Resistances = make(map[string]int, len(target.resistances))
			for kind, percent := range target.resistances {
				entry.Resistances[kind] = percent
			}
		}
		if len(target.immunities) > 0 {
			entry.Immunities = make(map[string]bool, len(target.immunities))
			for kind, immune := range target.immunities {
				entry.Immunities[kind] = immune
			}
		}
		envelope.Targets = append(envelope.Targets, entry)
	}
	return json.Marshal(envelope)
}

// Restore replaces the whole chain state from a snapshot. Malformed or
// unrecognized payloads are rejected before any state is touched.
func (c *DamageResolutionChain) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return ErrBadSnapshot
	}
	if envelope.Format != snapshotFormat {
		return ErrBadSnapshot
	}

	restored := make(map[string]*chainTarget, len(envelope.Targets))
	for _, entry := range envelope.Targets {
		if isBlank(entry.TargetID) || entry.MaxHealth <= 0 ||
			entry.Health < 0 || entry.Health > entry.MaxHealth ||
			entry.Shield < 0 || entry.LastSeq < 0 {
			return ErrBadSnapshot
		}
		for kind, percent := range entry.Resistances {
			if isBlank(kind) || percent < 0 || percent > 100 {
				return ErrBadSnapshot
			}
		}
		for kind := range entry.Immunities {
			if isBlank(kind) {
				return ErrBadSnapshot
			}
		}
		if _, duplicate := restored[entry.TargetID]; duplicate {
			return ErrBadSnapshot
		}

		target := newChainTarget(entry.TargetID, entry.MaxHealth, entry.Shield)
		target.health = entry.Health
		target.shield = entry.Shield
		target.lastSeq = entry.LastSeq
		for kind, percent := range entry.Resistances {
			target.resistances[kind] = percent
		}
		for kind, immune := range entry.Immunities {
			target.immunities[kind] = immune
		}
		restored[entry.TargetID] = target
	}

	c.mu.Lock()
	c.targets = restored
	c.packets = envelope.Stats.Packets
	c.immuneHits = envelope.Stats.ImmuneHits
	c.overkillTotal = envelope.Stats.OverkillTotal
	c.mu.Unlock()
	return nil
}
