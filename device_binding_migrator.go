package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering bindings, moving a binding to another
// device and authorizing reads and writes.
var (
	ErrInvalidRequest      = errors.New("invalid request")
	ErrBindingExists       = errors.New("binding already exists")
	ErrBindingNotFound     = errors.New("binding not found")
	ErrBindingRevoked      = errors.New("binding revoked")
	ErrMigrationInProgress = errors.New("migration already in progress")
	ErrMigrationNotPending = errors.New("migration not pending")
	ErrMigrationBudget     = errors.New("migration budget exhausted")
	ErrSameDevice          = errors.New("target device equals bound device")
	ErrBadSnapshot         = errors.New("malformed binding snapshot")
)

// BindingConfig carries the bound on bindings that may migrate at the same
// time. A non-positive value means no bound.
type BindingConfig struct {
	MaxPendingMigrations int
}

// BindingState is the lifecycle state of one session binding.
type BindingState string

// Binding states.
const (
	BindingActive    BindingState = "active"
	BindingMigrating BindingState = "migrating"
	BindingRevoked   BindingState = "revoked"
)

// Binding is the device binding of one session.
type Binding struct {
	SessionID  string
	DeviceID   string
	State      BindingState
	Generation int
	UpdatedAt  time.Time
}

// Migration describes one in-flight move from the bound device to a target
// device.
type Migration struct {
	SessionID  string
	FromDevice string
	ToDevice   string
	StartedAt  time.Time
}

// BindingStats reports the current binding occupancy.
type BindingStats struct {
	Bindings            int
	Active              int
	Migrating           int
	Revoked             int
	CompletedMigrations int
}

type bindingRecord struct {
	binding   Binding
	migration *Migration
}

// DeviceBindingMigrator owns session to device bindings and the read-only
// migration window between the old and the new device.
type DeviceBindingMigrator struct {
	cfg       BindingConfig
	now       time.Time
	mu        sync.Mutex
	records   map[string]*bindingRecord
	completed int
}

// NewDeviceBindingMigrator builds an empty migrator with the given bound.
func NewDeviceBindingMigrator(cfg BindingConfig) *DeviceBindingMigrator {
	return &DeviceBindingMigrator{cfg: cfg, records: make(map[string]*bindingRecord)}
}

// Config returns the limits the migrator was built with.
func (m *DeviceBindingMigrator) Config() BindingConfig {
	return m.cfg
}

// SetNow moves the module clock used for binding timestamps.
func (m *DeviceBindingMigrator) SetNow(now time.Time) {
	m.now = now
}

// Bind registers the first device of a session.
func (m *DeviceBindingMigrator) Bind(sessionID, deviceID string) (Binding, error) {
	return Binding{}, errNotImplemented
}

// BeginMigration starts moving a session binding to the target device.
func (m *DeviceBindingMigrator) BeginMigration(sessionID, newDeviceID string) (Migration, error) {
	return Migration{}, errNotImplemented
}

// CompleteMigration finishes the pending migration and promotes the target
// device to the next binding generation.
func (m *DeviceBindingMigrator) CompleteMigration(sessionID string) (Binding, error) {
	return Binding{}, errNotImplemented
}

// AbortMigration cancels the pending migration and keeps the old device.
func (m *DeviceBindingMigrator) AbortMigration(sessionID string) (Binding, error) {
	return Binding{}, errNotImplemented
}

// Revoke marks a binding revoked and drops any pending migration.
func (m *DeviceBindingMigrator) Revoke(sessionID string) error {
	return errNotImplemented
}

// AuthorizeRead reports whether the device may read the session.
func (m *DeviceBindingMigrator) AuthorizeRead(sessionID, deviceID string) bool {
	return false
}

// AuthorizeWrite reports whether the device may write the session.
func (m *DeviceBindingMigrator) AuthorizeWrite(sessionID, deviceID string) bool {
	return false
}

// Lookup returns the current binding of a session.
func (m *DeviceBindingMigrator) Lookup(sessionID string) (Binding, bool) {
	return Binding{}, false
}

// PendingMigration returns the in-flight migration of a session.
func (m *DeviceBindingMigrator) PendingMigration(sessionID string) (Migration, bool) {
	return Migration{}, false
}

// Stats reports bindings, states and completed migrations.
func (m *DeviceBindingMigrator) Stats() BindingStats {
	return BindingStats{}
}

// Snapshot exports bindings, pending migrations and the completion counter.
func (m *DeviceBindingMigrator) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole migrator state from a snapshot.
func (m *DeviceBindingMigrator) Restore(data []byte) error {
	return errNotImplemented
}
