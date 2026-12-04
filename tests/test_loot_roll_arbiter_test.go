package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch60-go-game-dev-13"
)

func newLootArbiter(max int) *impl.LootRollArbiter {
	return impl.NewLootRollArbiter(impl.LootRollConfig{MaxParticipants: max})
}

func mustOpenLoot(t *testing.T, a *impl.LootRollArbiter, sessionID string, players ...string) {
	t.Helper()
	if err := a.OpenSession(sessionID, "item-1", players); err != nil {
		t.Fatalf("OpenSession(%q) failed: %v", sessionID, err)
	}
}

func mustLootRoll(t *testing.T, a *impl.LootRollArbiter, sessionID, playerID string, roll int) {
	t.Helper()
	if err := a.SubmitRoll(sessionID, playerID, roll); err != nil {
		t.Fatalf("SubmitRoll(%q, %q, %d) failed: %v", sessionID, playerID, roll, err)
	}
}

func mustLootSettle(t *testing.T, a *impl.LootRollArbiter, sessionID string) impl.LootResult {
	t.Helper()
	result, err := a.Settle(sessionID)
	if err != nil {
		t.Fatalf("Settle(%q) failed: %v", sessionID, err)
	}
	return result
}

func TestOpenSessionValidatesAndRejectsDuplicates(t *testing.T) {
	a := newLootArbiter(4)
	if err := a.OpenSession(" ", "item-1", []string{"p1"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank session error = %v, want ErrInvalidRequest", err)
	}
	if err := a.OpenSession("s1", "", []string{"p1"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank item error = %v, want ErrInvalidRequest", err)
	}
	if err := a.OpenSession("s1", "item-1", nil); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty player list error = %v, want ErrInvalidRequest", err)
	}
	if err := a.OpenSession("s1", "item-1", []string{"p1", "p1"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("duplicate player error = %v, want ErrInvalidRequest", err)
	}
	mustOpenLoot(t, a, "s1", "p1")
	if err := a.OpenSession("s1", "item-2", []string{"p2"}); !errors.Is(err, impl.ErrSessionExists) {
		t.Fatalf("duplicate session error = %v, want ErrSessionExists", err)
	}
}

func TestOpenSessionRegistersInitialPlayers(t *testing.T) {
	a := newLootArbiter(4)
	mustOpenLoot(t, a, "s1", "p1", "p2")
	session, ok := a.Lookup("s1")
	if !ok {
		t.Fatal("Lookup missed the opened session")
	}
	if session.State != "opened" || session.Participants != 2 || session.Rolls != 0 || session.ItemID != "item-1" {
		t.Fatalf("session = %+v, want opened with two players and no rolls", session)
	}
}

func TestJoinSessionEnforcesLimitAndIsIdempotent(t *testing.T) {
	a := newLootArbiter(2)
	mustOpenLoot(t, a, "s1", "p1")
	if err := a.JoinSession("s1", "p2"); err != nil {
		t.Fatalf("JoinSession(p2) failed: %v", err)
	}
	if err := a.JoinSession("s1", "p2"); err != nil {
		t.Fatalf("repeated JoinSession(p2) failed: %v", err)
	}
	if err := a.JoinSession("s1", "p3"); !errors.Is(err, impl.ErrSessionFull) {
		t.Fatalf("join over limit error = %v, want ErrSessionFull", err)
	}
	session, _ := a.Lookup("s1")
	if session.Participants != 2 {
		t.Fatalf("participants = %d, want 2", session.Participants)
	}
}

func TestJoinSessionRequiresKnownOpenSession(t *testing.T) {
	a := newLootArbiter(4)
	if err := a.JoinSession("s-missing", "p1"); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("join unknown session error = %v, want ErrSessionNotFound", err)
	}
	if err := a.LeaveSession("s-missing", "p1"); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("leave unknown session error = %v, want ErrSessionNotFound", err)
	}
	mustOpenLoot(t, a, "s1", "p1")
	if err := a.VoidSession("s1"); err != nil {
		t.Fatalf("VoidSession failed: %v", err)
	}
	if err := a.JoinSession("s1", "p2"); !errors.Is(err, impl.ErrSessionVoided) {
		t.Fatalf("join voided session error = %v, want ErrSessionVoided", err)
	}
}

func TestSubmitRollRequiresJoinedPlayer(t *testing.T) {
	a := newLootArbiter(4)
	mustOpenLoot(t, a, "s1", "p1")
	if err := a.SubmitRoll("s1", "p2", 50); !errors.Is(err, impl.ErrPlayerNotJoined) {
		t.Fatalf("roll by outsider error = %v, want ErrPlayerNotJoined", err)
	}
	if err := a.SubmitRoll("s-missing", "p1", 50); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("roll in unknown session error = %v, want ErrSessionNotFound", err)
	}
}

func TestSubmitRollValidatesRangeAndRejectsDuplicates(t *testing.T) {
	a := newLootArbiter(4)
	mustOpenLoot(t, a, "s1", "p1")
	if err := a.SubmitRoll("s1", "p1", 0); !errors.Is(err, impl.ErrRollOutOfRange) {
		t.Fatalf("zero roll error = %v, want ErrRollOutOfRange", err)
	}
	if err := a.SubmitRoll("s1", "p1", 101); !errors.Is(err, impl.ErrRollOutOfRange) {
		t.Fatalf("oversized roll error = %v, want ErrRollOutOfRange", err)
	}
	mustLootRoll(t, a, "s1", "p1", 90)
	if err := a.SubmitRoll("s1", "p1", 50); !errors.Is(err, impl.ErrDuplicateRoll) {
		t.Fatalf("duplicate roll error = %v, want ErrDuplicateRoll", err)
	}
	session, _ := a.Lookup("s1")
	if session.State != "rolling" || session.Rolls != 1 {
		t.Fatalf("session after rolls = %+v, want rolling with one roll", session)
	}
	result := mustLootSettle(t, a, "s1")
	if result.PlayerID != "p1" || result.Roll != 90 {
		t.Fatalf("result = %+v, want the first roll of p1", result)
	}
}

func TestSettleRequiresAtLeastOneRoll(t *testing.T) {
	a := newLootArbiter(4)
	mustOpenLoot(t, a, "s1", "p1")
	if _, err := a.Settle("s1"); !errors.Is(err, impl.ErrNoRolls) {
		t.Fatalf("empty settle error = %v, want ErrNoRolls", err)
	}
	session, _ := a.Lookup("s1")
	if session.State != "opened" || session.Winner != "" {
		t.Fatalf("session after empty settle = %+v, want opened with no winner", session)
	}
}

func TestSettlePicksHighestRoll(t *testing.T) {
	a := newLootArbiter(4)
	mustOpenLoot(t, a, "s1", "p1", "p2", "p3")
	mustLootRoll(t, a, "s1", "p1", 20)
	mustLootRoll(t, a, "s1", "p2", 90)
	mustLootRoll(t, a, "s1", "p3", 55)
	result := mustLootSettle(t, a, "s1")
	if result.SessionID != "s1" || result.ItemID != "item-1" || result.PlayerID != "p2" || result.Roll != 90 {
		t.Fatalf("result = %+v, want p2 with 90 on item-1", result)
	}
	session, _ := a.Lookup("s1")
	if session.State != "settled" || session.Winner != "p2" || session.WinningRoll != 90 {
		t.Fatalf("session after settle = %+v, want settled with p2", session)
	}
}

func TestSettleTwiceKeepsTheFirstWinner(t *testing.T) {
	a := newLootArbiter(4)
	mustOpenLoot(t, a, "s1", "p1", "p2")
	mustLootRoll(t, a, "s1", "p1", 30)
	mustLootRoll(t, a, "s1", "p2", 70)
	first := mustLootSettle(t, a, "s1")
	if _, err := a.Settle("s1"); !errors.Is(err, impl.ErrSessionSettled) {
		t.Fatalf("second settle error = %v, want ErrSessionSettled", err)
	}
	session, _ := a.Lookup("s1")
	if session.Winner != first.PlayerID || session.WinningRoll != first.Roll {
		t.Fatalf("session after second settle = %+v, want first winner %+v", session, first)
	}
}

func TestVoidedSessionRejectsRollsAndSettlement(t *testing.T) {
	a := newLootArbiter(4)
	mustOpenLoot(t, a, "s1", "p1")
	if err := a.VoidSession("s1"); err != nil {
		t.Fatalf("VoidSession failed: %v", err)
	}
	if session, _ := a.Lookup("s1"); session.State != "voided" {
		t.Fatalf("session state = %q, want voided", session.State)
	}
	if err := a.SubmitRoll("s1", "p1", 10); !errors.Is(err, impl.ErrSessionVoided) {
		t.Fatalf("roll after void error = %v, want ErrSessionVoided", err)
	}
	if _, err := a.Settle("s1"); !errors.Is(err, impl.ErrSessionVoided) {
		t.Fatalf("settle after void error = %v, want ErrSessionVoided", err)
	}
	if err := a.VoidSession("s1"); !errors.Is(err, impl.ErrSessionVoided) {
		t.Fatalf("second void error = %v, want ErrSessionVoided", err)
	}
	if stats := a.Stats(); stats.Voided != 1 || stats.Settled != 0 {
		t.Fatalf("stats after void = %+v, want one voided session", stats)
	}
}

func TestStatsCountSessionsAndRolls(t *testing.T) {
	a := newLootArbiter(4)
	mustOpenLoot(t, a, "s1", "p1")
	mustLootRoll(t, a, "s1", "p1", 40)
	mustLootSettle(t, a, "s1")
	mustOpenLoot(t, a, "s2", "p1")
	stats := a.Stats()
	if stats.Sessions != 2 || stats.Settled != 1 || stats.Opened != 1 || stats.Rolling != 0 || stats.Rolls != 1 {
		t.Fatalf("stats = %+v, want two sessions, one settled, one opened and one roll", stats)
	}
}

func TestConcurrentSettleProducesOneWinner(t *testing.T) {
	a := newLootArbiter(8)
	players := []string{"p1", "p2", "p3", "p4", "p5", "p6", "p7", "p8"}
	mustOpenLoot(t, a, "s1", players...)
	for i, player := range players {
		mustLootRoll(t, a, "s1", player, 10*(i+1))
	}

	const workers = 16
	var wg sync.WaitGroup
	results := make(chan impl.LootResult, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := a.Settle("s1")
			results <- result
			errs <- err
		}()
	}
	wg.Wait()
	close(results)
	close(errs)

	successes := 0
	for err := range errs {
		if err == nil {
			successes++
			continue
		}
		if !errors.Is(err, impl.ErrSessionSettled) {
			t.Fatalf("concurrent settle error = %v, want ErrSessionSettled", err)
		}
	}
	if successes != 1 {
		t.Fatalf("successful settles = %d, want exactly 1", successes)
	}
	for result := range results {
		if result.PlayerID != "" && (result.PlayerID != "p8" || result.Roll != 80) {
			t.Fatalf("unexpected settle result = %+v, want p8 with 80", result)
		}
	}
}

func TestSnapshotRestorePreservesSessionsAndRolls(t *testing.T) {
	a := newLootArbiter(4)
	mustOpenLoot(t, a, "s1", "p1", "p2")
	mustLootRoll(t, a, "s1", "p1", 60)
	mustLootRoll(t, a, "s1", "p2", 45)
	first := mustLootSettle(t, a, "s1")
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}

	restored := newLootArbiter(4)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	session, ok := restored.Lookup("s1")
	if !ok || session.State != "settled" || session.Winner != first.PlayerID || session.Rolls != 2 {
		t.Fatalf("restored session = %+v/%v, want the settled session", session, ok)
	}
	if _, err := restored.Settle("s1"); !errors.Is(err, impl.ErrSessionSettled) {
		t.Fatalf("settle after restore error = %v, want ErrSessionSettled", err)
	}
	if restored.Stats() != a.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), a.Stats())
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	a := newLootArbiter(4)
	mustOpenLoot(t, a, "s1", "p1")
	if err := a.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := a.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if _, ok := a.Lookup("s1"); !ok {
		t.Fatal("bad restore removed the existing session")
	}
	if err := a.OpenSession("s1", "item-2", []string{"p2"}); !errors.Is(err, impl.ErrSessionExists) {
		t.Fatalf("duplicate open after bad restore error = %v, want ErrSessionExists", err)
	}
}

func TestLookupUnknownAndConfig(t *testing.T) {
	a := impl.NewLootRollArbiter(impl.LootRollConfig{MaxParticipants: 3})
	if a.Config().MaxParticipants != 3 {
		t.Fatalf("Config = %+v, want bound 3", a.Config())
	}
	if _, ok := a.Lookup("s-missing"); ok {
		t.Fatal("Lookup reported an unknown session")
	}
	mustOpenLoot(t, a, "s1", "p1")
	if session, ok := a.Lookup("s1"); !ok || session.State != "opened" {
		t.Fatalf("Lookup = %+v/%v, want an opened session", session, ok)
	}
}
