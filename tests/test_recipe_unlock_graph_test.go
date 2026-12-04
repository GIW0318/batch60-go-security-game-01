package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch60-go-game-dev-18"
)

var recipeNow = time.Date(2026, 10, 3, 9, 0, 0, 0, time.UTC)

func newRecipeGraph(maxRecipes, maxCrafts int) *impl.RecipeUnlockGraph {
	g := impl.NewRecipeUnlockGraph(impl.RecipeGraphConfig{
		MaxRecipes:         maxRecipes,
		MaxCraftsPerRecipe: maxCrafts,
	})
	g.SetNow(recipeNow)
	return g
}

func mustRegisterRecipe(t *testing.T, g *impl.RecipeUnlockGraph, id string, prereqs ...string) {
	t.Helper()
	if err := g.RegisterRecipe(impl.RecipeSpec{RecipeID: id, Prerequisites: prereqs}); err != nil {
		t.Fatalf("RegisterRecipe(%q) failed: %v", id, err)
	}
}

func mustUnlockRecipe(t *testing.T, g *impl.RecipeUnlockGraph, id, source string) impl.UnlockRecord {
	t.Helper()
	record, err := g.Unlock(id, source)
	if err != nil {
		t.Fatalf("Unlock(%q, %q) failed: %v", id, source, err)
	}
	return record
}

func TestRegisterRecipeValidatesSpec(t *testing.T) {
	g := newRecipeGraph(8, 3)
	if err := g.RegisterRecipe(impl.RecipeSpec{RecipeID: " "}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank recipe error = %v, want ErrInvalidRequest", err)
	}
	if err := g.RegisterRecipe(impl.RecipeSpec{RecipeID: "r1", Prerequisites: []string{""}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank prerequisite error = %v, want ErrInvalidRequest", err)
	}
	if err := g.RegisterRecipe(impl.RecipeSpec{RecipeID: "r1", Prerequisites: []string{"r2", "r2"}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("duplicate prerequisite error = %v, want ErrInvalidRequest", err)
	}
	if err := g.RegisterRecipe(impl.RecipeSpec{RecipeID: "r1", Prerequisites: []string{"r1"}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("self prerequisite error = %v, want ErrInvalidRequest", err)
	}
	mustRegisterRecipe(t, g, "r1")
	if err := g.RegisterRecipe(impl.RecipeSpec{RecipeID: "r1"}); !errors.Is(err, impl.ErrRecipeExists) {
		t.Fatalf("duplicate recipe error = %v, want ErrRecipeExists", err)
	}
}

func TestRegisterRecipeAllowsForwardPrerequisitesAndLimits(t *testing.T) {
	g := newRecipeGraph(2, 2)
	mustRegisterRecipe(t, g, "r1", "r2")
	mustRegisterRecipe(t, g, "r2")
	if err := g.RegisterRecipe(impl.RecipeSpec{RecipeID: "r3"}); !errors.Is(err, impl.ErrLimitExceeded) {
		t.Fatalf("third recipe error = %v, want ErrLimitExceeded", err)
	}
	unbounded := newRecipeGraph(0, 0)
	mustRegisterRecipe(t, unbounded, "a")
	mustRegisterRecipe(t, unbounded, "b")
	mustRegisterRecipe(t, unbounded, "c")
	if stats := unbounded.Stats(); stats.Recipes != 3 {
		t.Fatalf("unbounded recipes = %d, want 3", stats.Recipes)
	}
}

func TestUnlockRequiresRegisteredAndUnlockedPrerequisites(t *testing.T) {
	g := newRecipeGraph(8, 3)
	mustRegisterRecipe(t, g, "r1", "r2")
	if _, err := g.Unlock("r1", "src-1"); !errors.Is(err, impl.ErrRecipeUnknown) {
		t.Fatalf("unregistered prerequisite error = %v, want ErrRecipeUnknown", err)
	}
	mustRegisterRecipe(t, g, "r2")
	if _, err := g.Unlock("r1", "src-1"); !errors.Is(err, impl.ErrPrerequisiteLocked) {
		t.Fatalf("locked prerequisite error = %v, want ErrPrerequisiteLocked", err)
	}
	if stats := g.Stats(); stats.Grants != 0 {
		t.Fatalf("grants after rejected unlocks = %d, want 0", stats.Grants)
	}
}

func TestUnlockRecordsOneGrantPerSource(t *testing.T) {
	g := newRecipeGraph(8, 3)
	mustRegisterRecipe(t, g, "r1")
	first := mustUnlockRecipe(t, g, "r1", "src-1")
	if first.RecipeID != "r1" || first.SourceID != "src-1" {
		t.Fatalf("unlock record = %+v, want r1/src-1", first)
	}
	if !first.CreatedAt.Equal(recipeNow) {
		t.Fatalf("unlock time = %v, want %v", first.CreatedAt, recipeNow)
	}
	again := mustUnlockRecipe(t, g, "r1", "src-1")
	if again.SourceID != first.SourceID || !again.CreatedAt.Equal(first.CreatedAt) {
		t.Fatalf("repeated unlock = %+v, want the first record", again)
	}
	if stats := g.Stats(); stats.Grants != 1 {
		t.Fatalf("grants after repeated unlock = %d, want 1", stats.Grants)
	}
	mustUnlockRecipe(t, g, "r1", "src-2")
	state, err := g.State("r1")
	if err != nil {
		t.Fatalf("State failed: %v", err)
	}
	if len(state.Sources) != 2 || state.Sources[0] != "src-1" || state.Sources[1] != "src-2" {
		t.Fatalf("sources = %v, want [src-1 src-2]", state.Sources)
	}
	if stats := g.Stats(); stats.Grants != 2 {
		t.Fatalf("grants = %d, want 2", stats.Grants)
	}
}

func TestUnlockRejectsInvalidInput(t *testing.T) {
	g := newRecipeGraph(4, 2)
	if _, err := g.Unlock("", "src-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank recipe error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.Unlock("r1", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank source error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.Unlock("r1", "src-1"); !errors.Is(err, impl.ErrRecipeUnknown) {
		t.Fatalf("unknown recipe error = %v, want ErrRecipeUnknown", err)
	}
}

func TestRecipeStateTransitions(t *testing.T) {
	g := newRecipeGraph(8, 3)
	mustRegisterRecipe(t, g, "r1")
	state, err := g.State("r1")
	if err != nil {
		t.Fatalf("State failed: %v", err)
	}
	if state.Status != impl.RecipeLocked || state.CraftCount != 0 || len(state.Sources) != 0 {
		t.Fatalf("initial state = %+v, want locked with no sources", state)
	}
	craftable, err := g.Craftable("r1")
	if err != nil || craftable {
		t.Fatalf("Craftable locked = %v/%v, want false/nil", craftable, err)
	}
	mustUnlockRecipe(t, g, "r1", "src-1")
	state, err = g.State("r1")
	if err != nil {
		t.Fatalf("State after unlock failed: %v", err)
	}
	if state.Status != impl.RecipeCraftable {
		t.Fatalf("state after unlock = %q, want %q", state.Status, impl.RecipeCraftable)
	}
	if len(state.Prerequisites) != 0 || state.CraftCount != 0 {
		t.Fatalf("unlocked state = %+v, want no prerequisites and zero crafts", state)
	}
	if !state.UnlockedAt.Equal(recipeNow) {
		t.Fatalf("unlocked at = %v, want %v", state.UnlockedAt, recipeNow)
	}
	mustRegisterRecipe(t, g, "r2", "r1")
	if _, err := g.Unlock("r2", "src-1"); err != nil {
		t.Fatalf("unlock dependent recipe failed: %v", err)
	}
	craftable, err = g.Craftable("r2")
	if err != nil || !craftable {
		t.Fatalf("Craftable dependent = %v/%v, want true/nil", craftable, err)
	}
}

func TestCraftRequiresCraftableAndCounts(t *testing.T) {
	g := newRecipeGraph(8, 3)
	mustRegisterRecipe(t, g, "r1")
	if _, err := g.Craft("r1"); !errors.Is(err, impl.ErrRecipeLocked) {
		t.Fatalf("craft locked error = %v, want ErrRecipeLocked", err)
	}
	mustUnlockRecipe(t, g, "r1", "src-1")
	result, err := g.Craft("r1")
	if err != nil {
		t.Fatalf("Craft failed: %v", err)
	}
	if result.RecipeID != "r1" || result.Crafted != 1 || result.Remaining != 2 {
		t.Fatalf("craft result = %+v, want crafted 1 and remaining 2", result)
	}
	if !result.CraftedAt.Equal(recipeNow) {
		t.Fatalf("crafted at = %v, want %v", result.CraftedAt, recipeNow)
	}
	state, err := g.State("r1")
	if err != nil || state.CraftCount != 1 {
		t.Fatalf("state after craft = %+v/%v, want craft count 1", state, err)
	}
}

func TestCraftBudgetCapsSingleRecipe(t *testing.T) {
	g := newRecipeGraph(8, 2)
	mustRegisterRecipe(t, g, "r1")
	mustUnlockRecipe(t, g, "r1", "src-1")
	if _, err := g.Craft("r1"); err != nil {
		t.Fatalf("first craft failed: %v", err)
	}
	if _, err := g.Craft("r1"); err != nil {
		t.Fatalf("second craft failed: %v", err)
	}
	if _, err := g.Craft("r1"); !errors.Is(err, impl.ErrCraftBudget) {
		t.Fatalf("over-budget craft error = %v, want ErrCraftBudget", err)
	}
	state, err := g.State("r1")
	if err != nil || state.CraftCount != 2 {
		t.Fatalf("state at budget = %+v/%v, want craft count 2", state, err)
	}
	if stats := g.Stats(); stats.Crafts != 2 {
		t.Fatalf("total crafts = %d, want 2", stats.Crafts)
	}
}

func TestRevokeRejectsUnknownRecipeAndSource(t *testing.T) {
	g := newRecipeGraph(8, 3)
	mustRegisterRecipe(t, g, "r1")
	if err := g.Revoke("ghost", "src-1"); !errors.Is(err, impl.ErrRecipeUnknown) {
		t.Fatalf("unknown recipe revoke error = %v, want ErrRecipeUnknown", err)
	}
	if err := g.Revoke("r1", "src-1"); !errors.Is(err, impl.ErrSourceUnknown) {
		t.Fatalf("unknown source revoke error = %v, want ErrSourceUnknown", err)
	}
	if err := g.Revoke("", "src-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank recipe revoke error = %v, want ErrInvalidRequest", err)
	}
	if err := g.Revoke("r1", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank source revoke error = %v, want ErrInvalidRequest", err)
	}
	state, err := g.State("r1")
	if err != nil {
		t.Fatalf("State failed: %v", err)
	}
	if state.Status != impl.RecipeLocked || len(state.Sources) != 0 {
		t.Fatalf("state after rejected revokes = %+v, want locked", state)
	}
}

func TestCraftableAndUnlockedListing(t *testing.T) {
	g := newRecipeGraph(8, 3)
	mustRegisterRecipe(t, g, "r1")
	mustRegisterRecipe(t, g, "r2", "r1")
	mustUnlockRecipe(t, g, "r1", "src-1")
	craftable, err := g.Craftable("r1")
	if err != nil || !craftable {
		t.Fatalf("Craftable r1 = %v/%v, want true/nil", craftable, err)
	}
	craftable, err = g.Craftable("r2")
	if err != nil || craftable {
		t.Fatalf("Craftable r2 = %v/%v, want false/nil", craftable, err)
	}
	list := g.UnlockedRecipes()
	if len(list) != 1 || list[0].RecipeID != "r1" {
		t.Fatalf("unlocked list = %+v, want only r1", list)
	}
	mustUnlockRecipe(t, g, "r2", "src-1")
	list = g.UnlockedRecipes()
	if len(list) != 2 || list[0].RecipeID != "r1" || list[1].RecipeID != "r2" {
		t.Fatalf("unlocked list = %+v, want registration order r1/r2", list)
	}
	list[0].Status = "tampered"
	state, err := g.State("r1")
	if err != nil || state.Status != impl.RecipeCraftable {
		t.Fatalf("state after mutating returned list = %+v/%v, want craftable", state, err)
	}
}

func TestStatsCountsRecipesGrantsAndCrafts(t *testing.T) {
	g := newRecipeGraph(8, 5)
	mustRegisterRecipe(t, g, "r1")
	mustRegisterRecipe(t, g, "r2")
	mustUnlockRecipe(t, g, "r1", "src-1")
	mustUnlockRecipe(t, g, "r1", "src-2")
	mustUnlockRecipe(t, g, "r2", "src-1")
	if _, err := g.Craft("r1"); err != nil {
		t.Fatalf("Craft failed: %v", err)
	}
	stats := g.Stats()
	if stats.Recipes != 2 || stats.Unlocked != 2 || stats.Craftable != 2 || stats.Grants != 3 || stats.Crafts != 1 {
		t.Fatalf("stats = %+v, want recipes 2, unlocked 2, craftable 2, grants 3, crafts 1", stats)
	}
}

func TestConcurrentUnlockSameSource(t *testing.T) {
	g := newRecipeGraph(8, 4)
	mustRegisterRecipe(t, g, "r1")

	const workers = 24
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := g.Unlock("r1", "src-1")
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent unlock error = %v, want nil", err)
		}
	}
	if stats := g.Stats(); stats.Grants != 1 {
		t.Fatalf("grants after concurrent unlock = %d, want 1", stats.Grants)
	}
	state, err := g.State("r1")
	if err != nil || len(state.Sources) != 1 || state.Status != impl.RecipeCraftable {
		t.Fatalf("state after concurrent unlock = %+v/%v, want one source and craftable", state, err)
	}
}

func TestSnapshotRestorePreservesGraph(t *testing.T) {
	g := newRecipeGraph(8, 3)
	mustRegisterRecipe(t, g, "r1")
	mustRegisterRecipe(t, g, "r2", "r1")
	mustUnlockRecipe(t, g, "r1", "src-1")
	mustUnlockRecipe(t, g, "r1", "src-2")
	mustUnlockRecipe(t, g, "r2", "src-1")
	if _, err := g.Craft("r2"); err != nil {
		t.Fatalf("Craft failed: %v", err)
	}
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewRecipeUnlockGraph(impl.RecipeGraphConfig{MaxRecipes: 8, MaxCraftsPerRecipe: 9})
	restored.SetNow(recipeNow.Add(time.Hour))
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	state, err := restored.State("r2")
	if err != nil {
		t.Fatalf("restored State failed: %v", err)
	}
	if state.Status != impl.RecipeCraftable || state.CraftCount != 1 || len(state.Sources) != 1 {
		t.Fatalf("restored r2 state = %+v, want craftable with one craft and one source", state)
	}
	first, err := restored.State("r1")
	if err != nil || len(first.Sources) != 2 {
		t.Fatalf("restored r1 state = %+v/%v, want two sources", first, err)
	}
	if restored.Stats() != g.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), g.Stats())
	}
	result, err := restored.Craft("r2")
	if err != nil || result.Crafted != 2 || result.Remaining != 1 {
		t.Fatalf("craft after restore = %+v/%v, want crafted 2 and remaining 1", result, err)
	}
	if !result.CraftedAt.Equal(recipeNow.Add(time.Hour)) {
		t.Fatalf("craft time after restore = %v, want %v", result.CraftedAt, recipeNow.Add(time.Hour))
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	g := newRecipeGraph(8, 3)
	mustRegisterRecipe(t, g, "r1")
	mustUnlockRecipe(t, g, "r1", "src-1")
	if _, err := g.Craft("r1"); err != nil {
		t.Fatalf("Craft failed: %v", err)
	}
	if err := g.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	state, err := g.State("r1")
	if err != nil {
		t.Fatalf("State after bad restore failed: %v", err)
	}
	if state.Status != impl.RecipeCraftable || state.CraftCount != 1 {
		t.Fatalf("state after bad restore = %+v, want craftable with one craft", state)
	}
	stats := g.Stats()
	if stats.Recipes != 1 || stats.Grants != 1 || stats.Crafts != 1 {
		t.Fatalf("stats after bad restore = %+v, want one recipe, one grant and one craft", stats)
	}
}

func TestConfigAndClock(t *testing.T) {
	cfg := impl.RecipeGraphConfig{MaxRecipes: 5, MaxCraftsPerRecipe: 2}
	g := impl.NewRecipeUnlockGraph(cfg)
	if g.Config() != cfg {
		t.Fatalf("Config = %+v, want %+v", g.Config(), cfg)
	}
	g.SetNow(recipeNow)
	mustRegisterRecipe(t, g, "r1")
	first := mustUnlockRecipe(t, g, "r1", "src-1")
	if !first.CreatedAt.Equal(recipeNow) {
		t.Fatalf("first unlock time = %v, want %v", first.CreatedAt, recipeNow)
	}
	late := recipeNow.Add(45 * time.Minute)
	g.SetNow(late)
	mustRegisterRecipe(t, g, "r2")
	second := mustUnlockRecipe(t, g, "r2", "src-1")
	if !second.CreatedAt.Equal(late) {
		t.Fatalf("second unlock time = %v, want %v", second.CreatedAt, late)
	}
	state, err := g.State("r2")
	if err != nil || !state.UnlockedAt.Equal(late) {
		t.Fatalf("r2 unlocked at = %v/%v, want %v", state.UnlockedAt, err, late)
	}
}
