package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering descriptors, duplicating them, forking
// child processes and cleaning up before a process image is replaced.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrFDExists        = errors.New("descriptor already open")
	ErrFDNotFound      = errors.New("descriptor not found")
	ErrFDBudget        = errors.New("descriptor budget exhausted")
	ErrProcessExists   = errors.New("process already exists")
	ErrProcessNotFound = errors.New("process not found")
	ErrBadSnapshot     = errors.New("malformed descriptor snapshot")
)

// ProcessSelf identifies the process whose table the sanitizer owns.
const ProcessSelf = "self"

// CloexecConfig carries the descriptor budget. A non-positive value means the
// table is unbounded.
type CloexecConfig struct {
	MaxFDs int
}

// FDInfo is one descriptor entry in a process table.
type FDInfo struct {
	FD      int
	Name    string
	Cloexec bool
}

// CloexecStats reports the current descriptor table occupancy.
type CloexecStats struct {
	Open          int
	Marked        int
	Children      int
	ChildFDs      int
	CleanedByExec int
}

// CloexecSanitizer owns the descriptor table of one process and the tables of
// the child processes forked from it.
type CloexecSanitizer struct {
	cfg CloexecConfig
	mu  sync.Mutex
}

// NewCloexecSanitizer builds an empty descriptor table with the given budget.
func NewCloexecSanitizer(cfg CloexecConfig) *CloexecSanitizer {
	return &CloexecSanitizer{cfg: cfg}
}

// Config returns the budget the sanitizer was built with.
func (s *CloexecSanitizer) Config() CloexecConfig {
	return s.cfg
}

// Open registers one descriptor with an optional close-on-exec mark.
func (s *CloexecSanitizer) Open(fd int, name string, cloexec bool) error {
	return errNotImplemented
}

// Mark sets the close-on-exec mark of an open descriptor.
func (s *CloexecSanitizer) Mark(fd int) error {
	return errNotImplemented
}

// ClearMark removes the close-on-exec mark of an open descriptor.
func (s *CloexecSanitizer) ClearMark(fd int) error {
	return errNotImplemented
}

// Close releases one descriptor from the owning process table.
func (s *CloexecSanitizer) Close(fd int) error {
	return errNotImplemented
}

// Dup copies an open descriptor to a new descriptor number.
func (s *CloexecSanitizer) Dup(oldFD, newFD int) error {
	return errNotImplemented
}

// Fork creates a child process with a copy of the owning process table.
func (s *CloexecSanitizer) Fork(childID string) error {
	return errNotImplemented
}

// Exec closes every unmarked descriptor of a process and reports the closed
// descriptor numbers in ascending order.
func (s *CloexecSanitizer) Exec(processID string) ([]int, error) {
	return nil, errNotImplemented
}

// List returns the descriptor entries of a process ordered by descriptor
// number.
func (s *CloexecSanitizer) List(processID string) ([]FDInfo, error) {
	return nil, errNotImplemented
}

// Drop removes one child process and every descriptor it owns.
func (s *CloexecSanitizer) Drop(childID string) error {
	return errNotImplemented
}

// Stats reports the owning table and child table occupancy.
func (s *CloexecSanitizer) Stats() CloexecStats {
	return CloexecStats{}
}

// Snapshot exports the owning table, every child table and the cleanup count.
func (s *CloexecSanitizer) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole sanitizer state from a snapshot.
func (s *CloexecSanitizer) Restore(data []byte) error {
	return errNotImplemented
}
