package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	impl "gsb/batch60-go-safety-auth-02"
)

var logoutNow = time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)

func newLogoutLedger(max int) *impl.LogoutTokenLedger {
	l := impl.NewLogoutTokenLedger(impl.LogoutLedgerConfig{MaxEntries: max})
	l.SetNow(logoutNow)
	return l
}

func mustIssue(t *testing.T, l *impl.LogoutTokenLedger, issuer, jti string, expiresAt time.Time) {
	t.Helper()
	if err := l.RecordIssued(issuer, jti, expiresAt); err != nil {
		t.Fatalf("RecordIssued(%q, %q) failed: %v", issuer, jti, err)
	}
}

func mustConsume(t *testing.T, l *impl.LogoutTokenLedger, issuer, jti string) {
	t.Helper()
	if err := l.Consume(issuer, jti); err != nil {
		t.Fatalf("Consume(%q, %q) failed: %v", issuer, jti, err)
	}
}

func TestRecordIssuedValidatesInput(t *testing.T) {
	l := newLogoutLedger(8)
	if err := l.RecordIssued("", "jti-1", logoutNow.Add(30*time.Minute)); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank issuer error = %v, want ErrInvalidRequest", err)
	}
	if err := l.RecordIssued("issuer-a", " ", logoutNow.Add(30*time.Minute)); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank jti error = %v, want ErrInvalidRequest", err)
	}
	if err := l.RecordIssued("issuer-a", "jti-1", logoutNow); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("expiry at clock error = %v, want ErrInvalidRequest", err)
	}
	if err := l.RecordIssued("issuer-a", "jti-1", logoutNow.Add(-time.Minute)); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("past expiry error = %v, want ErrInvalidRequest", err)
	}
	mustIssue(t, l, "issuer-a", "jti-1", logoutNow.Add(30*time.Minute))
	rec, ok := l.Lookup("issuer-a", "jti-1")
	if !ok || rec.Status != impl.TokenStatusIssued || !rec.IssuedAt.Equal(logoutNow) {
		t.Fatalf("issued record = %+v/%v, want issued at %v", rec, ok, logoutNow)
	}
	if !rec.ExpiresAt.Equal(logoutNow.Add(30*time.Minute)) || !rec.ConsumedAt.IsZero() {
		t.Fatalf("issued record times = %+v, want the requested expiry without consumption", rec)
	}
}

func TestRecordIssuedIsIdempotent(t *testing.T) {
	l := newLogoutLedger(8)
	mustIssue(t, l, "issuer-a", "jti-1", logoutNow.Add(30*time.Minute))
	before, ok := l.Lookup("issuer-a", "jti-1")
	if !ok {
		t.Fatal("issued token missing")
	}
	if err := l.RecordIssued("issuer-a", "jti-1", logoutNow.Add(time.Hour)); err != nil {
		t.Fatalf("repeated issuance failed: %v", err)
	}
	after, ok := l.Lookup("issuer-a", "jti-1")
	if !ok || !reflect.DeepEqual(before, after) {
		t.Fatalf("record after repeated issuance = %+v, want %+v", after, before)
	}
	if stats := l.Stats(); stats.Issued != 1 {
		t.Fatalf("stats = %+v, want one issued token", stats)
	}
}

func TestConsumeMarksTokenConsumed(t *testing.T) {
	l := newLogoutLedger(8)
	mustIssue(t, l, "issuer-a", "jti-1", logoutNow.Add(time.Hour))
	mustConsume(t, l, "issuer-a", "jti-1")
	rec, ok := l.Lookup("issuer-a", "jti-1")
	if !ok || rec.Status != impl.TokenStatusConsumed || !rec.ConsumedAt.Equal(logoutNow) {
		t.Fatalf("consumed record = %+v/%v, want consumed at %v", rec, ok, logoutNow)
	}
	stats := l.Stats()
	if stats.Consumed != 1 || stats.Issued != 0 || stats.Expired != 0 || stats.Issuers != 1 {
		t.Fatalf("stats = %+v, want one consumed token from one issuer", stats)
	}
}

func TestConsumeRejectsReplay(t *testing.T) {
	l := newLogoutLedger(8)
	mustIssue(t, l, "issuer-a", "jti-1", logoutNow.Add(time.Hour))
	mustConsume(t, l, "issuer-a", "jti-1")
	if err := l.Consume("issuer-a", "jti-1"); !errors.Is(err, impl.ErrTokenReplayed) {
		t.Fatalf("replay error = %v, want ErrTokenReplayed", err)
	}
	rec, ok := l.Lookup("issuer-a", "jti-1")
	if !ok || rec.Status != impl.TokenStatusConsumed || !rec.ConsumedAt.Equal(logoutNow) {
		t.Fatalf("record after replay = %+v/%v, want the original consumption", rec, ok)
	}
}

func TestConsumeUnknownToken(t *testing.T) {
	l := newLogoutLedger(8)
	if err := l.Consume("issuer-a", "jti-missing"); !errors.Is(err, impl.ErrTokenUnknown) {
		t.Fatalf("unknown token error = %v, want ErrTokenUnknown", err)
	}
	if stats := l.Stats(); stats.Issued != 0 || stats.Consumed != 0 || stats.Expired != 0 {
		t.Fatalf("stats after unknown consumption = %+v, want an empty ledger", stats)
	}
}

func TestConsumeExpiredToken(t *testing.T) {
	l := newLogoutLedger(8)
	mustIssue(t, l, "issuer-a", "jti-1", logoutNow.Add(10*time.Minute))
	l.SetNow(logoutNow.Add(20 * time.Minute))
	if err := l.Consume("issuer-a", "jti-1"); !errors.Is(err, impl.ErrTokenExpired) {
		t.Fatalf("expired consumption error = %v, want ErrTokenExpired", err)
	}
	rec, ok := l.Lookup("issuer-a", "jti-1")
	if !ok || rec.Status != impl.TokenStatusExpired || !rec.ConsumedAt.IsZero() {
		t.Fatalf("expired record = %+v/%v, want expired without consumption", rec, ok)
	}
	if err := l.Consume("issuer-a", "jti-1"); !errors.Is(err, impl.ErrTokenExpired) {
		t.Fatalf("repeated expired consumption error = %v, want ErrTokenExpired", err)
	}
	if stats := l.Stats(); stats.Expired != 1 || stats.Consumed != 0 {
		t.Fatalf("stats after expiry = %+v, want one expired token", stats)
	}
}

func TestReissueAfterConsumeRejected(t *testing.T) {
	l := newLogoutLedger(8)
	mustIssue(t, l, "issuer-a", "jti-1", logoutNow.Add(time.Hour))
	mustConsume(t, l, "issuer-a", "jti-1")
	if err := l.RecordIssued("issuer-a", "jti-1", logoutNow.Add(2*time.Hour)); !errors.Is(err, impl.ErrTokenReplayed) {
		t.Fatalf("reissue error = %v, want ErrTokenReplayed", err)
	}
	rec, ok := l.Lookup("issuer-a", "jti-1")
	if !ok || rec.Status != impl.TokenStatusConsumed {
		t.Fatalf("record after reissue = %+v/%v, want still consumed", rec, ok)
	}
}

func TestSweepExpiresIssuedTokens(t *testing.T) {
	l := newLogoutLedger(8)
	mustIssue(t, l, "issuer-a", "jti-long", logoutNow.Add(time.Hour))
	mustIssue(t, l, "issuer-a", "jti-short", logoutNow.Add(5*time.Minute))
	mustIssue(t, l, "issuer-a", "jti-used", logoutNow.Add(time.Hour))
	mustConsume(t, l, "issuer-a", "jti-used")
	l.SetNow(logoutNow.Add(10 * time.Minute))
	if changed := l.Sweep(); changed != 1 {
		t.Fatalf("Sweep changed %d records, want 1", changed)
	}
	short, _ := l.Lookup("issuer-a", "jti-short")
	long, _ := l.Lookup("issuer-a", "jti-long")
	used, _ := l.Lookup("issuer-a", "jti-used")
	if short.Status != impl.TokenStatusExpired {
		t.Fatalf("short token status = %q, want expired", short.Status)
	}
	if long.Status != impl.TokenStatusIssued {
		t.Fatalf("long token status = %q, want issued", long.Status)
	}
	if used.Status != impl.TokenStatusConsumed {
		t.Fatalf("used token status = %q, want consumed", used.Status)
	}
	if changed := l.Sweep(); changed != 0 {
		t.Fatalf("second Sweep changed %d records, want 0", changed)
	}
}

func TestLedgerBudgetRejectsNewTokens(t *testing.T) {
	l := newLogoutLedger(2)
	mustIssue(t, l, "issuer-a", "jti-1", logoutNow.Add(time.Hour))
	mustIssue(t, l, "issuer-a", "jti-2", logoutNow.Add(time.Hour))
	if err := l.RecordIssued("issuer-a", "jti-3", logoutNow.Add(time.Hour)); !errors.Is(err, impl.ErrLedgerBudget) {
		t.Fatalf("budget error = %v, want ErrLedgerBudget", err)
	}
	if err := l.RecordIssued("issuer-a", "jti-1", logoutNow.Add(time.Hour)); err != nil {
		t.Fatalf("idempotent issuance at budget failed: %v", err)
	}
	mustConsume(t, l, "issuer-a", "jti-1")
	if err := l.RecordIssued("issuer-a", "jti-3", logoutNow.Add(time.Hour)); !errors.Is(err, impl.ErrLedgerBudget) {
		t.Fatalf("budget error after consumption = %v, want ErrLedgerBudget", err)
	}
	stats := l.Stats()
	if stats.Issued != 1 || stats.Consumed != 1 || stats.Expired != 0 {
		t.Fatalf("stats at budget = %+v, want one issued and one consumed token", stats)
	}
}

func TestLookupReturnsCopy(t *testing.T) {
	l := newLogoutLedger(8)
	mustIssue(t, l, "issuer-a", "jti-1", logoutNow.Add(time.Hour))
	rec, ok := l.Lookup("issuer-a", "jti-1")
	if !ok {
		t.Fatal("Lookup missed the issued token")
	}
	rec.Status = impl.TokenStatusExpired
	rec.JTI = "tampered"
	again, ok := l.Lookup("issuer-a", "jti-1")
	if !ok || again.Status != impl.TokenStatusIssued || again.JTI != "jti-1" {
		t.Fatalf("record after caller mutation = %+v/%v, want the issued token", again, ok)
	}
	if _, ok := l.Lookup("issuer-a", "jti-missing"); ok {
		t.Fatal("Lookup reported an unknown token")
	}
}

func TestStatsCountsStatusesAndIssuers(t *testing.T) {
	l := newLogoutLedger(8)
	mustIssue(t, l, "issuer-a", "jti-1", logoutNow.Add(10*time.Minute))
	mustIssue(t, l, "issuer-a", "jti-2", logoutNow.Add(10*time.Minute))
	mustIssue(t, l, "issuer-b", "jti-3", logoutNow.Add(time.Hour))
	mustConsume(t, l, "issuer-a", "jti-1")
	l.SetNow(logoutNow.Add(20 * time.Minute))
	if changed := l.Sweep(); changed != 1 {
		t.Fatalf("Sweep changed %d records, want 1", changed)
	}
	stats := l.Stats()
	want := impl.LogoutLedgerStats{Issued: 1, Consumed: 1, Expired: 1, Issuers: 2}
	if stats != want {
		t.Fatalf("stats = %+v, want %+v", stats, want)
	}
	if count := l.IssuerCount("issuer-a"); count != 2 {
		t.Fatalf("IssuerCount(issuer-a) = %d, want 2", count)
	}
	if count := l.IssuerCount("issuer-missing"); count != 0 {
		t.Fatalf("IssuerCount(issuer-missing) = %d, want 0", count)
	}
}

func TestConcurrentConsumeOnlyOnce(t *testing.T) {
	l := newLogoutLedger(8)
	mustIssue(t, l, "issuer-a", "jti-1", logoutNow.Add(time.Hour))

	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- l.Consume("issuer-a", "jti-1")
		}()
	}
	wg.Wait()
	close(errs)
	successes := 0
	replays := 0
	for err := range errs {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, impl.ErrTokenReplayed):
			replays++
		default:
			t.Fatalf("unexpected consumption error = %v", err)
		}
	}
	if successes != 1 || replays != workers-1 {
		t.Fatalf("successes/replays = %d/%d, want 1/%d", successes, replays, workers-1)
	}
	rec, ok := l.Lookup("issuer-a", "jti-1")
	if !ok || rec.Status != impl.TokenStatusConsumed {
		t.Fatalf("record after concurrent consumption = %+v/%v, want consumed", rec, ok)
	}
}

func TestSnapshotRestorePreservesLedger(t *testing.T) {
	l := newLogoutLedger(8)
	mustIssue(t, l, "issuer-a", "jti-used", logoutNow.Add(time.Hour))
	mustConsume(t, l, "issuer-a", "jti-used")
	mustIssue(t, l, "issuer-a", "jti-open", logoutNow.Add(time.Hour))
	mustIssue(t, l, "issuer-b", "jti-old", logoutNow.Add(5*time.Minute))
	l.SetNow(logoutNow.Add(10 * time.Minute))
	if changed := l.Sweep(); changed != 1 {
		t.Fatalf("Sweep changed %d records, want 1", changed)
	}
	usedBefore, ok := l.Lookup("issuer-a", "jti-used")
	if !ok {
		t.Fatal("consumed token missing before the snapshot")
	}
	data, err := l.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newLogoutLedger(1)
	restored.SetNow(logoutNow.Add(2 * time.Hour))
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != l.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), l.Config())
	}
	if restored.Stats() != l.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), l.Stats())
	}
	used, _ := restored.Lookup("issuer-a", "jti-used")
	open, _ := restored.Lookup("issuer-a", "jti-open")
	old, _ := restored.Lookup("issuer-b", "jti-old")
	if used.Status != impl.TokenStatusConsumed || open.Status != impl.TokenStatusIssued || old.Status != impl.TokenStatusExpired {
		t.Fatalf("restored statuses = %q/%q/%q, want consumed/issued/expired", used.Status, open.Status, old.Status)
	}
	if !used.ConsumedAt.Equal(usedBefore.ConsumedAt) {
		t.Fatalf("restored consumption time = %v, want %v", used.ConsumedAt, usedBefore.ConsumedAt)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	l := newLogoutLedger(8)
	mustIssue(t, l, "issuer-a", "jti-1", logoutNow.Add(time.Hour))
	before, ok := l.Lookup("issuer-a", "jti-1")
	if !ok {
		t.Fatal("token missing before the bad restore")
	}
	if err := l.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := l.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	after, ok := l.Lookup("issuer-a", "jti-1")
	if !ok || !reflect.DeepEqual(before, after) {
		t.Fatalf("record after bad restore = %+v, want %+v", after, before)
	}
}

func TestConcurrentRecordIssuedKeepsOneRecord(t *testing.T) {
	l := newLogoutLedger(8)

	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- l.RecordIssued("issuer-a", "jti-1", logoutNow.Add(time.Hour))
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent issuance error = %v, want nil", err)
		}
	}
	if stats := l.Stats(); stats.Issued != 1 || stats.Issuers != 1 {
		t.Fatalf("stats after concurrent issuance = %+v, want one issued token", stats)
	}
	if count := l.IssuerCount("issuer-a"); count != 1 {
		t.Fatalf("IssuerCount = %d, want 1", count)
	}
}
