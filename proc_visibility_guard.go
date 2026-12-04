package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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

// ProcVisibilityGuard owns namespaces, processes and the visibility policies
// applied to them.
type ProcVisibilityGuard struct {
	mu sync.Mutex
}

// NewProcVisibilityGuard builds an empty visibility guard.
func NewProcVisibilityGuard() *ProcVisibilityGuard {
	return &ProcVisibilityGuard{}
}

// RegisterNamespace registers one namespace identifier.
func (g *ProcVisibilityGuard) RegisterNamespace(ns string) error {
	return errNotImplemented
}

// AddProcess registers one process in an existing namespace.
func (g *ProcVisibilityGuard) AddProcess(pid int, namespace, owner, name string) error {
	return errNotImplemented
}

// RemoveProcess removes one process from the table.
func (g *ProcVisibilityGuard) RemoveProcess(pid int) error {
	return errNotImplemented
}

// ApplyPolicy applies a visibility policy to one namespace and returns the new
// generation.
func (g *ProcVisibilityGuard) ApplyPolicy(namespace string, allowUsers []string) (int, error) {
	return 0, errNotImplemented
}

// RevokePolicy revokes the visibility policy of one namespace.
func (g *ProcVisibilityGuard) RevokePolicy(namespace string) error {
	return errNotImplemented
}

// Policy returns one visibility policy by namespace.
func (g *ProcVisibilityGuard) Policy(namespace string) (VisibilityPolicy, bool) {
	return VisibilityPolicy{}, false
}

// Visible reports whether one process is visible to the requester and returns
// its metadata only when it is visible.
func (g *ProcVisibilityGuard) Visible(requesterNamespace, requesterUser string, pid int) (ProcessInfo, bool, error) {
	return ProcessInfo{}, false, errNotImplemented
}

// ListVisible returns the visible processes of the requester namespace in
// ascending process number order.
func (g *ProcVisibilityGuard) ListVisible(requesterNamespace, requesterUser string) ([]ProcessInfo, error) {
	return nil, errNotImplemented
}

// Stats reports namespace, process and policy occupancy plus check counters.
func (g *ProcVisibilityGuard) Stats() VisibilityStats {
	return VisibilityStats{}
}

// Snapshot exports namespaces, processes, policies and check counters.
func (g *ProcVisibilityGuard) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole visibility state from a snapshot.
func (g *ProcVisibilityGuard) Restore(data []byte) error {
	return errNotImplemented
}
