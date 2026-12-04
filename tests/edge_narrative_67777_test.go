package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	impl "gsb/batch60-go-safety-vuln-01"
)

func e67777New(max int) *impl.VersionRangeMatcher {
	return impl.NewVersionRangeMatcher(impl.MatchConfig{MaxRanges: max})
}

func e67777Add(t *testing.T, m *impl.VersionRangeMatcher, id, comp, intro, fixed string) {
	t.Helper()
	if err := m.AddRange(impl.RangeSpec{ID: id, Component: comp, Introduced: intro, Fixed: fixed}); err != nil {
		t.Fatalf("AddRange(%s) unexpected error: %v", id, err)
	}
}

func TestEdge67777EpochDominatesCore(t *testing.T) {
	m := e67777New(4)
	cases := []struct {
		a, b string
		want int
	}{
		{"2:0.0.1", "1:99.99.99.99", 1},
		{"1:99.99.99", "2:0.0.0", -1},
		{"0:999.999.999", "1:0.0.0", -1},
		{"1:2.0.0", "1:1.99.99", 1},
		{"3:2.1.0.5", "3:2.1.0.4", 1},
	}
	for _, tc := range cases {
		got, err := m.CompareVersions(tc.a, tc.b)
		if err != nil || got != tc.want {
			t.Fatalf("Compare(%q,%q)=%d,%v want %d", tc.a, tc.b, got, err, tc.want)
		}
	}
	v, err := m.ParseVersion("3:2.1.0.5-rc.2")
	if err != nil {
		t.Fatal(err)
	}
	if v.Epoch != 3 || v.Major != 2 || v.Minor != 1 || v.Patch != 0 || v.Revision != 5 ||
		len(v.Prerelease) != 2 || v.Prerelease[0] != "rc" || v.Prerelease[1] != "2" || v.Raw != "3:2.1.0.5-rc.2" {
		t.Fatalf("unexpected parsed version: %+v", v)
	}
	zero, err := m.ParseVersion("1")
	if err != nil || zero.Major != 1 || zero.Minor != 0 || zero.Patch != 0 || zero.Revision != 0 || zero.Epoch != 0 {
		t.Fatalf("defaults wrong: %+v err=%v", zero, err)
	}
	for _, bad := range []string{"", "nope", "1.2.3.4.5", "1..2", "1.2.", "1-", "1.0.0-", "1.0.0-alpha..1", "a:1.0.0", "1:"} {
		if _, err := m.ParseVersion(bad); !errors.Is(err, impl.ErrInvalidVersion) {
			t.Fatalf("ParseVersion(%q) err=%v want ErrInvalidVersion", bad, err)
		}
	}
}

func TestEdge67777PrereleaseEndpointsConsistent(t *testing.T) {
	m := e67777New(8)
	e67777Add(t, m, "pre-intro", "pkg", "1.0.0-rc1", "1.0.0")
	e67777Add(t, m, "pre-fix", "pkg", "1.0.0", "2.0.0-rc1")

	cases := []struct {
		id, version string
		want        impl.Verdict
	}{
		{"pre-intro", "1.0.0-rc0", impl.VerdictCandidate},
		{"pre-intro", "1.0.0-rc1", impl.VerdictAffected}, // 引入端点（预发布）算区间内
		{"pre-intro", "1.0.0-rc2", impl.VerdictAffected},
		{"pre-intro", "1.0.0", impl.VerdictFixed}, // 修复端点（正式版）
		{"pre-intro", "1.0.1", impl.VerdictFixed},
		{"pre-fix", "1.0.0", impl.VerdictAffected}, // 引入端点（正式版）
		{"pre-fix", "1.5.0", impl.VerdictAffected},
		{"pre-fix", "2.0.0-rc0", impl.VerdictAffected},
		{"pre-fix", "2.0.0-rc1", impl.VerdictFixed}, // 修复端点（预发布）算已修复
		{"pre-fix", "2.0.0", impl.VerdictFixed},
		{"pre-fix", "2.0.0-rc2", impl.VerdictFixed},
	}
	for _, tc := range cases {
		got, err := m.Classify(tc.id, tc.version)
		if err != nil {
			t.Fatalf("Classify(%s,%s): %v", tc.id, tc.version, err)
		}
		if got != tc.want {
			t.Fatalf("Classify(%s,%s)=%s want %s", tc.id, tc.version, got, tc.want)
		}
	}
	status, _ := m.Status("pre-intro")
	if status.Evaluated != 5 || status.Candidate != 1 || status.Affected != 2 || status.Fixed != 2 {
		t.Fatalf("pre-intro status = %+v", status)
	}
}

func TestEdge67777EpochRangeClassification(t *testing.T) {
	m := e67777New(4)
	e67777Add(t, m, "epoch-band", "agent", "1:1.0.0", "2:0.0.0")
	cases := []struct {
		version string
		want    impl.Verdict
	}{
		{"0:999.999.999", impl.VerdictCandidate}, // 核心再大，纪元 0 仍低于引入
		{"1:0.9.0", impl.VerdictCandidate},
		{"1:1.0.0", impl.VerdictAffected},
		{"1:99.99.99", impl.VerdictAffected}, // 核心远大于修复的核心，但纪元相同且低于修复纪元
		{"2:0.0.0", impl.VerdictFixed},       // 修复端点
		{"2:0.0.1", impl.VerdictFixed},
		{"9:1.0.0", impl.VerdictFixed},
	}
	for _, tc := range cases {
		got, err := m.Classify("epoch-band", tc.version)
		if err != nil || got != tc.want {
			t.Fatalf("epoch Classify(%s)=%s,%v want %s", tc.version, got, err, tc.want)
		}
	}
}

func TestEdge67777BudgetAndValidation(t *testing.T) {
	m := e67777New(2)
	e67777Add(t, m, "r1", "p", "1.0.0", "2.0.0")
	e67777Add(t, m, "r2", "p", "1.0.0", "")
	if err := m.AddRange(impl.RangeSpec{ID: "r3", Component: "p", Introduced: "1.0.0", Fixed: "2.0.0"}); !errors.Is(err, impl.ErrRangeBudget) {
		t.Fatalf("budget err=%v want ErrRangeBudget", err)
	}
	if len(m.Ranges()) != 2 {
		t.Fatalf("budget rejection changed ranges: %d", len(m.Ranges()))
	}
	if err := m.AddRange(impl.RangeSpec{ID: "r2", Component: "p", Introduced: "1.0.0"}); !errors.Is(err, impl.ErrRangeExists) {
		t.Fatalf("dup err=%v want ErrRangeExists", err)
	}
	if err := m.RemoveRange("r1"); err != nil {
		t.Fatal(err)
	}
	e67777Add(t, m, "r3", "p", "1.0.0", "2.0.0") // 名额释放
	if err := m.AddRange(impl.RangeSpec{ID: "bad-id", Component: " ", Introduced: "1.0.0"}); !errors.Is(err, impl.ErrInvalidRange) {
		t.Fatalf("blank component err=%v", err)
	}
	if err := m.AddRange(impl.RangeSpec{ID: " ", Component: "p", Introduced: "1.0.0"}); !errors.Is(err, impl.ErrInvalidRange) {
		t.Fatalf("blank id err=%v", err)
	}
	if err := m.AddRange(impl.RangeSpec{ID: "x", Component: "p", Introduced: "bad"}); !errors.Is(err, impl.ErrInvalidVersion) {
		t.Fatalf("bad introduced err=%v", err)
	}
	if err := m.AddRange(impl.RangeSpec{ID: "x", Component: "p", Introduced: "1.0.0", Fixed: "bad"}); !errors.Is(err, impl.ErrInvalidVersion) {
		t.Fatalf("bad fixed err=%v", err)
	}
	if err := m.AddRange(impl.RangeSpec{ID: "x", Component: "p", Introduced: "2.0.0", Fixed: "1.0.0"}); !errors.Is(err, impl.ErrInvalidRange) {
		t.Fatalf("inverted err=%v", err)
	}
	if err := m.AddRange(impl.RangeSpec{ID: "x", Component: "p", Introduced: "1.0.0", Fixed: "1.0.0"}); !errors.Is(err, impl.ErrInvalidRange) {
		t.Fatalf("equal bounds err=%v", err)
	}
}

func TestEdge67777ClassifyAllAtomic(t *testing.T) {
	m := e67777New(4)
	e67777Add(t, m, "r1", "p", "1.0.0", "2.0.0")
	got, err := m.ClassifyAll("r1", []string{"2.0.0", "0.1.0", "1.0.0", "1.9.9"})
	if err != nil {
		t.Fatal(err)
	}
	want := []impl.Verdict{impl.VerdictFixed, impl.VerdictCandidate, impl.VerdictAffected, impl.VerdictAffected}
	if len(got) != len(want) {
		t.Fatalf("len=%d want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("batch[%d]=%s want %s; full=%v", i, got[i], want[i], got)
		}
	}
	if _, err := m.ClassifyAll("ghost", []string{"1.0.0"}); !errors.Is(err, impl.ErrRangeNotFound) {
		t.Fatalf("unknown range batch err=%v", err)
	}
	before, _ := m.Status("r1")
	if _, err := m.ClassifyAll("r1", []string{"1.5.0", "1.6.0", "broken"}); !errors.Is(err, impl.ErrInvalidVersion) {
		t.Fatalf("bad batch err=%v", err)
	}
	after, _ := m.Status("r1")
	if before != after {
		t.Fatalf("partial counts! before=%+v after=%+v", before, after)
	}
	if before.Evaluated != 4 {
		t.Fatalf("base counts = %+v", before)
	}
	empty, err := m.ClassifyAll("r1", nil)
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty batch got %v,%v", empty, err)
	}
}

func TestEdge67777SnapshotCorruptionAtomic(t *testing.T) {
	m := e67777New(4)
	e67777Add(t, m, "r1", "p-a", "1.0.0", "2.0.0")
	e67777Add(t, m, "r2", "p-b", "0.5.0", "")
	if _, err := m.Classify("r1", "1.0.0"); err != nil {
		t.Fatal(err)
	}
	if err := m.RemoveRange("r2"); err != nil {
		t.Fatal(err)
	}
	data, err := m.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	// Round trip into a fresh matcher.
	m2 := e67777New(4)
	if err := m2.Restore(data); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(m2.Ranges()) != fmt.Sprint(m.Ranges()) {
		t.Fatalf("ranges mismatch: %+v vs %+v", m2.Ranges(), m.Ranges())
	}
	if m2.Stats() != m.Stats() {
		t.Fatalf("stats mismatch: %+v vs %+v", m2.Stats(), m.Stats())
	}
	if _, ok := m2.Status("r2"); ok {
		t.Fatal("removed r2 resurrected")
	}
	// Bad payloads must all be rejected and leave m2 intact.
	good := m2.Stats()
	badPayloads := [][]byte{
		nil,
		{},
		[]byte("not json"),
		[]byte(`{}`),
		[]byte(`{"magic":"nope","format":1,"removed":0,"ranges":[]}`),
		[]byte(`{"magic":"gsb/batch60-go-safety-vuln-01/version-range-matcher","format":99,"removed":0,"ranges":[]}`),
		[]byte(`{"magic":"gsb/batch60-go-safety-vuln-01/version-range-matcher","format":1,"removed":-1,"ranges":[]}`),
		[]byte(`{"magic":"gsb/batch60-go-safety-vuln-01/version-range-matcher","format":1,"removed":0,"ranges":[{"spec":{"ID":"r1","Component":"p","Introduced":"1.0.0","Fixed":"2.0.0"},"counts":{"candidate":0,"affected":1,"fixed":0,"evaluated":2}}]}`),
		[]byte(`{"magic":"gsb/batch60-go-safety-vuln-01/version-range-matcher","format":1,"removed":0,"ranges":[{"spec":{"ID":"r1","Component":"p","Introduced":"bad","Fixed":""},"counts":{"candidate":0,"affected":0,"fixed":0,"evaluated":0}}]}`),
		[]byte(`{"magic":"gsb/batch60-go-safety-vuln-01/version-range-matcher","format":1,"removed":0,"ranges":[{"spec":{"ID":"r1","Component":"p","Introduced":"2.0.0","Fixed":"1.0.0"},"counts":{"candidate":0,"affected":0,"fixed":0,"evaluated":0}}]}`),
	}
	for i, payload := range badPayloads {
		if err := m2.Restore(payload); !errors.Is(err, impl.ErrBadSnapshot) {
			t.Fatalf("bad payload #%d err=%v want ErrBadSnapshot", i, err)
		}
		if m2.Stats() != good {
			t.Fatalf("state changed after bad restore #%d: %+v vs %+v", i, m2.Stats(), good)
		}
	}
	// Deterministic snapshot bytes.
	data2, _ := m.Snapshot()
	if string(data) != string(data2) {
		t.Fatal("snapshot not deterministic")
	}
	// Restore twice keeps counts advancing.
	if err := m2.Restore(data); err != nil {
		t.Fatal(err)
	}
	if _, err := m2.Classify("r1", "1.5.0"); err != nil {
		t.Fatal(err)
	}
	st := m2.Stats()
	if st.Evaluated != 2 || st.Affected != 2 || st.Removed != 1 || st.Ranges != 1 {
		t.Fatalf("post-restore continuation stats = %+v", st)
	}
}

func TestEdge67777ConcurrentExactCounts(t *testing.T) {
	m := e67777New(8)
	e67777Add(t, m, "r1", "p", "1.0.0", "2.0.0")
	const workers = 64
	const perWorker = 25
	var wg sync.WaitGroup
	errCh := make(chan error, workers*perWorker)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				if _, err := m.Classify("r1", "1.5.0"); err != nil {
					errCh <- err
					return
				}
				if _, err := m.ClassifyAll("r1", []string{"1.0.0", "2.0.0"}); err != nil {
					errCh <- err
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}
	status, ok := m.Status("r1")
	if !ok {
		t.Fatal("missing range")
	}
	// Each worker: 25 single affected + 25 batches (one affected intro, one fixed endpoint).
	wantEvaluated := workers * perWorker * 3
	if status.Evaluated != wantEvaluated {
		t.Fatalf("Evaluated=%d want %d", status.Evaluated, wantEvaluated)
	}
	if status.Affected != workers*perWorker*2 || status.Fixed != workers*perWorker || status.Candidate != 0 {
		t.Fatalf("counts=%+v", status)
	}
	if status.Candidate+status.Affected+status.Fixed != status.Evaluated {
		t.Fatalf("counter sum mismatch: %+v", status)
	}
	stats := m.Stats()
	if stats != (impl.MatcherStats{Ranges: 1, Evaluated: wantEvaluated, Candidate: 0, Affected: workers * perWorker * 2, Fixed: workers * perWorker, Removed: 0}) {
		t.Fatalf("stats=%+v", stats)
	}
}

func TestEdge67777OrderIndependentDeterminism(t *testing.T) {
	specs := []impl.RangeSpec{
		{ID: "z", Component: "c", Introduced: "1.0.0", Fixed: "2.0.0"},
		{ID: "a", Component: "c", Introduced: "0.0.0", Fixed: "1.0.0"},
		{ID: "m", Component: "c", Introduced: "2:0.0.0", Fixed: ""},
	}
	run := func(order []int) []impl.Verdict {
		m := e67777New(8)
		for _, idx := range order {
			if err := m.AddRange(specs[idx]); err != nil {
				t.Fatal(err)
			}
		}
		verdict, err := m.Classify("m", "2:99.0.0")
		if err != nil {
			t.Fatal(err)
		}
		return []impl.Verdict{verdict}
	}
	base := run([]int{0, 1, 2})
	other := run([]int{2, 0, 1})
	if fmt.Sprint(base) != fmt.Sprint(other) || base[0] != impl.VerdictAffected {
		t.Fatalf("order dependence: %v vs %v", base, other)
	}
	m := e67777New(8)
	for _, s := range specs {
		if err := m.AddRange(s); err != nil {
			t.Fatal(err)
		}
	}
	got := m.Ranges()
	if got[0].ID != "a" || got[1].ID != "m" || got[2].ID != "z" {
		t.Fatalf("sorted order = %s,%s,%s", got[0].ID, got[1].ID, got[2].ID)
	}
}
