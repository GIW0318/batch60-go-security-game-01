package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch60-go-safety-auth-14"
)

var acrNow = time.Date(2026, 10, 9, 13, 5, 0, 0, time.UTC)

func newArbiter(max int) *impl.AcrNegotiationArbiter {
	a := impl.NewAcrNegotiationArbiter(impl.AcrConfig{MaxPendingPerSubject: max})
	a.SetNow(acrNow)
	return a
}

func mustMethod(t *testing.T, a *impl.AcrNegotiationArbiter, acr string, strength int) {
	t.Helper()
	if err := a.RegisterMethod(acr, strength); err != nil {
		t.Fatalf("RegisterMethod(%q, %d) failed: %v", acr, strength, err)
	}
}

func mustRequest(t *testing.T, a *impl.AcrNegotiationArbiter, requestID, subjectID string, values ...string) impl.Negotiation {
	t.Helper()
	rec, err := a.Request(requestID, subjectID, values)
	if err != nil {
		t.Fatalf("Request(%q, %q, %v) failed: %v", requestID, subjectID, values, err)
	}
	return rec
}

func mustSelect(t *testing.T, a *impl.AcrNegotiationArbiter, requestID string) impl.Negotiation {
	t.Helper()
	rec, err := a.Select(requestID)
	if err != nil {
		t.Fatalf("Select(%q) failed: %v", requestID, err)
	}
	return rec
}

func TestRegisterMethodValidatesAndRejectsDuplicates(t *testing.T) {
	a := newArbiter(0)
	if err := a.RegisterMethod("", 1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank method error = %v, want ErrInvalidRequest", err)
	}
	if err := a.RegisterMethod("urn:low", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero strength error = %v, want ErrInvalidRequest", err)
	}
	if err := a.RegisterMethod("urn:low", -1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative strength error = %v, want ErrInvalidRequest", err)
	}
	mustMethod(t, a, "urn:low", 1)
	mustMethod(t, a, "urn:high", 3)
	if err := a.RegisterMethod("urn:low", 2); !errors.Is(err, impl.ErrMethodExists) {
		t.Fatalf("duplicate method error = %v, want ErrMethodExists", err)
	}
	if stats := a.Stats(); stats.Methods != 2 {
		t.Fatalf("stats = %+v, want two methods", stats)
	}
}

func TestRequestValidatesAndCreatesPending(t *testing.T) {
	a := newArbiter(0)
	if _, err := a.Request("", "subject-1", []string{"urn:low"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank request id error = %v, want ErrInvalidRequest", err)
	}
	if _, err := a.Request("req-1", " ", []string{"urn:low"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank subject error = %v, want ErrInvalidRequest", err)
	}
	if _, err := a.Request("req-1", "subject-1", nil); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty values error = %v, want ErrInvalidRequest", err)
	}
	if _, err := a.Request("req-1", "subject-1", []string{"urn:low", " "}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank value error = %v, want ErrInvalidRequest", err)
	}
	if _, err := a.Request("req-1", "subject-1", []string{"urn:low", "urn:low"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("duplicate value error = %v, want ErrInvalidRequest", err)
	}
	nine := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i"}
	if _, err := a.Request("req-1", "subject-1", nine); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("too many values error = %v, want ErrInvalidRequest", err)
	}
	values := []string{"urn:low"}
	rec := mustRequest(t, a, "req-1", "subject-1", values...)
	if rec.State != impl.NegotiationStateRequested || rec.SelectedAcr != "" {
		t.Fatalf("request state = %+v, want requested without a selection", rec)
	}
	if len(rec.Requested) != 1 || rec.Requested[0] != "urn:low" {
		t.Fatalf("requested values = %+v, want urn:low", rec.Requested)
	}
	if !rec.CreatedAt.Equal(acrNow) {
		t.Fatalf("created at = %v, want %v", rec.CreatedAt, acrNow)
	}
	values[0] = "urn:changed"
	if rec.Requested[0] != "urn:low" {
		t.Fatalf("stored values follow the caller slice: %+v", rec.Requested)
	}
	if _, err := a.Request("req-1", "subject-2", []string{"urn:high"}); !errors.Is(err, impl.ErrRequestExists) {
		t.Fatalf("duplicate request error = %v, want ErrRequestExists", err)
	}
	if stats := a.Stats(); stats.Requests != 1 || stats.Pending != 1 {
		t.Fatalf("stats = %+v, want one pending request", stats)
	}
}

func TestSelectChoosesSupportedAcr(t *testing.T) {
	a := newArbiter(0)
	mustMethod(t, a, "urn:low", 1)
	mustMethod(t, a, "urn:high", 3)
	mustRequest(t, a, "req-1", "subject-1", "urn:low")
	rec := mustSelect(t, a, "req-1")
	if rec.State != impl.NegotiationStateSelected {
		t.Fatalf("state = %q, want selected", rec.State)
	}
	if rec.SelectedAcr != "urn:low" || rec.SelectedStrength != 1 {
		t.Fatalf("selection = %q/%d, want urn:low/1", rec.SelectedAcr, rec.SelectedStrength)
	}
	if !rec.SelectedAt.Equal(acrNow) {
		t.Fatalf("selected at = %v, want %v", rec.SelectedAt, acrNow)
	}
	if stats := a.Stats(); stats.Selected != 1 || stats.Pending != 1 {
		t.Fatalf("stats = %+v, want one selected pending request", stats)
	}
}

func TestSelectFailsClosedWithoutIntersection(t *testing.T) {
	a := newArbiter(0)
	mustRequest(t, a, "req-1", "subject-1", "urn:missing")
	rec, err := a.Select("req-1")
	if !errors.Is(err, impl.ErrNoAcceptableAcr) {
		t.Fatalf("no intersection error = %v, want ErrNoAcceptableAcr", err)
	}
	if rec.State != impl.NegotiationStateRejected || rec.SelectedAcr != "" {
		t.Fatalf("rejected request = %+v, want rejected without selection", rec)
	}
	if !rec.RejectedAt.Equal(acrNow) {
		t.Fatalf("rejected at = %v, want %v", rec.RejectedAt, acrNow)
	}
	again, err := a.Select("req-1")
	if !errors.Is(err, impl.ErrNoAcceptableAcr) || again.State != impl.NegotiationStateRejected {
		t.Fatalf("repeat select = %+v/%v, want the same rejection", again, err)
	}
	if stats := a.Stats(); stats.Rejected != 1 || stats.NoIntersection != 1 || stats.Pending != 0 {
		t.Fatalf("stats = %+v, want one rejected request", stats)
	}
}

func TestSelectIsIdempotent(t *testing.T) {
	a := newArbiter(0)
	mustMethod(t, a, "urn:low", 2)
	mustRequest(t, a, "req-1", "subject-1", "urn:low")
	first := mustSelect(t, a, "req-1")
	a.SetNow(acrNow.Add(time.Hour))
	second := mustSelect(t, a, "req-1")
	if second.SelectedAcr != first.SelectedAcr || second.SelectedStrength != first.SelectedStrength {
		t.Fatalf("repeat selection = %+v, want %+v", second, first)
	}
	if !second.SelectedAt.Equal(first.SelectedAt) {
		t.Fatalf("repeat selected at = %v, want %v", second.SelectedAt, first.SelectedAt)
	}
	if stats := a.Stats(); stats.Selected != 1 {
		t.Fatalf("stats = %+v, want one selection", stats)
	}
}

func TestSatisfyRequiresSelectionAndMatchingAcr(t *testing.T) {
	a := newArbiter(0)
	mustMethod(t, a, "urn:low", 1)
	mustRequest(t, a, "req-1", "subject-1", "urn:low")
	if _, err := a.Satisfy("req-1", "urn:low"); !errors.Is(err, impl.ErrNotSelected) {
		t.Fatalf("satisfy before select error = %v, want ErrNotSelected", err)
	}
	mustSelect(t, a, "req-1")
	if _, err := a.Satisfy("req-1", "urn:other"); !errors.Is(err, impl.ErrAcrMismatch) {
		t.Fatalf("wrong method error = %v, want ErrAcrMismatch", err)
	}
	rec, err := a.Satisfy("req-1", "urn:low")
	if err != nil || rec.State != impl.NegotiationStateSatisfied {
		t.Fatalf("satisfy = %+v/%v, want satisfied", rec, err)
	}
	if !rec.SatisfiedAt.Equal(acrNow) {
		t.Fatalf("satisfied at = %v, want %v", rec.SatisfiedAt, acrNow)
	}
	again, err := a.Satisfy("req-1", "urn:low")
	if err != nil || again.State != impl.NegotiationStateSatisfied {
		t.Fatalf("repeat satisfy = %+v/%v, want satisfied", again, err)
	}
	if _, err := a.Satisfy("req-1", "urn:other"); !errors.Is(err, impl.ErrAcrMismatch) {
		t.Fatalf("different method after satisfy error = %v, want ErrAcrMismatch", err)
	}
	if stats := a.Stats(); stats.Satisfied != 1 || stats.Pending != 0 {
		t.Fatalf("stats = %+v, want one satisfied request", stats)
	}
}

func TestRequestBudgetPerSubject(t *testing.T) {
	a := newArbiter(1)
	mustMethod(t, a, "urn:low", 1)
	mustRequest(t, a, "req-1", "subject-1", "urn:low")
	if _, err := a.Request("req-2", "subject-1", []string{"urn:low"}); !errors.Is(err, impl.ErrPendingBudget) {
		t.Fatalf("budget error = %v, want ErrPendingBudget", err)
	}
	mustRequest(t, a, "req-3", "subject-2", "urn:low")
	if stats := a.Stats(); stats.Requests != 2 || stats.Pending != 2 {
		t.Fatalf("stats at budget = %+v, want two pending requests", stats)
	}
	mustSelect(t, a, "req-1")
	if _, err := a.Satisfy("req-1", "urn:low"); err != nil {
		t.Fatalf("Satisfy failed: %v", err)
	}
	mustRequest(t, a, "req-4", "subject-1", "urn:low")
	if stats := a.Stats(); stats.Requests != 3 || stats.Pending != 2 {
		t.Fatalf("stats after budget release = %+v, want two pending requests", stats)
	}
}

func TestLookupAndRequestsFor(t *testing.T) {
	a := newArbiter(0)
	mustMethod(t, a, "urn:low", 1)
	mustRequest(t, a, "req-1", "subject-1", "urn:low")
	a.SetNow(acrNow.Add(time.Minute))
	mustRequest(t, a, "req-2", "subject-1", "urn:low")
	a.SetNow(acrNow.Add(2 * time.Minute))
	mustRequest(t, a, "req-3", "subject-2", "urn:low")
	if _, ok := a.Lookup("req-missing"); ok {
		t.Fatal("unknown request returned a record")
	}
	rec, ok := a.Lookup("req-1")
	if !ok || rec.RequestID != "req-1" || rec.SubjectID != "subject-1" {
		t.Fatalf("lookup req-1 = %+v/%v", rec, ok)
	}
	first := a.RequestsFor("subject-1")
	if len(first) != 2 || first[0].RequestID != "req-1" || first[1].RequestID != "req-2" {
		t.Fatalf("requests for subject-1 = %+v, want req-1 then req-2", first)
	}
	second := a.RequestsFor("subject-2")
	if len(second) != 1 || second[0].RequestID != "req-3" {
		t.Fatalf("requests for subject-2 = %+v, want req-3", second)
	}
	if got := a.RequestsFor("subject-missing"); len(got) != 0 {
		t.Fatalf("requests for unknown subject = %+v, want none", got)
	}
	if stats := a.Stats(); stats.Requests != 3 || stats.Pending != 3 {
		t.Fatalf("stats = %+v, want three pending requests", stats)
	}
}

func TestDuplicateRequestIDsAcrossSubjects(t *testing.T) {
	a := newArbiter(0)
	mustRequest(t, a, "req-1", "subject-1", "urn:low")
	if _, err := a.Request("req-1", "subject-2", []string{"urn:low"}); !errors.Is(err, impl.ErrRequestExists) {
		t.Fatalf("duplicate request id error = %v, want ErrRequestExists", err)
	}
	if stats := a.Stats(); stats.Requests != 1 {
		t.Fatalf("stats = %+v, want one request", stats)
	}
}

func TestLateMethodDoesNotChangeRejectedRequest(t *testing.T) {
	a := newArbiter(0)
	mustRequest(t, a, "req-1", "subject-1", "urn:late")
	if _, err := a.Select("req-1"); !errors.Is(err, impl.ErrNoAcceptableAcr) {
		t.Fatalf("initial select error = %v, want ErrNoAcceptableAcr", err)
	}
	mustMethod(t, a, "urn:late", 5)
	if _, err := a.Select("req-1"); !errors.Is(err, impl.ErrNoAcceptableAcr) {
		t.Fatalf("select after registration error = %v, want ErrNoAcceptableAcr", err)
	}
	if _, err := a.Satisfy("req-1", "urn:late"); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("satisfy rejected request error = %v, want ErrInvalidState", err)
	}
	rec, ok := a.Lookup("req-1")
	if !ok || rec.State != impl.NegotiationStateRejected {
		t.Fatalf("rejected request = %+v/%v, want rejected", rec, ok)
	}
	if stats := a.Stats(); stats.Rejected != 1 || stats.Methods != 1 {
		t.Fatalf("stats = %+v, want one rejected request and one method", stats)
	}
}

func TestConcurrentSelectIsDeterministic(t *testing.T) {
	a := newArbiter(0)
	mustMethod(t, a, "urn:low", 2)
	mustRequest(t, a, "req-1", "subject-1", "urn:low")
	const workers = 16
	var wg sync.WaitGroup
	results := make(chan impl.Negotiation, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec, err := a.Select("req-1")
			results <- rec
			errs <- err
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent select error = %v, want nil", err)
		}
	}
	for rec := range results {
		if rec.SelectedAcr != "urn:low" || rec.SelectedStrength != 2 {
			t.Fatalf("concurrent selection = %+v, want urn:low/2", rec)
		}
	}
	if stats := a.Stats(); stats.Selected != 1 {
		t.Fatalf("stats = %+v, want one selection", stats)
	}
}

func TestConcurrentRequestsRespectBudget(t *testing.T) {
	a := newArbiter(3)
	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		requestID := "req-" + string(rune('a'+i))
		go func() {
			defer wg.Done()
			_, err := a.Request(requestID, "subject-1", []string{"urn:low"})
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	accepted, rejected := 0, 0
	for err := range errs {
		switch {
		case err == nil:
			accepted++
		case errors.Is(err, impl.ErrPendingBudget):
			rejected++
		default:
			t.Fatalf("concurrent request error = %v", err)
		}
	}
	if accepted != 3 || rejected != workers-3 {
		t.Fatalf("accepted/rejected = %d/%d, want 3/%d", accepted, rejected, workers-3)
	}
	if stats := a.Stats(); stats.Requests != 3 || stats.Pending != 3 {
		t.Fatalf("stats = %+v, want three pending requests", stats)
	}
}

func TestSnapshotRestorePreservesNegotiations(t *testing.T) {
	a := newArbiter(0)
	mustRequest(t, a, "req-rejected", "subject-c", "urn:missing")
	if _, err := a.Select("req-rejected"); !errors.Is(err, impl.ErrNoAcceptableAcr) {
		t.Fatalf("initial rejection failed: %v", err)
	}
	mustMethod(t, a, "urn:low", 1)
	mustMethod(t, a, "urn:high", 3)
	mustRequest(t, a, "req-done", "subject-a", "urn:low")
	mustSelect(t, a, "req-done")
	if _, err := a.Satisfy("req-done", "urn:low"); err != nil {
		t.Fatalf("Satisfy failed: %v", err)
	}
	mustRequest(t, a, "req-pending", "subject-a", "urn:high")
	before := a.Stats()
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewAcrNegotiationArbiter(impl.AcrConfig{MaxPendingPerSubject: 2})
	restored.SetNow(acrNow.Add(2 * time.Hour))
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != a.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), a.Config())
	}
	if got := restored.Stats(); got != before {
		t.Fatalf("restored stats = %+v, want %+v", got, before)
	}
	if rec, ok := restored.Lookup("req-done"); !ok || rec.State != impl.NegotiationStateSatisfied || rec.SelectedAcr != "urn:low" {
		t.Fatalf("restored satisfied request = %+v/%v", rec, ok)
	}
	if rec, ok := restored.Lookup("req-pending"); !ok || rec.State != impl.NegotiationStateRequested {
		t.Fatalf("restored pending request = %+v/%v", rec, ok)
	}
	if rec, ok := restored.Lookup("req-rejected"); !ok || rec.State != impl.NegotiationStateRejected {
		t.Fatalf("restored rejected request = %+v/%v", rec, ok)
	}
	rec := mustSelect(t, restored, "req-pending")
	if rec.SelectedAcr != "urn:high" || rec.SelectedStrength != 3 {
		t.Fatalf("selection after restore = %+v, want urn:high/3", rec)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	a := newArbiter(0)
	mustMethod(t, a, "urn:low", 1)
	mustRequest(t, a, "req-1", "subject-1", "urn:low")
	if err := a.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := a.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	rec := mustSelect(t, a, "req-1")
	if rec.SelectedAcr != "urn:low" {
		t.Fatalf("selection after bad restore = %+v, want urn:low", rec)
	}
}

func TestConfigAndClock(t *testing.T) {
	a := impl.NewAcrNegotiationArbiter(impl.AcrConfig{MaxPendingPerSubject: 2})
	if a.Config().MaxPendingPerSubject != 2 {
		t.Fatalf("config = %+v, want bound 2", a.Config())
	}
	a.SetNow(acrNow)
	mustMethod(t, a, "urn:low", 1)
	rec := mustRequest(t, a, "req-1", "subject-1", "urn:low")
	if !rec.CreatedAt.Equal(acrNow) {
		t.Fatalf("created at = %v, want %v", rec.CreatedAt, acrNow)
	}
	late := acrNow.Add(45 * time.Minute)
	a.SetNow(late)
	selected := mustSelect(t, a, "req-1")
	if !selected.SelectedAt.Equal(late) {
		t.Fatalf("selected at = %v, want %v", selected.SelectedAt, late)
	}
	if stats := a.Stats(); stats.Selected != 1 || stats.Methods != 1 {
		t.Fatalf("stats = %+v, want one selection and one method", stats)
	}
}
