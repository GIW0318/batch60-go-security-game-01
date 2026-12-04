package task

import (
	"bytes"
	"errors"
	"sync"
	"testing"

	impl "gsb/batch60-go-safety-other-01"
)

func newRedactor(cfg impl.Config) *impl.LogRedactionArbiter {
	return impl.NewLogRedactionArbiter(cfg)
}

func mustRule(t *testing.T, a *impl.LogRedactionArbiter, name, path string) {
	t.Helper()
	if err := a.AddRule(impl.Rule{Name: name, Path: path}); err != nil {
		t.Fatalf("AddRule(%q, %q) failed: %v", name, path, err)
	}
}

func mustPattern(t *testing.T, a *impl.LogRedactionArbiter, prefix string, minLen int) {
	t.Helper()
	if err := a.RegisterTokenPattern(impl.TokenPattern{Prefix: prefix, MinLen: minLen}); err != nil {
		t.Fatalf("RegisterTokenPattern(%q) failed: %v", prefix, err)
	}
}

func mustSubmit(t *testing.T, a *impl.LogRedactionArbiter, kind string, fields map[string]any) impl.Event {
	t.Helper()
	event, err := a.Submit(kind, fields)
	if err != nil {
		t.Fatalf("Submit(%q) failed: %v", kind, err)
	}
	return event
}

func TestAddRuleValidatesPathAndName(t *testing.T) {
	a := newRedactor(impl.Config{MaxEvents: 8, MaxDepth: 4})
	if err := a.AddRule(impl.Rule{Name: " ", Path: "user.token"}); !errors.Is(err, impl.ErrInvalidRule) {
		t.Fatalf("blank rule name error = %v, want ErrInvalidRule", err)
	}
	if err := a.AddRule(impl.Rule{Name: "token", Path: " "}); !errors.Is(err, impl.ErrInvalidRule) {
		t.Fatalf("blank rule path error = %v, want ErrInvalidRule", err)
	}
	if err := a.AddRule(impl.Rule{Name: "token", Path: "user..token"}); !errors.Is(err, impl.ErrInvalidRule) {
		t.Fatalf("empty segment error = %v, want ErrInvalidRule", err)
	}
	if err := a.AddRule(impl.Rule{Name: "token", Path: "user.**.token"}); !errors.Is(err, impl.ErrInvalidRule) {
		t.Fatalf("inner double star error = %v, want ErrInvalidRule", err)
	}
	mustRule(t, a, "token", "user.token")
	if err := a.AddRule(impl.Rule{Name: "token", Path: "user.other"}); !errors.Is(err, impl.ErrRuleExists) {
		t.Fatalf("duplicate rule error = %v, want ErrRuleExists", err)
	}
	if stats := a.Stats(); stats.Rules != 1 {
		t.Fatalf("rule count = %d, want 1", stats.Rules)
	}
	if a.Config().Mask != impl.DefaultMask {
		t.Fatalf("Config mask = %q, want %q", a.Config().Mask, impl.DefaultMask)
	}
}

func TestAddRuleSetIsAtomic(t *testing.T) {
	a := newRedactor(impl.Config{MaxEvents: 8, MaxDepth: 4})
	err := a.AddRuleSet([]impl.Rule{
		{Name: "password", Path: "user.password"},
		{Name: "bad", Path: "user..credential"},
	})
	if !errors.Is(err, impl.ErrInvalidRule) {
		t.Fatalf("mixed rule set error = %v, want ErrInvalidRule", err)
	}
	if err := a.AddRule(impl.Rule{Name: "password", Path: "user.password"}); err != nil {
		t.Fatalf("rule from rejected set was inserted: %v", err)
	}
	if err := a.AddRuleSet([]impl.Rule{
		{Name: "password", Path: "user.password"},
		{Name: "password", Path: "user.secret"},
	}); !errors.Is(err, impl.ErrRuleExists) {
		t.Fatalf("duplicate rule set error = %v, want ErrRuleExists", err)
	}
	if stats := a.Stats(); stats.Rules != 1 {
		t.Fatalf("rule count = %d, want 1", stats.Rules)
	}
}

func TestRemoveRuleRejectsUnknown(t *testing.T) {
	a := newRedactor(impl.Config{MaxEvents: 8, MaxDepth: 4})
	if err := a.RemoveRule("ghost"); !errors.Is(err, impl.ErrRuleNotFound) {
		t.Fatalf("unknown remove error = %v, want ErrRuleNotFound", err)
	}
	mustRule(t, a, "token", "user.token")
	if err := a.RemoveRule("token"); err != nil {
		t.Fatalf("RemoveRule failed: %v", err)
	}
	if err := a.RemoveRule("token"); !errors.Is(err, impl.ErrRuleNotFound) {
		t.Fatalf("second remove error = %v, want ErrRuleNotFound", err)
	}
	if stats := a.Stats(); stats.Rules != 0 {
		t.Fatalf("rule count = %d, want 0", stats.Rules)
	}
}

func TestRegisterTokenPatternValidatesPrefix(t *testing.T) {
	a := newRedactor(impl.Config{MaxEvents: 8, MaxDepth: 4})
	if err := a.RegisterTokenPattern(impl.TokenPattern{Prefix: " ", MinLen: 8}); !errors.Is(err, impl.ErrInvalidPattern) {
		t.Fatalf("blank prefix error = %v, want ErrInvalidPattern", err)
	}
	if err := a.RegisterTokenPattern(impl.TokenPattern{Prefix: "tok_", MinLen: 3}); !errors.Is(err, impl.ErrInvalidPattern) {
		t.Fatalf("short minimum error = %v, want ErrInvalidPattern", err)
	}
	mustPattern(t, a, "tok_", 8)
	if err := a.RegisterTokenPattern(impl.TokenPattern{Prefix: "tok_", MinLen: 12}); !errors.Is(err, impl.ErrPatternExists) {
		t.Fatalf("duplicate prefix error = %v, want ErrPatternExists", err)
	}
	if stats := a.Stats(); stats.Patterns != 1 {
		t.Fatalf("pattern count = %d, want 1", stats.Patterns)
	}
}

func TestSubmitValidatesEventAndValues(t *testing.T) {
	a := newRedactor(impl.Config{MaxEvents: 8, MaxDepth: 2})
	if _, err := a.Submit(" ", map[string]any{"msg": "ok"}); !errors.Is(err, impl.ErrInvalidEvent) {
		t.Fatalf("blank kind error = %v, want ErrInvalidEvent", err)
	}
	if _, err := a.Submit("auth", nil); !errors.Is(err, impl.ErrInvalidEvent) {
		t.Fatalf("nil fields error = %v, want ErrInvalidEvent", err)
	}
	if _, err := a.Submit("auth", map[string]any{"bad": struct{}{}}); !errors.Is(err, impl.ErrUnsupportedValue) {
		t.Fatalf("unsupported value error = %v, want ErrUnsupportedValue", err)
	}
	deep := map[string]any{"a": map[string]any{"b": map[string]any{"c": "too-deep"}}}
	if _, err := a.Submit("auth", deep); !errors.Is(err, impl.ErrDepthExceeded) {
		t.Fatalf("deep event error = %v, want ErrDepthExceeded", err)
	}
	if stats := a.Stats(); stats.Events != 0 || stats.Rejected != 4 {
		t.Fatalf("stats = %+v, want zero events and four rejections", stats)
	}
}

func TestSubmitMasksRuleMatchedField(t *testing.T) {
	a := newRedactor(impl.Config{MaxEvents: 8, MaxDepth: 4})
	mustRule(t, a, "password", "user.password")
	event := mustSubmit(t, a, "login", map[string]any{
		"user":    map[string]any{"password": "s3cret", "name": "ada"},
		"message": "ok",
	})
	if event.ID != 1 || event.Kind != "login" || event.State != impl.StateRedacted {
		t.Fatalf("event identity = %+v, want id 1, kind login and redacted state", event)
	}
	user, ok := event.Fields["user"].(map[string]any)
	if !ok {
		t.Fatalf("user field = %T, want a nested map", event.Fields["user"])
	}
	if user["password"] != impl.DefaultMask {
		t.Fatalf("password = %v, want %q", user["password"], impl.DefaultMask)
	}
	if user["name"] != "ada" {
		t.Fatalf("name = %v, want ada", user["name"])
	}
	if event.Fields["message"] != "ok" {
		t.Fatalf("message = %v, want ok", event.Fields["message"])
	}
	if stats := a.Stats(); stats.Fields != 1 || stats.Events != 1 {
		t.Fatalf("stats = %+v, want one field redaction and one event", stats)
	}
}

func TestSubmitHandlesWildcardPaths(t *testing.T) {
	a := newRedactor(impl.Config{MaxEvents: 8, MaxDepth: 5})
	mustRule(t, a, "credential", "user.*.credential")
	mustRule(t, a, "meta", "meta.**")
	event := mustSubmit(t, a, "request", map[string]any{
		"user": map[string]any{
			"profile": map[string]any{"credential": "abc", "nick": "neo"},
			"device":  map[string]any{"credential": "def"},
		},
		"meta": map[string]any{
			"deep": map[string]any{"credential": "xyz"},
		},
		"tail": "keep",
	})
	user := event.Fields["user"].(map[string]any)
	profile := user["profile"].(map[string]any)
	device := user["device"].(map[string]any)
	if profile["credential"] != impl.DefaultMask || device["credential"] != impl.DefaultMask {
		t.Fatalf("wildcard matches = %v/%v, want both masked", profile["credential"], device["credential"])
	}
	if profile["nick"] != "neo" {
		t.Fatalf("nick = %v, want neo", profile["nick"])
	}
	meta := event.Fields["meta"].(map[string]any)
	deep := meta["deep"].(map[string]any)
	if deep["credential"] != impl.DefaultMask {
		t.Fatalf("recursive match = %v, want masked", deep["credential"])
	}
	if event.Fields["tail"] != "keep" {
		t.Fatalf("tail = %v, want keep", event.Fields["tail"])
	}
	if stats := a.Stats(); stats.Fields != 3 {
		t.Fatalf("field redactions = %d, want 3", stats.Fields)
	}
}

func TestSubmitRedactsTokenFragments(t *testing.T) {
	a := newRedactor(impl.Config{MaxEvents: 8, MaxDepth: 4})
	mustPattern(t, a, "tok_", 8)
	event := mustSubmit(t, a, "auth", map[string]any{
		"note":   "tok_abcd1234",
		"plain":  "ordinary text",
		"amount": 42,
	})
	if event.Fields["note"] != impl.DefaultMask {
		t.Fatalf("token field = %v, want %q", event.Fields["note"], impl.DefaultMask)
	}
	if event.Fields["plain"] != "ordinary text" {
		t.Fatalf("plain field = %v, want unchanged", event.Fields["plain"])
	}
	if event.Fields["amount"] != 42 {
		t.Fatalf("amount = %v, want 42", event.Fields["amount"])
	}
	if stats := a.Stats(); stats.Tokens != 1 {
		t.Fatalf("token redactions = %d, want 1", stats.Tokens)
	}
}

func TestSubmitPreservesNonSensitiveTypes(t *testing.T) {
	a := newRedactor(impl.Config{MaxEvents: 8, MaxDepth: 4})
	mustRule(t, a, "password", "user.password")
	event := mustSubmit(t, a, "snapshot", map[string]any{
		"user":   map[string]any{"password": "secret", "age": 31, "active": true},
		"nil":    nil,
		"ratio":  1.5,
		"tags":   []any{"alpha", "beta"},
		"nested": map[string]any{"count": 2},
	})
	user := event.Fields["user"].(map[string]any)
	if user["age"] != 31 || user["active"] != true {
		t.Fatalf("user scalar values = %v/%v, want 31/true", user["age"], user["active"])
	}
	if event.Fields["nil"] != nil {
		t.Fatalf("nil value = %v, want nil", event.Fields["nil"])
	}
	if event.Fields["ratio"] != 1.5 {
		t.Fatalf("ratio = %v, want 1.5", event.Fields["ratio"])
	}
	tags, ok := event.Fields["tags"].([]any)
	if !ok || len(tags) != 2 || tags[0] != "alpha" {
		t.Fatalf("tags = %#v, want two preserved entries", event.Fields["tags"])
	}
	if event.Fields["nested"].(map[string]any)["count"] != 2 {
		t.Fatal("nested count was not preserved")
	}
}

func TestEmitIsDeterministicAndIdempotent(t *testing.T) {
	a := newRedactor(impl.Config{MaxEvents: 8, MaxDepth: 4})
	event := mustSubmit(t, a, "auth", map[string]any{"z": "last", "a": "first"})
	first, err := a.Emit(event.ID)
	if err != nil {
		t.Fatalf("Emit failed: %v", err)
	}
	second, err := a.Emit(event.ID)
	if err != nil {
		t.Fatalf("second Emit failed: %v", err)
	}
	if !bytes.Equal(first, second) {
		t.Fatalf("emitted payloads differ:\n%s\n%s", first, second)
	}
	if bytes.Index(first, []byte(`"a"`)) > bytes.Index(first, []byte(`"z"`)) {
		t.Fatalf("field order is not canonical: %s", first)
	}
	if !bytes.Contains(first, []byte("first")) || !bytes.Contains(first, []byte("last")) {
		t.Fatalf("emitted payload lost field values: %s", first)
	}
	if _, err := a.Emit(99); !errors.Is(err, impl.ErrEventNotFound) {
		t.Fatalf("unknown emit error = %v, want ErrEventNotFound", err)
	}
	if stats := a.Stats(); stats.Emitted != 1 {
		t.Fatalf("emitted count = %d, want 1", stats.Emitted)
	}
}

func TestInspectReturnsDeepCopy(t *testing.T) {
	a := newRedactor(impl.Config{MaxEvents: 8, MaxDepth: 4})
	mustRule(t, a, "password", "user.password")
	fields := map[string]any{"user": map[string]any{"password": "secret"}, "keep": "value"}
	event := mustSubmit(t, a, "auth", fields)
	fields["keep"] = "outside-change"
	view, ok := a.Inspect(event.ID)
	if !ok {
		t.Fatal("Inspect missed the stored event")
	}
	view.Fields["keep"] = "changed"
	view.Fields["user"].(map[string]any)["password"] = "leaked"
	again, ok := a.Inspect(event.ID)
	if !ok {
		t.Fatal("Inspect missed the stored event after mutation")
	}
	if again.Fields["keep"] != "value" {
		t.Fatalf("stored keep = %v, want value", again.Fields["keep"])
	}
	if again.Fields["user"].(map[string]any)["password"] != impl.DefaultMask {
		t.Fatalf("stored password = %v, want mask", again.Fields["user"].(map[string]any)["password"])
	}
	if _, ok := a.Inspect(99); ok {
		t.Fatal("Inspect reported an unknown event")
	}
}

func TestPendingFollowsSubmissionOrder(t *testing.T) {
	a := newRedactor(impl.Config{MaxEvents: 8, MaxDepth: 4})
	first := mustSubmit(t, a, "one", map[string]any{"v": 1})
	second := mustSubmit(t, a, "two", map[string]any{"v": 2})
	third := mustSubmit(t, a, "three", map[string]any{"v": 3})
	pending := a.Pending()
	if len(pending) != 3 || pending[0] != first.ID || pending[1] != second.ID || pending[2] != third.ID {
		t.Fatalf("pending = %v, want [%d %d %d]", pending, first.ID, second.ID, third.ID)
	}
	if _, err := a.Emit(second.ID); err != nil {
		t.Fatalf("Emit failed: %v", err)
	}
	pending = a.Pending()
	if len(pending) != 2 || pending[0] != first.ID || pending[1] != third.ID {
		t.Fatalf("pending after emit = %v, want [%d %d]", pending, first.ID, third.ID)
	}
}

func TestEventBudgetCapsSubmissions(t *testing.T) {
	a := newRedactor(impl.Config{MaxEvents: 2, MaxDepth: 4})
	mustSubmit(t, a, "one", map[string]any{"v": 1})
	mustSubmit(t, a, "two", map[string]any{"v": 2})
	if _, err := a.Submit("three", map[string]any{"v": 3}); !errors.Is(err, impl.ErrEventBudget) {
		t.Fatalf("budget error = %v, want ErrEventBudget", err)
	}
	stats := a.Stats()
	if stats.Events != 2 || stats.Rejected != 1 {
		t.Fatalf("stats = %+v, want two events and one rejection", stats)
	}
}

func TestConcurrentSubmitAndEmitAreAtomic(t *testing.T) {
	a := newRedactor(impl.Config{MaxEvents: 64, MaxDepth: 4})
	mustRule(t, a, "password", "user.password")

	const workers = 8
	var wg sync.WaitGroup
	ids := make(chan impl.EventID, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			event, err := a.Submit("burst", map[string]any{"user": map[string]any{"password": "secret"}, "n": n})
			if err != nil {
				errs <- err
				return
			}
			ids <- event.ID
		}(i)
	}
	wg.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent submit error = %v", err)
	}
	seen := make(map[impl.EventID]bool)
	for id := range ids {
		seen[id] = true
	}
	if len(seen) != workers {
		t.Fatalf("unique ids = %d, want %d", len(seen), workers)
	}
	var target impl.EventID
	for id := range seen {
		target = id
		break
	}
	outputs := make(chan []byte, workers)
	emitErrs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			data, err := a.Emit(target)
			if err != nil {
				emitErrs <- err
				return
			}
			outputs <- data
		}()
	}
	wg.Wait()
	close(outputs)
	close(emitErrs)
	for err := range emitErrs {
		t.Fatalf("concurrent emit error = %v", err)
	}
	var reference []byte
	for data := range outputs {
		if reference == nil {
			reference = data
			continue
		}
		if !bytes.Equal(reference, data) {
			t.Fatal("concurrent emit produced different payloads")
		}
	}
	if stats := a.Stats(); stats.Events != workers || stats.Emitted != 1 {
		t.Fatalf("stats = %+v, want %d events and one emitted", stats, workers)
	}
}

func TestSnapshotRestorePreservesArbiter(t *testing.T) {
	a := newRedactor(impl.Config{MaxEvents: 8, MaxDepth: 4, Mask: "<mask>"})
	mustRule(t, a, "password", "user.password")
	mustPattern(t, a, "tok_", 8)
	first := mustSubmit(t, a, "auth", map[string]any{"user": map[string]any{"password": "secret"}})
	if _, err := a.Emit(first.ID); err != nil {
		t.Fatalf("Emit failed: %v", err)
	}
	second := mustSubmit(t, a, "auth", map[string]any{"note": "tok_abcd1234"})
	payload, err := a.Emit(first.ID)
	if err != nil {
		t.Fatalf("second Emit failed: %v", err)
	}
	before := a.Stats()
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newRedactor(impl.Config{MaxEvents: 1, MaxDepth: 1})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != a.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), a.Config())
	}
	if restored.Stats() != before {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), before)
	}
	view, ok := restored.Inspect(first.ID)
	if !ok || view.State != impl.StateEmitted {
		t.Fatalf("restored event = %+v/%v, want emitted", view, ok)
	}
	if view.Fields["user"].(map[string]any)["password"] != "<mask>" {
		t.Fatalf("restored password = %v, want <mask>", view.Fields["user"].(map[string]any)["password"])
	}
	again, err := restored.Emit(first.ID)
	if err != nil || !bytes.Equal(payload, again) {
		t.Fatalf("emit after restore = %s/%v, want %s", again, err, payload)
	}
	if _, ok := restored.Inspect(second.ID); !ok {
		t.Fatal("restored arbiter lost the pending event")
	}
	if err := restored.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := restored.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if after := restored.Stats(); after != before {
		t.Fatalf("stats after rejected restore = %+v, want %+v", after, before)
	}
}
