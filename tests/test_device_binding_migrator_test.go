package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch60-go-safety-auth-06"
)

var migratorNow = time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)

func newMigrator(max int) *impl.DeviceBindingMigrator {
	m := impl.NewDeviceBindingMigrator(impl.BindingConfig{MaxPendingMigrations: max})
	m.SetNow(migratorNow)
	return m
}

func mustBind(t *testing.T, m *impl.DeviceBindingMigrator, sessionID, deviceID string) impl.Binding {
	t.Helper()
	binding, err := m.Bind(sessionID, deviceID)
	if err != nil {
		t.Fatalf("Bind(%q, %q) failed: %v", sessionID, deviceID, err)
	}
	return binding
}

func mustBegin(t *testing.T, m *impl.DeviceBindingMigrator, sessionID, deviceID string) impl.Migration {
	t.Helper()
	migration, err := m.BeginMigration(sessionID, deviceID)
	if err != nil {
		t.Fatalf("BeginMigration(%q, %q) failed: %v", sessionID, deviceID, err)
	}
	return migration
}

func TestBindCreatesActiveBinding(t *testing.T) {
	m := newMigrator(0)
	binding := mustBind(t, m, "session-1", "device-old")
	if binding.SessionID != "session-1" || binding.DeviceID != "device-old" {
		t.Fatalf("binding = %+v, want session-1 on device-old", binding)
	}
	if binding.State != impl.BindingActive || binding.Generation != 1 {
		t.Fatalf("binding state = %+v, want active generation 1", binding)
	}
	if !binding.UpdatedAt.Equal(migratorNow) {
		t.Fatalf("updated at = %v, want %v", binding.UpdatedAt, migratorNow)
	}
	got, ok := m.Lookup("session-1")
	if !ok || got != binding {
		t.Fatalf("Lookup = %+v/%v, want %+v", got, ok, binding)
	}
	if _, ok := m.Lookup("session-missing"); ok {
		t.Fatal("Lookup reported an unbound session")
	}
}

func TestBindRejectsBlankAndDuplicate(t *testing.T) {
	m := newMigrator(0)
	if _, err := m.Bind("", "device-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank session error = %v, want ErrInvalidRequest", err)
	}
	if _, err := m.Bind("session-1", "  "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank device error = %v, want ErrInvalidRequest", err)
	}
	mustBind(t, m, "session-1", "device-1")
	if _, err := m.Bind("session-1", "device-2"); !errors.Is(err, impl.ErrBindingExists) {
		t.Fatalf("duplicate bind error = %v, want ErrBindingExists", err)
	}
	if stats := m.Stats(); stats.Bindings != 1 {
		t.Fatalf("bindings = %d, want 1", stats.Bindings)
	}
}

func TestBeginMigrationValidates(t *testing.T) {
	m := newMigrator(0)
	if _, err := m.BeginMigration("session-missing", "device-new"); !errors.Is(err, impl.ErrBindingNotFound) {
		t.Fatalf("unknown session error = %v, want ErrBindingNotFound", err)
	}
	mustBind(t, m, "session-1", "device-old")
	if _, err := m.BeginMigration("session-1", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank target error = %v, want ErrInvalidRequest", err)
	}
	if _, err := m.BeginMigration("session-1", "device-old"); !errors.Is(err, impl.ErrSameDevice) {
		t.Fatalf("same device error = %v, want ErrSameDevice", err)
	}
	migration := mustBegin(t, m, "session-1", "device-new")
	if migration.SessionID != "session-1" || migration.FromDevice != "device-old" || migration.ToDevice != "device-new" {
		t.Fatalf("migration = %+v, want session-1 device-old to device-new", migration)
	}
	if !migration.StartedAt.Equal(migratorNow) {
		t.Fatalf("started at = %v, want %v", migration.StartedAt, migratorNow)
	}
	got, ok := m.PendingMigration("session-1")
	if !ok || got != migration {
		t.Fatalf("PendingMigration = %+v/%v, want %+v", got, ok, migration)
	}
	if binding, _ := m.Lookup("session-1"); binding.State != impl.BindingMigrating {
		t.Fatalf("binding state = %q, want migrating", binding.State)
	}
}

func TestBeginMigrationInProgressAndBudget(t *testing.T) {
	m := newMigrator(1)
	mustBind(t, m, "session-1", "device-a")
	mustBind(t, m, "session-2", "device-b")
	mustBegin(t, m, "session-1", "device-a2")
	if _, err := m.BeginMigration("session-1", "device-a3"); !errors.Is(err, impl.ErrMigrationInProgress) {
		t.Fatalf("second begin error = %v, want ErrMigrationInProgress", err)
	}
	if _, err := m.BeginMigration("session-2", "device-b2"); !errors.Is(err, impl.ErrMigrationBudget) {
		t.Fatalf("budget error = %v, want ErrMigrationBudget", err)
	}
	if binding, _ := m.Lookup("session-2"); binding.State != impl.BindingActive {
		t.Fatalf("session-2 state = %q, want active after budget rejection", binding.State)
	}
	if stats := m.Stats(); stats.Migrating != 1 {
		t.Fatalf("migrating = %d, want 1", stats.Migrating)
	}
}

func TestMigrationReadWriteAccess(t *testing.T) {
	m := newMigrator(0)
	mustBind(t, m, "session-1", "device-old")
	mustBegin(t, m, "session-1", "device-new")
	if !m.AuthorizeRead("session-1", "device-old") {
		t.Fatal("old device lost read access during migration")
	}
	if m.AuthorizeWrite("session-1", "device-old") {
		t.Fatal("old device kept write access during migration")
	}
	if m.AuthorizeRead("session-1", "device-new") {
		t.Fatal("target device gained read access before completion")
	}
	if m.AuthorizeWrite("session-1", "device-new") {
		t.Fatal("target device gained write access before completion")
	}
	if m.AuthorizeRead("session-1", "device-other") || m.AuthorizeWrite("session-1", "device-other") {
		t.Fatal("unrelated device was authorized")
	}
	if m.AuthorizeRead("session-missing", "device-old") || m.AuthorizeWrite("session-missing", "device-old") {
		t.Fatal("unknown session was authorized")
	}
}

func TestCompleteMigrationSwitchesDevice(t *testing.T) {
	m := newMigrator(0)
	mustBind(t, m, "session-1", "device-old")
	mustBegin(t, m, "session-1", "device-new")
	binding, err := m.CompleteMigration("session-1")
	if err != nil {
		t.Fatalf("CompleteMigration failed: %v", err)
	}
	if binding.DeviceID != "device-new" || binding.Generation != 2 || binding.State != impl.BindingActive {
		t.Fatalf("binding after completion = %+v, want device-new active generation 2", binding)
	}
	if !m.AuthorizeRead("session-1", "device-new") || !m.AuthorizeWrite("session-1", "device-new") {
		t.Fatal("new device lacks access after completion")
	}
	if m.AuthorizeRead("session-1", "device-old") {
		t.Fatal("old device kept read access after completion")
	}
	if _, ok := m.PendingMigration("session-1"); ok {
		t.Fatal("migration still pending after completion")
	}
	if stats := m.Stats(); stats.CompletedMigrations != 1 || stats.Active != 1 || stats.Migrating != 0 {
		t.Fatalf("stats = %+v, want one completed migration and one active binding", stats)
	}
}

func TestCompleteAndAbortRequirePending(t *testing.T) {
	m := newMigrator(0)
	if _, err := m.CompleteMigration("session-missing"); !errors.Is(err, impl.ErrBindingNotFound) {
		t.Fatalf("unknown complete error = %v, want ErrBindingNotFound", err)
	}
	mustBind(t, m, "session-1", "device-old")
	if _, err := m.CompleteMigration("session-1"); !errors.Is(err, impl.ErrMigrationNotPending) {
		t.Fatalf("complete without migration error = %v, want ErrMigrationNotPending", err)
	}
	if _, err := m.AbortMigration("session-1"); !errors.Is(err, impl.ErrMigrationNotPending) {
		t.Fatalf("abort without migration error = %v, want ErrMigrationNotPending", err)
	}
}

func TestAbortMigrationKeepsDevice(t *testing.T) {
	m := newMigrator(0)
	mustBind(t, m, "session-1", "device-old")
	mustBegin(t, m, "session-1", "device-new")
	binding, err := m.AbortMigration("session-1")
	if err != nil {
		t.Fatalf("AbortMigration failed: %v", err)
	}
	if binding.DeviceID != "device-old" || binding.Generation != 1 || binding.State != impl.BindingActive {
		t.Fatalf("binding after abort = %+v, want device-old active generation 1", binding)
	}
	if _, ok := m.PendingMigration("session-1"); ok {
		t.Fatal("migration still pending after abort")
	}
	if stats := m.Stats(); stats.CompletedMigrations != 0 {
		t.Fatalf("completed migrations = %d, want 0", stats.CompletedMigrations)
	}
	if _, err := m.CompleteMigration("session-1"); !errors.Is(err, impl.ErrMigrationNotPending) {
		t.Fatalf("complete after abort error = %v, want ErrMigrationNotPending", err)
	}
}

func TestRevokeBindingBlocksEverything(t *testing.T) {
	m := newMigrator(0)
	mustBind(t, m, "session-1", "device-old")
	if err := m.Revoke("session-1"); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	if binding, ok := m.Lookup("session-1"); !ok || binding.State != impl.BindingRevoked {
		t.Fatalf("binding after revoke = %+v/%v, want revoked", binding, ok)
	}
	if m.AuthorizeRead("session-1", "device-old") || m.AuthorizeWrite("session-1", "device-old") {
		t.Fatal("revoked binding still authorizes the old device")
	}
	if _, err := m.BeginMigration("session-1", "device-new"); !errors.Is(err, impl.ErrBindingRevoked) {
		t.Fatalf("begin after revoke error = %v, want ErrBindingRevoked", err)
	}
	if err := m.Revoke("session-1"); !errors.Is(err, impl.ErrBindingRevoked) {
		t.Fatalf("second revoke error = %v, want ErrBindingRevoked", err)
	}
	if err := m.Revoke("session-missing"); !errors.Is(err, impl.ErrBindingNotFound) {
		t.Fatalf("unknown revoke error = %v, want ErrBindingNotFound", err)
	}
}

func TestRevokeDuringMigrationClearsPending(t *testing.T) {
	m := newMigrator(0)
	mustBind(t, m, "session-1", "device-old")
	mustBegin(t, m, "session-1", "device-new")
	if err := m.Revoke("session-1"); err != nil {
		t.Fatalf("Revoke during migration failed: %v", err)
	}
	if _, ok := m.PendingMigration("session-1"); ok {
		t.Fatal("migration survived revocation")
	}
	if _, err := m.CompleteMigration("session-1"); !errors.Is(err, impl.ErrMigrationNotPending) {
		t.Fatalf("complete after revoke error = %v, want ErrMigrationNotPending", err)
	}
	if binding, _ := m.Lookup("session-1"); binding.State != impl.BindingRevoked {
		t.Fatalf("binding state = %q, want revoked", binding.State)
	}
}

func TestStatsCounts(t *testing.T) {
	m := newMigrator(0)
	mustBind(t, m, "session-1", "device-1")
	mustBind(t, m, "session-2", "device-2")
	mustBind(t, m, "session-3", "device-3")
	mustBegin(t, m, "session-1", "device-1b")
	if _, err := m.CompleteMigration("session-1"); err != nil {
		t.Fatalf("CompleteMigration failed: %v", err)
	}
	mustBegin(t, m, "session-2", "device-2b")
	if err := m.Revoke("session-3"); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	stats := m.Stats()
	if stats.Bindings != 3 || stats.Active != 1 || stats.Migrating != 1 || stats.Revoked != 1 || stats.CompletedMigrations != 1 {
		t.Fatalf("stats = %+v, want three bindings split across active, migrating and revoked", stats)
	}
}

func TestSnapshotRestorePreservesState(t *testing.T) {
	m := newMigrator(0)
	mustBind(t, m, "session-1", "device-1")
	mustBind(t, m, "session-2", "device-2")
	mustBegin(t, m, "session-1", "device-1b")
	mustBegin(t, m, "session-2", "device-2b")
	if _, err := m.CompleteMigration("session-2"); err != nil {
		t.Fatalf("CompleteMigration failed: %v", err)
	}
	data, err := m.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newMigrator(5)
	restored.SetNow(migratorNow.Add(time.Hour))
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Stats() != m.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), m.Stats())
	}
	if pending, ok := restored.PendingMigration("session-1"); !ok || pending.ToDevice != "device-1b" {
		t.Fatalf("restored pending migration = %+v/%v, want device-1b", pending, ok)
	}
	if binding, ok := restored.Lookup("session-2"); !ok || binding.DeviceID != "device-2b" || binding.Generation != 2 {
		t.Fatalf("restored binding = %+v/%v, want device-2b generation 2", binding, ok)
	}
	completed, err := restored.CompleteMigration("session-1")
	if err != nil {
		t.Fatalf("complete after restore failed: %v", err)
	}
	if completed.DeviceID != "device-1b" || completed.Generation != 2 {
		t.Fatalf("completed binding = %+v, want device-1b generation 2", completed)
	}
	if stats := restored.Stats(); stats.CompletedMigrations != 2 {
		t.Fatalf("completed migrations = %d, want 2", stats.CompletedMigrations)
	}
}

func TestRestoreRejectsMalformed(t *testing.T) {
	m := newMigrator(0)
	mustBind(t, m, "session-1", "device-1")
	if err := m.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := m.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if binding, ok := m.Lookup("session-1"); !ok || binding.DeviceID != "device-1" || binding.State != impl.BindingActive {
		t.Fatalf("binding after bad restore = %+v/%v, want the original active binding", binding, ok)
	}
}

func TestConcurrentCompleteOneWinner(t *testing.T) {
	m := newMigrator(0)
	mustBind(t, m, "session-1", "device-old")
	mustBegin(t, m, "session-1", "device-new")

	const workers = 16
	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	notPending := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := m.CompleteMigration("session-1")
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				successes++
			case errors.Is(err, impl.ErrMigrationNotPending):
				notPending++
			default:
				t.Errorf("unexpected complete error: %v", err)
			}
		}()
	}
	wg.Wait()
	if successes != 1 || notPending != workers-1 {
		t.Fatalf("successes = %d, notPending = %d, want 1 and %d", successes, notPending, workers-1)
	}
	if binding, _ := m.Lookup("session-1"); binding.Generation != 2 || binding.DeviceID != "device-new" {
		t.Fatalf("final binding = %+v, want device-new generation 2", binding)
	}
	if stats := m.Stats(); stats.CompletedMigrations != 1 {
		t.Fatalf("completed migrations = %d, want 1", stats.CompletedMigrations)
	}
}

func TestConcurrentBeginOneWinner(t *testing.T) {
	m := newMigrator(0)
	mustBind(t, m, "session-1", "device-old")

	const workers = 16
	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	inProgress := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := m.BeginMigration("session-1", "device-new")
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				successes++
			case errors.Is(err, impl.ErrMigrationInProgress):
				inProgress++
			default:
				t.Errorf("unexpected begin error: %v", err)
			}
		}()
	}
	wg.Wait()
	if successes != 1 || inProgress != workers-1 {
		t.Fatalf("successes = %d, inProgress = %d, want 1 and %d", successes, inProgress, workers-1)
	}
	if pending, ok := m.PendingMigration("session-1"); !ok || pending.ToDevice != "device-new" {
		t.Fatalf("pending migration = %+v/%v, want device-new", pending, ok)
	}
}
