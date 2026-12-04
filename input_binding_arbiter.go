package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while binding and unbinding input combinations.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrBindingConflict = errors.New("combination already bound to another action")
	ErrBindingBudget   = errors.New("binding budget exhausted")
	ErrBindingNotFound = errors.New("binding not found")
	ErrBadSnapshot     = errors.New("malformed binding snapshot")
)

// ArbiterState is the state of the most recent binding operation.
type ArbiterState int

const (
	ArbiterIdle ArbiterState = iota
	ArbiterBound
	ArbiterConflicted
)

// BindingConfig carries the bound on distinct bound combinations.
type BindingConfig struct {
	MaxBindings int
}

// InputCombo identifies one input combination.
type InputCombo struct {
	Device    string
	Key       string
	Modifiers []string
}

// Binding is one combination mapped to one action identifier.
type Binding struct {
	Combo    InputCombo
	ActionID string
}

// BindingStats reports the current binding occupancy.
type BindingStats struct {
	Bindings  int
	Actions   int
	Conflicts int
	Resets    int
}

// InputBindingArbiter owns the combination-to-action mapping.
type InputBindingArbiter struct {
	cfg BindingConfig
	mu  sync.Mutex
}

// NewInputBindingArbiter builds an empty arbiter with the given limit.
func NewInputBindingArbiter(cfg BindingConfig) *InputBindingArbiter {
	return &InputBindingArbiter{cfg: cfg}
}

// Config returns the limit the arbiter was built with.
func (a *InputBindingArbiter) Config() BindingConfig {
	return a.cfg
}

// Bind maps one input combination to one action identifier.
func (a *InputBindingArbiter) Bind(combo InputCombo, actionID string) error {
	return errNotImplemented
}

// Unbind removes one input combination.
func (a *InputBindingArbiter) Unbind(combo InputCombo) error {
	return errNotImplemented
}

// Resolve returns the action identifier bound to a combination.
func (a *InputBindingArbiter) Resolve(combo InputCombo) (string, bool) {
	return "", false
}

// Bindings returns every binding in stable order.
func (a *InputBindingArbiter) Bindings() []Binding {
	return nil
}

// Reset clears every binding and counts one reset.
func (a *InputBindingArbiter) Reset() error {
	return errNotImplemented
}

// State returns the state of the most recent operation.
func (a *InputBindingArbiter) State() ArbiterState {
	return ArbiterIdle
}

// Stats reports binding, action, conflict and reset counters.
func (a *InputBindingArbiter) Stats() BindingStats {
	return BindingStats{}
}

// Snapshot exports the arbiter state.
func (a *InputBindingArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the arbiter state from a snapshot.
func (a *InputBindingArbiter) Restore(data []byte) error {
	return errNotImplemented
}
