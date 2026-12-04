package task

import (
	"errors"
	"testing"

	impl "gsb/batch60-go-safety-net-09"
)

func newGuard(max int) *impl.DeflateContextGuard {
	return impl.NewDeflateContextGuard(impl.DeflateConfig{MaxSessions: max})
}

func mustOpenSession(t *testing.T, g *impl.DeflateContextGuard, connID string, directions []string) {
	t.Helper()
	if err := g.OpenSession(connID, directions); err != nil {
		t.Fatalf("OpenSession(%q) failed: %v", connID, err)
	}
}

func mustBeginFrame(t *testing.T, g *impl.DeflateContextGuard, connID, direction string) impl.FrameToken {
	t.Helper()
	token, err := g.BeginFrame(connID, direction)
	if err != nil {
		t.Fatalf("BeginFrame(%q, %q) failed: %v", connID, direction, err)
	}
	return token
}

func mustCommitFrame(t *testing.T, g *impl.DeflateContextGuard, token impl.FrameToken) int {
	t.Helper()
	epoch, err := g.CommitFrame(token.Token)
	if err != nil {
		t.Fatalf("CommitFrame(%q) failed: %v", token.Token, err)
	}
	return epoch
}

func TestOpenSessionValidatesConnAndDirections(t *testing.T) {
	g := newGuard(4)
	if err := g.OpenSession("  ", []string{"client_to_server"}); !errors.Is(err, impl.ErrInvalidConn) {
		t.Fatalf("blank connection error = %v, want ErrInvalidConn", err)
	}
	if err := g.OpenSession("conn-a", nil); !errors.Is(err, impl.ErrInvalidDirection) {
		t.Fatalf("empty directions error = %v, want ErrInvalidDirection", err)
	}
	if err := g.OpenSession("conn-a", []string{"sideways"}); !errors.Is(err, impl.ErrInvalidDirection) {
		t.Fatalf("unknown direction error = %v, want ErrInvalidDirection", err)
	}
	if err := g.OpenSession("conn-a", []string{"client_to_server", "client_to_server"}); !errors.Is(err, impl.ErrInvalidDirection) {
		t.Fatalf("duplicate direction error = %v, want ErrInvalidDirection", err)
	}
	if err := g.OpenSession("conn-a", []string{"client_to_server", ""}); !errors.Is(err, impl.ErrInvalidDirection) {
		t.Fatalf("blank direction error = %v, want ErrInvalidDirection", err)
	}
	mustOpenSession(t, g, "conn-a", []string{"server_to_client", "client_to_server"})
	state, ok := g.State("conn-a")
	if !ok || len(state.Negotiated) != 2 {
		t.Fatalf("state = %+v/%v, want two negotiated directions", state, ok)
	}
	if state.Negotiated[0] != "client_to_server" || state.Negotiated[1] != "server_to_client" {
		t.Fatalf("negotiated = %v, want client_to_server before server_to_client", state.Negotiated)
	}
}

func TestOpenSessionRejectsDuplicateAndBudget(t *testing.T) {
	g := newGuard(2)
	mustOpenSession(t, g, "conn-a", []string{"client_to_server"})
	if err := g.OpenSession("conn-a", []string{"client_to_server"}); !errors.Is(err, impl.ErrSessionExists) {
		t.Fatalf("duplicate session error = %v, want ErrSessionExists", err)
	}
	mustOpenSession(t, g, "conn-b", []string{"client_to_server"})
	if err := g.OpenSession("conn-c", []string{"client_to_server"}); !errors.Is(err, impl.ErrSessionBudget) {
		t.Fatalf("over-budget session error = %v, want ErrSessionBudget", err)
	}
	if err := g.CloseSession("conn-a"); err != nil {
		t.Fatalf("CloseSession failed: %v", err)
	}
	mustOpenSession(t, g, "conn-c", []string{"client_to_server"})
	if stats := g.Stats(); stats.Sessions != 2 {
		t.Fatalf("sessions = %d, want 2", stats.Sessions)
	}
}

func TestBeginFrameRequiresSession(t *testing.T) {
	g := newGuard(4)
	if _, err := g.BeginFrame("conn-ghost", "client_to_server"); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("begin on unknown session error = %v, want ErrSessionNotFound", err)
	}
	if _, err := g.BeginFrame("  ", "client_to_server"); !errors.Is(err, impl.ErrInvalidConn) {
		t.Fatalf("begin on blank connection error = %v, want ErrInvalidConn", err)
	}
}

func TestBeginFrameRequiresNegotiatedDirection(t *testing.T) {
	g := newGuard(4)
	mustOpenSession(t, g, "conn-a", []string{"client_to_server"})
	if _, err := g.BeginFrame("conn-a", "server_to_client"); !errors.Is(err, impl.ErrDirectionNotNegotiated) {
		t.Fatalf("unnegotiated direction error = %v, want ErrDirectionNotNegotiated", err)
	}
	if _, err := g.BeginFrame("conn-a", "sideways"); !errors.Is(err, impl.ErrInvalidDirection) {
		t.Fatalf("invalid direction error = %v, want ErrInvalidDirection", err)
	}
	if state, ok := g.State("conn-a"); !ok || state.OpenFrames != 0 {
		t.Fatalf("state after rejected begins = %+v/%v, want no open frames", state, ok)
	}
}

func TestBeginFrameReturnsEpochAndDictionary(t *testing.T) {
	g := newGuard(4)
	mustOpenSession(t, g, "conn-a", []string{"client_to_server", "server_to_client"})
	inbound := mustBeginFrame(t, g, "conn-a", "client_to_server")
	outbound := mustBeginFrame(t, g, "conn-a", "server_to_client")
	if inbound.ConnID != "conn-a" || inbound.Direction != "client_to_server" || inbound.Epoch != 0 {
		t.Fatalf("inbound token = %+v, want conn-a/client_to_server at epoch 0", inbound)
	}
	if outbound.Direction != "server_to_client" || outbound.Epoch != 0 {
		t.Fatalf("outbound token = %+v, want server_to_client at epoch 0", outbound)
	}
	if inbound.Token == "" || inbound.Token == outbound.Token || inbound.Dictionary == "" {
		t.Fatalf("tokens = %+v / %+v, want distinct non-empty tokens and dictionaries", inbound, outbound)
	}
	if inbound.Sequence <= 0 || outbound.Sequence <= inbound.Sequence {
		t.Fatalf("sequences = %d/%d, want increasing positive values", inbound.Sequence, outbound.Sequence)
	}
	state, ok := g.State("conn-a")
	if !ok || state.OpenFrames != 2 {
		t.Fatalf("state = %+v/%v, want two open frames", state, ok)
	}
	if epoch := mustCommitFrame(t, g, inbound); epoch != 0 {
		t.Fatalf("commit epoch = %d, want 0", epoch)
	}
	if epoch := mustCommitFrame(t, g, outbound); epoch != 0 {
		t.Fatalf("commit epoch = %d, want 0", epoch)
	}
}

func TestCommitFrameAdvancesSession(t *testing.T) {
	g := newGuard(4)
	mustOpenSession(t, g, "conn-a", []string{"client_to_server"})
	token := mustBeginFrame(t, g, "conn-a", "client_to_server")
	if epoch := mustCommitFrame(t, g, token); epoch != 0 {
		t.Fatalf("commit epoch = %d, want 0", epoch)
	}
	state, ok := g.State("conn-a")
	if !ok || state.Committed != 1 || state.OpenFrames != 0 {
		t.Fatalf("state after commit = %+v/%v, want one commit and no open frame", state, ok)
	}
	if stats := g.Stats(); stats.Frames != 1 {
		t.Fatalf("frames = %d, want 1", stats.Frames)
	}
	if _, err := g.CommitFrame(token.Token); !errors.Is(err, impl.ErrStaleToken) {
		t.Fatalf("repeated commit error = %v, want ErrStaleToken", err)
	}
}

func TestCommitFrameRejectsUnknownToken(t *testing.T) {
	g := newGuard(4)
	mustOpenSession(t, g, "conn-a", []string{"client_to_server"})
	for _, token := range []string{"", "bogus-token"} {
		if _, err := g.CommitFrame(token); !errors.Is(err, impl.ErrStaleToken) {
			t.Fatalf("CommitFrame(%q) error = %v, want ErrStaleToken", token, err)
		}
	}
	if stats := g.Stats(); stats.Rejected != 2 || stats.Frames != 0 {
		t.Fatalf("stats = %+v, want two rejected commits and no frames", stats)
	}
}

func TestSequentialFramesKeepDictionary(t *testing.T) {
	g := newGuard(4)
	mustOpenSession(t, g, "conn-a", []string{"client_to_server"})
	first := mustBeginFrame(t, g, "conn-a", "client_to_server")
	mustCommitFrame(t, g, first)
	second := mustBeginFrame(t, g, "conn-a", "client_to_server")
	if second.Epoch != first.Epoch {
		t.Fatalf("second epoch = %d, want the takeover epoch %d", second.Epoch, first.Epoch)
	}
	if second.Dictionary != first.Dictionary {
		t.Fatalf("second dictionary = %q, want the takeover dictionary %q", second.Dictionary, first.Dictionary)
	}
	mustCommitFrame(t, g, second)
	if stats := g.Stats(); stats.Frames != 2 || stats.Resets != 0 {
		t.Fatalf("stats = %+v, want two frames and no resets", stats)
	}
}

func TestResetContextStartsNewEpoch(t *testing.T) {
	g := newGuard(4)
	mustOpenSession(t, g, "conn-a", []string{"client_to_server", "server_to_client"})
	before := mustBeginFrame(t, g, "conn-a", "client_to_server")
	mustCommitFrame(t, g, before)
	epoch, err := g.ResetContext("conn-a", "client_to_server")
	if err != nil {
		t.Fatalf("ResetContext failed: %v", err)
	}
	if epoch != 1 {
		t.Fatalf("reset epoch = %d, want 1", epoch)
	}
	after := mustBeginFrame(t, g, "conn-a", "client_to_server")
	if after.Epoch != 1 || after.Dictionary == before.Dictionary {
		t.Fatalf("token after reset = %+v, want epoch 1 with a fresh dictionary", after)
	}
	state, ok := g.State("conn-a")
	if !ok || state.ClientEpoch != 1 || state.ServerEpoch != 0 || state.Resets != 1 {
		t.Fatalf("state after reset = %+v/%v, want client epoch 1, server epoch 0 and one reset", state, ok)
	}
}

func TestResetRejectsUnnegotiatedDirection(t *testing.T) {
	g := newGuard(4)
	mustOpenSession(t, g, "conn-a", []string{"client_to_server"})
	if _, err := g.ResetContext("conn-a", "server_to_client"); !errors.Is(err, impl.ErrDirectionNotNegotiated) {
		t.Fatalf("unnegotiated reset error = %v, want ErrDirectionNotNegotiated", err)
	}
	if _, err := g.ResetContext("conn-a", "sideways"); !errors.Is(err, impl.ErrInvalidDirection) {
		t.Fatalf("invalid reset direction error = %v, want ErrInvalidDirection", err)
	}
	if _, err := g.ResetContext("conn-ghost", "client_to_server"); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("reset on unknown session error = %v, want ErrSessionNotFound", err)
	}
}

func TestCloseSessionRejectsFurtherFrames(t *testing.T) {
	g := newGuard(4)
	mustOpenSession(t, g, "conn-a", []string{"client_to_server"})
	token := mustBeginFrame(t, g, "conn-a", "client_to_server")
	if err := g.CloseSession("conn-a"); err != nil {
		t.Fatalf("CloseSession failed: %v", err)
	}
	if _, ok := g.State("conn-a"); ok {
		t.Fatal("closed session is still visible")
	}
	if _, err := g.BeginFrame("conn-a", "client_to_server"); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("begin after close error = %v, want ErrSessionNotFound", err)
	}
	if _, err := g.CommitFrame(token.Token); !errors.Is(err, impl.ErrStaleToken) {
		t.Fatalf("commit after close error = %v, want ErrStaleToken", err)
	}
	if err := g.CloseSession("conn-a"); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("second close error = %v, want ErrSessionNotFound", err)
	}
	if err := g.CloseSession(" "); !errors.Is(err, impl.ErrInvalidConn) {
		t.Fatalf("close blank connection error = %v, want ErrInvalidConn", err)
	}
}

func TestStateReportsSession(t *testing.T) {
	g := newGuard(4)
	if state, ok := g.State("conn-ghost"); ok {
		t.Fatalf("State(unknown) = %+v/%v, want false", state, ok)
	}
	mustOpenSession(t, g, "conn-a", []string{"server_to_client", "client_to_server"})
	state, ok := g.State("conn-a")
	if !ok || state.ConnID != "conn-a" || state.Committed != 0 || state.Resets != 0 || state.OpenFrames != 0 {
		t.Fatalf("state = %+v/%v, want a fresh conn-a session", state, ok)
	}
	if state.ClientEpoch != 0 || state.ServerEpoch != 0 {
		t.Fatalf("epochs = %d/%d, want 0/0", state.ClientEpoch, state.ServerEpoch)
	}
}

func TestStatsCountsFramesResetsRejected(t *testing.T) {
	g := newGuard(4)
	mustOpenSession(t, g, "conn-a", []string{"client_to_server", "server_to_client"})
	mustOpenSession(t, g, "conn-b", []string{"client_to_server"})
	for i := 0; i < 2; i++ {
		token := mustBeginFrame(t, g, "conn-a", "client_to_server")
		mustCommitFrame(t, g, token)
	}
	if _, err := g.ResetContext("conn-a", "server_to_client"); err != nil {
		t.Fatalf("ResetContext failed: %v", err)
	}
	token := mustBeginFrame(t, g, "conn-b", "client_to_server")
	mustCommitFrame(t, g, token)
	if _, err := g.CommitFrame("bogus"); !errors.Is(err, impl.ErrStaleToken) {
		t.Fatalf("stale commit error = %v, want ErrStaleToken", err)
	}
	stats := g.Stats()
	if stats.Sessions != 2 || stats.Frames != 3 || stats.Resets != 1 || stats.Rejected != 1 || stats.OpenFrames != 0 {
		t.Fatalf("stats = %+v, want two sessions, three frames, one reset, one rejection and no open frames", stats)
	}
}

func TestSnapshotRestorePreservesSessions(t *testing.T) {
	g := newGuard(8)
	mustOpenSession(t, g, "conn-a", []string{"client_to_server", "server_to_client"})
	mustOpenSession(t, g, "conn-b", []string{"client_to_server"})
	first := mustBeginFrame(t, g, "conn-a", "client_to_server")
	mustCommitFrame(t, g, first)
	second := mustBeginFrame(t, g, "conn-a", "client_to_server")
	mustCommitFrame(t, g, second)
	if _, err := g.ResetContext("conn-a", "client_to_server"); err != nil {
		t.Fatalf("ResetContext failed: %v", err)
	}
	open := mustBeginFrame(t, g, "conn-a", "server_to_client")
	bToken := mustBeginFrame(t, g, "conn-b", "client_to_server")
	mustCommitFrame(t, g, bToken)
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newGuard(1)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != g.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), g.Config())
	}
	if restored.Stats() != g.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), g.Stats())
	}
	state, ok := restored.State("conn-a")
	if !ok || state.ClientEpoch != 1 || state.ServerEpoch != 0 || state.Committed != 2 || state.Resets != 1 || state.OpenFrames != 1 {
		t.Fatalf("restored conn-a = %+v/%v, want client epoch 1, server epoch 0, two commits and one open frame", state, ok)
	}
	fresh := mustBeginFrame(t, restored, "conn-a", "client_to_server")
	if fresh.Epoch != 1 || fresh.Dictionary == first.Dictionary {
		t.Fatalf("fresh token after restore = %+v, want epoch 1 with a new dictionary", fresh)
	}
	if fresh.Sequence <= open.Sequence {
		t.Fatalf("sequence after restore = %d, want it to continue after %d", fresh.Sequence, open.Sequence)
	}
	if epoch := mustCommitFrame(t, restored, open); epoch != 0 {
		t.Fatalf("restored open frame commit epoch = %d, want 0", epoch)
	}
	if stats := restored.Stats(); stats.Frames != 4 || stats.OpenFrames != 1 {
		t.Fatalf("stats after restored commit = %+v, want four frames and one open frame", stats)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	g := newGuard(4)
	mustOpenSession(t, g, "conn-a", []string{"client_to_server"})
	token := mustBeginFrame(t, g, "conn-a", "client_to_server")
	before := g.Stats()
	for _, payload := range [][]byte{nil, []byte("not-a-snapshot"), []byte("{}")} {
		if err := g.Restore(payload); !errors.Is(err, impl.ErrBadSnapshot) {
			t.Fatalf("Restore(%q) error = %v, want ErrBadSnapshot", string(payload), err)
		}
	}
	if after := g.Stats(); after != before {
		t.Fatalf("stats after failed restore = %+v, want %+v", after, before)
	}
	state, ok := g.State("conn-a")
	if !ok || state.OpenFrames != 1 {
		t.Fatalf("state after failed restore = %+v/%v, want the open frame", state, ok)
	}
	if epoch := mustCommitFrame(t, g, token); epoch != 0 {
		t.Fatalf("commit after failed restore epoch = %d, want 0", epoch)
	}
}
