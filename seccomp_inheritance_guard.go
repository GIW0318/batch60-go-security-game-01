package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while installing filters and moving them across fork and
// exec boundaries.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrProcessExists   = errors.New("process already exists")
	ErrProcessNotFound = errors.New("process not found")
	ErrProcessBudget   = errors.New("process budget exhausted")
	ErrFilterExists    = errors.New("filter already exists with another allow set")
	ErrFilterBudget    = errors.New("filter budget exhausted for the process")
	ErrFilterRelaxed   = errors.New("filter would relax the effective allow set")
	ErrBadSnapshot     = errors.New("malformed seccomp snapshot")
)

// SeccompConfig carries hard bounds on processes and filters per process.
type SeccompConfig struct {
	MaxFiltersPerProcess int
	MaxProcesses         int
}

// FilterView is one immutable filter in a process chain.
type FilterView struct {
	ID      string
	Allowed []string
}

// ProcessView reports one process image and its filter count.
type ProcessView struct {
	ID         string
	Image      string
	Generation int
	Filters    int
}

// SeccompStats reports current occupancy and cumulative work counters.
type SeccompStats struct {
	Processes       int
	Filters         int
	Forks           int
	Execs           int
	Kills           int
	RelaxRejections int
}

// SeccompInheritanceGuard owns immutable filters, the process tree and the
// effective allow set derived from each chain.
type SeccompInheritanceGuard struct {
	cfg SeccompConfig
	mu  sync.Mutex
}

// NewSeccompInheritanceGuard builds an empty guard with the given bounds.
func NewSeccompInheritanceGuard(cfg SeccompConfig) *SeccompInheritanceGuard {
	return &SeccompInheritanceGuard{cfg: cfg}
}

// Config returns the bounds the guard was built with.
func (g *SeccompInheritanceGuard) Config() SeccompConfig {
	return g.cfg
}

// CreateProcess creates one process image without any filter.
func (g *SeccompInheritanceGuard) CreateProcess(processID, image string) error {
	return errNotImplemented
}

// Install attaches one filter definition to a process.
func (g *SeccompInheritanceGuard) Install(processID, filterID string, allowed []string) error {
	return errNotImplemented
}

// Fork creates a child that inherits the parent image and filter chain.
func (g *SeccompInheritanceGuard) Fork(parentID, childID string) error {
	return errNotImplemented
}

// Exec starts a new image generation and may attach one additional filter.
func (g *SeccompInheritanceGuard) Exec(processID, image, addFilterID string, allowed []string) error {
	return errNotImplemented
}

// Allowed reports whether every filter in the process chain allows the
// syscall; a process without filters is unrestricted.
func (g *SeccompInheritanceGuard) Allowed(processID, syscallName string) (bool, error) {
	return false, errNotImplemented
}

// FilterChain returns the process filters from oldest to newest.
func (g *SeccompInheritanceGuard) FilterChain(processID string) ([]FilterView, error) {
	return nil, errNotImplemented
}

// Process returns one process view.
func (g *SeccompInheritanceGuard) Process(processID string) (ProcessView, bool) {
	return ProcessView{}, false
}

// Kill removes one process and all of its descendants.
func (g *SeccompInheritanceGuard) Kill(processID string) error {
	return errNotImplemented
}

// Stats reports processes, filters and cumulative counters.
func (g *SeccompInheritanceGuard) Stats() SeccompStats {
	return SeccompStats{}
}

// Snapshot exports filters, the process tree, generations and counters.
func (g *SeccompInheritanceGuard) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole guard state from a snapshot.
func (g *SeccompInheritanceGuard) Restore(data []byte) error {
	return errNotImplemented
}
