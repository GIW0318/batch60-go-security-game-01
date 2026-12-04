package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch60-go-safety-net-05"
)

var ledgerNow = time.Date(2026, 10, 6, 9, 15, 0, 0, time.UTC)

func newLedger(window time.Duration) *impl.HostkeyRotationLedger {
	l := impl.NewHostkeyRotationLedger(impl.HostkeyConfig{OverlapWindow: window})
	l.SetNow(ledgerNow)
	return l
}

func mustLedgerHost(t *testing.T, l *impl.HostkeyRotationLedger, hostID string) {
	t.Helper()
	if err := l.RegisterHost(hostID); err != nil {
		t.Fatalf("RegisterHost(%q) failed: %v", hostID, err)
	}
}

func mustLedgerKey(t *testing.T, l *impl.HostkeyRotationLedger, hostID, fingerprint string) {
	t.Helper()
	if err := l.RegisterKey(hostID, fingerprint); err != nil {
		t.Fatalf("RegisterKey(%q, %q) failed: %v", hostID, fingerprint, err)
	}
}

func mustBeginRotation(t *testing.T, l *impl.HostkeyRotationLedger, hostID, fingerprint string) impl.RotationWindow {
	t.Helper()
	window, err := l.BeginRotation(hostID, fingerprint)
	if err != nil {
		t.Fatalf("BeginRotation(%q, %q) failed: %v", hostID, fingerprint, err)
	}
	return window
}

func mustPromote(t *testing.T, l *impl.HostkeyRotationLedger, hostID string) {
	t.Helper()
	if err := l.Promote(hostID); err != nil {
		t.Fatalf("Promote(%q) failed: %v", hostID, err)
	}
}

func TestRegisterHostValidatesAndRejectsDuplicates(t *testing.T) {
	l := newLedger(10 * time.Minute)
	if err := l.RegisterHost("  "); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("blank host error = %v, want ErrInvalidArgument", err)
	}
	mustLedgerHost(t, l, "host-a")
	if err := l.RegisterHost("host-a"); !errors.Is(err, impl.ErrHostExists) {
		t.Fatalf("duplicate host error = %v, want ErrHostExists", err)
	}
	if _, err := l.Status("host-ghost"); !errors.Is(err, impl.ErrHostNotFound) {
		t.Fatalf("status of unknown host = %v, want ErrHostNotFound", err)
	}
	if _, err := l.Trust("host-ghost", "SHA256:aa"); !errors.Is(err, impl.ErrHostNotFound) {
		t.Fatalf("trust of unknown host = %v, want ErrHostNotFound", err)
	}
}

func TestRegisterKeyNeedsHostAndSingleCurrent(t *testing.T) {
	l := newLedger(10 * time.Minute)
	mustLedgerHost(t, l, "host-a")
	if err := l.RegisterKey("host-a", " "); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("blank fingerprint error = %v, want ErrInvalidArgument", err)
	}
	if err := l.RegisterKey("host-ghost", "SHA256:aa"); !errors.Is(err, impl.ErrHostNotFound) {
		t.Fatalf("key on unknown host error = %v, want ErrHostNotFound", err)
	}
	mustLedgerKey(t, l, "host-a", "SHA256:aa")
	if err := l.RegisterKey("host-a", "SHA256:aa"); err != nil {
		t.Fatalf("same current key registration = %v, want nil", err)
	}
	if err := l.RegisterKey("host-a", "SHA256:bb"); !errors.Is(err, impl.ErrKeyInUse) {
		t.Fatalf("second current key error = %v, want ErrKeyInUse", err)
	}
	status, err := l.Status("host-a")
	if err != nil {
		t.Fatalf("Status failed: %v", err)
	}
	if status.Current != "SHA256:aa" || status.Pending != "" {
		t.Fatalf("status = %+v, want only SHA256:aa as current", status)
	}
}

func TestBeginRotationValidatesInput(t *testing.T) {
	l := newLedger(10 * time.Minute)
	if _, err := l.BeginRotation("", "SHA256:bb"); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("blank host error = %v, want ErrInvalidArgument", err)
	}
	mustLedgerHost(t, l, "host-a")
	if _, err := l.BeginRotation("host-a", " "); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("blank next key error = %v, want ErrInvalidArgument", err)
	}
	if _, err := l.BeginRotation("host-a", "SHA256:bb"); !errors.Is(err, impl.ErrNoCurrentKey) {
		t.Fatalf("rotation without current key error = %v, want ErrNoCurrentKey", err)
	}
	if _, err := l.BeginRotation("host-ghost", "SHA256:bb"); !errors.Is(err, impl.ErrHostNotFound) {
		t.Fatalf("rotation on unknown host error = %v, want ErrHostNotFound", err)
	}
	mustLedgerKey(t, l, "host-a", "SHA256:aa")
	if _, err := l.BeginRotation("host-a", "SHA256:aa"); !errors.Is(err, impl.ErrKeyInUse) {
		t.Fatalf("rotation to the current key error = %v, want ErrKeyInUse", err)
	}
	window := mustBeginRotation(t, l, "host-a", "SHA256:bb")
	if window.HostID != "host-a" || window.NextFingerprint != "SHA256:bb" || !window.OpenedAt.Equal(ledgerNow) {
		t.Fatalf("window = %+v, want host-a/SHA256:bb at %v", window, ledgerNow)
	}
	status, err := l.Status("host-a")
	if err != nil {
		t.Fatalf("Status failed: %v", err)
	}
	if status.Current != "SHA256:aa" || status.Pending != "SHA256:bb" {
		t.Fatalf("status after BeginRotation = %+v, want current SHA256:aa and pending SHA256:bb", status)
	}
}

func TestPromoteRequiresPendingRotation(t *testing.T) {
	l := newLedger(10 * time.Minute)
	mustLedgerHost(t, l, "host-a")
	mustLedgerKey(t, l, "host-a", "SHA256:aa")
	if err := l.Promote("host-a"); !errors.Is(err, impl.ErrNoPendingRotation) {
		t.Fatalf("promote without pending error = %v, want ErrNoPendingRotation", err)
	}
	if err := l.Promote("host-ghost"); !errors.Is(err, impl.ErrHostNotFound) {
		t.Fatalf("promote on unknown host error = %v, want ErrHostNotFound", err)
	}
	status, err := l.Status("host-a")
	if err != nil {
		t.Fatalf("Status failed: %v", err)
	}
	if status.Current != "SHA256:aa" || len(status.Overlap) != 0 {
		t.Fatalf("status after failed promote = %+v, want unchanged current key", status)
	}
}

func TestPromoteMovesPendingToCurrentWithOverlap(t *testing.T) {
	l := newLedger(10 * time.Minute)
	mustLedgerHost(t, l, "host-a")
	mustLedgerKey(t, l, "host-a", "SHA256:aa")
	mustBeginRotation(t, l, "host-a", "SHA256:bb")
	mustPromote(t, l, "host-a")
	status, err := l.Status("host-a")
	if err != nil {
		t.Fatalf("Status failed: %v", err)
	}
	if status.Current != "SHA256:bb" || status.Pending != "" {
		t.Fatalf("status after promote = %+v, want current SHA256:bb with no pending", status)
	}
	if len(status.Overlap) != 1 || status.Overlap[0].Fingerprint != "SHA256:aa" {
		t.Fatalf("overlap = %+v, want the previous key SHA256:aa", status.Overlap)
	}
	if want := ledgerNow.Add(10 * time.Minute); !status.Overlap[0].ExpiresAt.Equal(want) {
		t.Fatalf("overlap expiry = %v, want %v", status.Overlap[0].ExpiresAt, want)
	}
	if trusted, err := l.Trust("host-a", "SHA256:aa"); err != nil || !trusted {
		t.Fatalf("trust of previous key = %v/%v, want true nil", trusted, err)
	}
	if trusted, err := l.Trust("host-a", "SHA256:bb"); err != nil || !trusted {
		t.Fatalf("trust of promoted key = %v/%v, want true nil", trusted, err)
	}
	if err := l.Promote("host-a"); !errors.Is(err, impl.ErrNoPendingRotation) {
		t.Fatalf("second promote error = %v, want ErrNoPendingRotation", err)
	}
}

func TestTrustReportsCurrentOverlapAndUnknown(t *testing.T) {
	l := newLedger(10 * time.Minute)
	mustLedgerHost(t, l, "host-a")
	mustLedgerKey(t, l, "host-a", "SHA256:aa")
	mustBeginRotation(t, l, "host-a", "SHA256:bb")
	trusted, err := l.Trust("host-a", "SHA256:bb")
	if err != nil {
		t.Fatalf("trust of pending key failed: %v", err)
	}
	if trusted {
		t.Fatal("pending key is trusted before promotion")
	}
	l.SetNow(ledgerNow.Add(2 * time.Minute))
	mustPromote(t, l, "host-a")
	if trusted, err := l.Trust("host-a", "SHA256:aa"); err != nil || !trusted {
		t.Fatalf("trust of overlap key = %v/%v, want true nil", trusted, err)
	}
	if trusted, err := l.Trust("host-a", "SHA256:cc"); err != nil || trusted {
		t.Fatalf("trust of unknown key = %v/%v, want false nil", trusted, err)
	}
}

func TestTrustRejectsInvalidOrUnknownHost(t *testing.T) {
	l := newLedger(10 * time.Minute)
	mustLedgerHost(t, l, "host-a")
	mustLedgerKey(t, l, "host-a", "SHA256:aa")
	if _, err := l.Trust("host-a", ""); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("blank fingerprint error = %v, want ErrInvalidArgument", err)
	}
	if _, err := l.Trust("host-ghost", "SHA256:aa"); !errors.Is(err, impl.ErrHostNotFound) {
		t.Fatalf("unknown host error = %v, want ErrHostNotFound", err)
	}
	if trusted, err := l.Trust("host-a", "SHA256:aa"); err != nil || !trusted {
		t.Fatalf("trust of current key = %v/%v, want true nil", trusted, err)
	}
}

func TestRetireDropsOverlapKey(t *testing.T) {
	l := newLedger(10 * time.Minute)
	mustLedgerHost(t, l, "host-a")
	mustLedgerKey(t, l, "host-a", "SHA256:aa")
	mustBeginRotation(t, l, "host-a", "SHA256:bb")
	mustPromote(t, l, "host-a")
	if err := l.Retire("host-a", "SHA256:aa"); err != nil {
		t.Fatalf("Retire overlap key failed: %v", err)
	}
	trusted, err := l.Trust("host-a", "SHA256:aa")
	if err != nil {
		t.Fatalf("trust after retire failed: %v", err)
	}
	if trusted {
		t.Fatal("retired key is still trusted")
	}
	if err := l.Retire("host-a", "SHA256:aa"); err != nil {
		t.Fatalf("repeated Retire error = %v, want nil", err)
	}
	status, err := l.Status("host-a")
	if err != nil {
		t.Fatalf("Status failed: %v", err)
	}
	if status.Current != "SHA256:bb" || len(status.Overlap) != 0 || status.Retired != 1 {
		t.Fatalf("status after retire = %+v, want current SHA256:bb and one retired key", status)
	}
}

func TestRetireRejectsCurrentKeyAndUnknownKey(t *testing.T) {
	l := newLedger(10 * time.Minute)
	mustLedgerHost(t, l, "host-a")
	mustLedgerKey(t, l, "host-a", "SHA256:aa")
	if err := l.Retire("host-a", "SHA256:aa"); !errors.Is(err, impl.ErrKeyInUse) {
		t.Fatalf("retire current key error = %v, want ErrKeyInUse", err)
	}
	if err := l.Retire("host-a", "SHA256:cc"); !errors.Is(err, impl.ErrUnknownKey) {
		t.Fatalf("retire unknown key error = %v, want ErrUnknownKey", err)
	}
	if err := l.Retire("host-ghost", "SHA256:aa"); !errors.Is(err, impl.ErrHostNotFound) {
		t.Fatalf("retire on unknown host error = %v, want ErrHostNotFound", err)
	}
	if err := l.Retire("host-a", " "); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("retire blank key error = %v, want ErrInvalidArgument", err)
	}
}

func TestSweepWithoutClosedWindowsReturnsZero(t *testing.T) {
	l := newLedger(10 * time.Minute)
	mustLedgerHost(t, l, "host-a")
	mustLedgerKey(t, l, "host-a", "SHA256:aa")
	mustBeginRotation(t, l, "host-a", "SHA256:bb")
	mustPromote(t, l, "host-a")
	swept, err := l.Sweep("host-a")
	if err != nil {
		t.Fatalf("Sweep failed: %v", err)
	}
	if swept != 0 {
		t.Fatalf("swept = %d, want 0 while the window is open", swept)
	}
	if _, err := l.Sweep("host-ghost"); !errors.Is(err, impl.ErrHostNotFound) {
		t.Fatalf("sweep on unknown host error = %v, want ErrHostNotFound", err)
	}
	if trusted, err := l.Trust("host-a", "SHA256:aa"); err != nil || !trusted {
		t.Fatalf("overlap key after sweep = %v/%v, want true nil", trusted, err)
	}
}

func TestStatusReportsKeysAndRetiredCount(t *testing.T) {
	l := newLedger(10 * time.Minute)
	mustLedgerHost(t, l, "host-a")
	mustLedgerKey(t, l, "host-a", "SHA256:aa")
	mustBeginRotation(t, l, "host-a", "SHA256:bb")
	if _, err := l.Status("host-ghost"); !errors.Is(err, impl.ErrHostNotFound) {
		t.Fatalf("status of unknown host error = %v, want ErrHostNotFound", err)
	}
	status, err := l.Status("host-a")
	if err != nil {
		t.Fatalf("Status failed: %v", err)
	}
	if status.HostID != "host-a" || status.Current != "SHA256:aa" || status.Pending != "SHA256:bb" {
		t.Fatalf("status = %+v, want host-a with current SHA256:aa and pending SHA256:bb", status)
	}
	if status.Retired != 0 || len(status.Overlap) != 0 {
		t.Fatalf("status = %+v, want no overlap or retired keys", status)
	}
}

func TestStatsCountsHostsKeysAndOverlap(t *testing.T) {
	l := newLedger(10 * time.Minute)
	mustLedgerHost(t, l, "host-a")
	mustLedgerHost(t, l, "host-b")
	mustLedgerKey(t, l, "host-a", "SHA256:aa")
	mustLedgerKey(t, l, "host-b", "SHA256:cc")
	mustBeginRotation(t, l, "host-a", "SHA256:bb")
	mustPromote(t, l, "host-a")
	mustBeginRotation(t, l, "host-b", "SHA256:dd")
	stats := l.Stats()
	if stats.Hosts != 2 || stats.Pending != 1 || stats.Overlap != 1 || stats.Retired != 0 {
		t.Fatalf("stats = %+v, want two hosts, one pending, one overlap and no retired keys", stats)
	}
	if err := l.Retire("host-a", "SHA256:aa"); err != nil {
		t.Fatalf("Retire failed: %v", err)
	}
	if stats := l.Stats(); stats.Overlap != 0 || stats.Retired != 1 || stats.Pending != 1 {
		t.Fatalf("stats after retire = %+v, want no overlap and one retired key", stats)
	}
}

func TestSnapshotRestorePreservesLedgerState(t *testing.T) {
	l := newLedger(10 * time.Minute)
	mustLedgerHost(t, l, "host-a")
	mustLedgerHost(t, l, "host-b")
	mustLedgerKey(t, l, "host-a", "SHA256:aa")
	mustLedgerKey(t, l, "host-b", "SHA256:cc")
	mustBeginRotation(t, l, "host-a", "SHA256:bb")
	mustBeginRotation(t, l, "host-b", "SHA256:dd")
	mustPromote(t, l, "host-b")
	if err := l.Retire("host-b", "SHA256:cc"); err != nil {
		t.Fatalf("Retire failed: %v", err)
	}
	data, err := l.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewHostkeyRotationLedger(impl.HostkeyConfig{OverlapWindow: time.Minute})
	restored.SetNow(ledgerNow)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config().OverlapWindow != 10*time.Minute {
		t.Fatalf("restored window = %v, want 10m", restored.Config().OverlapWindow)
	}
	if restored.Stats() != l.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), l.Stats())
	}
	status, err := restored.Status("host-a")
	if err != nil {
		t.Fatalf("restored Status failed: %v", err)
	}
	if status.Current != "SHA256:aa" || status.Pending != "SHA256:bb" {
		t.Fatalf("restored host-a = %+v, want current SHA256:aa and pending SHA256:bb", status)
	}
	status, err = restored.Status("host-b")
	if err != nil {
		t.Fatalf("restored Status failed: %v", err)
	}
	if status.Current != "SHA256:dd" || status.Retired != 1 || len(status.Overlap) != 0 {
		t.Fatalf("restored host-b = %+v, want current SHA256:dd and one retired key", status)
	}
	mustPromote(t, restored, "host-a")
	if trusted, err := restored.Trust("host-a", "SHA256:aa"); err != nil || !trusted {
		t.Fatalf("restored overlap trust = %v/%v, want true nil", trusted, err)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	l := newLedger(10 * time.Minute)
	mustLedgerHost(t, l, "host-a")
	mustLedgerKey(t, l, "host-a", "SHA256:aa")
	before := l.Stats()
	if err := l.Restore([]byte("not-a-ledger")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := l.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if after := l.Stats(); after != before {
		t.Fatalf("stats after failed restore = %+v, want %+v", after, before)
	}
	status, err := l.Status("host-a")
	if err != nil {
		t.Fatalf("Status after failed restore failed: %v", err)
	}
	if status.Current != "SHA256:aa" {
		t.Fatalf("current key after failed restore = %q, want SHA256:aa", status.Current)
	}
}

func TestConcurrentPromoteAppliesOnce(t *testing.T) {
	l := newLedger(10 * time.Minute)
	mustLedgerHost(t, l, "host-a")
	mustLedgerKey(t, l, "host-a", "SHA256:aa")
	mustBeginRotation(t, l, "host-a", "SHA256:bb")

	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- l.Promote("host-a")
		}()
	}
	wg.Wait()
	close(errs)
	applied := 0
	for err := range errs {
		if err == nil {
			applied++
			continue
		}
		if !errors.Is(err, impl.ErrNoPendingRotation) {
			t.Fatalf("concurrent promote error = %v, want ErrNoPendingRotation", err)
		}
	}
	if applied != 1 {
		t.Fatalf("applied promotions = %d, want exactly 1", applied)
	}
	status, err := l.Status("host-a")
	if err != nil {
		t.Fatalf("Status failed: %v", err)
	}
	if status.Current != "SHA256:bb" || status.Pending != "" || len(status.Overlap) != 1 {
		t.Fatalf("status after concurrent promote = %+v, want one current, no pending and one overlap", status)
	}
}
