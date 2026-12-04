package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch60-go-safety-net-07"
)

func newReplacer(max int) *impl.AllowedIpsReplacer {
	return impl.NewAllowedIpsReplacer(impl.AllowedIPsConfig{MaxBlocksPerPeer: max})
}

func mustAddPeer(t *testing.T, r *impl.AllowedIpsReplacer, peerID string) {
	t.Helper()
	if err := r.AddPeer(peerID); err != nil {
		t.Fatalf("AddPeer(%q) failed: %v", peerID, err)
	}
}

func mustReplace(t *testing.T, r *impl.AllowedIpsReplacer, peerID string, blocks []string) impl.PeerAssignment {
	t.Helper()
	assignment, err := r.Replace(peerID, blocks)
	if err != nil {
		t.Fatalf("Replace(%q) failed: %v", peerID, err)
	}
	return assignment
}

func TestAddPeerValidatesAndRejectsDuplicate(t *testing.T) {
	r := newReplacer(4)
	if err := r.AddPeer("  "); !errors.Is(err, impl.ErrInvalidPeer) {
		t.Fatalf("blank peer error = %v, want ErrInvalidPeer", err)
	}
	mustAddPeer(t, r, "peer-a")
	if err := r.AddPeer("peer-a"); !errors.Is(err, impl.ErrPeerExists) {
		t.Fatalf("duplicate peer error = %v, want ErrPeerExists", err)
	}
	if err := r.RemovePeer("peer-ghost"); !errors.Is(err, impl.ErrPeerNotFound) {
		t.Fatalf("remove unknown peer error = %v, want ErrPeerNotFound", err)
	}
	if err := r.RemovePeer(" "); !errors.Is(err, impl.ErrInvalidPeer) {
		t.Fatalf("remove blank peer error = %v, want ErrInvalidPeer", err)
	}
	if stats := r.Stats(); stats.Peers != 1 || stats.Blocks != 0 {
		t.Fatalf("stats = %+v, want one peer without blocks", stats)
	}
}

func TestReplaceRequiresPeer(t *testing.T) {
	r := newReplacer(4)
	if _, err := r.Replace("peer-ghost", []string{"10.0.0.0/8"}); !errors.Is(err, impl.ErrPeerNotFound) {
		t.Fatalf("replace unknown peer error = %v, want ErrPeerNotFound", err)
	}
	if _, err := r.Replace("", []string{"10.0.0.0/8"}); !errors.Is(err, impl.ErrInvalidPeer) {
		t.Fatalf("replace blank peer error = %v, want ErrInvalidPeer", err)
	}
	if stats := r.Stats(); stats.Replacements != 0 || stats.Blocks != 0 {
		t.Fatalf("stats after rejected replace = %+v, want no replacement", stats)
	}
}

func TestReplaceStoresCanonicalSortedBlocks(t *testing.T) {
	r := newReplacer(4)
	mustAddPeer(t, r, "peer-a")
	assignment := mustReplace(t, r, "peer-a", []string{" 192.168.1.9/24 ", "10.0.0.0/8"})
	if assignment.PeerID != "peer-a" || assignment.Revision != 1 {
		t.Fatalf("assignment = %+v, want peer-a revision 1", assignment)
	}
	want := []string{"10.0.0.0/8", "192.168.1.0/24"}
	if len(assignment.Blocks) != len(want) {
		t.Fatalf("assignment blocks = %v, want %v", assignment.Blocks, want)
	}
	for i := range want {
		if assignment.Blocks[i] != want[i] {
			t.Fatalf("assignment blocks = %v, want %v", assignment.Blocks, want)
		}
	}
	blocks, err := r.Blocks("peer-a")
	if err != nil {
		t.Fatalf("Blocks failed: %v", err)
	}
	for i := range want {
		if blocks[i] != want[i] {
			t.Fatalf("stored blocks = %v, want %v", blocks, want)
		}
	}
	if stats := r.Stats(); stats.Peers != 1 || stats.Blocks != 2 || stats.Replacements != 1 {
		t.Fatalf("stats = %+v, want one peer, two blocks and one replacement", stats)
	}
}

func TestReplaceValidatesBlocks(t *testing.T) {
	r := newReplacer(4)
	mustAddPeer(t, r, "peer-a")
	mustReplace(t, r, "peer-a", []string{"10.0.0.0/8"})
	if _, err := r.Replace("peer-a", []string{"10.0.0.0/33"}); !errors.Is(err, impl.ErrInvalidBlock) {
		t.Fatalf("bad block error = %v, want ErrInvalidBlock", err)
	}
	if _, err := r.Replace("peer-a", []string{"not-a-prefix"}); !errors.Is(err, impl.ErrInvalidBlock) {
		t.Fatalf("unparsable block error = %v, want ErrInvalidBlock", err)
	}
	blocks, err := r.Blocks("peer-a")
	if err != nil {
		t.Fatalf("Blocks failed: %v", err)
	}
	if len(blocks) != 1 || blocks[0] != "10.0.0.0/8" {
		t.Fatalf("blocks after failed replace = %v, want the previous 10.0.0.0/8", blocks)
	}
	if stats := r.Stats(); stats.Replacements != 1 {
		t.Fatalf("replacements after failed replace = %d, want 1", stats.Replacements)
	}
}

func TestReplaceRejectsOverlappingSet(t *testing.T) {
	r := newReplacer(4)
	mustAddPeer(t, r, "peer-a")
	mustReplace(t, r, "peer-a", []string{"10.0.0.0/8"})
	if _, err := r.Replace("peer-a", []string{"10.0.0.0/8", "10.1.0.0/16"}); !errors.Is(err, impl.ErrInvalidBlock) {
		t.Fatalf("nested blocks error = %v, want ErrInvalidBlock", err)
	}
	if _, err := r.Replace("peer-a", []string{"10.0.0.0/8", "10.0.0.0/8"}); !errors.Is(err, impl.ErrInvalidBlock) {
		t.Fatalf("duplicate blocks error = %v, want ErrInvalidBlock", err)
	}
	blocks, err := r.Blocks("peer-a")
	if err != nil {
		t.Fatalf("Blocks failed: %v", err)
	}
	if len(blocks) != 1 {
		t.Fatalf("blocks after overlapping replace = %v, want the previous single block", blocks)
	}
}

func TestReplaceClearsWithEmptySet(t *testing.T) {
	r := newReplacer(4)
	mustAddPeer(t, r, "peer-a")
	mustReplace(t, r, "peer-a", []string{"10.0.0.0/8", "192.168.1.0/24"})
	assignment := mustReplace(t, r, "peer-a", []string{})
	if len(assignment.Blocks) != 0 || assignment.Revision != 2 {
		t.Fatalf("clear assignment = %+v, want empty blocks at revision 2", assignment)
	}
	blocks, err := r.Blocks("peer-a")
	if err != nil {
		t.Fatalf("Blocks failed: %v", err)
	}
	if len(blocks) != 0 {
		t.Fatalf("blocks after clear = %v, want none", blocks)
	}
	if stats := r.Stats(); stats.Blocks != 0 || stats.Replacements != 2 {
		t.Fatalf("stats after clear = %+v, want zero blocks and two replacements", stats)
	}
}

func TestReplaceEnforcesBlockBudget(t *testing.T) {
	r := newReplacer(2)
	mustAddPeer(t, r, "peer-a")
	if _, err := r.Replace("peer-a", []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"}); !errors.Is(err, impl.ErrBlockBudget) {
		t.Fatalf("over-budget replace error = %v, want ErrBlockBudget", err)
	}
	if stats := r.Stats(); stats.Blocks != 0 {
		t.Fatalf("blocks after over-budget replace = %d, want 0", stats.Blocks)
	}
	mustReplace(t, r, "peer-a", []string{"10.0.0.0/8", "192.168.0.0/16"})
	if stats := r.Stats(); stats.Blocks != 2 {
		t.Fatalf("blocks at the budget = %d, want 2", stats.Blocks)
	}
}

func TestOwnerFindsCoveringBlock(t *testing.T) {
	r := newReplacer(4)
	mustAddPeer(t, r, "peer-a")
	mustReplace(t, r, "peer-a", []string{"10.0.0.0/8", "192.168.1.0/24"})
	if owner, ok := r.Owner("10.1.2.3"); !ok || owner != "peer-a" {
		t.Fatalf("Owner(10.1.2.3) = %q/%v, want peer-a", owner, ok)
	}
	if owner, ok := r.Owner("192.168.1.77"); !ok || owner != "peer-a" {
		t.Fatalf("Owner(192.168.1.77) = %q/%v, want peer-a", owner, ok)
	}
	if owner, ok := r.Owner("10.0.0.0/16"); !ok || owner != "peer-a" {
		t.Fatalf("Owner(10.0.0.0/16) = %q/%v, want peer-a", owner, ok)
	}
	if owner, ok := r.Owner("8.8.8.8"); ok {
		t.Fatalf("Owner(8.8.8.8) = %q/%v, want no owner", owner, ok)
	}
	if owner, ok := r.Owner("not-an-address"); ok {
		t.Fatalf("Owner(not-an-address) = %q/%v, want no owner", owner, ok)
	}
}

func TestBlocksRequiresKnownPeerAndReturnsCopy(t *testing.T) {
	r := newReplacer(4)
	if _, err := r.Blocks("peer-ghost"); !errors.Is(err, impl.ErrPeerNotFound) {
		t.Fatalf("blocks of unknown peer error = %v, want ErrPeerNotFound", err)
	}
	mustAddPeer(t, r, "peer-a")
	mustReplace(t, r, "peer-a", []string{"192.168.1.0/24", "10.0.0.0/8"})
	blocks, err := r.Blocks("peer-a")
	if err != nil {
		t.Fatalf("Blocks failed: %v", err)
	}
	if len(blocks) != 2 || blocks[0] != "10.0.0.0/8" || blocks[1] != "192.168.1.0/24" {
		t.Fatalf("blocks = %v, want sorted 10.0.0.0/8 then 192.168.1.0/24", blocks)
	}
	blocks[0] = "203.0.113.0/24"
	again, err := r.Blocks("peer-a")
	if err != nil {
		t.Fatalf("second Blocks failed: %v", err)
	}
	if again[0] != "10.0.0.0/8" {
		t.Fatalf("stored blocks changed through returned slice: %v", again)
	}
}

func TestRemovePeerFreesBlocks(t *testing.T) {
	r := newReplacer(4)
	mustAddPeer(t, r, "peer-a")
	mustAddPeer(t, r, "peer-b")
	mustReplace(t, r, "peer-a", []string{"10.0.0.0/8"})
	mustReplace(t, r, "peer-b", []string{"192.168.1.0/24"})
	if err := r.RemovePeer("peer-a"); err != nil {
		t.Fatalf("RemovePeer failed: %v", err)
	}
	if _, err := r.Blocks("peer-a"); !errors.Is(err, impl.ErrPeerNotFound) {
		t.Fatalf("blocks after remove error = %v, want ErrPeerNotFound", err)
	}
	if owner, ok := r.Owner("10.1.2.3"); ok {
		t.Fatalf("owner after remove = %q/%v, want no owner", owner, ok)
	}
	if stats := r.Stats(); stats.Peers != 1 || stats.Blocks != 1 {
		t.Fatalf("stats after remove = %+v, want one peer and one block", stats)
	}
	mustAddPeer(t, r, "peer-a")
	mustReplace(t, r, "peer-a", []string{"10.0.0.0/8"})
	if owner, ok := r.Owner("10.1.2.3"); !ok || owner != "peer-a" {
		t.Fatalf("owner after re-add = %q/%v, want peer-a", owner, ok)
	}
}

func TestStatsCountsPeersBlocksAndReplacements(t *testing.T) {
	r := newReplacer(4)
	mustAddPeer(t, r, "peer-a")
	mustAddPeer(t, r, "peer-b")
	mustReplace(t, r, "peer-a", []string{"10.0.0.0/8", "172.16.0.0/12"})
	mustReplace(t, r, "peer-b", []string{"192.168.1.0/24"})
	mustReplace(t, r, "peer-a", []string{})
	stats := r.Stats()
	if stats.Peers != 2 || stats.Blocks != 1 || stats.Replacements != 3 {
		t.Fatalf("stats = %+v, want two peers, one block and three replacements", stats)
	}
	if err := r.RemovePeer("peer-b"); err != nil {
		t.Fatalf("RemovePeer failed: %v", err)
	}
	if stats := r.Stats(); stats.Peers != 1 || stats.Blocks != 0 || stats.Replacements != 3 {
		t.Fatalf("stats after remove = %+v, want one peer, no blocks and three replacements", stats)
	}
}

func TestConcurrentReplaceIsAtomic(t *testing.T) {
	r := newReplacer(4)
	mustAddPeer(t, r, "peer-a")
	setOne := []string{"10.0.0.0/24"}
	setTwo := []string{"10.0.0.0/24", "10.0.1.0/24"}

	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	sizes := make(chan int, workers)
	for i := 0; i < workers; i++ {
		blocks := setOne
		if i%2 == 1 {
			blocks = setTwo
		}
		wg.Add(1)
		go func(blocks []string) {
			defer wg.Done()
			assignment, err := r.Replace("peer-a", blocks)
			if err != nil {
				errs <- err
				return
			}
			sizes <- len(assignment.Blocks)
		}(blocks)
	}
	wg.Wait()
	close(errs)
	close(sizes)
	for err := range errs {
		t.Fatalf("concurrent replace error = %v, want nil", err)
	}
	if count := len(sizes); count != workers {
		t.Fatalf("successful replacements = %d, want %d", count, workers)
	}
	final, err := r.Blocks("peer-a")
	if err != nil {
		t.Fatalf("Blocks failed: %v", err)
	}
	if len(final) != 1 && len(final) != 2 {
		t.Fatalf("final blocks = %v, want one complete replacement set", final)
	}
	if len(final) == 2 && (final[0] != "10.0.0.0/24" || final[1] != "10.0.1.0/24") {
		t.Fatalf("final blocks = %v, want the two-block set", final)
	}
	if stats := r.Stats(); stats.Replacements != workers || stats.Blocks != len(final) {
		t.Fatalf("stats after concurrent replace = %+v, want %d replacements and %d blocks", stats, workers, len(final))
	}
}

func TestSnapshotRestorePreservesAssignments(t *testing.T) {
	r := newReplacer(4)
	mustAddPeer(t, r, "peer-a")
	mustAddPeer(t, r, "peer-b")
	mustReplace(t, r, "peer-a", []string{"10.0.0.0/8"})
	mustReplace(t, r, "peer-a", []string{"10.0.0.0/8", "172.16.0.0/12"})
	mustReplace(t, r, "peer-b", []string{"192.168.1.0/24"})
	data, err := r.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newReplacer(1)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != r.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), r.Config())
	}
	if restored.Stats() != r.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), r.Stats())
	}
	for _, peerID := range []string{"peer-a", "peer-b"} {
		want, err := r.Blocks(peerID)
		if err != nil {
			t.Fatalf("Blocks(%q) failed: %v", peerID, err)
		}
		got, err := restored.Blocks(peerID)
		if err != nil {
			t.Fatalf("restored Blocks(%q) failed: %v", peerID, err)
		}
		if len(got) != len(want) {
			t.Fatalf("restored blocks of %q = %v, want %v", peerID, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("restored blocks of %q = %v, want %v", peerID, got, want)
			}
		}
	}
	assignment := mustReplace(t, restored, "peer-a", []string{"10.0.0.0/8"})
	if assignment.Revision != 3 {
		t.Fatalf("revision after restore = %d, want 3", assignment.Revision)
	}
	if owner, ok := restored.Owner("192.168.1.9"); !ok || owner != "peer-b" {
		t.Fatalf("restored owner = %q/%v, want peer-b", owner, ok)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	r := newReplacer(4)
	mustAddPeer(t, r, "peer-a")
	mustReplace(t, r, "peer-a", []string{"10.0.0.0/8"})
	before := r.Stats()
	for _, payload := range [][]byte{nil, []byte("not-a-snapshot"), []byte("{}")} {
		if err := r.Restore(payload); !errors.Is(err, impl.ErrBadSnapshot) {
			t.Fatalf("Restore(%q) error = %v, want ErrBadSnapshot", string(payload), err)
		}
	}
	if after := r.Stats(); after != before {
		t.Fatalf("stats after failed restore = %+v, want %+v", after, before)
	}
	blocks, err := r.Blocks("peer-a")
	if err != nil {
		t.Fatalf("Blocks after failed restore failed: %v", err)
	}
	if len(blocks) != 1 || blocks[0] != "10.0.0.0/8" {
		t.Fatalf("blocks after failed restore = %v, want 10.0.0.0/8", blocks)
	}
}

func TestValidateChecksParseAndOverlap(t *testing.T) {
	r := newReplacer(4)
	if err := r.Validate(nil); err != nil {
		t.Fatalf("Validate(nil) = %v, want nil", err)
	}
	if err := r.Validate([]string{"10.0.0.0/8", "192.168.1.0/24"}); err != nil {
		t.Fatalf("Validate(valid) = %v, want nil", err)
	}
	if err := r.Validate([]string{"10.0.0.0/33"}); !errors.Is(err, impl.ErrInvalidBlock) {
		t.Fatalf("Validate(bad prefix) = %v, want ErrInvalidBlock", err)
	}
	if err := r.Validate([]string{"10.0.0.0/8", "10.1.0.0/16"}); !errors.Is(err, impl.ErrInvalidBlock) {
		t.Fatalf("Validate(nested) = %v, want ErrInvalidBlock", err)
	}
	if err := r.Validate([]string{"10.0.0.0/8", "10.0.0.0/8"}); !errors.Is(err, impl.ErrInvalidBlock) {
		t.Fatalf("Validate(duplicate) = %v, want ErrInvalidBlock", err)
	}
	if stats := r.Stats(); stats.Peers != 0 || stats.Blocks != 0 {
		t.Fatalf("stats after Validate = %+v, want untouched replacer", stats)
	}
}
