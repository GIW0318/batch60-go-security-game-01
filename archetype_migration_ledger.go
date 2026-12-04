package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

// Errors reported while spawning entities and while moving them between
// archetypes.
var (
	ErrInvalidConfig    = errors.New("invalid ledger config")
	ErrInvalidComponent = errors.New("invalid component set")
	ErrComponentBudget  = errors.New("component budget exhausted")
	ErrEntityBudget     = errors.New("entity budget exhausted")
	ErrHandleStale      = errors.New("entity handle stale")
	ErrComponentExists  = errors.New("component already present")
	ErrComponentMissing = errors.New("component missing")
	ErrBadSnapshot      = errors.New("malformed archetype ledger snapshot")
)

// Config carries the entity and per-entity component bounds. Both must be
// positive.
type Config struct {
	MaxEntities            int
	MaxComponentsPerEntity int
}

// EntityHandle is the generation-checked reference to one live entity.
type EntityHandle struct {
	ID  uint64
	Gen uint32
}

// Component is one named component value.
type Component struct {
	Name  string
	Value int64
}

// EntityView is a read-only snapshot of one entity.
type EntityView struct {
	Handle     EntityHandle
	Archetype  string
	Components []Component
}

// LedgerStats reports entity, archetype and mutation counters.
type LedgerStats struct {
	Entities         int
	Archetypes       int
	Migrations       int
	ComponentAdds    int
	ComponentRemoves int
	Rejected         int
	HandlesIssued    int64
}

// entity is the mutable internal record behind one live entity.
type entity struct {
	id         uint64
	gen        uint32
	archetype  string
	components map[string]int64
}

const (
	snapshotMagic   = "gsb/batch60-go-game-dev-02/archetype-migration-ledger"
	snapshotVersion = 1
)

// snapshotFile is the versioned, self-describing serialization envelope.
type snapshotFile struct {
	Magic    string           `json:"magic"`
	Version  int              `json:"version"`
	Config   Config           `json:"config"`
	NextID   uint64           `json:"next_id"`
	Counts   map[string]int   `json:"counts"`
	Stats    LedgerStats      `json:"stats"`
	Entities []snapshotEntity `json:"entities"`
}

type snapshotEntity struct {
	ID         uint64      `json:"id"`
	Gen        uint32      `json:"gen"`
	Archetype  string      `json:"archetype"`
	Components []Component `json:"components"`
}

// ArchetypeMigrationLedger owns live entities, their component sets, the
// per-archetype counts and the handle generations.
type ArchetypeMigrationLedger struct {
	cfg      Config
	mu       sync.Mutex
	nextID   uint64
	entities map[uint64]*entity
	counts   map[string]int
	stats    LedgerStats
}

// NewArchetypeMigrationLedger validates the configuration and builds an empty
// ledger.
func NewArchetypeMigrationLedger(cfg Config) (*ArchetypeMigrationLedger, error) {
	if cfg.MaxEntities <= 0 || cfg.MaxComponentsPerEntity <= 0 {
		return nil, ErrInvalidConfig
	}
	return &ArchetypeMigrationLedger{
		cfg:      cfg,
		nextID:   1,
		entities: make(map[uint64]*entity),
		counts:   make(map[string]int),
	}, nil
}

// Config returns the active configuration.
func (l *ArchetypeMigrationLedger) Config() Config {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.cfg
}

// archetypeKey returns the canonical archetype key for a component name set:
// names sorted ascending and joined with '|'; the empty set maps to "".
func archetypeKey(names []string) string {
	if len(names) == 0 {
		return ""
	}
	sorted := append([]string(nil), names...)
	sort.Strings(sorted)
	return strings.Join(sorted, "|")
}

// sortedComponentNames returns the component map keys in ascending order.
func sortedComponentNames(components map[string]int64) []string {
	names := make([]string, 0, len(components))
	for name := range components {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// isBlankName reports whether a component name is empty or whitespace only.
func isBlankName(name string) bool {
	return strings.TrimSpace(name) == ""
}

// adjustCount applies a delta to one archetype count and drops keys that fall
// back to zero so ArchetypeCount only reports archetypes currently in use.
// The caller must hold l.mu.
func (l *ArchetypeMigrationLedger) adjustCount(key string, delta int) {
	l.counts[key] += delta
	if l.counts[key] <= 0 {
		delete(l.counts, key)
	}
}

// currentEntity resolves a handle to the live entity only when the handle
// carries the entity's latest generation. The caller must hold l.mu.
func (l *ArchetypeMigrationLedger) currentEntity(handle EntityHandle) (*entity, error) {
	ent, ok := l.entities[handle.ID]
	if !ok || ent.gen != handle.Gen {
		return nil, ErrHandleStale
	}
	return ent, nil
}

// reject records one failed mutating call.
func (l *ArchetypeMigrationLedger) reject() {
	l.stats.Rejected++
}

// Spawn creates one entity with the given component set. Validation and the
// entity/sequence assignment happen before any state is published, so a
// rejected spawn leaves the entity sequence untouched.
func (l *ArchetypeMigrationLedger) Spawn(components []Component) (EntityHandle, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	seen := make(map[string]struct{}, len(components))
	for _, comp := range components {
		if isBlankName(comp.Name) {
			l.reject()
			return EntityHandle{}, ErrInvalidComponent
		}
		if _, duplicate := seen[comp.Name]; duplicate {
			l.reject()
			return EntityHandle{}, ErrInvalidComponent
		}
		seen[comp.Name] = struct{}{}
	}
	if len(components) > l.cfg.MaxComponentsPerEntity {
		l.reject()
		return EntityHandle{}, ErrComponentBudget
	}
	if len(l.entities) >= l.cfg.MaxEntities {
		l.reject()
		return EntityHandle{}, ErrEntityBudget
	}

	id := l.nextID
	l.nextID++

	values := make(map[string]int64, len(components))
	names := make([]string, 0, len(components))
	for _, comp := range components {
		values[comp.Name] = comp.Value
		names = append(names, comp.Name)
	}
	ent := &entity{
		id:         id,
		gen:        1,
		archetype:  archetypeKey(names),
		components: values,
	}
	l.entities[id] = ent
	l.adjustCount(ent.archetype, 1)
	l.stats.HandlesIssued++

	return EntityHandle{ID: id, Gen: ent.gen}, nil
}

// Despawn removes one entity and invalidates its handle.
func (l *ArchetypeMigrationLedger) Despawn(handle EntityHandle) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	ent, err := l.currentEntity(handle)
	if err != nil {
		l.reject()
		return err
	}
	delete(l.entities, ent.id)
	l.adjustCount(ent.archetype, -1)
	return nil
}

// AddComponent adds one component and returns the new entity handle.
func (l *ArchetypeMigrationLedger) AddComponent(handle EntityHandle, comp Component) (EntityHandle, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	ent, err := l.currentEntity(handle)
	if err != nil {
		l.reject()
		return EntityHandle{}, err
	}
	if isBlankName(comp.Name) {
		l.reject()
		return EntityHandle{}, ErrInvalidComponent
	}
	if _, exists := ent.components[comp.Name]; exists {
		l.reject()
		return EntityHandle{}, ErrComponentExists
	}
	if len(ent.components) >= l.cfg.MaxComponentsPerEntity {
		l.reject()
		return EntityHandle{}, ErrComponentBudget
	}

	oldKey := ent.archetype
	ent.components[comp.Name] = comp.Value
	newKey := archetypeKey(sortedComponentNames(ent.components))
	l.adjustCount(oldKey, -1)
	l.adjustCount(newKey, 1)
	ent.archetype = newKey
	ent.gen++
	l.stats.ComponentAdds++
	l.stats.HandlesIssued++

	return EntityHandle{ID: ent.id, Gen: ent.gen}, nil
}

// RemoveComponent removes one component and returns the new entity handle.
// Component existence is checked against the entity record before the handle
// generation is compared, matching the documented error priority; a stale
// handle can never reach the commit step.
func (l *ArchetypeMigrationLedger) RemoveComponent(handle EntityHandle, name string) (EntityHandle, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	ent, ok := l.entities[handle.ID]
	if !ok {
		l.reject()
		return EntityHandle{}, ErrHandleStale
	}
	if _, exists := ent.components[name]; !exists {
		l.reject()
		return EntityHandle{}, ErrComponentMissing
	}
	if ent.gen != handle.Gen {
		l.reject()
		return EntityHandle{}, ErrHandleStale
	}

	oldKey := ent.archetype
	delete(ent.components, name)
	newKey := archetypeKey(sortedComponentNames(ent.components))
	l.adjustCount(oldKey, -1)
	l.adjustCount(newKey, 1)
	ent.archetype = newKey
	ent.gen++
	l.stats.ComponentRemoves++
	l.stats.HandlesIssued++

	return EntityHandle{ID: ent.id, Gen: ent.gen}, nil
}

// Migrate replaces the component set with the target component names and
// returns the new entity handle. The target set is fully validated before
// any entity, handle or count is changed; the component swap, both archetype
// count updates and the generation bump form one locked commit.
func (l *ArchetypeMigrationLedger) Migrate(handle EntityHandle, target []string) (EntityHandle, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	seen := make(map[string]struct{}, len(target))
	for _, name := range target {
		if isBlankName(name) {
			l.reject()
			return EntityHandle{}, ErrInvalidComponent
		}
		if _, duplicate := seen[name]; duplicate {
			l.reject()
			return EntityHandle{}, ErrInvalidComponent
		}
		seen[name] = struct{}{}
	}
	if len(target) > l.cfg.MaxComponentsPerEntity {
		l.reject()
		return EntityHandle{}, ErrInvalidComponent
	}

	ent, err := l.currentEntity(handle)
	if err != nil {
		l.reject()
		return EntityHandle{}, err
	}

	nextComponents := make(map[string]int64, len(target))
	for _, name := range target {
		if value, preserved := ent.components[name]; preserved {
			nextComponents[name] = value
		} else {
			nextComponents[name] = 0
		}
	}

	oldKey := ent.archetype
	nextKey := archetypeKey(target)

	l.adjustCount(oldKey, -1)
	l.adjustCount(nextKey, 1)
	ent.components = nextComponents
	ent.archetype = nextKey
	ent.gen++
	l.stats.Migrations++
	l.stats.HandlesIssued++

	return EntityHandle{ID: ent.id, Gen: ent.gen}, nil
}

// Component returns one component value of a live entity. A stale or unknown
// handle reports not found.
func (l *ArchetypeMigrationLedger) Component(handle EntityHandle, name string) (Component, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()

	ent, err := l.currentEntity(handle)
	if err != nil {
		return Component{}, false
	}
	value, ok := ent.components[name]
	if !ok {
		return Component{}, false
	}
	return Component{Name: name, Value: value}, true
}

// Entity returns a read-only view of one live entity with its components
// sorted by name. A stale or unknown handle reports not found.
func (l *ArchetypeMigrationLedger) Entity(handle EntityHandle) (EntityView, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()

	ent, err := l.currentEntity(handle)
	if err != nil {
		return EntityView{}, false
	}
	names := sortedComponentNames(ent.components)
	components := make([]Component, 0, len(names))
	for _, name := range names {
		components = append(components, Component{Name: name, Value: ent.components[name]})
	}
	return EntityView{
		Handle:     EntityHandle{ID: ent.id, Gen: ent.gen},
		Archetype:  ent.archetype,
		Components: components,
	}, true
}

// ArchetypeOf returns the archetype key of one live entity.
func (l *ArchetypeMigrationLedger) ArchetypeOf(handle EntityHandle) (string, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()

	ent, err := l.currentEntity(handle)
	if err != nil {
		return "", false
	}
	return ent.archetype, true
}

// ArchetypeCount returns how many live entities currently use one archetype.
func (l *ArchetypeMigrationLedger) ArchetypeCount(key string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.counts[key]
}

// Stats reports entity, archetype and mutation counters.
func (l *ArchetypeMigrationLedger) Stats() LedgerStats {
	l.mu.Lock()
	defer l.mu.Unlock()
	stats := l.stats
	stats.Entities = len(l.entities)
	stats.Archetypes = len(l.counts)
	return stats
}

// Snapshot exports config, entities, components, handle generations,
// archetype counts, the entity sequence and the mutation counters as JSON.
func (l *ArchetypeMigrationLedger) Snapshot() ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	stats := l.stats
	stats.Entities = len(l.entities)
	stats.Archetypes = len(l.counts)

	snap := snapshotFile{
		Magic:    snapshotMagic,
		Version:  snapshotVersion,
		Config:   l.cfg,
		NextID:   l.nextID,
		Counts:   make(map[string]int, len(l.counts)),
		Stats:    stats,
		Entities: make([]snapshotEntity, 0, len(l.entities)),
	}
	for key, count := range l.counts {
		snap.Counts[key] = count
	}
	for _, ent := range l.entities {
		names := sortedComponentNames(ent.components)
		components := make([]Component, 0, len(names))
		for _, name := range names {
			components = append(components, Component{Name: name, Value: ent.components[name]})
		}
		snap.Entities = append(snap.Entities, snapshotEntity{
			ID:         ent.id,
			Gen:        ent.gen,
			Archetype:  ent.archetype,
			Components: components,
		})
	}
	sort.Slice(snap.Entities, func(i, j int) bool {
		return snap.Entities[i].ID < snap.Entities[j].ID
	})

	data, err := json.Marshal(snap)
	if err != nil {
		return nil, fmt.Errorf("encode archetype ledger snapshot: %w", err)
	}
	return data, nil
}

// Restore replaces the whole ledger state from a snapshot. All decoding and
// consistency checks run against local values first; any failure returns
// ErrBadSnapshot without touching the live ledger.
func (l *ArchetypeMigrationLedger) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snap snapshotFile
	if err := json.Unmarshal(data, &snap); err != nil {
		return fmt.Errorf("%w: unrecognized payload: %v", ErrBadSnapshot, err)
	}
	if snap.Magic != snapshotMagic || snap.Version != snapshotVersion {
		return fmt.Errorf("%w: unknown snapshot format", ErrBadSnapshot)
	}
	if snap.Config.MaxEntities <= 0 || snap.Config.MaxComponentsPerEntity <= 0 {
		return fmt.Errorf("%w: invalid config in snapshot", ErrBadSnapshot)
	}
	if snap.NextID == 0 {
		return fmt.Errorf("%w: missing entity sequence", ErrBadSnapshot)
	}

	entities := make(map[uint64]*entity, len(snap.Entities))
	derivedCounts := make(map[string]int)
	for _, se := range snap.Entities {
		if se.ID == 0 || se.ID >= snap.NextID || se.Gen == 0 {
			return fmt.Errorf("%w: invalid handle in snapshot", ErrBadSnapshot)
		}
		if _, exists := entities[se.ID]; exists {
			return fmt.Errorf("%w: duplicate entity id %d", ErrBadSnapshot, se.ID)
		}
		values := make(map[string]int64, len(se.Components))
		names := make([]string, 0, len(se.Components))
		for _, comp := range se.Components {
			if isBlankName(comp.Name) {
				return fmt.Errorf("%w: empty component name in snapshot", ErrBadSnapshot)
			}
			if _, duplicate := values[comp.Name]; duplicate {
				return fmt.Errorf("%w: duplicate component %q in snapshot", ErrBadSnapshot, comp.Name)
			}
			values[comp.Name] = comp.Value
			names = append(names, comp.Name)
		}
		if len(names) > snap.Config.MaxComponentsPerEntity {
			return fmt.Errorf("%w: component budget exceeded in snapshot", ErrBadSnapshot)
		}
		key := archetypeKey(names)
		if key != se.Archetype {
			return fmt.Errorf("%w: archetype key mismatch for entity %d", ErrBadSnapshot, se.ID)
		}
		entities[se.ID] = &entity{
			id:         se.ID,
			gen:        se.Gen,
			archetype:  key,
			components: values,
		}
		derivedCounts[key]++
	}

	if len(derivedCounts) != len(snap.Counts) {
		return fmt.Errorf("%w: archetype count set mismatch", ErrBadSnapshot)
	}
	for key, count := range snap.Counts {
		got, ok := derivedCounts[key]
		if !ok || got != count || count <= 0 {
			return fmt.Errorf("%w: archetype count mismatch for %q", ErrBadSnapshot, key)
		}
	}
	if snap.Stats.Entities != len(entities) || snap.Stats.Archetypes != len(derivedCounts) {
		return fmt.Errorf("%w: stats disagree with entity set", ErrBadSnapshot)
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	l.cfg = snap.Config
	l.nextID = snap.NextID
	l.entities = entities
	l.counts = derivedCounts
	l.stats = snap.Stats
	return nil
}
