package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while applying, dispelling and expiring status effects.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrTargetNotFound = errors.New("target not found")
	ErrEffectBudget   = errors.New("active effect budget exhausted")
	ErrBadSnapshot    = errors.New("malformed effect snapshot")
)

// EffectConfig carries the bound on active effects kept for one target. A
// non-positive value means no bound.
type EffectConfig struct {
	MaxEffectsPerUnit int
}

// EffectState is the life state of one applied effect.
type EffectState int

// Effect states from active to closed.
const (
	EffectActive EffectState = iota
	EffectDispelled
	EffectExpired
)

// Effect is one status effect applied to one target.
type Effect struct {
	ID         int64
	TargetID   string
	Kind       string
	Priority   int
	Protected  bool
	Remaining  int
	AppliedSeq int64
	State      EffectState
}

// DispelStats reports the current occupancy of the arbiter.
type DispelStats struct {
	Units     int
	Active    int
	Dispelled int
	Expired   int
}

// DispelPriorityArbiter owns the effect stack of every target.
type DispelPriorityArbiter struct {
	cfg EffectConfig

	mu sync.Mutex
}

// NewDispelPriorityArbiter builds an empty arbiter with the given bound.
func NewDispelPriorityArbiter(cfg EffectConfig) *DispelPriorityArbiter {
	return &DispelPriorityArbiter{cfg: cfg}
}

// Config returns the limit the arbiter was built with.
func (a *DispelPriorityArbiter) Config() EffectConfig {
	return a.cfg
}

// Apply adds one effect to one target and returns it.
func (a *DispelPriorityArbiter) Apply(targetID, kind string, priority int, protected bool, duration int) (Effect, error) {
	return Effect{}, errNotImplemented
}

// Dispel removes up to count active effects with priority at or below the
// given bound, highest priority first.
func (a *DispelPriorityArbiter) Dispel(targetID string, upToPriority, count int) ([]Effect, error) {
	return nil, errNotImplemented
}

// Expire advances every active effect of one target by the given number of
// frames and returns the effects that reached zero.
func (a *DispelPriorityArbiter) Expire(targetID string, ticks int) ([]Effect, error) {
	return nil, errNotImplemented
}

// Lookup returns one effect including dispelled and expired ones.
func (a *DispelPriorityArbiter) Lookup(effectID int64) (Effect, bool) {
	return Effect{}, false
}

// Active returns the active effects of one target ordered by application
// sequence.
func (a *DispelPriorityArbiter) Active(targetID string) []Effect {
	return nil
}

// EffectCount returns the number of active effects of one target.
func (a *DispelPriorityArbiter) EffectCount(targetID string) int {
	return 0
}

// Stats reports targets with effects, active effects, dispelled effects and
// expired effects.
func (a *DispelPriorityArbiter) Stats() DispelStats {
	return DispelStats{}
}

// Snapshot exports effects and their identifiers.
func (a *DispelPriorityArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole arbiter state from a snapshot.
func (a *DispelPriorityArbiter) Restore(data []byte) error {
	return errNotImplemented
}
