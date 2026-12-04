package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

// Errors reported while configuring capabilities and shrinking the bounding
// set across exec boundaries.
var (
	ErrInvalidRequest    = errors.New("invalid request")
	ErrKnownLocked       = errors.New("known capability set is already fixed")
	ErrProcessExists     = errors.New("process already exists")
	ErrProcessNotFound   = errors.New("process not found")
	ErrProcessBudget     = errors.New("process budget exhausted")
	ErrUnknownCapability = errors.New("unknown capability")
	ErrCapabilityDropped = errors.New("capability was dropped from the bounding set")
	ErrBadSnapshot       = errors.New("malformed capability snapshot")
)

// CapabilityConfig carries the hard bound on live processes.
type CapabilityConfig struct {
	MaxProcesses int
}

// ExecResult reports the capabilities granted and suppressed by one exec.
type ExecResult struct {
	ProcessID  string
	Image      string
	Granted    []string
	Suppressed []string
}

// ProcessView reports one process and its monotonic capability state.
type ProcessView struct {
	ID        string
	Image     string
	Bounding  []string
	Effective []string
	Execs     int
}

// CapabilityStats reports live processes and cumulative counters.
type CapabilityStats struct {
	Processes  int
	Dropped    int
	Execs      int
	Denied     int
	Suppressed int
}

const (
	snapshotKind    = "gsb/batch60-go-safety-sys-02/capability-bounding-ledger"
	snapshotVersion = 1
)

type processState struct {
	id          string
	image       string
	environment map[string]struct{}
	bounding    map[string]struct{}
	effective   map[string]struct{}
	execs       int
}

// CapabilityBoundingLedger owns the known capability set, per-process
// bounding sets and effective grants.
type CapabilityBoundingLedger struct {
	cfg CapabilityConfig

	mu sync.Mutex

	knownLocked bool
	known       map[string]struct{}
	knownList   []string

	processes map[string]*processState

	droppedTotal    int
	execTotal       int
	deniedTotal     int
	suppressedTotal int
}

// NewCapabilityBoundingLedger builds an empty ledger with the given bound.
func NewCapabilityBoundingLedger(cfg CapabilityConfig) *CapabilityBoundingLedger {
	return &CapabilityBoundingLedger{
		cfg:       cfg,
		known:     make(map[string]struct{}),
		processes: make(map[string]*processState),
	}
}

// Config returns the bound the ledger was created with.
func (l *CapabilityBoundingLedger) Config() CapabilityConfig {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.cfg
}

func normalizeCapability(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

func sortedMembers(set map[string]struct{}) []string {
	members := make([]string, 0, len(set))
	for name := range set {
		members = append(members, name)
	}
	sort.Strings(members)
	return members
}

func canonicalSet(names []string) map[string]struct{} {
	set := make(map[string]struct{}, len(names))
	for _, name := range names {
		set[normalizeCapability(name)] = struct{}{}
	}
	return set
}

// SetKnown fixes the known capability set for the lifetime of the ledger.
func (l *CapabilityBoundingLedger) SetKnown(names []string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.knownLocked {
		return ErrKnownLocked
	}

	known := make(map[string]struct{}, len(names))
	for _, raw := range names {
		name := normalizeCapability(raw)
		if name == "" {
			return ErrInvalidRequest
		}
		known[name] = struct{}{}
	}
	if len(known) == 0 {
		return ErrInvalidRequest
	}

	l.known = known
	l.knownList = sortedMembers(known)
	l.knownLocked = true
	return nil
}

// Known returns the fixed capability set in sorted order.
func (l *CapabilityBoundingLedger) Known() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.knownList...)
}

func (l *CapabilityBoundingLedger) isKnown(name string) bool {
	_, ok := l.known[name]
	return ok
}

// CreateProcess creates one process with an immutable environment set and an
// initial bounding set.
func (l *CapabilityBoundingLedger) CreateProcess(processID, image string, environment, initialBounding []string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	id := strings.TrimSpace(processID)
	if id == "" {
		return ErrInvalidRequest
	}
	imageName := strings.TrimSpace(image)
	if imageName == "" {
		return ErrInvalidRequest
	}

	env := make(map[string]struct{}, len(environment))
	for _, raw := range environment {
		name := normalizeCapability(raw)
		if name == "" || !l.isKnown(name) {
			return ErrUnknownCapability
		}
		env[name] = struct{}{}
	}

	bounding := make(map[string]struct{})
	if len(initialBounding) == 0 {
		for name := range l.known {
			bounding[name] = struct{}{}
		}
	} else {
		bounding = make(map[string]struct{}, len(initialBounding))
		for _, raw := range initialBounding {
			name := normalizeCapability(raw)
			if name == "" || !l.isKnown(name) {
				return ErrUnknownCapability
			}
			bounding[name] = struct{}{}
		}
	}

	if _, exists := l.processes[id]; exists {
		return ErrProcessExists
	}
	if l.cfg.MaxProcesses > 0 && len(l.processes) >= l.cfg.MaxProcesses {
		return ErrProcessBudget
	}

	effective := make(map[string]struct{})
	for name := range env {
		if _, bounded := bounding[name]; bounded {
			effective[name] = struct{}{}
		} else {
			l.suppressedTotal++
		}
	}

	l.processes[id] = &processState{
		id:          id,
		image:       imageName,
		environment: env,
		bounding:    bounding,
		effective:   effective,
	}
	return nil
}

// Drop removes one capability from a process bounding set.
func (l *CapabilityBoundingLedger) Drop(processID, capability string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	proc, ok := l.processes[strings.TrimSpace(processID)]
	if !ok {
		return ErrProcessNotFound
	}
	name := normalizeCapability(capability)
	if name == "" || !l.isKnown(name) {
		return ErrUnknownCapability
	}
	if _, bounded := proc.bounding[name]; !bounded {
		return nil
	}

	delete(proc.bounding, name)
	delete(proc.effective, name)
	l.droppedTotal++
	return nil
}

// DropAll removes every remaining capability from a process bounding set.
func (l *CapabilityBoundingLedger) DropAll(processID string) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	proc, ok := l.processes[strings.TrimSpace(processID)]
	if !ok {
		return 0, ErrProcessNotFound
	}

	removed := len(proc.bounding)
	proc.bounding = make(map[string]struct{})
	proc.effective = make(map[string]struct{})
	l.droppedTotal += removed
	return removed, nil
}

// Exec starts a new image generation and recomputes the effective set.
func (l *CapabilityBoundingLedger) Exec(processID, image string, requested []string) (ExecResult, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	proc, ok := l.processes[strings.TrimSpace(processID)]
	if !ok {
		return ExecResult{}, ErrProcessNotFound
	}
	imageName := strings.TrimSpace(image)
	if imageName == "" {
		return ExecResult{}, ErrInvalidRequest
	}

	requestedNames := sortedMembers(canonicalSet(requested))
	for _, name := range requestedNames {
		if !l.isKnown(name) {
			return ExecResult{}, ErrUnknownCapability
		}
	}

	// Fail closed: a request for a capability that is no longer in the
	// bounding set is denied; the image, bounding and effective state stay
	// untouched and a dropped capability can never be resurrected by exec.
	for _, name := range requestedNames {
		if _, bounded := proc.bounding[name]; !bounded {
			l.deniedTotal++
			return ExecResult{}, ErrCapabilityDropped
		}
	}

	granted := make([]string, 0, len(requestedNames))
	suppressed := make([]string, 0)
	for _, name := range requestedNames {
		if _, inEnvironment := proc.environment[name]; inEnvironment {
			granted = append(granted, name)
		} else {
			suppressed = append(suppressed, name)
			l.suppressedTotal++
		}
	}

	effective := make(map[string]struct{}, len(granted))
	for _, name := range granted {
		effective[name] = struct{}{}
	}
	proc.effective = effective
	proc.image = imageName
	proc.execs++
	l.execTotal++

	return ExecResult{
		ProcessID:  proc.id,
		Image:      imageName,
		Granted:    granted,
		Suppressed: suppressed,
	}, nil
}

// Bounding returns the current bounding set in sorted order.
func (l *CapabilityBoundingLedger) Bounding(processID string) ([]string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	proc, ok := l.processes[strings.TrimSpace(processID)]
	if !ok {
		return nil, ErrProcessNotFound
	}
	return sortedMembers(proc.bounding), nil
}

// Effective returns the current effective set in sorted order.
func (l *CapabilityBoundingLedger) Effective(processID string) ([]string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	proc, ok := l.processes[strings.TrimSpace(processID)]
	if !ok {
		return nil, ErrProcessNotFound
	}
	return sortedMembers(proc.effective), nil
}

// Has reports whether one capability is currently effective.
func (l *CapabilityBoundingLedger) Has(processID, capability string) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	proc, ok := l.processes[strings.TrimSpace(processID)]
	if !ok {
		return false, ErrProcessNotFound
	}
	name := normalizeCapability(capability)
	if name == "" || !l.isKnown(name) {
		return false, ErrUnknownCapability
	}
	_, effective := proc.effective[name]
	return effective, nil
}

// Kill removes one process and its capability state.
func (l *CapabilityBoundingLedger) Kill(processID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	id := strings.TrimSpace(processID)
	if _, ok := l.processes[id]; !ok {
		return ErrProcessNotFound
	}
	delete(l.processes, id)
	return nil
}

// Stats reports live processes and cumulative counters.
func (l *CapabilityBoundingLedger) Stats() CapabilityStats {
	l.mu.Lock()
	defer l.mu.Unlock()

	return CapabilityStats{
		Processes:  len(l.processes),
		Dropped:    l.droppedTotal,
		Execs:      l.execTotal,
		Denied:     l.deniedTotal,
		Suppressed: l.suppressedTotal,
	}
}

type snapshotProcessDTO struct {
	ID          string   `json:"id"`
	Image       string   `json:"image"`
	Environment []string `json:"environment"`
	Bounding    []string `json:"bounding"`
	Effective   []string `json:"effective"`
	Execs       int      `json:"execs"`
}

type snapshotDTO struct {
	Kind      string               `json:"kind"`
	Version   int                  `json:"version"`
	Config    CapabilityConfig     `json:"config"`
	Known     []string             `json:"known"`
	Stats     CapabilityStats      `json:"stats"`
	Processes []snapshotProcessDTO `json:"processes"`
}

// Snapshot exports known capabilities, processes and counters.
func (l *CapabilityBoundingLedger) Snapshot() ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	snap := snapshotDTO{
		Kind:    snapshotKind,
		Version: snapshotVersion,
		Config:  l.cfg,
		Known:   append([]string(nil), l.knownList...),
		Stats: CapabilityStats{
			Processes:  len(l.processes),
			Dropped:    l.droppedTotal,
			Execs:      l.execTotal,
			Denied:     l.deniedTotal,
			Suppressed: l.suppressedTotal,
		},
		Processes: make([]snapshotProcessDTO, 0, len(l.processes)),
	}
	for _, proc := range l.processes {
		snap.Processes = append(snap.Processes, snapshotProcessDTO{
			ID:          proc.id,
			Image:       proc.image,
			Environment: sortedMembers(proc.environment),
			Bounding:    sortedMembers(proc.bounding),
			Effective:   sortedMembers(proc.effective),
			Execs:       proc.execs,
		})
	}

	return json.Marshal(snap)
}

// Restore replaces the whole ledger state from a snapshot.
func (l *CapabilityBoundingLedger) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snap snapshotDTO
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Kind != snapshotKind || snap.Version != snapshotVersion || len(snap.Known) == 0 {
		return ErrBadSnapshot
	}

	known := make(map[string]struct{}, len(snap.Known))
	knownList := make([]string, 0, len(snap.Known))
	for _, raw := range snap.Known {
		name := normalizeCapability(raw)
		if name == "" {
			return ErrBadSnapshot
		}
		if _, exists := known[name]; !exists {
			known[name] = struct{}{}
			knownList = append(knownList, name)
		}
	}
	sort.Strings(knownList)

	processes := make(map[string]*processState, len(snap.Processes))
	for _, dto := range snap.Processes {
		id := strings.TrimSpace(dto.ID)
		if id == "" {
			return ErrBadSnapshot
		}
		if _, exists := processes[id]; exists {
			return ErrBadSnapshot
		}

		environment := make(map[string]struct{}, len(dto.Environment))
		for _, raw := range dto.Environment {
			name := normalizeCapability(raw)
			if name == "" {
				return ErrBadSnapshot
			}
			if _, ok := known[name]; !ok {
				return ErrBadSnapshot
			}
			environment[name] = struct{}{}
		}

		bounding := make(map[string]struct{}, len(dto.Bounding))
		for _, raw := range dto.Bounding {
			name := normalizeCapability(raw)
			if name == "" {
				return ErrBadSnapshot
			}
			if _, ok := known[name]; !ok {
				return ErrBadSnapshot
			}
			bounding[name] = struct{}{}
		}

		effective := make(map[string]struct{}, len(dto.Effective))
		for _, raw := range dto.Effective {
			name := normalizeCapability(raw)
			if name == "" {
				return ErrBadSnapshot
			}
			if _, ok := known[name]; !ok {
				return ErrBadSnapshot
			}
			if _, ok := bounding[name]; !ok {
				return ErrBadSnapshot
			}
			if _, ok := environment[name]; !ok {
				return ErrBadSnapshot
			}
			effective[name] = struct{}{}
		}

		processes[id] = &processState{
			id:          id,
			image:       dto.Image,
			environment: environment,
			bounding:    bounding,
			effective:   effective,
			execs:       dto.Execs,
		}
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	l.cfg = snap.Config
	l.known = known
	l.knownList = knownList
	l.knownLocked = true
	l.processes = processes
	l.droppedTotal = snap.Stats.Dropped
	l.execTotal = snap.Stats.Execs
	l.deniedTotal = snap.Stats.Denied
	l.suppressedTotal = snap.Stats.Suppressed
	return nil
}
