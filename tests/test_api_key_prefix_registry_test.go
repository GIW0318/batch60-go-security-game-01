package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	impl "gsb/batch60-go-safety-auth-16"
)

var apiKeyBase = time.Date(2026, 10, 2, 9, 0, 0, 0, time.UTC)

func newApiKeyRegistry(max int) *impl.ApiKeyPrefixRegistry {
	r := impl.NewApiKeyPrefixRegistry(impl.ApiKeyPrefixConfig{MaxKeysPerCredential: max})
	r.SetNow(apiKeyBase)
	return r
}

func mustIssueApiKey(t *testing.T, r *impl.ApiKeyPrefixRegistry, prefix, credential string, ttl time.Duration) impl.ApiKeyRecord {
	t.Helper()
	record, err := r.Issue(prefix, credential, ttl)
	if err != nil {
		t.Fatalf("Issue(%q, %q) failed: %v", prefix, credential, err)
	}
	return record
}

func recordPrefixes(records []impl.ApiKeyRecord) []string {
	prefixes := make([]string, 0, len(records))
	for _, record := range records {
		prefixes = append(prefixes, record.Prefix)
	}
	return prefixes
}

func TestIssueValidatesAndRejectsActiveDuplicate(t *testing.T) {
	r := newApiKeyRegistry(4)
	if _, err := r.Issue("", "cred-1", time.Hour); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank prefix error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.Issue("alpha", "", time.Hour); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank credential error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.Issue("alpha", "cred-1", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero ttl error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.Issue("alpha", "cred-1", -time.Minute); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative ttl error = %v, want ErrInvalidRequest", err)
	}
	first := mustIssueApiKey(t, r, "alpha", "cred-1", time.Hour)
	if first.State != impl.ApiKeyIssued || first.Prefix != "alpha" {
		t.Fatalf("issued record = %+v, want an issued alpha record", first)
	}
	if _, err := r.Issue("alpha", "cred-2", time.Hour); !errors.Is(err, impl.ErrPrefixTaken) {
		t.Fatalf("duplicate prefix error = %v, want ErrPrefixTaken", err)
	}
	stats := r.Stats()
	if stats.Prefixes != 1 || stats.Issued != 1 || stats.Credentials != 1 {
		t.Fatalf("stats = %+v, want one issued prefix for one credential", stats)
	}
}

func TestIssueRecordAndLookup(t *testing.T) {
	r := newApiKeyRegistry(4)
	record := mustIssueApiKey(t, r, "alpha", "cred-1", time.Hour)
	if record.Prefix != "alpha" || record.CredentialID != "cred-1" {
		t.Fatalf("record identity = %+v, want alpha owned by cred-1", record)
	}
	if record.State != impl.ApiKeyIssued {
		t.Fatalf("record state = %q, want issued", record.State)
	}
	if !record.IssuedAt.Equal(apiKeyBase) {
		t.Fatalf("issued at = %v, want %v", record.IssuedAt, apiKeyBase)
	}
	if !record.ExpiresAt.Equal(apiKeyBase.Add(time.Hour)) {
		t.Fatalf("expires at = %v, want %v", record.ExpiresAt, apiKeyBase.Add(time.Hour))
	}
	if !record.ActivatedAt.IsZero() || !record.RevokedAt.IsZero() {
		t.Fatalf("record timestamps = %+v, want zero activation and revocation", record)
	}
	got, ok := r.Lookup("alpha")
	if !ok || got.Prefix != "alpha" || got.State != impl.ApiKeyIssued {
		t.Fatalf("Lookup = %+v/%v, want the issued alpha record", got, ok)
	}
	if _, ok := r.Lookup("beta"); ok {
		t.Fatal("Lookup found an unregistered prefix")
	}
	stats := r.Stats()
	if stats.Prefixes != 1 || stats.Issued != 1 || stats.Active != 0 || stats.Expired != 0 || stats.Revoked != 0 {
		t.Fatalf("stats = %+v, want one issued and no other states", stats)
	}
}

func TestActivateIsIdempotentAndVerifies(t *testing.T) {
	r := newApiKeyRegistry(4)
	mustIssueApiKey(t, r, "alpha", "cred-1", time.Hour)
	if err := r.Activate("alpha", "cred-1"); err != nil {
		t.Fatalf("Activate failed: %v", err)
	}
	record, ok := r.Lookup("alpha")
	if !ok || record.State != impl.ApiKeyActive {
		t.Fatalf("Lookup after activation = %+v/%v, want active", record, ok)
	}
	if !record.ActivatedAt.Equal(apiKeyBase) {
		t.Fatalf("activated at = %v, want %v", record.ActivatedAt, apiKeyBase)
	}
	if err := r.Verify("alpha", "cred-1"); err != nil {
		t.Fatalf("Verify after activation failed: %v", err)
	}
	r.SetNow(apiKeyBase.Add(10 * time.Minute))
	if err := r.Activate("alpha", "cred-1"); err != nil {
		t.Fatalf("repeated Activate failed: %v", err)
	}
	record, _ = r.Lookup("alpha")
	if !record.ActivatedAt.Equal(apiKeyBase) {
		t.Fatalf("activation time moved to %v, want %v", record.ActivatedAt, apiKeyBase)
	}
	stats := r.Stats()
	if stats.Active != 1 || stats.Issued != 0 {
		t.Fatalf("stats = %+v, want one active and no issued key", stats)
	}
}

func TestActivateAndVerifyRejectMismatchAndUnknown(t *testing.T) {
	r := newApiKeyRegistry(4)
	if err := r.Activate("ghost", "cred-1"); !errors.Is(err, impl.ErrKeyUnknown) {
		t.Fatalf("unknown activation error = %v, want ErrKeyUnknown", err)
	}
	if err := r.Verify("ghost", "cred-1"); !errors.Is(err, impl.ErrKeyUnknown) {
		t.Fatalf("unknown verification error = %v, want ErrKeyUnknown", err)
	}
	mustIssueApiKey(t, r, "alpha", "cred-1", time.Hour)
	if err := r.Activate("alpha", "cred-2"); !errors.Is(err, impl.ErrCredentialMismatch) {
		t.Fatalf("mismatched activation error = %v, want ErrCredentialMismatch", err)
	}
	if err := r.Verify("alpha", "cred-2"); !errors.Is(err, impl.ErrCredentialMismatch) {
		t.Fatalf("mismatched verification error = %v, want ErrCredentialMismatch", err)
	}
	if err := r.Verify("alpha", "cred-1"); !errors.Is(err, impl.ErrKeyNotActive) {
		t.Fatalf("inactive verification error = %v, want ErrKeyNotActive", err)
	}
	record, _ := r.Lookup("alpha")
	if record.State != impl.ApiKeyIssued {
		t.Fatalf("record state after rejected activation = %q, want issued", record.State)
	}
}

func TestExpiryBlocksUseAndKeepsPrefix(t *testing.T) {
	r := newApiKeyRegistry(4)
	mustIssueApiKey(t, r, "alpha", "cred-1", time.Hour)
	r.SetNow(apiKeyBase.Add(time.Hour - time.Second))
	if err := r.Activate("alpha", "cred-1"); err != nil {
		t.Fatalf("Activate before expiry failed: %v", err)
	}
	if err := r.Verify("alpha", "cred-1"); err != nil {
		t.Fatalf("Verify before expiry failed: %v", err)
	}
	r.SetNow(apiKeyBase.Add(time.Hour))
	if err := r.Verify("alpha", "cred-1"); !errors.Is(err, impl.ErrKeyExpired) {
		t.Fatalf("expired verification error = %v, want ErrKeyExpired", err)
	}
	if err := r.Activate("alpha", "cred-1"); !errors.Is(err, impl.ErrKeyExpired) {
		t.Fatalf("expired activation error = %v, want ErrKeyExpired", err)
	}
	record, ok := r.Lookup("alpha")
	if !ok || record.State != impl.ApiKeyExpired {
		t.Fatalf("Lookup at expiry = %+v/%v, want expired", record, ok)
	}
	if _, err := r.Issue("alpha", "cred-2", time.Hour); !errors.Is(err, impl.ErrPrefixTaken) {
		t.Fatalf("reissue after expiry error = %v, want ErrPrefixTaken", err)
	}
	stats := r.Stats()
	if stats.Expired != 1 || stats.Active != 0 {
		t.Fatalf("stats = %+v, want one expired and no active key", stats)
	}
}

func TestRevokeIsIdempotentAndRejectsUse(t *testing.T) {
	r := newApiKeyRegistry(4)
	mustIssueApiKey(t, r, "alpha", "cred-1", 10*time.Hour)
	if err := r.Activate("alpha", "cred-1"); err != nil {
		t.Fatalf("Activate failed: %v", err)
	}
	if err := r.Revoke("alpha"); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	record, ok := r.Lookup("alpha")
	if !ok || record.State != impl.ApiKeyRevoked {
		t.Fatalf("Lookup after revocation = %+v/%v, want revoked", record, ok)
	}
	if !record.RevokedAt.Equal(apiKeyBase) {
		t.Fatalf("revoked at = %v, want %v", record.RevokedAt, apiKeyBase)
	}
	r.SetNow(apiKeyBase.Add(5 * time.Minute))
	if err := r.Revoke("alpha"); err != nil {
		t.Fatalf("repeated Revoke failed: %v", err)
	}
	record, _ = r.Lookup("alpha")
	if !record.RevokedAt.Equal(apiKeyBase) {
		t.Fatalf("revocation time moved to %v, want %v", record.RevokedAt, apiKeyBase)
	}
	if err := r.Verify("alpha", "cred-1"); !errors.Is(err, impl.ErrKeyRevoked) {
		t.Fatalf("verification after revocation error = %v, want ErrKeyRevoked", err)
	}
	if err := r.Activate("alpha", "cred-1"); !errors.Is(err, impl.ErrKeyRevoked) {
		t.Fatalf("activation after revocation error = %v, want ErrKeyRevoked", err)
	}
	if err := r.Revoke("ghost"); !errors.Is(err, impl.ErrKeyUnknown) {
		t.Fatalf("unknown revocation error = %v, want ErrKeyUnknown", err)
	}
	if stats := r.Stats(); stats.Revoked != 1 || stats.Active != 0 {
		t.Fatalf("stats = %+v, want one revoked and no active key", stats)
	}
}

func TestCredentialBudgetCapsLiveKeys(t *testing.T) {
	r := newApiKeyRegistry(2)
	mustIssueApiKey(t, r, "alpha", "cred-1", 10*time.Hour)
	mustIssueApiKey(t, r, "beta", "cred-1", 10*time.Hour)
	if _, err := r.Issue("gamma", "cred-1", 10*time.Hour); !errors.Is(err, impl.ErrKeyBudget) {
		t.Fatalf("third key error = %v, want ErrKeyBudget", err)
	}
	if stats := r.Stats(); stats.Prefixes != 2 {
		t.Fatalf("prefixes at budget = %d, want 2", stats.Prefixes)
	}
	mustIssueApiKey(t, r, "delta", "cred-2", 10*time.Hour)
	if err := r.Revoke("alpha"); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	mustIssueApiKey(t, r, "gamma", "cred-1", 10*time.Hour)
	if _, err := r.Issue("epsilon", "cred-1", 10*time.Hour); !errors.Is(err, impl.ErrKeyBudget) {
		t.Fatalf("over-budget error = %v, want ErrKeyBudget", err)
	}
	r.SetNow(apiKeyBase.Add(11 * time.Hour))
	mustIssueApiKey(t, r, "epsilon", "cred-1", 10*time.Hour)
	stats := r.Stats()
	if stats.Prefixes != 4 || stats.Revoked != 1 || stats.Expired != 2 || stats.Issued != 1 {
		t.Fatalf("stats after budget release = %+v, want 4 prefixes with one revoked, two expired and one issued", stats)
	}
}

func TestStatsReportsEffectiveStates(t *testing.T) {
	r := newApiKeyRegistry(4)
	mustIssueApiKey(t, r, "alpha", "cred-1", 10*time.Hour)
	mustIssueApiKey(t, r, "beta", "cred-1", 10*time.Hour)
	if err := r.Activate("beta", "cred-1"); err != nil {
		t.Fatalf("Activate failed: %v", err)
	}
	mustIssueApiKey(t, r, "gamma", "cred-2", 10*time.Hour)
	if err := r.Revoke("gamma"); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	mustIssueApiKey(t, r, "delta", "cred-2", time.Hour)
	r.SetNow(apiKeyBase.Add(2 * time.Hour))
	stats := r.Stats()
	if stats.Prefixes != 4 || stats.Issued != 1 || stats.Active != 1 || stats.Expired != 1 || stats.Revoked != 1 || stats.Credentials != 2 {
		t.Fatalf("stats = %+v, want 4 prefixes, one per issued/active/expired/revoked and two credentials", stats)
	}
}

func TestByCredentialIsSortedAndIsolated(t *testing.T) {
	r := newApiKeyRegistry(4)
	mustIssueApiKey(t, r, "beta", "cred-1", 10*time.Hour)
	mustIssueApiKey(t, r, "alpha", "cred-1", 10*time.Hour)
	mustIssueApiKey(t, r, "gamma", "cred-2", 10*time.Hour)
	first := recordPrefixes(r.ByCredential("cred-1"))
	if len(first) != 2 || first[0] != "alpha" || first[1] != "beta" {
		t.Fatalf("cred-1 prefixes = %v, want [alpha beta]", first)
	}
	second := recordPrefixes(r.ByCredential("cred-2"))
	if len(second) != 1 || second[0] != "gamma" {
		t.Fatalf("cred-2 prefixes = %v, want [gamma]", second)
	}
	if records := r.ByCredential("cred-x"); len(records) != 0 {
		t.Fatalf("unknown credential prefixes = %v, want empty", recordPrefixes(records))
	}
}

func TestSnapshotRestorePreservesRegistry(t *testing.T) {
	r := newApiKeyRegistry(3)
	mustIssueApiKey(t, r, "alpha", "cred-1", 10*time.Hour)
	if err := r.Activate("alpha", "cred-1"); err != nil {
		t.Fatalf("Activate failed: %v", err)
	}
	mustIssueApiKey(t, r, "beta", "cred-1", time.Hour)
	mustIssueApiKey(t, r, "gamma", "cred-2", 10*time.Hour)
	if err := r.Revoke("gamma"); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	r.SetNow(apiKeyBase.Add(2 * time.Hour))
	data, err := r.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewApiKeyPrefixRegistry(impl.ApiKeyPrefixConfig{MaxKeysPerCredential: 99})
	restored.SetNow(apiKeyBase.Add(2 * time.Hour))
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config().MaxKeysPerCredential != 3 {
		t.Fatalf("restored bound = %d, want 3", restored.Config().MaxKeysPerCredential)
	}
	if err := restored.Verify("alpha", "cred-1"); err != nil {
		t.Fatalf("Verify of restored active key failed: %v", err)
	}
	expired, ok := restored.Lookup("beta")
	if !ok || expired.State != impl.ApiKeyExpired {
		t.Fatalf("restored beta = %+v/%v, want expired", expired, ok)
	}
	if err := restored.Verify("beta", "cred-1"); !errors.Is(err, impl.ErrKeyExpired) {
		t.Fatalf("restored beta verification error = %v, want ErrKeyExpired", err)
	}
	revoked, ok := restored.Lookup("gamma")
	if !ok || revoked.State != impl.ApiKeyRevoked || !revoked.RevokedAt.Equal(apiKeyBase) {
		t.Fatalf("restored gamma = %+v/%v, want revoked at %v", revoked, ok, apiKeyBase)
	}
	if err := restored.Verify("gamma", "cred-2"); !errors.Is(err, impl.ErrKeyRevoked) {
		t.Fatalf("restored gamma verification error = %v, want ErrKeyRevoked", err)
	}
	if restored.Stats() != r.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), r.Stats())
	}
	alpha := restored.ByCredential("cred-1")
	if len(alpha) != 2 || alpha[0].Prefix != "alpha" || alpha[1].Prefix != "beta" {
		t.Fatalf("restored cred-1 prefixes = %v, want [alpha beta]", recordPrefixes(alpha))
	}
	mustIssueApiKey(t, restored, "delta", "cred-2", 10*time.Hour)
	if stats := restored.Stats(); stats.Prefixes != 4 {
		t.Fatalf("prefixes after restored issue = %d, want 4", stats.Prefixes)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	r := newApiKeyRegistry(4)
	mustIssueApiKey(t, r, "alpha", "cred-1", time.Hour)
	if err := r.Activate("alpha", "cred-1"); err != nil {
		t.Fatalf("Activate failed: %v", err)
	}
	if err := r.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("garbage restore error = %v, want ErrBadSnapshot", err)
	}
	if err := r.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := r.Restore([]byte(`{"version":2,"config":{},"records":[]}`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("version restore error = %v, want ErrBadSnapshot", err)
	}
	if err := r.Restore([]byte(`{"version":1,"config":{},"records":[{"prefix":"","credentialID":"cred-1"}]}`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("invalid record restore error = %v, want ErrBadSnapshot", err)
	}
	if err := r.Verify("alpha", "cred-1"); err != nil {
		t.Fatalf("state after malformed restore lost the active key: %v", err)
	}
	if stats := r.Stats(); stats.Active != 1 || stats.Prefixes != 1 {
		t.Fatalf("stats after malformed restore = %+v, want the original active key", stats)
	}
}

func TestConcurrentIssueDistinctPrefixes(t *testing.T) {
	r := newApiKeyRegistry(0)
	const workers = 40
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := r.Issue(fmt.Sprintf("key-%02d", i), "cred-shared", 10*time.Hour)
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent issue error = %v, want nil", err)
		}
	}
	stats := r.Stats()
	if stats.Prefixes != workers || stats.Issued != workers || stats.Credentials != 1 {
		t.Fatalf("stats after concurrent issue = %+v, want %d issued prefixes", stats, workers)
	}
	if records := r.ByCredential("cred-shared"); len(records) != workers {
		t.Fatalf("credential prefixes = %d, want %d", len(records), workers)
	}
}

func TestConfigAndClockDriveRecords(t *testing.T) {
	r := impl.NewApiKeyPrefixRegistry(impl.ApiKeyPrefixConfig{MaxKeysPerCredential: 3})
	if r.Config().MaxKeysPerCredential != 3 {
		t.Fatalf("Config = %+v, want bound 3", r.Config())
	}
	r.SetNow(apiKeyBase)
	mustIssueApiKey(t, r, "alpha", "cred-1", 30*time.Minute)
	late := apiKeyBase.Add(10 * time.Minute)
	r.SetNow(late)
	mustIssueApiKey(t, r, "beta", "cred-1", 30*time.Minute)
	alpha, _ := r.Lookup("alpha")
	beta, _ := r.Lookup("beta")
	if !alpha.IssuedAt.Equal(apiKeyBase) || !beta.IssuedAt.Equal(late) {
		t.Fatalf("issue times = %v/%v, want %v/%v", alpha.IssuedAt, beta.IssuedAt, apiKeyBase, late)
	}
	if stats := r.Stats(); stats.Prefixes != 2 || stats.Issued != 2 {
		t.Fatalf("stats = %+v, want two issued prefixes", stats)
	}
}

func TestRevokeExpiredEntryBecomesRevoked(t *testing.T) {
	r := newApiKeyRegistry(4)
	mustIssueApiKey(t, r, "alpha", "cred-1", time.Hour)
	r.SetNow(apiKeyBase.Add(2 * time.Hour))
	record, _ := r.Lookup("alpha")
	if record.State != impl.ApiKeyExpired {
		t.Fatalf("state after expiry = %q, want expired", record.State)
	}
	if err := r.Revoke("alpha"); err != nil {
		t.Fatalf("Revoke of expired key failed: %v", err)
	}
	record, _ = r.Lookup("alpha")
	if record.State != impl.ApiKeyRevoked || !record.RevokedAt.Equal(apiKeyBase.Add(2*time.Hour)) {
		t.Fatalf("revoked expired record = %+v, want revoked at %v", record, apiKeyBase.Add(2*time.Hour))
	}
	if stats := r.Stats(); stats.Expired != 0 || stats.Revoked != 1 {
		t.Fatalf("stats = %+v, want one revoked and no expired key", stats)
	}
	if err := r.Verify("alpha", "cred-1"); !errors.Is(err, impl.ErrKeyRevoked) {
		t.Fatalf("verification error = %v, want ErrKeyRevoked", err)
	}
}

func TestRevokeIssuedKeyWithoutActivation(t *testing.T) {
	r := newApiKeyRegistry(4)
	mustIssueApiKey(t, r, "alpha", "cred-1", time.Hour)
	if err := r.Revoke("alpha"); err != nil {
		t.Fatalf("Revoke of issued key failed: %v", err)
	}
	record, ok := r.Lookup("alpha")
	if !ok || record.State != impl.ApiKeyRevoked || !record.ActivatedAt.IsZero() {
		t.Fatalf("revoked issued record = %+v/%v, want revoked without activation", record, ok)
	}
	if err := r.Verify("alpha", "cred-1"); !errors.Is(err, impl.ErrKeyRevoked) {
		t.Fatalf("verification error = %v, want ErrKeyRevoked", err)
	}
	if err := r.Activate("alpha", "cred-1"); !errors.Is(err, impl.ErrKeyRevoked) {
		t.Fatalf("activation error = %v, want ErrKeyRevoked", err)
	}
	if err := r.Revoke("alpha"); err != nil {
		t.Fatalf("repeated Revoke failed: %v", err)
	}
	if stats := r.Stats(); stats.Revoked != 1 || stats.Issued != 0 {
		t.Fatalf("stats = %+v, want one revoked and no issued key", stats)
	}
}
