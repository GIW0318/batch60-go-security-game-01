package task

import (
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	impl "gsb/batch60-go-safety-auth-09"
)

var testNow = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

const (
	testAAGUID   = "00112233445566778899aabbccddeeff"
	secondAAGUID = "ffeeddccbbaa99887766554433221100"
)

var (
	trustedFlags = impl.AuthenticatorFlags{UserPresent: true, UserVerified: true}
	rootA        = impl.TrustRoot{RootID: "root-a", Subject: "CN=Root A", KeyID: "key-root-a"}
)

func newGuard(maxPending, maxChain int, requireUV bool) *impl.WebauthnAttestationGuard {
	g := impl.NewWebauthnAttestationGuard(impl.AttestationPolicy{
		RequireUserVerification: requireUV,
		AllowedFormats:          []string{"packed", "tpm"},
		MaxPendingAttestations:  maxPending,
		MaxChainLength:          maxChain,
	})
	g.SetNow(testNow)
	return g
}

func validChain() []impl.Certificate {
	return []impl.Certificate{
		{
			Subject:     "CN=Authenticator Leaf",
			Issuer:      "CN=Authenticator Intermediate",
			KeyID:       "key-leaf",
			SignerKeyID: "key-intermediate",
			IsCA:        false,
		},
		{
			Subject:     "CN=Authenticator Intermediate",
			Issuer:      "CN=Root A",
			KeyID:       "key-intermediate",
			SignerKeyID: "key-root-a",
			IsCA:        true,
		},
	}
}

func prepareGuard(t *testing.T, g *impl.WebauthnAttestationGuard) {
	t.Helper()
	if err := g.AddTrustRoot(rootA); err != nil {
		t.Fatalf("AddTrustRoot failed: %v", err)
	}
	if err := g.SetAllowedAAGUIDs([]string{testAAGUID}); err != nil {
		t.Fatalf("SetAllowedAAGUIDs failed: %v", err)
	}
}

func mustRegister(t *testing.T, g *impl.WebauthnAttestationGuard, credentialID string, chain []impl.Certificate, flags impl.AuthenticatorFlags) impl.AttestationRecord {
	t.Helper()
	rec, err := g.Register(credentialID, "subject-1", testAAGUID, "packed", chain, flags)
	if err != nil {
		t.Fatalf("Register(%q) failed: %v", credentialID, err)
	}
	return rec
}

func TestRegisterValidatesIdentityAndCreatesPending(t *testing.T) {
	g := newGuard(4, 4, false)
	chain := validChain()
	if _, err := g.Register(" ", "subject-1", testAAGUID, "packed", chain, trustedFlags); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank credential error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.Register("cred-1", "", testAAGUID, "packed", chain, trustedFlags); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank subject error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.Register("cred-1", "subject-1", "not-hex", "packed", chain, trustedFlags); !errors.Is(err, impl.ErrInvalidAAGUID) {
		t.Fatalf("malformed aaguid error = %v, want ErrInvalidAAGUID", err)
	}
	if _, err := g.Register("cred-1", "subject-1", testAAGUID, "none", chain, trustedFlags); !errors.Is(err, impl.ErrUnsupportedFormat) {
		t.Fatalf("unsupported format error = %v, want ErrUnsupportedFormat", err)
	}
	rec := mustRegister(t, g, "cred-1", chain, trustedFlags)
	if rec.Status != "pending" || rec.SubjectID != "subject-1" || rec.AAGUID != testAAGUID || rec.Format != "packed" || rec.RootID != "" {
		t.Fatalf("registered record = %+v, want a pending packed record without a root", rec)
	}
	if !rec.RegisteredAt.Equal(testNow) || !rec.VerifiedAt.IsZero() || !rec.RejectedAt.IsZero() || !rec.RevokedAt.IsZero() {
		t.Fatalf("registered times = %+v, want only the registration time", rec)
	}
	if len(rec.Chain) != 2 {
		t.Fatalf("registered chain length = %d, want 2", len(rec.Chain))
	}
	if _, err := g.Register("cred-1", "subject-2", testAAGUID, "packed", chain, trustedFlags); !errors.Is(err, impl.ErrCredentialExists) {
		t.Fatalf("duplicate registration error = %v, want ErrCredentialExists", err)
	}
	upper, err := g.Register("cred-2", "subject-1", strings.ToUpper(testAAGUID), "packed", chain, trustedFlags)
	if err != nil {
		t.Fatalf("uppercase aaguid registration failed: %v", err)
	}
	if upper.AAGUID != testAAGUID {
		t.Fatalf("uppercase aaguid = %q, want %q", upper.AAGUID, testAAGUID)
	}
}

func TestRegisterEnforcesPendingBudget(t *testing.T) {
	g := newGuard(1, 4, false)
	mustRegister(t, g, "cred-1", validChain(), trustedFlags)
	if _, err := g.Register("cred-2", "subject-1", testAAGUID, "packed", validChain(), trustedFlags); !errors.Is(err, impl.ErrAttestationBudget) {
		t.Fatalf("budget error = %v, want ErrAttestationBudget", err)
	}
	if _, ok := g.Lookup("cred-2"); ok {
		t.Fatal("budget rejection created a record")
	}
	prepareGuard(t, g)
	if _, err := g.Verify("cred-1"); err != nil {
		t.Fatalf("Verify failed: %v", err)
	}
	mustRegister(t, g, "cred-2", validChain(), trustedFlags)
	stats := g.Stats()
	if stats.Pending != 1 || stats.Trusted != 1 {
		t.Fatalf("stats = %+v, want one pending and one trusted record", stats)
	}
}

func TestPolicySettersNormalizeAndValidate(t *testing.T) {
	g := newGuard(2, 2, false)
	if err := g.AddTrustRoot(impl.TrustRoot{RootID: " ", Subject: "CN=Root A", KeyID: "key-root-a"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank root id error = %v, want ErrInvalidRequest", err)
	}
	if err := g.AddTrustRoot(rootA); err != nil {
		t.Fatalf("AddTrustRoot failed: %v", err)
	}
	if err := g.AddTrustRoot(rootA); !errors.Is(err, impl.ErrRootExists) {
		t.Fatalf("duplicate root error = %v, want ErrRootExists", err)
	}
	if err := g.RemoveTrustRoot("root-x"); !errors.Is(err, impl.ErrRootUnknown) {
		t.Fatalf("unknown root removal error = %v, want ErrRootUnknown", err)
	}
	if err := g.RemoveTrustRoot("root-a"); err != nil {
		t.Fatalf("RemoveTrustRoot failed: %v", err)
	}
	if err := g.RemoveTrustRoot("root-a"); !errors.Is(err, impl.ErrRootUnknown) {
		t.Fatalf("repeated removal error = %v, want ErrRootUnknown", err)
	}
	if err := g.SetAllowedAAGUIDs([]string{strings.ToUpper(secondAAGUID), testAAGUID, secondAAGUID}); err != nil {
		t.Fatalf("SetAllowedAAGUIDs failed: %v", err)
	}
	want := []string{testAAGUID, secondAAGUID}
	if !reflect.DeepEqual(g.Config().AllowedAAGUIDs, want) {
		t.Fatalf("allowed aaguids = %v, want %v", g.Config().AllowedAAGUIDs, want)
	}
	if err := g.SetAllowedAAGUIDs([]string{"not-hex"}); !errors.Is(err, impl.ErrInvalidAAGUID) {
		t.Fatalf("invalid aaguid error = %v, want ErrInvalidAAGUID", err)
	}
	if !reflect.DeepEqual(g.Config().AllowedAAGUIDs, want) {
		t.Fatalf("allowed aaguids after invalid input = %v, want %v", g.Config().AllowedAAGUIDs, want)
	}
}

func TestVerifyTrustsValidChain(t *testing.T) {
	g := newGuard(4, 4, false)
	prepareGuard(t, g)
	mustRegister(t, g, "cred-1", validChain(), trustedFlags)
	rec, err := g.Verify("cred-1")
	if err != nil {
		t.Fatalf("Verify failed: %v", err)
	}
	if rec.Status != "trusted" || rec.RootID != "root-a" || !rec.VerifiedAt.Equal(testNow) || !rec.RejectedAt.IsZero() {
		t.Fatalf("verified record = %+v, want trusted by root-a at %v", rec, testNow)
	}
	if _, err := g.Verify("cred-1"); !errors.Is(err, impl.ErrAlreadyVerified) {
		t.Fatalf("repeated verification error = %v, want ErrAlreadyVerified", err)
	}
	stats := g.Stats()
	if stats.Pending != 0 || stats.Trusted != 1 || stats.Verifications != 1 {
		t.Fatalf("stats = %+v, want one trusted record and one verification", stats)
	}
}

func TestVerifyRequiresUserPresence(t *testing.T) {
	g := newGuard(4, 4, false)
	prepareGuard(t, g)
	mustRegister(t, g, "cred-1", validChain(), impl.AuthenticatorFlags{UserPresent: false, UserVerified: true})
	if _, err := g.Verify("cred-1"); !errors.Is(err, impl.ErrUserPresenceRequired) {
		t.Fatalf("missing presence error = %v, want ErrUserPresenceRequired", err)
	}
	rec, ok := g.Lookup("cred-1")
	if !ok || rec.Status != "rejected" || !rec.RejectedAt.Equal(testNow) {
		t.Fatalf("rejected record = %+v/%v, want rejected at %v", rec, ok, testNow)
	}
	if _, err := g.Verify("cred-1"); !errors.Is(err, impl.ErrAttestationRejected) {
		t.Fatalf("second verification after rejection error = %v, want ErrAttestationRejected", err)
	}
	stats := g.Stats()
	if stats.Rejected != 1 || stats.Rejections != 1 || stats.Trusted != 0 {
		t.Fatalf("stats = %+v, want one rejected record", stats)
	}
}

func TestVerifyRequiresUserVerification(t *testing.T) {
	g := newGuard(4, 4, true)
	prepareGuard(t, g)
	mustRegister(t, g, "cred-1", validChain(), impl.AuthenticatorFlags{UserPresent: true, UserVerified: false})
	if _, err := g.Verify("cred-1"); !errors.Is(err, impl.ErrUserVerificationRequired) {
		t.Fatalf("missing verification error = %v, want ErrUserVerificationRequired", err)
	}
	if rec, ok := g.Lookup("cred-1"); !ok || rec.Status != "rejected" {
		t.Fatalf("record = %+v/%v, want rejected", rec, ok)
	}
	optional := newGuard(4, 4, false)
	prepareGuard(t, optional)
	mustRegister(t, optional, "cred-1", validChain(), impl.AuthenticatorFlags{UserPresent: true, UserVerified: false})
	rec, err := optional.Verify("cred-1")
	if err != nil || rec.Status != "trusted" {
		t.Fatalf("verification without optional UV = %+v/%v, want trusted", rec, err)
	}
}

func TestVerifyRejectsUnknownRoot(t *testing.T) {
	g := newGuard(4, 4, false)
	prepareGuard(t, g)
	mustRegister(t, g, "cred-1", validChain(), trustedFlags)
	if err := g.RemoveTrustRoot("root-a"); err != nil {
		t.Fatalf("RemoveTrustRoot failed: %v", err)
	}
	if _, err := g.Verify("cred-1"); !errors.Is(err, impl.ErrUntrustedRoot) {
		t.Fatalf("unknown root error = %v, want ErrUntrustedRoot", err)
	}
	if rec, ok := g.Lookup("cred-1"); !ok || rec.Status != "rejected" {
		t.Fatalf("record = %+v/%v, want rejected", rec, ok)
	}
}

func TestVerifyRejectsBrokenAndEmptyChain(t *testing.T) {
	g := newGuard(4, 4, false)
	prepareGuard(t, g)
	broken := validChain()
	broken[0].Issuer = "CN=Imposter Intermediate"
	mustRegister(t, g, "cred-1", broken, trustedFlags)
	if _, err := g.Verify("cred-1"); !errors.Is(err, impl.ErrChainBroken) {
		t.Fatalf("broken chain error = %v, want ErrChainBroken", err)
	}
	if _, err := g.Verify("cred-1"); !errors.Is(err, impl.ErrAttestationRejected) {
		t.Fatalf("second verification after broken chain error = %v, want ErrAttestationRejected", err)
	}
	mustRegister(t, g, "cred-2", nil, trustedFlags)
	if _, err := g.Verify("cred-2"); !errors.Is(err, impl.ErrEmptyChain) {
		t.Fatalf("empty chain error = %v, want ErrEmptyChain", err)
	}
}

func TestVerifyRejectsOversizedChain(t *testing.T) {
	g := newGuard(4, 2, false)
	prepareGuard(t, g)
	chain := append(validChain(), impl.Certificate{
		Subject:     "CN=Extra Intermediate",
		Issuer:      "CN=Root A",
		KeyID:       "key-extra",
		SignerKeyID: "key-root-a",
		IsCA:        true,
	})
	mustRegister(t, g, "cred-1", chain, trustedFlags)
	if _, err := g.Verify("cred-1"); !errors.Is(err, impl.ErrChainTooLong) {
		t.Fatalf("oversized chain error = %v, want ErrChainTooLong", err)
	}
	if rec, ok := g.Lookup("cred-1"); !ok || rec.Status != "rejected" {
		t.Fatalf("record = %+v/%v, want rejected", rec, ok)
	}
}

func TestRevokeIsTerminal(t *testing.T) {
	g := newGuard(4, 4, false)
	prepareGuard(t, g)
	mustRegister(t, g, "cred-1", validChain(), trustedFlags)
	if err := g.Revoke("cred-1"); !errors.Is(err, impl.ErrNotTrusted) {
		t.Fatalf("pending revoke error = %v, want ErrNotTrusted", err)
	}
	if _, err := g.Verify("cred-1"); err != nil {
		t.Fatalf("Verify failed: %v", err)
	}
	if err := g.Revoke("cred-1"); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	rec, ok := g.Lookup("cred-1")
	if !ok || rec.Status != "revoked" || rec.RootID != "root-a" || !rec.RevokedAt.Equal(testNow) {
		t.Fatalf("revoked record = %+v/%v, want revoked by root-a at %v", rec, ok, testNow)
	}
	if _, err := g.Verify("cred-1"); !errors.Is(err, impl.ErrAttestationRevoked) {
		t.Fatalf("verification after revoke error = %v, want ErrAttestationRevoked", err)
	}
	if err := g.Revoke("cred-1"); !errors.Is(err, impl.ErrAlreadyRevoked) {
		t.Fatalf("repeated revoke error = %v, want ErrAlreadyRevoked", err)
	}
}

func TestLookupAndListReturnCopies(t *testing.T) {
	g := newGuard(8, 4, false)
	prepareGuard(t, g)
	mustRegister(t, g, "cred-b", validChain(), trustedFlags)
	mustRegister(t, g, "cred-a", validChain(), trustedFlags)
	list := g.List("subject-1")
	if len(list) != 2 || list[0].CredentialID != "cred-a" || list[1].CredentialID != "cred-b" {
		t.Fatalf("subject list = %+v, want cred-a then cred-b", list)
	}
	if len(g.List("subject-x")) != 0 {
		t.Fatal("unknown subject returned records")
	}
	rec, ok := g.Lookup("cred-a")
	if !ok || len(rec.Chain) != 2 {
		t.Fatalf("lookup = %+v/%v, want a record with a two element chain", rec, ok)
	}
	rec.SubjectID = "tampered"
	again, ok := g.Lookup("cred-a")
	if !ok || again.SubjectID != "subject-1" {
		t.Fatalf("record after caller mutation = %+v/%v, want the original subject", again, ok)
	}
	if _, ok := g.Lookup("cred-missing"); ok {
		t.Fatal("Lookup reported an unknown credential")
	}
}

func TestStatsCountsStates(t *testing.T) {
	g := newGuard(8, 4, false)
	prepareGuard(t, g)
	mustRegister(t, g, "cred-a", validChain(), trustedFlags)
	if _, err := g.Verify("cred-a"); err != nil {
		t.Fatalf("Verify cred-a failed: %v", err)
	}
	mustRegister(t, g, "cred-b", validChain(), trustedFlags)
	mustRegister(t, g, "cred-c", validChain(), impl.AuthenticatorFlags{UserPresent: false, UserVerified: true})
	if _, err := g.Verify("cred-c"); !errors.Is(err, impl.ErrUserPresenceRequired) {
		t.Fatalf("Verify cred-c error = %v, want ErrUserPresenceRequired", err)
	}
	mustRegister(t, g, "cred-d", validChain(), trustedFlags)
	if _, err := g.Verify("cred-d"); err != nil {
		t.Fatalf("Verify cred-d failed: %v", err)
	}
	if err := g.Revoke("cred-d"); err != nil {
		t.Fatalf("Revoke cred-d failed: %v", err)
	}
	want := impl.AttestationStats{
		Total:          4,
		Pending:        1,
		Trusted:        1,
		Rejected:       1,
		Revoked:        1,
		TrustRoots:     1,
		AllowedAAGUIDs: 1,
		Verifications:  2,
		Rejections:     1,
	}
	if stats := g.Stats(); stats != want {
		t.Fatalf("stats = %+v, want %+v", stats, want)
	}
}

func TestSnapshotRestorePreservesPolicyAndRecords(t *testing.T) {
	g := newGuard(4, 3, true)
	prepareGuard(t, g)
	mustRegister(t, g, "cred-a", validChain(), trustedFlags)
	if _, err := g.Verify("cred-a"); err != nil {
		t.Fatalf("Verify cred-a failed: %v", err)
	}
	mustRegister(t, g, "cred-b", validChain(), trustedFlags)
	mustRegister(t, g, "cred-c", validChain(), impl.AuthenticatorFlags{UserPresent: false, UserVerified: true})
	if _, err := g.Verify("cred-c"); !errors.Is(err, impl.ErrUserPresenceRequired) {
		t.Fatalf("Verify cred-c error = %v, want ErrUserPresenceRequired", err)
	}
	mustRegister(t, g, "cred-d", validChain(), trustedFlags)
	if _, err := g.Verify("cred-d"); err != nil {
		t.Fatalf("Verify cred-d failed: %v", err)
	}
	if err := g.Revoke("cred-d"); err != nil {
		t.Fatalf("Revoke cred-d failed: %v", err)
	}
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newGuard(1, 1, false)
	restored.SetNow(testNow.Add(time.Hour))
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if !reflect.DeepEqual(restored.Config(), g.Config()) {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), g.Config())
	}
	if !reflect.DeepEqual(restored.Stats(), g.Stats()) {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), g.Stats())
	}
	for credentialID, want := range map[string]string{
		"cred-a": "trusted",
		"cred-b": "pending",
		"cred-c": "rejected",
		"cred-d": "revoked",
	} {
		rec, ok := restored.Lookup(credentialID)
		if !ok || rec.Status != want {
			t.Fatalf("restored %s = %+v/%v, want %s", credentialID, rec, ok, want)
		}
	}
	if _, err := restored.Verify("cred-a"); !errors.Is(err, impl.ErrAlreadyVerified) {
		t.Fatalf("verify trusted after restore error = %v, want ErrAlreadyVerified", err)
	}
	if _, err := restored.Verify("cred-c"); !errors.Is(err, impl.ErrAttestationRejected) {
		t.Fatalf("verify rejected after restore error = %v, want ErrAttestationRejected", err)
	}
	if _, err := restored.Verify("cred-d"); !errors.Is(err, impl.ErrAttestationRevoked) {
		t.Fatalf("verify revoked after restore error = %v, want ErrAttestationRevoked", err)
	}
	rec, err := restored.Verify("cred-b")
	if err != nil || rec.Status != "trusted" || !rec.VerifiedAt.Equal(testNow.Add(time.Hour)) {
		t.Fatalf("pending verify after restore = %+v/%v, want trusted at the restore clock", rec, err)
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	g := newGuard(4, 4, false)
	prepareGuard(t, g)
	mustRegister(t, g, "cred-1", validChain(), trustedFlags)
	before, ok := g.Lookup("cred-1")
	if !ok {
		t.Fatal("credential missing before the bad restore")
	}
	if err := g.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	after, ok := g.Lookup("cred-1")
	if !ok || !reflect.DeepEqual(before, after) {
		t.Fatalf("record after bad restore = %+v/%v, want %+v", after, ok, before)
	}
	if stats := g.Stats(); stats.Pending != 1 || stats.TrustRoots != 1 {
		t.Fatalf("stats after bad restore = %+v, want one pending record and one root", stats)
	}
	if _, err := g.Verify("cred-1"); err != nil {
		t.Fatalf("Verify after bad restore failed: %v", err)
	}
}

func TestConcurrentVerifySingleWinner(t *testing.T) {
	g := newGuard(4, 4, false)
	prepareGuard(t, g)
	mustRegister(t, g, "cred-1", validChain(), trustedFlags)
	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := g.Verify("cred-1")
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	successes := 0
	already := 0
	for err := range errs {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, impl.ErrAlreadyVerified):
			already++
		default:
			t.Fatalf("unexpected concurrent result = %v", err)
		}
	}
	if successes != 1 || already != workers-1 {
		t.Fatalf("successes/already = %d/%d, want 1/%d", successes, already, workers-1)
	}
	if rec, ok := g.Lookup("cred-1"); !ok || rec.Status != "trusted" {
		t.Fatalf("record after concurrent verify = %+v/%v, want trusted", rec, ok)
	}
	if stats := g.Stats(); stats.Verifications != 1 {
		t.Fatalf("stats after concurrent verify = %+v, want one verification", stats)
	}
}
