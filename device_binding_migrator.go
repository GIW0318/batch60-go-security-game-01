package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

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

const (
	snapshotFormat  = "gsb.batch60.device-binding-migrator"
	snapshotVersion = 1
)

type snapshotPayload struct {
	Format              string            `json:"format"`
	Version             int               `json:"version"`
	CompletedMigrations int               `json:"completed_migrations"`
	Bindings            []snapshotBinding `json:"bindings"`
}

type snapshotBinding struct {
	SessionID  string       `json:"session_id"`
	DeviceID   string       `json:"device_id"`
	State      BindingState `json:"state"`
	Generation int          `json:"generation"`
	UpdatedAt  time.Time    `json:"updated_at"`
	Migration  *Migration   `json:"migration,omitempty"`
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
	return &DeviceBindingMigrator{
		cfg:     cfg,
		now:     time.Now(),
		records: make(map[string]*bindingRecord),
	}
}

// Config returns the limits the migrator was built with.
func (m *DeviceBindingMigrator) Config() BindingConfig {
	return m.cfg
}

// SetNow moves the module clock used for binding timestamps.
func (m *DeviceBindingMigrator) SetNow(now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.now = now
}

func normalizedID(value string) string {
	return strings.TrimSpace(value)
}

func (m *DeviceBindingMigrator) currentTimeLocked() time.Time {
	if m.now.IsZero() {
		return time.Now()
	}
	return m.now
}

func (m *DeviceBindingMigrator) pendingMigrationCountLocked() int {
	count := 0
	for _, record := range m.records {
		if record.migration != nil {
			count++
		}
	}
	return count
}

// Bind registers the first device of a session.
func (m *DeviceBindingMigrator) Bind(sessionID, deviceID string) (Binding, error) {
	sessionID = normalizedID(sessionID)
	deviceID = normalizedID(deviceID)
	if sessionID == "" || deviceID == "" {
		return Binding{}, ErrInvalidRequest
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.records[sessionID]; exists {
		return Binding{}, ErrBindingExists
	}

	now := m.currentTimeLocked()
	binding := Binding{
		SessionID:  sessionID,
		DeviceID:   deviceID,
		State:      BindingActive,
		Generation: 1,
		UpdatedAt:  now,
	}
	m.records[sessionID] = &bindingRecord{binding: binding}
	return binding, nil
}

// BeginMigration starts moving a session binding to the target device.
func (m *DeviceBindingMigrator) BeginMigration(sessionID, newDeviceID string) (Migration, error) {
	sessionID = normalizedID(sessionID)
	targetDeviceID := normalizedID(newDeviceID)
	if sessionID == "" || targetDeviceID == "" {
		return Migration{}, ErrInvalidRequest
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	record, ok := m.records[sessionID]
	if !ok {
		return Migration{}, ErrBindingNotFound
	}

	switch record.binding.State {
	case BindingRevoked:
		return Migration{}, ErrBindingRevoked
	case BindingMigrating:
		return Migration{}, ErrMigrationInProgress
	}
	if record.migration != nil {
		return Migration{}, ErrMigrationInProgress
	}

	if targetDeviceID == record.binding.DeviceID {
		return Migration{}, ErrSameDevice
	}

	if m.cfg.MaxPendingMigrations > 0 && m.pendingMigrationCountLocked() >= m.cfg.MaxPendingMigrations {
		return Migration{}, ErrMigrationBudget
	}

	now := m.currentTimeLocked()
	migration := Migration{
		SessionID:  sessionID,
		FromDevice: record.binding.DeviceID,
		ToDevice:   targetDeviceID,
		StartedAt:  now,
	}
	record.migration = &migration
	record.binding.State = BindingMigrating
	record.binding.UpdatedAt = now
	return migration, nil
}

// CompleteMigration finishes the pending migration and promotes the target
// device to the next binding generation.
func (m *DeviceBindingMigrator) CompleteMigration(sessionID string) (Binding, error) {
	sessionID = normalizedID(sessionID)
	if sessionID == "" {
		return Binding{}, ErrInvalidRequest
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	record, ok := m.records[sessionID]
	if !ok {
		return Binding{}, ErrBindingNotFound
	}
	if record.migration == nil {
		return Binding{}, ErrMigrationNotPending
	}

	migration := *record.migration
	binding := record.binding
	binding.DeviceID = migration.ToDevice
	binding.State = BindingActive
	binding.Generation++
	binding.UpdatedAt = m.currentTimeLocked()

	record.binding = binding
	record.migration = nil
	m.completed++
	return binding, nil
}

// AbortMigration cancels the pending migration and keeps the old device.
func (m *DeviceBindingMigrator) AbortMigration(sessionID string) (Binding, error) {
	sessionID = normalizedID(sessionID)
	if sessionID == "" {
		return Binding{}, ErrInvalidRequest
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	record, ok := m.records[sessionID]
	if !ok {
		return Binding{}, ErrBindingNotFound
	}
	if record.migration == nil {
		return Binding{}, ErrMigrationNotPending
	}

	migration := *record.migration
	binding := record.binding
	binding.DeviceID = migration.FromDevice
	binding.State = BindingActive
	binding.UpdatedAt = m.currentTimeLocked()

	record.binding = binding
	record.migration = nil
	return binding, nil
}

// Revoke marks a binding revoked and drops any pending migration.
func (m *DeviceBindingMigrator) Revoke(sessionID string) error {
	sessionID = normalizedID(sessionID)
	if sessionID == "" {
		return ErrInvalidRequest
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	record, ok := m.records[sessionID]
	if !ok {
		return ErrBindingNotFound
	}
	if record.binding.State == BindingRevoked {
		return ErrBindingRevoked
	}

	record.binding.State = BindingRevoked
	record.binding.UpdatedAt = m.currentTimeLocked()
	record.migration = nil
	return nil
}

// AuthorizeRead reports whether the device may read the session.
func (m *DeviceBindingMigrator) AuthorizeRead(sessionID, deviceID string) bool {
	sessionID = normalizedID(sessionID)
	deviceID = normalizedID(deviceID)
	if sessionID == "" || deviceID == "" {
		return false
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	record, ok := m.records[sessionID]
	if !ok {
		return false
	}

	switch record.binding.State {
	case BindingActive:
		return deviceID == record.binding.DeviceID
	case BindingMigrating:
		return record.migration != nil && deviceID == record.binding.DeviceID
	default:
		return false
	}
}

// AuthorizeWrite reports whether the device may write the session.
func (m *DeviceBindingMigrator) AuthorizeWrite(sessionID, deviceID string) bool {
	sessionID = normalizedID(sessionID)
	deviceID = normalizedID(deviceID)
	if sessionID == "" || deviceID == "" {
		return false
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	record, ok := m.records[sessionID]
	if !ok || record.binding.State != BindingActive {
		return false
	}
	return deviceID == record.binding.DeviceID
}

// Lookup returns the current binding of a session.
func (m *DeviceBindingMigrator) Lookup(sessionID string) (Binding, bool) {
	sessionID = normalizedID(sessionID)
	if sessionID == "" {
		return Binding{}, false
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	record, ok := m.records[sessionID]
	if !ok {
		return Binding{}, false
	}
	return record.binding, true
}

// PendingMigration returns the in-flight migration of a session.
func (m *DeviceBindingMigrator) PendingMigration(sessionID string) (Migration, bool) {
	sessionID = normalizedID(sessionID)
	if sessionID == "" {
		return Migration{}, false
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	record, ok := m.records[sessionID]
	if !ok || record.migration == nil {
		return Migration{}, false
	}
	return *record.migration, true
}

// Stats reports bindings, states and completed migrations.
func (m *DeviceBindingMigrator) Stats() BindingStats {
	m.mu.Lock()
	defer m.mu.Unlock()

	stats := BindingStats{
		Bindings:            len(m.records),
		CompletedMigrations: m.completed,
	}
	for _, record := range m.records {
		switch record.binding.State {
		case BindingActive:
			stats.Active++
		case BindingMigrating:
			stats.Migrating++
		case BindingRevoked:
			stats.Revoked++
		}
	}
	return stats
}

// Snapshot exports bindings, pending migrations and the completion counter.
func (m *DeviceBindingMigrator) Snapshot() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	sessionIDs := make([]string, 0, len(m.records))
	for sessionID := range m.records {
		sessionIDs = append(sessionIDs, sessionID)
	}
	sort.Strings(sessionIDs)

	payload := snapshotPayload{
		Format:              snapshotFormat,
		Version:             snapshotVersion,
		CompletedMigrations: m.completed,
		Bindings:            make([]snapshotBinding, 0, len(sessionIDs)),
	}

	for _, sessionID := range sessionIDs {
		record := m.records[sessionID]
		item := snapshotBinding{
			SessionID:  record.binding.SessionID,
			DeviceID:   record.binding.DeviceID,
			State:      record.binding.State,
			Generation: record.binding.Generation,
			UpdatedAt:  record.binding.UpdatedAt,
		}
		if record.migration != nil {
			migration := *record.migration
			item.Migration = &migration
		}
		payload.Bindings = append(payload.Bindings, item)
	}

	return json.Marshal(payload)
}

// Restore replaces the whole migrator state from a snapshot.
func (m *DeviceBindingMigrator) Restore(data []byte) error {
	if len(data) == 0 {
		return fmt.Errorf("%w: empty snapshot", ErrBadSnapshot)
	}

	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return fmt.Errorf("%w: %w", ErrBadSnapshot, err)
	}
	if err := validateSnapshotPayload(&payload); err != nil {
		return fmt.Errorf("%w: %w", ErrBadSnapshot, err)
	}

	records := make(map[string]*bindingRecord, len(payload.Bindings))
	for _, item := range payload.Bindings {
		binding := Binding{
			SessionID:  item.SessionID,
			DeviceID:   item.DeviceID,
			State:      item.State,
			Generation: item.Generation,
			UpdatedAt:  item.UpdatedAt,
		}
		record := &bindingRecord{binding: binding}
		if item.Migration != nil {
			migration := *item.Migration
			record.migration = &migration
		}
		records[binding.SessionID] = record
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.records = records
	m.completed = payload.CompletedMigrations
	return nil
}

func validateSnapshotPayload(payload *snapshotPayload) error {
	if payload.Format != snapshotFormat {
		return errors.New("unrecognized snapshot format")
	}
	if payload.Version != snapshotVersion {
		return fmt.Errorf("unsupported snapshot version %d", payload.Version)
	}
	if payload.CompletedMigrations < 0 {
		return errors.New("completed migration count is negative")
	}

	seenSessions := make(map[string]struct{}, len(payload.Bindings))
	for index := range payload.Bindings {
		item := &payload.Bindings[index]
		if item.SessionID == "" || item.DeviceID == "" {
			return errors.New("snapshot binding is missing an identity")
		}
		if normalizedID(item.SessionID) != item.SessionID || normalizedID(item.DeviceID) != item.DeviceID {
			return errors.New("snapshot identity is not trimmed")
		}
		if _, exists := seenSessions[item.SessionID]; exists {
			return errors.New("duplicate snapshot session")
		}
		seenSessions[item.SessionID] = struct{}{}

		if item.Generation < 1 {
			return errors.New("snapshot generation is invalid")
		}
		if item.UpdatedAt.IsZero() {
			return errors.New("snapshot updated time is missing")
		}

		switch item.State {
		case BindingActive, BindingMigrating, BindingRevoked:
		default:
			return fmt.Errorf("unsupported binding state %q", item.State)
		}

		if item.Migration == nil {
			if item.State == BindingMigrating {
				return errors.New("migrating binding has no pending migration")
			}
			continue
		}

		migration := item.Migration
		if migration.SessionID != item.SessionID ||
			migration.FromDevice != item.DeviceID ||
			migration.ToDevice == "" ||
			migration.ToDevice == migration.FromDevice ||
			migration.StartedAt.IsZero() {
			return errors.New("snapshot pending migration is invalid")
		}
		if item.State != BindingMigrating {
			return errors.New("pending migration is attached to a non-migrating binding")
		}
	}

	return nil
}
