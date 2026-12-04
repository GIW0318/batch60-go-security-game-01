package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch60-go-safety-vuln-05"
)

func newResolver(maxComponents, maxIdentities int) *impl.ComponentIdentityResolver {
	return impl.NewComponentIdentityResolver(impl.ResolverConfig{
		MaxComponents: maxComponents,
		MaxIdentities: maxIdentities,
	})
}

func component(id, namespace, name, low, high string) impl.Component {
	return impl.Component{ID: id, Namespace: namespace, Name: name, VersionLow: low, VersionHigh: high}
}

func mustComponent(t *testing.T, r *impl.ComponentIdentityResolver, c impl.Component) impl.Identity {
	t.Helper()
	identity, err := r.AddComponent(c)
	if err != nil {
		t.Fatalf("AddComponent(%q) failed: %v", c.ID, err)
	}
	return identity
}

func TestAddComponentValidatesFields(t *testing.T) {
	r := newResolver(8, 8)
	if _, err := r.AddComponent(component(" ", "ns", "lib", "1.0.0", "1.0.0")); !errors.Is(err, impl.ErrInvalidComponent) {
		t.Fatalf("blank component id error = %v, want ErrInvalidComponent", err)
	}
	if _, err := r.AddComponent(component("c1", " ", "lib", "1.0.0", "1.0.0")); !errors.Is(err, impl.ErrInvalidComponent) {
		t.Fatalf("blank namespace error = %v, want ErrInvalidComponent", err)
	}
	if _, err := r.AddComponent(component("c1", "ns", " ", "1.0.0", "1.0.0")); !errors.Is(err, impl.ErrInvalidComponent) {
		t.Fatalf("blank name error = %v, want ErrInvalidComponent", err)
	}
	if _, err := r.AddComponent(component("c1", "ns", "lib", "bad", "1.0.0")); !errors.Is(err, impl.ErrInvalidVersion) {
		t.Fatalf("bad lower version error = %v, want ErrInvalidVersion", err)
	}
	if _, err := r.AddComponent(component("c1", "ns", "lib", "2.0.0", "1.0.0")); !errors.Is(err, impl.ErrInvalidComponent) {
		t.Fatalf("inverted range error = %v, want ErrInvalidComponent", err)
	}
	mustComponent(t, r, component("c1", "ns", "lib", "1.0.0", "1.0.0"))
	if _, err := r.AddComponent(component("c1", "ns", "other", "1.0.0", "1.0.0")); !errors.Is(err, impl.ErrComponentExists) {
		t.Fatalf("duplicate component id error = %v, want ErrComponentExists", err)
	}
}

func TestAddComponentHonorsComponentBudget(t *testing.T) {
	r := newResolver(1, 8)
	mustComponent(t, r, component("c1", "ns", "lib-a", "1.0.0", "1.0.0"))
	if _, err := r.AddComponent(component("c2", "ns", "lib-b", "1.0.0", "1.0.0")); !errors.Is(err, impl.ErrComponentBudget) {
		t.Fatalf("second component error = %v, want ErrComponentBudget", err)
	}
	if stats := r.Stats(); stats.Components != 1 || stats.Identities != 1 {
		t.Fatalf("stats at component budget = %+v, want one component and one identity", stats)
	}
}

func TestAddComponentHonorsIdentityBudget(t *testing.T) {
	r := newResolver(8, 1)
	mustComponent(t, r, component("c1", "ns", "lib-a", "1.0.0", "1.0.0"))
	if _, err := r.AddComponent(component("c2", "ns", "lib-b", "1.0.0", "1.0.0")); !errors.Is(err, impl.ErrIdentityBudget) {
		t.Fatalf("second identity error = %v, want ErrIdentityBudget", err)
	}
	if stats := r.Stats(); stats.Components != 1 || stats.Identities != 1 {
		t.Fatalf("stats at identity budget = %+v, want one component and one identity", stats)
	}
}

func TestFirstComponentCreatesCandidate(t *testing.T) {
	r := newResolver(8, 8)
	identity := mustComponent(t, r, component("c1", "ns-a", "lib", "1.0.0", "1.5.0"))
	if identity.ID == "" || identity.State != impl.IdentityCandidate || identity.Components != 1 {
		t.Fatalf("first identity = %+v, want a candidate with one component", identity)
	}
	if identity.Namespace != "ns-a" || identity.Name != "lib" || identity.VersionLow != "1.0.0" || identity.VersionHigh != "1.5.0" {
		t.Fatalf("first identity fields = %+v, want ns-a/lib 1.0.0-1.5.0", identity)
	}
	looked, ok := r.Lookup(identity.ID)
	if !ok || !reflect.DeepEqual(looked, identity) {
		t.Fatalf("Lookup = %+v/%v, want %+v", looked, ok, identity)
	}
	stats := r.Stats()
	if stats.Components != 1 || stats.Identities != 1 || stats.Candidate != 1 {
		t.Fatalf("stats = %+v, want one candidate identity", stats)
	}
}

func TestDuplicateComponentMerges(t *testing.T) {
	r := newResolver(8, 8)
	first := mustComponent(t, r, component("c1", "ns-a", "lib", "1.0.0", "1.0.0"))
	second := mustComponent(t, r, component("c2", "ns-a", "lib", "1.0.0", "1.0.0"))
	if second.ID != first.ID {
		t.Fatalf("duplicate identity = %q, want %q", second.ID, first.ID)
	}
	if second.State != impl.IdentityMerged || second.Components != 2 {
		t.Fatalf("merged identity = %+v, want merged with two components", second)
	}
	stats := r.Stats()
	if stats.Components != 2 || stats.Identities != 1 || stats.Merged != 1 || stats.Candidate != 0 {
		t.Fatalf("stats after duplicate = %+v, want two components in one merged identity", stats)
	}
}

func TestOverlappingIntervalsMergeAndUnionRange(t *testing.T) {
	r := newResolver(8, 8)
	first := mustComponent(t, r, component("c1", "ns-a", "lib", "1.0.0", "2.0.0"))
	second := mustComponent(t, r, component("c2", "ns-a", "lib", "1.5.0", "3.0.0"))
	if second.ID != first.ID {
		t.Fatalf("overlapping identity = %q, want %q", second.ID, first.ID)
	}
	if second.State != impl.IdentityMerged || second.Components != 2 {
		t.Fatalf("union identity = %+v, want merged with two components", second)
	}
	if second.VersionLow != "1.0.0" || second.VersionHigh != "3.0.0" {
		t.Fatalf("union range = %s-%s, want 1.0.0-3.0.0", second.VersionLow, second.VersionHigh)
	}
}

func TestDisjointIntervalsCreateSeparateIdentities(t *testing.T) {
	r := newResolver(8, 8)
	first := mustComponent(t, r, component("c1", "ns-a", "lib", "1.0.0", "1.5.0"))
	second := mustComponent(t, r, component("c2", "ns-a", "lib", "2.0.0", "2.5.0"))
	if second.ID == first.ID {
		t.Fatalf("disjoint ranges merged into %q", first.ID)
	}
	if first.State != impl.IdentityCandidate || second.State != impl.IdentityCandidate {
		t.Fatalf("disjoint states = %q/%q, want both candidate", first.State, second.State)
	}
	if first.Components != 1 || second.Components != 1 {
		t.Fatalf("disjoint counts = %d/%d, want one each", first.Components, second.Components)
	}
	if stats := r.Stats(); stats.Identities != 2 || stats.Candidate != 2 {
		t.Fatalf("stats after disjoint ranges = %+v, want two candidates", stats)
	}
}

func TestDifferentNamesStaySeparate(t *testing.T) {
	r := newResolver(8, 8)
	first := mustComponent(t, r, component("c1", "ns-a", "lib-a", "1.0.0", "1.0.0"))
	second := mustComponent(t, r, component("c2", "ns-a", "lib-b", "1.0.0", "1.0.0"))
	if second.ID == first.ID {
		t.Fatalf("different names merged into %q", first.ID)
	}
	if stats := r.Stats(); stats.Components != 2 || stats.Identities != 2 {
		t.Fatalf("stats after different names = %+v, want two identities", stats)
	}
}

func TestRemoveComponentUpdatesIdentity(t *testing.T) {
	r := newResolver(8, 8)
	first := mustComponent(t, r, component("c1", "ns-a", "lib", "1.0.0", "2.0.0"))
	mustComponent(t, r, component("c2", "ns-a", "lib", "1.5.0", "3.0.0"))
	if err := r.RemoveComponent("c2"); err != nil {
		t.Fatalf("RemoveComponent(c2) failed: %v", err)
	}
	remaining, ok := r.Lookup(first.ID)
	if !ok || remaining.State != impl.IdentityCandidate || remaining.Components != 1 {
		t.Fatalf("identity after removal = %+v/%v, want a candidate with one component", remaining, ok)
	}
	if err := r.RemoveComponent("ghost"); !errors.Is(err, impl.ErrComponentNotFound) {
		t.Fatalf("unknown component removal error = %v, want ErrComponentNotFound", err)
	}
	if err := r.RemoveComponent("c1"); err != nil {
		t.Fatalf("RemoveComponent(c1) failed: %v", err)
	}
	if _, ok := r.Lookup(first.ID); ok {
		t.Fatal("identity still exists after its last component was removed")
	}
	stats := r.Stats()
	if stats.Components != 0 || stats.Identities != 0 || stats.Removed != 2 {
		t.Fatalf("stats after removals = %+v, want no components and two removals", stats)
	}
}

func TestDistinguishClosesAutomaticMerge(t *testing.T) {
	r := newResolver(8, 8)
	first := mustComponent(t, r, component("c1", "ns-a", "lib", "1.0.0", "2.0.0"))
	mustComponent(t, r, component("c2", "ns-a", "lib", "1.0.0", "2.0.0"))
	if err := r.Distinguish(first.ID); err != nil {
		t.Fatalf("Distinguish failed: %v", err)
	}
	second := mustComponent(t, r, component("c3", "ns-a", "lib", "1.0.0", "2.0.0"))
	if second.ID == first.ID {
		t.Fatalf("distinguished identity merged again into %q", first.ID)
	}
	old, ok := r.Lookup(first.ID)
	if !ok || old.State != impl.IdentityDistinguished || old.Components != 2 {
		t.Fatalf("distinguished identity = %+v/%v, want distinguished with two components", old, ok)
	}
	if second.State != impl.IdentityCandidate || second.Components != 1 {
		t.Fatalf("new identity = %+v, want a candidate with one component", second)
	}
	stats := r.Stats()
	if stats.Identities != 2 || stats.Distinguished != 1 || stats.Candidate != 1 || stats.Merged != 0 {
		t.Fatalf("stats after distinguish = %+v, want one distinguished and one candidate", stats)
	}
}

func TestDistinguishErrors(t *testing.T) {
	r := newResolver(8, 8)
	if err := r.Distinguish(" "); !errors.Is(err, impl.ErrInvalidComponent) {
		t.Fatalf("blank identity error = %v, want ErrInvalidComponent", err)
	}
	if err := r.Distinguish("identity-ghost"); !errors.Is(err, impl.ErrIdentityNotFound) {
		t.Fatalf("unknown identity error = %v, want ErrIdentityNotFound", err)
	}
}

func TestCompareVersionsOrder(t *testing.T) {
	r := newResolver(8, 8)
	cases := []struct {
		a, b string
		want int
	}{
		{"1.2", "1.10", -1},
		{"1.10", "1.2", 1},
		{"1.2", "1.2.0", 0},
		{"1.2.3.4", "1.2.3", 1},
		{"2.0.0", "1.99.99", 1},
	}
	for _, tc := range cases {
		got, err := r.CompareVersions(tc.a, tc.b)
		if err != nil {
			t.Fatalf("CompareVersions(%q, %q) failed: %v", tc.a, tc.b, err)
		}
		if got != tc.want {
			t.Fatalf("CompareVersions(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
	if _, err := r.CompareVersions("1..2", "1.2"); !errors.Is(err, impl.ErrInvalidVersion) {
		t.Fatalf("invalid version error = %v, want ErrInvalidVersion", err)
	}
}

func TestConcurrentIdenticalComponentsMergeOnce(t *testing.T) {
	r := newResolver(64, 8)
	const workers = 24
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	ids := make(chan string, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			identity, err := r.AddComponent(component(
				"c-"+string(rune('a'+n%26)),
				"ns-a",
				"lib",
				"1.0.0",
				"2.0.0",
			))
			if err != nil {
				errs <- err
				return
			}
			ids <- identity.ID
		}(i)
	}
	wg.Wait()
	close(errs)
	close(ids)
	for err := range errs {
		t.Fatalf("concurrent component error = %v, want nil", err)
	}
	first := ""
	for id := range ids {
		if first == "" {
			first = id
		}
		if id != first {
			t.Fatalf("concurrent identities diverged: %q vs %q", id, first)
		}
	}
	identity, ok := r.Lookup(first)
	if !ok || identity.Components != workers || identity.State != impl.IdentityMerged {
		t.Fatalf("merged identity = %+v/%v, want %d components", identity, ok, workers)
	}
	stats := r.Stats()
	if stats.Components != workers || stats.Identities != 1 {
		t.Fatalf("stats after concurrent adds = %+v, want %d components in one identity", stats, workers)
	}
}

func TestSnapshotRestorePreservesIdentities(t *testing.T) {
	r := newResolver(8, 8)
	first := mustComponent(t, r, component("c1", "ns-a", "lib", "1.0.0", "2.0.0"))
	mustComponent(t, r, component("c2", "ns-a", "lib", "1.5.0", "3.0.0"))
	other := mustComponent(t, r, component("c3", "ns-a", "util", "1.0.0", "1.0.0"))
	if err := r.Distinguish(other.ID); err != nil {
		t.Fatalf("Distinguish failed: %v", err)
	}
	data, err := r.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newResolver(8, 8)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if !reflect.DeepEqual(r.Identities(), restored.Identities()) {
		t.Fatalf("restored identities = %+v, want %+v", restored.Identities(), r.Identities())
	}
	if !reflect.DeepEqual(r.Components(), restored.Components()) {
		t.Fatalf("restored components = %+v, want %+v", restored.Components(), r.Components())
	}
	if r.Stats() != restored.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), r.Stats())
	}
	merged := mustComponent(t, restored, component("c4", "ns-a", "lib", "1.0.0", "2.0.0"))
	if merged.ID != first.ID || merged.Components != 3 || merged.State != impl.IdentityMerged {
		t.Fatalf("merge after restore = %+v, want %q with three components", merged, first.ID)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	r := newResolver(8, 8)
	first := mustComponent(t, r, component("c1", "ns-a", "lib", "1.0.0", "2.0.0"))
	mustComponent(t, r, component("c2", "ns-a", "lib", "1.0.0", "2.0.0"))
	before := r.Stats()
	if err := r.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := r.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if after := r.Stats(); after != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", after, before)
	}
	identity, ok := r.Lookup(first.ID)
	if !ok || identity.Components != 2 {
		t.Fatalf("identity after bad restore = %+v/%v, want two components", identity, ok)
	}
}
