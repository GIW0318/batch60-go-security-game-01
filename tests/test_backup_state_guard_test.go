package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	impl "gsb/batch60-go-safety-auth-01"
)

var backupNow = time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)

func newBackupGuard(max int) *impl.BackupStateGuard {
	g := impl.NewBackupStateGuard(impl.BackupGuardConfig{MaxCredentials: max})
	g.SetNow(backupNow)
	return g
}

func mustRegister(t *testing.T, g *impl.BackupStateGuard, credentialID, userID string) impl.CredentialRecord {
	t.Helper()
	rec, err := g.Register(credentialID, userID)
	if err != nil {
		t.Fatalf("Register(%q, %q) failed: %v", credentialID, userID, err)
	}
	return rec
}

func mustActivate(t *testing.T, g *impl.BackupStateGuard, credentialID string) {
	t.Helper()
	if err := g.Activate(credentialID); err != nil {
		t.Fatalf("Activate(%q) failed: %v", credentialID, err)
	}
}

func mustEligible(t *testing.T, g *impl.BackupStateGuard, credentialID string, version int) impl.CredentialRecord {
	t.Helper()
	rec, err := g.MarkEligible(credentialID, version, true)
	if err != nil {
		t.Fatalf("MarkEligible(%q, %d) failed: %v", credentialID, version, err)
	}
	return rec
}

func TestRegisterCreatesPendingCredential(t *testing.T) {
	g := newBackupGuard(2)
	if _, err := g.Register(" ", "user-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank credential error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.Register("cred-1", ""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank user error = %v, want ErrInvalidRequest", err)
	}
	rec := mustRegister(t, g, "cred-1", "user-1")
	if rec.Status != "pending" || rec.Version != 1 || rec.BackupEligible || rec.BackupState || rec.SignCount != 0 {
		t.Fatalf("registered record = %+v, want a pending version 1 record without flags", rec)
	}
	if !rec.UpdatedAt.Equal(backupNow) {
		t.Fatalf("updated at = %v, want %v", rec.UpdatedAt, backupNow)
	}
	if _, err := g.Register("cred-1", "user-2"); !errors.Is(err, impl.ErrCredentialExists) {
		t.Fatalf("duplicate credential error = %v, want ErrCredentialExists", err)
	}
	mustRegister(t, g, "cred-2", "user-1")
	if _, err := g.Register("cred-3", "user-1"); !errors.Is(err, impl.ErrCredentialBudget) {
		t.Fatalf("budget error = %v, want ErrCredentialBudget", err)
	}
	stats := g.Stats()
	if stats.Total != 2 || stats.Pending != 2 {
		t.Fatalf("stats = %+v, want two pending credentials", stats)
	}
}

func TestActivateMovesPendingAndIsIdempotent(t *testing.T) {
	g := newBackupGuard(4)
	mustRegister(t, g, "cred-1", "user-1")
	mustActivate(t, g, "cred-1")
	rec, ok := g.Get("cred-1")
	if !ok || rec.Status != "active" || rec.Version != 2 {
		t.Fatalf("activated record = %+v/%v, want active version 2", rec, ok)
	}
	if err := g.Activate("cred-1"); err != nil {
		t.Fatalf("idempotent activation failed: %v", err)
	}
	if err := g.Activate("cred-missing"); !errors.Is(err, impl.ErrCredentialNotFound) {
		t.Fatalf("unknown activation error = %v, want ErrCredentialNotFound", err)
	}
	if stats := g.Stats(); stats.Active != 1 || stats.Pending != 0 {
		t.Fatalf("stats after activation = %+v, want one active credential", stats)
	}
}

func TestMarkEligibleOnlyMovesForward(t *testing.T) {
	g := newBackupGuard(4)
	mustRegister(t, g, "cred-1", "user-1")
	mustActivate(t, g, "cred-1")
	if _, err := g.MarkEligible("cred-1", 1, true); !errors.Is(err, impl.ErrVersionConflict) {
		t.Fatalf("stale eligibility error = %v, want ErrVersionConflict", err)
	}
	rec := mustEligible(t, g, "cred-1", 2)
	if !rec.BackupEligible || rec.BackupState || rec.Version != 3 {
		t.Fatalf("eligible record = %+v, want eligible version 3 without backup state", rec)
	}
	again := mustEligible(t, g, "cred-1", 3)
	if !again.BackupEligible || again.Version != 3 {
		t.Fatalf("repeated eligibility = %+v, want the same version 3 record", again)
	}
	if stats := g.Stats(); stats.Eligible != 1 || stats.Synced != 0 {
		t.Fatalf("stats after eligibility = %+v, want one eligible credential", stats)
	}
}

func TestMarkSyncedRequiresEligibility(t *testing.T) {
	g := newBackupGuard(4)
	mustRegister(t, g, "cred-1", "user-1")
	mustActivate(t, g, "cred-1")
	if _, err := g.MarkSynced("cred-1", 2, true); !errors.Is(err, impl.ErrNotBackupEligible) {
		t.Fatalf("premature sync error = %v, want ErrNotBackupEligible", err)
	}
	eligible := mustEligible(t, g, "cred-1", 2)
	synced, err := g.MarkSynced("cred-1", eligible.Version, true)
	if err != nil {
		t.Fatalf("MarkSynced failed: %v", err)
	}
	if !synced.BackupState || !synced.BackupEligible || synced.Version != 4 {
		t.Fatalf("synced record = %+v, want synchronized version 4", synced)
	}
	again, err := g.MarkSynced("cred-1", synced.Version, true)
	if err != nil || again.Version != 4 {
		t.Fatalf("repeated sync = %+v/%v, want the same version 4 record", again, err)
	}
	if stats := g.Stats(); stats.Synced != 1 {
		t.Fatalf("stats after sync = %+v, want one synchronized credential", stats)
	}
}

func TestRecordAssertionBindsFirstDevice(t *testing.T) {
	g := newBackupGuard(4)
	mustRegister(t, g, "cred-1", "user-1")
	mustActivate(t, g, "cred-1")
	eligible := mustEligible(t, g, "cred-1", 2)
	first, err := g.RecordAssertion("cred-1", "device-a", eligible.Version, 10)
	if err != nil {
		t.Fatalf("first assertion failed: %v", err)
	}
	if first.DeviceID != "device-a" || first.SignCount != 10 || first.Version != 4 {
		t.Fatalf("first assertion = %+v, want device-a counter 10 version 4", first)
	}
	second, err := g.RecordAssertion("cred-1", "device-a", first.Version, 12)
	if err != nil {
		t.Fatalf("second assertion failed: %v", err)
	}
	if second.SignCount != 12 || second.Version != 5 {
		t.Fatalf("second assertion = %+v, want counter 12 version 5", second)
	}
	if _, err := g.RecordAssertion("cred-1", "device-b", second.Version, 13); !errors.Is(err, impl.ErrDeviceMismatch) {
		t.Fatalf("other device error = %v, want ErrDeviceMismatch", err)
	}
}

func TestRecordAssertionRejectsCounterRegression(t *testing.T) {
	g := newBackupGuard(4)
	mustRegister(t, g, "cred-1", "user-1")
	mustActivate(t, g, "cred-1")
	eligible := mustEligible(t, g, "cred-1", 2)
	rec, err := g.RecordAssertion("cred-1", "device-a", eligible.Version, 10)
	if err != nil {
		t.Fatalf("binding assertion failed: %v", err)
	}
	if _, err := g.RecordAssertion("cred-1", "device-a", rec.Version, 10); !errors.Is(err, impl.ErrCounterRegression) {
		t.Fatalf("equal counter error = %v, want ErrCounterRegression", err)
	}
	if _, err := g.RecordAssertion("cred-1", "device-a", rec.Version, 9); !errors.Is(err, impl.ErrCounterRegression) {
		t.Fatalf("lower counter error = %v, want ErrCounterRegression", err)
	}
	after, ok := g.Get("cred-1")
	if !ok || after.SignCount != 10 || after.Version != rec.Version || after.DeviceID != "device-a" {
		t.Fatalf("record after regressions = %+v/%v, want the original counter and version", after, ok)
	}
	next, err := g.RecordAssertion("cred-1", "device-a", rec.Version, 11)
	if err != nil || next.SignCount != 11 {
		t.Fatalf("increasing assertion = %+v/%v, want counter 11", next, err)
	}
}

func TestRevokeIsTerminal(t *testing.T) {
	g := newBackupGuard(4)
	mustRegister(t, g, "cred-1", "user-1")
	mustActivate(t, g, "cred-1")
	mustEligible(t, g, "cred-1", 2)
	if err := g.Revoke("cred-1"); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	rec, ok := g.Get("cred-1")
	if !ok || rec.Status != "revoked" {
		t.Fatalf("revoked record = %+v/%v, want revoked", rec, ok)
	}
	if err := g.Activate("cred-1"); !errors.Is(err, impl.ErrCredentialRevoked) {
		t.Fatalf("activation after revoke error = %v, want ErrCredentialRevoked", err)
	}
	if _, err := g.MarkSynced("cred-1", rec.Version, true); !errors.Is(err, impl.ErrCredentialRevoked) {
		t.Fatalf("sync after revoke error = %v, want ErrCredentialRevoked", err)
	}
	if _, err := g.RecordAssertion("cred-1", "device-a", rec.Version, 1); !errors.Is(err, impl.ErrCredentialRevoked) {
		t.Fatalf("assertion after revoke error = %v, want ErrCredentialRevoked", err)
	}
	if err := g.Revoke("cred-1"); err != nil {
		t.Fatalf("repeated revoke failed: %v", err)
	}
}

func TestVersionConflictLeavesRecordUnchanged(t *testing.T) {
	g := newBackupGuard(4)
	mustRegister(t, g, "cred-1", "user-1")
	mustActivate(t, g, "cred-1")
	mustEligible(t, g, "cred-1", 2)
	before, ok := g.Get("cred-1")
	if !ok {
		t.Fatal("credential disappeared before the conflict")
	}
	if _, err := g.MarkSynced("cred-1", 2, true); !errors.Is(err, impl.ErrVersionConflict) {
		t.Fatalf("conflicting sync error = %v, want ErrVersionConflict", err)
	}
	after, ok := g.Get("cred-1")
	if !ok || !reflect.DeepEqual(before, after) {
		t.Fatalf("record after conflict = %+v, want %+v", after, before)
	}
}

func TestGetAndListAreCopies(t *testing.T) {
	g := newBackupGuard(8)
	mustRegister(t, g, "cred-b", "user-1")
	mustRegister(t, g, "cred-a", "user-1")
	mustRegister(t, g, "cred-c", "user-2")
	list := g.List("user-1")
	if len(list) != 2 || list[0].CredentialID != "cred-a" || list[1].CredentialID != "cred-b" {
		t.Fatalf("user-1 list = %+v, want cred-a then cred-b", list)
	}
	if len(g.List("user-9")) != 0 {
		t.Fatal("unknown user returned credentials")
	}
	rec, ok := g.Get("cred-a")
	if !ok {
		t.Fatal("Get missed cred-a")
	}
	rec.UserID = "tampered"
	again, ok := g.Get("cred-a")
	if !ok || again.UserID != "user-1" {
		t.Fatalf("record after caller mutation = %+v/%v, want user-1", again, ok)
	}
	list[0].UserID = "tampered"
	if g.List("user-1")[0].UserID != "user-1" {
		t.Fatal("mutating the list changed stored state")
	}
	if _, ok := g.Get("cred-missing"); ok {
		t.Fatal("Get reported an unknown credential")
	}
}

func TestStatsCountsStates(t *testing.T) {
	g := newBackupGuard(8)
	mustRegister(t, g, "cred-a", "user-1")
	mustRegister(t, g, "cred-b", "user-1")
	mustRegister(t, g, "cred-c", "user-1")
	mustRegister(t, g, "cred-d", "user-1")
	mustActivate(t, g, "cred-a")
	mustActivate(t, g, "cred-b")
	mustEligible(t, g, "cred-a", 2)
	if err := g.Revoke("cred-c"); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	stats := g.Stats()
	want := impl.BackupStats{Total: 4, Pending: 1, Active: 2, Revoked: 1, Eligible: 1, Synced: 0}
	if stats != want {
		t.Fatalf("stats = %+v, want %+v", stats, want)
	}
}

func TestConcurrentMarkSyncedSingleWinner(t *testing.T) {
	g := newBackupGuard(4)
	mustRegister(t, g, "cred-1", "user-1")
	mustActivate(t, g, "cred-1")
	mustEligible(t, g, "cred-1", 2)

	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := g.MarkSynced("cred-1", 3, true)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	successes := 0
	conflicts := 0
	for err := range errs {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, impl.ErrVersionConflict):
			conflicts++
		default:
			t.Fatalf("unexpected sync error = %v", err)
		}
	}
	if successes != 1 || conflicts != workers-1 {
		t.Fatalf("successes/conflicts = %d/%d, want 1/%d", successes, conflicts, workers-1)
	}
	rec, ok := g.Get("cred-1")
	if !ok || !rec.BackupState || rec.Version != 4 {
		t.Fatalf("record after concurrent sync = %+v/%v, want synced version 4", rec, ok)
	}
}

func TestSnapshotRestorePreservesRecords(t *testing.T) {
	g := newBackupGuard(4)
	mustRegister(t, g, "cred-a", "user-1")
	mustActivate(t, g, "cred-a")
	eligible := mustEligible(t, g, "cred-a", 2)
	bound, err := g.RecordAssertion("cred-a", "device-a", eligible.Version, 7)
	if err != nil {
		t.Fatalf("RecordAssertion failed: %v", err)
	}
	mustRegister(t, g, "cred-b", "user-1")
	mustActivate(t, g, "cred-b")
	if err := g.Revoke("cred-b"); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newBackupGuard(1)
	restored.SetNow(backupNow.Add(time.Hour))
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != g.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), g.Config())
	}
	recA, ok := restored.Get("cred-a")
	if !ok || !reflect.DeepEqual(recA, bound) {
		t.Fatalf("restored cred-a = %+v, want %+v", recA, bound)
	}
	recB, ok := restored.Get("cred-b")
	if !ok || recB.Status != "revoked" {
		t.Fatalf("restored cred-b = %+v/%v, want revoked", recB, ok)
	}
	if restored.Stats() != g.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), g.Stats())
	}
	if !reflect.DeepEqual(restored.List("user-1"), g.List("user-1")) {
		t.Fatalf("restored list = %+v, want %+v", restored.List("user-1"), g.List("user-1"))
	}
	next, err := restored.RecordAssertion("cred-a", "device-a", recA.Version, 8)
	if err != nil || next.SignCount != 8 {
		t.Fatalf("assertion after restore = %+v/%v, want counter 8", next, err)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	g := newBackupGuard(4)
	mustRegister(t, g, "cred-1", "user-1")
	mustActivate(t, g, "cred-1")
	before, ok := g.Get("cred-1")
	if !ok {
		t.Fatal("credential missing before the bad restore")
	}
	if err := g.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	after, ok := g.Get("cred-1")
	if !ok || !reflect.DeepEqual(before, after) {
		t.Fatalf("record after bad restore = %+v, want %+v", after, before)
	}
}

func TestRestoreKeepsRevokedTerminal(t *testing.T) {
	g := newBackupGuard(4)
	mustRegister(t, g, "cred-1", "user-1")
	mustActivate(t, g, "cred-1")
	if err := g.Revoke("cred-1"); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newBackupGuard(2)
	restored.SetNow(backupNow)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	rec, ok := restored.Get("cred-1")
	if !ok || rec.Status != "revoked" || rec.Version != 3 {
		t.Fatalf("restored revoked record = %+v/%v, want revoked version 3", rec, ok)
	}
	if err := restored.Activate("cred-1"); !errors.Is(err, impl.ErrCredentialRevoked) {
		t.Fatalf("activation after restore error = %v, want ErrCredentialRevoked", err)
	}
	if err := restored.Revoke("cred-1"); err != nil {
		t.Fatalf("repeated revoke after restore failed: %v", err)
	}
}

func TestConcurrentRevokeAndAssertion(t *testing.T) {
	g := newBackupGuard(4)
	mustRegister(t, g, "cred-1", "user-1")
	mustActivate(t, g, "cred-1")
	mustEligible(t, g, "cred-1", 2)

	const workers = 12
	var wg sync.WaitGroup
	errs := make(chan error, workers+1)
	wg.Add(1)
	go func() {
		defer wg.Done()
		errs <- g.Revoke("cred-1")
	}()
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := g.RecordAssertion("cred-1", "device-a", 3, 100)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err == nil || errors.Is(err, impl.ErrVersionConflict) || errors.Is(err, impl.ErrCredentialRevoked) {
			continue
		}
		t.Fatalf("unexpected concurrent result = %v", err)
	}
	rec, ok := g.Get("cred-1")
	if !ok || rec.Status != "revoked" {
		t.Fatalf("record after concurrent revoke = %+v/%v, want revoked", rec, ok)
	}
	if err := g.Activate("cred-1"); !errors.Is(err, impl.ErrCredentialRevoked) {
		t.Fatalf("activation after concurrent revoke error = %v, want ErrCredentialRevoked", err)
	}
}
