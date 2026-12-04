package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	impl "gsb/batch60-go-game-dev-17"
)

func newKeyLedger(maxParty int) *impl.DungeonKeyLedger {
	return impl.NewDungeonKeyLedger(impl.KeyConfig{MaxPartySize: maxParty})
}

func mustIssueKey(t *testing.T, l *impl.DungeonKeyLedger, keyID, partyID, dungeonID string) {
	t.Helper()
	if err := l.Issue(keyID, partyID, dungeonID); err != nil {
		t.Fatalf("Issue(%q, %q, %q) failed: %v", keyID, partyID, dungeonID, err)
	}
}

func mustAddMember(t *testing.T, l *impl.DungeonKeyLedger, partyID, playerID string) {
	t.Helper()
	if err := l.AddMember(partyID, playerID); err != nil {
		t.Fatalf("AddMember(%q, %q) failed: %v", partyID, playerID, err)
	}
}

func mustEnterDungeon(t *testing.T, l *impl.DungeonKeyLedger, keyID, playerID string) impl.DungeonRun {
	t.Helper()
	run, err := l.Enter(keyID, playerID)
	if err != nil {
		t.Fatalf("Enter(%q, %q) failed: %v", keyID, playerID, err)
	}
	return run
}

func mustCloseDungeonRun(t *testing.T, l *impl.DungeonKeyLedger, keyID string) impl.DungeonRun {
	t.Helper()
	run, err := l.CloseRun(keyID)
	if err != nil {
		t.Fatalf("CloseRun(%q) failed: %v", keyID, err)
	}
	return run
}

func TestIssueValidatesAndRejectsDuplicates(t *testing.T) {
	l := newKeyLedger(4)
	if err := l.Issue(" ", "party-1", "dungeon-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank key error = %v, want ErrInvalidRequest", err)
	}
	if err := l.Issue("key-1", "", "dungeon-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank party error = %v, want ErrInvalidRequest", err)
	}
	if err := l.Issue("key-1", "party-1", ""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank dungeon error = %v, want ErrInvalidRequest", err)
	}
	mustIssueKey(t, l, "key-1", "party-1", "dungeon-1")
	if err := l.Issue("key-1", "party-2", "dungeon-1"); !errors.Is(err, impl.ErrKeyExists) {
		t.Fatalf("duplicate key error = %v, want ErrKeyExists", err)
	}
	record, ok := l.Lookup("key-1")
	if !ok || record.State != "issued" || record.PartyID != "party-1" || record.DungeonID != "dungeon-1" || record.Members != 0 {
		t.Fatalf("record = %+v/%v, want an issued key with an empty party", record, ok)
	}
	if l.Config().MaxPartySize != 4 {
		t.Fatalf("Config = %+v, want party bound 4", l.Config())
	}
	if _, ok := l.Lookup("key-ghost"); ok {
		t.Fatal("Lookup reported an unknown key")
	}
}

func TestIssueCreatesPartyState(t *testing.T) {
	l := newKeyLedger(4)
	mustIssueKey(t, l, "key-1", "party-1", "dungeon-1")
	members, err := l.PartyMembers("party-1")
	if err != nil {
		t.Fatalf("PartyMembers failed: %v", err)
	}
	if len(members) != 0 {
		t.Fatalf("members = %v, want an empty party", members)
	}
	mustAddMember(t, l, "party-1", "player-1")
	record, _ := l.Lookup("key-1")
	if record.Members != 1 {
		t.Fatalf("record members = %d, want 1", record.Members)
	}
}

func TestAddMemberEnforcesLimitAndIsIdempotent(t *testing.T) {
	l := newKeyLedger(2)
	mustIssueKey(t, l, "key-1", "party-1", "dungeon-1")
	mustAddMember(t, l, "party-1", "player-1")
	mustAddMember(t, l, "party-1", "player-1")
	mustAddMember(t, l, "party-1", "player-2")
	if err := l.AddMember("party-1", "player-3"); !errors.Is(err, impl.ErrPartyFull) {
		t.Fatalf("join over limit error = %v, want ErrPartyFull", err)
	}
	members, err := l.PartyMembers("party-1")
	if err != nil {
		t.Fatalf("PartyMembers failed: %v", err)
	}
	if len(members) != 2 || members[0] != "player-1" || members[1] != "player-2" {
		t.Fatalf("members = %v, want player-1 then player-2", members)
	}
}

func TestAddMemberRequiresPartyAndPlayer(t *testing.T) {
	l := newKeyLedger(4)
	if err := l.AddMember("party-ghost", "player-1"); !errors.Is(err, impl.ErrPartyNotFound) {
		t.Fatalf("unknown party error = %v, want ErrPartyNotFound", err)
	}
	mustIssueKey(t, l, "key-1", "party-1", "dungeon-1")
	if err := l.AddMember("party-1", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank player error = %v, want ErrInvalidRequest", err)
	}
}

func TestRemoveMemberUpdatesParty(t *testing.T) {
	l := newKeyLedger(4)
	mustIssueKey(t, l, "key-1", "party-1", "dungeon-1")
	mustAddMember(t, l, "party-1", "player-1")
	mustAddMember(t, l, "party-1", "player-2")
	if err := l.RemoveMember("party-1", "player-1"); err != nil {
		t.Fatalf("RemoveMember failed: %v", err)
	}
	members, err := l.PartyMembers("party-1")
	if err != nil {
		t.Fatalf("PartyMembers failed: %v", err)
	}
	if len(members) != 1 || members[0] != "player-2" {
		t.Fatalf("members = %v, want player-2 only", members)
	}
	if err := l.RemoveMember("party-1", "player-1"); !errors.Is(err, impl.ErrMemberNotFound) {
		t.Fatalf("second remove error = %v, want ErrMemberNotFound", err)
	}
	if err := l.RemoveMember("party-ghost", "player-2"); !errors.Is(err, impl.ErrPartyNotFound) {
		t.Fatalf("remove from unknown party error = %v, want ErrPartyNotFound", err)
	}
}

func TestEnterConsumesKeyAndOpensOneRun(t *testing.T) {
	l := newKeyLedger(4)
	mustIssueKey(t, l, "key-1", "party-1", "dungeon-1")
	mustAddMember(t, l, "party-1", "player-1")
	mustAddMember(t, l, "party-1", "player-2")
	run := mustEnterDungeon(t, l, "key-1", "player-1")
	if run.RunID != "run-0001" || run.State != "open" || run.Leader != "player-1" || run.Members != 2 || run.DungeonID != "dungeon-1" {
		t.Fatalf("run = %+v, want run-0001 led by player-1 with two members", run)
	}
	record, _ := l.Lookup("key-1")
	if record.State != "consumed" || record.RunID != "run-0001" || record.Members != 2 {
		t.Fatalf("record after enter = %+v, want consumed with run-0001", record)
	}
	stats := l.Stats()
	if stats.Keys != 1 || stats.Consumed != 1 || stats.Issued != 0 || stats.OpenRuns != 1 {
		t.Fatalf("stats = %+v, want one consumed key with one open run", stats)
	}
}

func TestEnterRequiresKeyAndPartyMember(t *testing.T) {
	l := newKeyLedger(4)
	mustIssueKey(t, l, "key-1", "party-1", "dungeon-1")
	mustAddMember(t, l, "party-1", "player-1")
	if _, err := l.Enter("key-1", "player-2"); !errors.Is(err, impl.ErrNotPartyMember) {
		t.Fatalf("enter by outsider error = %v, want ErrNotPartyMember", err)
	}
	if _, err := l.Enter("key-1", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("enter with blank player error = %v, want ErrInvalidRequest", err)
	}
	if _, err := l.Enter("key-ghost", "player-1"); !errors.Is(err, impl.ErrKeyNotFound) {
		t.Fatalf("enter with unknown key error = %v, want ErrKeyNotFound", err)
	}
	if record, _ := l.Lookup("key-1"); record.State != "issued" {
		t.Fatalf("key state after rejected entries = %q, want issued", record.State)
	}
}

func TestEnterRejectsExpiredKey(t *testing.T) {
	l := newKeyLedger(4)
	mustIssueKey(t, l, "key-1", "party-1", "dungeon-1")
	mustAddMember(t, l, "party-1", "player-1")
	if err := l.ExpireKey("key-1"); err != nil {
		t.Fatalf("ExpireKey failed: %v", err)
	}
	if _, err := l.Enter("key-1", "player-1"); !errors.Is(err, impl.ErrKeyExpired) {
		t.Fatalf("enter expired key error = %v, want ErrKeyExpired", err)
	}
	if stats := l.Stats(); stats.Expired != 1 || stats.OpenRuns != 0 {
		t.Fatalf("stats after expiry = %+v, want one expired key", stats)
	}
}

func TestCloseRunBlocksFurtherEntry(t *testing.T) {
	l := newKeyLedger(4)
	mustIssueKey(t, l, "key-1", "party-1", "dungeon-1")
	mustAddMember(t, l, "party-1", "player-1")
	run := mustEnterDungeon(t, l, "key-1", "player-1")
	closed := mustCloseDungeonRun(t, l, "key-1")
	if closed.State != "closed" || closed.RunID != run.RunID {
		t.Fatalf("closed run = %+v, want the same run marked closed", closed)
	}
	if _, err := l.Enter("key-1", "player-1"); !errors.Is(err, impl.ErrRunClosed) {
		t.Fatalf("enter closed run error = %v, want ErrRunClosed", err)
	}
	record, _ := l.Lookup("key-1")
	if record.State != "consumed" || record.RunID != "run-0001" {
		t.Fatalf("record after close = %+v, want consumed with run-0001", record)
	}
	if stats := l.Stats(); stats.OpenRuns != 0 {
		t.Fatalf("open runs = %d, want 0", stats.OpenRuns)
	}
}

func TestCloseRunRequiresOpenRun(t *testing.T) {
	l := newKeyLedger(4)
	mustIssueKey(t, l, "key-1", "party-1", "dungeon-1")
	if _, err := l.CloseRun("key-1"); !errors.Is(err, impl.ErrNoOpenRun) {
		t.Fatalf("close issued key error = %v, want ErrNoOpenRun", err)
	}
	if _, err := l.CloseRun("key-ghost"); !errors.Is(err, impl.ErrKeyNotFound) {
		t.Fatalf("close unknown key error = %v, want ErrKeyNotFound", err)
	}
	mustAddMember(t, l, "party-1", "player-1")
	if _, err := l.Reconnect("key-1", "player-1"); !errors.Is(err, impl.ErrNoOpenRun) {
		t.Fatalf("reconnect before entering error = %v, want ErrNoOpenRun", err)
	}
	mustEnterDungeon(t, l, "key-1", "player-1")
	mustCloseDungeonRun(t, l, "key-1")
	if _, err := l.CloseRun("key-1"); !errors.Is(err, impl.ErrRunClosed) {
		t.Fatalf("second close error = %v, want ErrRunClosed", err)
	}
}

func TestExpireConsumedKeyRejected(t *testing.T) {
	l := newKeyLedger(4)
	mustIssueKey(t, l, "key-1", "party-1", "dungeon-1")
	mustAddMember(t, l, "party-1", "player-1")
	mustEnterDungeon(t, l, "key-1", "player-1")
	if err := l.ExpireKey("key-1"); !errors.Is(err, impl.ErrKeyConsumed) {
		t.Fatalf("expire consumed key error = %v, want ErrKeyConsumed", err)
	}
	if record, _ := l.Lookup("key-1"); record.State != "consumed" || record.RunID != "run-0001" {
		t.Fatalf("record after rejected expiry = %+v, want consumed", record)
	}
	if err := l.ExpireKey("key-1"); !errors.Is(err, impl.ErrKeyConsumed) {
		t.Fatalf("second expire error = %v, want ErrKeyConsumed", err)
	}
}

func TestConcurrentAddMemberEnforcesLimit(t *testing.T) {
	l := newKeyLedger(1)
	mustIssueKey(t, l, "key-1", "party-1", "dungeon-1")

	const workers = 32
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		playerID := fmt.Sprintf("player-%d", i)
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- l.AddMember("party-1", playerID)
		}()
	}
	wg.Wait()
	close(errs)

	successes := 0
	full := 0
	for err := range errs {
		if err == nil {
			successes++
			continue
		}
		if !errors.Is(err, impl.ErrPartyFull) {
			t.Fatalf("concurrent add error = %v, want ErrPartyFull", err)
		}
		full++
	}
	if successes != 1 || full != workers-1 {
		t.Fatalf("successes/full = %d/%d, want 1/%d", successes, full, workers-1)
	}
	members, err := l.PartyMembers("party-1")
	if err != nil {
		t.Fatalf("PartyMembers failed: %v", err)
	}
	if len(members) != 1 {
		t.Fatalf("members = %v, want exactly one", members)
	}
}

func TestStatsCountKeysByState(t *testing.T) {
	l := newKeyLedger(4)
	mustIssueKey(t, l, "key-1", "party-1", "dungeon-1")
	mustAddMember(t, l, "party-1", "player-1")
	mustEnterDungeon(t, l, "key-1", "player-1")
	mustIssueKey(t, l, "key-2", "party-2", "dungeon-2")
	if err := l.ExpireKey("key-2"); err != nil {
		t.Fatalf("ExpireKey failed: %v", err)
	}
	mustIssueKey(t, l, "key-3", "party-3", "dungeon-3")
	stats := l.Stats()
	if stats.Keys != 3 || stats.Issued != 1 || stats.Consumed != 1 || stats.Expired != 1 || stats.OpenRuns != 1 {
		t.Fatalf("stats = %+v, want 3 keys split 1/1/1 with one open run", stats)
	}
}

func TestSnapshotRestorePreservesKeysAndSequence(t *testing.T) {
	l := newKeyLedger(4)
	mustIssueKey(t, l, "key-1", "party-1", "dungeon-1")
	mustIssueKey(t, l, "key-2", "party-1", "dungeon-2")
	mustAddMember(t, l, "party-1", "player-1")
	mustAddMember(t, l, "party-1", "player-2")
	mustEnterDungeon(t, l, "key-1", "player-1")
	data, err := l.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}

	restored := newKeyLedger(4)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	for _, keyID := range []string{"key-1", "key-2"} {
		before, _ := l.Lookup(keyID)
		after, ok := restored.Lookup(keyID)
		if !ok || after != before {
			t.Fatalf("restored %q = %+v/%v, want %+v", keyID, after, ok, before)
		}
	}
	beforeMembers, _ := l.PartyMembers("party-1")
	afterMembers, _ := restored.PartyMembers("party-1")
	if len(afterMembers) != len(beforeMembers) || len(afterMembers) != 2 {
		t.Fatalf("restored members = %v, want %v", afterMembers, beforeMembers)
	}
	if restored.Stats() != l.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), l.Stats())
	}
	run := mustEnterDungeon(t, restored, "key-2", "player-2")
	if run.RunID != "run-0002" || run.Leader != "player-2" || run.Members != 2 {
		t.Fatalf("run after restore = %+v, want run-0002 led by player-2", run)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	l := newKeyLedger(4)
	mustIssueKey(t, l, "key-1", "party-1", "dungeon-1")
	if err := l.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := l.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if _, ok := l.Lookup("key-1"); !ok {
		t.Fatal("bad restore removed the existing key")
	}
	if err := l.Issue("key-1", "party-2", "dungeon-2"); !errors.Is(err, impl.ErrKeyExists) {
		t.Fatalf("duplicate issue after bad restore error = %v, want ErrKeyExists", err)
	}
}
