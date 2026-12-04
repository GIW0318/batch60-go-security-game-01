package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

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

const recipeSnapshotVersion = 1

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

type recipeRecord struct {
	id            string
	prerequisites []string
	status        string
	sources       []string
	grants        map[string]UnlockRecord
	craftCount    int
	unlockedAt    time.Time
}

type recipeSnapshot struct {
	ID            string         `json:"id"`
	Prerequisites []string       `json:"prerequisites"`
	Status        string         `json:"status"`
	Sources       []string       `json:"sources"`
	Grants        []UnlockRecord `json:"grants"`
	CraftCount    int            `json:"craftCount"`
	UnlockedAt    time.Time      `json:"unlockedAt"`
}

type recipeSnapshotFile struct {
	Version int               `json:"version"`
	Config  RecipeGraphConfig `json:"config"`
	Now     time.Time         `json:"now"`
	Recipes []recipeSnapshot  `json:"recipes"`
}

type cycleIndex struct {
	byRecipe map[string][]string
	groups   [][]string
}

type dfsFrame struct {
	id  string
	pos int
}

// RecipeUnlockGraph owns recipe definitions, unlock grants, recipe states and
// craft counters.
type RecipeUnlockGraph struct {
	cfg     RecipeGraphConfig
	now     time.Time
	mu      sync.Mutex
	order   []string
	recipes map[string]*recipeRecord
}

// NewRecipeUnlockGraph builds an empty recipe graph with the given bounds.
func NewRecipeUnlockGraph(cfg RecipeGraphConfig) *RecipeUnlockGraph {
	return &RecipeUnlockGraph{
		cfg:     cfg,
		recipes: make(map[string]*recipeRecord),
	}
}

// Config returns the bounds the graph was built with.
func (g *RecipeUnlockGraph) Config() RecipeGraphConfig {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.cfg
}

// SetNow moves the module clock used for unlock and craft records.
func (g *RecipeUnlockGraph) SetNow(now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.now = now
}

func validIdentifier(value string) bool {
	return strings.TrimSpace(value) != ""
}

func cloneStrings(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	cloned := make([]string, len(values))
	copy(cloned, values)
	return cloned
}

func cloneUnlockRecord(record UnlockRecord) UnlockRecord {
	record.Group = cloneStrings(record.Group)
	return record
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

// RegisterRecipe adds one recipe and its direct prerequisites. Prerequisites
// may reference recipes that are registered later.
func (g *RecipeUnlockGraph) RegisterRecipe(spec RecipeSpec) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if !validIdentifier(spec.RecipeID) {
		return ErrInvalidRequest
	}

	prerequisites := make([]string, 0, len(spec.Prerequisites))
	seenPrerequisites := make(map[string]struct{}, len(spec.Prerequisites))
	for _, prerequisite := range spec.Prerequisites {
		if !validIdentifier(prerequisite) || prerequisite == spec.RecipeID {
			return ErrInvalidRequest
		}
		if _, exists := seenPrerequisites[prerequisite]; exists {
			return ErrInvalidRequest
		}
		seenPrerequisites[prerequisite] = struct{}{}
		prerequisites = append(prerequisites, prerequisite)
	}

	if _, exists := g.recipes[spec.RecipeID]; exists {
		return ErrRecipeExists
	}
	if g.cfg.MaxRecipes > 0 && len(g.order) >= g.cfg.MaxRecipes {
		return ErrLimitExceeded
	}

	g.recipes[spec.RecipeID] = &recipeRecord{
		id:            spec.RecipeID,
		prerequisites: prerequisites,
		status:        RecipeLocked,
		grants:        make(map[string]UnlockRecord),
	}
	g.order = append(g.order, spec.RecipeID)
	return nil
}

func (r *recipeRecord) stateView() RecipeState {
	return RecipeState{
		RecipeID:      r.id,
		Status:        r.status,
		Prerequisites: cloneStrings(r.prerequisites),
		Sources:       cloneStrings(r.sources),
		CraftCount:    r.craftCount,
		UnlockedAt:    r.unlockedAt,
	}
}

// State returns the current state of one recipe.
func (g *RecipeUnlockGraph) State(recipeID string) (RecipeState, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	recipe, exists := g.recipes[recipeID]
	if !exists {
		return RecipeState{}, ErrRecipeUnknown
	}
	return recipe.stateView(), nil
}

// Craftable reports whether one recipe can be crafted right now.
func (g *RecipeUnlockGraph) Craftable(recipeID string) (bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	recipe, exists := g.recipes[recipeID]
	if !exists {
		return false, ErrRecipeUnknown
	}
	return recipe.status == RecipeCraftable, nil
}

// UnlockedRecipes returns the states of all recipes that are not locked, in
// registration order.
func (g *RecipeUnlockGraph) UnlockedRecipes() []RecipeState {
	g.mu.Lock()
	defer g.mu.Unlock()

	states := make([]RecipeState, 0, len(g.order))
	for _, recipeID := range g.order {
		recipe := g.recipes[recipeID]
		if recipe.status != RecipeLocked {
			states = append(states, recipe.stateView())
		}
	}
	return states
}

// Stats reports recipe, unlock grant and craft totals.
func (g *RecipeUnlockGraph) Stats() RecipeGraphStats {
	g.mu.Lock()
	defer g.mu.Unlock()

	stats := RecipeGraphStats{Recipes: len(g.order)}
	for _, recipeID := range g.order {
		recipe := g.recipes[recipeID]
		if recipe.status != RecipeLocked {
			stats.Unlocked++
		}
		if recipe.status == RecipeCraftable {
			stats.Craftable++
		}
		stats.Grants += len(recipe.sources)
		stats.Crafts += recipe.craftCount
	}
	return stats
}

func (g *RecipeUnlockGraph) buildCycleIndexLocked() cycleIndex {
	registrationIndex := make(map[string]int, len(g.order))
	for index, recipeID := range g.order {
		registrationIndex[recipeID] = index
	}

	adjacency := make(map[string][]string, len(g.order))
	reverse := make(map[string][]string, len(g.order))
	for _, recipeID := range g.order {
		recipe := g.recipes[recipeID]
		for _, prerequisite := range recipe.prerequisites {
			if _, exists := g.recipes[prerequisite]; !exists {
				continue
			}
			adjacency[recipeID] = append(adjacency[recipeID], prerequisite)
			reverse[prerequisite] = append(reverse[prerequisite], recipeID)
		}
	}

	visited := make(map[string]bool, len(g.order))
	finishOrder := make([]string, 0, len(g.order))
	for _, start := range g.order {
		if visited[start] {
			continue
		}
		visited[start] = true
		stack := []dfsFrame{{id: start}}
		for len(stack) > 0 {
			frame := &stack[len(stack)-1]
			if frame.pos < len(adjacency[frame.id]) {
				next := adjacency[frame.id][frame.pos]
				frame.pos++
				if !visited[next] {
					visited[next] = true
					stack = append(stack, dfsFrame{id: next})
				}
			} else {
				finishOrder = append(finishOrder, frame.id)
				stack = stack[:len(stack)-1]
			}
		}
	}

	assignedGroup := make(map[string]int, len(g.order))
	groups := make([][]string, 0)
	for index := len(finishOrder) - 1; index >= 0; index-- {
		start := finishOrder[index]
		if _, assigned := assignedGroup[start]; assigned {
			continue
		}
		groupID := len(groups)
		members := make([]string, 0)
		stack := []string{start}
		assignedGroup[start] = groupID
		for len(stack) > 0 {
			recipeID := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			members = append(members, recipeID)
			for _, dependent := range reverse[recipeID] {
				if _, assigned := assignedGroup[dependent]; !assigned {
					assignedGroup[dependent] = groupID
					stack = append(stack, dependent)
				}
			}
		}
		sort.Slice(members, func(left, right int) bool {
			return registrationIndex[members[left]] < registrationIndex[members[right]]
		})
		groups = append(groups, members)
	}

	byRecipe := make(map[string][]string)
	for _, group := range groups {
		if len(group) > 1 {
			for _, recipeID := range group {
				byRecipe[recipeID] = group
			}
		}
	}
	return cycleIndex{byRecipe: byRecipe, groups: groups}
}

func (g *RecipeUnlockGraph) prerequisiteCraftableLocked(prerequisiteID string) bool {
	prerequisite, exists := g.recipes[prerequisiteID]
	return exists && prerequisite.status == RecipeCraftable
}

func (g *RecipeUnlockGraph) allPrerequisitesCraftableLocked(recipe *recipeRecord) bool {
	for _, prerequisiteID := range recipe.prerequisites {
		if !g.prerequisiteCraftableLocked(prerequisiteID) {
			return false
		}
	}
	return true
}

func (g *RecipeUnlockGraph) cycleGroupReadyLocked(group []string) bool {
	for _, recipeID := range group {
		recipe := g.recipes[recipeID]
		if len(recipe.sources) == 0 {
			return false
		}
		for _, prerequisiteID := range recipe.prerequisites {
			if containsString(group, prerequisiteID) {
				continue
			}
			if !g.prerequisiteCraftableLocked(prerequisiteID) {
				return false
			}
		}
	}
	return true
}

func (g *RecipeUnlockGraph) unlockPrerequisitesReadyLocked(recipe *recipeRecord, index cycleIndex) bool {
	group := index.byRecipe[recipe.id]
	for _, prerequisiteID := range recipe.prerequisites {
		if group != nil && containsString(group, prerequisiteID) {
			continue
		}
		prerequisite, exists := g.recipes[prerequisiteID]
		if !exists {
			return false
		}
		if prerequisite.status != RecipeUnlocked && prerequisite.status != RecipeCraftable {
			return false
		}
	}
	return true
}

func (g *RecipeUnlockGraph) reconcileLocked(index cycleIndex) {
	for _, recipeID := range g.order {
		recipe := g.recipes[recipeID]
		if len(recipe.sources) == 0 {
			recipe.status = RecipeLocked
			recipe.unlockedAt = time.Time{}
			continue
		}
		recipe.status = RecipeUnlocked
	}

	for {
		changed := false
		for _, recipeID := range g.order {
			recipe := g.recipes[recipeID]
			if len(recipe.sources) == 0 {
				continue
			}
			if _, inCycleGroup := index.byRecipe[recipeID]; inCycleGroup {
				continue
			}
			if recipe.status != RecipeCraftable && g.allPrerequisitesCraftableLocked(recipe) {
				recipe.status = RecipeCraftable
				changed = true
			}
		}

		for _, group := range index.groups {
			if len(group) < 2 || !g.cycleGroupReadyLocked(group) {
				continue
			}
			for _, recipeID := range group {
				recipe := g.recipes[recipeID]
				if recipe.status != RecipeCraftable {
					recipe.status = RecipeCraftable
					changed = true
				}
			}
		}

		if !changed {
			break
		}
	}
}

func storeGrantLocked(recipe *recipeRecord, record UnlockRecord) {
	if _, exists := recipe.grants[record.SourceID]; exists {
		return
	}
	recipe.grants[record.SourceID] = record
	recipe.sources = append(recipe.sources, record.SourceID)
	if recipe.unlockedAt.IsZero() {
		recipe.unlockedAt = record.CreatedAt
	}
}

// Unlock records one unlock grant from one source and advances the recipe state
// when its prerequisites allow it.
func (g *RecipeUnlockGraph) Unlock(recipeID, sourceID string) (UnlockRecord, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if !validIdentifier(recipeID) || !validIdentifier(sourceID) {
		return UnlockRecord{}, ErrInvalidRequest
	}
	recipe, exists := g.recipes[recipeID]
	if !exists {
		return UnlockRecord{}, ErrRecipeUnknown
	}
	if existing, exists := recipe.grants[sourceID]; exists {
		return cloneUnlockRecord(existing), nil
	}

	for _, prerequisiteID := range recipe.prerequisites {
		if _, exists := g.recipes[prerequisiteID]; !exists {
			return UnlockRecord{}, ErrRecipeUnknown
		}
	}

	index := g.buildCycleIndexLocked()
	if !g.unlockPrerequisitesReadyLocked(recipe, index) {
		return UnlockRecord{}, ErrPrerequisiteLocked
	}

	group := index.byRecipe[recipeID]
	createdAt := g.now
	record := UnlockRecord{
		RecipeID:  recipeID,
		SourceID:  sourceID,
		Group:     cloneStrings(group),
		CreatedAt: createdAt,
	}
	storeGrantLocked(recipe, record)

	if len(group) > 1 {
		for _, memberID := range group {
			if memberID == recipeID {
				continue
			}
			member := g.recipes[memberID]
			memberRecord := UnlockRecord{
				RecipeID:  memberID,
				SourceID:  sourceID,
				Group:     cloneStrings(group),
				CreatedAt: createdAt,
			}
			storeGrantLocked(member, memberRecord)
		}
	}

	g.reconcileLocked(index)
	return cloneUnlockRecord(recipe.grants[sourceID]), nil
}

// Revoke removes one unlock grant of one source. A recipe with no remaining
// grants returns to the locked state.
func (g *RecipeUnlockGraph) Revoke(recipeID, sourceID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if !validIdentifier(recipeID) || !validIdentifier(sourceID) {
		return ErrInvalidRequest
	}
	recipe, exists := g.recipes[recipeID]
	if !exists {
		return ErrRecipeUnknown
	}
	if _, exists := recipe.grants[sourceID]; !exists {
		return ErrSourceUnknown
	}

	delete(recipe.grants, sourceID)
	for index, currentSource := range recipe.sources {
		if currentSource == sourceID {
			recipe.sources = append(recipe.sources[:index], recipe.sources[index+1:]...)
			break
		}
	}

	g.reconcileLocked(g.buildCycleIndexLocked())
	return nil
}

// Craft performs one craft of an unlocked and craftable recipe.
func (g *RecipeUnlockGraph) Craft(recipeID string) (CraftResult, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	recipe, exists := g.recipes[recipeID]
	if !exists {
		return CraftResult{}, ErrRecipeUnknown
	}
	if recipe.status != RecipeCraftable {
		return CraftResult{}, ErrRecipeLocked
	}
	if g.cfg.MaxCraftsPerRecipe > 0 && recipe.craftCount >= g.cfg.MaxCraftsPerRecipe {
		return CraftResult{}, ErrCraftBudget
	}

	recipe.craftCount++
	remaining := -1
	if g.cfg.MaxCraftsPerRecipe > 0 {
		remaining = g.cfg.MaxCraftsPerRecipe - recipe.craftCount
	}
	return CraftResult{
		RecipeID:  recipeID,
		Crafted:   recipe.craftCount,
		Remaining: remaining,
		CraftedAt: g.now,
	}, nil
}

// Snapshot exports recipe definitions, grants, states, craft counters and the
// module clock.
func (g *RecipeUnlockGraph) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	snapshot := recipeSnapshotFile{
		Version: recipeSnapshotVersion,
		Config:  g.cfg,
		Now:     g.now,
		Recipes: make([]recipeSnapshot, 0, len(g.order)),
	}
	for _, recipeID := range g.order {
		recipe := g.recipes[recipeID]
		dto := recipeSnapshot{
			ID:            recipe.id,
			Prerequisites: cloneStrings(recipe.prerequisites),
			Status:        recipe.status,
			Sources:       cloneStrings(recipe.sources),
			Grants:        make([]UnlockRecord, 0, len(recipe.sources)),
			CraftCount:    recipe.craftCount,
			UnlockedAt:    recipe.unlockedAt,
		}
		for _, sourceID := range recipe.sources {
			record := recipe.grants[sourceID]
			record.Group = cloneStrings(record.Group)
			dto.Grants = append(dto.Grants, record)
		}
		snapshot.Recipes = append(snapshot.Recipes, dto)
	}

	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, ErrBadSnapshot
	}
	return data, nil
}

func decodeRecipeSnapshot(data []byte) (*recipeSnapshotFile, error) {
	if len(data) == 0 {
		return nil, ErrBadSnapshot
	}

	var snapshot recipeSnapshotFile
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return nil, ErrBadSnapshot
	}
	if snapshot.Version != recipeSnapshotVersion || snapshot.Recipes == nil {
		return nil, ErrBadSnapshot
	}
	if snapshot.Config.MaxRecipes > 0 && len(snapshot.Recipes) > snapshot.Config.MaxRecipes {
		return nil, ErrBadSnapshot
	}

	recipeIDs := make(map[string]struct{}, len(snapshot.Recipes))
	for _, dto := range snapshot.Recipes {
		if !validIdentifier(dto.ID) {
			return nil, ErrBadSnapshot
		}
		if _, exists := recipeIDs[dto.ID]; exists {
			return nil, ErrBadSnapshot
		}
		recipeIDs[dto.ID] = struct{}{}

		prerequisiteIDs := make(map[string]struct{}, len(dto.Prerequisites))
		for _, prerequisiteID := range dto.Prerequisites {
			if !validIdentifier(prerequisiteID) || prerequisiteID == dto.ID {
				return nil, ErrBadSnapshot
			}
			if _, exists := prerequisiteIDs[prerequisiteID]; exists {
				return nil, ErrBadSnapshot
			}
			prerequisiteIDs[prerequisiteID] = struct{}{}
		}

		if dto.CraftCount < 0 {
			return nil, ErrBadSnapshot
		}
		if snapshot.Config.MaxCraftsPerRecipe > 0 && dto.CraftCount > snapshot.Config.MaxCraftsPerRecipe {
			return nil, ErrBadSnapshot
		}
		switch dto.Status {
		case RecipeLocked, RecipeUnlocked, RecipeCraftable:
		default:
			return nil, ErrBadSnapshot
		}
		if len(dto.Sources) != len(dto.Grants) {
			return nil, ErrBadSnapshot
		}

		sourceIDs := make(map[string]struct{}, len(dto.Sources))
		for index, sourceID := range dto.Sources {
			if !validIdentifier(sourceID) {
				return nil, ErrBadSnapshot
			}
			if _, exists := sourceIDs[sourceID]; exists {
				return nil, ErrBadSnapshot
			}
			sourceIDs[sourceID] = struct{}{}

			record := dto.Grants[index]
			if record.RecipeID != dto.ID || record.SourceID != sourceID {
				return nil, ErrBadSnapshot
			}
		}
	}

	return &snapshot, nil
}

// Restore replaces the whole graph state from a snapshot.
func (g *RecipeUnlockGraph) Restore(data []byte) error {
	snapshot, err := decodeRecipeSnapshot(data)
	if err != nil {
		return err
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	g.cfg = snapshot.Config
	if g.now.IsZero() {
		g.now = snapshot.Now
	}
	g.order = make([]string, 0, len(snapshot.Recipes))
	g.recipes = make(map[string]*recipeRecord, len(snapshot.Recipes))

	for _, dto := range snapshot.Recipes {
		recipe := &recipeRecord{
			id:            dto.ID,
			prerequisites: cloneStrings(dto.Prerequisites),
			status:        dto.Status,
			sources:       cloneStrings(dto.Sources),
			grants:        make(map[string]UnlockRecord, len(dto.Grants)),
			craftCount:    dto.CraftCount,
			unlockedAt:    dto.UnlockedAt,
		}
		for _, record := range dto.Grants {
			record.Group = cloneStrings(record.Group)
			recipe.grants[record.SourceID] = record
		}
		g.recipes[dto.ID] = recipe
		g.order = append(g.order, dto.ID)
	}

	g.reconcileLocked(g.buildCycleIndexLocked())
	return nil
}
