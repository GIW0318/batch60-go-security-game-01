package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	impl "gsb/batch60-go-game-dev-02"
)

func newLedger(t *testing.T, cfg impl.Config) *impl.ArchetypeMigrationLedger {
	t.Helper()
	l, err := impl.NewArchetypeMigrationLedger(cfg)
	if err != nil {
		t.Fatalf("NewArchetypeMigrationLedger(%+v) failed: %v", cfg, err)
	}
	return l
}

func mustSpawn(t *testing.T, l *impl.ArchetypeMigrationLedger, components []impl.Component) impl.EntityHandle {
	t.Helper()
	handle, err := l.Spawn(components)
	if err != nil {
		t.Fatalf("Spawn(%+v) failed: %v", components, err)
	}
	return handle
}

func TestNewValidatesConfig(t *testing.T) {
	if _, err := impl.NewArchetypeMigrationLedger(impl.Config{MaxEntities: 0, MaxComponentsPerEntity: 4}); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("zero entity bound error = %v, want ErrInvalidConfig", err)
	}
	if _, err := impl.NewArchetypeMigrationLedger(impl.Config{MaxEntities: 4, MaxComponentsPerEntity: 0}); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("zero component bound error = %v, want ErrInvalidConfig", err)
	}
	l := newLedger(t, impl.Config{MaxEntities: 8, MaxComponentsPerEntity: 4})
	if l.Config().MaxEntities != 8 || l.Config().MaxComponentsPerEntity != 4 {
		t.Fatalf("Config = %+v, want the submitted bounds", l.Config())
	}
	handle := mustSpawn(t, l, nil)
	if handle.ID == 0 || handle.Gen != 1 {
		t.Fatalf("first handle = %+v, want a nonzero id at generation 1", handle)
	}
}

func TestSpawnValidatesComponents(t *testing.T) {
	l := newLedger(t, impl.Config{MaxEntities: 8, MaxComponentsPerEntity: 2})
	if _, err := l.Spawn([]impl.Component{{Name: "hp", Value: 1}, {Name: "hp", Value: 2}}); !errors.Is(err, impl.ErrInvalidComponent) {
		t.Fatalf("duplicate component error = %v, want ErrInvalidComponent", err)
	}
	if _, err := l.Spawn([]impl.Component{{Name: " ", Value: 1}}); !errors.Is(err, impl.ErrInvalidComponent) {
		t.Fatalf("blank component error = %v, want ErrInvalidComponent", err)
	}
	if _, err := l.Spawn([]impl.Component{{Name: "a"}, {Name: "b"}, {Name: "c"}}); !errors.Is(err, impl.ErrComponentBudget) {
		t.Fatalf("component budget error = %v, want ErrComponentBudget", err)
	}
	if stats := l.Stats(); stats.Entities != 0 || stats.Rejected != 3 {
		t.Fatalf("stats = %+v, want zero entities and three rejections", stats)
	}
}

func TestSpawnRespectsEntityBudget(t *testing.T) {
	l := newLedger(t, impl.Config{MaxEntities: 1, MaxComponentsPerEntity: 2})
	mustSpawn(t, l, nil)
	if _, err := l.Spawn(nil); !errors.Is(err, impl.ErrEntityBudget) {
		t.Fatalf("entity budget error = %v, want ErrEntityBudget", err)
	}
	if stats := l.Stats(); stats.Entities != 1 || stats.HandlesIssued != 1 || stats.Rejected != 1 {
		t.Fatalf("stats = %+v, want one entity, one handle and one rejection", stats)
	}
}

func TestDespawnInvalidatesHandle(t *testing.T) {
	l := newLedger(t, impl.Config{MaxEntities: 8, MaxComponentsPerEntity: 2})
	handle := mustSpawn(t, l, []impl.Component{{Name: "hp", Value: 10}})
	if err := l.Despawn(handle); err != nil {
		t.Fatalf("Despawn failed: %v", err)
	}
	if _, ok := l.Entity(handle); ok {
		t.Fatal("despawned entity is still visible")
	}
	if count := l.ArchetypeCount("hp"); count != 0 {
		t.Fatalf("archetype count = %d, want 0", count)
	}
	if err := l.Despawn(handle); !errors.Is(err, impl.ErrHandleStale) {
		t.Fatalf("second despawn error = %v, want ErrHandleStale", err)
	}
	if err := l.Despawn(impl.EntityHandle{ID: 99, Gen: 1}); !errors.Is(err, impl.ErrHandleStale) {
		t.Fatalf("unknown despawn error = %v, want ErrHandleStale", err)
	}
	if stats := l.Stats(); stats.Entities != 0 || stats.Rejected != 2 {
		t.Fatalf("stats = %+v, want zero entities and two rejections", stats)
	}
}

func TestAddComponentReturnsNewHandle(t *testing.T) {
	l := newLedger(t, impl.Config{MaxEntities: 8, MaxComponentsPerEntity: 4})
	handle := mustSpawn(t, l, []impl.Component{{Name: "hp", Value: 10}})
	next, err := l.AddComponent(handle, impl.Component{Name: "mp", Value: 5})
	if err != nil {
		t.Fatalf("AddComponent failed: %v", err)
	}
	if next.ID != handle.ID || next.Gen != handle.Gen+1 {
		t.Fatalf("new handle = %+v, want the same id with generation %d", next, handle.Gen+1)
	}
	if key, ok := l.ArchetypeOf(next); !ok || key != "hp|mp" {
		t.Fatalf("archetype = %q/%v, want hp|mp", key, ok)
	}
	hp, ok := l.Component(next, "hp")
	if !ok || hp.Value != 10 {
		t.Fatalf("hp = %+v/%v, want value 10", hp, ok)
	}
	mp, ok := l.Component(next, "mp")
	if !ok || mp.Value != 5 {
		t.Fatalf("mp = %+v/%v, want value 5", mp, ok)
	}
	view, ok := l.Entity(next)
	if !ok || len(view.Components) != 2 || view.Components[0].Name != "hp" || view.Components[1].Name != "mp" {
		t.Fatalf("view = %+v/%v, want two sorted components", view, ok)
	}
}

func TestAddComponentErrorsKeepState(t *testing.T) {
	l := newLedger(t, impl.Config{MaxEntities: 8, MaxComponentsPerEntity: 1})
	handle := mustSpawn(t, l, []impl.Component{{Name: "hp", Value: 10}})
	if err := l.Despawn(impl.EntityHandle{ID: 99, Gen: 1}); !errors.Is(err, impl.ErrHandleStale) {
		t.Fatalf("unknown handle error = %v, want ErrHandleStale", err)
	}
	if _, err := l.AddComponent(handle, impl.Component{Name: "hp", Value: 11}); !errors.Is(err, impl.ErrComponentExists) {
		t.Fatalf("duplicate component error = %v, want ErrComponentExists", err)
	}
	if _, err := l.AddComponent(handle, impl.Component{Name: "mp", Value: 5}); !errors.Is(err, impl.ErrComponentBudget) {
		t.Fatalf("component budget error = %v, want ErrComponentBudget", err)
	}
	view, ok := l.Entity(handle)
	if !ok || view.Handle.Gen != 1 || view.Archetype != "hp" {
		t.Fatalf("entity after rejected adds = %+v/%v, want unchanged generation 1", view, ok)
	}
}

func TestRemoveComponentDropsValue(t *testing.T) {
	l := newLedger(t, impl.Config{MaxEntities: 8, MaxComponentsPerEntity: 4})
	handle := mustSpawn(t, l, []impl.Component{{Name: "hp", Value: 10}, {Name: "mp", Value: 5}})
	next, err := l.RemoveComponent(handle, "mp")
	if err != nil {
		t.Fatalf("RemoveComponent failed: %v", err)
	}
	if next.Gen != handle.Gen+1 {
		t.Fatalf("new generation = %d, want %d", next.Gen, handle.Gen+1)
	}
	if _, ok := l.Component(next, "mp"); ok {
		t.Fatal("removed component is still visible")
	}
	if hp, ok := l.Component(next, "hp"); !ok || hp.Value != 10 {
		t.Fatalf("hp = %+v/%v, want value 10", hp, ok)
	}
	if key, ok := l.ArchetypeOf(next); !ok || key != "hp" {
		t.Fatalf("archetype = %q/%v, want hp", key, ok)
	}
	if _, err := l.RemoveComponent(next, "mp"); !errors.Is(err, impl.ErrComponentMissing) {
		t.Fatalf("second remove error = %v, want ErrComponentMissing", err)
	}
}

func TestMigrateReplacesArchetypeAtomically(t *testing.T) {
	l := newLedger(t, impl.Config{MaxEntities: 8, MaxComponentsPerEntity: 4})
	handle := mustSpawn(t, l, []impl.Component{{Name: "a", Value: 1}, {Name: "b", Value: 2}})
	next, err := l.Migrate(handle, []string{"b", "c"})
	if err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}
	if next.Gen != handle.Gen+1 {
		t.Fatalf("new generation = %d, want %d", next.Gen, handle.Gen+1)
	}
	if b, ok := l.Component(next, "b"); !ok || b.Value != 2 {
		t.Fatalf("shared component = %+v/%v, want value 2", b, ok)
	}
	if c, ok := l.Component(next, "c"); !ok || c.Value != 0 {
		t.Fatalf("new component = %+v/%v, want zero value", c, ok)
	}
	if _, ok := l.Component(next, "a"); ok {
		t.Fatal("dropped component is still visible")
	}
	if key, ok := l.ArchetypeOf(next); !ok || key != "b|c" {
		t.Fatalf("archetype = %q/%v, want b|c", key, ok)
	}
	if count := l.ArchetypeCount("a|b"); count != 0 {
		t.Fatalf("source archetype count = %d, want 0", count)
	}
	if count := l.ArchetypeCount("b|c"); count != 1 {
		t.Fatalf("target archetype count = %d, want 1", count)
	}
}

func TestMigrateRejectsInvalidTarget(t *testing.T) {
	l := newLedger(t, impl.Config{MaxEntities: 8, MaxComponentsPerEntity: 2})
	handle := mustSpawn(t, l, []impl.Component{{Name: "a", Value: 1}})
	if _, err := l.Migrate(handle, []string{"b", "b"}); !errors.Is(err, impl.ErrInvalidComponent) {
		t.Fatalf("duplicate target error = %v, want ErrInvalidComponent", err)
	}
	if _, err := l.Migrate(handle, []string{" "}); !errors.Is(err, impl.ErrInvalidComponent) {
		t.Fatalf("blank target error = %v, want ErrInvalidComponent", err)
	}
	if _, err := l.Migrate(handle, []string{"b", "c", "d"}); !errors.Is(err, impl.ErrInvalidComponent) {
		t.Fatalf("oversized target error = %v, want ErrInvalidComponent", err)
	}
	view, ok := l.Entity(handle)
	if !ok || view.Handle.Gen != 1 || view.Archetype != "a" {
		t.Fatalf("entity after rejected migrations = %+v/%v, want unchanged generation 1", view, ok)
	}
	if count := l.ArchetypeCount("a"); count != 1 {
		t.Fatalf("source count = %d, want 1", count)
	}
}

func TestMigrateToEmptyArchetype(t *testing.T) {
	l := newLedger(t, impl.Config{MaxEntities: 8, MaxComponentsPerEntity: 4})
	handle := mustSpawn(t, l, []impl.Component{{Name: "a", Value: 1}})
	next, err := l.Migrate(handle, nil)
	if err != nil {
		t.Fatalf("empty migration failed: %v", err)
	}
	if key, ok := l.ArchetypeOf(next); !ok || key != "" {
		t.Fatalf("archetype = %q/%v, want the empty key", key, ok)
	}
	if count := l.ArchetypeCount(""); count != 1 {
		t.Fatalf("empty archetype count = %d, want 1", count)
	}
	if _, ok := l.Component(next, "a"); ok {
		t.Fatal("empty migration kept a component")
	}
}

func TestArchetypeCountsFollowMoves(t *testing.T) {
	l := newLedger(t, impl.Config{MaxEntities: 8, MaxComponentsPerEntity: 4})
	first := mustSpawn(t, l, []impl.Component{{Name: "a", Value: 1}})
	second := mustSpawn(t, l, []impl.Component{{Name: "a", Value: 2}})
	third := mustSpawn(t, l, []impl.Component{{Name: "b", Value: 3}})
	if count := l.ArchetypeCount("a"); count != 2 {
		t.Fatalf("initial a count = %d, want 2", count)
	}
	if _, err := l.Migrate(first, []string{"b"}); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}
	if err := l.Despawn(second); err != nil {
		t.Fatalf("Despawn failed: %v", err)
	}
	if count := l.ArchetypeCount("a"); count != 0 {
		t.Fatalf("a count = %d, want 0", count)
	}
	if count := l.ArchetypeCount("b"); count != 2 {
		t.Fatalf("b count = %d, want 2", count)
	}
	if view, ok := l.Entity(third); !ok || view.Archetype != "b" {
		t.Fatalf("third entity = %+v/%v, want archetype b", view, ok)
	}
	if stats := l.Stats(); stats.Entities != 2 {
		t.Fatalf("entity count = %d, want 2", stats.Entities)
	}
}

func TestConcurrentMigrateHasSingleWinner(t *testing.T) {
	l := newLedger(t, impl.Config{MaxEntities: 8, MaxComponentsPerEntity: 4})
	handle := mustSpawn(t, l, []impl.Component{{Name: "a", Value: 1}})
	const workers = 16
	var wg sync.WaitGroup
	results := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := l.Migrate(handle, []string{"b"})
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	accepted := 0
	for err := range results {
		switch {
		case err == nil:
			accepted++
		case errors.Is(err, impl.ErrHandleStale):
		default:
			t.Fatalf("unexpected concurrent migration error = %v", err)
		}
	}
	if accepted != 1 {
		t.Fatalf("accepted migrations = %d, want 1", accepted)
	}
	if count := l.ArchetypeCount("a"); count != 0 {
		t.Fatalf("source count = %d, want 0", count)
	}
	if count := l.ArchetypeCount("b"); count != 1 {
		t.Fatalf("target count = %d, want 1", count)
	}
	if stats := l.Stats(); stats.Migrations != 1 || stats.Entities != 1 {
		t.Fatalf("stats = %+v, want one migration and one entity", stats)
	}
}

func TestConcurrentSpawnsKeepArchetypeCounts(t *testing.T) {
	l := newLedger(t, impl.Config{MaxEntities: 64, MaxComponentsPerEntity: 4})
	const workers = 16
	var wg sync.WaitGroup
	handles := make(chan impl.EntityHandle, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			handle, err := l.Spawn([]impl.Component{{Name: fmt.Sprintf("c%d", n)}})
			if err != nil {
				errs <- err
				return
			}
			handles <- handle
		}(i)
	}
	wg.Wait()
	close(handles)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent spawn error = %v", err)
	}
	seen := make(map[impl.EntityHandle]bool)
	for handle := range handles {
		seen[handle] = true
	}
	if len(seen) != workers {
		t.Fatalf("unique handles = %d, want %d", len(seen), workers)
	}
	total := 0
	for i := 0; i < workers; i++ {
		total += l.ArchetypeCount(fmt.Sprintf("c%d", i))
	}
	if total != workers {
		t.Fatalf("summed archetype counts = %d, want %d", total, workers)
	}
	if stats := l.Stats(); stats.Entities != workers || stats.HandlesIssued != workers {
		t.Fatalf("stats = %+v, want %d entities and handles", stats, workers)
	}
}

func TestStatsCountMutations(t *testing.T) {
	l := newLedger(t, impl.Config{MaxEntities: 8, MaxComponentsPerEntity: 4})
	first := mustSpawn(t, l, []impl.Component{{Name: "a", Value: 1}})
	second := mustSpawn(t, l, []impl.Component{{Name: "b", Value: 2}})
	first, err := l.AddComponent(first, impl.Component{Name: "b", Value: 3})
	if err != nil {
		t.Fatalf("AddComponent failed: %v", err)
	}
	first, err = l.RemoveComponent(first, "a")
	if err != nil {
		t.Fatalf("RemoveComponent failed: %v", err)
	}
	_, err = l.Migrate(second, []string{"a"})
	if err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}
	if err := l.Despawn(first); err != nil {
		t.Fatalf("Despawn failed: %v", err)
	}
	if _, err := l.Spawn([]impl.Component{{Name: "x"}, {Name: "x"}}); !errors.Is(err, impl.ErrInvalidComponent) {
		t.Fatalf("duplicate spawn error = %v, want ErrInvalidComponent", err)
	}
	if err := l.Despawn(first); !errors.Is(err, impl.ErrHandleStale) {
		t.Fatalf("stale despawn error = %v, want ErrHandleStale", err)
	}
	if _, err := l.RemoveComponent(second, "ghost"); !errors.Is(err, impl.ErrComponentMissing) {
		t.Fatalf("missing component error = %v, want ErrComponentMissing", err)
	}
	stats := l.Stats()
	if stats.Entities != 1 || stats.Migrations != 1 || stats.ComponentAdds != 1 || stats.ComponentRemoves != 1 || stats.Rejected != 3 || stats.HandlesIssued != 5 {
		t.Fatalf("stats = %+v, want entities 1, migrations 1, adds 1, removes 1, rejections 3, handles 5", stats)
	}
}

func TestSnapshotRestorePreservesLedger(t *testing.T) {
	l := newLedger(t, impl.Config{MaxEntities: 8, MaxComponentsPerEntity: 4})
	first := mustSpawn(t, l, []impl.Component{{Name: "a", Value: 1}, {Name: "b", Value: 2}})
	second := mustSpawn(t, l, []impl.Component{{Name: "a", Value: 3}})
	first, err := l.Migrate(first, []string{"b", "c"})
	if err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}
	if err := l.Despawn(second); err != nil {
		t.Fatalf("Despawn failed: %v", err)
	}
	before := l.Stats()
	data, err := l.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newLedger(t, impl.Config{MaxEntities: 2, MaxComponentsPerEntity: 1})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != l.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), l.Config())
	}
	if restored.Stats() != before {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), before)
	}
	if count := restored.ArchetypeCount("b|c"); count != 1 {
		t.Fatalf("restored archetype count = %d, want 1", count)
	}
	view, ok := restored.Entity(first)
	if !ok || view.Archetype != "b|c" || view.Handle.Gen != 2 {
		t.Fatalf("restored entity = %+v/%v, want generation 2 in b|c", view, ok)
	}
	if b, ok := restored.Component(first, "b"); !ok || b.Value != 2 {
		t.Fatalf("restored component = %+v/%v, want value 2", b, ok)
	}
	if err := restored.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := restored.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if after := restored.Stats(); after != before {
		t.Fatalf("stats after rejected restore = %+v, want %+v", after, before)
	}
}
