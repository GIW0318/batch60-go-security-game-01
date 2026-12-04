package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering recipes, unlocking them, revoking unlock
// sources and restoring snapshots.
var (
	ErrInvalidRequest     = errors.New("invalid request")
	ErrRecipeExists       = errors.New("recipe already exists")
	ErrRecipeUnknown      = errors.New("recipe unknown")
	ErrPrerequisiteLocked = errors.New("prerequisite locked")
	ErrSourceUnknown      = errors.New("unlock source unknown")
	ErrRecipeLocked       = errors.New("recipe locked")
	ErrCraftBudget        = errors.New("craft budget exhausted")
	ErrLimitExceeded      = errors.New("recipe limit exceeded")
	ErrBadSnapshot        = errors.New("malformed recipe graph snapshot")
)

// Recipe status values.
const (
	RecipeLocked    = "locked"
	RecipeUnlocked  = "unlocked"
	RecipeCraftable = "craftable"
)

// RecipeGraphConfig bounds the number of recipes and the crafts of a single
// recipe. Non-positive values mean no bound.
type RecipeGraphConfig struct {
	MaxRecipes         int
	MaxCraftsPerRecipe int
}

// RecipeSpec is one registered recipe and its direct prerequisites.
type RecipeSpec struct {
	RecipeID      string
	Prerequisites []string
}

// UnlockRecord is one accepted unlock grant of one recipe from one source.
type UnlockRecord struct {
	RecipeID  string
	SourceID  string
	Group     []string
	CreatedAt time.Time
}

// RecipeState is the externally visible state of one recipe.
type RecipeState struct {
	RecipeID      string
	Status        string
	Prerequisites []string
	Sources       []string
	CraftCount    int
	UnlockedAt    time.Time
}

// CraftResult reports one successful craft.
type CraftResult struct {
	RecipeID  string
	Crafted   int
	Remaining int
	CraftedAt time.Time
}

// RecipeGraphStats reports the current graph occupancy.
type RecipeGraphStats struct {
	Recipes   int
	Unlocked  int
	Craftable int
	Grants    int
	Crafts    int
}

// RecipeUnlockGraph owns recipe definitions, unlock grants, recipe states and
// craft counters.
type RecipeUnlockGraph struct {
	cfg RecipeGraphConfig
	now time.Time
	mu  sync.Mutex
}

// NewRecipeUnlockGraph builds an empty recipe graph with the given bounds.
func NewRecipeUnlockGraph(cfg RecipeGraphConfig) *RecipeUnlockGraph {
	return &RecipeUnlockGraph{cfg: cfg}
}

// Config returns the bounds the graph was built with.
func (g *RecipeUnlockGraph) Config() RecipeGraphConfig {
	return g.cfg
}

// SetNow moves the module clock used for unlock and craft records.
func (g *RecipeUnlockGraph) SetNow(now time.Time) {
	g.now = now
}

// RegisterRecipe adds one recipe and its direct prerequisites. Prerequisites
// may reference recipes that are registered later.
func (g *RecipeUnlockGraph) RegisterRecipe(spec RecipeSpec) error {
	return errNotImplemented
}

// Unlock records one unlock grant from one source and advances the recipe state
// when its prerequisites allow it.
func (g *RecipeUnlockGraph) Unlock(recipeID, sourceID string) (UnlockRecord, error) {
	return UnlockRecord{}, errNotImplemented
}

// Revoke removes one unlock grant of one source. A recipe with no remaining
// grants returns to the locked state.
func (g *RecipeUnlockGraph) Revoke(recipeID, sourceID string) error {
	return errNotImplemented
}

// State returns the current state of one recipe.
func (g *RecipeUnlockGraph) State(recipeID string) (RecipeState, error) {
	return RecipeState{}, errNotImplemented
}

// Craftable reports whether one recipe can be crafted right now.
func (g *RecipeUnlockGraph) Craftable(recipeID string) (bool, error) {
	return false, errNotImplemented
}

// Craft performs one craft of an unlocked and craftable recipe.
func (g *RecipeUnlockGraph) Craft(recipeID string) (CraftResult, error) {
	return CraftResult{}, errNotImplemented
}

// UnlockedRecipes returns the states of all recipes that are not locked, in
// registration order.
func (g *RecipeUnlockGraph) UnlockedRecipes() []RecipeState {
	return nil
}

// Stats reports recipe, unlock grant and craft totals.
func (g *RecipeUnlockGraph) Stats() RecipeGraphStats {
	return RecipeGraphStats{}
}

// Snapshot exports recipe definitions, grants, states, craft counters and the
// module clock.
func (g *RecipeUnlockGraph) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole graph state from a snapshot.
func (g *RecipeUnlockGraph) Restore(data []byte) error {
	return errNotImplemented
}
