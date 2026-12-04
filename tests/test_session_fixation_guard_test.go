package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch60-go-safety-auth-15"
)

var sessionNow = time.Date(2026, 10, 10, 14, 30, 0, 0, time.UTC)

func newGuard(max int) *impl.SessionFixationGuard {
	g := impl.NewSessionFixationGuard(impl.SessionConfig{MaxAnonymousSessions: max})
	g.SetNow(sessionNow)
	return g
}

func mustAnonymous(t *testing.T, g *impl.SessionFixationGuard) impl.Session {
	t.Helper()
	s, err := g.CreateAnonymous()
	if err != nil {
		t.Fatalf("CreateAnonymous failed: %v", err)
	}
	return s
}

func mustLogin(t *testing.T, g *impl.SessionFixationGuard, anonymousID, subjectID string) impl.Session {
	t.Helper()
	s, err := g.Login(anonymousID, subjectID)
	if err != nil {
		t.Fatalf("Login(%q, %q) failed: %v", anonymousID, subjectID, err)
	}
	return s
}

func mustRotate(t *testing.T, g *impl.SessionFixationGuard, sessionID string) impl.Session {
	t.Helper()
	s, err := g.Rotate(sessionID)
	if err != nil {
		t.Fatalf("Rotate(%q) failed: %v", sessionID, err)
	}
	return s
}

func TestCreateAnonymousAllocatesDistinctSessions(t *testing.T) {
	g := newGuard(0)
	if _, err := g.CreateAnonymous(); err != nil {
		t.Fatalf("first anonymous session failed: %v", err)
	}
	first, err := g.CreateAnonymous()
	if err != nil {
		t.Fatalf("second anonymous session failed: %v", err)
	}
	second, err := g.CreateAnonymous()
	if err != nil {
		t.Fatalf("third anonymous session failed: %v", err)
	}
	if first.SessionID == "" || second.SessionID == "" || first.SessionID == second.SessionID {
		t.Fatalf("anonymous ids = %q/%q, want distinct non-empty ids", first.SessionID, second.SessionID)
	}
	if first.State != impl.SessionStateAnonymous || second.State != impl.SessionStateAnonymous {
		t.Fatalf("anonymous states = %q/%q, want anonymous", first.State, second.State)
	}
	if !first.CreatedAt.Equal(sessionNow) || !second.CreatedAt.Equal(sessionNow) {
		t.Fatalf("created at = %v/%v, want %v", first.CreatedAt, second.CreatedAt, sessionNow)
	}
	if stats := g.Stats(); stats.Anonymous != 3 || stats.Created != 3 || stats.Subjects != 0 {
		t.Fatalf("stats = %+v, want three anonymous sessions", stats)
	}
}

func TestAnonymousBudgetFreesAfterLogin(t *testing.T) {
	g := newGuard(2)
	first := mustAnonymous(t, g)
	mustAnonymous(t, g)
	if _, err := g.CreateAnonymous(); !errors.Is(err, impl.ErrAnonymousBudget) {
		t.Fatalf("budget error = %v, want ErrAnonymousBudget", err)
	}
	auth := mustLogin(t, g, first.SessionID, "subject-1")
	if auth.State != impl.SessionStateAuthenticated {
		t.Fatalf("login state = %q, want authenticated", auth.State)
	}
	if _, err := g.CreateAnonymous(); err != nil {
		t.Fatalf("anonymous creation after login failed: %v", err)
	}
	if stats := g.Stats(); stats.Anonymous != 2 || stats.Authenticated != 1 || stats.Rotated != 1 {
		t.Fatalf("stats = %+v, want two anonymous and one authenticated session", stats)
	}
}

func TestLoginRotatesAnonymousIntoAuthenticated(t *testing.T) {
	g := newGuard(0)
	anon := mustAnonymous(t, g)
	auth := mustLogin(t, g, anon.SessionID, "subject-1")
	if auth.SessionID == "" || auth.SessionID == anon.SessionID {
		t.Fatalf("authenticated id = %q, want a fresh id different from %q", auth.SessionID, anon.SessionID)
	}
	if auth.State != impl.SessionStateAuthenticated || auth.SubjectID != "subject-1" {
		t.Fatalf("authenticated session = %+v, want subject-1 authenticated", auth)
	}
	if auth.PreviousID != anon.SessionID {
		t.Fatalf("previous id = %q, want %q", auth.PreviousID, anon.SessionID)
	}
	if !auth.AuthenticatedAt.Equal(sessionNow) {
		t.Fatalf("authenticated at = %v, want %v", auth.AuthenticatedAt, sessionNow)
	}
	active, ok := g.ActiveFor("subject-1")
	if !ok || active.SessionID != auth.SessionID {
		t.Fatalf("active session = %+v/%v, want %q", active, ok, auth.SessionID)
	}
	if stats := g.Stats(); stats.Anonymous != 0 || stats.Authenticated != 1 || stats.Rotated != 1 || stats.Subjects != 1 {
		t.Fatalf("stats = %+v, want one authenticated and one rotated session", stats)
	}
}

func TestLoginRejectsBadInputAndNonAnonymous(t *testing.T) {
	g := newGuard(0)
	if _, err := g.Login("", "subject-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank session error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.Login("session-missing", "subject-1"); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("unknown session error = %v, want ErrSessionNotFound", err)
	}
	if _, err := g.Login("session-missing", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank subject error = %v, want ErrInvalidRequest", err)
	}
	anon := mustAnonymous(t, g)
	auth := mustLogin(t, g, anon.SessionID, "subject-1")
	if _, err := g.Login(auth.SessionID, "subject-1"); !errors.Is(err, impl.ErrSessionNotAnonymous) {
		t.Fatalf("repeat login error = %v, want ErrSessionNotAnonymous", err)
	}
	retired := mustAnonymous(t, g)
	if err := g.Logout(retired.SessionID); err != nil {
		t.Fatalf("Logout failed: %v", err)
	}
	if _, err := g.Login(retired.SessionID, "subject-2"); !errors.Is(err, impl.ErrSessionNotAnonymous) {
		t.Fatalf("revoked login error = %v, want ErrSessionNotAnonymous", err)
	}
}

func TestUseAllowsActiveAndRejectsRevoked(t *testing.T) {
	g := newGuard(0)
	if _, err := g.Use(""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank session error = %v, want ErrInvalidRequest", err)
	}
	anon := mustAnonymous(t, g)
	if got, err := g.Use(anon.SessionID); err != nil || got.State != impl.SessionStateAnonymous {
		t.Fatalf("anonymous use = %+v/%v", got, err)
	}
	auth := mustLogin(t, g, anon.SessionID, "subject-1")
	if got, err := g.Use(auth.SessionID); err != nil || got.State != impl.SessionStateAuthenticated {
		t.Fatalf("authenticated use = %+v/%v", got, err)
	}
	if err := g.Logout(auth.SessionID); err != nil {
		t.Fatalf("Logout failed: %v", err)
	}
	if _, err := g.Use(auth.SessionID); !errors.Is(err, impl.ErrSessionInactive) {
		t.Fatalf("revoked use error = %v, want ErrSessionInactive", err)
	}
	if _, err := g.Use("session-missing"); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("unknown use error = %v, want ErrSessionNotFound", err)
	}
}

func TestRotateAuthenticatedSession(t *testing.T) {
	g := newGuard(0)
	anon := mustAnonymous(t, g)
	auth := mustLogin(t, g, anon.SessionID, "subject-1")
	rotated := mustRotate(t, g, auth.SessionID)
	if rotated.SessionID == auth.SessionID || rotated.SessionID == "" {
		t.Fatalf("rotated id = %q, want a fresh id", rotated.SessionID)
	}
	if rotated.State != impl.SessionStateAuthenticated || rotated.SubjectID != "subject-1" {
		t.Fatalf("rotated session = %+v, want subject-1 authenticated", rotated)
	}
	if rotated.PreviousID != auth.SessionID {
		t.Fatalf("rotated previous id = %q, want %q", rotated.PreviousID, auth.SessionID)
	}
	active, ok := g.ActiveFor("subject-1")
	if !ok || active.SessionID != rotated.SessionID {
		t.Fatalf("active session after rotation = %+v/%v, want %q", active, ok, rotated.SessionID)
	}
	if stats := g.Stats(); stats.Authenticated != 1 || stats.Rotated != 2 || stats.Rotations != 1 {
		t.Fatalf("stats = %+v, want one authenticated and two rotated sessions", stats)
	}
}

func TestRotateRejectsAnonymousAndInactive(t *testing.T) {
	g := newGuard(0)
	anon := mustAnonymous(t, g)
	if _, err := g.Rotate(anon.SessionID); !errors.Is(err, impl.ErrSessionNotAuthenticated) {
		t.Fatalf("anonymous rotation error = %v, want ErrSessionNotAuthenticated", err)
	}
	if _, err := g.Rotate("session-missing"); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("unknown rotation error = %v, want ErrSessionNotFound", err)
	}
	auth := mustLogin(t, g, anon.SessionID, "subject-1")
	if err := g.Logout(auth.SessionID); err != nil {
		t.Fatalf("Logout failed: %v", err)
	}
	if _, err := g.Rotate(auth.SessionID); !errors.Is(err, impl.ErrSessionInactive) {
		t.Fatalf("revoked rotation error = %v, want ErrSessionInactive", err)
	}
}

func TestLogoutRevokesAndIsIdempotent(t *testing.T) {
	g := newGuard(0)
	anon := mustAnonymous(t, g)
	auth := mustLogin(t, g, anon.SessionID, "subject-1")
	if err := g.Logout(auth.SessionID); err != nil {
		t.Fatalf("Logout failed: %v", err)
	}
	rec, ok := g.Lookup(auth.SessionID)
	if !ok || rec.State != impl.SessionStateRevoked {
		t.Fatalf("session after logout = %+v/%v, want revoked", rec, ok)
	}
	if err := g.Logout(auth.SessionID); err != nil {
		t.Fatalf("repeat logout failed: %v", err)
	}
	if _, ok := g.ActiveFor("subject-1"); ok {
		t.Fatal("logged out subject still has an active session")
	}
	if stats := g.Stats(); stats.Revoked != 1 || stats.Authenticated != 0 {
		t.Fatalf("stats = %+v, want one revoked session", stats)
	}
}

func TestSecondLoginSupersedesFirstSequentially(t *testing.T) {
	g := newGuard(0)
	first := mustAnonymous(t, g)
	second := mustAnonymous(t, g)
	firstAuth := mustLogin(t, g, first.SessionID, "subject-1")
	secondAuth := mustLogin(t, g, second.SessionID, "subject-1")
	active, ok := g.ActiveFor("subject-1")
	if !ok || active.SessionID != secondAuth.SessionID {
		t.Fatalf("active session = %+v/%v, want %q", active, ok, secondAuth.SessionID)
	}
	old, ok := g.Lookup(firstAuth.SessionID)
	if !ok || old.State != impl.SessionStateRevoked {
		t.Fatalf("first authenticated session = %+v/%v, want revoked", old, ok)
	}
	if stats := g.Stats(); stats.Authenticated != 1 || stats.Subjects != 1 || stats.Logins != 2 {
		t.Fatalf("stats = %+v, want one authenticated session for one subject", stats)
	}
}

func TestLoginsForDifferentSubjectsCoexist(t *testing.T) {
	g := newGuard(0)
	first := mustAnonymous(t, g)
	second := mustAnonymous(t, g)
	firstAuth := mustLogin(t, g, first.SessionID, "subject-1")
	secondAuth := mustLogin(t, g, second.SessionID, "subject-2")
	if active, ok := g.ActiveFor("subject-1"); !ok || active.SessionID != firstAuth.SessionID {
		t.Fatalf("subject-1 active = %+v/%v", active, ok)
	}
	if active, ok := g.ActiveFor("subject-2"); !ok || active.SessionID != secondAuth.SessionID {
		t.Fatalf("subject-2 active = %+v/%v", active, ok)
	}
	if stats := g.Stats(); stats.Authenticated != 2 || stats.Subjects != 2 || stats.Logins != 2 {
		t.Fatalf("stats = %+v, want two authenticated subjects", stats)
	}
}

func TestConcurrentRotateSameSessionHasOneWinner(t *testing.T) {
	g := newGuard(0)
	anon := mustAnonymous(t, g)
	auth := mustLogin(t, g, anon.SessionID, "subject-1")
	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := g.Rotate(auth.SessionID)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	winners, inactive := 0, 0
	for err := range errs {
		switch {
		case err == nil:
			winners++
		case errors.Is(err, impl.ErrSessionInactive):
			inactive++
		default:
			t.Fatalf("concurrent rotation error = %v", err)
		}
	}
	if winners != 1 || inactive != workers-1 {
		t.Fatalf("winners/inactive = %d/%d, want 1/%d", winners, inactive, workers-1)
	}
	active, ok := g.ActiveFor("subject-1")
	if !ok || active.State != impl.SessionStateAuthenticated {
		t.Fatalf("active session after concurrent rotation = %+v/%v", active, ok)
	}
	if active.SessionID == auth.SessionID {
		t.Fatal("concurrent rotation kept the pre-rotation session id")
	}
	if stats := g.Stats(); stats.Authenticated != 1 || stats.Rotations != 1 {
		t.Fatalf("stats = %+v, want one rotation and one authenticated session", stats)
	}
}

func TestConcurrentAnonymousCreationUsesUniqueIDs(t *testing.T) {
	g := newGuard(0)
	const workers = 32
	var wg sync.WaitGroup
	ids := make(chan string, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s, err := g.CreateAnonymous()
			if err != nil {
				errs <- err
				return
			}
			ids <- s.SessionID
		}()
	}
	wg.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent creation error = %v, want nil", err)
	}
	seen := make(map[string]bool)
	for id := range ids {
		if id == "" || seen[id] {
			t.Fatalf("anonymous id = %q, want a unique non-empty id", id)
		}
		seen[id] = true
	}
	if len(seen) != workers {
		t.Fatalf("anonymous ids = %d, want %d", len(seen), workers)
	}
	if stats := g.Stats(); stats.Anonymous != workers || stats.Created != workers {
		t.Fatalf("stats = %+v, want %d anonymous sessions", stats, workers)
	}
}

func TestSnapshotRestorePreservesSessions(t *testing.T) {
	g := newGuard(0)
	anon := mustAnonymous(t, g)
	auth := mustLogin(t, g, anon.SessionID, "subject-1")
	rotated := mustRotate(t, g, auth.SessionID)
	waiting := mustAnonymous(t, g)
	retired := mustAnonymous(t, g)
	if err := g.Logout(retired.SessionID); err != nil {
		t.Fatalf("Logout failed: %v", err)
	}
	before := g.Stats()
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewSessionFixationGuard(impl.SessionConfig{MaxAnonymousSessions: 4})
	restored.SetNow(sessionNow.Add(3 * time.Hour))
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != g.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), g.Config())
	}
	if got := restored.Stats(); got != before {
		t.Fatalf("restored stats = %+v, want %+v", got, before)
	}
	if rec, ok := restored.Lookup(waiting.SessionID); !ok || rec.State != impl.SessionStateAnonymous {
		t.Fatalf("restored anonymous session = %+v/%v", rec, ok)
	}
	if rec, ok := restored.Lookup(rotated.SessionID); !ok || rec.State != impl.SessionStateAuthenticated {
		t.Fatalf("restored authenticated session = %+v/%v", rec, ok)
	}
	if rec, ok := restored.Lookup(auth.SessionID); !ok || rec.State != impl.SessionStateRotated {
		t.Fatalf("restored rotated session = %+v/%v", rec, ok)
	}
	if rec, ok := restored.Lookup(retired.SessionID); !ok || rec.State != impl.SessionStateRevoked {
		t.Fatalf("restored revoked session = %+v/%v", rec, ok)
	}
	active, ok := restored.ActiveFor("subject-1")
	if !ok || active.SessionID != rotated.SessionID {
		t.Fatalf("restored active session = %+v/%v, want %q", active, ok, rotated.SessionID)
	}
	fresh, err := restored.CreateAnonymous()
	if err != nil {
		t.Fatalf("CreateAnonymous after restore failed: %v", err)
	}
	if _, exists := restored.Lookup(fresh.SessionID); !exists {
		t.Fatalf("new session %q was not stored", fresh.SessionID)
	}
	if fresh.SessionID == waiting.SessionID || fresh.SessionID == rotated.SessionID || fresh.SessionID == retired.SessionID {
		t.Fatalf("new session %q reused a restored id", fresh.SessionID)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	g := newGuard(0)
	anon := mustAnonymous(t, g)
	auth := mustLogin(t, g, anon.SessionID, "subject-1")
	if err := g.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if rec, err := g.Use(auth.SessionID); err != nil || rec.State != impl.SessionStateAuthenticated {
		t.Fatalf("use after bad restore = %+v/%v, want active session", rec, err)
	}
	if active, ok := g.ActiveFor("subject-1"); !ok || active.SessionID != auth.SessionID {
		t.Fatalf("active after bad restore = %+v/%v", active, ok)
	}
}

func TestConfigAndClock(t *testing.T) {
	g := impl.NewSessionFixationGuard(impl.SessionConfig{MaxAnonymousSessions: 3})
	if g.Config().MaxAnonymousSessions != 3 {
		t.Fatalf("config = %+v, want bound 3", g.Config())
	}
	g.SetNow(sessionNow)
	anon := mustAnonymous(t, g)
	if !anon.CreatedAt.Equal(sessionNow) {
		t.Fatalf("created at = %v, want %v", anon.CreatedAt, sessionNow)
	}
	late := sessionNow.Add(20 * time.Minute)
	g.SetNow(late)
	auth := mustLogin(t, g, anon.SessionID, "subject-1")
	if !auth.AuthenticatedAt.Equal(late) {
		t.Fatalf("authenticated at = %v, want %v", auth.AuthenticatedAt, late)
	}
	if stats := g.Stats(); stats.Authenticated != 1 || stats.Rotated != 1 {
		t.Fatalf("stats = %+v, want one authenticated and one rotated session", stats)
	}
}
