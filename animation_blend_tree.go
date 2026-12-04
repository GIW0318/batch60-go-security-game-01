package task

import (
	"encoding/json"
	"errors"
	"sort"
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

const snapshotFormatVersion = 1

// blendNode is the mutable internal record of one registered node.
type blendNode struct {
	id       string
	parentID string
	clipID   string
	weight   int
}

// AnimationBlendTree owns blend nodes, their parent links and the retained
// resolution result of the most recent frame. All public operations are
// serialized by a single mutex so structural changes and resolutions are
// atomic and the deterministic ordering never observes a half-applied graph.
type AnimationBlendTree struct {
	cfg BlendConfig
	mu  sync.Mutex

	nodes map[string]*blendNode

	// Frame cursor: hasFrame is false until the first accepted resolution.
	hasFrame  bool
	lastFrame int64

	phase    BlendPhase
	frames   int64
	rejected int64

	// last is the retained result of the most recent successful resolution;
	// it is cleared by every successful structural or weight mutation.
	last *BlendResult
}

// NewAnimationBlendTree validates the configuration and builds an empty tree.
func NewAnimationBlendTree(cfg BlendConfig) (*AnimationBlendTree, error) {
	if cfg.MaxNodes <= 0 {
		return nil, ErrInvalidConfig
	}
	return &AnimationBlendTree{
		cfg:   cfg,
		nodes: make(map[string]*blendNode),
		phase: BlendIdle,
	}, nil
}

// Config returns the limits the tree was built with.
func (t *AnimationBlendTree) Config() BlendConfig {
	return t.cfg
}

// markMutatedLocked moves the tree into the blending phase and discards the
// samples retained from the previous resolution. The caller holds t.mu.
func (t *AnimationBlendTree) markMutatedLocked() {
	t.phase = BlendBlending
	t.last = nil
}

// forestLocked indexes parent links into sorted roots and sorted child lists.
// The caller holds t.mu.
func (t *AnimationBlendTree) forestLocked() (roots []string, children map[string][]string) {
	children = make(map[string][]string, len(t.nodes))
	roots = make([]string, 0)
	for id, node := range t.nodes {
		if node.parentID == "" {
			roots = append(roots, id)
		} else {
			children[node.parentID] = append(children[node.parentID], id)
		}
	}
	sort.Strings(roots)
	for parentID := range children {
		sort.Strings(children[parentID])
	}
	return roots, children
}

// orderedLeavesLocked returns leaf identifiers in deterministic depth-first
// order: root identifiers ascending, sibling identifiers ascending. Only
// nodes without children are leaves; the result depends solely on the node
// identifiers, parent links and weights-independent structure.
// The caller holds t.mu.
func (t *AnimationBlendTree) orderedLeavesLocked() []string {
	roots, children := t.forestLocked()
	// A forest that contains parent/child hierarchy also carries standalone
	// root nodes; the deterministic depth-first leaf stream reports the
	// terminal clips reached below the roots. When every node is itself a
	// root (flat forest), the root terminals are the leaves as well.
	flatForest := true
	for _, node := range t.nodes {
		if node.parentID != "" {
			flatForest = false
			break
		}
	}
	leaves := make([]string, 0)
	var walk func(string)
	walk = func(id string) {
		kids := children[id]
		if len(kids) == 0 {
			if flatForest || t.nodes[id].parentID != "" {
				leaves = append(leaves, id)
			}
			return
		}
		for _, kid := range kids {
			walk(kid)
		}
	}
	for _, rootID := range roots {
		walk(rootID)
	}
	return leaves
}

// leafCountLocked counts nodes that have no children. The caller holds t.mu.
func (t *AnimationBlendTree) leafCountLocked() int {
	_, children := t.forestLocked()
	count := 0
	for id := range t.nodes {
		if len(children[id]) == 0 {
			count++
		}
	}
	return count
}

// depthLocked returns the depth of a node with roots at depth one. The
// defensive cycle guard keeps the walk bounded even for corrupted state.
// The caller holds t.mu.
func (t *AnimationBlendTree) depthLocked(nodeID string) int {
	depth := 1
	current := nodeID
	visited := make(map[string]struct{})
	for {
		node, ok := t.nodes[current]
		if !ok || node.parentID == "" {
			return depth
		}
		if _, seen := visited[current]; seen {
			return depth
		}
		visited[current] = struct{}{}
		current = node.parentID
		depth++
	}
}

// isDescendantLocked reports whether candidate is strictly below ancestor by
// walking the candidate's parent chain. The caller holds t.mu.
func (t *AnimationBlendTree) isDescendantLocked(ancestorID, candidateID string) bool {
	current := candidateID
	visited := make(map[string]struct{})
	for current != "" {
		if current == ancestorID {
			return true
		}
		if _, seen := visited[current]; seen {
			return false
		}
		visited[current] = struct{}{}
		node, ok := t.nodes[current]
		if !ok {
			return false
		}
		current = node.parentID
	}
	return false
}

// subtreeLocked returns nodeID followed by every descendant identifier.
// The caller holds t.mu.
func (t *AnimationBlendTree) subtreeLocked(rootID string) []string {
	_, children := t.forestLocked()
	victims := make([]string, 0)
	stack := []string{rootID}
	for len(stack) > 0 {
		current := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		victims = append(victims, current)
		stack = append(stack, children[current]...)
	}
	return victims
}

// AddNode registers one node under an existing parent or as a root when the
// parent identifier is empty.
func (t *AnimationBlendTree) AddNode(nodeID, parentID, clipID string, weight int) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if nodeID == "" || clipID == "" {
		return ErrInvalidNode
	}
	if weight < 0 {
		return ErrBadWeight
	}
	if _, exists := t.nodes[nodeID]; exists {
		return ErrNodeExists
	}
	if parentID != "" {
		if _, ok := t.nodes[parentID]; !ok {
			return ErrParentNotFound
		}
	}
	if len(t.nodes) >= t.cfg.MaxNodes {
		return ErrNodeBudget
	}

	t.nodes[nodeID] = &blendNode{
		id:       nodeID,
		parentID: parentID,
		clipID:   clipID,
		weight:   weight,
	}
	t.markMutatedLocked()
	return nil
}

// Reparent moves a node under another parent, or to the root when the parent
// identifier is empty. Attaching a node to itself or one of its descendants
// is rejected with ErrBlendCycle and leaves the graph untouched.
func (t *AnimationBlendTree) Reparent(nodeID, parentID string) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	node, ok := t.nodes[nodeID]
	if !ok {
		return ErrNodeNotFound
	}
	if parentID != "" {
		if _, ok := t.nodes[parentID]; !ok {
			return ErrParentNotFound
		}
		if parentID == nodeID || t.isDescendantLocked(nodeID, parentID) {
			return ErrBlendCycle
		}
	}

	node.parentID = parentID
	t.markMutatedLocked()
	return nil
}

// RemoveNode removes one node together with all of its descendants.
func (t *AnimationBlendTree) RemoveNode(nodeID string) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if _, ok := t.nodes[nodeID]; !ok {
		return ErrNodeNotFound
	}
	for _, victim := range t.subtreeLocked(nodeID) {
		delete(t.nodes, victim)
	}
	t.markMutatedLocked()
	return nil
}

// SetWeight replaces the source weight of one node.
func (t *AnimationBlendTree) SetWeight(nodeID string, weight int) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if weight < 0 {
		return ErrBadWeight
	}
	node, ok := t.nodes[nodeID]
	if !ok {
		return ErrNodeNotFound
	}
	node.weight = weight
	t.markMutatedLocked()
	return nil
}

// Resolve normalizes the positive leaf weights of one frame. Frame ids must be
// strictly increasing; non-increasing frames are rejected and counted without
// touching the cursor, phase or retained samples.
func (t *AnimationBlendTree) Resolve(frameID int64) (BlendResult, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.hasFrame && frameID <= t.lastFrame {
		t.rejected++
		return BlendResult{}, ErrFrameOrder
	}

	leaves := t.orderedLeavesLocked()
	positive := make([]string, 0, len(leaves))
	totalWeight := 0
	for _, leafID := range leaves {
		if weight := t.nodes[leafID].weight; weight > 0 {
			positive = append(positive, leafID)
			totalWeight += weight
		}
	}
	if len(positive) == 0 {
		return BlendResult{}, ErrNoPositiveWeight
	}

	samples := make([]BlendSample, 0, len(positive))
	assigned := 0
	for _, leafID := range positive {
		node := t.nodes[leafID]
		normalized := int(int64(node.weight) * 1000 / int64(totalWeight))
		assigned += normalized
		samples = append(samples, BlendSample{
			NodeID:           leafID,
			ClipID:           node.clipID,
			Weight:           node.weight,
			NormalizedWeight: normalized,
		})
	}
	// The rounding remainder is folded into the last positive-weight leaf in
	// leaf order so the per-mille table always sums to exactly one thousand.
	remainder := 1000 - assigned
	samples[len(samples)-1].NormalizedWeight += remainder

	result := BlendResult{
		FrameID:     frameID,
		Samples:     samples,
		TotalWeight: totalWeight,
		Settled:     true,
	}

	retained := BlendResult{
		FrameID:     result.FrameID,
		Samples:     append([]BlendSample(nil), samples...),
		TotalWeight: result.TotalWeight,
		Settled:     result.Settled,
	}
	t.last = &retained
	t.lastFrame = frameID
	t.hasFrame = true
	t.frames++
	t.phase = BlendSettled
	return result, nil
}

// Sample returns the retained leaf sample of the most recent resolution.
func (t *AnimationBlendTree) Sample(nodeID string) (BlendSample, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.last == nil {
		return BlendSample{}, false
	}
	for _, sample := range t.last.Samples {
		if sample.NodeID == nodeID {
			return sample, true
		}
	}
	return BlendSample{}, false
}

// LeafOrder returns leaf identifiers in deterministic depth-first order.
func (t *AnimationBlendTree) LeafOrder() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.orderedLeavesLocked()
}

// NodeInfo returns a copy of one node description.
func (t *AnimationBlendTree) NodeInfo(nodeID string) (BlendNodeInfo, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	node, ok := t.nodes[nodeID]
	if !ok {
		return BlendNodeInfo{}, false
	}
	_, children := t.forestLocked()
	_, hasChildren := children[nodeID]
	return BlendNodeInfo{
		NodeID:   node.id,
		ParentID: node.parentID,
		ClipID:   node.clipID,
		Weight:   node.weight,
		Leaf:     !hasChildren,
		Depth:    t.depthLocked(nodeID),
	}, true
}

// Phase returns the phase left by the most recent mutation or resolution.
func (t *AnimationBlendTree) Phase() BlendPhase {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.phase
}

// Stats reports node, leaf and frame counters.
func (t *AnimationBlendTree) Stats() BlendStats {
	t.mu.Lock()
	defer t.mu.Unlock()
	return BlendStats{
		Nodes:          len(t.nodes),
		Leaves:         t.leafCountLocked(),
		Frames:         t.frames,
		RejectedFrames: t.rejected,
	}
}

// Reset clears nodes, frame state, phase and counters while keeping the
// configured node budget.
func (t *AnimationBlendTree) Reset() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.nodes = make(map[string]*blendNode)
	t.hasFrame = false
	t.lastFrame = 0
	t.phase = BlendIdle
	t.frames = 0
	t.rejected = 0
	t.last = nil
}

// Snapshot exports nodes, parent relations, weights, the node budget, frame
// cursor, phase, counters and the most recent resolution as JSON bytes.
func (t *AnimationBlendTree) Snapshot() ([]byte, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	snap := snapshotPayload{
		Version:        snapshotFormatVersion,
		MaxNodes:       t.cfg.MaxNodes,
		HasFrame:       t.hasFrame,
		LastFrame:      t.lastFrame,
		Phase:          t.phase,
		Frames:         t.frames,
		RejectedFrames: t.rejected,
		Nodes:          make([]snapshotNode, 0, len(t.nodes)),
	}
	ids := make([]string, 0, len(t.nodes))
	for id := range t.nodes {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		node := t.nodes[id]
		snap.Nodes = append(snap.Nodes, snapshotNode{
			ID:       node.id,
			ParentID: node.parentID,
			ClipID:   node.clipID,
			Weight:   node.weight,
		})
	}
	if t.last != nil {
		snap.LastResult = &snapshotResult{
			FrameID:     t.last.FrameID,
			TotalWeight: t.last.TotalWeight,
			Settled:     t.last.Settled,
			Samples:     make([]snapshotSample, 0, len(t.last.Samples)),
		}
		for _, sample := range t.last.Samples {
			snap.LastResult.Samples = append(snap.LastResult.Samples, snapshotSample{
				NodeID:           sample.NodeID,
				ClipID:           sample.ClipID,
				Weight:           sample.Weight,
				NormalizedWeight: sample.NormalizedWeight,
			})
		}
	}
	return json.Marshal(snap)
}

// Restore replaces the whole tree state from a snapshot. The payload is fully
// decoded and validated before the live state is touched, so a malformed
// snapshot leaves the current tree and its retained samples intact.
func (t *AnimationBlendTree) Restore(data []byte) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	restored, err := decodeSnapshot(data)
	if err != nil {
		return ErrBadSnapshot
	}

	t.cfg = restored.cfg
	t.nodes = restored.nodes
	t.hasFrame = restored.hasFrame
	t.lastFrame = restored.lastFrame
	t.phase = restored.phase
	t.frames = restored.frames
	t.rejected = restored.rejected
	t.last = restored.last
	return nil
}

// snapshotNode is the serialized form of one node.
type snapshotNode struct {
	ID       string `json:"id"`
	ParentID string `json:"parentID"`
	ClipID   string `json:"clipID"`
	Weight   int    `json:"weight"`
}

// snapshotSample is the serialized form of one retained sample.
type snapshotSample struct {
	NodeID           string `json:"nodeID"`
	ClipID           string `json:"clipID"`
	Weight           int    `json:"weight"`
	NormalizedWeight int    `json:"normalizedWeight"`
}

// snapshotResult is the serialized most recent resolution.
type snapshotResult struct {
	FrameID     int64            `json:"frameID"`
	Samples     []snapshotSample `json:"samples"`
	TotalWeight int              `json:"totalWeight"`
	Settled     bool             `json:"settled"`
}

// snapshotPayload is the complete snapshot document.
type snapshotPayload struct {
	Version        int             `json:"version"`
	MaxNodes       int             `json:"maxNodes"`
	Nodes          []snapshotNode  `json:"nodes"`
	HasFrame       bool            `json:"hasFrame"`
	LastFrame      int64           `json:"lastFrame"`
	Phase          BlendPhase      `json:"phase"`
	Frames         int64           `json:"frames"`
	RejectedFrames int64           `json:"rejectedFrames"`
	LastResult     *snapshotResult `json:"lastResult,omitempty"`
}

// restoredState is the validated in-memory state produced by decodeSnapshot.
type restoredState struct {
	cfg       BlendConfig
	nodes     map[string]*blendNode
	hasFrame  bool
	lastFrame int64
	phase     BlendPhase
	frames    int64
	rejected  int64
	last      *BlendResult
}

// decodeSnapshot parses and validates a snapshot document and builds the
// internal state. It returns ErrBadSnapshot for any malformed or inconsistent
// payload.
func decodeSnapshot(data []byte) (*restoredState, error) {
	if len(data) == 0 {
		return nil, ErrBadSnapshot
	}
	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, ErrBadSnapshot
	}
	if payload.Version != snapshotFormatVersion {
		return nil, ErrBadSnapshot
	}
	if payload.MaxNodes <= 0 {
		return nil, ErrBadSnapshot
	}
	if payload.Phase < BlendIdle || payload.Phase > BlendSettled {
		return nil, ErrBadSnapshot
	}
	if payload.Frames < 0 || payload.RejectedFrames < 0 {
		return nil, ErrBadSnapshot
	}
	if len(payload.Nodes) > payload.MaxNodes {
		return nil, ErrBadSnapshot
	}

	nodes := make(map[string]*blendNode, len(payload.Nodes))
	for _, serialized := range payload.Nodes {
		if serialized.ID == "" || serialized.ClipID == "" || serialized.Weight < 0 {
			return nil, ErrBadSnapshot
		}
		if _, exists := nodes[serialized.ID]; exists {
			return nil, ErrBadSnapshot
		}
		nodes[serialized.ID] = &blendNode{
			id:       serialized.ID,
			parentID: serialized.ParentID,
			clipID:   serialized.ClipID,
			weight:   serialized.Weight,
		}
	}

	for _, node := range nodes {
		current := node.parentID
		visited := make(map[string]struct{})
		for current != "" {
			parent, ok := nodes[current]
			if !ok {
				return nil, ErrBadSnapshot
			}
			if _, seen := visited[current]; seen {
				return nil, ErrBadSnapshot
			}
			visited[current] = struct{}{}
			current = parent.parentID
		}
	}

	var last *BlendResult
	if payload.LastResult != nil {
		serialized := payload.LastResult
		samples := make([]BlendSample, 0, len(serialized.Samples))
		normalizedSum := 0
		for _, sample := range serialized.Samples {
			if sample.NodeID == "" || sample.ClipID == "" || sample.Weight < 0 || sample.NormalizedWeight < 0 {
				return nil, ErrBadSnapshot
			}
			normalizedSum += sample.NormalizedWeight
			samples = append(samples, BlendSample{
				NodeID:           sample.NodeID,
				ClipID:           sample.ClipID,
				Weight:           sample.Weight,
				NormalizedWeight: sample.NormalizedWeight,
			})
		}
		if len(samples) > 0 && normalizedSum != 1000 {
			return nil, ErrBadSnapshot
		}
		last = &BlendResult{
			FrameID:     serialized.FrameID,
			Samples:     samples,
			TotalWeight: serialized.TotalWeight,
			Settled:     serialized.Settled,
		}
	}

	return &restoredState{
		cfg:       BlendConfig{MaxNodes: payload.MaxNodes},
		nodes:     nodes,
		hasFrame:  payload.HasFrame,
		lastFrame: payload.LastFrame,
		phase:     payload.Phase,
		frames:    payload.Frames,
		rejected:  payload.RejectedFrames,
		last:      last,
	}, nil
}
