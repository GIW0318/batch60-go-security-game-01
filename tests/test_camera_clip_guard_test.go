package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch60-go-game-render-06"
)

func validCameraConfig() impl.CameraConfig {
	return impl.CameraConfig{
		Mode:       impl.ProjectionPerspective,
		Near:       1,
		Far:        100,
		FovDegrees: 90,
		Aspect:     1,
		HalfWidth:  10,
		HalfHeight: 10,
		MaxPoints:  8,
	}
}

func newClipGuard(t *testing.T, cfg impl.CameraConfig) *impl.CameraClipGuard {
	t.Helper()
	guard, err := impl.NewCameraClipGuard(cfg)
	if err != nil {
		t.Fatalf("NewCameraClipGuard(%+v) failed: %v", cfg, err)
	}
	return guard
}

func mustAddClipPoint(t *testing.T, guard *impl.CameraClipGuard, pointID string, pos impl.Vec3, radius float64) {
	t.Helper()
	if err := guard.AddPoint(pointID, pos, radius); err != nil {
		t.Fatalf("AddPoint(%q, %+v, %v) failed: %v", pointID, pos, radius, err)
	}
}

func mustClassify(t *testing.T, guard *impl.CameraClipGuard, pointID string) impl.ClipResult {
	t.Helper()
	result, err := guard.Classify(pointID)
	if err != nil {
		t.Fatalf("Classify(%q) failed: %v", pointID, err)
	}
	return result
}

func mustClassifyAll(t *testing.T, guard *impl.CameraClipGuard) []impl.ClipResult {
	t.Helper()
	results, err := guard.ClassifyAll()
	if err != nil {
		t.Fatalf("ClassifyAll failed: %v", err)
	}
	return results
}

func TestCameraClipGuardValidatesConfig(t *testing.T) {
	cfg := validCameraConfig()
	invalid := []struct {
		name string
		cfg  impl.CameraConfig
		want error
	}{
		{"zero near", impl.CameraConfig{Mode: impl.ProjectionPerspective, Near: 0, Far: 100, FovDegrees: 90, Aspect: 1, MaxPoints: 8}, impl.ErrClipPlaneOrder},
		{"zero fov", impl.CameraConfig{Mode: impl.ProjectionPerspective, Near: 1, Far: 100, FovDegrees: 0, Aspect: 1, MaxPoints: 8}, impl.ErrInvalidConfig},
		{"zero aspect", impl.CameraConfig{Mode: impl.ProjectionPerspective, Near: 1, Far: 100, FovDegrees: 90, Aspect: 0, MaxPoints: 8}, impl.ErrInvalidConfig},
		{"zero point budget", impl.CameraConfig{Mode: impl.ProjectionPerspective, Near: 1, Far: 100, FovDegrees: 90, Aspect: 1, MaxPoints: 0}, impl.ErrInvalidConfig},
		{"unknown mode", impl.CameraConfig{Mode: impl.ProjectionMode(9), Near: 1, Far: 100, FovDegrees: 90, Aspect: 1, MaxPoints: 8}, impl.ErrInvalidProjection},
	}
	for _, tc := range invalid {
		if _, err := impl.NewCameraClipGuard(tc.cfg); !errors.Is(err, tc.want) {
			t.Fatalf("%s error = %v, want %v", tc.name, err, tc.want)
		}
	}
	guard := newClipGuard(t, cfg)
	if guard.Config() != cfg {
		t.Fatalf("Config = %+v, want %+v", guard.Config(), cfg)
	}
	if guard.Revision() != 0 {
		t.Fatalf("Revision = %d, want 0", guard.Revision())
	}
	if stats := guard.Stats(); stats != (impl.ClipStats{}) {
		t.Fatalf("stats = %+v, want zero", stats)
	}
}

func TestSetClipPlanesAdvancesRevision(t *testing.T) {
	guard := newClipGuard(t, validCameraConfig())
	if err := guard.SetClipPlanes(5, 80); err != nil {
		t.Fatalf("SetClipPlanes(5, 80) failed: %v", err)
	}
	if guard.Config().Near != 5 || guard.Config().Far != 80 || guard.Revision() != 1 {
		t.Fatalf("config/revision = %+v/%d, want near 5 far 80 revision 1", guard.Config(), guard.Revision())
	}
	if err := guard.SetClipPlanes(6, 90); err != nil {
		t.Fatalf("second SetClipPlanes failed: %v", err)
	}
	if guard.Revision() != 2 {
		t.Fatalf("revision after second change = %d, want 2", guard.Revision())
	}
	if err := guard.SetClipPlanes(0, 90); !errors.Is(err, impl.ErrClipPlaneOrder) {
		t.Fatalf("zero near error = %v, want ErrClipPlaneOrder", err)
	}
	if err := guard.SetClipPlanes(-4, 90); !errors.Is(err, impl.ErrClipPlaneOrder) {
		t.Fatalf("negative near error = %v, want ErrClipPlaneOrder", err)
	}
	if guard.Revision() != 2 || guard.Config().Near != 6 {
		t.Fatalf("rejected change altered config/revision: %+v/%d", guard.Config(), guard.Revision())
	}
}

func TestSetProjectionValidatesMode(t *testing.T) {
	guard := newClipGuard(t, validCameraConfig())
	if err := guard.SetProjection(impl.ProjectionOrthographic); err != nil {
		t.Fatalf("switch to orthographic failed: %v", err)
	}
	if guard.Config().Mode != impl.ProjectionOrthographic || guard.Revision() != 1 {
		t.Fatalf("config/revision after switch = %+v/%d", guard.Config(), guard.Revision())
	}
	if err := guard.SetProjection(impl.ProjectionPerspective); err != nil {
		t.Fatalf("switch back to perspective failed: %v", err)
	}
	if guard.Revision() != 2 || guard.Config().Mode != impl.ProjectionPerspective {
		t.Fatalf("config/revision after switching back = %+v/%d", guard.Config(), guard.Revision())
	}
	if err := guard.SetProjection(impl.ProjectionMode(7)); !errors.Is(err, impl.ErrInvalidProjection) {
		t.Fatalf("unknown mode error = %v, want ErrInvalidProjection", err)
	}
	if guard.Revision() != 2 {
		t.Fatalf("rejected mode advanced revision to %d", guard.Revision())
	}
}

func TestAddPointValidatesAndRejectsDuplicates(t *testing.T) {
	guard := newClipGuard(t, validCameraConfig())
	if err := guard.AddPoint("", impl.Vec3{Z: 10}, 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank point error = %v, want ErrInvalidRequest", err)
	}
	if err := guard.AddPoint("a", impl.Vec3{Z: 10}, -1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative radius error = %v, want ErrInvalidRequest", err)
	}
	mustAddClipPoint(t, guard, "a", impl.Vec3{Z: 10}, 0)
	if err := guard.AddPoint("a", impl.Vec3{Z: 20}, 0); !errors.Is(err, impl.ErrPointExists) {
		t.Fatalf("duplicate point error = %v, want ErrPointExists", err)
	}
	mustAddClipPoint(t, guard, "b", impl.Vec3{Z: 20}, 0)
	if stats := guard.Stats(); stats.Points != 2 || stats.Evaluated != 0 {
		t.Fatalf("stats = %+v, want two points and no evaluations", stats)
	}
}

func TestAddPointEnforcesBudget(t *testing.T) {
	cfg := validCameraConfig()
	cfg.MaxPoints = 2
	guard := newClipGuard(t, cfg)
	mustAddClipPoint(t, guard, "a", impl.Vec3{Z: 10}, 0)
	mustAddClipPoint(t, guard, "b", impl.Vec3{Z: 20}, 0)
	if err := guard.AddPoint("c", impl.Vec3{Z: 30}, 0); !errors.Is(err, impl.ErrPointBudget) {
		t.Fatalf("over budget error = %v, want ErrPointBudget", err)
	}
	if guard.Stats().Points != 2 {
		t.Fatalf("points = %d, want 2", guard.Stats().Points)
	}
}

func TestClassifyPerspectiveInsidePoint(t *testing.T) {
	guard := newClipGuard(t, validCameraConfig())
	mustAddClipPoint(t, guard, "center", impl.Vec3{Z: 10}, 0)
	result := mustClassify(t, guard, "center")
	if result.PointID != "center" || result.Verdict != impl.VerdictInside {
		t.Fatalf("result = %+v, want an inside verdict for center", result)
	}
	if result.MinDistance <= 0 {
		t.Fatalf("min distance = %v, want positive", result.MinDistance)
	}
	if last, ok := guard.LastPoint("center"); !ok || last.Verdict != impl.VerdictInside {
		t.Fatalf("LastPoint = %+v/%v, want the inside verdict", last, ok)
	}
	stats := guard.Stats()
	if stats.Evaluated != 1 || stats.Inside != 1 || stats.Clipped != 0 || stats.Culled != 0 {
		t.Fatalf("stats = %+v, want one inside verdict", stats)
	}
}

func TestClassifyPerspectiveCulledPoints(t *testing.T) {
	guard := newClipGuard(t, validCameraConfig())
	mustAddClipPoint(t, guard, "side", impl.Vec3{X: 100, Z: 10}, 0)
	mustAddClipPoint(t, guard, "beyond", impl.Vec3{Z: 200}, 0)
	mustAddClipPoint(t, guard, "before", impl.Vec3{Z: 0.5}, 0)
	for _, pointID := range []string{"side", "beyond", "before"} {
		if result := mustClassify(t, guard, pointID); result.Verdict != impl.VerdictCulled {
			t.Fatalf("%s verdict = %v, want VerdictCulled", pointID, result.Verdict)
		}
	}
	stats := guard.Stats()
	if stats.Evaluated != 3 || stats.Culled != 3 || stats.Inside != 0 || stats.Clipped != 0 {
		t.Fatalf("stats = %+v, want three culled verdicts", stats)
	}
}

func TestClassifySphereCrossingNearIsClipped(t *testing.T) {
	guard := newClipGuard(t, validCameraConfig())
	mustAddClipPoint(t, guard, "nearsphere", impl.Vec3{Z: 1.5}, 1)
	result := mustClassify(t, guard, "nearsphere")
	if result.Verdict != impl.VerdictClipped {
		t.Fatalf("verdict = %v, want VerdictClipped", result.Verdict)
	}
	if result.MinDistance >= 1 || result.MinDistance <= -1 {
		t.Fatalf("min distance = %v, want a partial crossing", result.MinDistance)
	}
	if stats := guard.Stats(); stats.Clipped != 1 || stats.Inside != 0 || stats.Culled != 0 {
		t.Fatalf("stats = %+v, want one clipped verdict", stats)
	}
}

func TestClassifySphereFullyOutsideIsCulled(t *testing.T) {
	guard := newClipGuard(t, validCameraConfig())
	mustAddClipPoint(t, guard, "behind", impl.Vec3{Z: -1}, 0.5)
	if result := mustClassify(t, guard, "behind"); result.Verdict != impl.VerdictCulled {
		t.Fatalf("verdict = %v, want VerdictCulled", result.Verdict)
	}
}

func TestClassifyAllSortedAndDeterministic(t *testing.T) {
	guard := newClipGuard(t, validCameraConfig())
	mustAddClipPoint(t, guard, "b", impl.Vec3{Z: 10}, 0)
	mustAddClipPoint(t, guard, "a", impl.Vec3{Z: 20}, 0)
	first := mustClassifyAll(t, guard)
	if len(first) != 2 || first[0].PointID != "a" || first[1].PointID != "b" {
		t.Fatalf("first batch = %+v, want [a b]", first)
	}
	for _, result := range first {
		if result.Verdict != impl.VerdictInside {
			t.Fatalf("verdict for %s = %v, want inside", result.PointID, result.Verdict)
		}
	}
	second := mustClassifyAll(t, guard)
	if len(second) != 2 || second[0].PointID != "a" || second[1].PointID != "b" {
		t.Fatalf("second batch = %+v, want [a b]", second)
	}
	if second[0].Verdict != first[0].Verdict || second[1].Verdict != first[1].Verdict {
		t.Fatal("repeated batch returned different verdicts")
	}
	stats := guard.Stats()
	if stats.Evaluated != 4 || stats.Inside != 4 {
		t.Fatalf("stats = %+v, want four inside evaluations", stats)
	}
}

func TestClassifyUnknownPoint(t *testing.T) {
	guard := newClipGuard(t, validCameraConfig())
	if _, err := guard.Classify("ghost"); !errors.Is(err, impl.ErrPointNotFound) {
		t.Fatalf("unknown point error = %v, want ErrPointNotFound", err)
	}
	if _, ok := guard.LastPoint("ghost"); ok {
		t.Fatal("LastPoint reported an unknown point")
	}
	if stats := guard.Stats(); stats.Rejected != 1 {
		t.Fatalf("rejected = %d, want 1", stats.Rejected)
	}
	mustAddClipPoint(t, guard, "a", impl.Vec3{Z: 10}, 0)
	if _, ok := guard.LastPoint("a"); ok {
		t.Fatal("LastPoint had a verdict before classification")
	}
	mustClassify(t, guard, "a")
	if last, ok := guard.LastPoint("a"); !ok || last.Verdict != impl.VerdictInside {
		t.Fatalf("LastPoint after classification = %+v/%v", last, ok)
	}
}

func TestRemovePointClearsVerdict(t *testing.T) {
	guard := newClipGuard(t, validCameraConfig())
	mustAddClipPoint(t, guard, "a", impl.Vec3{Z: 10}, 0)
	mustClassify(t, guard, "a")
	if err := guard.RemovePoint("a"); err != nil {
		t.Fatalf("RemovePoint failed: %v", err)
	}
	if _, err := guard.Classify("a"); !errors.Is(err, impl.ErrPointNotFound) {
		t.Fatalf("classify removed point error = %v, want ErrPointNotFound", err)
	}
	if _, ok := guard.LastPoint("a"); ok {
		t.Fatal("removed point kept its verdict")
	}
	if stats := guard.Stats(); stats.Points != 0 {
		t.Fatalf("points = %d, want 0", stats.Points)
	}
	if err := guard.RemovePoint("a"); !errors.Is(err, impl.ErrPointNotFound) {
		t.Fatalf("second removal error = %v, want ErrPointNotFound", err)
	}
}

func TestSnapshotRestorePreservesFrustum(t *testing.T) {
	guard := newClipGuard(t, validCameraConfig())
	mustAddClipPoint(t, guard, "a", impl.Vec3{Z: 10}, 0)
	mustAddClipPoint(t, guard, "b", impl.Vec3{Z: 200}, 0)
	mustClassify(t, guard, "a")
	mustClassify(t, guard, "b")
	if err := guard.SetClipPlanes(2, 150); err != nil {
		t.Fatalf("SetClipPlanes failed: %v", err)
	}
	mustClassify(t, guard, "a")
	before := guard.Stats()
	data, err := guard.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	cfg := validCameraConfig()
	cfg.MaxPoints = 1
	restored := newClipGuard(t, cfg)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != guard.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), guard.Config())
	}
	if restored.Revision() != 1 {
		t.Fatalf("restored revision = %d, want 1", restored.Revision())
	}
	if restored.Stats() != before {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), before)
	}
	if last, ok := restored.LastPoint("a"); !ok || last.Verdict != impl.VerdictInside {
		t.Fatalf("restored LastPoint(a) = %+v/%v, want inside", last, ok)
	}
	batch := mustClassifyAll(t, restored)
	if len(batch) != 2 || batch[0].PointID != "a" || batch[1].PointID != "b" {
		t.Fatalf("restored batch = %+v, want [a b]", batch)
	}
	if err := restored.SetClipPlanes(3, 160); err != nil {
		t.Fatalf("SetClipPlanes after restore failed: %v", err)
	}
	if restored.Revision() != 2 {
		t.Fatalf("revision after restored change = %d, want 2", restored.Revision())
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	guard := newClipGuard(t, validCameraConfig())
	mustAddClipPoint(t, guard, "a", impl.Vec3{Z: 10}, 0)
	mustClassify(t, guard, "a")
	before := guard.Stats()
	if err := guard.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := guard.Restore([]byte("broken")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if guard.Config() != validCameraConfig() {
		t.Fatalf("config after bad restore = %+v", guard.Config())
	}
	if guard.Stats() != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", guard.Stats(), before)
	}
	if result := mustClassify(t, guard, "a"); result.Verdict != impl.VerdictInside {
		t.Fatalf("classify after bad restore = %v, want inside", result.Verdict)
	}
}

func TestConcurrentClassifyAllIsConsistent(t *testing.T) {
	guard := newClipGuard(t, validCameraConfig())
	mustAddClipPoint(t, guard, "a", impl.Vec3{Z: 10}, 0)
	mustAddClipPoint(t, guard, "b", impl.Vec3{X: 100, Z: 10}, 0)
	mustAddClipPoint(t, guard, "c", impl.Vec3{Z: 200}, 0)
	baseline := mustClassifyAll(t, guard)
	const workers = 32
	var wg sync.WaitGroup
	results := make(chan []impl.ClipResult, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			batch, err := guard.ClassifyAll()
			results <- batch
			errs <- err
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent ClassifyAll error = %v", err)
		}
	}
	for batch := range results {
		if len(batch) != len(baseline) {
			t.Fatalf("batch length = %d, want %d", len(batch), len(baseline))
		}
		for i := range baseline {
			if batch[i] != baseline[i] {
				t.Fatalf("batch[%d] = %+v, want %+v", i, batch[i], baseline[i])
			}
		}
	}
	stats := guard.Stats()
	if stats.Evaluated != int64(3+workers*len(baseline)) || stats.Inside != int64(1+workers) || stats.Culled != int64(2+2*workers) {
		t.Fatalf("stats = %+v, want %d evaluations with %d inside and %d culled", stats, 3+workers*len(baseline), 1+workers, 2+2*workers)
	}
}
