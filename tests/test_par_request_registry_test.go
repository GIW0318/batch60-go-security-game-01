package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	impl "gsb/batch60-go-safety-auth-07"
)

var parNow = time.Date(2026, 11, 3, 10, 0, 0, 0, time.UTC)

func newParRegistry(ttl time.Duration, max int) *impl.ParRequestRegistry {
	r := impl.NewParRequestRegistry(impl.ParConfig{RequestTTL: ttl, MaxPendingPerClient: max})
	r.SetNow(parNow)
	return r
}

func mustIssue(t *testing.T, r *impl.ParRequestRegistry, clientID string, scope []string) impl.ParRequest {
	t.Helper()
	req, err := r.Issue(clientID, scope)
	if err != nil {
		t.Fatalf("Issue(%q, %v) failed: %v", clientID, scope, err)
	}
	return req
}

func mustClaim(t *testing.T, r *impl.ParRequestRegistry, requestURI, clientID string) impl.ParRequest {
	t.Helper()
	req, err := r.Claim(requestURI, clientID)
	if err != nil {
		t.Fatalf("Claim(%q, %q) failed: %v", requestURI, clientID, err)
	}
	return req
}

func TestIssueValidatesClientAndScope(t *testing.T) {
	r := newParRegistry(5*time.Minute, 4)
	if _, err := r.Issue("", []string{"read"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank client error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.Issue("client-1", []string{"read", "  "}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank scope item error = %v, want ErrInvalidRequest", err)
	}
	req := mustIssue(t, r, "client-1", []string{"write", "read", "read"})
	if req.RequestURI == "" || req.ClientID != "client-1" {
		t.Fatalf("issued request = %+v, want a non-empty uri for client-1", req)
	}
	if req.State != impl.ParIssued {
		t.Fatalf("state = %q, want issued", req.State)
	}
	if !reflect.DeepEqual(req.Scope, []string{"read", "write"}) {
		t.Fatalf("scope = %v, want sorted deduplicated [read write]", req.Scope)
	}
	if !req.IssuedAt.Equal(parNow) || !req.ExpiresAt.Equal(parNow.Add(5*time.Minute)) {
		t.Fatalf("timestamps = %v/%v, want %v/%v", req.IssuedAt, req.ExpiresAt, parNow, parNow.Add(5*time.Minute))
	}
	got, ok := r.Lookup(req.RequestURI)
	if !ok || !reflect.DeepEqual(got.Scope, []string{"read", "write"}) {
		t.Fatalf("Lookup = %+v/%v, want the issued request", got, ok)
	}
	got.Scope[0] = "tampered"
	again, _ := r.Lookup(req.RequestURI)
	if !reflect.DeepEqual(again.Scope, []string{"read", "write"}) {
		t.Fatalf("registry scope was mutated through Lookup: %v", again.Scope)
	}
}

func TestIssueGeneratesDistinctRequestURIs(t *testing.T) {
	r := newParRegistry(5*time.Minute, 4)
	first := mustIssue(t, r, "client-1", []string{"read"})
	second := mustIssue(t, r, "client-1", []string{"read"})
	if first.RequestURI == "" || second.RequestURI == "" {
		t.Fatal("issued request uri is empty")
	}
	if first.RequestURI == second.RequestURI {
		t.Fatalf("two issuances reused request uri %q", first.RequestURI)
	}
	if _, ok := r.Lookup(second.RequestURI); !ok {
		t.Fatal("Lookup missed the second issued request")
	}
}

func TestIssueBudgetPerClient(t *testing.T) {
	r := newParRegistry(5*time.Minute, 1)
	first := mustIssue(t, r, "client-1", []string{"read"})
	if _, err := r.Issue("client-1", []string{"read"}); !errors.Is(err, impl.ErrParBudget) {
		t.Fatalf("second issue error = %v, want ErrParBudget", err)
	}
	if _, err := r.Issue("client-2", []string{"read"}); err != nil {
		t.Fatalf("other client issue failed: %v", err)
	}
	mustClaim(t, r, first.RequestURI, "client-1")
	if _, err := r.Consume(first.RequestURI, "client-1"); err != nil {
		t.Fatalf("Consume failed: %v", err)
	}
	if _, err := r.Issue("client-1", []string{"read"}); err != nil {
		t.Fatalf("issue after consuming the pending request failed: %v", err)
	}
}

func TestClaimTransitionsToClaimed(t *testing.T) {
	r := newParRegistry(5*time.Minute, 4)
	issued := mustIssue(t, r, "client-1", []string{"read"})
	claimed := mustClaim(t, r, issued.RequestURI, "client-1")
	if claimed.State != impl.ParClaimed {
		t.Fatalf("state = %q, want claimed", claimed.State)
	}
	if !claimed.ClaimedAt.Equal(parNow) {
		t.Fatalf("claimed at = %v, want %v", claimed.ClaimedAt, parNow)
	}
	if !claimed.ExpiresAt.Equal(issued.ExpiresAt) {
		t.Fatalf("claim changed expiry from %v to %v", issued.ExpiresAt, claimed.ExpiresAt)
	}
	got, ok := r.Lookup(issued.RequestURI)
	if !ok || got.State != impl.ParClaimed {
		t.Fatalf("Lookup = %+v/%v, want claimed", got, ok)
	}
	if stats := r.Stats(); stats.Claimed != 1 || stats.Pending != 1 {
		t.Fatalf("stats = %+v, want one claimed pending request", stats)
	}
}

func TestClaimUnknownAndExpired(t *testing.T) {
	r := newParRegistry(5*time.Minute, 4)
	if _, err := r.Claim("urn:missing", "client-1"); !errors.Is(err, impl.ErrRequestUnknown) {
		t.Fatalf("unknown claim error = %v, want ErrRequestUnknown", err)
	}
	issued := mustIssue(t, r, "client-1", []string{"read"})
	r.SetNow(parNow.Add(5 * time.Minute))
	if _, err := r.Claim(issued.RequestURI, "client-1"); !errors.Is(err, impl.ErrRequestExpired) {
		t.Fatalf("claim at expiry error = %v, want ErrRequestExpired", err)
	}
	if _, err := r.Consume(issued.RequestURI, "client-1"); !errors.Is(err, impl.ErrRequestExpired) {
		t.Fatalf("consume at expiry error = %v, want ErrRequestExpired", err)
	}
}

func TestClaimRejectsConsumedAndWithdrawn(t *testing.T) {
	r := newParRegistry(5*time.Minute, 4)
	consumed := mustIssue(t, r, "client-1", []string{"read"})
	mustClaim(t, r, consumed.RequestURI, "client-1")
	if _, err := r.Consume(consumed.RequestURI, "client-1"); err != nil {
		t.Fatalf("Consume failed: %v", err)
	}
	if _, err := r.Claim(consumed.RequestURI, "client-1"); !errors.Is(err, impl.ErrRequestConsumed) {
		t.Fatalf("claim after consume error = %v, want ErrRequestConsumed", err)
	}
	withdrawn := mustIssue(t, r, "client-1", []string{"read"})
	if err := r.Withdraw(withdrawn.RequestURI); err != nil {
		t.Fatalf("Withdraw failed: %v", err)
	}
	if _, err := r.Claim(withdrawn.RequestURI, "client-1"); !errors.Is(err, impl.ErrRequestWithdrawn) {
		t.Fatalf("claim after withdraw error = %v, want ErrRequestWithdrawn", err)
	}
}

func TestConsumeRequiresClaim(t *testing.T) {
	r := newParRegistry(5*time.Minute, 4)
	issued := mustIssue(t, r, "client-1", []string{"read"})
	if _, err := r.Consume(issued.RequestURI, "client-1"); !errors.Is(err, impl.ErrRequestNotClaimed) {
		t.Fatalf("consume without claim error = %v, want ErrRequestNotClaimed", err)
	}
	if got, _ := r.Lookup(issued.RequestURI); got.State != impl.ParIssued {
		t.Fatalf("state = %q, want issued after rejected consume", got.State)
	}
}

func TestConsumeTransitionsToConsumed(t *testing.T) {
	r := newParRegistry(5*time.Minute, 4)
	issued := mustIssue(t, r, "client-1", []string{"read"})
	mustClaim(t, r, issued.RequestURI, "client-1")
	later := parNow.Add(10 * time.Second)
	r.SetNow(later)
	consumed, err := r.Consume(issued.RequestURI, "client-1")
	if err != nil {
		t.Fatalf("Consume failed: %v", err)
	}
	if consumed.State != impl.ParConsumed {
		t.Fatalf("state = %q, want consumed", consumed.State)
	}
	if !consumed.ConsumedAt.Equal(later) {
		t.Fatalf("consumed at = %v, want %v", consumed.ConsumedAt, later)
	}
	if !consumed.ExpiresAt.Equal(issued.ExpiresAt) {
		t.Fatalf("consume refreshed expiry from %v to %v", issued.ExpiresAt, consumed.ExpiresAt)
	}
	if got, _ := r.Lookup(issued.RequestURI); got.State != impl.ParConsumed {
		t.Fatalf("lookup state = %q, want consumed", got.State)
	}
}

func TestConsumeTwiceRejected(t *testing.T) {
	r := newParRegistry(5*time.Minute, 4)
	issued := mustIssue(t, r, "client-1", []string{"read"})
	mustClaim(t, r, issued.RequestURI, "client-1")
	if _, err := r.Consume(issued.RequestURI, "client-1"); err != nil {
		t.Fatalf("first Consume failed: %v", err)
	}
	if _, err := r.Consume(issued.RequestURI, "client-1"); !errors.Is(err, impl.ErrRequestConsumed) {
		t.Fatalf("second consume error = %v, want ErrRequestConsumed", err)
	}
	if stats := r.Stats(); stats.Consumed != 1 {
		t.Fatalf("consumed count = %d, want 1", stats.Consumed)
	}
}

func TestWithdrawTransitionsAndBlocks(t *testing.T) {
	r := newParRegistry(5*time.Minute, 4)
	issued := mustIssue(t, r, "client-1", []string{"read"})
	if err := r.Withdraw(issued.RequestURI); err != nil {
		t.Fatalf("Withdraw failed: %v", err)
	}
	if got, _ := r.Lookup(issued.RequestURI); got.State != impl.ParWithdrawn {
		t.Fatalf("state = %q, want withdrawn", got.State)
	}
	if err := r.Withdraw(issued.RequestURI); !errors.Is(err, impl.ErrRequestWithdrawn) {
		t.Fatalf("second withdraw error = %v, want ErrRequestWithdrawn", err)
	}
	if _, err := r.Claim(issued.RequestURI, "client-1"); !errors.Is(err, impl.ErrRequestWithdrawn) {
		t.Fatalf("claim after withdraw error = %v, want ErrRequestWithdrawn", err)
	}
	if _, err := r.Consume(issued.RequestURI, "client-1"); !errors.Is(err, impl.ErrRequestWithdrawn) {
		t.Fatalf("consume after withdraw error = %v, want ErrRequestWithdrawn", err)
	}
	claimed := mustIssue(t, r, "client-1", []string{"read"})
	mustClaim(t, r, claimed.RequestURI, "client-1")
	if err := r.Withdraw(claimed.RequestURI); err != nil {
		t.Fatalf("withdraw claimed request failed: %v", err)
	}
	if _, err := r.Consume(claimed.RequestURI, "client-1"); !errors.Is(err, impl.ErrRequestWithdrawn) {
		t.Fatalf("consume withdrawn claimed request error = %v, want ErrRequestWithdrawn", err)
	}
	consumed := mustIssue(t, r, "client-1", []string{"read"})
	mustClaim(t, r, consumed.RequestURI, "client-1")
	if _, err := r.Consume(consumed.RequestURI, "client-1"); err != nil {
		t.Fatalf("Consume failed: %v", err)
	}
	if err := r.Withdraw(consumed.RequestURI); !errors.Is(err, impl.ErrRequestConsumed) {
		t.Fatalf("withdraw consumed request error = %v, want ErrRequestConsumed", err)
	}
	if err := r.Withdraw("urn:missing"); !errors.Is(err, impl.ErrRequestUnknown) {
		t.Fatalf("withdraw unknown request error = %v, want ErrRequestUnknown", err)
	}
}

func TestSweepExpiredTombstones(t *testing.T) {
	r := newParRegistry(5*time.Minute, 4)
	issued := mustIssue(t, r, "client-1", []string{"read"})
	claimed := mustIssue(t, r, "client-1", []string{"read"})
	mustClaim(t, r, claimed.RequestURI, "client-1")
	r.SetNow(parNow.Add(5 * time.Minute))
	if swept := r.SweepExpired(); swept != 2 {
		t.Fatalf("first sweep = %d, want 2", swept)
	}
	if swept := r.SweepExpired(); swept != 0 {
		t.Fatalf("second sweep = %d, want 0", swept)
	}
	if got, _ := r.Lookup(issued.RequestURI); got.State != impl.ParExpired {
		t.Fatalf("issued state = %q, want expired", got.State)
	}
	if got, _ := r.Lookup(claimed.RequestURI); got.State != impl.ParExpired {
		t.Fatalf("claimed state = %q, want expired", got.State)
	}
	if stats := r.Stats(); stats.Expired != 2 || stats.Pending != 0 {
		t.Fatalf("stats = %+v, want two expired tombstones", stats)
	}
}

func TestStatsCounts(t *testing.T) {
	r := newParRegistry(5*time.Minute, 8)
	consumed := mustIssue(t, r, "client-1", []string{"read"})
	mustClaim(t, r, consumed.RequestURI, "client-1")
	if _, err := r.Consume(consumed.RequestURI, "client-1"); err != nil {
		t.Fatalf("Consume failed: %v", err)
	}
	claimed := mustIssue(t, r, "client-1", []string{"read"})
	mustClaim(t, r, claimed.RequestURI, "client-1")
	withdrawn := mustIssue(t, r, "client-1", []string{"read"})
	if err := r.Withdraw(withdrawn.RequestURI); err != nil {
		t.Fatalf("Withdraw failed: %v", err)
	}
	mustIssue(t, r, "client-1", []string{"read"})
	stats := r.Stats()
	if stats.Consumed != 1 || stats.Claimed != 1 || stats.Withdrawn != 1 || stats.Issued != 1 || stats.Expired != 0 {
		t.Fatalf("stats = %+v, want one of each live state", stats)
	}
	if stats.Pending != 2 {
		t.Fatalf("pending = %d, want 2", stats.Pending)
	}
}

func TestSnapshotRestorePreservesClaimedState(t *testing.T) {
	r := newParRegistry(5*time.Minute, 4)
	first := mustIssue(t, r, "client-1", []string{"read"})
	second := mustIssue(t, r, "client-1", []string{"write"})
	mustClaim(t, r, first.RequestURI, "client-1")
	data, err := r.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newParRegistry(5*time.Minute, 4)
	restored.SetNow(parNow.Add(time.Minute))
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Stats() != r.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), r.Stats())
	}
	got, ok := restored.Lookup(first.RequestURI)
	if !ok || got.State != impl.ParClaimed {
		t.Fatalf("restored claim = %+v/%v, want claimed", got, ok)
	}
	if _, err := restored.Consume(first.RequestURI, "client-1"); err != nil {
		t.Fatalf("consume after restore failed: %v", err)
	}
	next := mustIssue(t, restored, "client-1", []string{"read"})
	if next.RequestURI == first.RequestURI || next.RequestURI == second.RequestURI {
		t.Fatalf("restored registry reissued request uri %q", next.RequestURI)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	r := newParRegistry(5*time.Minute, 4)
	issued := mustIssue(t, r, "client-1", []string{"read"})
	mustClaim(t, r, issued.RequestURI, "client-1")
	if err := r.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := r.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	got, ok := r.Lookup(issued.RequestURI)
	if !ok || got.State != impl.ParClaimed {
		t.Fatalf("state after bad restore = %+v/%v, want claimed", got, ok)
	}
	if _, err := r.Consume(issued.RequestURI, "client-1"); err != nil {
		t.Fatalf("consume after bad restore failed: %v", err)
	}
}

func TestConcurrentConsumeOneWinner(t *testing.T) {
	r := newParRegistry(5*time.Minute, 4)
	issued := mustIssue(t, r, "client-1", []string{"read"})
	mustClaim(t, r, issued.RequestURI, "client-1")

	const workers = 16
	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	consumedErrors := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := r.Consume(issued.RequestURI, "client-1")
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				successes++
			case errors.Is(err, impl.ErrRequestConsumed):
				consumedErrors++
			default:
				t.Errorf("unexpected consume error: %v", err)
			}
		}()
	}
	wg.Wait()
	if successes != 1 || consumedErrors != workers-1 {
		t.Fatalf("successes = %d, consumed errors = %d, want 1 and %d", successes, consumedErrors, workers-1)
	}
	if stats := r.Stats(); stats.Consumed != 1 {
		t.Fatalf("consumed count = %d, want 1", stats.Consumed)
	}
}
