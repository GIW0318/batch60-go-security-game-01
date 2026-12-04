package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while configuring capabilities and shrinking the bounding
// set across exec boundaries.
var (
	ErrInvalidRequest    = errors.New("invalid request")
	ErrKnownLocked       = errors.New("known capability set is already fixed")
	ErrProcessExists     = errors.New("process already exists")
	ErrProcessNotFound   = errors.New("process not found")
	ErrProcessBudget     = errors.New("process budget exhausted")
	ErrUnknownCapability = errors.New("unknown capability")
	ErrCapabilityDropped = errors.New("capability was dropped from the bounding set")
	ErrBadSnapshot       = errors.New("malformed capability snapshot")
)

// CapabilityConfig carries the hard bound on live processes.
type CapabilityConfig struct {
	MaxProcesses int
}

// ExecResult reports the capabilities granted and suppressed by one exec.
type ExecResult struct {
	ProcessID  string
	Image      string
	Granted    []string
	Suppressed []string
}

// ProcessView reports one process and its monotonic capability state.
type ProcessView struct {
	ID        string
	Image     string
	Bounding  []string
	Effective []string
	Execs     int
}

// CapabilityStats reports live processes and cumulative counters.
type CapabilityStats struct {
	Processes  int
	Dropped    int
	Execs      int
	Denied     int
	Suppressed int
}

// CapabilityBoundingLedger owns the known capability set, per-process
// bounding sets and effective grants.
type CapabilityBoundingLedger struct {
	cfg CapabilityConfig
	mu  sync.Mutex
}

// NewCapabilityBoundingLedger builds an empty ledger with the given bound.
func NewCapabilityBoundingLedger(cfg CapabilityConfig) *CapabilityBoundingLedger {
	return &CapabilityBoundingLedger{cfg: cfg}
}

// Config returns the bound the ledger was created with.
func (l *CapabilityBoundingLedger) Config() CapabilityConfig {
	return l.cfg
}

// SetKnown fixes the known capability set for the lifetime of the ledger.
func (l *CapabilityBoundingLedger) SetKnown(names []string) error {
	return errNotImplemented
}

// Known returns the fixed capability set in sorted order.
func (l *CapabilityBoundingLedger) Known() []string {
	return nil
}

// CreateProcess creates one process with an immutable environment set and an
// initial bounding set.
func (l *CapabilityBoundingLedger) CreateProcess(processID, image string, environment, initialBounding []string) error {
	return errNotImplemented
}

// Drop removes one capability from a process bounding set.
func (l *CapabilityBoundingLedger) Drop(processID, capability string) error {
	return errNotImplemented
}

// DropAll removes every remaining capability from a process bounding set.
func (l *CapabilityBoundingLedger) DropAll(processID string) (int, error) {
	return 0, errNotImplemented
}

// Exec starts a new image generation and recomputes the effective set.
func (l *CapabilityBoundingLedger) Exec(processID, image string, requested []string) (ExecResult, error) {
	return ExecResult{}, errNotImplemented
}

// Bounding returns the current bounding set in sorted order.
func (l *CapabilityBoundingLedger) Bounding(processID string) ([]string, error) {
	return nil, errNotImplemented
}

// Effective returns the current effective set in sorted order.
func (l *CapabilityBoundingLedger) Effective(processID string) ([]string, error) {
	return nil, errNotImplemented
}

// Has reports whether one capability is currently effective.
func (l *CapabilityBoundingLedger) Has(processID, capability string) (bool, error) {
	return false, errNotImplemented
}

// Kill removes one process and its capability state.
func (l *CapabilityBoundingLedger) Kill(processID string) error {
	return errNotImplemented
}

// Stats reports live processes and cumulative counters.
func (l *CapabilityBoundingLedger) Stats() CapabilityStats {
	return CapabilityStats{}
}

// Snapshot exports known capabilities, processes and counters.
func (l *CapabilityBoundingLedger) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole ledger state from a snapshot.
func (l *CapabilityBoundingLedger) Restore(data []byte) error {
	return errNotImplemented
}
