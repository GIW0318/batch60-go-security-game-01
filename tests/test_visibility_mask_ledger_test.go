package task

import (
	"errors"
	"testing"

	impl "gsb/batch60-go-game-dev-04"
)

func newVisibilityLedger(width, height int) *impl.VisibilityMaskLedger {
	return impl.NewVisibilityMaskLedger(impl.VisibilityConfig{Width: width, Height: height})
}

func mustJoin(t *testing.T, l *impl.VisibilityMaskLedger, teamID, playerID string) {
	t.Helper()
	if err := l.JoinTeam(teamID, playerID); err != nil {
		t.Fatalf("JoinTeam(%q, %q) failed: %v", teamID, playerID, err)
	}
}

func mustMove(t *testing.T, l *impl.VisibilityMaskLedger, playerID string, x, y int) {
	t.Helper()
	if err := l.MovePlayer(playerID, x, y); err != nil {
		t.Fatalf("MovePlayer(%q, %d, %d) failed: %v", playerID, x, y, err)
	}
}

func mustRadius(t *testing.T, l *impl.VisibilityMaskLedger, playerID string, radius int) {
	t.Helper()
	if err := l.SetSightRadius(playerID, radius); err != nil {
		t.Fatalf("SetSightRadius(%q, %d) failed: %v", playerID, radius, err)
	}
}

func mustFrame(t *testing.T, l *impl.VisibilityMaskLedger, frame int) {
	t.Helper()
	if err := l.BeginFrame(frame); err != nil {
		t.Fatalf("BeginFrame(%d) failed: %v", frame, err)
	}
}

func mustReveal(t *testing.T, l *impl.VisibilityMaskLedger, teamID string) {
	t.Helper()
	if err := l.RevealForTeam(teamID); err != nil {
		t.Fatalf("RevealForTeam(%q) failed: %v", teamID, err)
	}
}

func mustTile(t *testing.T, l *impl.VisibilityMaskLedger, teamID string, x, y int) impl.TileState {
	t.Helper()
	state, err := l.TileState(teamID, x, y)
	if err != nil {
		t.Fatalf("TileState(%q, %d, %d) failed: %v", teamID, x, y, err)
	}
	return state
}

func TestJoinTeamValidatesAndBindsOnePlayer(t *testing.T) {
	l := newVisibilityLedger(8, 8)
	if err := l.JoinTeam(" ", "player-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank team error = %v, want ErrInvalidRequest", err)
	}
	if err := l.JoinTeam("team-a", ""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank player error = %v, want ErrInvalidRequest", err)
	}
	bad := newVisibilityLedger(0, 8)
	if err := bad.JoinTeam("team-a", "player-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("join on invalid grid error = %v, want ErrInvalidRequest", err)
	}
	mustJoin(t, l, "team-a", "player-1")
	if err := l.JoinTeam("team-a", "player-1"); err != nil {
		t.Fatalf("idempotent join failed: %v", err)
	}
	if err := l.JoinTeam("team-b", "player-1"); !errors.Is(err, impl.ErrPlayerInAnotherTeam) {
		t.Fatalf("second team join error = %v, want ErrPlayerInAnotherTeam", err)
	}
	stats := l.Stats()
	if stats.Teams != 1 || stats.Players != 1 || stats.OnlinePlayers != 1 {
		t.Fatalf("stats = %+v, want one team and one online player", stats)
	}
}

func TestMovePlayerValidatesAndUpdatesPosition(t *testing.T) {
	l := newVisibilityLedger(8, 8)
	mustJoin(t, l, "team-a", "player-1")
	if err := l.MovePlayer("player-ghost", 1, 1); !errors.Is(err, impl.ErrPlayerNotFound) {
		t.Fatalf("unknown player move error = %v, want ErrPlayerNotFound", err)
	}
	if err := l.MovePlayer("player-1", -1, 0); !errors.Is(err, impl.ErrOutOfBounds) {
		t.Fatalf("negative coordinate error = %v, want ErrOutOfBounds", err)
	}
	if err := l.MovePlayer("player-1", 8, 0); !errors.Is(err, impl.ErrOutOfBounds) {
		t.Fatalf("wide coordinate error = %v, want ErrOutOfBounds", err)
	}
	mustMove(t, l, "player-1", 7, 6)
	player, ok := l.Player("player-1")
	if !ok || player.X != 7 || player.Y != 6 || !player.Online {
		t.Fatalf("player = %+v/%v, want an online player at 7,6", player, ok)
	}
}

func TestSetSightRadiusValidates(t *testing.T) {
	l := newVisibilityLedger(8, 8)
	if err := l.SetSightRadius("player-ghost", 1); !errors.Is(err, impl.ErrPlayerNotFound) {
		t.Fatalf("unknown player radius error = %v, want ErrPlayerNotFound", err)
	}
	mustJoin(t, l, "team-a", "player-1")
	if err := l.SetSightRadius("player-1", -1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative radius error = %v, want ErrInvalidRequest", err)
	}
	mustRadius(t, l, "player-1", 2)
	player, ok := l.Player("player-1")
	if !ok || player.SightRadius != 2 {
		t.Fatalf("player radius = %+v/%v, want 2", player, ok)
	}
}

func TestFirstFrameRevealsWithinRadius(t *testing.T) {
	l := newVisibilityLedger(8, 8)
	mustJoin(t, l, "team-a", "player-1")
	mustMove(t, l, "player-1", 2, 2)
	mustRadius(t, l, "player-1", 1)
	mustFrame(t, l, 1)
	mustReveal(t, l, "team-a")
	if state := mustTile(t, l, "team-a", 2, 2); state != impl.TileVisible {
		t.Fatalf("center tile = %v, want TileVisible", state)
	}
	if state := mustTile(t, l, "team-a", 1, 1); state != impl.TileVisible {
		t.Fatalf("corner of the radius = %v, want TileVisible", state)
	}
	if state := mustTile(t, l, "team-a", 3, 3); state != impl.TileVisible {
		t.Fatalf("far corner of the radius = %v, want TileVisible", state)
	}
	if state := mustTile(t, l, "team-a", 0, 0); state != impl.TileUnexplored {
		t.Fatalf("tile outside the radius = %v, want TileUnexplored", state)
	}
	visible, err := l.VisibleTiles("team-a")
	if err != nil {
		t.Fatalf("VisibleTiles failed: %v", err)
	}
	if len(visible) != 9 {
		t.Fatalf("visible tiles = %d, want 9", len(visible))
	}
}

func TestBeginFrameRejectsStaleFrame(t *testing.T) {
	l := newVisibilityLedger(8, 8)
	mustJoin(t, l, "team-a", "player-1")
	mustMove(t, l, "player-1", 2, 2)
	mustFrame(t, l, 1)
	if err := l.BeginFrame(1); !errors.Is(err, impl.ErrStaleFrame) {
		t.Fatalf("repeated frame error = %v, want ErrStaleFrame", err)
	}
	if err := l.BeginFrame(0); !errors.Is(err, impl.ErrStaleFrame) {
		t.Fatalf("older frame error = %v, want ErrStaleFrame", err)
	}
	mustReveal(t, l, "team-a")
	mustFrame(t, l, 2)
	if state := mustTile(t, l, "team-a", 2, 2); state != impl.TileExplored {
		t.Fatalf("tile after new frame = %v, want TileExplored", state)
	}
	visible, err := l.VisibleTiles("team-a")
	if err != nil {
		t.Fatalf("VisibleTiles failed: %v", err)
	}
	if len(visible) != 0 {
		t.Fatalf("visible tiles after new frame = %d, want 0", len(visible))
	}
	if stats := l.Stats(); stats.Frame != 2 {
		t.Fatalf("frame = %d, want 2", stats.Frame)
	}
}

func TestVisibleBecomesExploredOnNextFrame(t *testing.T) {
	l := newVisibilityLedger(16, 16)
	mustJoin(t, l, "team-a", "player-1")
	mustMove(t, l, "player-1", 2, 2)
	mustRadius(t, l, "player-1", 1)
	mustFrame(t, l, 1)
	mustReveal(t, l, "team-a")
	if state := mustTile(t, l, "team-a", 2, 2); state != impl.TileVisible {
		t.Fatalf("tile in frame 1 = %v, want TileVisible", state)
	}
	mustFrame(t, l, 2)
	if state := mustTile(t, l, "team-a", 2, 2); state != impl.TileExplored {
		t.Fatalf("tile in frame 2 = %v, want TileExplored", state)
	}
	mustMove(t, l, "player-1", 8, 8)
	mustReveal(t, l, "team-a")
	if state := mustTile(t, l, "team-a", 8, 8); state != impl.TileVisible {
		t.Fatalf("new tile = %v, want TileVisible", state)
	}
	if state := mustTile(t, l, "team-a", 2, 2); state != impl.TileExplored {
		t.Fatalf("old tile after moving = %v, want TileExplored", state)
	}
	stats := l.Stats()
	if stats.ExploredTiles != 18 || stats.VisibleTiles != 9 {
		t.Fatalf("stats = %+v, want 18 explored and 9 visible tiles", stats)
	}
}

func TestTeamVisionUnionsOnlinePlayers(t *testing.T) {
	l := newVisibilityLedger(10, 10)
	mustJoin(t, l, "team-a", "player-1")
	mustJoin(t, l, "team-a", "player-2")
	mustMove(t, l, "player-1", 1, 1)
	mustMove(t, l, "player-2", 6, 6)
	mustFrame(t, l, 1)
	mustReveal(t, l, "team-a")
	if state := mustTile(t, l, "team-a", 1, 1); state != impl.TileVisible {
		t.Fatalf("first player tile = %v, want TileVisible", state)
	}
	if state := mustTile(t, l, "team-a", 6, 6); state != impl.TileVisible {
		t.Fatalf("second player tile = %v, want TileVisible", state)
	}
	visible, err := l.VisibleTiles("team-a")
	if err != nil {
		t.Fatalf("VisibleTiles failed: %v", err)
	}
	if len(visible) < 2 {
		t.Fatalf("visible tiles = %d, want both player tiles", len(visible))
	}
	if stats := l.Stats(); stats.Teams != 1 || stats.Players != 2 {
		t.Fatalf("stats = %+v, want one team with two players", stats)
	}
}

func TestOtherTeamDoesNotShareVision(t *testing.T) {
	l := newVisibilityLedger(10, 10)
	mustJoin(t, l, "team-a", "player-1")
	mustJoin(t, l, "team-b", "player-2")
	mustMove(t, l, "player-1", 1, 1)
	mustMove(t, l, "player-2", 6, 6)
	mustFrame(t, l, 1)
	mustReveal(t, l, "team-a")
	mustReveal(t, l, "team-b")
	if state := mustTile(t, l, "team-a", 6, 6); state != impl.TileUnexplored {
		t.Fatalf("team-a sees team-b tile as %v, want TileUnexplored", state)
	}
	if state := mustTile(t, l, "team-b", 1, 1); state != impl.TileUnexplored {
		t.Fatalf("team-b sees team-a tile as %v, want TileUnexplored", state)
	}
	if state := mustTile(t, l, "team-a", 1, 1); state != impl.TileVisible {
		t.Fatalf("team-a own tile = %v, want TileVisible", state)
	}
	stats := l.Stats()
	if stats.Teams != 2 || stats.ExploredTiles != 2 || stats.VisibleTiles != 2 {
		t.Fatalf("stats = %+v, want two teams with one tile each", stats)
	}
}

func TestMovePlayerAffectsNextFrameOnly(t *testing.T) {
	l := newVisibilityLedger(12, 12)
	mustJoin(t, l, "team-a", "player-1")
	mustMove(t, l, "player-1", 2, 2)
	mustFrame(t, l, 1)
	mustReveal(t, l, "team-a")
	mustMove(t, l, "player-1", 5, 5)
	if state := mustTile(t, l, "team-a", 2, 2); state != impl.TileVisible {
		t.Fatalf("old tile before new frame = %v, want TileVisible", state)
	}
	if state := mustTile(t, l, "team-a", 5, 5); state != impl.TileUnexplored {
		t.Fatalf("new tile before new frame = %v, want TileUnexplored", state)
	}
	mustFrame(t, l, 2)
	mustReveal(t, l, "team-a")
	if state := mustTile(t, l, "team-a", 2, 2); state != impl.TileExplored {
		t.Fatalf("old tile after new frame = %v, want TileExplored", state)
	}
	if state := mustTile(t, l, "team-a", 5, 5); state != impl.TileVisible {
		t.Fatalf("new tile after new frame = %v, want TileVisible", state)
	}
}

func TestDisconnectPlayerDropsCurrentVisibility(t *testing.T) {
	l := newVisibilityLedger(12, 12)
	mustJoin(t, l, "team-a", "player-1")
	mustMove(t, l, "player-1", 2, 2)
	mustRadius(t, l, "player-1", 1)
	mustFrame(t, l, 1)
	mustReveal(t, l, "team-a")
	if err := l.DisconnectPlayer("player-1"); err != nil {
		t.Fatalf("DisconnectPlayer failed: %v", err)
	}
	if err := l.DisconnectPlayer("player-1"); !errors.Is(err, impl.ErrPlayerOffline) {
		t.Fatalf("second disconnect error = %v, want ErrPlayerOffline", err)
	}
	if err := l.DisconnectPlayer("player-ghost"); !errors.Is(err, impl.ErrPlayerNotFound) {
		t.Fatalf("unknown disconnect error = %v, want ErrPlayerNotFound", err)
	}
	mustFrame(t, l, 2)
	mustReveal(t, l, "team-a")
	if state := mustTile(t, l, "team-a", 2, 2); state != impl.TileExplored {
		t.Fatalf("tile after disconnect = %v, want TileExplored", state)
	}
	visible, err := l.VisibleTiles("team-a")
	if err != nil {
		t.Fatalf("VisibleTiles failed: %v", err)
	}
	if len(visible) != 0 {
		t.Fatalf("visible tiles after disconnect = %d, want 0", len(visible))
	}
	stats := l.Stats()
	if stats.OnlinePlayers != 0 || stats.ExploredTiles != 9 || stats.VisibleTiles != 0 {
		t.Fatalf("stats after disconnect = %+v, want nine explored tiles", stats)
	}
}

func TestReconnectPlayerValidatesAndRestoresOnline(t *testing.T) {
	l := newVisibilityLedger(12, 12)
	mustJoin(t, l, "team-a", "player-1")
	if err := l.ReconnectPlayer("player-1", 1, 1); !errors.Is(err, impl.ErrPlayerOnline) {
		t.Fatalf("reconnect online player error = %v, want ErrPlayerOnline", err)
	}
	if err := l.ReconnectPlayer("player-ghost", 1, 1); !errors.Is(err, impl.ErrPlayerNotFound) {
		t.Fatalf("unknown reconnect error = %v, want ErrPlayerNotFound", err)
	}
	if err := l.DisconnectPlayer("player-1"); err != nil {
		t.Fatalf("DisconnectPlayer failed: %v", err)
	}
	if err := l.ReconnectPlayer("player-1", 99, 1); !errors.Is(err, impl.ErrOutOfBounds) {
		t.Fatalf("out-of-bounds reconnect error = %v, want ErrOutOfBounds", err)
	}
	if err := l.ReconnectPlayer("player-1", 4, 4); err != nil {
		t.Fatalf("ReconnectPlayer failed: %v", err)
	}
	player, ok := l.Player("player-1")
	if !ok || !player.Online || player.X != 4 || player.Y != 4 {
		t.Fatalf("player after reconnect = %+v/%v, want online at 4,4", player, ok)
	}
}

func TestVisibleTilesAreSortedByCoordinates(t *testing.T) {
	l := newVisibilityLedger(10, 10)
	mustJoin(t, l, "team-a", "player-1")
	mustMove(t, l, "player-1", 3, 3)
	mustRadius(t, l, "player-1", 1)
	mustFrame(t, l, 1)
	mustReveal(t, l, "team-a")
	visible, err := l.VisibleTiles("team-a")
	if err != nil {
		t.Fatalf("VisibleTiles failed: %v", err)
	}
	if len(visible) != 9 {
		t.Fatalf("visible tiles = %d, want 9", len(visible))
	}
	if visible[0] != (impl.TileCoord{X: 2, Y: 2}) || visible[8] != (impl.TileCoord{X: 4, Y: 4}) {
		t.Fatalf("visible bounds = %+v ... %+v, want 2,2 ... 4,4", visible[0], visible[8])
	}
	for i := 1; i < len(visible); i++ {
		prev, cur := visible[i-1], visible[i]
		if cur.X < prev.X || (cur.X == prev.X && cur.Y <= prev.Y) {
			t.Fatalf("visible tiles not sorted at %d: %+v then %+v", i, prev, cur)
		}
	}
}

func TestStatsCountersAcrossTeams(t *testing.T) {
	l := newVisibilityLedger(12, 12)
	mustJoin(t, l, "team-a", "player-1")
	mustJoin(t, l, "team-a", "player-2")
	mustJoin(t, l, "team-b", "player-3")
	mustMove(t, l, "player-1", 1, 1)
	mustMove(t, l, "player-2", 2, 2)
	mustMove(t, l, "player-3", 5, 5)
	mustFrame(t, l, 1)
	mustReveal(t, l, "team-a")
	mustReveal(t, l, "team-b")
	stats := l.Stats()
	if stats.Teams != 2 || stats.Players != 3 || stats.OnlinePlayers != 3 {
		t.Fatalf("stats = %+v, want two teams and three online players", stats)
	}
	if stats.ExploredTiles != 3 || stats.VisibleTiles != 3 || stats.Frame != 1 {
		t.Fatalf("stats = %+v, want three explored and visible tiles in frame 1", stats)
	}
	if _, err := l.TileState("team-missing", 0, 0); !errors.Is(err, impl.ErrTeamNotFound) {
		t.Fatalf("unknown team tile error = %v, want ErrTeamNotFound", err)
	}
	if _, err := l.TileState("team-a", 99, 0); !errors.Is(err, impl.ErrOutOfBounds) {
		t.Fatalf("out-of-bounds tile error = %v, want ErrOutOfBounds", err)
	}
}

func TestSnapshotRestorePreservesMasksAndFrame(t *testing.T) {
	l := newVisibilityLedger(12, 12)
	mustJoin(t, l, "team-a", "player-1")
	mustMove(t, l, "player-1", 2, 2)
	mustRadius(t, l, "player-1", 1)
	mustFrame(t, l, 1)
	mustReveal(t, l, "team-a")
	mustFrame(t, l, 2)
	mustMove(t, l, "player-1", 6, 6)
	mustReveal(t, l, "team-a")
	data, err := l.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newVisibilityLedger(12, 12)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if state := mustTile(t, restored, "team-a", 2, 2); state != impl.TileExplored {
		t.Fatalf("restored old tile = %v, want TileExplored", state)
	}
	if state := mustTile(t, restored, "team-a", 6, 6); state != impl.TileVisible {
		t.Fatalf("restored current tile = %v, want TileVisible", state)
	}
	if restored.Stats() != l.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), l.Stats())
	}
	if err := restored.BeginFrame(2); !errors.Is(err, impl.ErrStaleFrame) {
		t.Fatalf("restored stale frame error = %v, want ErrStaleFrame", err)
	}
	if err := restored.BeginFrame(3); err != nil {
		t.Fatalf("BeginFrame(3) failed: %v", err)
	}
	if err := restored.RevealForTeam("team-a"); err != nil {
		t.Fatalf("RevealForTeam after restore failed: %v", err)
	}
	if state := mustTile(t, restored, "team-a", 6, 6); state != impl.TileVisible {
		t.Fatalf("restored tile after new frame = %v, want TileVisible", state)
	}
	player, ok := restored.Player("player-1")
	if !ok || player.X != 6 || player.Y != 6 || !player.Online {
		t.Fatalf("restored player = %+v/%v, want online at 6,6", player, ok)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	l := newVisibilityLedger(12, 12)
	mustJoin(t, l, "team-a", "player-1")
	mustMove(t, l, "player-1", 2, 2)
	mustFrame(t, l, 1)
	mustReveal(t, l, "team-a")
	before := l.Stats()
	if err := l.Restore([]byte("not-a-visibility-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := l.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if after := l.Stats(); after != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", after, before)
	}
	if state := mustTile(t, l, "team-a", 2, 2); state != impl.TileVisible {
		t.Fatalf("tile after bad restore = %v, want TileVisible", state)
	}
	mustFrame(t, l, 2)
	if state := mustTile(t, l, "team-a", 2, 2); state != impl.TileExplored {
		t.Fatalf("tile after next frame = %v, want TileExplored", state)
	}
}
