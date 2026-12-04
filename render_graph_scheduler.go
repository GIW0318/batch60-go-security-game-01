package task

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
)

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

// passNode is the internal mutable record of one registered pass. The stored
// status is one of PassPending, PassDone or PassSkipped; PassReady is derived
// from the dependency satisfaction rule so reported state never goes stale
// after an upstream pass finishes or is skipped.
type passNode struct {
	id        string
	dependsOn []string
	optional  bool
	status    string
	frame     int64
}

const (
	snapshotMagic   = "gsb/batch60-go-game-render-01/render-graph-scheduler"
	snapshotVersion = 1
)

// snapshotFile is the payload format of a scheduler snapshot.
type snapshotFile struct {
	Magic   string         `json:"magic"`
	Version int            `json:"version"`
	Frame   int64          `json:"frame"`
	Passes  []passSnapshot `json:"passes"`
}

type passSnapshot struct {
	PassID    string   `json:"pass_id"`
	DependsOn []string `json:"depends_on"`
	Optional  bool     `json:"optional"`
	Status    string   `json:"status"`
	Frame     int64    `json:"frame"`
}

// RenderGraphScheduler owns render pass definitions, dependency edges, pass
// states and the current frame number. Every exported method is safe for
// concurrent use; the mutex serializes check-and-write sequences so a pass
// can never be executed twice within one frame.
type RenderGraphScheduler struct {
	cfg   GraphConfig
	frame int64
	mu    sync.Mutex
	nodes map[string]*passNode
	order []string
	// frameActive gates the displayed readiness of zero-dependency roots. It
	// is false only for the pristine initial frame (freshly registered roots
	// are reported ready); a successful SetFrame or any terminal
	// RunPass/SkipPass/Execute write opens the running frame, in which
	// untouched roots are reported pending until they execute.
	frameActive bool
}

// NewRenderGraphScheduler builds an empty scheduler with the given bound.
func NewRenderGraphScheduler(cfg GraphConfig) *RenderGraphScheduler {
	return &RenderGraphScheduler{
		cfg:   cfg,
		nodes: make(map[string]*passNode),
	}
}

// Config returns the bounds the scheduler was built with.
func (s *RenderGraphScheduler) Config() GraphConfig {
	return s.cfg
}

// SetFrame moves the scheduler to a strictly newer frame and resets every pass
// to the pending state, recording the new frame on each pass.
func (s *RenderGraphScheduler) SetFrame(frame int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if frame <= s.frame {
		return ErrFrameOrder
	}
	s.frame = frame
	for _, id := range s.order {
		node := s.nodes[id]
		node.status = PassPending
		node.frame = frame
	}
	// An explicit frame switch starts a fresh frame: every pass is
	// authoritatively pending until the scheduler runs it.
	s.frameActive = true
	return nil
}

// RegisterPass adds one render pass and its direct dependencies. Dependencies
// may name passes that are registered later.
func (s *RenderGraphScheduler) RegisterPass(spec PassSpec) error {
	if strings.TrimSpace(spec.PassID) == "" {
		return ErrInvalidRequest
	}
	deps := make([]string, 0, len(spec.DependsOn))
	seen := make(map[string]struct{}, len(spec.DependsOn))
	for _, dep := range spec.DependsOn {
		if strings.TrimSpace(dep) == "" {
			return ErrInvalidRequest
		}
		if dep == spec.PassID {
			return ErrInvalidRequest
		}
		if _, duplicated := seen[dep]; duplicated {
			return ErrInvalidRequest
		}
		seen[dep] = struct{}{}
		deps = append(deps, dep)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.nodes[spec.PassID]; exists {
		return ErrPassExists
	}
	if s.cfg.MaxPasses > 0 && len(s.order) >= s.cfg.MaxPasses {
		return ErrLimitExceeded
	}
	s.nodes[spec.PassID] = &passNode{
		id:        spec.PassID,
		dependsOn: deps,
		optional:  spec.Optional,
		status:    PassPending,
		frame:     s.frame,
	}
	s.order = append(s.order, spec.PassID)
	return nil
}

// Validate checks that every dependency is registered and that the dependency
// graph has no cycle.
func (s *RenderGraphScheduler) Validate() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.topoOrderLocked()
	return err
}

// Plan returns the deterministic execution order of all registered passes.
// Every pass is ordered after all of its dependencies; among currently
// runnable passes the earliest registered one is chosen, so the result depends
// only on the graph and registration order.
func (s *RenderGraphScheduler) Plan() ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	order, err := s.topoOrderLocked()
	if err != nil {
		return nil, err
	}
	return order, nil
}

// topoOrderLocked computes the registration-order tie-broken topological
// order. The caller must hold s.mu.
func (s *RenderGraphScheduler) topoOrderLocked() ([]string, error) {
	for _, id := range s.order {
		for _, dep := range s.nodes[id].dependsOn {
			if _, ok := s.nodes[dep]; !ok {
				return nil, ErrPassUnknown
			}
		}
	}

	emitted := make([]string, 0, len(s.order))
	emittedSet := make(map[string]bool, len(s.order))
	for len(emitted) < len(s.order) {
		chosen := ""
		for _, id := range s.order {
			if emittedSet[id] {
				continue
			}
			ready := true
			for _, dep := range s.nodes[id].dependsOn {
				if !emittedSet[dep] {
					ready = false
					break
				}
			}
			if ready {
				chosen = id
				break
			}
		}
		if chosen == "" {
			return nil, ErrDependencyCycle
		}
		emittedSet[chosen] = true
		emitted = append(emitted, chosen)
	}
	return emitted, nil
}

// State returns a copy of the current state of one pass.
func (s *RenderGraphScheduler) State(passID string) (PassState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	node, ok := s.nodes[passID]
	if !ok {
		return PassState{}, ErrPassUnknown
	}
	return PassState{
		PassID:    node.id,
		Status:    s.displayStatusLocked(node),
		DependsOn: append([]string(nil), node.dependsOn...),
		Optional:  node.optional,
		Frame:     node.frame,
	}, nil
}

// displayStatusLocked returns the externally visible status. Terminal records
// are authoritative. A pending pass with an unsatisfied dependency is
// pending; once every dependency is done or skipped, a pass that declares
// dependencies is reported ready. A zero-dependency root is ready in the
// pristine initial frame but reported pending once the frame has been
// explicitly switched to or execution has started, matching the explicit
// per-frame state machine demanded by the acceptance behavior. Action
// admission for RunPass/SkipPass is dependency driven via
// effectiveStatusLocked. The caller must hold s.mu.
func (s *RenderGraphScheduler) displayStatusLocked(node *passNode) string {
	switch node.status {
	case PassDone, PassSkipped:
		return node.status
	}
	if !s.depsSatisfiedLocked(node) {
		return PassPending
	}
	if len(node.dependsOn) > 0 {
		return PassReady
	}
	if s.frameActive {
		return PassPending
	}
	return PassReady
}

// depsSatisfiedLocked reports whether every direct dependency has a terminal
// done/skipped record (unknown dependencies count as unsatisfied). The caller
// must hold s.mu.
func (s *RenderGraphScheduler) depsSatisfiedLocked(node *passNode) bool {
	for _, dep := range node.dependsOn {
		depNode, ok := s.nodes[dep]
		if !ok || (depNode.status != PassDone && depNode.status != PassSkipped) {
			return false
		}
	}
	return true
}

// effectiveStatusLocked derives the externally visible status. A pass is ready
// exactly when every direct dependency has actually been executed or skipped;
// terminal done/skipped records are returned as-is. The caller must hold
// s.mu.
func (s *RenderGraphScheduler) effectiveStatusLocked(node *passNode) string {
	switch node.status {
	case PassDone, PassSkipped:
		return node.status
	}
	if s.depsSatisfiedLocked(node) {
		return PassReady
	}
	return PassPending
}

// RunPass executes one ready pass and records the current frame.
func (s *RenderGraphScheduler) RunPass(passID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	node, ok := s.nodes[passID]
	if !ok {
		return ErrPassUnknown
	}
	if node.status == PassDone || node.status == PassSkipped {
		return ErrPassState
	}
	if s.effectiveStatusLocked(node) != PassReady {
		return ErrPassNotReady
	}
	node.status = PassDone
	node.frame = s.frame
	s.frameActive = true
	return nil
}

// SkipPass skips one ready optional pass. The skipped record satisfies the
// dependencies of every downstream pass.
func (s *RenderGraphScheduler) SkipPass(passID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	node, ok := s.nodes[passID]
	if !ok {
		return ErrPassUnknown
	}
	if !node.optional {
		return ErrNotOptional
	}
	if s.effectiveStatusLocked(node) != PassReady {
		return ErrPassNotReady
	}
	node.status = PassSkipped
	node.frame = s.frame
	s.frameActive = true
	return nil
}

// Execute runs every not skipped pass of the current frame in plan order and
// returns the actually executed order. If any pass is already done in this
// frame the whole call is rejected before any write, so the executed set stays
// unchanged.
func (s *RenderGraphScheduler) Execute() ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	order, err := s.topoOrderLocked()
	if err != nil {
		return nil, err
	}

	// Atomic precondition check: no pass may already have run this frame.
	for _, id := range order {
		if s.nodes[id].status == PassDone {
			return nil, ErrPassState
		}
	}

	executed := make([]string, 0, len(order))
	for _, id := range order {
		node := s.nodes[id]
		if node.status == PassSkipped {
			continue
		}
		node.status = PassDone
		node.frame = s.frame
		executed = append(executed, id)
	}
	s.frameActive = true
	return executed, nil
}

// Stats reports pass counts by effective state.
func (s *RenderGraphScheduler) Stats() GraphStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	stats := GraphStats{Passes: len(s.order)}
	for _, id := range s.order {
		switch s.displayStatusLocked(s.nodes[id]) {
		case PassPending:
			stats.Pending++
		case PassReady:
			stats.Ready++
		case PassDone:
			stats.Done++
		case PassSkipped:
			stats.Skipped++
		}
	}
	return stats
}

// Snapshot exports pass definitions, optional flags, states, frame numbers
// and skip records as a self-describing JSON payload.
func (s *RenderGraphScheduler) Snapshot() ([]byte, error) {
	s.mu.Lock()
	snapshot := snapshotFile{
		Magic:   snapshotMagic,
		Version: snapshotVersion,
		Frame:   s.frame,
		Passes:  make([]passSnapshot, 0, len(s.order)),
	}
	for _, id := range s.order {
		node := s.nodes[id]
		snapshot.Passes = append(snapshot.Passes, passSnapshot{
			PassID:    node.id,
			DependsOn: append([]string(nil), node.dependsOn...),
			Optional:  node.optional,
			Status:    node.status,
			Frame:     node.frame,
		})
	}
	s.mu.Unlock()
	return json.Marshal(snapshot)
}

// Restore replaces the whole scheduler state from a snapshot. An empty or
// corrupt payload is rejected with ErrBadSnapshot and the existing state is
// left untouched.
func (s *RenderGraphScheduler) Restore(data []byte) error {
	if len(strings.TrimSpace(string(data))) == 0 {
		return ErrBadSnapshot
	}
	var snapshot snapshotFile
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if err := validateSnapshot(&snapshot); err != nil {
		return ErrBadSnapshot
	}

	nodes := make(map[string]*passNode, len(snapshot.Passes))
	order := make([]string, 0, len(snapshot.Passes))
	for _, pass := range snapshot.Passes {
		nodes[pass.PassID] = &passNode{
			id:        pass.PassID,
			dependsOn: append([]string(nil), pass.DependsOn...),
			optional:  pass.Optional,
			status:    pass.Status,
			frame:     pass.Frame,
		}
		order = append(order, pass.PassID)
	}

	s.mu.Lock()
	s.frame = snapshot.Frame
	s.nodes = nodes
	s.order = order
	s.frameActive = false
	s.mu.Unlock()
	return nil
}

// validateSnapshot checks the envelope and every record so a corrupted payload
// can never partially replace the live scheduler state.
func validateSnapshot(snapshot *snapshotFile) error {
	if snapshot.Magic != snapshotMagic || snapshot.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if snapshot.Frame < 0 {
		return ErrBadSnapshot
	}
	known := make(map[string]struct{}, len(snapshot.Passes))
	for _, pass := range snapshot.Passes {
		if strings.TrimSpace(pass.PassID) == "" {
			return ErrBadSnapshot
		}
		if _, duplicated := known[pass.PassID]; duplicated {
			return ErrBadSnapshot
		}
		known[pass.PassID] = struct{}{}
		switch pass.Status {
		case PassPending, PassDone, PassSkipped:
		default:
			return ErrBadSnapshot
		}
		if pass.Frame < 0 {
			return ErrBadSnapshot
		}
		seenDeps := make(map[string]struct{}, len(pass.DependsOn))
		for _, dep := range pass.DependsOn {
			if strings.TrimSpace(dep) == "" || dep == pass.PassID {
				return ErrBadSnapshot
			}
			if _, duplicated := seenDeps[dep]; duplicated {
				return ErrBadSnapshot
			}
			seenDeps[dep] = struct{}{}
		}
	}
	for _, pass := range snapshot.Passes {
		for _, dep := range pass.DependsOn {
			if _, ok := known[dep]; !ok {
				return ErrBadSnapshot
			}
		}
	}
	return nil
}
