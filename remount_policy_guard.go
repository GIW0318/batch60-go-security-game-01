package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

// Errors reported while registering and remounting file systems.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrMountExists     = errors.New("mount already registered")
	ErrMountNotFound   = errors.New("mount not found")
	ErrSourceNotFound  = errors.New("bind source not found")
	ErrInvalidFlags    = errors.New("invalid mount flags")
	ErrPolicyViolation = errors.New("mount policy violation")
	ErrMountBudget     = errors.New("mount budget exhausted")
	ErrWidening        = errors.New("remount would widen permissions")
	ErrBadSnapshot     = errors.New("malformed mount snapshot")
)

// MountFlags is the bit set carried by one mount entry.
type MountFlags uint32

// Mount flags understood by the guard.
const (
	MountReadOnly MountFlags = 1 << iota
	MountNoExec
	MountNoSuid
	MountNoDev
	MountNoAtime
	MountBind
	MountRecursive
)

// RestrictionMask covers the flags that only narrow access.
const RestrictionMask = MountReadOnly | MountNoExec | MountNoSuid | MountNoDev | MountNoAtime

// KnownMountFlags covers every flag understood by the guard.
const KnownMountFlags = RestrictionMask | MountBind | MountRecursive

// MountPolicy carries the limits and the path prefixes that force flags.
type MountPolicy struct {
	MaxMounts        int
	ReadOnlyPrefixes []string
	NoExecPrefixes   []string
	NoSuidPrefixes   []string
}

// MountRequest describes one mount to register.
type MountRequest struct {
	Target    string
	Source    string
	Flags     MountFlags
	Bind      bool
	Recursive bool
}

// MountEntry is one registered mount.
type MountEntry struct {
	Target    string
	Source    string
	Flags     MountFlags
	Bind      bool
	Recursive bool
	ReadOnly  bool
	Remounts  int
}

// RemountStats reports the current mount table.
type RemountStats struct {
	Mounts   int
	ReadOnly int
	Bind     int
	Remounts int
	Rejected int
}

// RemountPolicyGuard owns the mount table and enforces the policy.
type RemountPolicyGuard struct {
	policy   MountPolicy
	mu       sync.Mutex
	entries  map[string]MountEntry
	rejected int
}

// NewRemountPolicyGuard builds an empty mount table with the given policy.
func NewRemountPolicyGuard(policy MountPolicy) *RemountPolicyGuard {
	return &RemountPolicyGuard{
		policy:  policy,
		entries: make(map[string]MountEntry),
	}
}

// Policy returns the policy the guard was built with.
func (g *RemountPolicyGuard) Policy() MountPolicy {
	return g.policy
}

// RegisterMount registers one mount after validating its flags.
func (g *RemountPolicyGuard) RegisterMount(req MountRequest) (MountEntry, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if !validRequestPath(req.Target) || req.Source == "" || strings.IndexByte(req.Source, 0) >= 0 {
		g.rejected++
		return MountEntry{}, ErrInvalidRequest
	}
	if err := validateShape(req.Flags, req.Bind, req.Recursive); err != nil {
		g.rejected++
		return MountEntry{}, err
	}
	if g.violatesPrefixPolicy(req.Target, req.Flags) {
		g.rejected++
		return MountEntry{}, ErrPolicyViolation
	}
	if g.policy.MaxMounts > 0 && len(g.entries) >= g.policy.MaxMounts {
		g.rejected++
		return MountEntry{}, ErrMountBudget
	}
	if _, exists := g.entries[req.Target]; exists {
		g.rejected++
		return MountEntry{}, ErrMountExists
	}
	if req.Bind {
		source, ok := g.entries[req.Source]
		if !ok {
			g.rejected++
			return MountEntry{}, ErrSourceNotFound
		}
		if source.Flags&RestrictionMask&^req.Flags != 0 {
			g.rejected++
			return MountEntry{}, ErrPolicyViolation
		}
	}

	entry := MountEntry{
		Target:    req.Target,
		Source:    req.Source,
		Flags:     req.Flags,
		Bind:      req.Bind,
		Recursive: req.Recursive,
		ReadOnly:  req.Flags&MountReadOnly != 0,
	}
	g.entries[entry.Target] = entry
	return entry, nil
}

// Remount narrows the restriction flags of one mount.
func (g *RemountPolicyGuard) Remount(target string, flags MountFlags) (MountEntry, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	entry, ok := g.entries[target]
	if !ok {
		g.rejected++
		return MountEntry{}, ErrMountNotFound
	}
	if flags&^RestrictionMask != 0 {
		g.rejected++
		return MountEntry{}, ErrInvalidFlags
	}

	current := entry.Flags & RestrictionMask
	if current&^flags != 0 {
		g.rejected++
		return MountEntry{}, ErrWidening
	}
	if flags == current {
		return entry, nil
	}

	entry.Flags = (entry.Flags & (MountBind | MountRecursive)) | flags
	entry.ReadOnly = flags&MountReadOnly != 0
	entry.Remounts++
	g.entries[target] = entry
	return entry, nil
}

// Lookup returns a copy of one mount entry.
func (g *RemountPolicyGuard) Lookup(target string) (MountEntry, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	entry, ok := g.entries[target]
	return entry, ok
}

// List returns all mount entries sorted by target.
func (g *RemountPolicyGuard) List() []MountEntry {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.sortedEntriesLocked()
}

// Unmount removes one mount entry.
func (g *RemountPolicyGuard) Unmount(target string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.entries[target]; !ok {
		g.rejected++
		return ErrMountNotFound
	}
	delete(g.entries, target)
	return nil
}

// Stats reports the mount table.
func (g *RemountPolicyGuard) Stats() RemountStats {
	g.mu.Lock()
	defer g.mu.Unlock()

	stats := RemountStats{Mounts: len(g.entries), Rejected: g.rejected}
	for _, entry := range g.entries {
		if entry.ReadOnly {
			stats.ReadOnly++
		}
		if entry.Bind {
			stats.Bind++
		}
		stats.Remounts += entry.Remounts
	}
	return stats
}

// Snapshot exports the mount table.
func (g *RemountPolicyGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	snap := guardSnapshot{
		Entries:  g.sortedEntriesLocked(),
		Rejected: g.rejected,
	}
	return json.Marshal(snap)
}

// Restore replaces the whole mount table from a snapshot.
func (g *RemountPolicyGuard) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snap guardSnapshot
	if err := json.Unmarshal(data, &snap); err != nil || len(snap.Entries) == 0 {
		return ErrBadSnapshot
	}

	validated := make(map[string]MountEntry, len(snap.Entries))
	for _, entry := range snap.Entries {
		if !validRequestPath(entry.Target) || entry.Source == "" || strings.IndexByte(entry.Source, 0) >= 0 {
			return ErrBadSnapshot
		}
		if err := validateShape(entry.Flags, entry.Bind, entry.Recursive); err != nil {
			return ErrBadSnapshot
		}
		if g.violatesPrefixPolicy(entry.Target, entry.Flags) {
			return ErrBadSnapshot
		}
		if _, dup := validated[entry.Target]; dup {
			return ErrBadSnapshot
		}
		entry.ReadOnly = entry.Flags&MountReadOnly != 0
		validated[entry.Target] = entry
	}
	for _, entry := range validated {
		if !entry.Bind {
			continue
		}
		source, ok := validated[entry.Source]
		if !ok {
			return ErrBadSnapshot
		}
		if source.Flags&RestrictionMask&^entry.Flags != 0 {
			return ErrBadSnapshot
		}
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.entries = validated
	g.rejected = snap.Rejected
	return nil
}

// guardSnapshot is the on-wire representation of the mount table.
type guardSnapshot struct {
	Entries  []MountEntry `json:"entries"`
	Rejected int          `json:"rejected"`
}

func validRequestPath(target string) bool {
	return target != "" && target[0] == '/' && strings.IndexByte(target, 0) < 0
}

func validateShape(flags MountFlags, bind, recursive bool) error {
	if flags&^KnownMountFlags != 0 {
		return ErrInvalidFlags
	}
	hasBind := flags&MountBind != 0
	hasRecursive := flags&MountRecursive != 0
	if hasBind != bind || hasRecursive != recursive {
		return ErrInvalidFlags
	}
	if hasRecursive && !hasBind {
		return ErrInvalidFlags
	}
	return nil
}

func pathWithin(target, prefix string) bool {
	return target == prefix || strings.HasPrefix(target, prefix+"/")
}

func (g *RemountPolicyGuard) violatesPrefixPolicy(target string, flags MountFlags) bool {
	if flags&MountReadOnly == 0 {
		for _, prefix := range g.policy.ReadOnlyPrefixes {
			if pathWithin(target, prefix) {
				return true
			}
		}
	}
	if flags&MountNoExec == 0 {
		for _, prefix := range g.policy.NoExecPrefixes {
			if pathWithin(target, prefix) {
				return true
			}
		}
	}
	if flags&MountNoSuid == 0 {
		for _, prefix := range g.policy.NoSuidPrefixes {
			if pathWithin(target, prefix) {
				return true
			}
		}
	}
	return false
}

func (g *RemountPolicyGuard) sortedEntriesLocked() []MountEntry {
	entries := make([]MountEntry, 0, len(g.entries))
	for _, entry := range g.entries {
		entries = append(entries, entry)
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Target < entries[j].Target
	})
	return entries
}
