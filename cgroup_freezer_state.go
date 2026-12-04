package task

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
)

// Errors reported by the cgroup freezer state machine.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrCgroupExists   = errors.New("cgroup already exists")
	ErrCgroupNotFound = errors.New("cgroup not found")
	ErrCgroupNotEmpty = errors.New("cgroup not empty")
	ErrRootCgroup     = errors.New("root cgroup cannot be removed")
	ErrTaskExists     = errors.New("task already attached")
	ErrTaskNotFound   = errors.New("task not found")
	ErrTaskBudget     = errors.New("task budget exhausted")
	ErrCgroupBudget   = errors.New("cgroup budget exhausted")
	ErrAncestorFrozen = errors.New("ancestor cgroup is frozen")
	ErrInvalidState   = errors.New("invalid freezer state")
	ErrNoTasks        = errors.New("no tasks in subtree")
	ErrBadSnapshot    = errors.New("malformed freezer snapshot")
)

// FreezerConfig carries the limits enforced by the state machine.
type FreezerConfig struct {
	MaxCgroups int
	MaxTasks   int
}

// FreezerState is one node state of the freezer.
type FreezerState string

// Freezer node states.
const (
	FreezerThawed   FreezerState = "thawed"
	FreezerFreezing FreezerState = "freezing"
	FreezerFrozen   FreezerState = "frozen"
)

// CgroupInfo describes one cgroup node.
type CgroupInfo struct {
	Path        string
	Parent      string
	State       FreezerState
	Tasks       int
	FrozenTasks int
}

// TaskInfo describes one attached task.
type TaskInfo struct {
	TaskID string
	Cgroup string
	Frozen bool
}

// FreezerStats reports aggregate freezer occupancy.
type FreezerStats struct {
	Cgroups     int
	Thawed      int
	Freezing    int
	Frozen      int
	Tasks       int
	FrozenTasks int
	FreezeCalls int
	ThawCalls   int
}

type cgroupNode struct {
	path     string
	parent   string
	state    FreezerState
	children map[string]bool
	tasks    map[string]bool
}

type taskEntry struct {
	id     string
	cgroup string
	frozen bool
}

// CgroupFreezerState owns a cgroup tree and its freezer transitions.
type CgroupFreezerState struct {
	cfg         FreezerConfig
	mu          sync.Mutex
	cgroups     map[string]*cgroupNode
	tasks       map[string]*taskEntry
	freezeCalls int
	thawCalls   int
}

// NewCgroupFreezerState builds an empty state machine with the given limits.
func NewCgroupFreezerState(cfg FreezerConfig) *CgroupFreezerState {
	f := &CgroupFreezerState{
		cfg:     cfg,
		cgroups: make(map[string]*cgroupNode),
		tasks:   make(map[string]*taskEntry),
	}
	f.cgroups["/"] = &cgroupNode{
		path:     "/",
		state:    FreezerThawed,
		children: make(map[string]bool),
		tasks:    make(map[string]bool),
	}
	return f
}

// Config returns the limits the state machine was built with.
func (f *CgroupFreezerState) Config() FreezerConfig {
	return f.cfg
}

// parentOf returns the parent path implied by a cgroup path.
func parentOf(path string) string {
	if path == "/" {
		return ""
	}
	idx := strings.LastIndex(path, "/")
	if idx == 0 {
		return "/"
	}
	return path[:idx]
}

// validPath reports whether path is an absolute cgroup path without
// empty or dot segments.
func validPath(path string) bool {
	if !strings.HasPrefix(path, "/") {
		return false
	}
	if path == "/" {
		return true
	}
	for _, seg := range strings.Split(path[1:], "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

// CreateCgroup creates one cgroup below an existing parent.
func (f *CgroupFreezerState) CreateCgroup(path, parent string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if !validPath(path) {
		return ErrInvalidRequest
	}
	if _, ok := f.cgroups[path]; ok {
		return ErrCgroupExists
	}
	p, ok := f.cgroups[parent]
	if !ok {
		return ErrCgroupNotFound
	}
	if parentOf(path) != parent {
		return ErrInvalidRequest
	}
	if f.cfg.MaxCgroups > 0 && len(f.cgroups) >= f.cfg.MaxCgroups {
		return ErrCgroupBudget
	}
	f.cgroups[path] = &cgroupNode{
		path:     path,
		parent:   parent,
		state:    FreezerThawed,
		children: make(map[string]bool),
		tasks:    make(map[string]bool),
	}
	p.children[path] = true
	return nil
}

// RemoveCgroup removes an empty, thawed cgroup.
func (f *CgroupFreezerState) RemoveCgroup(path string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if path == "/" {
		return ErrRootCgroup
	}
	node, ok := f.cgroups[path]
	if !ok {
		return ErrCgroupNotFound
	}
	if node.state != FreezerThawed {
		return ErrInvalidState
	}
	if len(node.children) > 0 || len(node.tasks) > 0 {
		return ErrCgroupNotEmpty
	}
	if p, ok := f.cgroups[node.parent]; ok {
		delete(p.children, path)
	}
	delete(f.cgroups, path)
	return nil
}

// AttachTask attaches one task to a thawed cgroup.
func (f *CgroupFreezerState) AttachTask(cgroupPath, taskID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if strings.TrimSpace(taskID) == "" {
		return ErrInvalidRequest
	}
	node, ok := f.cgroups[cgroupPath]
	if !ok {
		return ErrCgroupNotFound
	}
	if existing, ok := f.tasks[taskID]; ok {
		if existing.cgroup == cgroupPath {
			return nil
		}
		return ErrTaskExists
	}
	if node.state != FreezerThawed {
		return ErrInvalidState
	}
	if f.cfg.MaxTasks > 0 && len(f.tasks) >= f.cfg.MaxTasks {
		return ErrTaskBudget
	}
	f.tasks[taskID] = &taskEntry{id: taskID, cgroup: cgroupPath}
	node.tasks[taskID] = true
	return nil
}

// DetachTask detaches one unfrozen task.
func (f *CgroupFreezerState) DetachTask(taskID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	task, ok := f.tasks[taskID]
	if !ok {
		return ErrTaskNotFound
	}
	node := f.cgroups[task.cgroup]
	if task.frozen || node == nil || node.state != FreezerThawed {
		return ErrInvalidState
	}
	delete(node.tasks, taskID)
	delete(f.tasks, taskID)
	return nil
}

// subtreeTasks counts the tasks attached below and at node.
func (f *CgroupFreezerState) subtreeTasks(node *cgroupNode) int {
	total := len(node.tasks)
	for child := range node.children {
		total += f.subtreeTasks(f.cgroups[child])
	}
	return total
}

// Freeze starts a freeze request for the cgroup subtree.
func (f *CgroupFreezerState) Freeze(path string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	node, ok := f.cgroups[path]
	if !ok {
		return ErrCgroupNotFound
	}
	if node.state != FreezerThawed {
		return ErrInvalidState
	}
	if f.subtreeTasks(node) == 0 {
		return ErrNoTasks
	}
	f.setSubtreeState(node, FreezerFreezing)
	f.freezeCalls++
	return nil
}

func (f *CgroupFreezerState) setSubtreeState(node *cgroupNode, state FreezerState) {
	node.state = state
	for child := range node.children {
		f.setSubtreeState(f.cgroups[child], state)
	}
}

// subtreeFrozen reports whether every task below and at node is frozen.
func (f *CgroupFreezerState) subtreeFrozen(node *cgroupNode) bool {
	for id := range node.tasks {
		if !f.tasks[id].frozen {
			return false
		}
	}
	for child := range node.children {
		if !f.subtreeFrozen(f.cgroups[child]) {
			return false
		}
	}
	return true
}

// FreezeTask acknowledges that one task has stopped.
func (f *CgroupFreezerState) FreezeTask(taskID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	task, ok := f.tasks[taskID]
	if !ok {
		return ErrTaskNotFound
	}
	if task.frozen {
		return nil
	}
	node := f.cgroups[task.cgroup]
	if node == nil || node.state != FreezerFreezing {
		return ErrInvalidState
	}
	task.frozen = true
	for cur := node; cur != nil; {
		if cur.state == FreezerFreezing && f.subtreeFrozen(cur) {
			f.setSubtreeState(cur, FreezerFrozen)
		}
		if cur.parent == "" {
			break
		}
		cur = f.cgroups[cur.parent]
	}
	return nil
}

// Thaw returns the cgroup subtree to the thawed state.
func (f *CgroupFreezerState) Thaw(path string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	node, ok := f.cgroups[path]
	if !ok {
		return ErrCgroupNotFound
	}
	for cur := node.parent; cur != ""; {
		ancestor := f.cgroups[cur]
		if ancestor.state != FreezerThawed {
			return ErrAncestorFrozen
		}
		cur = ancestor.parent
	}
	changed := f.thawSubtree(node)
	if changed {
		f.thawCalls++
	}
	return nil
}

func (f *CgroupFreezerState) thawSubtree(node *cgroupNode) bool {
	changed := node.state != FreezerThawed
	node.state = FreezerThawed
	for id := range node.tasks {
		task := f.tasks[id]
		if task.frozen {
			task.frozen = false
			changed = true
		}
	}
	for child := range node.children {
		if f.thawSubtree(f.cgroups[child]) {
			changed = true
		}
	}
	return changed
}

// State reports the current state of one cgroup.
func (f *CgroupFreezerState) State(path string) (CgroupInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	node, ok := f.cgroups[path]
	if !ok {
		return CgroupInfo{}, ErrCgroupNotFound
	}
	info := CgroupInfo{
		Path:   node.path,
		Parent: node.parent,
		State:  node.state,
		Tasks:  len(node.tasks),
	}
	for id := range node.tasks {
		if f.tasks[id].frozen {
			info.FrozenTasks++
		}
	}
	return info, nil
}

// TaskState reports the current state of one attached task.
func (f *CgroupFreezerState) TaskState(taskID string) (TaskInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	task, ok := f.tasks[taskID]
	if !ok {
		return TaskInfo{}, ErrTaskNotFound
	}
	return TaskInfo{TaskID: task.id, Cgroup: task.cgroup, Frozen: task.frozen}, nil
}

// Stats reports freezer occupancy.
func (f *CgroupFreezerState) Stats() FreezerStats {
	f.mu.Lock()
	defer f.mu.Unlock()

	stats := FreezerStats{
		Cgroups:     len(f.cgroups),
		Tasks:       len(f.tasks),
		FreezeCalls: f.freezeCalls,
		ThawCalls:   f.thawCalls,
	}
	for _, node := range f.cgroups {
		switch node.state {
		case FreezerThawed:
			stats.Thawed++
		case FreezerFreezing:
			stats.Freezing++
		case FreezerFrozen:
			stats.Frozen++
		}
	}
	for _, task := range f.tasks {
		if task.frozen {
			stats.FrozenTasks++
		}
	}
	return stats
}

type snapshotCgroup struct {
	Path   string       `json:"path"`
	Parent string       `json:"parent"`
	State  FreezerState `json:"state"`
}

type snapshotTask struct {
	ID     string `json:"id"`
	Cgroup string `json:"cgroup"`
	Frozen bool   `json:"frozen"`
}

type snapshot struct {
	Config      FreezerConfig    `json:"config"`
	Cgroups     []snapshotCgroup `json:"cgroups"`
	Tasks       []snapshotTask   `json:"tasks"`
	FreezeCalls int              `json:"freeze_calls"`
	ThawCalls   int              `json:"thaw_calls"`
}

// Snapshot exports the cgroup tree, node states and task marks.
func (f *CgroupFreezerState) Snapshot() ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	snap := snapshot{
		Config:      f.cfg,
		Cgroups:     make([]snapshotCgroup, 0, len(f.cgroups)),
		Tasks:       make([]snapshotTask, 0, len(f.tasks)),
		FreezeCalls: f.freezeCalls,
		ThawCalls:   f.thawCalls,
	}
	for _, node := range f.cgroups {
		snap.Cgroups = append(snap.Cgroups, snapshotCgroup{
			Path:   node.path,
			Parent: node.parent,
			State:  node.state,
		})
	}
	for _, task := range f.tasks {
		snap.Tasks = append(snap.Tasks, snapshotTask{
			ID:     task.id,
			Cgroup: task.cgroup,
			Frozen: task.frozen,
		})
	}
	return json.Marshal(snap)
}

func validState(state FreezerState) bool {
	return state == FreezerThawed || state == FreezerFreezing || state == FreezerFrozen
}

// Restore replaces the whole freezer state from a snapshot.
func (f *CgroupFreezerState) Restore(data []byte) error {
	var snap snapshot
	if len(data) == 0 || json.Unmarshal(data, &snap) != nil {
		return ErrBadSnapshot
	}

	cgroups := make(map[string]*cgroupNode, len(snap.Cgroups))
	for _, sc := range snap.Cgroups {
		if !validPath(sc.Path) || !validState(sc.State) || parentOf(sc.Path) != sc.Parent {
			return ErrBadSnapshot
		}
		if _, dup := cgroups[sc.Path]; dup {
			return ErrBadSnapshot
		}
		cgroups[sc.Path] = &cgroupNode{
			path:     sc.Path,
			parent:   sc.Parent,
			state:    sc.State,
			children: make(map[string]bool),
			tasks:    make(map[string]bool),
		}
	}
	root, ok := cgroups["/"]
	if !ok || root.parent != "" {
		return ErrBadSnapshot
	}
	for _, node := range cgroups {
		if node.path == "/" {
			continue
		}
		parent, ok := cgroups[node.parent]
		if !ok {
			return ErrBadSnapshot
		}
		parent.children[node.path] = true
	}

	tasks := make(map[string]*taskEntry, len(snap.Tasks))
	for _, st := range snap.Tasks {
		if strings.TrimSpace(st.ID) == "" {
			return ErrBadSnapshot
		}
		if _, dup := tasks[st.ID]; dup {
			return ErrBadSnapshot
		}
		node, ok := cgroups[st.Cgroup]
		if !ok {
			return ErrBadSnapshot
		}
		tasks[st.ID] = &taskEntry{id: st.ID, cgroup: st.Cgroup, frozen: st.Frozen}
		node.tasks[st.ID] = true
	}
	if snap.Config.MaxCgroups > 0 && len(cgroups) > snap.Config.MaxCgroups {
		return ErrBadSnapshot
	}
	if snap.Config.MaxTasks > 0 && len(tasks) > snap.Config.MaxTasks {
		return ErrBadSnapshot
	}
	if snap.FreezeCalls < 0 || snap.ThawCalls < 0 {
		return ErrBadSnapshot
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	f.cfg = snap.Config
	f.cgroups = cgroups
	f.tasks = tasks
	f.freezeCalls = snap.FreezeCalls
	f.thawCalls = snap.ThawCalls
	return nil
}
