package task

import (
	"errors"
	"math"
	"sync"
	"testing"

	impl "gsb/batch60-go-safety-sys-12"
)

func newUidGuard(maxNamespaces, maxRanges int) *impl.UidMapGuard {
	return impl.NewUidMapGuard(impl.UidMapConfig{
		MaxNamespaces: maxNamespaces,
		MaxRanges:     maxRanges,
		HostStart:     1000,
		HostCount:     10000,
	})
}

func mustNamespace(t *testing.T, g *impl.UidMapGuard, id, parent string) {
	t.Helper()
	if err := g.CreateNamespace(id, parent); err != nil {
		t.Fatalf("CreateNamespace(%q, %q) failed: %v", id, parent, err)
	}
}

func mustMap(t *testing.T, g *impl.UidMapGuard, nsID string, insideStart, outsideStart, count uint32) impl.UidRange {
	t.Helper()
	r, err := g.MapRange(nsID, insideStart, outsideStart, count)
	if err != nil {
		t.Fatalf("MapRange(%q, %d, %d, %d) failed: %v", nsID, insideStart, outsideStart, count, err)
	}
	return r
}

func TestCreateNamespaceValidatesParentAndDuplicates(t *testing.T) {
	g := newUidGuard(8, 8)
	if err := g.CreateNamespace("", "root"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank namespace error = %v, want ErrInvalidRequest", err)
	}
	if err := g.CreateNamespace("bad/id", "root"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("slash namespace error = %v, want ErrInvalidRequest", err)
	}
	if err := g.CreateNamespace("child", "missing"); !errors.Is(err, impl.ErrNamespaceNotFound) {
		t.Fatalf("missing parent error = %v, want ErrNamespaceNotFound", err)
	}
	if err := g.CreateNamespace("root", ""); !errors.Is(err, impl.ErrNamespaceExists) {
		t.Fatalf("recreate root error = %v, want ErrNamespaceExists", err)
	}
	mustNamespace(t, g, "alpha", "root")
	if err := g.CreateNamespace("alpha", "root"); !errors.Is(err, impl.ErrNamespaceExists) {
		t.Fatalf("duplicate namespace error = %v, want ErrNamespaceExists", err)
	}
	info, ok := g.Namespace("alpha")
	if !ok || info.Parent != "root" || info.Ranges != 0 || info.Mapped != 0 {
		t.Fatalf("namespace info = %+v/%v, want empty child of root", info, ok)
	}
}

func TestCreateNamespaceEnforcesBudget(t *testing.T) {
	g := newUidGuard(2, 8)
	mustNamespace(t, g, "alpha", "root")
	if err := g.CreateNamespace("beta", "root"); !errors.Is(err, impl.ErrNamespaceBudget) {
		t.Fatalf("namespace over budget error = %v, want ErrNamespaceBudget", err)
	}
	if stats := g.Stats(); stats.Namespaces != 2 {
		t.Fatalf("stats = %+v, want root and alpha", stats)
	}
}

func TestMapRangeRejectsZeroCountAndOverflow(t *testing.T) {
	g := newUidGuard(8, 8)
	if _, err := g.MapRange("root", 0, 1000, 0); !errors.Is(err, impl.ErrInvalidRange) {
		t.Fatalf("zero count error = %v, want ErrInvalidRange", err)
	}
	if _, err := g.MapRange("root", math.MaxUint32, 1000, 2); !errors.Is(err, impl.ErrInvalidRange) {
		t.Fatalf("inside overflow error = %v, want ErrInvalidRange", err)
	}
	if _, err := g.MapRange("root", 0, math.MaxUint32, 2); !errors.Is(err, impl.ErrInvalidRange) {
		t.Fatalf("outside overflow error = %v, want ErrInvalidRange", err)
	}
	if stats := g.Stats(); stats.Ranges != 0 || stats.Rejected != 3 {
		t.Fatalf("stats = %+v, want no ranges and three rejections", stats)
	}
}

func TestMapRangeAddsTranslation(t *testing.T) {
	g := newUidGuard(8, 8)
	r := mustMap(t, g, "root", 0, 1000, 10)
	if r.InsideStart != 0 || r.OutsideStart != 1000 || r.Count != 10 {
		t.Fatalf("range = %+v, want the requested interval", r)
	}
	tr, ok := g.LookupInside("root", 5)
	if !ok || tr.Inside != 5 || tr.Outside != 1005 || tr.Namespace != "root" {
		t.Fatalf("LookupInside = %+v/%v, want inside 5 to outside 1005", tr, ok)
	}
	tr, ok = g.LookupOutside("root", 1005)
	if !ok || tr.Inside != 5 || tr.Outside != 1005 {
		t.Fatalf("LookupOutside = %+v/%v, want outside 1005 to inside 5", tr, ok)
	}
	info, ok := g.Namespace("root")
	if !ok || info.Ranges != 1 || info.Mapped != 10 {
		t.Fatalf("namespace info = %+v/%v, want one range and ten mapped ids", info, ok)
	}
	if stats := g.Stats(); stats.Namespaces != 1 || stats.Ranges != 1 || stats.Mapped != 10 {
		t.Fatalf("stats = %+v, want one namespace and one range", stats)
	}
}

func TestMapRangeEnforcesBudget(t *testing.T) {
	g := newUidGuard(8, 1)
	mustMap(t, g, "root", 0, 1000, 10)
	if _, err := g.MapRange("root", 20, 2000, 5); !errors.Is(err, impl.ErrRangeBudget) {
		t.Fatalf("second range error = %v, want ErrRangeBudget", err)
	}
	if stats := g.Stats(); stats.Ranges != 1 || stats.Rejected != 1 {
		t.Fatalf("stats = %+v, want one range and one rejection", stats)
	}
}

func TestLookupInsideAndOutside(t *testing.T) {
	g := newUidGuard(8, 8)
	mustMap(t, g, "root", 0, 1000, 10)
	mustMap(t, g, "root", 100, 2000, 5)
	insideCases := []struct {
		inside  uint32
		want    uint32
		present bool
	}{
		{0, 1000, true},
		{9, 1009, true},
		{10, 0, false},
		{100, 2000, true},
		{104, 2004, true},
		{105, 0, false},
	}
	for _, c := range insideCases {
		tr, ok := g.LookupInside("root", c.inside)
		if ok != c.present || (ok && tr.Outside != c.want) {
			t.Fatalf("LookupInside(%d) = %+v/%v, want %d/%v", c.inside, tr, ok, c.want, c.present)
		}
	}
	outsideCases := []struct {
		outside uint32
		want    uint32
		present bool
	}{
		{999, 0, false},
		{1000, 0, true},
		{2004, 104, true},
		{2005, 0, false},
	}
	for _, c := range outsideCases {
		tr, ok := g.LookupOutside("root", c.outside)
		if ok != c.present || (ok && tr.Inside != c.want) {
			t.Fatalf("LookupOutside(%d) = %+v/%v, want %d/%v", c.outside, tr, ok, c.want, c.present)
		}
	}
	mustNamespace(t, g, "child", "root")
	if _, ok := g.LookupInside("child", 0); ok {
		t.Fatal("child namespace reported a mapping it does not have")
	}
}

func TestLookupUnknownNamespace(t *testing.T) {
	g := newUidGuard(8, 8)
	mustNamespace(t, g, "alpha", "root")
	if _, ok := g.LookupInside("ghost", 1); ok {
		t.Fatal("LookupInside reported an unknown namespace")
	}
	if _, ok := g.LookupOutside("ghost", 1); ok {
		t.Fatal("LookupOutside reported an unknown namespace")
	}
	if _, ok := g.Ranges("ghost"); ok {
		t.Fatal("Ranges reported an unknown namespace")
	}
	if _, ok := g.Namespace("ghost"); ok {
		t.Fatal("Namespace reported an unknown namespace")
	}
}

func TestUnmapRangeRemovesExactRange(t *testing.T) {
	g := newUidGuard(8, 8)
	mustMap(t, g, "root", 0, 1000, 10)
	mustMap(t, g, "root", 100, 2000, 5)
	if err := g.UnmapRange("root", 0, 9); !errors.Is(err, impl.ErrRangeNotFound) {
		t.Fatalf("mismatched count error = %v, want ErrRangeNotFound", err)
	}
	if err := g.UnmapRange("root", 0, 10); err != nil {
		t.Fatalf("UnmapRange failed: %v", err)
	}
	ranges, ok := g.Ranges("root")
	if !ok || len(ranges) != 1 || ranges[0].InsideStart != 100 {
		t.Fatalf("ranges after unmap = %+v/%v, want the second range only", ranges, ok)
	}
	if _, ok := g.LookupInside("root", 0); ok {
		t.Fatal("removed range still resolves")
	}
	if err := g.UnmapRange("root", 0, 10); !errors.Is(err, impl.ErrRangeNotFound) {
		t.Fatalf("second unmap error = %v, want ErrRangeNotFound", err)
	}
}

func TestUnmapRangeRejectsUnknown(t *testing.T) {
	g := newUidGuard(8, 8)
	if err := g.UnmapRange("ghost", 0, 10); !errors.Is(err, impl.ErrNamespaceNotFound) {
		t.Fatalf("unknown namespace error = %v, want ErrNamespaceNotFound", err)
	}
	if err := g.UnmapRange("root", 0, 10); !errors.Is(err, impl.ErrRangeNotFound) {
		t.Fatalf("unknown range error = %v, want ErrRangeNotFound", err)
	}
}

func TestUnmapRangeRejectsRangeInUse(t *testing.T) {
	g := newUidGuard(8, 8)
	mustMap(t, g, "root", 100, 1000, 10)
	mustNamespace(t, g, "child", "root")
	mustMap(t, g, "child", 0, 100, 10)
	if err := g.UnmapRange("root", 100, 10); !errors.Is(err, impl.ErrRangeInUse) {
		t.Fatalf("in-use range error = %v, want ErrRangeInUse", err)
	}
	if ranges, ok := g.Ranges("root"); !ok || len(ranges) != 1 {
		t.Fatalf("root ranges = %+v/%v, want the range kept", ranges, ok)
	}
	if err := g.UnmapRange("child", 0, 10); err != nil {
		t.Fatalf("child unmap failed: %v", err)
	}
	if err := g.RemoveNamespace("child"); err != nil {
		t.Fatalf("RemoveNamespace failed: %v", err)
	}
	if err := g.UnmapRange("root", 100, 10); err != nil {
		t.Fatalf("root unmap after child removal failed: %v", err)
	}
}

func TestRangesSortedAndCopy(t *testing.T) {
	g := newUidGuard(8, 8)
	mustMap(t, g, "root", 300, 1300, 10)
	mustMap(t, g, "root", 100, 1100, 10)
	mustMap(t, g, "root", 200, 1200, 10)
	ranges, ok := g.Ranges("root")
	if !ok || len(ranges) != 3 {
		t.Fatalf("ranges = %+v/%v, want three ranges", ranges, ok)
	}
	for i, want := range []uint32{100, 200, 300} {
		if ranges[i].InsideStart != want {
			t.Fatalf("range %d inside start = %d, want %d", i, ranges[i].InsideStart, want)
		}
	}
	ranges[0].InsideStart = 999
	ranges[0].Count = 999
	again, ok := g.Ranges("root")
	if !ok || again[0].InsideStart != 100 || again[0].Count != 10 {
		t.Fatalf("ranges after mutating the copy = %+v/%v, want the original values", again, ok)
	}
}

func TestConcurrentMapDisjointRanges(t *testing.T) {
	g := newUidGuard(8, 64)
	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			inside := uint32(i * 100)
			outside := uint32(1000 + i*100)
			_, err := g.MapRange("root", inside, outside, 10)
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent map error = %v, want nil", err)
		}
	}
	if stats := g.Stats(); stats.Ranges != workers || stats.Mapped != uint64(workers*10) {
		t.Fatalf("stats after concurrent maps = %+v, want %d ranges", stats, workers)
	}
}

func TestSnapshotRestorePreservesMappings(t *testing.T) {
	g := newUidGuard(8, 8)
	mustMap(t, g, "root", 0, 1000, 10)
	mustNamespace(t, g, "child", "root")
	mustMap(t, g, "child", 0, 0, 5)
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newUidGuard(8, 8)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Stats() != g.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), g.Stats())
	}
	tr, ok := restored.LookupInside("root", 5)
	if !ok || tr.Outside != 1005 {
		t.Fatalf("restored root lookup = %+v/%v, want outside 1005", tr, ok)
	}
	tr, ok = restored.LookupInside("child", 3)
	if !ok || tr.Outside != 3 || tr.Namespace != "child" {
		t.Fatalf("restored child lookup = %+v/%v, want outside 3", tr, ok)
	}
	info, ok := restored.Namespace("child")
	if !ok || info.Parent != "root" || info.Ranges != 1 || info.Mapped != 5 {
		t.Fatalf("restored child info = %+v/%v, want one mapped range", info, ok)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	g := newUidGuard(8, 8)
	mustMap(t, g, "root", 0, 1000, 10)
	before := g.Stats()
	if err := g.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if after := g.Stats(); after != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", after, before)
	}
	tr, ok := g.LookupInside("root", 5)
	if !ok || tr.Outside != 1005 {
		t.Fatalf("lookup after bad restore = %+v/%v, want outside 1005", tr, ok)
	}
}

func TestStatsCountsNamespacesAndMaps(t *testing.T) {
	g := newUidGuard(8, 8)
	mustMap(t, g, "root", 0, 1000, 10)
	mustMap(t, g, "root", 20, 2000, 5)
	mustNamespace(t, g, "child", "root")
	mustMap(t, g, "child", 0, 20, 5)
	if err := g.UnmapRange("root", 0, 10); err != nil {
		t.Fatalf("UnmapRange failed: %v", err)
	}
	if _, err := g.MapRange("root", 500, 5000, 0); !errors.Is(err, impl.ErrInvalidRange) {
		t.Fatalf("zero count error = %v, want ErrInvalidRange", err)
	}
	stats := g.Stats()
	if stats.Namespaces != 2 || stats.Ranges != 2 || stats.Mapped != 10 {
		t.Fatalf("stats = %+v, want two namespaces, two ranges and ten mapped ids", stats)
	}
	if stats.Rejected != 1 {
		t.Fatalf("rejected count = %d, want 1", stats.Rejected)
	}
}
