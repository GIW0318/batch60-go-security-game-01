package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while building and resolving the animation blend tree.
var (
	ErrInvalidConfig    = errors.New("invalid blend config")
	ErrInvalidNode      = errors.New("invalid blend node")
	ErrBadWeight        = errors.New("invalid blend weight")
	ErrNodeExists       = errors.New("blend node already exists")
	ErrNodeNotFound     = errors.New("blend node not found")
	ErrParentNotFound   = errors.New("blend parent not found")
	ErrNodeBudget       = errors.New("blend node budget exhausted")
	ErrBlendCycle       = errors.New("blend graph cycle")
	ErrFrameOrder       = errors.New("frame order violated")
	ErrNoPositiveWeight = errors.New("no positive leaf weight")
	ErrBadSnapshot      = errors.New("malformed blend tree snapshot")
)

// BlendConfig carries the maximum number of nodes kept in one blend tree.
type BlendConfig struct {
	MaxNodes int
}

// BlendNodeInfo describes one node of the blend tree.
type BlendNodeInfo struct {
	NodeID   string
	ParentID string
	ClipID   string
	Weight   int
	Leaf     bool
	Depth    int
}

// BlendSample is one leaf contribution of a resolved frame.
type BlendSample struct {
	NodeID           string
	ClipID           string
	Weight           int
	NormalizedWeight int
}

// BlendResult is the normalized leaf set of one resolved frame.
type BlendResult struct {
	FrameID     int64
	Samples     []BlendSample
	TotalWeight int
	Settled     bool
}

// BlendPhase is the phase left by the most recent mutation or resolution.
type BlendPhase int

// Blend tree phases.
const (
	BlendIdle BlendPhase = iota
	BlendBlending
	BlendSettled
)

// BlendStats reports the current tree occupancy and frame counters.
type BlendStats struct {
	Nodes          int
	Leaves         int
	Frames         int64
	RejectedFrames int64
}

// AnimationBlendTree owns blend nodes, their parent links and the retained
// resolution result of the most recent frame.
type AnimationBlendTree struct {
	cfg BlendConfig
	mu  sync.Mutex
}

// NewAnimationBlendTree validates the configuration and builds an empty tree.
func NewAnimationBlendTree(cfg BlendConfig) (*AnimationBlendTree, error) {
	return nil, errNotImplemented
}

// Config returns the limits the tree was built with.
func (t *AnimationBlendTree) Config() BlendConfig {
	return BlendConfig{}
}

// AddNode registers one node under an existing parent or as a root when the
// parent identifier is empty.
func (t *AnimationBlendTree) AddNode(nodeID, parentID, clipID string, weight int) error {
	return errNotImplemented
}

// Reparent moves a node under another parent, or to the root when the parent
// identifier is empty.
func (t *AnimationBlendTree) Reparent(nodeID, parentID string) error {
	return errNotImplemented
}

// RemoveNode removes one node together with all of its descendants.
func (t *AnimationBlendTree) RemoveNode(nodeID string) error {
	return errNotImplemented
}

// SetWeight replaces the source weight of one node.
func (t *AnimationBlendTree) SetWeight(nodeID string, weight int) error {
	return errNotImplemented
}

// Resolve normalizes the positive leaf weights of one frame.
func (t *AnimationBlendTree) Resolve(frameID int64) (BlendResult, error) {
	return BlendResult{}, errNotImplemented
}

// Sample returns the retained leaf sample of the most recent resolution.
func (t *AnimationBlendTree) Sample(nodeID string) (BlendSample, bool) {
	return BlendSample{}, false
}

// LeafOrder returns leaf identifiers in deterministic depth-first order.
func (t *AnimationBlendTree) LeafOrder() []string {
	return nil
}

// NodeInfo returns a copy of one node description.
func (t *AnimationBlendTree) NodeInfo(nodeID string) (BlendNodeInfo, bool) {
	return BlendNodeInfo{}, false
}

// Phase returns the phase left by the most recent mutation or resolution.
func (t *AnimationBlendTree) Phase() BlendPhase {
	return BlendIdle
}

// Stats reports node, leaf and frame counters.
func (t *AnimationBlendTree) Stats() BlendStats {
	return BlendStats{}
}

// Reset clears nodes, frame state, phase and counters.
func (t *AnimationBlendTree) Reset() {}

// Snapshot exports nodes, weights, frame state, phase and the last result.
func (t *AnimationBlendTree) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole tree state from a snapshot.
func (t *AnimationBlendTree) Restore(data []byte) error {
	return errNotImplemented
}
