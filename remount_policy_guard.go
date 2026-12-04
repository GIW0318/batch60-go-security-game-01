package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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
	policy MountPolicy
	mu     sync.Mutex
}

// NewRemountPolicyGuard builds an empty mount table with the given policy.
func NewRemountPolicyGuard(policy MountPolicy) *RemountPolicyGuard {
	return &RemountPolicyGuard{policy: policy}
}

// Policy returns the policy the guard was built with.
func (g *RemountPolicyGuard) Policy() MountPolicy {
	return g.policy
}

// RegisterMount registers one mount after validating its flags.
func (g *RemountPolicyGuard) RegisterMount(req MountRequest) (MountEntry, error) {
	return MountEntry{}, errNotImplemented
}

// Remount narrows the restriction flags of one mount.
func (g *RemountPolicyGuard) Remount(target string, flags MountFlags) (MountEntry, error) {
	return MountEntry{}, errNotImplemented
}

// Lookup returns a copy of one mount entry.
func (g *RemountPolicyGuard) Lookup(target string) (MountEntry, bool) {
	return MountEntry{}, false
}

// List returns all mount entries sorted by target.
func (g *RemountPolicyGuard) List() []MountEntry {
	return nil
}

// Unmount removes one mount entry.
func (g *RemountPolicyGuard) Unmount(target string) error {
	return errNotImplemented
}

// Stats reports the mount table.
func (g *RemountPolicyGuard) Stats() RemountStats {
	return RemountStats{}
}

// Snapshot exports the mount table.
func (g *RemountPolicyGuard) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole mount table from a snapshot.
func (g *RemountPolicyGuard) Restore(data []byte) error {
	return errNotImplemented
}
