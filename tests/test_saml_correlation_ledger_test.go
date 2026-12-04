package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	impl "gsb/batch60-go-safety-auth-03"
)

var samlNow = time.Date(2026, 9, 22, 14, 0, 0, 0, time.UTC)

func newSamlLedger(max int) *impl.SamlCorrelationLedger {
	l := impl.NewSamlCorrelationLedger(impl.SamlLedgerConfig{MaxRequests: max})
	l.SetNow(samlNow)
	return l
}

func mustBegin(t *testing.T, l *impl.SamlCorrelationLedger, requestID, relayState string) impl.SamlRequest {
	t.Helper()
	req, err := l.BeginRequest(requestID, relayState)
	if err != nil {
		t.Fatalf("BeginRequest(%q, %q) failed: %v", requestID, relayState, err)
	}
	return req
}

func mustMatch(t *testing.T, l *impl.SamlCorrelationLedger, requestID, responseID, assertionID string) impl.SamlCorrelation {
	t.Helper()
	corr, err := l.Match(requestID, responseID, assertionID)
	if err != nil {
		t.Fatalf("Match(%q, %q, %q) failed: %v", requestID, responseID, assertionID, err)
	}
	return corr
}

func TestBeginRequestValidatesAndCreates(t *testing.T) {
	l := newSamlLedger(8)
	if _, err := l.BeginRequest(" ", "relay-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank request error = %v, want ErrInvalidRequest", err)
	}
	req := mustBegin(t, l, "req-1", "relay-1")
	if req.Status != impl.RequestStatusPending || req.Version != 1 || !req.CreatedAt.Equal(samlNow) {
		t.Fatalf("created request = %+v, want pending version 1 at %v", req, samlNow)
	}
	if req.RelayState != "relay-1" {
		t.Fatalf("relay state = %q, want relay-1", req.RelayState)
	}
	if _, err := l.BeginRequest("req-1", "relay-2"); !errors.Is(err, impl.ErrRequestExists) {
		t.Fatalf("duplicate request error = %v, want ErrRequestExists", err)
	}
}

func TestBeginRequestBudget(t *testing.T) {
	l := newSamlLedger(2)
	mustBegin(t, l, "req-1", "relay-1")
	mustBegin(t, l, "req-2", "relay-2")
	if _, err := l.BeginRequest("req-3", "relay-3"); !errors.Is(err, impl.ErrRequestBudget) {
		t.Fatalf("budget error = %v, want ErrRequestBudget", err)
	}
	if stats := l.Stats(); stats.Requests != 2 || stats.Pending != 2 {
		t.Fatalf("stats at budget = %+v, want two pending requests", stats)
	}
}

func TestMatchBindsResponse(t *testing.T) {
	l := newSamlLedger(8)
	mustBegin(t, l, "req-1", "relay-1")
	corr := mustMatch(t, l, "req-1", "resp-1", "assert-1")
	if corr.RequestID != "req-1" || corr.ResponseID != "resp-1" || corr.AssertionID != "assert-1" || corr.Status != impl.RequestStatusMatched {
		t.Fatalf("correlation = %+v, want a matched req-1/resp-1/assert-1 binding", corr)
	}
	req, ok := l.LookupRequest("req-1")
	if !ok || req.Status != impl.RequestStatusMatched || req.ResponseID != "resp-1" || req.AssertionID != "assert-1" || req.Version != 2 {
		t.Fatalf("matched request = %+v/%v, want matched version 2", req, ok)
	}
	found, ok := l.LookupResponse("resp-1")
	if !ok || found.RequestID != "req-1" {
		t.Fatalf("LookupResponse = %+v/%v, want the req-1 correlation", found, ok)
	}
	if l.AssertionConsumed("assert-1") {
		t.Fatal("a bound assertion was reported as consumed")
	}
}

func TestMatchRejectsUnknownRequest(t *testing.T) {
	l := newSamlLedger(8)
	if _, err := l.Match("req-missing", "resp-1", "assert-1"); !errors.Is(err, impl.ErrRequestUnknown) {
		t.Fatalf("unknown request error = %v, want ErrRequestUnknown", err)
	}
	stats := l.Stats()
	if stats.Requests != 0 || stats.Responses != 0 || stats.Assertions != 0 {
		t.Fatalf("stats after unknown match = %+v, want an empty ledger", stats)
	}
}

func TestMatchRejectsSecondResponse(t *testing.T) {
	l := newSamlLedger(8)
	mustBegin(t, l, "req-1", "relay-1")
	mustMatch(t, l, "req-1", "resp-1", "assert-1")
	if _, err := l.Match("req-1", "resp-2", "assert-2"); !errors.Is(err, impl.ErrResponseMismatch) {
		t.Fatalf("second response error = %v, want ErrResponseMismatch", err)
	}
	req, ok := l.LookupRequest("req-1")
	if !ok || req.ResponseID != "resp-1" || req.AssertionID != "assert-1" {
		t.Fatalf("request after mismatch = %+v/%v, want the original binding", req, ok)
	}
	if stats := l.Stats(); stats.Responses != 1 || stats.Assertions != 0 {
		t.Fatalf("stats after mismatch = %+v, want one bound response", stats)
	}
}

func TestMatchRejectsUsedResponse(t *testing.T) {
	l := newSamlLedger(8)
	mustBegin(t, l, "req-1", "relay-1")
	mustBegin(t, l, "req-2", "relay-2")
	mustMatch(t, l, "req-1", "resp-1", "assert-1")
	if _, err := l.Match("req-2", "resp-1", "assert-2"); !errors.Is(err, impl.ErrResponseReplayed) {
		t.Fatalf("reused response error = %v, want ErrResponseReplayed", err)
	}
	req, ok := l.LookupRequest("req-2")
	if !ok || req.Status != impl.RequestStatusPending {
		t.Fatalf("second request after reuse = %+v/%v, want pending", req, ok)
	}
}

func TestMatchRejectsUsedAssertion(t *testing.T) {
	l := newSamlLedger(8)
	mustBegin(t, l, "req-1", "relay-1")
	mustBegin(t, l, "req-2", "relay-2")
	mustMatch(t, l, "req-1", "resp-1", "assert-1")
	if _, err := l.Match("req-2", "resp-2", "assert-1"); !errors.Is(err, impl.ErrAssertionReplayed) {
		t.Fatalf("reused assertion error = %v, want ErrAssertionReplayed", err)
	}
	req, ok := l.LookupRequest("req-2")
	if !ok || req.Status != impl.RequestStatusPending || req.ResponseID != "" {
		t.Fatalf("second request after assertion reuse = %+v/%v, want pending", req, ok)
	}
}

func TestConsumeRequiresMatched(t *testing.T) {
	l := newSamlLedger(8)
	mustBegin(t, l, "req-1", "relay-1")
	if _, err := l.Consume("req-1"); !errors.Is(err, impl.ErrRequestNotMatched) {
		t.Fatalf("unmatched consumption error = %v, want ErrRequestNotMatched", err)
	}
	req, ok := l.LookupRequest("req-1")
	if !ok || req.Status != impl.RequestStatusPending || req.Version != 1 {
		t.Fatalf("request after rejected consumption = %+v/%v, want pending version 1", req, ok)
	}
	if _, err := l.Consume("req-missing"); !errors.Is(err, impl.ErrRequestUnknown) {
		t.Fatalf("unknown consumption error = %v, want ErrRequestUnknown", err)
	}
}

func TestConsumeMarksConsumed(t *testing.T) {
	l := newSamlLedger(8)
	mustBegin(t, l, "req-1", "relay-1")
	mustMatch(t, l, "req-1", "resp-1", "assert-1")
	corr, err := l.Consume("req-1")
	if err != nil {
		t.Fatalf("Consume failed: %v", err)
	}
	if corr.Status != impl.RequestStatusConsumed || !corr.ConsumedAt.Equal(samlNow) {
		t.Fatalf("consumed correlation = %+v, want consumed at %v", corr, samlNow)
	}
	req, ok := l.LookupRequest("req-1")
	if !ok || req.Status != impl.RequestStatusConsumed || req.Version != 3 || !req.ConsumedAt.Equal(samlNow) {
		t.Fatalf("consumed request = %+v/%v, want consumed version 3", req, ok)
	}
	if !l.AssertionConsumed("assert-1") {
		t.Fatal("consumed assertion was not reported as consumed")
	}
}

func TestConsumeIsOneTime(t *testing.T) {
	l := newSamlLedger(8)
	mustBegin(t, l, "req-1", "relay-1")
	mustMatch(t, l, "req-1", "resp-1", "assert-1")
	if _, err := l.Consume("req-1"); err != nil {
		t.Fatalf("first Consume failed: %v", err)
	}
	if _, err := l.Consume("req-1"); !errors.Is(err, impl.ErrRequestConsumed) {
		t.Fatalf("second Consume error = %v, want ErrRequestConsumed", err)
	}
	req, ok := l.LookupRequest("req-1")
	if !ok || req.Status != impl.RequestStatusConsumed || req.Version != 3 {
		t.Fatalf("request after replay = %+v/%v, want consumed version 3", req, ok)
	}
}

func TestConsumedRequestCannotRematch(t *testing.T) {
	l := newSamlLedger(8)
	mustBegin(t, l, "req-1", "relay-1")
	mustMatch(t, l, "req-1", "resp-1", "assert-1")
	if _, err := l.Consume("req-1"); err != nil {
		t.Fatalf("Consume failed: %v", err)
	}
	if _, err := l.Match("req-1", "resp-2", "assert-2"); !errors.Is(err, impl.ErrRequestConsumed) {
		t.Fatalf("rematch error = %v, want ErrRequestConsumed", err)
	}
	if stats := l.Stats(); stats.Responses != 1 {
		t.Fatalf("stats after rematch attempt = %+v, want one bound response", stats)
	}
}

func TestStatsCounts(t *testing.T) {
	l := newSamlLedger(8)
	mustBegin(t, l, "req-pending", "relay-1")
	mustBegin(t, l, "req-matched", "relay-2")
	mustMatch(t, l, "req-matched", "resp-1", "assert-1")
	mustBegin(t, l, "req-consumed", "relay-3")
	mustMatch(t, l, "req-consumed", "resp-2", "assert-2")
	if _, err := l.Consume("req-consumed"); err != nil {
		t.Fatalf("Consume failed: %v", err)
	}
	stats := l.Stats()
	want := impl.SamlLedgerStats{Requests: 3, Pending: 1, Matched: 1, Consumed: 1, Responses: 2, Assertions: 1}
	if stats != want {
		t.Fatalf("stats = %+v, want %+v", stats, want)
	}
}

func TestSnapshotRestorePreservesLedger(t *testing.T) {
	l := newSamlLedger(8)
	mustBegin(t, l, "req-pending", "relay-1")
	mustBegin(t, l, "req-matched", "relay-2")
	mustMatch(t, l, "req-matched", "resp-1", "assert-1")
	mustBegin(t, l, "req-consumed", "relay-3")
	mustMatch(t, l, "req-consumed", "resp-2", "assert-2")
	if _, err := l.Consume("req-consumed"); err != nil {
		t.Fatalf("Consume failed: %v", err)
	}
	data, err := l.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newSamlLedger(1)
	restored.SetNow(samlNow.Add(time.Hour))
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != l.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), l.Config())
	}
	if restored.Stats() != l.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), l.Stats())
	}
	pending, _ := restored.LookupRequest("req-pending")
	matched, _ := restored.LookupRequest("req-matched")
	consumed, _ := restored.LookupRequest("req-consumed")
	if pending.Status != impl.RequestStatusPending || matched.Status != impl.RequestStatusMatched || consumed.Status != impl.RequestStatusConsumed {
		t.Fatalf("restored statuses = %q/%q/%q, want pending/matched/consumed", pending.Status, matched.Status, consumed.Status)
	}
	if !restored.AssertionConsumed("assert-2") {
		t.Fatal("restored ledger forgot the consumed assertion")
	}
	if _, err := restored.Consume("req-consumed"); !errors.Is(err, impl.ErrRequestConsumed) {
		t.Fatalf("consumption after restore error = %v, want ErrRequestConsumed", err)
	}
	if _, err := restored.Match("req-pending", "resp-1", "assert-3"); !errors.Is(err, impl.ErrResponseReplayed) {
		t.Fatalf("restored response reuse error = %v, want ErrResponseReplayed", err)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	l := newSamlLedger(8)
	mustBegin(t, l, "req-1", "relay-1")
	mustMatch(t, l, "req-1", "resp-1", "assert-1")
	before, ok := l.LookupRequest("req-1")
	if !ok {
		t.Fatal("request missing before the bad restore")
	}
	if err := l.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := l.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	after, ok := l.LookupRequest("req-1")
	if !ok || !reflect.DeepEqual(before, after) {
		t.Fatalf("request after bad restore = %+v, want %+v", after, before)
	}
	if !l.AssertionConsumed("assert-1") {
		t.Fatal("unconsumed assertion was reported as consumed after bad restore")
	}
}

func TestConcurrentConsumeOnlyOnce(t *testing.T) {
	l := newSamlLedger(8)
	mustBegin(t, l, "req-1", "relay-1")
	mustMatch(t, l, "req-1", "resp-1", "assert-1")

	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := l.Consume("req-1")
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	successes := 0
	replays := 0
	for err := range errs {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, impl.ErrRequestConsumed):
			replays++
		default:
			t.Fatalf("unexpected consumption error = %v", err)
		}
	}
	if successes != 1 || replays != workers-1 {
		t.Fatalf("successes/replays = %d/%d, want 1/%d", successes, replays, workers-1)
	}
	req, ok := l.LookupRequest("req-1")
	if !ok || req.Status != impl.RequestStatusConsumed || req.Version != 3 {
		t.Fatalf("request after concurrent consumption = %+v/%v, want consumed version 3", req, ok)
	}
	if !l.AssertionConsumed("assert-1") {
		t.Fatal("assertion was not consumed by the winning request")
	}
}
