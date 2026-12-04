package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch60-go-safety-sys-10"
)

func newEnvGuard(maxVars, maxValueBytes int) *impl.SetuidEnvGuard {
	return impl.NewSetuidEnvGuard(impl.EnvConfig{MaxVars: maxVars, MaxValueBytes: maxValueBytes})
}

func mustInherit(t *testing.T, g *impl.SetuidEnvGuard, vars []impl.EnvVar) impl.EnvBlock {
	t.Helper()
	block, err := g.Inherit(vars)
	if err != nil {
		t.Fatalf("Inherit(%v) failed: %v", vars, err)
	}
	return block
}

func mustSanitize(t *testing.T, g *impl.SetuidEnvGuard, blockID string) impl.EnvBlock {
	t.Helper()
	block, err := g.Sanitize(blockID)
	if err != nil {
		t.Fatalf("Sanitize(%q) failed: %v", blockID, err)
	}
	return block
}

func varNames(vars []impl.EnvVar) []string {
	names := make([]string, 0, len(vars))
	for _, v := range vars {
		names = append(names, v.Name)
	}
	return names
}

func TestInheritValidatesNamesAndDuplicates(t *testing.T) {
	g := newEnvGuard(8, 64)
	cases := [][]impl.EnvVar{
		{{Name: "", Value: "x"}},
		{{Name: "1ABC", Value: "x"}},
		{{Name: "A=B", Value: "x"}},
		{{Name: "PATH", Value: "bad\x00value"}},
		{{Name: "PATH", Value: "/bin"}, {Name: "PATH", Value: "/usr/bin"}},
	}
	wants := []error{
		impl.ErrInvalidEnvVar,
		impl.ErrInvalidEnvVar,
		impl.ErrInvalidEnvVar,
		impl.ErrInvalidEnvVar,
		impl.ErrDuplicateEnvVar,
	}
	for i, vars := range cases {
		if _, err := g.Inherit(vars); !errors.Is(err, wants[i]) {
			t.Fatalf("case %d error = %v, want %v", i, err, wants[i])
		}
	}
	if stats := g.Stats(); stats.Blocks != 0 || stats.Rejected != len(cases) {
		t.Fatalf("stats after rejected inherits = %+v, want no blocks and %d rejections", stats, len(cases))
	}
	block := mustInherit(t, g, []impl.EnvVar{{Name: "_OK_1", Value: "value"}})
	if block.State != impl.EnvInherited || len(block.Vars) != 1 {
		t.Fatalf("block = %+v, want one inherited variable", block)
	}
}

func TestInheritEnforcesVarBudget(t *testing.T) {
	g := newEnvGuard(2, 64)
	mustInherit(t, g, []impl.EnvVar{{Name: "A", Value: "1"}, {Name: "B", Value: "2"}})
	if _, err := g.Inherit([]impl.EnvVar{{Name: "A", Value: "1"}, {Name: "B", Value: "2"}, {Name: "C", Value: "3"}}); !errors.Is(err, impl.ErrVarBudget) {
		t.Fatalf("over budget error = %v, want ErrVarBudget", err)
	}
	if stats := g.Stats(); stats.Blocks != 1 || stats.Rejected != 1 {
		t.Fatalf("stats = %+v, want one block and one rejection", stats)
	}
	unlimited := newEnvGuard(0, 0)
	many := make([]impl.EnvVar, 0, 5)
	for i := 0; i < 5; i++ {
		many = append(many, impl.EnvVar{Name: string(rune('A' + i)), Value: "v"})
	}
	mustInherit(t, unlimited, many)
}

func TestInheritRejectsOversizedValue(t *testing.T) {
	g := newEnvGuard(8, 4)
	if _, err := g.Inherit([]impl.EnvVar{{Name: "BIG", Value: "12345"}}); !errors.Is(err, impl.ErrVarBudget) {
		t.Fatalf("oversized value error = %v, want ErrVarBudget", err)
	}
	mustInherit(t, g, []impl.EnvVar{{Name: "FIT", Value: "1234"}})
	mustInherit(t, g, []impl.EnvVar{{Name: "EMPTY", Value: ""}})
	if stats := g.Stats(); stats.Blocks != 2 || stats.Rejected != 1 {
		t.Fatalf("stats = %+v, want two blocks and one rejection", stats)
	}
}

func TestSanitizeStripsPreloadAndAuditVars(t *testing.T) {
	g := newEnvGuard(8, 256)
	block := mustInherit(t, g, []impl.EnvVar{
		{Name: "LD_PRELOAD", Value: "/tmp/inject.so"},
		{Name: "PATH", Value: "/bin"},
		{Name: "LD_AUDIT", Value: "/tmp/audit.so"},
		{Name: "HOME", Value: "/root"},
	})
	cleaned := mustSanitize(t, g, block.ID)
	if cleaned.State != impl.EnvCleaned {
		t.Fatalf("state = %q, want cleaned", cleaned.State)
	}
	if names := varNames(cleaned.Vars); len(names) != 2 || names[0] != "PATH" || names[1] != "HOME" {
		t.Fatalf("kept vars = %v, want PATH then HOME", names)
	}
	if len(cleaned.Stripped) != 2 || cleaned.Stripped[0] != "LD_PRELOAD" || cleaned.Stripped[1] != "LD_AUDIT" {
		t.Fatalf("stripped = %v, want LD_PRELOAD then LD_AUDIT", cleaned.Stripped)
	}
}

func TestSanitizeStripsLoaderSearchVars(t *testing.T) {
	g := newEnvGuard(8, 256)
	block := mustInherit(t, g, []impl.EnvVar{
		{Name: "GCONV_PATH", Value: "/tmp/g"},
		{Name: "LOCPATH", Value: "/tmp/l"},
		{Name: "NLSPATH", Value: "/tmp/n"},
		{Name: "TMPDIR", Value: "/tmp"},
		{Name: "GLIBC_TUNABLES", Value: "x=1"},
		{Name: "PATH", Value: "/bin"},
	})
	cleaned := mustSanitize(t, g, block.ID)
	if names := varNames(cleaned.Vars); len(names) != 1 || names[0] != "PATH" {
		t.Fatalf("kept vars = %v, want only PATH", names)
	}
	want := []string{"GCONV_PATH", "LOCPATH", "NLSPATH", "TMPDIR", "GLIBC_TUNABLES"}
	if len(cleaned.Stripped) != len(want) {
		t.Fatalf("stripped = %v, want %v", cleaned.Stripped, want)
	}
	for i := range want {
		if cleaned.Stripped[i] != want[i] {
			t.Fatalf("stripped = %v, want %v", cleaned.Stripped, want)
		}
	}
}

func TestSanitizeKeepsAllowedVarsInOrder(t *testing.T) {
	g := newEnvGuard(8, 64)
	block := mustInherit(t, g, []impl.EnvVar{
		{Name: "HOME", Value: "/root"},
		{Name: "PATH", Value: "/bin"},
		{Name: "TERM", Value: "xterm"},
	})
	cleaned := mustSanitize(t, g, block.ID)
	if names := varNames(cleaned.Vars); len(names) != 3 || names[0] != "HOME" || names[1] != "PATH" || names[2] != "TERM" {
		t.Fatalf("kept vars = %v, want HOME, PATH, TERM in order", names)
	}
	if len(cleaned.Stripped) != 0 {
		t.Fatalf("stripped = %v, want no stripped names", cleaned.Stripped)
	}
}

func TestSanitizeIsIdempotent(t *testing.T) {
	g := newEnvGuard(8, 64)
	block := mustInherit(t, g, []impl.EnvVar{
		{Name: "LD_PRELOAD", Value: "/tmp/x.so"},
		{Name: "PATH", Value: "/bin"},
	})
	first := mustSanitize(t, g, block.ID)
	second := mustSanitize(t, g, block.ID)
	if second.State != impl.EnvCleaned || len(second.Stripped) != 1 || len(second.Vars) != 1 {
		t.Fatalf("second sanitize = %+v, want the same cleaned block", second)
	}
	if first.Stripped[0] != second.Stripped[0] {
		t.Fatalf("stripped names diverged: %v vs %v", first.Stripped, second.Stripped)
	}
	if stats := g.Stats(); stats.Stripped != 1 || stats.Cleaned != 1 {
		t.Fatalf("stats after idempotent sanitize = %+v, want one stripped name", stats)
	}
}

func TestSanitizeUnknownAndExecutedBlock(t *testing.T) {
	g := newEnvGuard(8, 64)
	if _, err := g.Sanitize("env-ghost"); !errors.Is(err, impl.ErrBlockNotFound) {
		t.Fatalf("unknown sanitize error = %v, want ErrBlockNotFound", err)
	}
	block := mustInherit(t, g, []impl.EnvVar{{Name: "PATH", Value: "/bin"}})
	mustSanitize(t, g, block.ID)
	if _, err := g.Execute(block.ID); err != nil {
		t.Fatalf("Execute failed: %v", err)
	}
	if _, err := g.Sanitize(block.ID); !errors.Is(err, impl.ErrAlreadyExecuted) {
		t.Fatalf("sanitize executed block error = %v, want ErrAlreadyExecuted", err)
	}
}

func TestExecuteRequiresSanitizedBlock(t *testing.T) {
	g := newEnvGuard(8, 64)
	block := mustInherit(t, g, []impl.EnvVar{{Name: "PATH", Value: "/bin"}})
	if _, err := g.Execute(block.ID); !errors.Is(err, impl.ErrNotSanitized) {
		t.Fatalf("execute inherited block error = %v, want ErrNotSanitized", err)
	}
	inspected, ok := g.Inspect(block.ID)
	if !ok || inspected.State != impl.EnvInherited {
		t.Fatalf("block after rejected execute = %+v/%v, want still inherited", inspected, ok)
	}
	if _, err := g.Execute("env-ghost"); !errors.Is(err, impl.ErrBlockNotFound) {
		t.Fatalf("unknown execute error = %v, want ErrBlockNotFound", err)
	}
	mustSanitize(t, g, block.ID)
	if _, err := g.Execute(block.ID); err != nil {
		t.Fatalf("execute cleaned block failed: %v", err)
	}
}

func TestExecuteRunsExactlyOnce(t *testing.T) {
	g := newEnvGuard(8, 64)
	block := mustInherit(t, g, []impl.EnvVar{{Name: "PATH", Value: "/bin"}})
	mustSanitize(t, g, block.ID)
	executed, err := g.Execute(block.ID)
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}
	if executed.State != impl.EnvExecuted {
		t.Fatalf("state = %q, want executed", executed.State)
	}
	if _, err := g.Execute(block.ID); !errors.Is(err, impl.ErrAlreadyExecuted) {
		t.Fatalf("second execute error = %v, want ErrAlreadyExecuted", err)
	}
	if stats := g.Stats(); stats.Executed != 1 {
		t.Fatalf("stats = %+v, want one executed block", stats)
	}
}

func TestConcurrentExecuteHasOneWinner(t *testing.T) {
	g := newEnvGuard(8, 64)
	block := mustInherit(t, g, []impl.EnvVar{{Name: "PATH", Value: "/bin"}})
	mustSanitize(t, g, block.ID)

	const workers = 32
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := g.Execute(block.ID)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	success, already := 0, 0
	for err := range errs {
		switch {
		case err == nil:
			success++
		case errors.Is(err, impl.ErrAlreadyExecuted):
			already++
		default:
			t.Fatalf("concurrent execute error = %v, want nil or ErrAlreadyExecuted", err)
		}
	}
	if success != 1 || already != workers-1 {
		t.Fatalf("execute outcomes = %d success / %d already, want 1/%d", success, already, workers-1)
	}
	if stats := g.Stats(); stats.Executed != 1 {
		t.Fatalf("stats after concurrent execute = %+v, want one executed block", stats)
	}
}

func TestInspectReturnsCopy(t *testing.T) {
	g := newEnvGuard(8, 64)
	block := mustInherit(t, g, []impl.EnvVar{
		{Name: "LD_PRELOAD", Value: "/tmp/x.so"},
		{Name: "PATH", Value: "/bin"},
	})
	view, ok := g.Inspect(block.ID)
	if !ok {
		t.Fatal("Inspect missed the block")
	}
	view.Vars[0].Value = "tampered"
	view.Stripped = append(view.Stripped, "FAKE")
	again, ok := g.Inspect(block.ID)
	if !ok || again.Vars[0].Value != "/tmp/x.so" || len(again.Stripped) != 0 {
		t.Fatalf("block after mutating the copy = %+v/%v, want the original values", again, ok)
	}
	mustSanitize(t, g, block.ID)
	names, ok := g.StrippedNames(block.ID)
	if !ok || len(names) != 1 || names[0] != "LD_PRELOAD" {
		t.Fatalf("StrippedNames = %v/%v, want LD_PRELOAD", names, ok)
	}
	names[0] = "FAKE"
	namesAgain, ok := g.StrippedNames(block.ID)
	if !ok || len(namesAgain) != 1 || namesAgain[0] != "LD_PRELOAD" {
		t.Fatalf("StrippedNames after mutation = %v/%v, want LD_PRELOAD", namesAgain, ok)
	}
	if _, ok := g.Inspect("env-ghost"); ok {
		t.Fatal("Inspect reported an unknown block")
	}
}

func TestSnapshotRestorePreservesBlockStates(t *testing.T) {
	g := newEnvGuard(8, 64)
	executed := mustInherit(t, g, []impl.EnvVar{{Name: "LD_PRELOAD", Value: "/tmp/x.so"}, {Name: "PATH", Value: "/bin"}})
	mustSanitize(t, g, executed.ID)
	if _, err := g.Execute(executed.ID); err != nil {
		t.Fatalf("Execute failed: %v", err)
	}
	inherited := mustInherit(t, g, []impl.EnvVar{{Name: "HOME", Value: "/root"}})
	cleaned := mustInherit(t, g, []impl.EnvVar{{Name: "LD_AUDIT", Value: "/tmp/a.so"}, {Name: "TERM", Value: "xterm"}})
	mustSanitize(t, g, cleaned.ID)
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newEnvGuard(8, 64)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Stats() != g.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), g.Stats())
	}
	shown, ok := restored.Inspect(executed.ID)
	if !ok || shown.State != impl.EnvExecuted || len(shown.Vars) != 1 || len(shown.Stripped) != 1 {
		t.Fatalf("restored executed block = %+v/%v, want executed with cleaned vars", shown, ok)
	}
	if _, err := restored.Execute(executed.ID); !errors.Is(err, impl.ErrAlreadyExecuted) {
		t.Fatalf("restored execute error = %v, want ErrAlreadyExecuted", err)
	}
	if _, err := restored.Sanitize(inherited.ID); err != nil {
		t.Fatalf("sanitize restored inherited block failed: %v", err)
	}
	if _, err := restored.Execute(cleaned.ID); err != nil {
		t.Fatalf("execute restored cleaned block failed: %v", err)
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	g := newEnvGuard(8, 64)
	block := mustInherit(t, g, []impl.EnvVar{{Name: "PATH", Value: "/bin"}})
	before := g.Stats()
	if err := g.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if after := g.Stats(); after != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", after, before)
	}
	shown, ok := g.Inspect(block.ID)
	if !ok || shown.State != impl.EnvInherited || len(shown.Vars) != 1 {
		t.Fatalf("block after bad restore = %+v/%v, want unchanged", shown, ok)
	}
}

func TestStatsCountsBlocksAndRejections(t *testing.T) {
	g := newEnvGuard(8, 64)
	first := mustInherit(t, g, []impl.EnvVar{
		{Name: "PATH", Value: "/bin"},
		{Name: "LD_PRELOAD", Value: "/tmp/x.so"},
	})
	mustInherit(t, g, []impl.EnvVar{{Name: "HOME", Value: "/root"}})
	if _, err := g.Inherit([]impl.EnvVar{{Name: "A", Value: "1"}, {Name: "A", Value: "2"}}); !errors.Is(err, impl.ErrDuplicateEnvVar) {
		t.Fatalf("duplicate inherit error = %v, want ErrDuplicateEnvVar", err)
	}
	mustSanitize(t, g, first.ID)
	if _, err := g.Execute(first.ID); err != nil {
		t.Fatalf("Execute failed: %v", err)
	}
	if _, err := g.Execute(first.ID); !errors.Is(err, impl.ErrAlreadyExecuted) {
		t.Fatalf("second execute error = %v, want ErrAlreadyExecuted", err)
	}
	stats := g.Stats()
	if stats.Blocks != 2 || stats.Executed != 1 || stats.Inherited != 1 || stats.Cleaned != 0 {
		t.Fatalf("state counts = %+v, want two blocks with one executed and one inherited", stats)
	}
	if stats.Vars != 2 || stats.Stripped != 1 || stats.Rejected != 2 {
		t.Fatalf("counter stats = %+v, want two vars, one stripped and two rejections", stats)
	}
}
