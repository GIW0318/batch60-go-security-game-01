package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch60-go-safety-vuln-01"
)

func newMatcher(max int) *impl.VersionRangeMatcher {
	return impl.NewVersionRangeMatcher(impl.MatchConfig{MaxRanges: max})
}

func mustRange(t *testing.T, m *impl.VersionRangeMatcher, id, component, introduced, fixed string) {
	t.Helper()
	err := m.AddRange(impl.RangeSpec{ID: id, Component: component, Introduced: introduced, Fixed: fixed})
	if err != nil {
		t.Fatalf("AddRange(%q, %q, %q, %q) failed: %v", id, component, introduced, fixed, err)
	}
}

func mustVerdict(t *testing.T, m *impl.VersionRangeMatcher, rangeID, version string, want impl.Verdict) {
	t.Helper()
	got, err := m.Classify(rangeID, version)
	if err != nil {
		t.Fatalf("Classify(%q, %q) failed: %v", rangeID, version, err)
	}
	if got != want {
		t.Fatalf("Classify(%q, %q) = %q, want %q", rangeID, version, got, want)
	}
}

func TestAddRangeValidatesSpec(t *testing.T) {
	m := newMatcher(4)
	if err := m.AddRange(impl.RangeSpec{ID: " ", Component: "pkg", Introduced: "1.0.0"}); !errors.Is(err, impl.ErrInvalidRange) {
		t.Fatalf("blank range id error = %v, want ErrInvalidRange", err)
	}
	if err := m.AddRange(impl.RangeSpec{ID: "r1", Component: " ", Introduced: "1.0.0"}); !errors.Is(err, impl.ErrInvalidRange) {
		t.Fatalf("blank component error = %v, want ErrInvalidRange", err)
	}
	if err := m.AddRange(impl.RangeSpec{ID: "r1", Component: "pkg"}); !errors.Is(err, impl.ErrInvalidVersion) {
		t.Fatalf("blank introduced version error = %v, want ErrInvalidVersion", err)
	}
	mustRange(t, m, "r1", "pkg", "1.0.0", "2.0.0")
	if stats := m.Stats(); stats.Ranges != 1 {
		t.Fatalf("stats after valid range = %+v, want one range", stats)
	}
}

func TestAddRangeRejectsDuplicateAndBadBounds(t *testing.T) {
	m := newMatcher(4)
	if err := m.AddRange(impl.RangeSpec{ID: "r1", Component: "pkg", Introduced: "2.0.0", Fixed: "1.0.0"}); !errors.Is(err, impl.ErrInvalidRange) {
		t.Fatalf("inverted bounds error = %v, want ErrInvalidRange", err)
	}
	mustRange(t, m, "r1", "pkg", "1.0.0", "2.0.0")
	if err := m.AddRange(impl.RangeSpec{ID: "r1", Component: "pkg", Introduced: "1.0.0", Fixed: "2.0.0"}); !errors.Is(err, impl.ErrRangeExists) {
		t.Fatalf("duplicate range error = %v, want ErrRangeExists", err)
	}
	if err := m.RemoveRange("ghost"); !errors.Is(err, impl.ErrRangeNotFound) {
		t.Fatalf("unknown range removal error = %v, want ErrRangeNotFound", err)
	}
}

func TestAddRangeHonorsRangeBudget(t *testing.T) {
	m := newMatcher(1)
	mustRange(t, m, "r1", "pkg-a", "1.0.0", "2.0.0")
	err := m.AddRange(impl.RangeSpec{ID: "r2", Component: "pkg-b", Introduced: "1.0.0", Fixed: "2.0.0"})
	if !errors.Is(err, impl.ErrRangeBudget) {
		t.Fatalf("second range error = %v, want ErrRangeBudget", err)
	}
	if ranges := m.Ranges(); len(ranges) != 1 {
		t.Fatalf("ranges = %d, want 1", len(ranges))
	}
	if err := m.RemoveRange("r1"); err != nil {
		t.Fatalf("RemoveRange failed: %v", err)
	}
	mustRange(t, m, "r2", "pkg-b", "1.0.0", "2.0.0")
}

func TestCompareVersionsNumericOrder(t *testing.T) {
	m := newMatcher(4)
	cases := []struct {
		a, b string
		want int
	}{
		{"1.2.3", "1.2.4", -1},
		{"1.2.4", "1.2.3", 1},
		{"1.2.3", "1.2.3", 0},
		{"1.2.3.1", "1.2.3", 1},
		{"1.2.3", "1.2.3.2", -1},
		{"1.10.0", "1.9.9", 1},
	}
	for _, tc := range cases {
		got, err := m.CompareVersions(tc.a, tc.b)
		if err != nil {
			t.Fatalf("CompareVersions(%q, %q) failed: %v", tc.a, tc.b, err)
		}
		if got != tc.want {
			t.Fatalf("CompareVersions(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
	if _, err := m.CompareVersions("1.2.3", "not-a-version"); !errors.Is(err, impl.ErrInvalidVersion) {
		t.Fatalf("bad version comparison error = %v, want ErrInvalidVersion", err)
	}
}

func TestParseVersionFields(t *testing.T) {
	m := newMatcher(4)
	full, err := m.ParseVersion("1.2.3.4")
	if err != nil {
		t.Fatalf("ParseVersion(1.2.3.4) failed: %v", err)
	}
	if full.Epoch != 0 || full.Major != 1 || full.Minor != 2 || full.Patch != 3 || full.Revision != 4 {
		t.Fatalf("parsed fields = %+v, want 0:1.2.3.4", full)
	}
	if full.Raw != "1.2.3.4" {
		t.Fatalf("raw = %q, want 1.2.3.4", full.Raw)
	}
	short, err := m.ParseVersion("1.2.3")
	if err != nil {
		t.Fatalf("ParseVersion(1.2.3) failed: %v", err)
	}
	if short.Revision != 0 {
		t.Fatalf("missing revision = %d, want 0", short.Revision)
	}
	if _, err := m.ParseVersion("1.2.3-"); !errors.Is(err, impl.ErrInvalidVersion) {
		t.Fatalf("trailing prerelease error = %v, want ErrInvalidVersion", err)
	}
}

func TestClassifyMovesThroughStates(t *testing.T) {
	m := newMatcher(4)
	mustRange(t, m, "r1", "pkg", "1.0.0", "2.0.0")
	mustVerdict(t, m, "r1", "0.9.9", impl.VerdictCandidate)
	mustVerdict(t, m, "r1", "1.0.0", impl.VerdictAffected)
	mustVerdict(t, m, "r1", "1.5.0", impl.VerdictAffected)
	mustVerdict(t, m, "r1", "2.0.0", impl.VerdictFixed)
	mustVerdict(t, m, "r1", "2.1.0", impl.VerdictFixed)
	status, ok := m.Status("r1")
	if !ok {
		t.Fatal("Status missed the registered range")
	}
	if status.Candidate != 1 || status.Affected != 2 || status.Fixed != 2 || status.Evaluated != 5 {
		t.Fatalf("status = %+v, want candidate 1, affected 2, fixed 2, evaluated 5", status)
	}
}

func TestClassifyOpenEndedRange(t *testing.T) {
	m := newMatcher(4)
	mustRange(t, m, "r1", "pkg", "1.0.0", "")
	mustVerdict(t, m, "r1", "0.9.0", impl.VerdictCandidate)
	mustVerdict(t, m, "r1", "1.0.0", impl.VerdictAffected)
	mustVerdict(t, m, "r1", "99.0.0", impl.VerdictAffected)
	status, ok := m.Status("r1")
	if !ok || status.Fixed != 0 || status.Affected != 2 {
		t.Fatalf("open-ended status = %+v/%v, want no fixed and two affected", status, ok)
	}
}

func TestClassifyRejectsUnknownRangeAndBadVersion(t *testing.T) {
	m := newMatcher(4)
	mustRange(t, m, "r1", "pkg", "1.0.0", "2.0.0")
	if _, err := m.Classify("ghost", "1.0.0"); !errors.Is(err, impl.ErrRangeNotFound) {
		t.Fatalf("unknown range error = %v, want ErrRangeNotFound", err)
	}
	if _, err := m.Classify("r1", "bad-version"); !errors.Is(err, impl.ErrInvalidVersion) {
		t.Fatalf("bad version error = %v, want ErrInvalidVersion", err)
	}
	status, _ := m.Status("r1")
	if status.Evaluated != 0 || status.Candidate != 0 || status.Affected != 0 || status.Fixed != 0 {
		t.Fatalf("status after rejected classifications = %+v, want zero counters", status)
	}
}

func TestClassifyAllPreservesOrder(t *testing.T) {
	m := newMatcher(4)
	mustRange(t, m, "r1", "pkg", "1.0.0", "2.0.0")
	got, err := m.ClassifyAll("r1", []string{"2.0.0", "0.5.0", "1.2.0"})
	if err != nil {
		t.Fatalf("ClassifyAll failed: %v", err)
	}
	want := []impl.Verdict{impl.VerdictFixed, impl.VerdictCandidate, impl.VerdictAffected}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ClassifyAll = %v, want %v", got, want)
	}
	if _, err := m.ClassifyAll("r1", []string{"1.0.0", "broken"}); !errors.Is(err, impl.ErrInvalidVersion) {
		t.Fatalf("batch with bad version error = %v, want ErrInvalidVersion", err)
	}
	status, _ := m.Status("r1")
	if status.Evaluated != 3 || status.Candidate != 1 || status.Affected != 1 || status.Fixed != 1 {
		t.Fatalf("status after failed batch = %+v, want counters from the first batch only", status)
	}
}

func TestStatsAndStatusAggregate(t *testing.T) {
	m := newMatcher(4)
	mustRange(t, m, "r1", "pkg-a", "1.0.0", "2.0.0")
	mustRange(t, m, "r2", "pkg-b", "3.0.0", "")
	mustVerdict(t, m, "r1", "1.5.0", impl.VerdictAffected)
	mustVerdict(t, m, "r2", "3.0.0", impl.VerdictAffected)
	mustVerdict(t, m, "r2", "2.0.0", impl.VerdictCandidate)
	stats := m.Stats()
	if stats.Ranges != 2 || stats.Evaluated != 3 || stats.Affected != 2 || stats.Candidate != 1 || stats.Fixed != 0 || stats.Removed != 0 {
		t.Fatalf("stats = %+v, want two ranges, three evaluations, two affected and one candidate", stats)
	}
}

func TestRemoveRangeDropsCountersAndAllowsReuse(t *testing.T) {
	m := newMatcher(4)
	mustRange(t, m, "r1", "pkg", "1.0.0", "2.0.0")
	mustVerdict(t, m, "r1", "1.5.0", impl.VerdictAffected)
	if err := m.RemoveRange("r1"); err != nil {
		t.Fatalf("RemoveRange failed: %v", err)
	}
	if _, ok := m.Status("r1"); ok {
		t.Fatal("Status still reports the removed range")
	}
	if _, err := m.Classify("r1", "1.5.0"); !errors.Is(err, impl.ErrRangeNotFound) {
		t.Fatalf("classify removed range error = %v, want ErrRangeNotFound", err)
	}
	stats := m.Stats()
	if stats.Ranges != 0 || stats.Removed != 1 {
		t.Fatalf("stats after removal = %+v, want zero ranges and one removal", stats)
	}
	mustRange(t, m, "r1", "pkg", "1.0.0", "2.0.0")
	status, ok := m.Status("r1")
	if !ok || status.Evaluated != 0 || status.Affected != 0 {
		t.Fatalf("status after re-registration = %+v/%v, want fresh counters", status, ok)
	}
}

func TestRangesSortedByIdentifier(t *testing.T) {
	m := newMatcher(4)
	mustRange(t, m, "r-b", "pkg-b", "1.0.0", "2.0.0")
	mustRange(t, m, "r-c", "pkg-c", "1.0.0", "2.0.0")
	mustRange(t, m, "r-a", "pkg-a", "1.0.0", "2.0.0")
	got := m.Ranges()
	want := []string{"r-a", "r-b", "r-c"}
	if len(got) != len(want) {
		t.Fatalf("ranges = %d, want %d", len(got), len(want))
	}
	for i, id := range want {
		if got[i].ID != id {
			t.Fatalf("range[%d] = %q, want %q", i, got[i].ID, id)
		}
	}
}

func TestConcurrentClassifyCountsExactly(t *testing.T) {
	m := newMatcher(4)
	mustRange(t, m, "r1", "pkg", "1.0.0", "2.0.0")
	const workers = 40
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := m.Classify("r1", "1.5.0"); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent classification error = %v, want nil", err)
	}
	status, _ := m.Status("r1")
	if status.Evaluated != workers || status.Affected != workers {
		t.Fatalf("status after concurrent classification = %+v, want %d evaluations", status, workers)
	}
}

func TestSnapshotRestorePreservesRangesAndCounters(t *testing.T) {
	m := newMatcher(4)
	mustRange(t, m, "r1", "pkg-a", "1.0.0", "2.0.0")
	mustRange(t, m, "r2", "pkg-b", "0.5.0", "")
	mustVerdict(t, m, "r1", "1.0.0", impl.VerdictAffected)
	mustVerdict(t, m, "r1", "2.0.0", impl.VerdictFixed)
	mustVerdict(t, m, "r2", "0.4.0", impl.VerdictCandidate)
	data, err := m.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newMatcher(4)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if !reflect.DeepEqual(m.Ranges(), restored.Ranges()) {
		t.Fatalf("restored ranges = %+v, want %+v", restored.Ranges(), m.Ranges())
	}
	if m.Stats() != restored.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), m.Stats())
	}
	status, ok := restored.Status("r1")
	if !ok || status.Affected != 1 || status.Fixed != 1 {
		t.Fatalf("restored status = %+v/%v, want one affected and one fixed", status, ok)
	}
	mustVerdict(t, restored, "r1", "1.5.0", impl.VerdictAffected)
	if stats := restored.Stats(); stats.Evaluated != 4 {
		t.Fatalf("stats after restored classification = %+v, want four evaluations", stats)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	m := newMatcher(4)
	mustRange(t, m, "r1", "pkg", "1.0.0", "2.0.0")
	mustVerdict(t, m, "r1", "1.5.0", impl.VerdictAffected)
	before := m.Stats()
	if err := m.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := m.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if after := m.Stats(); after != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", after, before)
	}
	if _, ok := m.Status("r1"); !ok {
		t.Fatal("range disappeared after bad restore")
	}
}
