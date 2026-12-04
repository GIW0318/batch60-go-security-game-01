package task

import (
	"errors"
	"reflect"
	"testing"
	"time"

	impl "gsb/batch60-go-safety-auth-05"
)

var stepupNow = time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)

func newStepupLadder(max int, ttl time.Duration) *impl.StepupStrengthLadder {
	l := impl.NewStepupStrengthLadder(impl.StepupConfig{MaxStrength: max, GrantTTL: ttl})
	l.SetNow(stepupNow)
	return l
}

func mustMethod(t *testing.T, l *impl.StepupStrengthLadder, methodID string, strength int) {
	t.Helper()
	if err := l.RegisterMethod(methodID, strength); err != nil {
		t.Fatalf("RegisterMethod(%q, %d) failed: %v", methodID, strength, err)
	}
}

func mustPolicy(t *testing.T, l *impl.StepupStrengthLadder, policyID string, min int) {
	t.Helper()
	if err := l.AdjustPolicy(policyID, min); err != nil {
		t.Fatalf("AdjustPolicy(%q, %d) failed: %v", policyID, min, err)
	}
}

func mustSession(t *testing.T, l *impl.StepupStrengthLadder, sessionID, policyID string) impl.StepupSession {
	t.Helper()
	session, err := l.OpenSession(sessionID, policyID)
	if err != nil {
		t.Fatalf("OpenSession(%q, %q) failed: %v", sessionID, policyID, err)
	}
	return session
}

func mustSatisfy(t *testing.T, l *impl.StepupStrengthLadder, sessionID, methodID string, version int) impl.StepupSession {
	t.Helper()
	session, err := l.Satisfy(sessionID, methodID, version)
	if err != nil {
		t.Fatalf("Satisfy(%q, %q, %d) failed: %v", sessionID, methodID, version, err)
	}
	return session
}

func TestRegisterMethodValidatesStrength(t *testing.T) {
	l := newStepupLadder(5, time.Hour)
	if err := l.RegisterMethod(" ", 1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank method error = %v, want ErrInvalidRequest", err)
	}
	if err := l.RegisterMethod("pw", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero strength error = %v, want ErrInvalidRequest", err)
	}
	if err := l.RegisterMethod("pw", 6); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("oversized strength error = %v, want ErrInvalidRequest", err)
	}
	mustMethod(t, l, "pw", 1)
	if err := l.RegisterMethod("pw", 2); !errors.Is(err, impl.ErrMethodExists) {
		t.Fatalf("duplicate method error = %v, want ErrMethodExists", err)
	}
	strength, ok := l.MethodStrength("pw")
	if !ok || strength != 1 {
		t.Fatalf("MethodStrength(pw) = %d/%v, want 1/true", strength, ok)
	}
	if _, ok := l.MethodStrength("missing"); ok {
		t.Fatal("MethodStrength reported an unknown method")
	}
	if stats := l.Stats(); stats.Methods != 1 {
		t.Fatalf("stats = %+v, want one method", stats)
	}
}

func TestAdjustPolicyCreatesAndUpdates(t *testing.T) {
	l := newStepupLadder(5, time.Hour)
	if err := l.AdjustPolicy(" ", 2); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank policy error = %v, want ErrInvalidRequest", err)
	}
	if err := l.AdjustPolicy("login", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero minimum error = %v, want ErrInvalidRequest", err)
	}
	if err := l.AdjustPolicy("login", 6); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("oversized minimum error = %v, want ErrInvalidRequest", err)
	}
	mustPolicy(t, l, "login", 2)
	if min, ok := l.PolicyMin("login"); !ok || min != 2 {
		t.Fatalf("PolicyMin = %d/%v, want 2/true", min, ok)
	}
	if revision := l.PolicyRevision("login"); revision != 1 {
		t.Fatalf("initial revision = %d, want 1", revision)
	}
	mustPolicy(t, l, "login", 3)
	if min, _ := l.PolicyMin("login"); min != 3 {
		t.Fatalf("updated minimum = %d, want 3", min)
	}
	if revision := l.PolicyRevision("login"); revision != 2 {
		t.Fatalf("updated revision = %d, want 2", revision)
	}
	if err := l.AdjustPolicy("login", 3); err != nil {
		t.Fatalf("unchanged policy failed: %v", err)
	}
	if revision := l.PolicyRevision("login"); revision != 2 {
		t.Fatalf("unchanged revision = %d, want 2", revision)
	}
	if _, ok := l.PolicyMin("missing"); ok {
		t.Fatal("PolicyMin reported an unknown policy")
	}
	if revision := l.PolicyRevision("missing"); revision != 0 {
		t.Fatalf("unknown revision = %d, want 0", revision)
	}
	if stats := l.Stats(); stats.Policies != 1 {
		t.Fatalf("stats = %+v, want one policy", stats)
	}
}

func TestOpenSessionRequiresPolicy(t *testing.T) {
	l := newStepupLadder(5, time.Hour)
	if _, err := l.OpenSession(" ", "login"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank session error = %v, want ErrInvalidRequest", err)
	}
	if _, err := l.OpenSession("session-1", ""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank policy error = %v, want ErrInvalidRequest", err)
	}
	if _, err := l.OpenSession("session-1", "missing"); !errors.Is(err, impl.ErrPolicyUnknown) {
		t.Fatalf("unknown policy error = %v, want ErrPolicyUnknown", err)
	}
	mustPolicy(t, l, "login", 2)
	session := mustSession(t, l, "session-1", "login")
	if session.Status != impl.SessionStatusPending || session.Version != 1 || session.PolicyID != "login" {
		t.Fatalf("opened session = %+v, want pending version 1 bound to login", session)
	}
	if _, err := l.OpenSession("session-1", "login"); !errors.Is(err, impl.ErrSessionExists) {
		t.Fatalf("duplicate session error = %v, want ErrSessionExists", err)
	}
}

func TestSatisfyRejectsLowStrength(t *testing.T) {
	l := newStepupLadder(5, time.Hour)
	mustMethod(t, l, "pw", 1)
	mustMethod(t, l, "otp", 2)
	mustPolicy(t, l, "login", 3)
	mustSession(t, l, "session-1", "login")
	if _, err := l.Satisfy("session-1", "pw", 1); !errors.Is(err, impl.ErrInsufficientStrength) {
		t.Fatalf("password error = %v, want ErrInsufficientStrength", err)
	}
	if _, err := l.Satisfy("session-1", "otp", 1); !errors.Is(err, impl.ErrInsufficientStrength) {
		t.Fatalf("one-time code error = %v, want ErrInsufficientStrength", err)
	}
	session, ok := l.Check("session-1")
	if !ok || session.Status != impl.SessionStatusPending || session.Version != 1 || session.Strength != 0 {
		t.Fatalf("session after weak attempts = %+v/%v, want pending version 1", session, ok)
	}
}

func TestSatisfyMeetsPolicy(t *testing.T) {
	l := newStepupLadder(5, time.Hour)
	mustMethod(t, l, "otp", 2)
	mustPolicy(t, l, "login", 2)
	mustSession(t, l, "session-1", "login")
	session := mustSatisfy(t, l, "session-1", "otp", 1)
	if session.Status != impl.SessionStatusSatisfied || session.Strength != 2 || session.MethodID != "otp" || session.Version != 2 {
		t.Fatalf("satisfied session = %+v, want otp strength 2 version 2", session)
	}
	if !session.SatisfiedAt.Equal(stepupNow) {
		t.Fatalf("satisfied at = %v, want %v", session.SatisfiedAt, stepupNow)
	}
	if !session.ExpiresAt.Equal(stepupNow.Add(time.Hour)) {
		t.Fatalf("expires at = %v, want %v", session.ExpiresAt, stepupNow.Add(time.Hour))
	}
	checked, ok := l.Check("session-1")
	if !ok || !reflect.DeepEqual(checked, session) {
		t.Fatalf("Check = %+v/%v, want the satisfied session", checked, ok)
	}
}

func TestHighStrengthCoversLowRequirement(t *testing.T) {
	l := newStepupLadder(5, time.Hour)
	mustMethod(t, l, "key", 5)
	mustMethod(t, l, "hw", 4)
	mustPolicy(t, l, "standard", 2)
	mustPolicy(t, l, "sensitive", 4)
	mustSession(t, l, "session-standard", "standard")
	mustSession(t, l, "session-sensitive", "sensitive")
	standard := mustSatisfy(t, l, "session-standard", "key", 1)
	sensitive := mustSatisfy(t, l, "session-sensitive", "hw", 1)
	if standard.Status != impl.SessionStatusSatisfied || standard.Strength != 5 {
		t.Fatalf("standard session = %+v, want a satisfied strength 5 grant", standard)
	}
	if sensitive.Status != impl.SessionStatusSatisfied || sensitive.Strength != 4 {
		t.Fatalf("sensitive session = %+v, want a satisfied strength 4 grant", sensitive)
	}
	if stats := l.Stats(); stats.Satisfied != 2 {
		t.Fatalf("stats = %+v, want two satisfied sessions", stats)
	}
}

func TestSatisfyRejectsDowngrade(t *testing.T) {
	l := newStepupLadder(5, time.Hour)
	mustMethod(t, l, "otp", 2)
	mustMethod(t, l, "key", 4)
	mustPolicy(t, l, "login", 2)
	mustSession(t, l, "session-1", "login")
	session := mustSatisfy(t, l, "session-1", "key", 1)
	if _, err := l.Satisfy("session-1", "otp", session.Version); !errors.Is(err, impl.ErrDowngrade) {
		t.Fatalf("downgrade error = %v, want ErrDowngrade", err)
	}
	after, ok := l.Check("session-1")
	if !ok || after.Strength != 4 || after.MethodID != "key" || after.Version != session.Version {
		t.Fatalf("session after downgrade = %+v/%v, want the key grant at version %d", after, ok, session.Version)
	}
	if stats := l.Stats(); stats.Satisfied != 1 {
		t.Fatalf("stats after downgrade = %+v, want one satisfied session", stats)
	}
}

func TestSatisfyRejectsStaleVersion(t *testing.T) {
	l := newStepupLadder(5, time.Hour)
	mustMethod(t, l, "pw", 1)
	mustPolicy(t, l, "login", 1)
	mustSession(t, l, "session-1", "login")
	if _, err := l.Satisfy("session-1", "pw", 2); !errors.Is(err, impl.ErrVersionConflict) {
		t.Fatalf("stale version error = %v, want ErrVersionConflict", err)
	}
	pending, ok := l.Check("session-1")
	if !ok || pending.Status != impl.SessionStatusPending || pending.Version != 1 {
		t.Fatalf("session after stale try = %+v/%v, want pending version 1", pending, ok)
	}
	session := mustSatisfy(t, l, "session-1", "pw", 1)
	if session.Version != 2 || session.Status != impl.SessionStatusSatisfied {
		t.Fatalf("session after valid try = %+v, want satisfied version 2", session)
	}
}

func TestSatisfyUnknownSessionOrMethod(t *testing.T) {
	l := newStepupLadder(5, time.Hour)
	mustPolicy(t, l, "login", 1)
	mustSession(t, l, "session-1", "login")
	if _, err := l.Satisfy("session-1", "missing", 1); !errors.Is(err, impl.ErrMethodUnknown) {
		t.Fatalf("unknown method error = %v, want ErrMethodUnknown", err)
	}
	if _, err := l.Satisfy("session-missing", "pw", 1); !errors.Is(err, impl.ErrSessionUnknown) {
		t.Fatalf("unknown session error = %v, want ErrSessionUnknown", err)
	}
	if session, ok := l.Check("session-missing"); ok || session.Status != "" {
		t.Fatalf("Check(unknown) = %+v/%v, want an empty result", session, ok)
	}
	if session, _ := l.Check("session-1"); session.Version != 1 || session.Status != impl.SessionStatusPending {
		t.Fatalf("session after rejected attempts = %+v, want pending version 1", session)
	}
}

func TestCheckExpiresGrantAtBoundary(t *testing.T) {
	l := newStepupLadder(5, 10*time.Minute)
	mustMethod(t, l, "pw", 1)
	mustPolicy(t, l, "login", 1)
	mustSession(t, l, "session-1", "login")
	session := mustSatisfy(t, l, "session-1", "pw", 1)
	l.SetNow(stepupNow.Add(9 * time.Minute))
	if checked, ok := l.Check("session-1"); !ok || checked.Status != impl.SessionStatusSatisfied {
		t.Fatalf("Check before expiry = %+v/%v, want satisfied", checked, ok)
	}
	l.SetNow(stepupNow.Add(10 * time.Minute))
	checked, ok := l.Check("session-1")
	if !ok || checked.Status != impl.SessionStatusExpired || checked.Version != session.Version {
		t.Fatalf("Check at expiry = %+v/%v, want expired at version %d", checked, ok, session.Version)
	}
	stats := l.Stats()
	if stats.Expired != 1 || stats.Satisfied != 0 {
		t.Fatalf("stats at expiry = %+v, want one expired session", stats)
	}
}

func TestSatisfyRenewsExpiredSession(t *testing.T) {
	l := newStepupLadder(5, 10*time.Minute)
	mustMethod(t, l, "pw", 1)
	mustPolicy(t, l, "login", 1)
	mustSession(t, l, "session-1", "login")
	if _, err := l.Satisfy("session-1", "pw", 1); err != nil {
		t.Fatalf("initial satisfaction failed: %v", err)
	}
	l.SetNow(stepupNow.Add(11 * time.Minute))
	renewed := mustSatisfy(t, l, "session-1", "pw", 2)
	if renewed.Status != impl.SessionStatusSatisfied || renewed.Version != 3 {
		t.Fatalf("renewed session = %+v, want satisfied version 3", renewed)
	}
	if !renewed.SatisfiedAt.Equal(stepupNow.Add(11*time.Minute)) || !renewed.ExpiresAt.Equal(stepupNow.Add(21*time.Minute)) {
		t.Fatalf("renewed times = %+v, want satisfaction at the new clock plus ten minutes", renewed)
	}
	if checked, ok := l.Check("session-1"); !ok || checked.Status != impl.SessionStatusSatisfied {
		t.Fatalf("Check after renewal = %+v/%v, want satisfied", checked, ok)
	}
}

func TestRevokeBlocksSatisfy(t *testing.T) {
	l := newStepupLadder(5, time.Hour)
	mustMethod(t, l, "pw", 1)
	mustPolicy(t, l, "login", 1)
	mustSession(t, l, "session-1", "login")
	mustSatisfy(t, l, "session-1", "pw", 1)
	if err := l.Revoke("session-1"); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	revoked, ok := l.Check("session-1")
	if !ok || revoked.Status != impl.SessionStatusRevoked || revoked.Version != 3 {
		t.Fatalf("revoked session = %+v/%v, want revoked version 3", revoked, ok)
	}
	if _, err := l.Satisfy("session-1", "pw", revoked.Version); !errors.Is(err, impl.ErrSessionRevoked) {
		t.Fatalf("satisfaction after revoke error = %v, want ErrSessionRevoked", err)
	}
	if err := l.Revoke("session-1"); err != nil {
		t.Fatalf("repeated revoke failed: %v", err)
	}
	if stats := l.Stats(); stats.Revoked != 1 || stats.Satisfied != 0 {
		t.Fatalf("stats after revoke = %+v, want one revoked session", stats)
	}
}

func TestStatsCountsEffectiveStatuses(t *testing.T) {
	l := newStepupLadder(5, time.Hour)
	mustMethod(t, l, "otp", 2)
	mustMethod(t, l, "key", 4)
	mustPolicy(t, l, "login", 2)
	mustSession(t, l, "session-pending", "login")
	mustSession(t, l, "session-old", "login")
	mustSatisfy(t, l, "session-old", "otp", 1)
	l.SetNow(stepupNow.Add(90 * time.Minute))
	mustSession(t, l, "session-fresh", "login")
	mustSatisfy(t, l, "session-fresh", "otp", 1)
	mustSession(t, l, "session-revoked", "login")
	mustSatisfy(t, l, "session-revoked", "key", 1)
	if err := l.Revoke("session-revoked"); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	l.SetNow(stepupNow.Add(2 * time.Hour))
	stats := l.Stats()
	want := impl.StepupStats{Methods: 2, Policies: 1, Sessions: 4, Pending: 1, Satisfied: 1, Expired: 1, Revoked: 1}
	if stats != want {
		t.Fatalf("stats = %+v, want %+v", stats, want)
	}
	if old, ok := l.Check("session-old"); !ok || old.Status != impl.SessionStatusExpired {
		t.Fatalf("old session = %+v/%v, want expired", old, ok)
	}
	if fresh, ok := l.Check("session-fresh"); !ok || fresh.Status != impl.SessionStatusSatisfied {
		t.Fatalf("fresh session = %+v/%v, want satisfied", fresh, ok)
	}
}

func TestSnapshotRestorePreservesLadder(t *testing.T) {
	l := newStepupLadder(5, time.Hour)
	mustMethod(t, l, "otp", 2)
	mustMethod(t, l, "key", 4)
	mustPolicy(t, l, "login", 2)
	mustSession(t, l, "session-pending", "login")
	mustSession(t, l, "session-satisfied", "login")
	satisfied := mustSatisfy(t, l, "session-satisfied", "otp", 1)
	mustSession(t, l, "session-revoked", "login")
	mustSatisfy(t, l, "session-revoked", "key", 1)
	if err := l.Revoke("session-revoked"); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	data, err := l.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newStepupLadder(1, time.Minute)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != l.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), l.Config())
	}
	if restored.Stats() != l.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), l.Stats())
	}
	if strength, ok := restored.MethodStrength("key"); !ok || strength != 4 {
		t.Fatalf("restored key strength = %d/%v, want 4/true", strength, ok)
	}
	if min, ok := restored.PolicyMin("login"); !ok || min != 2 {
		t.Fatalf("restored policy min = %d/%v, want 2/true", min, ok)
	}
	checked, ok := restored.Check("session-satisfied")
	if !ok || !reflect.DeepEqual(checked, satisfied) {
		t.Fatalf("restored satisfied session = %+v/%v, want %+v", checked, ok, satisfied)
	}
	revoked, _ := restored.Check("session-revoked")
	if revoked.Status != impl.SessionStatusRevoked {
		t.Fatalf("restored revoked session = %+v, want revoked", revoked)
	}
	restored.SetNow(stepupNow.Add(2 * time.Hour))
	expired, ok := restored.Check("session-satisfied")
	if !ok || expired.Status != impl.SessionStatusExpired {
		t.Fatalf("restored session after expiry = %+v/%v, want expired", expired, ok)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	l := newStepupLadder(5, time.Hour)
	mustMethod(t, l, "otp", 2)
	mustPolicy(t, l, "login", 2)
	mustSession(t, l, "session-1", "login")
	satisfied := mustSatisfy(t, l, "session-1", "otp", 1)
	if err := l.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := l.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if l.Config() != (impl.StepupConfig{MaxStrength: 5, GrantTTL: time.Hour}) {
		t.Fatalf("config after bad restore = %+v, want the original limits", l.Config())
	}
	checked, ok := l.Check("session-1")
	if !ok || !reflect.DeepEqual(checked, satisfied) {
		t.Fatalf("session after bad restore = %+v/%v, want %+v", checked, ok, satisfied)
	}
}
