package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch60-go-safety-auth-13"
)

var bindingNow = time.Date(2026, 10, 8, 11, 45, 0, 0, time.UTC)

func newBindings(max int) *impl.CertSubjectBinding {
	b := impl.NewCertSubjectBinding(impl.BindingConfig{MaxRenewalsPerBinding: max})
	b.SetNow(bindingNow)
	return b
}

func mustBind(t *testing.T, b *impl.CertSubjectBinding, accountID, subject string, version int) impl.SubjectBinding {
	t.Helper()
	rec, err := b.Bind(accountID, subject, version)
	if err != nil {
		t.Fatalf("Bind(%q, %q, %d) failed: %v", accountID, subject, version, err)
	}
	return rec
}

func TestBindCreatesBindingAndValidates(t *testing.T) {
	b := newBindings(0)
	if _, err := b.Bind("", "svc.example.com", 1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank account error = %v, want ErrInvalidRequest", err)
	}
	if _, err := b.Bind("acct-1", " ", 1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank subject error = %v, want ErrInvalidRequest", err)
	}
	for _, pattern := range []string{"*", "a.*.com", "svc..example.com"} {
		if _, err := b.Bind("acct-1", pattern, 1); !errors.Is(err, impl.ErrInvalidRequest) {
			t.Fatalf("invalid pattern %q error = %v, want ErrInvalidRequest", pattern, err)
		}
	}
	if _, err := b.Bind("acct-1", "svc.example.com", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero version error = %v, want ErrInvalidRequest", err)
	}
	rec := mustBind(t, b, "acct-1", "*.example.com", 1)
	if rec.AccountID != "acct-1" || rec.Subject != "*.example.com" || rec.Version != 1 {
		t.Fatalf("binding = %+v, want acct-1 at version 1", rec)
	}
	if rec.State != impl.BindingStateBound || rec.Renewals != 0 {
		t.Fatalf("binding position = %+v, want bound without renewals", rec)
	}
	if !rec.CreatedAt.Equal(bindingNow) || !rec.UpdatedAt.Equal(bindingNow) {
		t.Fatalf("timestamps = %v/%v, want %v", rec.CreatedAt, rec.UpdatedAt, bindingNow)
	}
	if _, err := b.Bind("acct-1", "other.example.com", 2); !errors.Is(err, impl.ErrBindingExists) {
		t.Fatalf("duplicate bind error = %v, want ErrBindingExists", err)
	}
	if stats := b.Stats(); stats.Accounts != 1 || stats.Active != 1 {
		t.Fatalf("stats = %+v, want one active binding", stats)
	}
}

func TestSubjectMatchesExactAndSingleLabelWildcard(t *testing.T) {
	b := newBindings(0)
	if !b.SubjectMatches("svc.example.com", "SVC.EXAMPLE.COM") {
		t.Fatal("exact subject did not match case-insensitively")
	}
	if b.SubjectMatches("svc.example.com", "api.example.com") {
		t.Fatal("exact subject matched a different host")
	}
	if !b.SubjectMatches("*.example.com", "svc.example.com") {
		t.Fatal("wildcard subject did not match a single label")
	}
	if b.SubjectMatches("*.example.com", "svc.other.com") {
		t.Fatal("wildcard subject matched an unrelated host")
	}
	if b.SubjectMatches("*", "svc.example.com") {
		t.Fatal("invalid wildcard pattern matched a host")
	}
	if b.SubjectMatches("", "svc.example.com") {
		t.Fatal("empty pattern matched a host")
	}
}

func TestAuthorizeChecksVersionAndHost(t *testing.T) {
	b := newBindings(0)
	mustBind(t, b, "acct-1", "svc.example.com", 1)
	if err := b.Authorize("acct-1", 1, "svc.example.com"); err != nil {
		t.Fatalf("authorize failed: %v", err)
	}
	if err := b.Authorize("acct-1", 1, "api.example.com"); !errors.Is(err, impl.ErrSubjectMismatch) {
		t.Fatalf("host mismatch error = %v, want ErrSubjectMismatch", err)
	}
	if err := b.Authorize("acct-1", 2, "svc.example.com"); !errors.Is(err, impl.ErrStaleVersion) {
		t.Fatalf("stale version error = %v, want ErrStaleVersion", err)
	}
	if err := b.Authorize("acct-missing", 1, "svc.example.com"); !errors.Is(err, impl.ErrBindingNotFound) {
		t.Fatalf("unknown account error = %v, want ErrBindingNotFound", err)
	}
	if err := b.Authorize("acct-1", 0, "svc.example.com"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero version error = %v, want ErrInvalidRequest", err)
	}
	if err := b.Authorize("acct-1", 1, ""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank host error = %v, want ErrInvalidRequest", err)
	}
	if stats := b.Stats(); stats.Allowed != 1 {
		t.Fatalf("allowed writes = %d, want 1", stats.Allowed)
	}
}

func TestRenewAdvancesVersionAndRetiresOld(t *testing.T) {
	b := newBindings(0)
	mustBind(t, b, "acct-1", "svc.example.com", 1)
	rec, err := b.Renew("acct-1", 1, 2, "")
	if err != nil {
		t.Fatalf("Renew failed: %v", err)
	}
	if rec.Version != 2 || rec.Renewals != 1 || rec.State != impl.BindingStateBound {
		t.Fatalf("renewed binding = %+v, want version 2 with one renewal", rec)
	}
	if !rec.UpdatedAt.Equal(bindingNow) {
		t.Fatalf("renewed at = %v, want %v", rec.UpdatedAt, bindingNow)
	}
	if err := b.Authorize("acct-1", 1, "svc.example.com"); !errors.Is(err, impl.ErrStaleVersion) {
		t.Fatalf("old version authorize error = %v, want ErrStaleVersion", err)
	}
	if err := b.Authorize("acct-1", 2, "svc.example.com"); err != nil {
		t.Fatalf("new version authorize failed: %v", err)
	}
	if _, err := b.Renew("acct-1", 1, 3, ""); !errors.Is(err, impl.ErrVersionConflict) {
		t.Fatalf("stale renewal error = %v, want ErrVersionConflict", err)
	}
	if cur, ok := b.Lookup("acct-1"); !ok || cur.Version != 2 {
		t.Fatalf("binding after rejected renewal = %+v/%v, want version 2", cur, ok)
	}
}

func TestRenewReplacesSubject(t *testing.T) {
	b := newBindings(0)
	mustBind(t, b, "acct-1", "svc.example.com", 1)
	rec, err := b.Renew("acct-1", 1, 2, "api.example.com")
	if err != nil {
		t.Fatalf("Renew failed: %v", err)
	}
	if rec.Subject != "api.example.com" {
		t.Fatalf("renewed subject = %q, want api.example.com", rec.Subject)
	}
	if err := b.Authorize("acct-1", 2, "svc.example.com"); !errors.Is(err, impl.ErrSubjectMismatch) {
		t.Fatalf("old host authorize error = %v, want ErrSubjectMismatch", err)
	}
	if err := b.Authorize("acct-1", 2, "api.example.com"); err != nil {
		t.Fatalf("new host authorize failed: %v", err)
	}
	kept, err := b.Renew("acct-1", 2, 3, "")
	if err != nil || kept.Subject != "api.example.com" {
		t.Fatalf("subject after empty renewal = %+v/%v, want api.example.com", kept, err)
	}
}

func TestRenewEnforcesBudgetAndMonotonicity(t *testing.T) {
	b := newBindings(1)
	mustBind(t, b, "acct-1", "svc.example.com", 1)
	if _, err := b.Renew("acct-1", 1, 1, ""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("non-advancing renewal error = %v, want ErrInvalidRequest", err)
	}
	if _, err := b.Renew("acct-1", 1, 2, "a.*.com"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("invalid subject error = %v, want ErrInvalidRequest", err)
	}
	if cur, ok := b.Lookup("acct-1"); !ok || cur.Version != 1 || cur.Renewals != 0 {
		t.Fatalf("binding after rejected renewals = %+v/%v, want version 1", cur, ok)
	}
	if _, err := b.Renew("acct-1", 1, 2, ""); err != nil {
		t.Fatalf("first renewal failed: %v", err)
	}
	if _, err := b.Renew("acct-1", 2, 3, ""); !errors.Is(err, impl.ErrRenewalBudget) {
		t.Fatalf("budget error = %v, want ErrRenewalBudget", err)
	}
	if cur, ok := b.Lookup("acct-1"); !ok || cur.Version != 2 || cur.Renewals != 1 {
		t.Fatalf("binding after budget rejection = %+v/%v, want version 2", cur, ok)
	}
}

func TestRevokeBlocksAuthorizeAndRenew(t *testing.T) {
	b := newBindings(0)
	mustBind(t, b, "acct-1", "svc.example.com", 1)
	if err := b.Revoke("acct-1", 1); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	rec, ok := b.Lookup("acct-1")
	if !ok || rec.State != impl.BindingStateRevoked {
		t.Fatalf("binding after revoke = %+v/%v, want revoked", rec, ok)
	}
	if err := b.Authorize("acct-1", 1, "svc.example.com"); !errors.Is(err, impl.ErrBindingRevoked) {
		t.Fatalf("revoked authorize error = %v, want ErrBindingRevoked", err)
	}
	if _, err := b.Renew("acct-1", 1, 2, ""); !errors.Is(err, impl.ErrBindingRevoked) {
		t.Fatalf("revoked renewal error = %v, want ErrBindingRevoked", err)
	}
	if stats := b.Stats(); stats.Revoked != 1 || stats.Active != 0 {
		t.Fatalf("stats = %+v, want one revoked binding", stats)
	}
}

func TestRevokeIsIdempotentForCurrentVersion(t *testing.T) {
	b := newBindings(0)
	mustBind(t, b, "acct-1", "svc.example.com", 1)
	if err := b.Revoke("acct-1", 1); err != nil {
		t.Fatalf("first revoke failed: %v", err)
	}
	if err := b.Revoke("acct-1", 1); err != nil {
		t.Fatalf("repeat revoke failed: %v", err)
	}
	if err := b.Revoke("acct-1", 2); !errors.Is(err, impl.ErrStaleVersion) {
		t.Fatalf("stale revoke error = %v, want ErrStaleVersion", err)
	}
	if err := b.Revoke("acct-1", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero version revoke error = %v, want ErrInvalidRequest", err)
	}
	if stats := b.Stats(); stats.Revoked != 1 {
		t.Fatalf("stats = %+v, want one revoked binding", stats)
	}
}

func TestBindAfterRevokeFails(t *testing.T) {
	b := newBindings(0)
	mustBind(t, b, "acct-1", "svc.example.com", 1)
	if err := b.Revoke("acct-1", 1); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	if _, err := b.Bind("acct-1", "new.example.com", 1); !errors.Is(err, impl.ErrBindingRevoked) {
		t.Fatalf("bind after revoke error = %v, want ErrBindingRevoked", err)
	}
	if rec, ok := b.Lookup("acct-1"); !ok || rec.Subject != "svc.example.com" || rec.State != impl.BindingStateRevoked {
		t.Fatalf("binding after rejected bind = %+v/%v", rec, ok)
	}
}

func TestConcurrentRenewFromSameVersion(t *testing.T) {
	b := newBindings(0)
	mustBind(t, b, "acct-1", "svc.example.com", 1)
	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := b.Renew("acct-1", 1, 2, "")
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	winners, conflicts := 0, 0
	for err := range errs {
		switch {
		case err == nil:
			winners++
		case errors.Is(err, impl.ErrVersionConflict):
			conflicts++
		default:
			t.Fatalf("concurrent renewal error = %v", err)
		}
	}
	if winners != 1 || conflicts != workers-1 {
		t.Fatalf("winners/conflicts = %d/%d, want 1/%d", winners, conflicts, workers-1)
	}
	if rec, ok := b.Lookup("acct-1"); !ok || rec.Version != 2 || rec.Renewals != 1 {
		t.Fatalf("binding after concurrent renewal = %+v/%v, want version 2", rec, ok)
	}
}

func TestConcurrentAuthorizeAndRenew(t *testing.T) {
	b := newBindings(0)
	mustBind(t, b, "acct-1", "svc.example.com", 1)
	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	wg.Add(1)
	go func() {
		defer wg.Done()
		if _, err := b.Renew("acct-1", 1, 2, ""); err != nil {
			t.Errorf("Renew failed: %v", err)
		}
	}()
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- b.Authorize("acct-1", 1, "svc.example.com")
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		switch {
		case err == nil:
		case errors.Is(err, impl.ErrStaleVersion):
		default:
			t.Fatalf("concurrent authorize error = %v", err)
		}
	}
	if err := b.Authorize("acct-1", 1, "svc.example.com"); !errors.Is(err, impl.ErrStaleVersion) {
		t.Fatalf("old version after renewal error = %v, want ErrStaleVersion", err)
	}
	if err := b.Authorize("acct-1", 2, "svc.example.com"); err != nil {
		t.Fatalf("new version after renewal failed: %v", err)
	}
}

func TestLookupAndStatsAcrossAccounts(t *testing.T) {
	b := newBindings(0)
	mustBind(t, b, "acct-a", "a.example.com", 1)
	mustBind(t, b, "acct-b", "b.example.com", 1)
	if err := b.Revoke("acct-b", 1); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	if _, ok := b.Lookup("acct-missing"); ok {
		t.Fatal("unknown account returned a binding")
	}
	if rec, ok := b.Lookup("acct-a"); !ok || rec.Subject != "a.example.com" {
		t.Fatalf("lookup acct-a = %+v/%v, want a.example.com", rec, ok)
	}
	if stats := b.Stats(); stats.Accounts != 2 || stats.Active != 1 || stats.Revoked != 1 {
		t.Fatalf("stats = %+v, want two accounts with one active and one revoked", stats)
	}
}

func TestSnapshotRestorePreservesVersions(t *testing.T) {
	b := newBindings(4)
	mustBind(t, b, "acct-a", "svc.example.com", 1)
	if _, err := b.Renew("acct-a", 1, 3, "api.example.com"); err != nil {
		t.Fatalf("Renew failed: %v", err)
	}
	mustBind(t, b, "acct-b", "old.example.com", 1)
	if err := b.Revoke("acct-b", 1); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	data, err := b.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewCertSubjectBinding(impl.BindingConfig{MaxRenewalsPerBinding: 0})
	restored.SetNow(bindingNow.Add(5 * time.Hour))
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != b.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), b.Config())
	}
	if rec, ok := restored.Lookup("acct-a"); !ok || rec.Version != 3 || rec.Subject != "api.example.com" || rec.Renewals != 1 {
		t.Fatalf("restored acct-a = %+v/%v, want version 3", rec, ok)
	}
	if rec, ok := restored.Lookup("acct-b"); !ok || rec.State != impl.BindingStateRevoked {
		t.Fatalf("restored acct-b = %+v/%v, want revoked", rec, ok)
	}
	if restored.Stats() != b.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), b.Stats())
	}
	if err := restored.Authorize("acct-a", 1, "api.example.com"); !errors.Is(err, impl.ErrStaleVersion) {
		t.Fatalf("old version after restore error = %v, want ErrStaleVersion", err)
	}
	if err := restored.Authorize("acct-a", 3, "api.example.com"); err != nil {
		t.Fatalf("current version after restore failed: %v", err)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	b := newBindings(0)
	mustBind(t, b, "acct-1", "svc.example.com", 1)
	if err := b.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := b.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := b.Authorize("acct-1", 1, "svc.example.com"); err != nil {
		t.Fatalf("authorize after bad restore failed: %v", err)
	}
	if rec, ok := b.Lookup("acct-1"); !ok || rec.Version != 1 {
		t.Fatalf("binding after bad restore = %+v/%v, want version 1", rec, ok)
	}
}

func TestConfigAndClock(t *testing.T) {
	b := impl.NewCertSubjectBinding(impl.BindingConfig{MaxRenewalsPerBinding: 2})
	if b.Config().MaxRenewalsPerBinding != 2 {
		t.Fatalf("config = %+v, want bound 2", b.Config())
	}
	b.SetNow(bindingNow)
	first := mustBind(t, b, "acct-1", "svc.example.com", 1)
	if !first.CreatedAt.Equal(bindingNow) {
		t.Fatalf("created at = %v, want %v", first.CreatedAt, bindingNow)
	}
	late := bindingNow.Add(75 * time.Minute)
	b.SetNow(late)
	second, err := b.Renew("acct-1", 1, 2, "")
	if err != nil {
		t.Fatalf("Renew failed: %v", err)
	}
	if !second.UpdatedAt.Equal(late) {
		t.Fatalf("renewed at = %v, want %v", second.UpdatedAt, late)
	}
	if stats := b.Stats(); stats.Renewals != 1 || stats.Active != 1 {
		t.Fatalf("stats = %+v, want one renewal and one active binding", stats)
	}
}
