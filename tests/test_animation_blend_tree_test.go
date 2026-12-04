package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch60-go-game-render-05"
)

func newBlendTree(t *testing.T, maxNodes int) *impl.AnimationBlendTree {
	t.Helper()
	tree, err := impl.NewAnimationBlendTree(impl.BlendConfig{MaxNodes: maxNodes})
	if err != nil {
		t.Fatalf("NewAnimationBlendTree(max=%d) failed: %v", maxNodes, err)
	}
	return tree
}

func mustAddNode(t *testing.T, tree *impl.AnimationBlendTree, nodeID, parentID, clipID string, weight int) {
	t.Helper()
	if err := tree.AddNode(nodeID, parentID, clipID, weight); err != nil {
		t.Fatalf("AddNode(%q, %q, %q, %d) failed: %v", nodeID, parentID, clipID, weight, err)
	}
}

func mustResolveBlend(t *testing.T, tree *impl.AnimationBlendTree, frameID int64) impl.BlendResult {
	t.Helper()
	result, err := tree.Resolve(frameID)
	if err != nil {
		t.Fatalf("Resolve(%d) failed: %v", frameID, err)
	}
	return result
}

func TestAnimationBlendTreeValidatesConfig(t *testing.T) {
	if _, err := impl.NewAnimationBlendTree(impl.BlendConfig{MaxNodes: 0}); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("zero node budget error = %v, want ErrInvalidConfig", err)
	}
	if _, err := impl.NewAnimationBlendTree(impl.BlendConfig{MaxNodes: -3}); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("negative node budget error = %v, want ErrInvalidConfig", err)
	}
	tree := newBlendTree(t, 8)
	if tree.Config().MaxNodes != 8 {
		t.Fatalf("Config().MaxNodes = %d, want 8", tree.Config().MaxNodes)
	}
	if tree.Phase() != impl.BlendIdle {
		t.Fatalf("initial phase = %v, want BlendIdle", tree.Phase())
	}
}

func TestAddNodeValidatesAndRejectsDuplicates(t *testing.T) {
	tree := newBlendTree(t, 8)
	if err := tree.AddNode("", "", "clip", 1); !errors.Is(err, impl.ErrInvalidNode) {
		t.Fatalf("blank node error = %v, want ErrInvalidNode", err)
	}
	if err := tree.AddNode("a", "", "", 1); !errors.Is(err, impl.ErrInvalidNode) {
		t.Fatalf("blank clip error = %v, want ErrInvalidNode", err)
	}
	if err := tree.AddNode("a", "", "clip", -1); !errors.Is(err, impl.ErrBadWeight) {
		t.Fatalf("negative weight error = %v, want ErrBadWeight", err)
	}
	if err := tree.AddNode("a", "ghost", "clip", 1); !errors.Is(err, impl.ErrParentNotFound) {
		t.Fatalf("unknown parent error = %v, want ErrParentNotFound", err)
	}
	mustAddNode(t, tree, "root", "", "clip-root", 2)
	if err := tree.AddNode("root", "", "clip-other", 1); !errors.Is(err, impl.ErrNodeExists) {
		t.Fatalf("duplicate node error = %v, want ErrNodeExists", err)
	}
	mustAddNode(t, tree, "leaf", "root", "clip-leaf", 1)
	info, ok := tree.NodeInfo("leaf")
	if !ok || info.ParentID != "root" || info.ClipID != "clip-leaf" || info.Weight != 1 || !info.Leaf || info.Depth != 2 {
		t.Fatalf("leaf info = %+v/%v, want a depth 2 leaf under root", info, ok)
	}
	rootInfo, ok := tree.NodeInfo("root")
	if !ok || rootInfo.Leaf || rootInfo.Depth != 1 {
		t.Fatalf("root info = %+v/%v, want an internal root", rootInfo, ok)
	}
	if _, ok := tree.NodeInfo("ghost"); ok {
		t.Fatal("NodeInfo reported an unknown node")
	}
}

func TestAddNodeEnforcesBudget(t *testing.T) {
	tree := newBlendTree(t, 3)
	mustAddNode(t, tree, "root", "", "clip-root", 1)
	mustAddNode(t, tree, "a", "root", "clip-a", 1)
	mustAddNode(t, tree, "b", "root", "clip-b", 1)
	if err := tree.AddNode("c", "root", "clip-c", 1); !errors.Is(err, impl.ErrNodeBudget) {
		t.Fatalf("over budget error = %v, want ErrNodeBudget", err)
	}
	if _, ok := tree.NodeInfo("c"); ok {
		t.Fatal("budget rejection registered the node")
	}
	stats := tree.Stats()
	if stats.Nodes != 3 || stats.Leaves != 2 {
		t.Fatalf("stats = %+v, want three nodes and two leaves", stats)
	}
}

func TestRemoveNodeRemovesSubtree(t *testing.T) {
	tree := newBlendTree(t, 8)
	mustAddNode(t, tree, "root", "", "clip-root", 1)
	mustAddNode(t, tree, "group", "root", "clip-group", 1)
	mustAddNode(t, tree, "leaf", "group", "clip-leaf", 1)
	if stats := tree.Stats(); stats.Nodes != 3 || stats.Leaves != 1 {
		t.Fatalf("stats before removal = %+v, want three nodes and one leaf", stats)
	}
	if err := tree.RemoveNode("group"); err != nil {
		t.Fatalf("RemoveNode(group) failed: %v", err)
	}
	if _, ok := tree.NodeInfo("leaf"); ok {
		t.Fatal("removing a node kept its descendant")
	}
	if stats := tree.Stats(); stats.Nodes != 1 || stats.Leaves != 1 {
		t.Fatalf("stats after removal = %+v, want one leaf root", stats)
	}
	if err := tree.RemoveNode("ghost"); !errors.Is(err, impl.ErrNodeNotFound) {
		t.Fatalf("unknown removal error = %v, want ErrNodeNotFound", err)
	}
}

func TestSetWeightValidatesAndInvalidatesSample(t *testing.T) {
	tree := newBlendTree(t, 8)
	mustAddNode(t, tree, "root", "", "clip-root", 1)
	mustAddNode(t, tree, "a", "root", "clip-a", 1)
	mustResolveBlend(t, tree, 1)
	if _, ok := tree.Sample("a"); !ok {
		t.Fatal("Sample missed the resolved leaf")
	}
	if err := tree.SetWeight("a", 5); err != nil {
		t.Fatalf("SetWeight(5) failed: %v", err)
	}
	info, ok := tree.NodeInfo("a")
	if !ok || info.Weight != 5 {
		t.Fatalf("node after weight change = %+v/%v, want weight 5", info, ok)
	}
	if tree.Phase() != impl.BlendBlending {
		t.Fatalf("phase after weight change = %v, want BlendBlending", tree.Phase())
	}
	if _, ok := tree.Sample("a"); ok {
		t.Fatal("weight change kept the stale sample")
	}
	if err := tree.SetWeight("a", -2); !errors.Is(err, impl.ErrBadWeight) {
		t.Fatalf("negative weight error = %v, want ErrBadWeight", err)
	}
	if err := tree.SetWeight("ghost", 1); !errors.Is(err, impl.ErrNodeNotFound) {
		t.Fatalf("unknown node weight error = %v, want ErrNodeNotFound", err)
	}
}

func TestReparentMovesBranch(t *testing.T) {
	tree := newBlendTree(t, 8)
	mustAddNode(t, tree, "r1", "", "clip-r1", 1)
	mustAddNode(t, tree, "r2", "", "clip-r2", 1)
	mustAddNode(t, tree, "leaf", "r1", "clip-leaf", 1)
	if order := tree.LeafOrder(); len(order) != 1 || order[0] != "leaf" {
		t.Fatalf("leaf order = %v, want [leaf]", order)
	}
	if err := tree.Reparent("leaf", "r2"); err != nil {
		t.Fatalf("Reparent(leaf, r2) failed: %v", err)
	}
	info, ok := tree.NodeInfo("leaf")
	if !ok || info.ParentID != "r2" || info.Depth != 2 {
		t.Fatalf("reparented node = %+v/%v, want a depth 2 child of r2", info, ok)
	}
	if err := tree.Reparent("leaf", ""); err != nil {
		t.Fatalf("Reparent(leaf, root) failed: %v", err)
	}
	order := tree.LeafOrder()
	if len(order) != 3 || order[0] != "leaf" || order[1] != "r1" || order[2] != "r2" {
		t.Fatalf("leaf order after detaching = %v, want [leaf r1 r2]", order)
	}
	if err := tree.Reparent("ghost", "r1"); !errors.Is(err, impl.ErrNodeNotFound) {
		t.Fatalf("unknown node reparent error = %v, want ErrNodeNotFound", err)
	}
	if err := tree.Reparent("leaf", "ghost"); !errors.Is(err, impl.ErrParentNotFound) {
		t.Fatalf("unknown parent reparent error = %v, want ErrParentNotFound", err)
	}
}

func TestResolveNormalizesLeafWeights(t *testing.T) {
	tree := newBlendTree(t, 8)
	mustAddNode(t, tree, "root", "", "clip-root", 1)
	mustAddNode(t, tree, "b", "root", "clip-b", 1)
	mustAddNode(t, tree, "a", "root", "clip-a", 3)
	result := mustResolveBlend(t, tree, 1)
	if !result.Settled || result.FrameID != 1 || result.TotalWeight != 4 {
		t.Fatalf("result = %+v, want settled frame 1 with total weight 4", result)
	}
	if len(result.Samples) != 2 {
		t.Fatalf("samples = %+v, want two leaves", result.Samples)
	}
	if result.Samples[0].NodeID != "a" || result.Samples[0].NormalizedWeight != 750 {
		t.Fatalf("first sample = %+v, want leaf a at 750", result.Samples[0])
	}
	if result.Samples[1].NodeID != "b" || result.Samples[1].NormalizedWeight != 250 {
		t.Fatalf("second sample = %+v, want leaf b at 250", result.Samples[1])
	}
	sum := 0
	for _, sample := range result.Samples {
		sum += sample.NormalizedWeight
	}
	if sum != 1000 {
		t.Fatalf("normalized sum = %d, want 1000", sum)
	}
	if sample, ok := tree.Sample("a"); !ok || sample.NormalizedWeight != 750 {
		t.Fatalf("Sample(a) = %+v/%v, want 750", sample, ok)
	}
	if tree.Phase() != impl.BlendSettled {
		t.Fatalf("phase = %v, want BlendSettled", tree.Phase())
	}
}

func TestResolveDeterministicLeafOrder(t *testing.T) {
	tree := newBlendTree(t, 8)
	mustAddNode(t, tree, "root", "", "clip-root", 1)
	mustAddNode(t, tree, "c", "root", "clip-c", 1)
	mustAddNode(t, tree, "a", "root", "clip-a", 1)
	mustAddNode(t, tree, "b", "root", "clip-b", 1)
	order := tree.LeafOrder()
	if len(order) != 3 || order[0] != "a" || order[1] != "b" || order[2] != "c" {
		t.Fatalf("leaf order = %v, want [a b c]", order)
	}
	result := mustResolveBlend(t, tree, 1)
	if len(result.Samples) != 3 {
		t.Fatalf("samples = %+v, want three", result.Samples)
	}
	for i, want := range []string{"a", "b", "c"} {
		if result.Samples[i].NodeID != want {
			t.Fatalf("sample %d = %q, want %q", i, result.Samples[i].NodeID, want)
		}
	}
	if result.Samples[0].NormalizedWeight != 333 || result.Samples[1].NormalizedWeight != 333 || result.Samples[2].NormalizedWeight != 334 {
		t.Fatalf("weights = %d/%d/%d, want 333/333/334", result.Samples[0].NormalizedWeight, result.Samples[1].NormalizedWeight, result.Samples[2].NormalizedWeight)
	}
	total := result.Samples[0].NormalizedWeight + result.Samples[1].NormalizedWeight + result.Samples[2].NormalizedWeight
	if total != 1000 {
		t.Fatalf("normalized total = %d, want 1000", total)
	}
}

func TestResolveRejectsNonIncreasingFrames(t *testing.T) {
	tree := newBlendTree(t, 8)
	mustAddNode(t, tree, "root", "", "clip-root", 1)
	mustResolveBlend(t, tree, 1)
	if _, err := tree.Resolve(1); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("duplicate frame error = %v, want ErrFrameOrder", err)
	}
	if _, err := tree.Resolve(0); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("backward frame error = %v, want ErrFrameOrder", err)
	}
	stats := tree.Stats()
	if stats.Frames != 1 || stats.RejectedFrames != 2 {
		t.Fatalf("stats = %+v, want one frame and two rejections", stats)
	}
	if tree.Phase() != impl.BlendSettled {
		t.Fatalf("phase after rejected frames = %v, want BlendSettled", tree.Phase())
	}
}

func TestSnapshotRestorePreservesTree(t *testing.T) {
	tree := newBlendTree(t, 8)
	mustAddNode(t, tree, "root", "", "clip-root", 1)
	mustAddNode(t, tree, "a", "root", "clip-a", 1)
	mustAddNode(t, tree, "b", "root", "clip-b", 3)
	mustResolveBlend(t, tree, 1)
	before := tree.Stats()
	data, err := tree.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newBlendTree(t, 1)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config().MaxNodes != 8 {
		t.Fatalf("restored MaxNodes = %d, want 8", restored.Config().MaxNodes)
	}
	if restored.Phase() != impl.BlendSettled {
		t.Fatalf("restored phase = %v, want BlendSettled", restored.Phase())
	}
	if restored.Stats() != before {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), before)
	}
	if sample, ok := restored.Sample("b"); !ok || sample.NormalizedWeight != 750 {
		t.Fatalf("restored Sample(b) = %+v/%v, want 750", sample, ok)
	}
	if _, err := restored.Resolve(1); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("restored duplicate frame error = %v, want ErrFrameOrder", err)
	}
	next := mustResolveBlend(t, restored, 2)
	if next.FrameID != 2 || next.Samples[1].NormalizedWeight != 750 {
		t.Fatalf("next result = %+v, want frame 2 with leaf b at 750", next)
	}
}

func TestRestoreRejectsMalformedAndKeepsTree(t *testing.T) {
	tree := newBlendTree(t, 8)
	mustAddNode(t, tree, "root", "", "clip-root", 1)
	mustAddNode(t, tree, "a", "root", "clip-a", 1)
	mustResolveBlend(t, tree, 1)
	if err := tree.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := tree.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if info, ok := tree.NodeInfo("a"); !ok || info.Weight != 1 {
		t.Fatalf("node after bad restore = %+v/%v, want weight 1", info, ok)
	}
	if _, ok := tree.Sample("a"); !ok {
		t.Fatal("bad restore dropped the retained sample")
	}
	next := mustResolveBlend(t, tree, 2)
	if next.FrameID != 2 {
		t.Fatalf("next frame = %d, want 2", next.FrameID)
	}
}

func TestStatsCountNodesLeavesAndFrames(t *testing.T) {
	tree := newBlendTree(t, 8)
	mustAddNode(t, tree, "root", "", "clip-root", 1)
	mustAddNode(t, tree, "a", "root", "clip-a", 1)
	mustAddNode(t, tree, "b", "root", "clip-b", 1)
	if stats := tree.Stats(); stats.Nodes != 3 || stats.Leaves != 2 || stats.Frames != 0 || stats.RejectedFrames != 0 {
		t.Fatalf("initial stats = %+v, want three nodes, two leaves and no frames", stats)
	}
	mustResolveBlend(t, tree, 1)
	if _, err := tree.Resolve(1); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("duplicate frame error = %v, want ErrFrameOrder", err)
	}
	stats := tree.Stats()
	if stats.Nodes != 3 || stats.Leaves != 2 || stats.Frames != 1 || stats.RejectedFrames != 1 {
		t.Fatalf("stats = %+v, want three nodes, two leaves, one frame and one rejection", stats)
	}
}

func TestResetClearsTreeAndFrames(t *testing.T) {
	tree := newBlendTree(t, 8)
	mustAddNode(t, tree, "root", "", "clip-root", 1)
	mustAddNode(t, tree, "a", "root", "clip-a", 1)
	mustResolveBlend(t, tree, 3)
	tree.Reset()
	if tree.Phase() != impl.BlendIdle {
		t.Fatalf("phase after reset = %v, want BlendIdle", tree.Phase())
	}
	if stats := tree.Stats(); stats != (impl.BlendStats{}) {
		t.Fatalf("stats after reset = %+v, want zero", stats)
	}
	if order := tree.LeafOrder(); len(order) != 0 {
		t.Fatalf("leaf order after reset = %v, want empty", order)
	}
	if _, err := tree.Resolve(1); !errors.Is(err, impl.ErrNoPositiveWeight) {
		t.Fatalf("empty resolve error = %v, want ErrNoPositiveWeight", err)
	}
	mustAddNode(t, tree, "fresh", "", "clip-fresh", 2)
	result := mustResolveBlend(t, tree, 1)
	if result.FrameID != 1 || len(result.Samples) != 1 || result.Samples[0].NormalizedWeight != 1000 {
		t.Fatalf("result after reset = %+v, want frame 1 with one full-weight leaf", result)
	}
}

func TestResolveAcrossMultipleRoots(t *testing.T) {
	tree := newBlendTree(t, 8)
	mustAddNode(t, tree, "z-root", "", "clip-z", 1)
	mustAddNode(t, tree, "a-root", "", "clip-a", 3)
	order := tree.LeafOrder()
	if len(order) != 2 || order[0] != "a-root" || order[1] != "z-root" {
		t.Fatalf("leaf order = %v, want [a-root z-root]", order)
	}
	result := mustResolveBlend(t, tree, 1)
	if len(result.Samples) != 2 || result.TotalWeight != 4 {
		t.Fatalf("result = %+v, want two samples with total weight 4", result)
	}
	if result.Samples[0].NormalizedWeight != 750 || result.Samples[1].NormalizedWeight != 250 {
		t.Fatalf("weights = %d/%d, want 750/250", result.Samples[0].NormalizedWeight, result.Samples[1].NormalizedWeight)
	}
	if stats := tree.Stats(); stats.Nodes != 2 || stats.Leaves != 2 {
		t.Fatalf("stats = %+v, want two leaf roots", stats)
	}
}

func TestConcurrentAddNodeHasSingleWinner(t *testing.T) {
	tree := newBlendTree(t, 8)
	mustAddNode(t, tree, "root", "", "clip-root", 1)
	const workers = 16
	var wg sync.WaitGroup
	results := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results <- tree.AddNode("leaf", "root", "clip-leaf", 1)
		}()
	}
	wg.Wait()
	close(results)
	accepted := 0
	for err := range results {
		switch {
		case err == nil:
			accepted++
		case errors.Is(err, impl.ErrNodeExists):
		default:
			t.Fatalf("unexpected concurrent add error = %v", err)
		}
	}
	if accepted != 1 {
		t.Fatalf("accepted adds = %d, want 1", accepted)
	}
	if stats := tree.Stats(); stats.Nodes != 2 || stats.Leaves != 1 {
		t.Fatalf("stats after concurrent add = %+v, want two nodes and one leaf", stats)
	}
}
