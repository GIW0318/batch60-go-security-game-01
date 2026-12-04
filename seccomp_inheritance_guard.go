package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

// Errors reported while installing filters and moving them across fork and
// exec boundaries.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrProcessExists   = errors.New("process already exists")
	ErrProcessNotFound = errors.New("process not found")
	ErrProcessBudget   = errors.New("process budget exhausted")
	ErrFilterExists    = errors.New("filter already exists with another allow set")
	ErrFilterBudget    = errors.New("filter budget exhausted for the process")
	ErrFilterRelaxed   = errors.New("filter would relax the effective allow set")
	ErrBadSnapshot     = errors.New("malformed seccomp snapshot")
)

// SeccompConfig carries hard bounds on processes and filters per process.
// A non-positive bound means the corresponding limit is unlimited.
type SeccompConfig struct {
	MaxFiltersPerProcess int
	MaxProcesses         int
}

// FilterView is one immutable filter in a process chain.
type FilterView struct {
	ID      string
	Allowed []string
}

// ProcessView reports one process image and its filter count.
type ProcessView struct {
	ID         string
	Image      string
	Generation int
	Filters    int
}

// SeccompStats reports current occupancy and cumulative work counters.
type SeccompStats struct {
	Processes       int
	Filters         int
	Forks           int
	Execs           int
	Kills           int
	RelaxRejections int
}

const (
	snapshotFormat  = "gsb/batch60-go-safety-sys-01/seccomp-inheritance-guard"
	snapshotVersion = 1
)

// filterDef is a global filter definition. Its allowed list is normalized
// (trimmed, lower-cased, de-duplicated and sorted). An empty list is a
// deny-all filter.
type filterDef struct {
	allowed []string
}

// processNode is one live process. Chain stores filter IDs from oldest to
// newest and always references definitions in guard.filters.
type processNode struct {
	image      string
	generation int
	parentID   string
	chain      []string
	children   map[string]struct{}
}

// SeccompInheritanceGuard owns immutable filters, the process tree and the
// effective allow set derived from each chain. Every public operation is
// serialized by mu so check-then-act sequences (existence, budgets,
// relaxation gates) and multi-step commits are atomic.
type SeccompInheritanceGuard struct {
	cfg       SeccompConfig
	mu        sync.Mutex
	filters   map[string]*filterDef
	processes map[string]*processNode

	forks           int
	execs           int
	kills           int
	relaxRejections int
}

// NewSeccompInheritanceGuard builds an empty guard with the given bounds.
func NewSeccompInheritanceGuard(cfg SeccompConfig) *SeccompInheritanceGuard {
	return &SeccompInheritanceGuard{
		cfg:       cfg,
		filters:   make(map[string]*filterDef),
		processes: make(map[string]*processNode),
	}
}

// Config returns the bounds the guard was built with.
func (g *SeccompInheritanceGuard) Config() SeccompConfig {
	return g.cfg
}

// normalizeAllowList validates a syscall allow list and returns its
// canonical form: each entry trimmed and lower-cased, blank entries
// rejected, duplicates removed and the result sorted.
func normalizeAllowList(in []string) ([]string, error) {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		name := strings.ToLower(strings.TrimSpace(raw))
		if name == "" {
			return nil, ErrInvalidRequest
		}
		if _, duplicate := seen[name]; duplicate {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	sort.Strings(out)
	return out, nil
}

func sameAllowSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func chainContains(chain []string, filterID string) bool {
	for _, id := range chain {
		if id == filterID {
			return true
		}
	}
	return false
}

// effectiveAllowSet computes the intersection of every filter allow set on
// the chain. A nil result means the chain has no filters and therefore
// imposes no restriction. A non-nil empty set means every syscall is denied.
func effectiveAllowSet(p *processNode, defs map[string]*filterDef) map[string]struct{} {
	if len(p.chain) == 0 {
		return nil
	}
	effective := make(map[string]struct{})
	first := true
	for _, filterID := range p.chain {
		def := defs[filterID]
		if def == nil {
			// The state invariants guarantee a definition exists; fail
			// closed if a snapshot or internal bug ever breaks them.
			return map[string]struct{}{}
		}
		current := make(map[string]struct{}, len(def.allowed))
		for _, name := range def.allowed {
			current[name] = struct{}{}
		}
		if first {
			effective = current
			first = false
		} else {
			for name := range effective {
				if _, kept := current[name]; !kept {
					delete(effective, name)
				}
			}
		}
		if len(effective) == 0 {
			return effective
		}
	}
	return effective
}

// subsetOfEffective reports whether every candidate syscall is present in
// the current effective set. A nil effective set means unrestricted.
func subsetOfEffective(candidate []string, effective map[string]struct{}) bool {
	if effective == nil {
		return true
	}
	for _, name := range candidate {
		if _, allowed := effective[name]; !allowed {
			return false
		}
	}
	return true
}

// resolveFilterLocked applies the filter identity rules: a non-blank ID and
// a valid normalized allow list. It returns the existing definition when
// the ID is already registered with the same allow set, or nil when the ID
// is free. The caller holds g.mu.
func (g *SeccompInheritanceGuard) resolveFilterLocked(filterID string, allowed []string) (*filterDef, []string, error) {
	if strings.TrimSpace(filterID) == "" {
		return nil, nil, ErrInvalidRequest
	}
	canonical, err := normalizeAllowList(allowed)
	if err != nil {
		return nil, nil, err
	}
	if existing, ok := g.filters[filterID]; ok {
		if !sameAllowSet(existing.allowed, canonical) {
			return nil, nil, ErrFilterExists
		}
		return existing, canonical, nil
	}
	return nil, canonical, nil
}

// CreateProcess creates one process image without any filter.
func (g *SeccompInheritanceGuard) CreateProcess(processID, image string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if strings.TrimSpace(processID) == "" || strings.TrimSpace(image) == "" {
		return ErrInvalidRequest
	}
	if _, exists := g.processes[processID]; exists {
		return ErrProcessExists
	}
	if g.cfg.MaxProcesses > 0 && len(g.processes) >= g.cfg.MaxProcesses {
		return ErrProcessBudget
	}
	g.processes[processID] = &processNode{
		image:    image,
		chain:    []string{},
		children: make(map[string]struct{}),
	}
	return nil
}

// Install attaches one filter definition to a process.
func (g *SeccompInheritanceGuard) Install(processID, filterID string, allowed []string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	p, ok := g.processes[processID]
	if !ok {
		return ErrProcessNotFound
	}
	def, canonical, err := g.resolveFilterLocked(filterID, allowed)
	if err != nil {
		return err
	}

	alreadyMounted := chainContains(p.chain, filterID)
	if !alreadyMounted && g.cfg.MaxFiltersPerProcess > 0 && len(p.chain) >= g.cfg.MaxFiltersPerProcess {
		return ErrFilterBudget
	}

	if def == nil {
		g.filters[filterID] = &filterDef{allowed: canonical}
	}
	if !alreadyMounted {
		p.chain = append(p.chain, filterID)
	}
	return nil
}

// Fork creates a child that inherits the parent image and filter chain.
func (g *SeccompInheritanceGuard) Fork(parentID, childID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	parent, ok := g.processes[parentID]
	if !ok {
		return ErrProcessNotFound
	}
	if strings.TrimSpace(childID) == "" {
		return ErrInvalidRequest
	}
	if _, exists := g.processes[childID]; exists {
		return ErrProcessExists
	}
	if g.cfg.MaxProcesses > 0 && len(g.processes) >= g.cfg.MaxProcesses {
		return ErrProcessBudget
	}

	chain := make([]string, len(parent.chain))
	copy(chain, parent.chain)
	g.processes[childID] = &processNode{
		image:      parent.image,
		generation: 0,
		parentID:   parentID,
		chain:      chain,
		children:   make(map[string]struct{}),
	}
	parent.children[childID] = struct{}{}
	g.forks++
	return nil
}

// Exec starts a new image generation and may attach one additional
// filter. A filter that would widen the current effective set is rejected
// before any state change.
func (g *SeccompInheritanceGuard) Exec(processID, image, addFilterID string, allowed []string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	p, ok := g.processes[processID]
	if !ok {
		return ErrProcessNotFound
	}
	if strings.TrimSpace(image) == "" {
		return ErrInvalidRequest
	}
	if addFilterID == "" {
		if len(allowed) != 0 {
			return ErrInvalidRequest
		}
		p.image = image
		p.generation++
		g.execs++
		return nil
	}

	def, canonical, err := g.resolveFilterLocked(addFilterID, allowed)
	if err != nil {
		return err
	}

	effective := effectiveAllowSet(p, g.filters)
	if !subsetOfEffective(canonical, effective) {
		g.relaxRejections++
		return ErrFilterRelaxed
	}

	alreadyMounted := chainContains(p.chain, addFilterID)
	if !alreadyMounted && g.cfg.MaxFiltersPerProcess > 0 && len(p.chain) >= g.cfg.MaxFiltersPerProcess {
		return ErrFilterBudget
	}

	if def == nil {
		g.filters[addFilterID] = &filterDef{allowed: canonical}
	}
	if !alreadyMounted {
		p.chain = append(p.chain, addFilterID)
	}
	p.image = image
	p.generation++
	g.execs++
	return nil
}

// Allowed reports whether every filter in the process chain allows the
// syscall; a process without filters is unrestricted.
func (g *SeccompInheritanceGuard) Allowed(processID, syscallName string) (bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	p, ok := g.processes[processID]
	if !ok {
		return false, ErrProcessNotFound
	}
	name := strings.ToLower(strings.TrimSpace(syscallName))
	if name == "" {
		return false, ErrInvalidRequest
	}
	effective := effectiveAllowSet(p, g.filters)
	if effective == nil {
		return true, nil
	}
	_, allowed := effective[name]
	return allowed, nil
}

// FilterChain returns the process filters from oldest to newest. The
// returned allow lists are independent copies.
func (g *SeccompInheritanceGuard) FilterChain(processID string) ([]FilterView, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	p, ok := g.processes[processID]
	if !ok {
		return nil, ErrProcessNotFound
	}
	views := make([]FilterView, 0, len(p.chain))
	for _, filterID := range p.chain {
		allowed := []string{}
		if def := g.filters[filterID]; def != nil {
			allowed = append(allowed, def.allowed...)
		}
		views = append(views, FilterView{ID: filterID, Allowed: allowed})
	}
	return views, nil
}

// Process returns one process view.
func (g *SeccompInheritanceGuard) Process(processID string) (ProcessView, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	p, ok := g.processes[processID]
	if !ok {
		return ProcessView{}, false
	}
	return ProcessView{
		ID:         processID,
		Image:      p.image,
		Generation: p.generation,
		Filters:    len(p.chain),
	}, true
}

// Kill removes one process and all of its descendants.
func (g *SeccompInheritanceGuard) Kill(processID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if _, ok := g.processes[processID]; !ok {
		return ErrProcessNotFound
	}

	removed := make(map[string]struct{})
	stack := []string{processID}
	for len(stack) > 0 {
		id := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if _, seen := removed[id]; seen {
			continue
		}
		p := g.processes[id]
		if p == nil {
			continue
		}
		removed[id] = struct{}{}
		for childID := range p.children {
			if _, exists := g.processes[childID]; exists {
				stack = append(stack, childID)
			}
		}
	}

	for id := range removed {
		p := g.processes[id]
		if p != nil && p.parentID != "" {
			if parent := g.processes[p.parentID]; parent != nil {
				delete(parent.children, id)
			}
		}
		delete(g.processes, id)
	}
	g.kills += len(removed)
	return nil
}

// Stats reports processes, filters and cumulative counters.
func (g *SeccompInheritanceGuard) Stats() SeccompStats {
	g.mu.Lock()
	defer g.mu.Unlock()

	return SeccompStats{
		Processes:       len(g.processes),
		Filters:         len(g.filters),
		Forks:           g.forks,
		Execs:           g.execs,
		Kills:           g.kills,
		RelaxRejections: g.relaxRejections,
	}
}

type snapshotFilter struct {
	ID      string   `json:"id"`
	Allowed []string `json:"allowed"`
}

type snapshotProcess struct {
	ID         string   `json:"id"`
	Image      string   `json:"image"`
	Generation int      `json:"generation"`
	ParentID   string   `json:"parent_id,omitempty"`
	Chain      []string `json:"chain"`
}

type snapshotCounters struct {
	Forks           int `json:"forks"`
	Execs           int `json:"execs"`
	Kills           int `json:"kills"`
	RelaxRejections int `json:"relax_rejections"`
}

type snapshotDocument struct {
	Format    string            `json:"format"`
	Version   int               `json:"version"`
	Config    SeccompConfig     `json:"config"`
	Filters   []snapshotFilter  `json:"filters"`
	Processes []snapshotProcess `json:"processes"`
	Counters  snapshotCounters  `json:"counters"`
}

// Snapshot exports filters, the process tree, generations and counters.
func (g *SeccompInheritanceGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	doc := snapshotDocument{
		Format:    snapshotFormat,
		Version:   snapshotVersion,
		Config:    g.cfg,
		Filters:   make([]snapshotFilter, 0, len(g.filters)),
		Processes: make([]snapshotProcess, 0, len(g.processes)),
		Counters: snapshotCounters{
			Forks:           g.forks,
			Execs:           g.execs,
			Kills:           g.kills,
			RelaxRejections: g.relaxRejections,
		},
	}

	filterIDs := make([]string, 0, len(g.filters))
	for id := range g.filters {
		filterIDs = append(filterIDs, id)
	}
	sort.Strings(filterIDs)
	for _, id := range filterIDs {
		def := g.filters[id]
		doc.Filters = append(doc.Filters, snapshotFilter{
			ID:      id,
			Allowed: append([]string{}, def.allowed...),
		})
	}

	processIDs := make([]string, 0, len(g.processes))
	for id := range g.processes {
		processIDs = append(processIDs, id)
	}
	sort.Strings(processIDs)
	for _, id := range processIDs {
		p := g.processes[id]
		doc.Processes = append(doc.Processes, snapshotProcess{
			ID:         id,
			Image:      p.image,
			Generation: p.generation,
			ParentID:   p.parentID,
			Chain:      append([]string{}, p.chain...),
		})
	}

	return json.Marshal(doc)
}

// Restore replaces the whole guard state from a snapshot. Any empty or
// unrecognized payload returns ErrBadSnapshot and leaves the current state
// untouched.
func (g *SeccompInheritanceGuard) Restore(data []byte) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var doc snapshotDocument
	if err := json.Unmarshal(data, &doc); err != nil {
		return ErrBadSnapshot
	}
	if doc.Format != snapshotFormat || doc.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if doc.Counters.Forks < 0 || doc.Counters.Execs < 0 ||
		doc.Counters.Kills < 0 || doc.Counters.RelaxRejections < 0 {
		return ErrBadSnapshot
	}

	newFilters := make(map[string]*filterDef, len(doc.Filters))
	for _, entry := range doc.Filters {
		if strings.TrimSpace(entry.ID) == "" {
			return ErrBadSnapshot
		}
		canonical, err := normalizeAllowList(entry.Allowed)
		if err != nil {
			return ErrBadSnapshot
		}
		if _, duplicate := newFilters[entry.ID]; duplicate {
			return ErrBadSnapshot
		}
		newFilters[entry.ID] = &filterDef{allowed: canonical}
	}

	newProcesses := make(map[string]*processNode, len(doc.Processes))
	for _, entry := range doc.Processes {
		if strings.TrimSpace(entry.ID) == "" || strings.TrimSpace(entry.Image) == "" {
			return ErrBadSnapshot
		}
		if entry.Generation < 0 {
			return ErrBadSnapshot
		}
		if _, duplicate := newProcesses[entry.ID]; duplicate {
			return ErrBadSnapshot
		}
		chain := make([]string, len(entry.Chain))
		copy(chain, entry.Chain)
		for _, filterID := range chain {
			if _, ok := newFilters[filterID]; !ok {
				return ErrBadSnapshot
			}
		}
		newProcesses[entry.ID] = &processNode{
			image:      entry.Image,
			generation: entry.Generation,
			parentID:   entry.ParentID,
			chain:      chain,
			children:   make(map[string]struct{}),
		}
	}

	for id, p := range newProcesses {
		if p.parentID == "" {
			continue
		}
		parent, ok := newProcesses[p.parentID]
		if !ok {
			return ErrBadSnapshot
		}
		parent.children[id] = struct{}{}
	}

	// Every parent chain must terminate at a root and contain no cycle.
	for id := range newProcesses {
		visited := make(map[string]struct{})
		current := id
		for current != "" {
			if _, seen := visited[current]; seen {
				return ErrBadSnapshot
			}
			visited[current] = struct{}{}
			p, ok := newProcesses[current]
			if !ok {
				return ErrBadSnapshot
			}
			current = p.parentID
		}
	}

	g.filters = newFilters
	g.processes = newProcesses
	g.forks = doc.Counters.Forks
	g.execs = doc.Counters.Execs
	g.kills = doc.Counters.Kills
	g.relaxRejections = doc.Counters.RelaxRejections
	return nil
}
