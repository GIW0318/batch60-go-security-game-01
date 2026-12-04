package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

// Errors reported while registering descriptors, duplicating them, forking
// child processes and cleaning up before a process image is replaced.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrFDExists        = errors.New("descriptor already open")
	ErrFDNotFound      = errors.New("descriptor not found")
	ErrFDBudget        = errors.New("descriptor budget exhausted")
	ErrProcessExists   = errors.New("process already exists")
	ErrProcessNotFound = errors.New("process not found")
	ErrBadSnapshot     = errors.New("malformed descriptor snapshot")
)

// ProcessSelf identifies the process whose table the sanitizer owns.
const ProcessSelf = "self"

const (
	snapshotMagic   = "gsb/cloexec-sanitizer"
	snapshotVersion = 1
)

// CloexecConfig carries the descriptor budget. A non-positive value means the
// table is unbounded.
type CloexecConfig struct {
	MaxFDs int
}

// FDInfo is one descriptor entry in a process table.
type FDInfo struct {
	FD      int
	Name    string
	Cloexec bool
}

// CloexecStats reports the current descriptor table occupancy.
type CloexecStats struct {
	Open          int
	Marked        int
	Children      int
	ChildFDs      int
	CleanedByExec int
}

type fdEntry struct {
	name    string
	cloexec bool
}

// CloexecSanitizer owns the descriptor table of one process and the tables of
// the child processes forked from it.
type CloexecSanitizer struct {
	cfg   CloexecConfig
	mu    sync.Mutex
	table map[int]fdEntry
	kids  map[string]map[int]fdEntry
	clean int
}

// NewCloexecSanitizer builds an empty descriptor table with the given budget.
func NewCloexecSanitizer(cfg CloexecConfig) *CloexecSanitizer {
	return &CloexecSanitizer{
		cfg:   cfg,
		table: make(map[int]fdEntry),
		kids:  make(map[string]map[int]fdEntry),
	}
}

// Config returns the budget the sanitizer was built with.
func (s *CloexecSanitizer) Config() CloexecConfig {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}

// Open registers one descriptor with an optional close-on-exec mark.
func (s *CloexecSanitizer) Open(fd int, name string, cloexec bool) error {
	name = strings.TrimSpace(name)
	if fd <= 0 || name == "" {
		return ErrInvalidRequest
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.table[fd]; ok {
		return ErrFDExists
	}
	if s.cfg.MaxFDs > 0 && len(s.table) >= s.cfg.MaxFDs {
		return ErrFDBudget
	}
	s.table[fd] = fdEntry{name: name, cloexec: cloexec}
	return nil
}

// Mark sets the close-on-exec mark of an open descriptor.
func (s *CloexecSanitizer) Mark(fd int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	entry, ok := s.table[fd]
	if !ok {
		return ErrFDNotFound
	}
	entry.cloexec = true
	s.table[fd] = entry
	return nil
}

// ClearMark removes the close-on-exec mark of an open descriptor.
func (s *CloexecSanitizer) ClearMark(fd int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	entry, ok := s.table[fd]
	if !ok {
		return ErrFDNotFound
	}
	entry.cloexec = false
	s.table[fd] = entry
	return nil
}

// Close releases one descriptor from the owning process table.
func (s *CloexecSanitizer) Close(fd int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.table[fd]; !ok {
		return ErrFDNotFound
	}
	delete(s.table, fd)
	return nil
}

// Dup copies an open descriptor to a new descriptor number.
func (s *CloexecSanitizer) Dup(oldFD, newFD int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	entry, ok := s.table[oldFD]
	if !ok {
		return ErrFDNotFound
	}
	if newFD <= 0 || newFD == oldFD {
		return ErrInvalidRequest
	}
	if _, ok := s.table[newFD]; ok {
		return ErrFDExists
	}
	if s.cfg.MaxFDs > 0 && len(s.table) >= s.cfg.MaxFDs {
		return ErrFDBudget
	}
	s.table[newFD] = entry
	return nil
}

// Fork creates a child process with a copy of the owning process table.
func (s *CloexecSanitizer) Fork(childID string) error {
	childID = strings.TrimSpace(childID)
	if childID == "" || childID == ProcessSelf {
		return ErrInvalidRequest
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.kids[childID]; ok {
		return ErrProcessExists
	}
	child := make(map[int]fdEntry, len(s.table))
	for fd, entry := range s.table {
		child[fd] = entry
	}
	s.kids[childID] = child
	return nil
}

// Exec closes every unmarked descriptor of a process and reports the closed
// descriptor numbers in ascending order.
func (s *CloexecSanitizer) Exec(processID string) ([]int, error) {
	processID = strings.TrimSpace(processID)

	s.mu.Lock()
	defer s.mu.Unlock()

	table, err := s.processTable(processID)
	if err != nil {
		return nil, err
	}
	closed := make([]int, 0)
	for fd, entry := range table {
		if !entry.cloexec {
			closed = append(closed, fd)
		}
	}
	sort.Ints(closed)
	for _, fd := range closed {
		delete(table, fd)
		s.clean++
	}
	return closed, nil
}

// List returns the descriptor entries of a process ordered by descriptor
// number.
func (s *CloexecSanitizer) List(processID string) ([]FDInfo, error) {
	processID = strings.TrimSpace(processID)

	s.mu.Lock()
	defer s.mu.Unlock()

	table, err := s.processTable(processID)
	if err != nil {
		return nil, err
	}
	result := make([]FDInfo, 0, len(table))
	for fd, entry := range table {
		result = append(result, FDInfo{FD: fd, Name: entry.name, Cloexec: entry.cloexec})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].FD < result[j].FD })
	return result, nil
}

// Drop removes one child process and every descriptor it owns.
func (s *CloexecSanitizer) Drop(childID string) error {
	childID = strings.TrimSpace(childID)
	if childID == ProcessSelf {
		return ErrInvalidRequest
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.kids[childID]; !ok {
		return ErrProcessNotFound
	}
	delete(s.kids, childID)
	return nil
}

// Stats reports the owning table and child table occupancy.
func (s *CloexecSanitizer) Stats() CloexecStats {
	s.mu.Lock()
	defer s.mu.Unlock()

	stats := CloexecStats{
		Open:          len(s.table),
		Children:      len(s.kids),
		CleanedByExec: s.clean,
	}
	for _, entry := range s.table {
		if entry.cloexec {
			stats.Marked++
		}
	}
	for _, child := range s.kids {
		stats.ChildFDs += len(child)
	}
	return stats
}

type snapshotState struct {
	Magic   string              `json:"magic"`
	Version int                 `json:"version"`
	Config  CloexecConfig       `json:"config"`
	Parent  []FDInfo            `json:"parent"`
	Kids    map[string][]FDInfo `json:"children"`
	Clean   int                 `json:"cleaned_by_exec"`
}

// Snapshot exports the owning table, every child table and the cleanup count.
func (s *CloexecSanitizer) Snapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state := snapshotState{
		Magic:   snapshotMagic,
		Version: snapshotVersion,
		Config:  s.cfg,
		Parent:  tableSnapshot(s.table),
		Kids:    make(map[string][]FDInfo, len(s.kids)),
		Clean:   s.clean,
	}
	for id, table := range s.kids {
		state.Kids[id] = tableSnapshot(table)
	}
	data, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	return data, nil
}

func tableSnapshot(table map[int]fdEntry) []FDInfo {
	result := make([]FDInfo, 0, len(table))
	for fd, entry := range table {
		result = append(result, FDInfo{FD: fd, Name: entry.name, Cloexec: entry.cloexec})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].FD < result[j].FD })
	return result
}

// Restore replaces the whole sanitizer state from a snapshot.
func (s *CloexecSanitizer) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var state snapshotState
	if err := json.Unmarshal(data, &state); err != nil {
		return ErrBadSnapshot
	}
	if state.Magic != snapshotMagic || state.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if state.Clean < 0 {
		return ErrBadSnapshot
	}

	parent, err := buildTable(state.Parent)
	if err != nil {
		return ErrBadSnapshot
	}
	if state.Config.MaxFDs > 0 && len(parent) > state.Config.MaxFDs {
		return ErrBadSnapshot
	}
	kids := make(map[string]map[int]fdEntry, len(state.Kids))
	for rawID, infos := range state.Kids {
		id := strings.TrimSpace(rawID)
		if id == "" || id == ProcessSelf {
			return ErrBadSnapshot
		}
		if _, exists := kids[id]; exists {
			return ErrBadSnapshot
		}
		table, err := buildTable(infos)
		if err != nil {
			return ErrBadSnapshot
		}
		kids[id] = table
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg = state.Config
	s.table = parent
	s.kids = kids
	s.clean = state.Clean
	return nil
}

func buildTable(infos []FDInfo) (map[int]fdEntry, error) {
	table := make(map[int]fdEntry, len(infos))
	for _, info := range infos {
		name := strings.TrimSpace(info.Name)
		if info.FD <= 0 || name == "" {
			return nil, ErrBadSnapshot
		}
		if _, exists := table[info.FD]; exists {
			return nil, ErrBadSnapshot
		}
		table[info.FD] = fdEntry{name: name, cloexec: info.Cloexec}
	}
	return table, nil
}

func (s *CloexecSanitizer) processTable(processID string) (map[int]fdEntry, error) {
	if processID == ProcessSelf {
		return s.table, nil
	}
	table, ok := s.kids[processID]
	if !ok {
		return nil, ErrProcessNotFound
	}
	return table, nil
}
