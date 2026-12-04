package task

import (
	"errors"
	"testing"

	impl "gsb/batch60-go-safety-net-04"
)

func newStarttlsGuard(policy impl.EncryptionPolicy) *impl.StarttlsDowngradeGuard {
	return impl.NewStarttlsDowngradeGuard(impl.StarttlsConfig{DefaultPolicy: policy})
}

func mustRegisterStarttlsPeer(t *testing.T, g *impl.StarttlsDowngradeGuard, host string, extensions []string) {
	t.Helper()
	if err := g.RegisterPeer(host, extensions); err != nil {
		t.Fatalf("RegisterPeer(%q) failed: %v", host, err)
	}
}

func mustOpenStarttlsConnection(t *testing.T, g *impl.StarttlsDowngradeGuard, id, host string) {
	t.Helper()
	if err := g.Open(id, host); err != nil {
		t.Fatalf("Open(%q, %q) failed: %v", id, host, err)
	}
}

func TestRegisterPeerValidation(t *testing.T) {
	g := newStarttlsGuard(impl.EncryptionOptional)
	if err := g.RegisterPeer("", nil); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank host error = %v, want ErrInvalidRequest", err)
	}
	mustRegisterStarttlsPeer(t, g, "mail.example", []string{"SIZE", "starttls"})
	if err := g.RegisterPeer("mail.example", nil); !errors.Is(err, impl.ErrPeerExists) {
		t.Fatalf("duplicate peer error = %v, want ErrPeerExists", err)
	}
	peer, ok := g.Peer("mail.example")
	if !ok || peer.Host != "mail.example" || peer.Policy != impl.EncryptionOptional {
		t.Fatalf("Peer = %+v/%v, want an optional mail.example peer", peer, ok)
	}
	if len(peer.Extensions) != 2 || peer.Extensions[0] != "SIZE" || peer.Extensions[1] != "STARTTLS" {
		t.Fatalf("extensions = %v, want [SIZE STARTTLS]", peer.Extensions)
	}
	if _, ok := g.Peer("ghost.example"); ok {
		t.Fatal("Peer found an unregistered host")
	}
}

func TestRegisterPeerNormalizesExtensions(t *testing.T) {
	g := newStarttlsGuard(impl.EncryptionOptional)
	mustRegisterStarttlsPeer(t, g, "mail.example", []string{" size ", "STARTTLS", "starttls", ""})
	peer, ok := g.Peer("mail.example")
	if !ok || len(peer.Extensions) != 2 || peer.Extensions[0] != "SIZE" || peer.Extensions[1] != "STARTTLS" {
		t.Fatalf("extensions = %v/%v, want [SIZE STARTTLS]", peer.Extensions, ok)
	}
	peer.Extensions[0] = "MUTATED"
	again, _ := g.Peer("mail.example")
	if again.Extensions[0] != "SIZE" {
		t.Fatalf("stored extension changed to %q after mutating the returned list", again.Extensions[0])
	}
}

func TestOpenValidations(t *testing.T) {
	g := newStarttlsGuard(impl.EncryptionOptional)
	if err := g.Open("", "mail.example"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank connection error = %v, want ErrInvalidRequest", err)
	}
	if err := g.Open("c1", ""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank host error = %v, want ErrInvalidRequest", err)
	}
	if err := g.Open("c1", "ghost.example"); !errors.Is(err, impl.ErrPeerUnknown) {
		t.Fatalf("unknown peer error = %v, want ErrPeerUnknown", err)
	}
	mustRegisterStarttlsPeer(t, g, "mail.example", nil)
	mustOpenStarttlsConnection(t, g, "c1", "mail.example")
	info, ok := g.Connection("c1")
	if !ok || info.ID != "c1" || info.Host != "mail.example" || info.State != impl.ConnectionPlain {
		t.Fatalf("Connection = %+v/%v, want a plain c1 connection", info, ok)
	}
	if err := g.Open("c1", "mail.example"); !errors.Is(err, impl.ErrConnectionExists) {
		t.Fatalf("duplicate connection error = %v, want ErrConnectionExists", err)
	}
	if stats := g.Stats(); stats.Peers != 1 || stats.Open != 1 {
		t.Fatalf("stats = %+v, want one peer and one open connection", stats)
	}
}

func TestDeliverOptionalAllowsPlain(t *testing.T) {
	g := newStarttlsGuard(impl.EncryptionOptional)
	mustRegisterStarttlsPeer(t, g, "mail.example", nil)
	mustOpenStarttlsConnection(t, g, "c1", "mail.example")
	if err := g.Deliver("c1"); err != nil {
		t.Fatalf("plaintext delivery under optional policy failed: %v", err)
	}
	if err := g.Deliver("c1"); err != nil {
		t.Fatalf("second plaintext delivery failed: %v", err)
	}
	if stats := g.Stats(); stats.Delivered != 2 {
		t.Fatalf("delivered = %d, want 2", stats.Delivered)
	}
	if err := g.Close("c1"); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	if stats := g.Stats(); stats.Open != 0 || stats.Delivered != 2 {
		t.Fatalf("stats after close = %+v, want no open connection and two deliveries", stats)
	}
}

func TestDeliverRequiredRefusesPlain(t *testing.T) {
	g := newStarttlsGuard(impl.EncryptionOptional)
	mustRegisterStarttlsPeer(t, g, "mail.example", []string{"STARTTLS"})
	if err := g.SetPolicy("mail.example", impl.EncryptionRequired); err != nil {
		t.Fatalf("SetPolicy failed: %v", err)
	}
	mustOpenStarttlsConnection(t, g, "c1", "mail.example")
	if err := g.Deliver("c1"); !errors.Is(err, impl.ErrPlaintextRefused) {
		t.Fatalf("plaintext delivery error = %v, want ErrPlaintextRefused", err)
	}
	info, ok := g.Connection("c1")
	if !ok || info.State != impl.ConnectionRejected {
		t.Fatalf("connection after refusal = %+v/%v, want rejected", info, ok)
	}
	stats := g.Stats()
	if stats.Rejected != 1 || stats.Delivered != 0 {
		t.Fatalf("stats = %+v, want one rejected connection and no delivery", stats)
	}
	if err := g.Deliver("c1"); !errors.Is(err, impl.ErrConnectionRejected) {
		t.Fatalf("second delivery error = %v, want ErrConnectionRejected", err)
	}
}

func TestStartTLSHandshakeSuccess(t *testing.T) {
	g := newStarttlsGuard(impl.EncryptionOptional)
	mustRegisterStarttlsPeer(t, g, "mail.example", []string{"STARTTLS", "SIZE"})
	if err := g.SetPolicy("mail.example", impl.EncryptionRequired); err != nil {
		t.Fatalf("SetPolicy failed: %v", err)
	}
	mustOpenStarttlsConnection(t, g, "c1", "mail.example")
	if err := g.StartTLS("c1", true); err != nil {
		t.Fatalf("StartTLS failed: %v", err)
	}
	info, ok := g.Connection("c1")
	if !ok || info.State != impl.ConnectionEncrypted {
		t.Fatalf("connection after handshake = %+v/%v, want encrypted", info, ok)
	}
	if err := g.Deliver("c1"); err != nil {
		t.Fatalf("encrypted delivery failed: %v", err)
	}
	if err := g.StartTLS("c1", true); !errors.Is(err, impl.ErrConnectionState) {
		t.Fatalf("repeated StartTLS error = %v, want ErrConnectionState", err)
	}
	stats := g.Stats()
	if stats.Encrypted != 1 || stats.Delivered != 1 {
		t.Fatalf("stats = %+v, want one encrypted connection and one delivery", stats)
	}
}

func TestStartTLSHandshakeFailureRequired(t *testing.T) {
	g := newStarttlsGuard(impl.EncryptionOptional)
	mustRegisterStarttlsPeer(t, g, "mail.example", []string{"STARTTLS"})
	if err := g.SetPolicy("mail.example", impl.EncryptionRequired); err != nil {
		t.Fatalf("SetPolicy failed: %v", err)
	}
	mustOpenStarttlsConnection(t, g, "c1", "mail.example")
	if err := g.StartTLS("c1", false); !errors.Is(err, impl.ErrTlsHandshake) {
		t.Fatalf("handshake failure error = %v, want ErrTlsHandshake", err)
	}
	info, ok := g.Connection("c1")
	if !ok || info.State != impl.ConnectionRejected {
		t.Fatalf("connection after failed handshake = %+v/%v, want rejected", info, ok)
	}
	if err := g.Deliver("c1"); !errors.Is(err, impl.ErrConnectionRejected) {
		t.Fatalf("delivery after failed handshake error = %v, want ErrConnectionRejected", err)
	}
	if err := g.StartTLS("c1", true); !errors.Is(err, impl.ErrConnectionRejected) {
		t.Fatalf("retry after failed handshake error = %v, want ErrConnectionRejected", err)
	}
}

func TestStartTLSHandshakeFailureOptional(t *testing.T) {
	g := newStarttlsGuard(impl.EncryptionOptional)
	mustRegisterStarttlsPeer(t, g, "mail.example", []string{"STARTTLS"})
	mustOpenStarttlsConnection(t, g, "c1", "mail.example")
	if err := g.StartTLS("c1", false); !errors.Is(err, impl.ErrTlsHandshake) {
		t.Fatalf("handshake failure error = %v, want ErrTlsHandshake", err)
	}
	info, ok := g.Connection("c1")
	if !ok || info.State != impl.ConnectionPlain {
		t.Fatalf("connection after optional failure = %+v/%v, want plain", info, ok)
	}
	if err := g.Deliver("c1"); err != nil {
		t.Fatalf("plaintext delivery under optional policy failed: %v", err)
	}
	if stats := g.Stats(); stats.Delivered != 1 || stats.Rejected != 0 {
		t.Fatalf("stats = %+v, want one delivery and no rejection", stats)
	}
}

func TestUnknownConnectionOperations(t *testing.T) {
	g := newStarttlsGuard(impl.EncryptionOptional)
	if err := g.StartTLS("ghost", true); !errors.Is(err, impl.ErrConnectionNotFound) {
		t.Fatalf("unknown StartTLS error = %v, want ErrConnectionNotFound", err)
	}
	if err := g.Deliver("ghost"); !errors.Is(err, impl.ErrConnectionNotFound) {
		t.Fatalf("unknown delivery error = %v, want ErrConnectionNotFound", err)
	}
	if err := g.Close("ghost"); !errors.Is(err, impl.ErrConnectionNotFound) {
		t.Fatalf("unknown close error = %v, want ErrConnectionNotFound", err)
	}
	if _, ok := g.Connection("ghost"); ok {
		t.Fatal("Connection found an unknown connection")
	}
}

func TestSetPolicyValidation(t *testing.T) {
	g := newStarttlsGuard(impl.EncryptionOptional)
	if err := g.SetPolicy("ghost.example", impl.EncryptionRequired); !errors.Is(err, impl.ErrPeerUnknown) {
		t.Fatalf("unknown peer policy error = %v, want ErrPeerUnknown", err)
	}
	mustRegisterStarttlsPeer(t, g, "mail.example", []string{"STARTTLS"})
	if err := g.SetPolicy("mail.example", impl.EncryptionPolicy("bogus")); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("invalid policy error = %v, want ErrInvalidRequest", err)
	}
	if err := g.SetPolicy("mail.example", impl.EncryptionRequired); err != nil {
		t.Fatalf("SetPolicy required failed: %v", err)
	}
	peer, _ := g.Peer("mail.example")
	if peer.Policy != impl.EncryptionRequired {
		t.Fatalf("policy = %q, want required", peer.Policy)
	}
	if err := g.SetPolicy("mail.example", impl.EncryptionOptional); err != nil {
		t.Fatalf("SetPolicy optional failed: %v", err)
	}
	peer, _ = g.Peer("mail.example")
	if peer.Policy != impl.EncryptionOptional {
		t.Fatalf("policy = %q, want optional", peer.Policy)
	}
}

func TestPolicyUpdateAffectsNewConnection(t *testing.T) {
	g := newStarttlsGuard(impl.EncryptionOptional)
	mustRegisterStarttlsPeer(t, g, "mail.example", []string{"STARTTLS"})
	if err := g.SetPolicy("mail.example", impl.EncryptionRequired); err != nil {
		t.Fatalf("SetPolicy failed: %v", err)
	}
	mustOpenStarttlsConnection(t, g, "c1", "mail.example")
	if err := g.Deliver("c1"); !errors.Is(err, impl.ErrPlaintextRefused) {
		t.Fatalf("delivery on the new connection error = %v, want ErrPlaintextRefused", err)
	}
	if info, _ := g.Connection("c1"); info.State != impl.ConnectionRejected {
		t.Fatalf("connection state = %q, want rejected", info.State)
	}
}

func TestCloseConnection(t *testing.T) {
	g := newStarttlsGuard(impl.EncryptionOptional)
	mustRegisterStarttlsPeer(t, g, "mail.example", nil)
	mustOpenStarttlsConnection(t, g, "c1", "mail.example")
	if err := g.Close("c1"); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	if _, ok := g.Connection("c1"); ok {
		t.Fatal("closed connection is still tracked")
	}
	if err := g.Close("c1"); !errors.Is(err, impl.ErrConnectionNotFound) {
		t.Fatalf("second close error = %v, want ErrConnectionNotFound", err)
	}
	if err := g.Deliver("c1"); !errors.Is(err, impl.ErrConnectionNotFound) {
		t.Fatalf("delivery after close error = %v, want ErrConnectionNotFound", err)
	}
	if stats := g.Stats(); stats.Open != 0 {
		t.Fatalf("open connections = %d, want 0", stats.Open)
	}
}

func TestStatsCounts(t *testing.T) {
	g := newStarttlsGuard(impl.EncryptionOptional)
	mustRegisterStarttlsPeer(t, g, "plain.example", nil)
	mustRegisterStarttlsPeer(t, g, "tls.example", []string{"STARTTLS"})
	if err := g.SetPolicy("tls.example", impl.EncryptionRequired); err != nil {
		t.Fatalf("SetPolicy failed: %v", err)
	}
	mustOpenStarttlsConnection(t, g, "c1", "plain.example")
	if err := g.Deliver("c1"); err != nil {
		t.Fatalf("optional delivery failed: %v", err)
	}
	mustOpenStarttlsConnection(t, g, "c2", "tls.example")
	if err := g.StartTLS("c2", true); err != nil {
		t.Fatalf("StartTLS failed: %v", err)
	}
	if err := g.Deliver("c2"); err != nil {
		t.Fatalf("encrypted delivery failed: %v", err)
	}
	mustOpenStarttlsConnection(t, g, "c3", "tls.example")
	if err := g.Deliver("c3"); !errors.Is(err, impl.ErrPlaintextRefused) {
		t.Fatalf("required plaintext delivery error = %v, want ErrPlaintextRefused", err)
	}
	stats := g.Stats()
	if stats.Peers != 2 || stats.Open != 3 || stats.Encrypted != 1 || stats.Rejected != 1 || stats.Delivered != 2 {
		t.Fatalf("stats = %+v, want 2 peers, 3 open, 1 encrypted, 1 rejected, 2 delivered", stats)
	}
	if err := g.Close("c3"); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	if stats := g.Stats(); stats.Open != 2 || stats.Rejected != 0 || stats.Delivered != 2 {
		t.Fatalf("stats after close = %+v, want 2 open, no rejected and 2 delivered", stats)
	}
}

func TestSnapshotRestorePreservesGuard(t *testing.T) {
	g := newStarttlsGuard(impl.EncryptionOptional)
	mustRegisterStarttlsPeer(t, g, "plain.example", []string{"SIZE"})
	mustRegisterStarttlsPeer(t, g, "tls.example", []string{"STARTTLS"})
	if err := g.SetPolicy("tls.example", impl.EncryptionRequired); err != nil {
		t.Fatalf("SetPolicy failed: %v", err)
	}
	mustOpenStarttlsConnection(t, g, "c1", "plain.example")
	mustOpenStarttlsConnection(t, g, "c2", "tls.example")
	if err := g.StartTLS("c2", true); err != nil {
		t.Fatalf("StartTLS failed: %v", err)
	}
	mustOpenStarttlsConnection(t, g, "c3", "tls.example")
	if err := g.Deliver("c3"); !errors.Is(err, impl.ErrPlaintextRefused) {
		t.Fatalf("required plaintext delivery error = %v, want ErrPlaintextRefused", err)
	}
	if err := g.Deliver("c1"); err != nil {
		t.Fatalf("optional delivery failed: %v", err)
	}
	if err := g.Deliver("c2"); err != nil {
		t.Fatalf("encrypted delivery failed: %v", err)
	}
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newStarttlsGuard(impl.EncryptionRequired)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config().DefaultPolicy != impl.EncryptionOptional {
		t.Fatalf("restored default policy = %q, want optional", restored.Config().DefaultPolicy)
	}
	plain, ok := restored.Peer("plain.example")
	if !ok || plain.Policy != impl.EncryptionOptional || len(plain.Extensions) != 1 || plain.Extensions[0] != "SIZE" {
		t.Fatalf("restored plain peer = %+v/%v, want optional with SIZE", plain, ok)
	}
	tlsPeer, ok := restored.Peer("tls.example")
	if !ok || tlsPeer.Policy != impl.EncryptionRequired || len(tlsPeer.Extensions) != 1 || tlsPeer.Extensions[0] != "STARTTLS" {
		t.Fatalf("restored tls peer = %+v/%v, want required with STARTTLS", tlsPeer, ok)
	}
	if restored.Stats() != g.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), g.Stats())
	}
	if info, _ := restored.Connection("c2"); info.State != impl.ConnectionEncrypted {
		t.Fatalf("restored c2 state = %q, want encrypted", info.State)
	}
	if info, _ := restored.Connection("c3"); info.State != impl.ConnectionRejected {
		t.Fatalf("restored c3 state = %q, want rejected", info.State)
	}
	if err := restored.Deliver("c1"); err != nil {
		t.Fatalf("delivery on restored plain connection failed: %v", err)
	}
	if err := restored.Deliver("c2"); err != nil {
		t.Fatalf("delivery on restored encrypted connection failed: %v", err)
	}
	if err := restored.Deliver("c3"); !errors.Is(err, impl.ErrConnectionRejected) {
		t.Fatalf("delivery on restored rejected connection error = %v, want ErrConnectionRejected", err)
	}
	mustOpenStarttlsConnection(t, restored, "c4", "plain.example")
	if err := restored.Deliver("c4"); err != nil {
		t.Fatalf("delivery on new connection after restore failed: %v", err)
	}
	if stats := restored.Stats(); stats.Delivered != 5 {
		t.Fatalf("delivered after restore = %d, want 5", stats.Delivered)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	g := newStarttlsGuard(impl.EncryptionOptional)
	mustRegisterStarttlsPeer(t, g, "mail.example", []string{"STARTTLS"})
	mustOpenStarttlsConnection(t, g, "c1", "mail.example")
	if err := g.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("garbage restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore([]byte(`{"version":2,"config":{"DefaultPolicy":"optional"},"delivered":0,"peers":[],"connections":[]}`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("version restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore([]byte(`{"version":1,"config":{"DefaultPolicy":"optional"},"delivered":0,"peers":[{"host":"mail.example","extensions":[],"policy":"optional"}],"connections":[{"ID":"c1","Host":"ghost.example","State":"plain"}]}`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("unknown connection peer restore error = %v, want ErrBadSnapshot", err)
	}
	info, ok := g.Connection("c1")
	if !ok || info.State != impl.ConnectionPlain {
		t.Fatalf("connection after malformed restore = %+v/%v, want the original plain connection", info, ok)
	}
	if stats := g.Stats(); stats.Peers != 1 || stats.Open != 1 {
		t.Fatalf("stats after malformed restore = %+v, want one peer and one open connection", stats)
	}
}
