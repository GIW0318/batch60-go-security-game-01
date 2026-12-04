package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering render passes, planning their order,
// running them and restoring snapshots.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrPassExists      = errors.New("pass already exists")
	ErrPassUnknown     = errors.New("pass unknown")
	ErrDependencyCycle = errors.New("dependency cycle")
	ErrPassNotReady    = errors.New("pass not ready")
	ErrPassState       = errors.New("pass state does not allow the action")
	ErrNotOptional     = errors.New("pass is not optional")
	ErrFrameOrder      = errors.New("frame order violated")
	ErrLimitExceeded   = errors.New("pass limit exceeded")
	ErrBadSnapshot     = errors.New("malformed render graph snapshot")
)

// Pass status values.
const (
	PassPending = "pending"
	PassReady   = "ready"
	PassDone    = "done"
	PassSkipped = "skipped"
)

// GraphConfig bounds the number of registered passes. A non-positive value
// means no bound.
type GraphConfig struct {
	MaxPasses int
}

// PassSpec is one render pass and its direct dependencies.
type PassSpec struct {
	PassID    string
	DependsOn []string
	Optional  bool
}

// PassState is the externally visible state of one render pass.
type PassState struct {
	PassID    string
	Status    string
	DependsOn []string
	Optional  bool
	Frame     int64
}

// GraphStats reports the current scheduler occupancy.
type GraphStats struct {
	Passes  int
	Pending int
	Ready   int
	Done    int
	Skipped int
}

// RenderGraphScheduler owns render pass definitions, dependency edges, pass
// states and the current frame number.
type RenderGraphScheduler struct {
	cfg   GraphConfig
	frame int64
	mu    sync.Mutex
}

// NewRenderGraphScheduler builds an empty scheduler with the given bound.
func NewRenderGraphScheduler(cfg GraphConfig) *RenderGraphScheduler {
	return &RenderGraphScheduler{cfg: cfg}
}

// Config returns the bounds the scheduler was built with.
func (s *RenderGraphScheduler) Config() GraphConfig {
	return s.cfg
}

// SetFrame moves the scheduler to a strictly newer frame and resets every pass
// to the pending state.
func (s *RenderGraphScheduler) SetFrame(frame int64) error {
	return errNotImplemented
}

// RegisterPass adds one render pass and its direct dependencies.
func (s *RenderGraphScheduler) RegisterPass(spec PassSpec) error {
	return errNotImplemented
}

// Validate checks that every dependency is registered and that the dependency
// graph has no cycle.
func (s *RenderGraphScheduler) Validate() error {
	return errNotImplemented
}

// Plan returns the deterministic execution order of all registered passes.
func (s *RenderGraphScheduler) Plan() ([]string, error) {
	return nil, errNotImplemented
}

// State returns the current state of one pass.
func (s *RenderGraphScheduler) State(passID string) (PassState, error) {
	return PassState{}, errNotImplemented
}

// RunPass executes one ready pass and records the current frame.
func (s *RenderGraphScheduler) RunPass(passID string) error {
	return errNotImplemented
}

// SkipPass skips one ready optional pass and treats its dependency as
// satisfied.
func (s *RenderGraphScheduler) SkipPass(passID string) error {
	return errNotImplemented
}

// Execute runs every not skipped pass of the current frame in plan order and
// returns the executed order.
func (s *RenderGraphScheduler) Execute() ([]string, error) {
	return nil, errNotImplemented
}

// Stats reports pass counts by state.
func (s *RenderGraphScheduler) Stats() GraphStats {
	return GraphStats{}
}

// Snapshot exports pass definitions, states, skip records and the frame.
func (s *RenderGraphScheduler) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole scheduler state from a snapshot.
func (s *RenderGraphScheduler) Restore(data []byte) error {
	return errNotImplemented
}
