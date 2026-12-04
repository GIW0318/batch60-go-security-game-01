package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch60-go-game-dev-10"
)

var resetterNow = time.Date(2026, 10, 5, 18, 0, 0, 0, time.UTC)

func newResetter(maxPlayers int) *impl.SeasonRatingResetter {
	r := impl.NewSeasonRatingResetter(impl.ResetterConfig{MaxPlayers: maxPlayers})
	r.SetNow(resetterNow)
	return r
}

func mustCreateSeason(t *testing.T, r *impl.SeasonRatingResetter, seasonID string) {
	t.Helper()
	if err := r.CreateSeason(seasonID); err != nil {
		t.Fatalf("CreateSeason(%q) failed: %v", seasonID, err)
	}
}

func mustEnroll(t *testing.T, r *impl.SeasonRatingResetter, seasonID, playerID string, rank, mmr int) {
	t.Helper()
	if err := r.Enroll(seasonID, playerID, rank, mmr); err != nil {
		t.Fatalf("Enroll(%q, %q, %d, %d) failed: %v", seasonID, playerID, rank, mmr, err)
	}
}

func mustRecordMatch(t *testing.T, r *impl.SeasonRatingResetter, seasonID, playerID string) {
	t.Helper()
	if err := r.RecordMatch(seasonID, playerID); err != nil {
		t.Fatalf("RecordMatch(%q, %q) failed: %v", seasonID, playerID, err)
	}
}

func TestCreateSeasonValidates(t *testing.T) {
	r := newResetter(8)
	if err := r.CreateSeason(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank season error = %v, want ErrInvalidRequest", err)
	}
	mustCreateSeason(t, r, "season-1")
	if err := r.CreateSeason("season-1"); !errors.Is(err, impl.ErrSeasonExists) {
		t.Fatalf("duplicate season error = %v, want ErrSeasonExists", err)
	}
	info, err := r.SeasonState("season-1")
	if err != nil || info.State != impl.SeasonActive || info.Players != 0 {
		t.Fatalf("season state = %+v/%v, want active and empty", info, err)
	}
}

func TestEnrollValidates(t *testing.T) {
	r := newResetter(8)
	if err := r.Enroll("season-missing", "p1", 5, 100); !errors.Is(err, impl.ErrSeasonUnknown) {
		t.Fatalf("unknown season error = %v, want ErrSeasonUnknown", err)
	}
	mustCreateSeason(t, r, "season-1")
	if err := r.Enroll("season-1", " ", 5, 100); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank player error = %v, want ErrInvalidRequest", err)
	}
	if err := r.Enroll("season-1", "p1", 0, 100); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero rank error = %v, want ErrInvalidRequest", err)
	}
	if err := r.Enroll("season-1", "p1", 5, -1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative mmr error = %v, want ErrInvalidRequest", err)
	}
	mustEnroll(t, r, "season-1", "p1", 5, 100)
	if err := r.Enroll("season-1", "p1", 6, 200); !errors.Is(err, impl.ErrPlayerExists) {
		t.Fatalf("duplicate player error = %v, want ErrPlayerExists", err)
	}
}

func TestEnrollLimit(t *testing.T) {
	r := newResetter(2)
	mustCreateSeason(t, r, "season-1")
	mustEnroll(t, r, "season-1", "p1", 5, 100)
	mustEnroll(t, r, "season-1", "p2", 4, 80)
	if err := r.Enroll("season-1", "p3", 3, 60); !errors.Is(err, impl.ErrLimitExceeded) {
		t.Fatalf("third player error = %v, want ErrLimitExceeded", err)
	}
}

func TestRecordMatchMarksActive(t *testing.T) {
	r := newResetter(8)
	mustCreateSeason(t, r, "season-1")
	mustEnroll(t, r, "season-1", "p1", 6, 600)
	mustRecordMatch(t, r, "season-1", "p1")
	entry, err := r.Rating("season-1", "p1")
	if err != nil || !entry.Active || entry.Matches != 1 || entry.Rank != 6 {
		t.Fatalf("rating = %+v/%v, want active with one match", entry, err)
	}
}

func TestRecordMatchUnknownPlayer(t *testing.T) {
	r := newResetter(8)
	mustCreateSeason(t, r, "season-1")
	if err := r.RecordMatch("season-1", "p-missing"); !errors.Is(err, impl.ErrPlayerUnknown) {
		t.Fatalf("unknown player error = %v, want ErrPlayerUnknown", err)
	}
	if err := r.RecordMatch("season-missing", "p1"); !errors.Is(err, impl.ErrSeasonUnknown) {
		t.Fatalf("unknown season error = %v, want ErrSeasonUnknown", err)
	}
}

func TestBeginCompressionUnknownAndSettled(t *testing.T) {
	r := newResetter(8)
	if err := r.BeginCompression("season-missing"); !errors.Is(err, impl.ErrSeasonUnknown) {
		t.Fatalf("unknown season begin error = %v, want ErrSeasonUnknown", err)
	}
	mustCreateSeason(t, r, "season-1")
	mustEnroll(t, r, "season-1", "p1", 8, 800)
	mustRecordMatch(t, r, "season-1", "p1")
	if err := r.BeginCompression("season-1"); err != nil {
		t.Fatalf("BeginCompression failed: %v", err)
	}
	if _, err := r.ApplyCompression("season-1"); err != nil {
		t.Fatalf("ApplyCompression failed: %v", err)
	}
	if err := r.BeginCompression("season-1"); !errors.Is(err, impl.ErrSeasonState) {
		t.Fatalf("begin after settle error = %v, want ErrSeasonState", err)
	}
}

func TestBeginCompressionTransitions(t *testing.T) {
	r := newResetter(8)
	mustCreateSeason(t, r, "season-1")
	mustEnroll(t, r, "season-1", "p1", 8, 800)
	before, err := r.SeasonState("season-1")
	if err != nil || before.State != impl.SeasonActive || before.Players != 1 {
		t.Fatalf("state before compression = %+v/%v, want active with one player", before, err)
	}
	if err := r.BeginCompression("season-1"); err != nil {
		t.Fatalf("BeginCompression failed: %v", err)
	}
	during, err := r.SeasonState("season-1")
	if err != nil || during.State != impl.SeasonCompressing || during.Players != 1 {
		t.Fatalf("state during compression = %+v/%v, want compressing", during, err)
	}
	if stats := r.Stats(); stats.ActiveSeasons != 0 || stats.CompressingSeasons != 1 {
		t.Fatalf("stats = %+v, want one compressing season", stats)
	}
}

func TestEnrollAndMatchRejectedWhileCompressing(t *testing.T) {
	r := newResetter(8)
	mustCreateSeason(t, r, "season-1")
	mustEnroll(t, r, "season-1", "p1", 8, 800)
	if err := r.BeginCompression("season-1"); err != nil {
		t.Fatalf("BeginCompression failed: %v", err)
	}
	if err := r.Enroll("season-1", "p2", 4, 400); !errors.Is(err, impl.ErrSeasonState) {
		t.Fatalf("enroll while compressing error = %v, want ErrSeasonState", err)
	}
	if err := r.RecordMatch("season-1", "p1"); !errors.Is(err, impl.ErrSeasonState) {
		t.Fatalf("match while compressing error = %v, want ErrSeasonState", err)
	}
}

func TestApplyCompressionRequiresCompressing(t *testing.T) {
	r := newResetter(8)
	if _, err := r.ApplyCompression("season-missing"); !errors.Is(err, impl.ErrSeasonUnknown) {
		t.Fatalf("unknown season apply error = %v, want ErrSeasonUnknown", err)
	}
	mustCreateSeason(t, r, "season-1")
	mustEnroll(t, r, "season-1", "p1", 8, 800)
	if _, err := r.ApplyCompression("season-1"); !errors.Is(err, impl.ErrSeasonState) {
		t.Fatalf("apply on active season error = %v, want ErrSeasonState", err)
	}
}

func TestApplyCompressionHalvesActiveRanks(t *testing.T) {
	r := newResetter(8)
	mustCreateSeason(t, r, "season-1")
	mustEnroll(t, r, "season-1", "p1", 8, 800)
	mustEnroll(t, r, "season-1", "p2", 5, 500)
	mustRecordMatch(t, r, "season-1", "p1")
	mustRecordMatch(t, r, "season-1", "p2")
	if err := r.BeginCompression("season-1"); err != nil {
		t.Fatalf("BeginCompression failed: %v", err)
	}
	changes, err := r.ApplyCompression("season-1")
	if err != nil || len(changes) != 2 {
		t.Fatalf("ApplyCompression = %+v/%v, want two changes", changes, err)
	}
	if changes[0].PlayerID != "p1" || changes[0].OldRank != 8 || changes[0].NewRank != 4 || changes[0].OldMMR != 800 || changes[0].NewMMR != 800 {
		t.Fatalf("first change = %+v, want p1 rank 8 -> 4 and mmr kept", changes[0])
	}
	if changes[1].PlayerID != "p2" || changes[1].OldRank != 5 || changes[1].NewRank != 2 {
		t.Fatalf("second change = %+v, want p2 rank 5 -> 2", changes[1])
	}
	entry, err := r.Rating("season-1", "p1")
	if err != nil || entry.Rank != 4 || entry.MMR != 800 || !entry.Active || entry.Matches != 1 {
		t.Fatalf("rating after compression = %+v/%v, want rank 4 and mmr 800", entry, err)
	}
	info, err := r.SeasonState("season-1")
	if err != nil || info.State != impl.SeasonSettled {
		t.Fatalf("season after compression = %+v/%v, want settled", info, err)
	}
	if stats := r.Stats(); stats.SettledSeasons != 1 || stats.Players != 2 {
		t.Fatalf("stats = %+v, want one settled season with two players", stats)
	}
}

func TestApplyCompressionTwiceRejected(t *testing.T) {
	r := newResetter(8)
	mustCreateSeason(t, r, "season-1")
	mustEnroll(t, r, "season-1", "p1", 8, 800)
	mustRecordMatch(t, r, "season-1", "p1")
	if err := r.BeginCompression("season-1"); err != nil {
		t.Fatalf("BeginCompression failed: %v", err)
	}
	if _, err := r.ApplyCompression("season-1"); err != nil {
		t.Fatalf("ApplyCompression failed: %v", err)
	}
	if _, err := r.ApplyCompression("season-1"); !errors.Is(err, impl.ErrSeasonState) {
		t.Fatalf("second apply error = %v, want ErrSeasonState", err)
	}
}

func TestRatingUnknown(t *testing.T) {
	r := newResetter(8)
	if _, err := r.Rating("season-missing", "p1"); !errors.Is(err, impl.ErrSeasonUnknown) {
		t.Fatalf("unknown season rating error = %v, want ErrSeasonUnknown", err)
	}
	mustCreateSeason(t, r, "season-1")
	if _, err := r.Rating("season-1", "p-missing"); !errors.Is(err, impl.ErrPlayerUnknown) {
		t.Fatalf("unknown player rating error = %v, want ErrPlayerUnknown", err)
	}
	mustEnroll(t, r, "season-1", "p1", 7, 700)
	entry, err := r.Rating("season-1", "p1")
	if err != nil || entry.Rank != 7 || entry.MMR != 700 || entry.Active || entry.Matches != 0 {
		t.Fatalf("rating = %+v/%v, want enrolled but inactive rank 7", entry, err)
	}
}

func TestSnapshotRestoreMidCompression(t *testing.T) {
	r := newResetter(8)
	mustCreateSeason(t, r, "season-1")
	mustEnroll(t, r, "season-1", "p1", 8, 800)
	mustEnroll(t, r, "season-1", "p2", 6, 600)
	mustRecordMatch(t, r, "season-1", "p1")
	mustRecordMatch(t, r, "season-1", "p2")
	if err := r.BeginCompression("season-1"); err != nil {
		t.Fatalf("BeginCompression failed: %v", err)
	}
	data, err := r.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newResetter(8)
	restored.SetNow(resetterNow.Add(time.Hour))
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != r.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), r.Config())
	}
	info, err := restored.SeasonState("season-1")
	if err != nil || info.State != impl.SeasonCompressing {
		t.Fatalf("restored season state = %+v/%v, want compressing", info, err)
	}
	if restored.Stats() != r.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), r.Stats())
	}
	changes, err := restored.ApplyCompression("season-1")
	if err != nil || len(changes) != 2 || changes[0].NewRank != 4 || changes[1].NewRank != 3 {
		t.Fatalf("changes after restore = %+v/%v, want ranks 4 and 3", changes, err)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	r := newResetter(8)
	mustCreateSeason(t, r, "season-1")
	mustEnroll(t, r, "season-1", "p1", 8, 800)
	mustRecordMatch(t, r, "season-1", "p1")
	if err := r.BeginCompression("season-1"); err != nil {
		t.Fatalf("BeginCompression failed: %v", err)
	}
	before := r.Stats()
	if err := r.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := r.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if after := r.Stats(); after != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", after, before)
	}
	info, err := r.SeasonState("season-1")
	if err != nil || info.State != impl.SeasonCompressing {
		t.Fatalf("season after bad restore = %+v/%v, want compressing", info, err)
	}
}

func TestConcurrentRecordMatch(t *testing.T) {
	r := newResetter(32)
	mustCreateSeason(t, r, "season-1")
	const players = 16
	for i := 0; i < players; i++ {
		mustEnroll(t, r, "season-1", playerID(i), 10, 1000)
	}
	var wg sync.WaitGroup
	errs := make(chan error, players)
	for i := 0; i < players; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			errs <- r.RecordMatch("season-1", playerID(index))
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent match error = %v, want nil", err)
		}
	}
	for i := 0; i < players; i++ {
		entry, err := r.Rating("season-1", playerID(i))
		if err != nil || !entry.Active || entry.Matches != 1 {
			t.Fatalf("rating %d = %+v/%v, want active with one match", i, entry, err)
		}
	}
	if err := r.BeginCompression("season-1"); err != nil {
		t.Fatalf("BeginCompression failed: %v", err)
	}
	changes, err := r.ApplyCompression("season-1")
	if err != nil || len(changes) != players {
		t.Fatalf("changes = %d/%v, want %d", len(changes), err, players)
	}
	for _, change := range changes {
		if change.NewRank != 5 {
			t.Fatalf("change = %+v, want new rank 5", change)
		}
	}
}

func playerID(index int) string {
	return "player-" + string(rune('a'+index))
}
