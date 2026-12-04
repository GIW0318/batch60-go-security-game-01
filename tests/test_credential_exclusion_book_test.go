package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch60-go-safety-auth-11"
)

var exclusionNow = time.Date(2026, 10, 6, 9, 15, 0, 0, time.UTC)

func newBook(max int) *impl.CredentialExclusionBook {
	b := impl.NewCredentialExclusionBook(impl.ExclusionConfig{MaxExclusionsPerAccount: max})
	b.SetNow(exclusionNow)
	return b
}

func mustRegister(t *testing.T, b *impl.CredentialExclusionBook, accountID, credentialID, displayName string) impl.CredentialRecord {
	t.Helper()
	rec, err := b.Register(accountID, credentialID, displayName)
	if err != nil {
		t.Fatalf("Register(%q, %q) failed: %v", accountID, credentialID, err)
	}
	return rec
}

func mustExclude(t *testing.T, b *impl.CredentialExclusionBook, accountID, credentialID string) impl.CredentialRecord {
	t.Helper()
	rec, err := b.Exclude(accountID, credentialID)
	if err != nil {
		t.Fatalf("Exclude(%q, %q) failed: %v", accountID, credentialID, err)
	}
	return rec
}

func TestRegisterValidatesAndCreatesRecord(t *testing.T) {
	b := newBook(0)
	if _, err := b.Register("", "cred-1", "phone"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank account error = %v, want ErrInvalidRequest", err)
	}
	if _, err := b.Register("acct-1", " ", "phone"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank credential error = %v, want ErrInvalidRequest", err)
	}
	rec := mustRegister(t, b, "acct-1", "cred-1", "phone")
	if rec.AccountID != "acct-1" || rec.CredentialID != "cred-1" || rec.DisplayName != "phone" {
		t.Fatalf("record identity = %+v, want acct-1/cred-1/phone", rec)
	}
	if rec.State != impl.CredentialStateActive {
		t.Fatalf("state = %q, want %q", rec.State, impl.CredentialStateActive)
	}
	if !rec.CreatedAt.Equal(exclusionNow) {
		t.Fatalf("created at = %v, want %v", rec.CreatedAt, exclusionNow)
	}
	if stats := b.Stats(); stats.Accounts != 1 || stats.Active != 1 || stats.Excluded != 0 || stats.Released != 0 {
		t.Fatalf("stats = %+v, want one active credential", stats)
	}
}

func TestRegisterIsIdempotentForSameAccount(t *testing.T) {
	b := newBook(0)
	first := mustRegister(t, b, "acct-1", "cred-1", "phone")
	b.SetNow(exclusionNow.Add(time.Hour))
	second := mustRegister(t, b, "acct-1", "cred-1", "tablet")
	if second.DisplayName != first.DisplayName {
		t.Fatalf("display name after repeat = %q, want %q", second.DisplayName, first.DisplayName)
	}
	if !second.CreatedAt.Equal(first.CreatedAt) {
		t.Fatalf("created at after repeat = %v, want %v", second.CreatedAt, first.CreatedAt)
	}
	if stats := b.Stats(); stats.Active != 1 || stats.Accounts != 1 {
		t.Fatalf("stats = %+v, want one active credential", stats)
	}
}

func TestRegisterRejectsCredentialBoundElsewhere(t *testing.T) {
	b := newBook(0)
	mustRegister(t, b, "acct-1", "cred-1", "phone")
	if _, err := b.Register("acct-2", "cred-1", "laptop"); !errors.Is(err, impl.ErrCredentialConflict) {
		t.Fatalf("second account error = %v, want ErrCredentialConflict", err)
	}
	if _, ok := b.Lookup("acct-2", "cred-1"); ok {
		t.Fatal("conflicting registration created a record")
	}
	if stats := b.Stats(); stats.Active != 1 || stats.Accounts != 1 {
		t.Fatalf("stats = %+v, want one active credential and one account", stats)
	}
}

func TestAuthenticateReflectsState(t *testing.T) {
	b := newBook(0)
	if _, err := b.Authenticate("acct-1", "cred-1"); !errors.Is(err, impl.ErrCredentialNotFound) {
		t.Fatalf("unknown credential error = %v, want ErrCredentialNotFound", err)
	}
	mustRegister(t, b, "acct-1", "cred-1", "phone")
	if rec, err := b.Authenticate("acct-1", "cred-1"); err != nil || rec.State != impl.CredentialStateActive {
		t.Fatalf("active authenticate = %+v/%v, want active record", rec, err)
	}
	mustExclude(t, b, "acct-1", "cred-1")
	if _, err := b.Authenticate("acct-1", "cred-1"); !errors.Is(err, impl.ErrCredentialExcluded) {
		t.Fatalf("excluded authenticate error = %v, want ErrCredentialExcluded", err)
	}
	if _, err := b.Authenticate("acct-1", ""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank credential error = %v, want ErrInvalidRequest", err)
	}
}

func TestExcludeMovesActiveToExcluded(t *testing.T) {
	b := newBook(0)
	mustRegister(t, b, "acct-1", "cred-1", "phone")
	rec := mustExclude(t, b, "acct-1", "cred-1")
	if rec.State != impl.CredentialStateExcluded {
		t.Fatalf("state = %q, want %q", rec.State, impl.CredentialStateExcluded)
	}
	if !rec.ExcludedAt.Equal(exclusionNow) {
		t.Fatalf("excluded at = %v, want %v", rec.ExcludedAt, exclusionNow)
	}
	again := mustExclude(t, b, "acct-1", "cred-1")
	if again.State != impl.CredentialStateExcluded || !again.ExcludedAt.Equal(rec.ExcludedAt) {
		t.Fatalf("repeat exclusion = %+v, want unchanged %+v", again, rec)
	}
	if _, err := b.Exclude("acct-1", "cred-missing"); !errors.Is(err, impl.ErrCredentialNotFound) {
		t.Fatalf("unknown exclusion error = %v, want ErrCredentialNotFound", err)
	}
	if stats := b.Stats(); stats.Excluded != 1 || stats.Exclusions != 1 {
		t.Fatalf("stats = %+v, want one exclusion", stats)
	}
}

func TestExclusionBudgetIsPerAccount(t *testing.T) {
	b := newBook(1)
	mustRegister(t, b, "acct-1", "cred-1", "phone")
	mustRegister(t, b, "acct-1", "cred-2", "tablet")
	mustRegister(t, b, "acct-2", "cred-3", "laptop")
	mustExclude(t, b, "acct-1", "cred-1")
	if _, err := b.Exclude("acct-1", "cred-2"); !errors.Is(err, impl.ErrExclusionBudget) {
		t.Fatalf("budget error = %v, want ErrExclusionBudget", err)
	}
	if rec, ok := b.Lookup("acct-1", "cred-2"); !ok || rec.State != impl.CredentialStateActive {
		t.Fatalf("rejected exclusion changed record = %+v/%v", rec, ok)
	}
	if stats := b.Stats(); stats.Exclusions != 1 || stats.BudgetRejections != 1 {
		t.Fatalf("stats = %+v, want one exclusion and one rejection", stats)
	}
	mustExclude(t, b, "acct-2", "cred-3")
	if stats := b.Stats(); stats.Exclusions != 2 || stats.Excluded != 2 {
		t.Fatalf("per-account budget stats = %+v, want two exclusions", stats)
	}
}

func TestReleaseFreesBudgetAndKeepsRecord(t *testing.T) {
	b := newBook(1)
	mustRegister(t, b, "acct-1", "cred-1", "phone")
	mustRegister(t, b, "acct-1", "cred-2", "tablet")
	mustExclude(t, b, "acct-1", "cred-1")
	if _, err := b.Exclude("acct-1", "cred-2"); !errors.Is(err, impl.ErrExclusionBudget) {
		t.Fatalf("budget error = %v, want ErrExclusionBudget", err)
	}
	rec, err := b.Release("acct-1", "cred-1")
	if err != nil {
		t.Fatalf("Release failed: %v", err)
	}
	if rec.State != impl.CredentialStateReleased {
		t.Fatalf("released state = %q, want %q", rec.State, impl.CredentialStateReleased)
	}
	if !rec.ReleasedAt.Equal(exclusionNow) {
		t.Fatalf("released at = %v, want %v", rec.ReleasedAt, exclusionNow)
	}
	again, err := b.Release("acct-1", "cred-1")
	if err != nil || again.State != impl.CredentialStateReleased {
		t.Fatalf("repeat release = %+v/%v, want released record", again, err)
	}
	if _, err := b.Release("acct-1", "cred-2"); !errors.Is(err, impl.ErrNotExcluded) {
		t.Fatalf("release active error = %v, want ErrNotExcluded", err)
	}
	mustExclude(t, b, "acct-1", "cred-2")
	if stats := b.Stats(); stats.Released != 1 || stats.Excluded != 1 || stats.Exclusions != 1 {
		t.Fatalf("stats = %+v, want one released and one excluded", stats)
	}
}

func TestReleasedCredentialCannotBeUsedOrExcluded(t *testing.T) {
	b := newBook(0)
	mustRegister(t, b, "acct-1", "cred-1", "phone")
	mustExclude(t, b, "acct-1", "cred-1")
	if _, err := b.Release("acct-1", "cred-1"); err != nil {
		t.Fatalf("Release failed: %v", err)
	}
	if _, err := b.Authenticate("acct-1", "cred-1"); !errors.Is(err, impl.ErrCredentialReleased) {
		t.Fatalf("released authenticate error = %v, want ErrCredentialReleased", err)
	}
	if _, err := b.Exclude("acct-1", "cred-1"); !errors.Is(err, impl.ErrCredentialReleased) {
		t.Fatalf("released exclusion error = %v, want ErrCredentialReleased", err)
	}
	rec, ok := b.Lookup("acct-1", "cred-1")
	if !ok || rec.State != impl.CredentialStateReleased {
		t.Fatalf("lookup = %+v/%v, want a released record", rec, ok)
	}
	if stats := b.Stats(); stats.Released != 1 || stats.Exclusions != 0 {
		t.Fatalf("stats = %+v, want one released record and no exclusions", stats)
	}
}

func TestListExclusionsIsDeterministic(t *testing.T) {
	b := newBook(0)
	mustRegister(t, b, "acct-1", "cred-b", "phone")
	mustRegister(t, b, "acct-1", "cred-a", "tablet")
	mustRegister(t, b, "acct-1", "cred-c", "laptop")
	mustRegister(t, b, "acct-2", "cred-d", "watch")
	mustExclude(t, b, "acct-1", "cred-b")
	mustExclude(t, b, "acct-1", "cred-a")
	list, err := b.ListExclusions("acct-1")
	if err != nil {
		t.Fatalf("ListExclusions failed: %v", err)
	}
	if len(list) != 2 || list[0].CredentialID != "cred-a" || list[1].CredentialID != "cred-b" {
		t.Fatalf("exclusion order = %+v, want cred-a then cred-b", list)
	}
	if _, err := b.ListExclusions("acct-missing"); !errors.Is(err, impl.ErrAccountNotFound) {
		t.Fatalf("unknown account error = %v, want ErrAccountNotFound", err)
	}
	empty, err := b.ListExclusions("acct-2")
	if err != nil {
		t.Fatalf("empty account error = %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("empty account list = %+v, want no entries", empty)
	}
}

func TestConcurrentRegisterDistinctCredentials(t *testing.T) {
	b := newBook(0)
	const workers = 16
	var wg sync.WaitGroup
	records := make(chan impl.CredentialRecord, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		accountID := "acct-" + string(rune('a'+i))
		credentialID := "cred-" + string(rune('a'+i))
		go func() {
			defer wg.Done()
			rec, err := b.Register(accountID, credentialID, "device")
			if err != nil {
				errs <- err
				return
			}
			records <- rec
		}()
	}
	wg.Wait()
	close(records)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent registration error = %v, want nil", err)
	}
	seen := make(map[string]bool)
	for rec := range records {
		if rec.CredentialID == "" || rec.State != impl.CredentialStateActive {
			t.Fatalf("registered record = %+v, want an active credential", rec)
		}
		if seen[rec.CredentialID] {
			t.Fatalf("duplicate credential id %q", rec.CredentialID)
		}
		seen[rec.CredentialID] = true
	}
	if len(seen) != workers {
		t.Fatalf("registered credentials = %d, want %d", len(seen), workers)
	}
	if stats := b.Stats(); stats.Active != workers || stats.Accounts != workers {
		t.Fatalf("stats after concurrent registration = %+v, want %d active credentials", stats, workers)
	}
}

func TestConcurrentExcludeRespectsBudget(t *testing.T) {
	b := newBook(2)
	const workers = 8
	for i := 0; i < workers; i++ {
		mustRegister(t, b, "acct-1", "cred-"+string(rune('a'+i)), "device")
	}
	var wg sync.WaitGroup
	results := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		credentialID := "cred-" + string(rune('a'+i))
		go func() {
			defer wg.Done()
			_, err := b.Exclude("acct-1", credentialID)
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	excluded, rejected := 0, 0
	for err := range results {
		switch {
		case err == nil:
			excluded++
		case errors.Is(err, impl.ErrExclusionBudget):
			rejected++
		default:
			t.Fatalf("concurrent exclusion error = %v", err)
		}
	}
	if excluded != 2 || rejected != workers-2 {
		t.Fatalf("excluded/rejected = %d/%d, want 2/%d", excluded, rejected, workers-2)
	}
	if stats := b.Stats(); stats.Excluded != 2 || stats.Exclusions != 2 || stats.BudgetRejections != workers-2 {
		t.Fatalf("stats after concurrent exclusion = %+v, want two exclusions", stats)
	}
}

func TestSnapshotRestorePreservesStates(t *testing.T) {
	b := newBook(5)
	mustRegister(t, b, "acct-1", "cred-a", "phone")
	mustRegister(t, b, "acct-2", "cred-b", "tablet")
	mustExclude(t, b, "acct-2", "cred-b")
	mustRegister(t, b, "acct-3", "cred-c", "laptop")
	mustExclude(t, b, "acct-3", "cred-c")
	if _, err := b.Release("acct-3", "cred-c"); err != nil {
		t.Fatalf("Release failed: %v", err)
	}
	data, err := b.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewCredentialExclusionBook(impl.ExclusionConfig{MaxExclusionsPerAccount: 1})
	restored.SetNow(exclusionNow.Add(3 * time.Hour))
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != b.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), b.Config())
	}
	if rec, ok := restored.Lookup("acct-1", "cred-a"); !ok || rec.State != impl.CredentialStateActive {
		t.Fatalf("restored active record = %+v/%v", rec, ok)
	}
	if rec, ok := restored.Lookup("acct-2", "cred-b"); !ok || rec.State != impl.CredentialStateExcluded {
		t.Fatalf("restored excluded record = %+v/%v", rec, ok)
	}
	if rec, ok := restored.Lookup("acct-3", "cred-c"); !ok || rec.State != impl.CredentialStateReleased {
		t.Fatalf("restored released record = %+v/%v", rec, ok)
	}
	if restored.Stats() != b.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), b.Stats())
	}
	if _, err := restored.Authenticate("acct-1", "cred-a"); err != nil {
		t.Fatalf("authenticate after restore failed: %v", err)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	b := newBook(0)
	mustRegister(t, b, "acct-1", "cred-1", "phone")
	if err := b.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := b.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	rec, ok := b.Lookup("acct-1", "cred-1")
	if !ok || rec.State != impl.CredentialStateActive {
		t.Fatalf("record after bad restore = %+v/%v, want active", rec, ok)
	}
	if _, err := b.Authenticate("acct-1", "cred-1"); err != nil {
		t.Fatalf("authenticate after bad restore failed: %v", err)
	}
}

func TestStatsCountsAllStates(t *testing.T) {
	b := newBook(1)
	mustRegister(t, b, "acct-a", "cred-a1", "phone")
	mustRegister(t, b, "acct-a", "cred-a2", "tablet")
	mustRegister(t, b, "acct-b", "cred-b1", "laptop")
	mustExclude(t, b, "acct-a", "cred-a1")
	if _, err := b.Exclude("acct-a", "cred-a2"); !errors.Is(err, impl.ErrExclusionBudget) {
		t.Fatalf("budget error = %v, want ErrExclusionBudget", err)
	}
	mustExclude(t, b, "acct-b", "cred-b1")
	if _, err := b.Release("acct-a", "cred-a1"); err != nil {
		t.Fatalf("Release failed: %v", err)
	}
	mustExclude(t, b, "acct-a", "cred-a2")
	stats := b.Stats()
	want := impl.ExclusionStats{
		Accounts:         2,
		Active:           0,
		Excluded:         2,
		Released:         1,
		Exclusions:       2,
		BudgetRejections: 1,
	}
	if stats != want {
		t.Fatalf("stats = %+v, want %+v", stats, want)
	}
}

func TestConfigAndClock(t *testing.T) {
	b := impl.NewCredentialExclusionBook(impl.ExclusionConfig{MaxExclusionsPerAccount: 3})
	if b.Config().MaxExclusionsPerAccount != 3 {
		t.Fatalf("config = %+v, want bound 3", b.Config())
	}
	b.SetNow(exclusionNow)
	first := mustRegister(t, b, "acct-1", "cred-1", "phone")
	if !first.CreatedAt.Equal(exclusionNow) {
		t.Fatalf("first created at = %v, want %v", first.CreatedAt, exclusionNow)
	}
	late := exclusionNow.Add(90 * time.Minute)
	b.SetNow(late)
	second := mustRegister(t, b, "acct-1", "cred-2", "tablet")
	if !second.CreatedAt.Equal(late) {
		t.Fatalf("second created at = %v, want %v", second.CreatedAt, late)
	}
	if stats := b.Stats(); stats.Active != 2 || stats.Accounts != 1 {
		t.Fatalf("stats = %+v, want two active credentials", stats)
	}
}
