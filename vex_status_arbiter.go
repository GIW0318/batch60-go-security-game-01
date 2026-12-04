package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering, withdrawing and merging VEX statements.
var (
	ErrInvalidRequest            = errors.New("invalid request")
	ErrInvalidVexStatus          = errors.New("invalid vex status")
	ErrStatementExists           = errors.New("statement already exists")
	ErrStatementNotFound         = errors.New("statement not found")
	ErrStatementAlreadyWithdrawn = errors.New("statement already withdrawn")
	ErrStatementBudget           = errors.New("statement budget exhausted")
	ErrBadSnapshot               = errors.New("malformed vex snapshot")
)

// ArbiterConfig carries the bound on active statements.
type ArbiterConfig struct {
	MaxStatements int
}

// VexStatus is one exploitability status carried by a statement.
type VexStatus string

const (
	VexUnknown     VexStatus = "unknown"
	VexAffected    VexStatus = "affected"
	VexNotAffected VexStatus = "not_affected"
	VexFixed       VexStatus = "fixed"
)

// VexStatement is one registered declaration.
type VexStatement struct {
	ID        string
	Component string
	Status    VexStatus
	Sequence  int
	Withdrawn bool
}

// ComponentStatus is the merged conclusion of one component.
type ComponentStatus struct {
	Component   string
	Status      VexStatus
	StatementID string
	Active      int
	Withdrawn   int
}

// ArbiterStats reports the current statement occupancy.
type ArbiterStats struct {
	Components       int
	ActiveStatements int
	Withdrawn        int
	Sequence         int
}

// VexStatusArbiter owns declarations and merges them into one conclusion per
// component.
type VexStatusArbiter struct {
	cfg ArbiterConfig
	mu  sync.Mutex
}

// NewVexStatusArbiter builds an empty arbiter with the given bound.
func NewVexStatusArbiter(cfg ArbiterConfig) *VexStatusArbiter {
	return &VexStatusArbiter{cfg: cfg}
}

// Config returns the limits the arbiter was built with.
func (a *VexStatusArbiter) Config() ArbiterConfig {
	return a.cfg
}

// AddStatement registers one VEX statement and assigns the next sequence.
func (a *VexStatusArbiter) AddStatement(id, component string, status VexStatus) (VexStatement, error) {
	return VexStatement{}, errNotImplemented
}

// Withdraw retires one active statement.
func (a *VexStatusArbiter) Withdraw(statementID string) error {
	return errNotImplemented
}

// Resolve returns the merged conclusion of one component.
func (a *VexStatusArbiter) Resolve(component string) (ComponentStatus, bool) {
	return ComponentStatus{}, false
}

// Recompute merges the active statements of one component again.
func (a *VexStatusArbiter) Recompute(component string) (ComponentStatus, error) {
	return ComponentStatus{}, errNotImplemented
}

// Lookup returns one statement and its withdrawal flag.
func (a *VexStatusArbiter) Lookup(statementID string) (VexStatement, bool) {
	return VexStatement{}, false
}

// Statements returns the active statements of one component ordered by
// sequence.
func (a *VexStatusArbiter) Statements(component string) []VexStatement {
	return nil
}

// Priority returns the merge priority of one status.
func (a *VexStatusArbiter) Priority(status VexStatus) int {
	return 0
}

// Stats reports components, active statements, withdrawals and the highest
// sequence assigned.
func (a *VexStatusArbiter) Stats() ArbiterStats {
	return ArbiterStats{}
}

// Snapshot exports statements, withdrawal flags and sequences.
func (a *VexStatusArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole arbiter state from a snapshot.
func (a *VexStatusArbiter) Restore(data []byte) error {
	return errNotImplemented
}
