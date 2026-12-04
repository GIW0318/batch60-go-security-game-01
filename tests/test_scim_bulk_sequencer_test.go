package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	impl "gsb/batch60-go-safety-auth-04"
)

var bulkNow = time.Date(2026, 8, 18, 10, 0, 0, 0, time.UTC)

func newScimSequencer(max int) *impl.ScimBulkSequencer {
	s := impl.NewScimBulkSequencer(impl.ScimBulkConfig{MaxOpsPerPlan: max})
	s.SetNow(bulkNow)
	return s
}

func mustSubmit(t *testing.T, s *impl.ScimBulkSequencer, planID string, ops []impl.BulkOperation) impl.BulkPlan {
	t.Helper()
	plan, err := s.Submit(planID, ops)
	if err != nil {
		t.Fatalf("Submit(%q) failed: %v", planID, err)
	}
	return plan
}

func mustExecute(t *testing.T, s *impl.ScimBulkSequencer, planID string) impl.BulkPlan {
	t.Helper()
	plan, err := s.Execute(planID)
	if err != nil {
		t.Fatalf("Execute(%q) failed: %v", planID, err)
	}
	return plan
}

func TestSubmitValidatesPlanAndBudget(t *testing.T) {
	s := newScimSequencer(2)
	if _, err := s.Submit(" ", []impl.BulkOperation{{BulkID: "bulk-a", Method: "POST", Path: "/a"}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank plan error = %v, want ErrInvalidRequest", err)
	}
	if _, err := s.Submit("plan-1", nil); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty plan error = %v, want ErrInvalidRequest", err)
	}
	tooMany := []impl.BulkOperation{
		{BulkID: "bulk-a", Method: "POST", Path: "/a"},
		{BulkID: "bulk-b", Method: "POST", Path: "/b"},
		{BulkID: "bulk-c", Method: "POST", Path: "/c"},
	}
	if _, err := s.Submit("plan-1", tooMany); !errors.Is(err, impl.ErrPlanTooLarge) {
		t.Fatalf("oversized plan error = %v, want ErrPlanTooLarge", err)
	}
	plan := mustSubmit(t, s, "plan-1", tooMany[:2])
	if plan.Status != impl.PlanStatusPending || plan.Version != 1 || len(plan.Operations) != 2 || !plan.CreatedAt.Equal(bulkNow) {
		t.Fatalf("submitted plan = %+v, want pending version 1 with two operations", plan)
	}
	if stats := s.Stats(); stats.Plans != 1 || stats.Pending != 1 {
		t.Fatalf("stats after submit = %+v, want one pending plan", stats)
	}
}

func TestSubmitRejectsDuplicatePlanID(t *testing.T) {
	s := newScimSequencer(4)
	mustSubmit(t, s, "plan-1", []impl.BulkOperation{{BulkID: "bulk-a", Method: "POST", Path: "/a"}})
	if _, err := s.Submit("plan-1", []impl.BulkOperation{{BulkID: "bulk-b", Method: "POST", Path: "/b"}}); !errors.Is(err, impl.ErrPlanExists) {
		t.Fatalf("duplicate plan error = %v, want ErrPlanExists", err)
	}
	plan, ok := s.Plan("plan-1")
	if !ok || len(plan.Operations) != 1 || plan.Operations[0].BulkID != "bulk-a" {
		t.Fatalf("plan after duplicate submit = %+v/%v, want the original operation", plan, ok)
	}
	if stats := s.Stats(); stats.Plans != 1 {
		t.Fatalf("stats = %+v, want one plan", stats)
	}
}

func TestSubmitValidatesOperationShape(t *testing.T) {
	s := newScimSequencer(4)
	cases := []impl.BulkOperation{
		{BulkID: " ", Method: "POST", Path: "/a"},
		{BulkID: "bulk-a", Method: "GET", Path: "/a"},
		{BulkID: "bulk-a", Method: "POST", Path: " "},
	}
	for i, op := range cases {
		planID := "plan-" + string(rune('a'+i))
		if _, err := s.Submit(planID, []impl.BulkOperation{op}); !errors.Is(err, impl.ErrInvalidRequest) {
			t.Fatalf("operation %+v error = %v, want ErrInvalidRequest", op, err)
		}
		if _, ok := s.Plan(planID); ok {
			t.Fatalf("invalid operation %+v was stored", op)
		}
	}
}

func TestSubmitRejectsBadDependencies(t *testing.T) {
	s := newScimSequencer(4)
	forward := []impl.BulkOperation{
		{BulkID: "bulk-child", Method: "POST", Path: "/child", DependsOn: []string{"bulk-parent"}},
		{BulkID: "bulk-parent", Method: "POST", Path: "/parent"},
	}
	if _, err := s.Submit("plan-forward", forward); !errors.Is(err, impl.ErrDependencyOrder) {
		t.Fatalf("forward dependency error = %v, want ErrDependencyOrder", err)
	}
	missing := []impl.BulkOperation{
		{BulkID: "bulk-a", Method: "POST", Path: "/a", DependsOn: []string{"bulk-ghost"}},
	}
	if _, err := s.Submit("plan-missing", missing); !errors.Is(err, impl.ErrDependencyOrder) {
		t.Fatalf("missing dependency error = %v, want ErrDependencyOrder", err)
	}
	self := []impl.BulkOperation{
		{BulkID: "bulk-a", Method: "POST", Path: "/a", DependsOn: []string{"bulk-a"}},
	}
	if _, err := s.Submit("plan-self", self); !errors.Is(err, impl.ErrDependencyOrder) {
		t.Fatalf("self dependency error = %v, want ErrDependencyOrder", err)
	}
	if stats := s.Stats(); stats.Plans != 0 {
		t.Fatalf("stats after rejected plans = %+v, want no stored plans", stats)
	}
}

func TestExecuteAppliesOperationsInOrder(t *testing.T) {
	s := newScimSequencer(8)
	ops := []impl.BulkOperation{
		{BulkID: "bulk-a", Method: "POST", Path: "/a", Payload: "one"},
		{BulkID: "bulk-b", Method: "PATCH", Path: "/a", DependsOn: []string{"bulk-a"}, Payload: "+two"},
		{BulkID: "bulk-c", Method: "POST", Path: "/b", Payload: "bee"},
		{BulkID: "bulk-d", Method: "DELETE", Path: "/b", DependsOn: []string{"bulk-c"}},
	}
	mustSubmit(t, s, "plan-1", ops)
	plan := mustExecute(t, s, "plan-1")
	if plan.Status != impl.PlanStatusApplied || len(plan.Results) != 4 {
		t.Fatalf("executed plan = %+v, want applied with four results", plan)
	}
	wantRevisions := []int{1, 2, 1, 1}
	wantIDs := []string{"bulk-a", "bulk-b", "bulk-c", "bulk-d"}
	for i, result := range plan.Results {
		if result.Status != impl.ResultStatusApplied || result.BulkID != wantIDs[i] || result.Revision != wantRevisions[i] {
			t.Fatalf("result %d = %+v, want applied %s revision %d", i, result, wantIDs[i], wantRevisions[i])
		}
	}
	resource, ok := s.Resource("/a")
	if !ok || resource.Value != "one+two" || resource.Revision != 2 {
		t.Fatalf("resource /a = %+v/%v, want one+two revision 2", resource, ok)
	}
	if _, ok := s.Resource("/b"); ok {
		t.Fatal("deleted resource /b is still present")
	}
	stats := s.Stats()
	want := impl.ScimBulkStats{Plans: 1, Pending: 0, Applied: 1, Rejected: 0, Resources: 1, AppliedOps: 4}
	if stats != want {
		t.Fatalf("stats = %+v, want %+v", stats, want)
	}
}

func TestExecuteRejectsPlanWhenFirstOperationFails(t *testing.T) {
	s := newScimSequencer(8)
	ops := []impl.BulkOperation{
		{BulkID: "bulk-x", Method: "PUT", Path: "/missing", Payload: "x"},
		{BulkID: "bulk-y", Method: "POST", Path: "/b", Payload: "bee"},
	}
	mustSubmit(t, s, "plan-1", ops)
	plan, err := s.Execute("plan-1")
	if !errors.Is(err, impl.ErrOperationFailed) {
		t.Fatalf("failed execution error = %v, want ErrOperationFailed", err)
	}
	if plan.Status != impl.PlanStatusRejected || len(plan.Results) != 2 {
		t.Fatalf("rejected plan = %+v, want rejected with two results", plan)
	}
	for _, result := range plan.Results {
		if result.Status != impl.ResultStatusRejected {
			t.Fatalf("result = %+v, want rejected", result)
		}
	}
	if _, ok := s.Resource("/b"); ok {
		t.Fatal("operation after the failure was applied")
	}
	stats := s.Stats()
	if stats.Rejected != 1 || stats.Applied != 0 || stats.Resources != 0 || stats.AppliedOps != 0 {
		t.Fatalf("stats after rejection = %+v, want one rejected plan and no resources", stats)
	}
}

func TestExecuteUnknownPlan(t *testing.T) {
	s := newScimSequencer(4)
	if _, err := s.Execute("plan-missing"); !errors.Is(err, impl.ErrPlanUnknown) {
		t.Fatalf("unknown plan error = %v, want ErrPlanUnknown", err)
	}
	if stats := s.Stats(); stats.Plans != 0 {
		t.Fatalf("stats after unknown execution = %+v, want no plans", stats)
	}
}

func TestExecuteTwiceRejected(t *testing.T) {
	s := newScimSequencer(4)
	mustSubmit(t, s, "plan-1", []impl.BulkOperation{{BulkID: "bulk-a", Method: "POST", Path: "/a", Payload: "one"}})
	mustExecute(t, s, "plan-1")
	if _, err := s.Execute("plan-1"); !errors.Is(err, impl.ErrPlanExecuted) {
		t.Fatalf("second execution error = %v, want ErrPlanExecuted", err)
	}
	resource, ok := s.Resource("/a")
	if !ok || resource.Revision != 1 || resource.Value != "one" {
		t.Fatalf("resource after replay = %+v/%v, want revision 1 value one", resource, ok)
	}
	if stats := s.Stats(); stats.AppliedOps != 1 {
		t.Fatalf("stats after replay = %+v, want one applied operation", stats)
	}
}

func TestResourceRevisionsAdvance(t *testing.T) {
	s := newScimSequencer(8)
	ops := []impl.BulkOperation{
		{BulkID: "bulk-a", Method: "POST", Path: "/a", Payload: "x"},
		{BulkID: "bulk-b", Method: "PUT", Path: "/a", DependsOn: []string{"bulk-a"}, Payload: "y"},
		{BulkID: "bulk-c", Method: "PATCH", Path: "/a", DependsOn: []string{"bulk-b"}, Payload: "+z"},
	}
	mustSubmit(t, s, "plan-1", ops)
	plan := mustExecute(t, s, "plan-1")
	if len(plan.Results) != 3 {
		t.Fatalf("results = %+v, want three results", plan.Results)
	}
	for i, want := range []int{1, 2, 3} {
		if plan.Results[i].Revision != want {
			t.Fatalf("result %d revision = %d, want %d", i, plan.Results[i].Revision, want)
		}
	}
	resource, ok := s.Resource("/a")
	if !ok || resource.Value != "y+z" || resource.Revision != 3 {
		t.Fatalf("resource /a = %+v/%v, want y+z revision 3", resource, ok)
	}
	if _, ok := s.Resource("/missing"); ok {
		t.Fatal("Resource reported an unknown path")
	}
}

func TestResourcesAreSortedAndCopied(t *testing.T) {
	s := newScimSequencer(8)
	ops := []impl.BulkOperation{
		{BulkID: "bulk-z", Method: "POST", Path: "/z", Payload: "zed"},
		{BulkID: "bulk-a", Method: "POST", Path: "/a", Payload: "aye"},
	}
	mustSubmit(t, s, "plan-1", ops)
	mustExecute(t, s, "plan-1")
	list := s.Resources()
	if len(list) != 2 || list[0].Path != "/a" || list[1].Path != "/z" {
		t.Fatalf("resources = %+v, want /a then /z", list)
	}
	list[0].Value = "tampered"
	if again := s.Resources(); again[0].Value != "aye" {
		t.Fatalf("mutating the resource list changed stored state: %+v", again)
	}
	resource, ok := s.Resource("/z")
	if !ok {
		t.Fatal("Resource missed /z")
	}
	resource.Value = "tampered"
	if again, ok := s.Resource("/z"); !ok || again.Value != "zed" {
		t.Fatalf("resource after caller mutation = %+v/%v, want zed", again, ok)
	}
	if stats := s.Stats(); stats.Plans != 1 || stats.Applied != 1 || stats.Resources != 2 || stats.AppliedOps != 2 {
		t.Fatalf("stats = %+v, want one applied plan with two resources and two operations", stats)
	}
}

func TestConcurrentExecuteOnlyOnce(t *testing.T) {
	s := newScimSequencer(4)
	mustSubmit(t, s, "plan-1", []impl.BulkOperation{{BulkID: "bulk-a", Method: "POST", Path: "/a", Payload: "one"}})

	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.Execute("plan-1")
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	successes := 0
	executed := 0
	for err := range errs {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, impl.ErrPlanExecuted):
			executed++
		default:
			t.Fatalf("unexpected execution error = %v", err)
		}
	}
	if successes != 1 || executed != workers-1 {
		t.Fatalf("successes/executed = %d/%d, want 1/%d", successes, executed, workers-1)
	}
	resource, ok := s.Resource("/a")
	if !ok || resource.Revision != 1 {
		t.Fatalf("resource after concurrent execution = %+v/%v, want revision 1", resource, ok)
	}
	if stats := s.Stats(); stats.AppliedOps != 1 {
		t.Fatalf("stats after concurrent execution = %+v, want one applied operation", stats)
	}
}

func TestSnapshotRestorePreservesSequencer(t *testing.T) {
	s := newScimSequencer(8)
	mustSubmit(t, s, "plan-applied", []impl.BulkOperation{{BulkID: "bulk-a", Method: "POST", Path: "/a", Payload: "one"}})
	mustExecute(t, s, "plan-applied")
	mustSubmit(t, s, "plan-pending", []impl.BulkOperation{{BulkID: "bulk-b", Method: "PUT", Path: "/a", Payload: "two"}})
	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newScimSequencer(1)
	restored.SetNow(bulkNow.Add(time.Hour))
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != s.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), s.Config())
	}
	if restored.Stats() != s.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), s.Stats())
	}
	resource, ok := restored.Resource("/a")
	if !ok || resource.Value != "one" || resource.Revision != 1 {
		t.Fatalf("restored resource = %+v/%v, want one revision 1", resource, ok)
	}
	applied, _ := restored.Plan("plan-applied")
	pending, _ := restored.Plan("plan-pending")
	if applied.Status != impl.PlanStatusApplied || pending.Status != impl.PlanStatusPending {
		t.Fatalf("restored plan statuses = %q/%q, want applied/pending", applied.Status, pending.Status)
	}
	executed := mustExecute(t, restored, "plan-pending")
	if len(executed.Results) != 1 || executed.Results[0].Revision != 2 {
		t.Fatalf("executed pending plan = %+v, want revision 2", executed)
	}
	after, ok := restored.Resource("/a")
	if !ok || after.Value != "two" || after.Revision != 2 {
		t.Fatalf("resource after restored execution = %+v/%v, want two revision 2", after, ok)
	}
	if _, err := restored.Execute("plan-applied"); !errors.Is(err, impl.ErrPlanExecuted) {
		t.Fatalf("applied plan after restore error = %v, want ErrPlanExecuted", err)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	s := newScimSequencer(4)
	mustSubmit(t, s, "plan-1", []impl.BulkOperation{{BulkID: "bulk-a", Method: "POST", Path: "/a", Payload: "one"}})
	mustExecute(t, s, "plan-1")
	before, ok := s.Resource("/a")
	if !ok {
		t.Fatal("resource missing before the bad restore")
	}
	if err := s.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := s.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	after, ok := s.Resource("/a")
	if !ok || !reflect.DeepEqual(before, after) {
		t.Fatalf("resource after bad restore = %+v, want %+v", after, before)
	}
}

func TestRejectedPlanIsTerminal(t *testing.T) {
	s := newScimSequencer(4)
	mustSubmit(t, s, "plan-1", []impl.BulkOperation{{BulkID: "bulk-a", Method: "DELETE", Path: "/missing"}})
	if _, err := s.Execute("plan-1"); !errors.Is(err, impl.ErrOperationFailed) {
		t.Fatalf("rejected execution error = %v, want ErrOperationFailed", err)
	}
	if _, err := s.Execute("plan-1"); !errors.Is(err, impl.ErrPlanExecuted) {
		t.Fatalf("second rejected execution error = %v, want ErrPlanExecuted", err)
	}
	if stats := s.Stats(); stats.Rejected != 1 || stats.Applied != 0 {
		t.Fatalf("stats = %+v, want one rejected plan", stats)
	}
}

func TestConcurrentSubmitSamePlan(t *testing.T) {
	s := newScimSequencer(4)

	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.Submit("plan-1", []impl.BulkOperation{{BulkID: "bulk-a", Method: "POST", Path: "/a", Payload: "one"}})
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	successes := 0
	duplicates := 0
	for err := range errs {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, impl.ErrPlanExists):
			duplicates++
		default:
			t.Fatalf("unexpected submit error = %v", err)
		}
	}
	if successes != 1 || duplicates != workers-1 {
		t.Fatalf("successes/duplicates = %d/%d, want 1/%d", successes, duplicates, workers-1)
	}
	if stats := s.Stats(); stats.Plans != 1 || stats.Pending != 1 {
		t.Fatalf("stats after concurrent submit = %+v, want one pending plan", stats)
	}
}
