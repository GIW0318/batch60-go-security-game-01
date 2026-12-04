package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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

// ArchetypeMigrationLedger owns live entities, their component sets, the
// per-archetype counts and the handle generations.
type ArchetypeMigrationLedger struct {
	cfg Config
	mu  sync.Mutex
}

// NewArchetypeMigrationLedger validates the configuration and builds an empty
// ledger.
func NewArchetypeMigrationLedger(cfg Config) (*ArchetypeMigrationLedger, error) {
	if cfg.MaxEntities <= 0 || cfg.MaxComponentsPerEntity <= 0 {
		return nil, ErrInvalidConfig
	}
	return &ArchetypeMigrationLedger{cfg: cfg}, nil
}

// Config returns the active configuration.
func (l *ArchetypeMigrationLedger) Config() Config {
	return l.cfg
}

// Spawn creates one entity with the given component set.
func (l *ArchetypeMigrationLedger) Spawn(components []Component) (EntityHandle, error) {
	return EntityHandle{}, errNotImplemented
}

// Despawn removes one entity and invalidates its handle.
func (l *ArchetypeMigrationLedger) Despawn(handle EntityHandle) error {
	return errNotImplemented
}

// AddComponent adds one component and returns the new entity handle.
func (l *ArchetypeMigrationLedger) AddComponent(handle EntityHandle, comp Component) (EntityHandle, error) {
	return EntityHandle{}, errNotImplemented
}

// RemoveComponent removes one component and returns the new entity handle.
func (l *ArchetypeMigrationLedger) RemoveComponent(handle EntityHandle, name string) (EntityHandle, error) {
	return EntityHandle{}, errNotImplemented
}

// Migrate replaces the component set with the target component names and
// returns the new entity handle.
func (l *ArchetypeMigrationLedger) Migrate(handle EntityHandle, target []string) (EntityHandle, error) {
	return EntityHandle{}, errNotImplemented
}

// Component returns one component value of a live entity.
func (l *ArchetypeMigrationLedger) Component(handle EntityHandle, name string) (Component, bool) {
	return Component{}, false
}

// Entity returns a read-only view of one live entity.
func (l *ArchetypeMigrationLedger) Entity(handle EntityHandle) (EntityView, bool) {
	return EntityView{}, false
}

// ArchetypeOf returns the archetype key of one live entity.
func (l *ArchetypeMigrationLedger) ArchetypeOf(handle EntityHandle) (string, bool) {
	return "", false
}

// ArchetypeCount returns how many live entities currently use one archetype.
func (l *ArchetypeMigrationLedger) ArchetypeCount(key string) int {
	return 0
}

// Stats reports entity, archetype and mutation counters.
func (l *ArchetypeMigrationLedger) Stats() LedgerStats {
	return LedgerStats{}
}

// Snapshot exports entities, components, generations, archetype counts and
// counters.
func (l *ArchetypeMigrationLedger) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole ledger state from a snapshot.
func (l *ArchetypeMigrationLedger) Restore(data []byte) error {
	return errNotImplemented
}
