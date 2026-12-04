package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

// Errors reported while building the confined tree and resolving paths
// against its root.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrPathExists     = errors.New("path already exists")
	ErrPathNotFound   = errors.New("path not found")
	ErrNotDir         = errors.New("not a directory")
	ErrDirNotEmpty    = errors.New("directory not empty")
	ErrEscape         = errors.New("path escapes the confined root")
	ErrSymlinkLoop    = errors.New("symlink hop budget exhausted")
	ErrBadSnapshot    = errors.New("malformed guard snapshot")
)

// DefaultSymlinkHops is used when the configured hop budget is not positive.
const DefaultSymlinkHops = 40

// ChrootConfig carries the confined root and the symlink hop budget.
type ChrootConfig struct {
	Root           string
	MaxSymlinkHops int
}

// EntryKind classifies one confined path.
type EntryKind string

// The kinds tracked by the confined tree.
const (
	KindDir     EntryKind = "dir"
	KindFile    EntryKind = "file"
	KindSymlink EntryKind = "symlink"
)

// GuardStats reports the confined tree occupancy and resolution counters.
type GuardStats struct {
	Dirs     int
	Files    int
	Symlinks int
	Resolves int
	Rejects  int
}

// ChrootEscapeGuard owns a virtual tree confined to one root path and resolves
// virtual paths without leaving that root.
type ChrootEscapeGuard struct {
	cfg      ChrootConfig
	root     *entry
	resolves int
	rejects  int
	mu       sync.Mutex
}

// entry is one node of the in-memory confined tree. Only directory entries
// carry children.
type entry struct {
	kind    EntryKind
	target  string
	entries map[string]*entry
}

// NewChrootEscapeGuard validates the root and builds an empty confined tree
// whose only entry is the root directory.
func NewChrootEscapeGuard(cfg ChrootConfig) (*ChrootEscapeGuard, error) {
	if strings.TrimSpace(cfg.Root) == "" || !strings.HasPrefix(cfg.Root, "/") {
		return nil, ErrInvalidRequest
	}
	if cfg.MaxSymlinkHops <= 0 {
		cfg.MaxSymlinkHops = DefaultSymlinkHops
	}
	return &ChrootEscapeGuard{
		cfg:  cfg,
		root: &entry{kind: KindDir, entries: map[string]*entry{}},
	}, nil
}

// Config returns the root and hop budget the guard was built with.
func (g *ChrootEscapeGuard) Config() ChrootConfig {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.cfg
}

// AddDir registers one directory below an existing directory.
func (g *ChrootEscapeGuard) AddDir(path string) error {
	return g.addEntry(path, KindDir, "")
}

// AddFile registers one regular file below an existing directory.
func (g *ChrootEscapeGuard) AddFile(path string) error {
	return g.addEntry(path, KindFile, "")
}

// AddSymlink registers one symbolic link below an existing directory.
func (g *ChrootEscapeGuard) AddSymlink(path, target string) error {
	if err := validateVirtualPath(path); err != nil {
		return err
	}
	if strings.TrimSpace(target) == "" {
		return ErrInvalidRequest
	}
	return g.addEntry(path, KindSymlink, target)
}

// Remove deletes one leaf entry from the confined tree.
func (g *ChrootEscapeGuard) Remove(path string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := validateVirtualPath(path); err != nil {
		return err
	}
	segments := splitSegments(path)
	if len(segments) == 0 {
		return ErrInvalidRequest
	}
	node := g.root
	for _, segment := range segments[:len(segments)-1] {
		child, ok := node.entries[segment]
		if !ok {
			return ErrPathNotFound
		}
		if child.kind != KindDir {
			return ErrNotDir
		}
		node = child
	}
	name := segments[len(segments)-1]
	target, ok := node.entries[name]
	if !ok {
		return ErrPathNotFound
	}
	if target.kind == KindDir && len(target.entries) > 0 {
		return ErrDirNotEmpty
	}
	delete(node.entries, name)
	return nil
}

// Resolve normalises a virtual path, follows symbolic links and returns the
// canonical virtual path inside the root.
func (g *ChrootEscapeGuard) Resolve(path string) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if path == "" {
		g.rejects++
		return "", ErrInvalidRequest
	}
	result, err := g.walk(splitSegments(path))
	if err != nil {
		g.rejects++
		return "", err
	}
	g.resolves++
	return result, nil
}

// List returns every canonical path in the confined tree in ascending order.
func (g *ChrootEscapeGuard) List() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	paths := []string{"/"}
	g.collectPaths(g.root, "", &paths)
	sort.Strings(paths)
	return paths
}

// Stats reports entry counts and resolution counters.
func (g *ChrootEscapeGuard) Stats() GuardStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	stats := GuardStats{
		Resolves: g.resolves,
		Rejects:  g.rejects,
	}
	g.countEntries(g.root, &stats)
	return stats
}

// Snapshot exports the confined tree and the resolution counters.
func (g *ChrootEscapeGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	payload := snapshotPayload{
		Version:  1,
		Config:   g.cfg,
		Resolves: g.resolves,
		Rejects:  g.rejects,
	}
	g.collectSnapshotEntries(g.root, "", &payload.Entries)
	sort.Slice(payload.Entries, func(i, j int) bool {
		return payload.Entries[i].Path < payload.Entries[j].Path
	})
	data, err := json.Marshal(&payload)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the whole confined tree from a snapshot.
func (g *ChrootEscapeGuard) Restore(data []byte) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Resolves < 0 || payload.Rejects < 0 {
		return ErrBadSnapshot
	}
	newRoot := &entry{kind: KindDir, entries: map[string]*entry{}}
	entries := make([]snapshotEntry, len(payload.Entries))
	copy(entries, payload.Entries)
	sort.Slice(entries, func(i, j int) bool {
		return strings.Count(entries[i].Path, "/") < strings.Count(entries[j].Path, "/")
	})
	seen := map[string]bool{}
	for _, record := range entries {
		if err := validateVirtualPath(record.Path); err != nil {
			return ErrBadSnapshot
		}
		segments := splitSegments(record.Path)
		if len(segments) == 0 || seen[joinSegments(segments)] {
			return ErrBadSnapshot
		}
		switch record.Kind {
		case KindDir, KindFile:
		case KindSymlink:
			if strings.TrimSpace(record.Target) == "" {
				return ErrBadSnapshot
			}
		default:
			return ErrBadSnapshot
		}
		node := newRoot
		for _, segment := range segments[:len(segments)-1] {
			parent, ok := node.entries[segment]
			if !ok || parent.kind != KindDir {
				return ErrBadSnapshot
			}
			node = parent
		}
		name := segments[len(segments)-1]
		if _, exists := node.entries[name]; exists {
			return ErrBadSnapshot
		}
		node.entries[name] = &entry{
			kind:    record.Kind,
			target:  record.Target,
			entries: map[string]*entry{},
		}
		seen[joinSegments(segments)] = true
	}
	g.root = newRoot
	g.resolves = payload.Resolves
	g.rejects = payload.Rejects
	return nil
}

// validateVirtualPath rejects blank, relative or parent-traversing virtual
// paths used by the registration and removal operations.
func validateVirtualPath(path string) error {
	if strings.TrimSpace(path) == "" || !strings.HasPrefix(path, "/") {
		return ErrInvalidRequest
	}
	for _, segment := range splitSegments(path) {
		if segment == ".." {
			return ErrInvalidRequest
		}
	}
	return nil
}

// splitSegments drops empty and "." fragments from a virtual path.
func splitSegments(path string) []string {
	segments := make([]string, 0)
	for _, segment := range strings.Split(path, "/") {
		if segment == "" || segment == "." {
			continue
		}
		segments = append(segments, segment)
	}
	return segments
}

// joinSegments builds a canonical absolute virtual path.
func joinSegments(segments []string) string {
	if len(segments) == 0 {
		return "/"
	}
	return "/" + strings.Join(segments, "/")
}

// addEntry performs the shared registration validation and tree mutation.
func (g *ChrootEscapeGuard) addEntry(path string, kind EntryKind, target string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := validateVirtualPath(path); err != nil {
		return err
	}
	segments := splitSegments(path)
	if len(segments) == 0 {
		return ErrPathExists
	}
	node := g.root
	for _, segment := range segments[:len(segments)-1] {
		parent, ok := node.entries[segment]
		if !ok {
			return ErrPathNotFound
		}
		if parent.kind != KindDir {
			return ErrNotDir
		}
		node = parent
	}
	name := segments[len(segments)-1]
	if _, exists := node.entries[name]; exists {
		return ErrPathExists
	}
	node.entries[name] = &entry{
		kind:    kind,
		target:  target,
		entries: map[string]*entry{},
	}
	return nil
}

// lookup resolves a working directory segment stack to its directory node.
// Every traversed component must exist and be a directory.
func (g *ChrootEscapeGuard) lookup(cwd []string) (*entry, error) {
	node := g.root
	for _, segment := range cwd {
		child, ok := node.entries[segment]
		if !ok || child.kind != KindDir {
			return nil, ErrPathNotFound
		}
		node = child
	}
	return node, nil
}

// walk implements symlink-aware, fail-closed resolution of a fragment stack.
func (g *ChrootEscapeGuard) walk(segments []string) (string, error) {
	cwd := make([]string, 0)
	remaining := append([]string(nil), segments...)
	hops := 0
	for len(remaining) > 0 {
		segment := remaining[0]
		remaining = remaining[1:]
		switch segment {
		case "..":
			if len(cwd) == 0 {
				return "", ErrEscape
			}
			cwd = cwd[:len(cwd)-1]
			continue
		}
		parent, err := g.lookup(cwd)
		if err != nil {
			return "", err
		}
		node, ok := parent.entries[segment]
		if !ok {
			return "", ErrPathNotFound
		}
		if node.kind == KindSymlink {
			hops++
			if hops > g.cfg.MaxSymlinkHops {
				return "", ErrSymlinkLoop
			}
			if strings.HasPrefix(node.target, "/") {
				cwd = cwd[:0]
			}
			remaining = append(splitSegments(node.target), remaining...)
			continue
		}
		cwd = append(cwd, segment)
	}
	if !g.exists(cwd) {
		return "", ErrPathNotFound
	}
	return joinSegments(cwd), nil
}

// exists reports whether every component of cwd is present; intermediate
// components must be directories while the final component may be any kind.
func (g *ChrootEscapeGuard) exists(cwd []string) bool {
	node := g.root
	for i, segment := range cwd {
		child, ok := node.entries[segment]
		if !ok {
			return false
		}
		if i < len(cwd)-1 && child.kind != KindDir {
			return false
		}
		node = child
	}
	return true
}

// collectPaths appends every canonical path below node in lexical order.
func (g *ChrootEscapeGuard) collectPaths(node *entry, prefix string, paths *[]string) {
	names := make([]string, 0, len(node.entries))
	for name := range node.entries {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		child := node.entries[name]
		path := prefix + "/" + name
		*paths = append(*paths, path)
		if child.kind == KindDir {
			g.collectPaths(child, path, paths)
		}
	}
}

// countEntries accumulates entry occupancy starting from node.
func (g *ChrootEscapeGuard) countEntries(node *entry, stats *GuardStats) {
	if node.kind == KindDir {
		stats.Dirs++
	}
	for _, child := range node.entries {
		switch child.kind {
		case KindFile:
			stats.Files++
		case KindSymlink:
			stats.Symlinks++
		}
		if child.kind == KindDir {
			g.countEntries(child, stats)
		}
	}
}

// snapshotEntry is the serialised form of one non-root tree entry.
type snapshotEntry struct {
	Path   string    `json:"path"`
	Kind   EntryKind `json:"kind"`
	Target string    `json:"target,omitempty"`
}

// snapshotPayload is the complete serialised guard state.
type snapshotPayload struct {
	Version  int             `json:"version"`
	Config   ChrootConfig    `json:"config"`
	Resolves int             `json:"resolves"`
	Rejects  int             `json:"rejects"`
	Entries  []snapshotEntry `json:"entries"`
}

// collectSnapshotEntries serialises every non-root entry below node.
func (g *ChrootEscapeGuard) collectSnapshotEntries(node *entry, prefix string, records *[]snapshotEntry) {
	names := make([]string, 0, len(node.entries))
	for name := range node.entries {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		child := node.entries[name]
		path := prefix + "/" + name
		*records = append(*records, snapshotEntry{
			Path:   path,
			Kind:   child.kind,
			Target: child.target,
		})
		if child.kind == KindDir {
			g.collectSnapshotEntries(child, path, records)
		}
	}
}
