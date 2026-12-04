package task

import (
	"errors"
	"testing"

	impl "gsb/batch60-go-game-render-03"
)

func newPageTable(maxSlots int) *impl.VirtualTexturePageTable {
	return impl.NewVirtualTexturePageTable(impl.PageTableConfig{MaxSlots: maxSlots})
}

func mustPageKey(t *testing.T, table *impl.VirtualTexturePageTable, textureID string, mip, x, y int) string {
	t.Helper()
	key, err := table.PageKey(textureID, mip, x, y)
	if err != nil {
		t.Fatalf("PageKey(%q, %d, %d, %d) failed: %v", textureID, mip, x, y, err)
	}
	return key
}

func mustRequestPage(t *testing.T, table *impl.VirtualTexturePageTable, textureID string, mip, x, y int) impl.PageEntry {
	t.Helper()
	entry, err := table.RequestPage(textureID, mip, x, y)
	if err != nil {
		t.Fatalf("RequestPage(%q, %d, %d, %d) failed: %v", textureID, mip, x, y, err)
	}
	return entry
}

func TestPageKeyValidatesCoordinates(t *testing.T) {
	table := newPageTable(4)
	if _, err := table.PageKey(" ", 0, 0, 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank texture error = %v, want ErrInvalidRequest", err)
	}
	if _, err := table.PageKey("tex", -1, 0, 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative mip error = %v, want ErrInvalidRequest", err)
	}
	if _, err := table.PageKey("tex", 0, -1, 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative x error = %v, want ErrInvalidRequest", err)
	}
	if _, err := table.PageKey("tex", 0, 0, -1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative y error = %v, want ErrInvalidRequest", err)
	}
}

func TestPageKeyIsDeterministic(t *testing.T) {
	table := newPageTable(4)
	first := mustPageKey(t, table, "tex", 1, 3, 5)
	second := mustPageKey(t, table, "tex", 1, 3, 5)
	if first == "" || first != second {
		t.Fatalf("page keys = %q/%q, want one non-empty stable key", first, second)
	}
}

func TestRequestPageMakesPageResident(t *testing.T) {
	table := newPageTable(3)
	if err := table.SetFrame(2); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	entry := mustRequestPage(t, table, "albedo", 0, 0, 0)
	if entry.Status != impl.PageResident || entry.Slot != 0 {
		t.Fatalf("page = %+v, want resident in slot 0", entry)
	}
	if entry.Key == "" || entry.TextureID != "albedo" || entry.Mip != 0 {
		t.Fatalf("page identity = %+v, want albedo mip 0 with a key", entry)
	}
	if entry.ResidentFrame != 2 || entry.LastUsedFrame != 2 {
		t.Fatalf("page frames = %+v, want both at frame 2", entry)
	}
	stats := table.Stats()
	if stats.Textures != 1 || stats.Pages != 1 || stats.Resident != 1 || stats.SlotsUsed != 1 || stats.Budget != 3 {
		t.Fatalf("stats = %+v, want one texture and one resident page in budget 3", stats)
	}
}

func TestRequestPageIsIdempotent(t *testing.T) {
	table := newPageTable(4)
	if err := table.SetFrame(2); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	first := mustRequestPage(t, table, "albedo", 0, 1, 1)
	if err := table.SetFrame(5); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	again := mustRequestPage(t, table, "albedo", 0, 1, 1)
	if again.Slot != first.Slot || again.ResidentFrame != 2 || again.LastUsedFrame != 5 {
		t.Fatalf("repeated page = %+v, want the same slot with resident frame 2 and last use 5", again)
	}
	stats := table.Stats()
	if stats.Pages != 1 || stats.Resident != 1 || stats.SlotsUsed != 1 {
		t.Fatalf("stats after repeated request = %+v, want one resident page", stats)
	}
}

func TestSlotAllocationReusesLowestFreeSlot(t *testing.T) {
	table := newPageTable(4)
	first := mustRequestPage(t, table, "tex", 0, 0, 0)
	second := mustRequestPage(t, table, "tex", 0, 1, 0)
	if first.Slot != 0 || second.Slot != 1 {
		t.Fatalf("slots = %d/%d, want 0/1", first.Slot, second.Slot)
	}
	freed, err := table.InvalidateTexture("tex")
	if err != nil || freed != 2 {
		t.Fatalf("InvalidateTexture = %d/%v, want 2", freed, err)
	}
	if stats := table.Stats(); stats.SlotsUsed != 0 || stats.Resident != 0 {
		t.Fatalf("stats after invalidate = %+v, want no resident pages", stats)
	}
	third := mustRequestPage(t, table, "tex", 0, 2, 0)
	if third.Slot != 0 {
		t.Fatalf("reused slot = %d, want 0", third.Slot)
	}
}

func TestMaxSlotsEvictsOldestPage(t *testing.T) {
	table := newPageTable(2)
	if err := table.SetFrame(1); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	first := mustRequestPage(t, table, "tex", 0, 0, 0)
	if err := table.SetFrame(2); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	second := mustRequestPage(t, table, "tex", 0, 1, 0)
	if err := table.SetFrame(3); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	third := mustRequestPage(t, table, "tex", 0, 2, 0)
	if third.Slot != first.Slot {
		t.Fatalf("new page slot = %d, want the slot freed from page %q", third.Slot, first.Key)
	}
	if _, ok := table.Resolve("tex", 0, 0, 0); ok {
		t.Fatalf("oldest page %q still resolves after eviction", first.Key)
	}
	if _, ok := table.Resolve("tex", 0, 1, 0); !ok {
		t.Fatalf("page %q was evicted but should stay resident", second.Key)
	}
	stats := table.Stats()
	if stats.Resident != 2 || stats.Evicted != 1 || stats.SlotsUsed != 2 {
		t.Fatalf("stats after eviction = %+v, want two resident and one evicted", stats)
	}
}

func TestRequestPageTieBreaksByPageKey(t *testing.T) {
	table := newPageTable(2)
	if err := table.SetFrame(1); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	keyB := mustPageKey(t, table, "tex-b", 0, 0, 0)
	mustRequestPage(t, table, "tex-b", 0, 0, 0)
	keyA := mustPageKey(t, table, "tex-a", 0, 0, 0)
	mustRequestPage(t, table, "tex-a", 0, 0, 0)
	smallerTexture := "tex-a"
	largerTexture := "tex-b"
	if keyB < keyA {
		smallerTexture = "tex-b"
		largerTexture = "tex-a"
	}
	third := mustRequestPage(t, table, "tex-c", 0, 0, 0)
	if third.Slot < 0 || third.Slot >= 2 {
		t.Fatalf("new page slot = %d, want a slot inside the budget", third.Slot)
	}
	if _, ok := table.Resolve(smallerTexture, 0, 0, 0); ok {
		t.Fatalf("page %q with the smaller key was not evicted", smallerTexture)
	}
	if _, ok := table.Resolve(largerTexture, 0, 0, 0); !ok {
		t.Fatalf("page %q with the larger key was evicted", largerTexture)
	}
	if _, ok := table.Resolve("tex-c", 0, 0, 0); !ok {
		t.Fatal("new page is not resident")
	}
	if evicted, err := table.Evict(); err != nil || len(evicted) != 0 {
		t.Fatalf("Evict after tie-break = %+v/%v, want no further evictions", evicted, err)
	}
}

func TestEvictWithinBudgetIsNoOp(t *testing.T) {
	table := newPageTable(3)
	mustRequestPage(t, table, "tex", 0, 0, 0)
	mustRequestPage(t, table, "tex", 0, 1, 0)
	evicted, err := table.Evict()
	if err != nil {
		t.Fatalf("Evict failed: %v", err)
	}
	if len(evicted) != 0 {
		t.Fatalf("evicted = %+v, want none", evicted)
	}
	if stats := table.Stats(); stats.Resident != 2 || stats.Evicted != 0 {
		t.Fatalf("stats after no-op eviction = %+v, want two resident and none evicted", stats)
	}
}

func TestPinRequiresResidentPage(t *testing.T) {
	table := newPageTable(4)
	if _, err := table.PinPage("ghost", 0, 0, 0); !errors.Is(err, impl.ErrPageNotResident) {
		t.Fatalf("pin unknown page error = %v, want ErrPageNotResident", err)
	}
	if err := table.UnpinPage("ghost", 0, 0, 0); !errors.Is(err, impl.ErrPageNotResident) {
		t.Fatalf("unpin unknown page error = %v, want ErrPageNotResident", err)
	}
	mustRequestPage(t, table, "tex", 0, 0, 0)
	entry, err := table.PinPage("tex", 0, 0, 0)
	if err != nil || entry.Pins != 1 {
		t.Fatalf("pin resident page = %+v/%v, want one pin", entry, err)
	}
}

func TestPinAndUnpinCounts(t *testing.T) {
	table := newPageTable(4)
	if err := table.SetFrame(2); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	mustRequestPage(t, table, "tex", 0, 0, 0)
	if _, err := table.PinPage("tex", 0, 0, 0); err != nil {
		t.Fatalf("first pin failed: %v", err)
	}
	second, err := table.PinPage("tex", 0, 0, 0)
	if err != nil || second.Pins != 2 {
		t.Fatalf("second pin = %+v/%v, want two pins", second, err)
	}
	if err := table.UnpinPage("tex", 0, 0, 0); err != nil {
		t.Fatalf("first unpin failed: %v", err)
	}
	if err := table.UnpinPage("tex", 0, 0, 0); err != nil {
		t.Fatalf("second unpin failed: %v", err)
	}
	if err := table.UnpinPage("tex", 0, 0, 0); !errors.Is(err, impl.ErrNotPinned) {
		t.Fatalf("third unpin error = %v, want ErrNotPinned", err)
	}
	if stats := table.Stats(); stats.Pinned != 0 {
		t.Fatalf("pinned total = %d, want 0", stats.Pinned)
	}
}

func TestInvalidateTextureFreesPages(t *testing.T) {
	table := newPageTable(4)
	mustRequestPage(t, table, "tex", 0, 0, 0)
	mustRequestPage(t, table, "tex", 0, 1, 0)
	mustRequestPage(t, table, "other", 0, 0, 0)
	freed, err := table.InvalidateTexture("tex")
	if err != nil || freed != 2 {
		t.Fatalf("InvalidateTexture = %d/%v, want 2", freed, err)
	}
	if _, ok := table.Resolve("tex", 0, 0, 0); ok {
		t.Fatal("invalidated page still resolves")
	}
	if _, ok := table.Resolve("other", 0, 0, 0); !ok {
		t.Fatal("page of another texture was invalidated")
	}
	stats := table.Stats()
	if stats.Textures != 2 || stats.Pages != 3 || stats.Resident != 1 || stats.SlotsUsed != 1 {
		t.Fatalf("stats after invalidate = %+v, want one resident page from two textures", stats)
	}
	if _, err := table.InvalidateTexture("ghost"); !errors.Is(err, impl.ErrTextureUnknown) {
		t.Fatalf("unknown texture error = %v, want ErrTextureUnknown", err)
	}
}

func TestResolveMissingPage(t *testing.T) {
	table := newPageTable(4)
	if entry, ok := table.Resolve("ghost", 0, 0, 0); ok || entry.Key != "" {
		t.Fatalf("Resolve unknown = %+v/%v, want zero entry and false", entry, ok)
	}
	entry := mustRequestPage(t, table, "tex", 1, 2, 3)
	resolved, ok := table.Resolve("tex", 1, 2, 3)
	if !ok || resolved.Key != entry.Key || resolved.Slot != entry.Slot {
		t.Fatalf("Resolve = %+v/%v, want %+v", resolved, ok, entry)
	}
}

func TestSetFrameRejectsBackwardFrames(t *testing.T) {
	table := newPageTable(4)
	if err := table.SetFrame(5); err != nil {
		t.Fatalf("SetFrame 5 failed: %v", err)
	}
	if err := table.SetFrame(4); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("backward frame error = %v, want ErrFrameOrder", err)
	}
	if err := table.SetFrame(5); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("same frame error = %v, want ErrFrameOrder", err)
	}
	if err := table.SetFrame(6); err != nil {
		t.Fatalf("forward frame failed: %v", err)
	}
}

func TestSnapshotRestorePreservesPageTable(t *testing.T) {
	table := newPageTable(2)
	if err := table.SetFrame(1); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	first := mustRequestPage(t, table, "tex", 0, 0, 0)
	if err := table.SetFrame(2); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	second := mustRequestPage(t, table, "tex", 0, 1, 0)
	data, err := table.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newPageTable(2)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	firstRestored, ok := restored.Resolve("tex", 0, 0, 0)
	if !ok || firstRestored.Slot != first.Slot {
		t.Fatalf("restored first page = %+v/%v, want slot %d", firstRestored, ok, first.Slot)
	}
	secondRestored, ok := restored.Resolve("tex", 0, 1, 0)
	if !ok || secondRestored.Slot != second.Slot {
		t.Fatalf("restored second page = %+v/%v, want slot %d", secondRestored, ok, second.Slot)
	}
	if err := restored.SetFrame(3); err != nil {
		t.Fatalf("SetFrame 3 failed: %v", err)
	}
	third := mustRequestPage(t, restored, "tex", 0, 2, 0)
	if third.Slot != first.Slot {
		t.Fatalf("slot after restore = %d, want %d", third.Slot, first.Slot)
	}
	if _, ok := restored.Resolve("tex", 0, 0, 0); ok {
		t.Fatal("oldest page survived the post-restore eviction")
	}
	stats := restored.Stats()
	if stats.Resident != 2 || stats.Evicted != 1 || stats.SlotsUsed != 2 {
		t.Fatalf("restored stats = %+v, want two resident and one evicted", stats)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	table := newPageTable(4)
	mustRequestPage(t, table, "tex", 0, 0, 0)
	if err := table.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := table.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if _, ok := table.Resolve("tex", 0, 0, 0); !ok {
		t.Fatal("page lost after rejected restore")
	}
	stats := table.Stats()
	if stats.Pages != 1 || stats.Resident != 1 || stats.Evicted != 0 {
		t.Fatalf("stats after bad restore = %+v, want one resident page", stats)
	}
}
