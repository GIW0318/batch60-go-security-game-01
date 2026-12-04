package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	impl "gsb/batch60-go-safety-auth-10"
)

var totpNow = time.Date(2026, 11, 3, 13, 0, 0, 0, time.UTC)

func newWindow(ttl time.Duration, before, after int) *impl.TotpStepWindow {
	w := impl.NewTotpStepWindow(impl.TotpConfig{StepDuration: ttl, WindowBefore: before, WindowAfter: after})
	w.SetNow(totpNow)
	return w
}

func stepOf(at time.Time) int64 {
	return at.UnixNano() / int64(30*time.Second)
}

func mustTrack(t *testing.T, w *impl.TotpStepWindow, credentialID string) {
	t.Helper()
	if err := w.Track(credentialID); err != nil {
		t.Fatalf("Track(%q) failed: %v", credentialID, err)
	}
}

func mustSubmit(t *testing.T, w *impl.TotpStepWindow, credentialID string, step int64) impl.StepRecord {
	t.Helper()
	record, err := w.Submit(credentialID, step)
	if err != nil {
		t.Fatalf("Submit(%q, %d) failed: %v", credentialID, step, err)
	}
	return record
}

func TestCurrentStepFromClockAndConfig(t *testing.T) {
	w := newWindow(30*time.Second, 1, 1)
	cfg := w.Config()
	if cfg.StepDuration != 30*time.Second || cfg.WindowBefore != 1 || cfg.WindowAfter != 1 {
		t.Fatalf("Config = %+v, want 30s with a one step window", cfg)
	}
	want := stepOf(totpNow)
	if got := w.CurrentStep(); got != want {
		t.Fatalf("CurrentStep = %d, want %d", got, want)
	}
	w.SetNow(totpNow.Add(30 * time.Second))
	if got := w.CurrentStep(); got != want+1 {
		t.Fatalf("CurrentStep after one step = %d, want %d", got, want+1)
	}
}

func TestTrackRegistersCredentialAndRejectsBlank(t *testing.T) {
	w := newWindow(30*time.Second, 1, 1)
	if err := w.Track("  "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank credential error = %v, want ErrInvalidRequest", err)
	}
	mustTrack(t, w, "cred-1")
	state, ok := w.Lookup("cred-1")
	if !ok {
		t.Fatal("Lookup missed the tracked credential")
	}
	if state.Watermark >= 0 {
		t.Fatalf("state = %+v, want a negative initial watermark", state)
	}
	if state.Pending != 0 || state.Consumed != 0 {
		t.Fatalf("state = %+v, want no pending or consumed steps", state)
	}
	if err := w.Track("cred-1"); err != nil {
		t.Fatalf("duplicate Track failed: %v", err)
	}
	if stats := w.Stats(); stats.Credentials != 1 {
		t.Fatalf("credentials = %d, want 1", stats.Credentials)
	}
	if _, ok := w.Lookup("cred-missing"); ok {
		t.Fatal("Lookup reported an untracked credential")
	}
}

func TestSubmitValidatesCredential(t *testing.T) {
	w := newWindow(30*time.Second, 1, 1)
	step := w.CurrentStep()
	if _, err := w.Submit("cred-missing", step); !errors.Is(err, impl.ErrCredentialUnknown) {
		t.Fatalf("unknown credential error = %v, want ErrCredentialUnknown", err)
	}
	if _, err := w.Submit("  ", step); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank credential error = %v, want ErrInvalidRequest", err)
	}
}

func TestSubmitAcceptsCurrentStep(t *testing.T) {
	w := newWindow(30*time.Second, 1, 1)
	mustTrack(t, w, "cred-1")
	step := w.CurrentStep()
	record := mustSubmit(t, w, "cred-1", step)
	if record.CredentialID != "cred-1" || record.Step != step {
		t.Fatalf("record = %+v, want cred-1 step %d", record, step)
	}
	if record.State != impl.StepAccepted {
		t.Fatalf("state = %q, want accepted", record.State)
	}
	if !record.AcceptedAt.Equal(totpNow) {
		t.Fatalf("accepted at = %v, want %v", record.AcceptedAt, totpNow)
	}
	state, ok := w.Lookup("cred-1")
	if !ok || state.Watermark != step || state.Pending != 1 || state.Consumed != 0 {
		t.Fatalf("state = %+v/%v, want watermark %d with one pending step", state, ok, step)
	}
	if stats := w.Stats(); stats.Pending != 1 || stats.ConsumedSteps != 0 {
		t.Fatalf("stats = %+v, want one pending step", stats)
	}
}

func TestSubmitAcceptsPreviousStep(t *testing.T) {
	w := newWindow(30*time.Second, 1, 1)
	mustTrack(t, w, "cred-1")
	step := w.CurrentStep() - 1
	record := mustSubmit(t, w, "cred-1", step)
	if record.Step != step || record.State != impl.StepAccepted {
		t.Fatalf("record = %+v, want accepted step %d", record, step)
	}
	if state, _ := w.Lookup("cred-1"); state.Watermark != step {
		t.Fatalf("watermark = %d, want %d", state.Watermark, step)
	}
}

func TestSubmitAcceptsNextStep(t *testing.T) {
	w := newWindow(30*time.Second, 1, 1)
	mustTrack(t, w, "cred-1")
	step := w.CurrentStep() + 1
	record := mustSubmit(t, w, "cred-1", step)
	if record.Step != step || record.State != impl.StepAccepted {
		t.Fatalf("record = %+v, want accepted step %d", record, step)
	}
}

func TestSubmitRejectsBeforeWindow(t *testing.T) {
	w := newWindow(30*time.Second, 1, 1)
	mustTrack(t, w, "cred-1")
	step := w.CurrentStep() - 2
	if _, err := w.Submit("cred-1", step); !errors.Is(err, impl.ErrStepOutsideWindow) {
		t.Fatalf("step before window error = %v, want ErrStepOutsideWindow", err)
	}
	if state, _ := w.Lookup("cred-1"); state.Pending != 0 {
		t.Fatalf("pending = %d, want 0 after rejection", state.Pending)
	}
}

func TestSubmitRejectsFuture(t *testing.T) {
	w := newWindow(30*time.Second, 1, 1)
	mustTrack(t, w, "cred-1")
	step := w.CurrentStep() + 2
	if _, err := w.Submit("cred-1", step); !errors.Is(err, impl.ErrStepFuture) {
		t.Fatalf("future step error = %v, want ErrStepFuture", err)
	}
	if state, _ := w.Lookup("cred-1"); state.Watermark >= 0 {
		t.Fatalf("watermark = %d, want the initial watermark after rejection", state.Watermark)
	}
}

func TestVerifyConsumesAcceptedStep(t *testing.T) {
	w := newWindow(30*time.Second, 1, 1)
	mustTrack(t, w, "cred-1")
	step := w.CurrentStep()
	mustSubmit(t, w, "cred-1", step)
	later := totpNow.Add(5 * time.Second)
	w.SetNow(later)
	record, err := w.Verify("cred-1", step)
	if err != nil {
		t.Fatalf("Verify failed: %v", err)
	}
	if record.State != impl.StepConsumed {
		t.Fatalf("state = %q, want consumed", record.State)
	}
	if !record.ConsumedAt.Equal(later) {
		t.Fatalf("consumed at = %v, want %v", record.ConsumedAt, later)
	}
	state, ok := w.Lookup("cred-1")
	if !ok || state.Pending != 0 || state.Consumed != 1 || state.Watermark != step {
		t.Fatalf("state = %+v/%v, want watermark %d and one consumed step", state, ok, step)
	}
	if stats := w.Stats(); stats.Pending != 0 || stats.ConsumedSteps != 1 {
		t.Fatalf("stats = %+v, want one consumed step", stats)
	}
}

func TestVerifyWithoutAcceptance(t *testing.T) {
	w := newWindow(30*time.Second, 1, 1)
	mustTrack(t, w, "cred-1")
	step := w.CurrentStep()
	if _, err := w.Verify("cred-1", step); !errors.Is(err, impl.ErrStepNotAccepted) {
		t.Fatalf("verify without acceptance error = %v, want ErrStepNotAccepted", err)
	}
	if state, _ := w.Lookup("cred-1"); state.Consumed != 0 || state.Pending != 0 {
		t.Fatalf("state = %+v, want no pending or consumed steps", state)
	}
}

func TestSweepExpiredDropsPending(t *testing.T) {
	w := newWindow(30*time.Second, 1, 1)
	mustTrack(t, w, "cred-1")
	step := w.CurrentStep() - 1
	mustSubmit(t, w, "cred-1", step)
	w.SetNow(totpNow.Add(60 * time.Second))
	if swept := w.SweepExpired(); swept != 1 {
		t.Fatalf("first sweep = %d, want 1", swept)
	}
	if swept := w.SweepExpired(); swept != 0 {
		t.Fatalf("second sweep = %d, want 0", swept)
	}
	if state, _ := w.Lookup("cred-1"); state.Pending != 0 {
		t.Fatalf("pending = %d, want 0 after sweep", state.Pending)
	}
	if _, err := w.Verify("cred-1", step); !errors.Is(err, impl.ErrStepNotAccepted) {
		t.Fatalf("verify swept step error = %v, want ErrStepNotAccepted", err)
	}
}

func TestStatsCounts(t *testing.T) {
	w := newWindow(30*time.Second, 1, 1)
	mustTrack(t, w, "cred-1")
	mustTrack(t, w, "cred-2")
	step := w.CurrentStep()
	mustSubmit(t, w, "cred-1", step)
	if _, err := w.Verify("cred-1", step); err != nil {
		t.Fatalf("Verify failed: %v", err)
	}
	mustSubmit(t, w, "cred-2", step+1)
	stats := w.Stats()
	if stats.Credentials != 2 || stats.Pending != 1 || stats.ConsumedSteps != 1 {
		t.Fatalf("stats = %+v, want two credentials with one pending and one consumed step", stats)
	}
}

func TestSnapshotRestorePreservesWatermarkAndPending(t *testing.T) {
	w := newWindow(30*time.Second, 1, 1)
	mustTrack(t, w, "cred-1")
	step := w.CurrentStep()
	mustSubmit(t, w, "cred-1", step)
	if _, err := w.Verify("cred-1", step); err != nil {
		t.Fatalf("Verify failed: %v", err)
	}
	mustSubmit(t, w, "cred-1", step+1)
	before, ok := w.Lookup("cred-1")
	if !ok {
		t.Fatal("Lookup missed the tracked credential")
	}
	data, err := w.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newWindow(30*time.Second, 1, 1)
	restored.SetNow(totpNow.Add(10 * time.Second))
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	after, ok := restored.Lookup("cred-1")
	if !ok || after != before {
		t.Fatalf("restored state = %+v/%v, want %+v", after, ok, before)
	}
	if restored.Stats() != w.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), w.Stats())
	}
	record, err := restored.Verify("cred-1", step+1)
	if err != nil {
		t.Fatalf("verify pending step after restore failed: %v", err)
	}
	if record.State != impl.StepConsumed {
		t.Fatalf("state = %q, want consumed", record.State)
	}
	if state, _ := restored.Lookup("cred-1"); state.Pending != 0 || state.Consumed != 2 {
		t.Fatalf("state after restore consume = %+v, want two consumed steps", state)
	}
}

func TestRestoreRejectsMalformed(t *testing.T) {
	w := newWindow(30*time.Second, 1, 1)
	mustTrack(t, w, "cred-1")
	step := w.CurrentStep()
	mustSubmit(t, w, "cred-1", step)
	if _, err := w.Verify("cred-1", step); err != nil {
		t.Fatalf("Verify failed: %v", err)
	}
	if err := w.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := w.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	state, ok := w.Lookup("cred-1")
	if !ok || state.Watermark != step || state.Consumed != 1 {
		t.Fatalf("state after bad restore = %+v/%v, want watermark %d and one consumed step", state, ok, step)
	}
	if _, err := w.Submit("cred-1", step+1); err != nil {
		t.Fatalf("submit after bad restore failed: %v", err)
	}
}

func TestConcurrentSubmitAcrossCredentials(t *testing.T) {
	w := newWindow(30*time.Second, 1, 1)
	const workers = 8
	step := w.CurrentStep()
	for i := 0; i < workers; i++ {
		mustTrack(t, w, fmt.Sprintf("cred-%d", i))
	}
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			if _, err := w.Submit(fmt.Sprintf("cred-%d", id), step); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent submit error: %v", err)
	}
	if stats := w.Stats(); stats.Credentials != workers || stats.Pending != workers {
		t.Fatalf("stats = %+v, want %d credentials with one pending step each", stats, workers)
	}
	for i := 0; i < workers; i++ {
		if state, _ := w.Lookup(fmt.Sprintf("cred-%d", i)); state.Watermark != step {
			t.Fatalf("cred-%d watermark = %d, want %d", i, state.Watermark, step)
		}
	}
}
