package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported by the cgroup freezer state machine.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrCgroupExists   = errors.New("cgroup already exists")
	ErrCgroupNotFound = errors.New("cgroup not found")
	ErrCgroupNotEmpty = errors.New("cgroup not empty")
	ErrRootCgroup     = errors.New("root cgroup cannot be removed")
	ErrTaskExists     = errors.New("task already attached")
	ErrTaskNotFound   = errors.New("task not found")
	ErrTaskBudget     = errors.New("task budget exhausted")
	ErrCgroupBudget   = errors.New("cgroup budget exhausted")
	ErrAncestorFrozen = errors.New("ancestor cgroup is frozen")
	ErrInvalidState   = errors.New("invalid freezer state")
	ErrNoTasks        = errors.New("no tasks in subtree")
	ErrBadSnapshot    = errors.New("malformed freezer snapshot")
)

// FreezerConfig carries the limits enforced by the state machine.
type FreezerConfig struct {
	MaxCgroups int
	MaxTasks   int
}

// FreezerState is one node state of the freezer.
type FreezerState string

// Freezer node states.
const (
	FreezerThawed   FreezerState = "thawed"
	FreezerFreezing FreezerState = "freezing"
	FreezerFrozen   FreezerState = "frozen"
)

// CgroupInfo describes one cgroup node.
type CgroupInfo struct {
	Path        string
	Parent      string
	State       FreezerState
	Tasks       int
	FrozenTasks int
}

// TaskInfo describes one attached task.
type TaskInfo struct {
	TaskID string
	Cgroup string
	Frozen bool
}

// FreezerStats reports aggregate freezer occupancy.
type FreezerStats struct {
	Cgroups     int
	Thawed      int
	Freezing    int
	Frozen      int
	Tasks       int
	FrozenTasks int
	FreezeCalls int
	ThawCalls   int
}

// CgroupFreezerState owns a cgroup tree and its freezer transitions.
type CgroupFreezerState struct {
	cfg FreezerConfig
	mu  sync.Mutex
}

// NewCgroupFreezerState builds an empty state machine with the given limits.
func NewCgroupFreezerState(cfg FreezerConfig) *CgroupFreezerState {
	return &CgroupFreezerState{cfg: cfg}
}

// Config returns the limits the state machine was built with.
func (f *CgroupFreezerState) Config() FreezerConfig {
	return f.cfg
}

// CreateCgroup creates one cgroup below an existing parent.
func (f *CgroupFreezerState) CreateCgroup(path, parent string) error {
	return errNotImplemented
}

// RemoveCgroup removes an empty, thawed cgroup.
func (f *CgroupFreezerState) RemoveCgroup(path string) error {
	return errNotImplemented
}

// AttachTask attaches one task to a thawed cgroup.
func (f *CgroupFreezerState) AttachTask(cgroupPath, taskID string) error {
	return errNotImplemented
}

// DetachTask detaches one unfrozen task.
func (f *CgroupFreezerState) DetachTask(taskID string) error {
	return errNotImplemented
}

// Freeze starts a freeze request for the cgroup subtree.
func (f *CgroupFreezerState) Freeze(path string) error {
	return errNotImplemented
}

// FreezeTask acknowledges that one task has stopped.
func (f *CgroupFreezerState) FreezeTask(taskID string) error {
	return errNotImplemented
}

// Thaw returns the cgroup subtree to the thawed state.
func (f *CgroupFreezerState) Thaw(path string) error {
	return errNotImplemented
}

// State reports the current state of one cgroup.
func (f *CgroupFreezerState) State(path string) (CgroupInfo, error) {
	return CgroupInfo{}, errNotImplemented
}

// TaskState reports the current state of one attached task.
func (f *CgroupFreezerState) TaskState(taskID string) (TaskInfo, error) {
	return TaskInfo{}, errNotImplemented
}

// Stats reports freezer occupancy.
func (f *CgroupFreezerState) Stats() FreezerStats {
	return FreezerStats{}
}

// Snapshot exports the cgroup tree, node states and task marks.
func (f *CgroupFreezerState) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole freezer state from a snapshot.
func (f *CgroupFreezerState) Restore(data []byte) error {
	return errNotImplemented
}
