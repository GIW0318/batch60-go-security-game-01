package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

// Errors reported while registering namespaces and processes, applying and
// revoking visibility policies, and resolving process visibility.
var (
	ErrInvalidRequest    = errors.New("invalid request")
	ErrNamespaceExists   = errors.New("namespace already exists")
	ErrNamespaceNotFound = errors.New("namespace not found")
	ErrProcessExists     = errors.New("process already exists")
	ErrProcessNotFound   = errors.New("process not found")
	ErrPolicyNotApplied  = errors.New("policy not applied")
	ErrBadSnapshot       = errors.New("malformed visibility snapshot")
)

// Policy states reported by VisibilityPolicy.
const (
	PolicyApplied = "applied"
	PolicyRevoked = "revoked"
)

const snapshotVersion = 1

// VisibilityPolicy is one namespace visibility policy.
type VisibilityPolicy struct {
	Namespace  string
	State      string
	Generation int
	AllowUsers []string
}

// ProcessInfo is one process as exposed to an authorised requester.
type ProcessInfo struct {
	PID       int
	Namespace string
	Owner     string
	Name      string
}

// VisibilityStats reports the namespace, process and policy occupancy plus
// visibility check counters.
type VisibilityStats struct {
	Namespaces      int
	Processes       int
	AppliedPolicies int
	Checks          int
	Hits            int
}

type policyState struct {
	state      string
	generation int
	allowUsers []string
}

type namespaceState struct {
	policy *policyState
}

type snapshotPolicy struct {
	Namespace  string   `json:"namespace"`
	State      string   `json:"state"`
	Generation int      `json:"generation"`
	AllowUsers []string `json:"allowUsers"`
}

type visibilitySnapshot struct {
	Version    int              `json:"version"`
	Namespaces []string         `json:"namespaces"`
	Processes  []ProcessInfo    `json:"processes"`
	Policies   []snapshotPolicy `json:"policies"`
	Checks     int              `json:"checks"`
	Hits       int              `json:"hits"`
}

// ProcVisibilityGuard owns namespaces, processes and the visibility policies
// applied to them.
type ProcVisibilityGuard struct {
	mu sync.Mutex

	namespaces map[string]*namespaceState
	processes  map[int]ProcessInfo
	checks     int
	hits       int
}

// NewProcVisibilityGuard builds an empty visibility guard.
func NewProcVisibilityGuard() *ProcVisibilityGuard {
	return &ProcVisibilityGuard{
		namespaces: make(map[string]*namespaceState),
		processes:  make(map[int]ProcessInfo),
	}
}

// RegisterNamespace registers one namespace identifier.
func (g *ProcVisibilityGuard) RegisterNamespace(ns string) error {
	ns = strings.TrimSpace(ns)
	if ns == "" {
		return ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureMapsLocked()
	if _, exists := g.namespaces[ns]; exists {
		return ErrNamespaceExists
	}
	g.namespaces[ns] = &namespaceState{}
	return nil
}

// AddProcess registers one process in an existing namespace.
func (g *ProcVisibilityGuard) AddProcess(pid int, namespace, owner, name string) error {
	if pid <= 0 {
		return ErrInvalidRequest
	}
	namespace = strings.TrimSpace(namespace)
	if namespace == "" {
		return ErrInvalidRequest
	}

	owner = strings.TrimSpace(owner)
	name = strings.TrimSpace(name)

	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureMapsLocked()
	if _, exists := g.namespaces[namespace]; !exists {
		return ErrNamespaceNotFound
	}
	if owner == "" || name == "" {
		return ErrInvalidRequest
	}
	if _, exists := g.processes[pid]; exists {
		return ErrProcessExists
	}
	g.processes[pid] = ProcessInfo{
		PID:       pid,
		Namespace: namespace,
		Owner:     owner,
		Name:      name,
	}
	return nil
}

// RemoveProcess removes one process from the table.
func (g *ProcVisibilityGuard) RemoveProcess(pid int) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureMapsLocked()
	if _, exists := g.processes[pid]; !exists {
		return ErrProcessNotFound
	}
	delete(g.processes, pid)
	return nil
}

// ApplyPolicy applies a visibility policy to one namespace and returns the new
// generation.
func (g *ProcVisibilityGuard) ApplyPolicy(namespace string, allowUsers []string) (int, error) {
	namespace = strings.TrimSpace(namespace)
	users, err := normalizeAllowUsers(allowUsers)
	if err != nil {
		return 0, err
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureMapsLocked()
	ns, exists := g.namespaces[namespace]
	if !exists {
		return 0, ErrNamespaceNotFound
	}

	generation := 1
	if ns.policy != nil {
		generation = ns.policy.generation + 1
	}
	ns.policy = &policyState{
		state:      PolicyApplied,
		generation: generation,
		allowUsers: users,
	}
	return generation, nil
}

// RevokePolicy revokes the visibility policy of one namespace.
func (g *ProcVisibilityGuard) RevokePolicy(namespace string) error {
	namespace = strings.TrimSpace(namespace)

	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureMapsLocked()
	ns, exists := g.namespaces[namespace]
	if !exists {
		return ErrNamespaceNotFound
	}
	if ns.policy == nil {
		return ErrPolicyNotApplied
	}
	if ns.policy.state == PolicyRevoked {
		return nil
	}
	ns.policy.state = PolicyRevoked
	return nil
}

// Policy returns one visibility policy by namespace.
func (g *ProcVisibilityGuard) Policy(namespace string) (VisibilityPolicy, bool) {
	namespace = strings.TrimSpace(namespace)

	g.mu.Lock()
	defer g.mu.Unlock()
	ns, exists := g.namespaces[namespace]
	if !exists || ns.policy == nil {
		return VisibilityPolicy{}, false
	}
	return VisibilityPolicy{
		Namespace:  namespace,
		State:      ns.policy.state,
		Generation: ns.policy.generation,
		AllowUsers: cloneStrings(ns.policy.allowUsers),
	}, true
}

// Visible reports whether one process is visible to the requester and returns
// its metadata only when it is visible.
func (g *ProcVisibilityGuard) Visible(requesterNamespace, requesterUser string, pid int) (ProcessInfo, bool, error) {
	requesterNamespace = strings.TrimSpace(requesterNamespace)
	requesterUser = strings.TrimSpace(requesterUser)
	if requesterNamespace == "" || requesterUser == "" {
		return ProcessInfo{}, false, ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureMapsLocked()
	ns, exists := g.namespaces[requesterNamespace]
	if !exists {
		return ProcessInfo{}, false, ErrNamespaceNotFound
	}
	process, exists := g.processes[pid]
	if !exists {
		return ProcessInfo{}, false, ErrProcessNotFound
	}

	g.checks++
	if ns.policy == nil || ns.policy.state != PolicyApplied {
		return ProcessInfo{}, false, nil
	}
	if process.Namespace != requesterNamespace {
		return ProcessInfo{}, false, nil
	}
	if requesterUser != process.Owner && !containsString(ns.policy.allowUsers, requesterUser) {
		return ProcessInfo{}, false, nil
	}

	g.hits++
	return process, true, nil
}

// ListVisible returns the visible processes of the requester namespace in
// ascending process number order.
func (g *ProcVisibilityGuard) ListVisible(requesterNamespace, requesterUser string) ([]ProcessInfo, error) {
	requesterNamespace = strings.TrimSpace(requesterNamespace)
	requesterUser = strings.TrimSpace(requesterUser)
	if requesterNamespace == "" || requesterUser == "" {
		return nil, ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureMapsLocked()
	ns, exists := g.namespaces[requesterNamespace]
	if !exists {
		return nil, ErrNamespaceNotFound
	}
	if ns.policy == nil || ns.policy.state != PolicyApplied {
		return []ProcessInfo{}, nil
	}

	visible := make([]ProcessInfo, 0, len(g.processes))
	for _, process := range g.processes {
		if process.Namespace != requesterNamespace {
			continue
		}
		if requesterUser == process.Owner || containsString(ns.policy.allowUsers, requesterUser) {
			visible = append(visible, process)
		}
	}
	sort.Slice(visible, func(i, j int) bool {
		return visible[i].PID < visible[j].PID
	})
	return visible, nil
}

// Stats reports namespace, process and policy occupancy plus check counters.
func (g *ProcVisibilityGuard) Stats() VisibilityStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureMapsLocked()

	applied := 0
	for _, ns := range g.namespaces {
		if ns.policy != nil && ns.policy.state == PolicyApplied {
			applied++
		}
	}
	return VisibilityStats{
		Namespaces:      len(g.namespaces),
		Processes:       len(g.processes),
		AppliedPolicies: applied,
		Checks:          g.checks,
		Hits:            g.hits,
	}
}

// Snapshot exports namespaces, processes, policies and check counters.
func (g *ProcVisibilityGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	snapshot := visibilitySnapshot{
		Version:    snapshotVersion,
		Namespaces: make([]string, 0, len(g.namespaces)),
		Processes:  make([]ProcessInfo, 0, len(g.processes)),
		Policies:   make([]snapshotPolicy, 0),
		Checks:     g.checks,
		Hits:       g.hits,
	}
	for namespace := range g.namespaces {
		snapshot.Namespaces = append(snapshot.Namespaces, namespace)
	}
	for _, process := range g.processes {
		snapshot.Processes = append(snapshot.Processes, process)
	}
	for namespace, ns := range g.namespaces {
		if ns.policy == nil {
			continue
		}
		snapshot.Policies = append(snapshot.Policies, snapshotPolicy{
			Namespace:  namespace,
			State:      ns.policy.state,
			Generation: ns.policy.generation,
			AllowUsers: cloneStrings(ns.policy.allowUsers),
		})
	}
	g.mu.Unlock()

	sort.Strings(snapshot.Namespaces)
	sort.Slice(snapshot.Processes, func(i, j int) bool {
		return snapshot.Processes[i].PID < snapshot.Processes[j].PID
	})
	sort.Slice(snapshot.Policies, func(i, j int) bool {
		return snapshot.Policies[i].Namespace < snapshot.Policies[j].Namespace
	})

	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the whole visibility state from a snapshot.
func (g *ProcVisibilityGuard) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snapshot visibilitySnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Version != snapshotVersion || snapshot.Checks < 0 || snapshot.Hits < 0 {
		return ErrBadSnapshot
	}

	namespaces := make(map[string]*namespaceState, len(snapshot.Namespaces))
	for _, namespace := range snapshot.Namespaces {
		if namespace == "" || strings.TrimSpace(namespace) != namespace {
			return ErrBadSnapshot
		}
		if _, exists := namespaces[namespace]; exists {
			return ErrBadSnapshot
		}
		namespaces[namespace] = &namespaceState{}
	}

	processes := make(map[int]ProcessInfo, len(snapshot.Processes))
	for _, process := range snapshot.Processes {
		if process.PID <= 0 || process.Namespace == "" ||
			strings.TrimSpace(process.Namespace) != process.Namespace ||
			strings.TrimSpace(process.Owner) == "" ||
			strings.TrimSpace(process.Name) == "" {
			return ErrBadSnapshot
		}
		if _, exists := namespaces[process.Namespace]; !exists {
			return ErrBadSnapshot
		}
		if _, exists := processes[process.PID]; exists {
			return ErrBadSnapshot
		}
		processes[process.PID] = process
	}

	for _, policy := range snapshot.Policies {
		ns, exists := namespaces[policy.Namespace]
		if !exists || ns.policy != nil {
			return ErrBadSnapshot
		}
		if policy.State != PolicyApplied && policy.State != PolicyRevoked {
			return ErrBadSnapshot
		}
		if policy.Generation <= 0 {
			return ErrBadSnapshot
		}
		users, err := normalizeAllowUsers(policy.AllowUsers)
		if err != nil {
			return ErrBadSnapshot
		}
		ns.policy = &policyState{
			state:      policy.State,
			generation: policy.Generation,
			allowUsers: users,
		}
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.namespaces = namespaces
	g.processes = processes
	g.checks = snapshot.Checks
	g.hits = snapshot.Hits
	return nil
}

func (g *ProcVisibilityGuard) ensureMapsLocked() {
	if g.namespaces == nil {
		g.namespaces = make(map[string]*namespaceState)
	}
	if g.processes == nil {
		g.processes = make(map[int]ProcessInfo)
	}
}

func normalizeAllowUsers(users []string) ([]string, error) {
	normalized := make([]string, 0, len(users))
	seen := make(map[string]struct{}, len(users))
	for _, user := range users {
		user = strings.TrimSpace(user)
		if user == "" {
			return nil, ErrInvalidRequest
		}
		if _, exists := seen[user]; exists {
			continue
		}
		seen[user] = struct{}{}
		normalized = append(normalized, user)
	}
	sort.Strings(normalized)
	return normalized, nil
}

func cloneStrings(values []string) []string {
	cloned := make([]string, len(values))
	copy(cloned, values)
	return cloned
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
