package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while creating objects, validating ACL entries and checking
// effective permissions.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrPathExists     = errors.New("path already exists")
	ErrPathNotFound   = errors.New("path not found")
	ErrNotDir         = errors.New("not a directory")
	ErrBadSnapshot    = errors.New("malformed acl snapshot")
)

// AclEntry is one access or default ACL entry.
type AclEntry struct {
	Tag       string
	Qualifier string
	Perms     string
}

// AclStats reports the object tree occupancy and the number of permission
// checks performed.
type AclStats struct {
	Dirs     int
	Files    int
	Defaults int
	Checks   int
}

// AclInheritanceArbiter owns a virtual object tree with access and default
// ACL entries.
type AclInheritanceArbiter struct {
	mu sync.Mutex
}

// NewAclInheritanceArbiter builds an object tree whose only entry is the root
// directory.
func NewAclInheritanceArbiter() *AclInheritanceArbiter {
	return &AclInheritanceArbiter{}
}

// CreateDir creates one directory below an existing directory and inherits the
// parent default entries.
func (a *AclInheritanceArbiter) CreateDir(path, parent, owner, group string) error {
	return errNotImplemented
}

// CreateFile creates one regular file below an existing directory and
// inherits the parent default entries.
func (a *AclInheritanceArbiter) CreateFile(path, parent, owner, group string) error {
	return errNotImplemented
}

// SetAccess replaces the access entries of one object.
func (a *AclInheritanceArbiter) SetAccess(path string, entries []AclEntry) error {
	return errNotImplemented
}

// SetDefault replaces the default entries of one directory.
func (a *AclInheritanceArbiter) SetDefault(path string, entries []AclEntry) error {
	return errNotImplemented
}

// RemoveDefault drops the default entries of one directory.
func (a *AclInheritanceArbiter) RemoveDefault(path string) error {
	return errNotImplemented
}

// GetAccess returns the access entries of one object in canonical order.
func (a *AclInheritanceArbiter) GetAccess(path string) ([]AclEntry, error) {
	return nil, errNotImplemented
}

// GetDefault returns the default entries of one directory in canonical order.
func (a *AclInheritanceArbiter) GetDefault(path string) ([]AclEntry, error) {
	return nil, errNotImplemented
}

// CheckAccess reports whether the requested permissions are within the
// effective permissions of one subject.
func (a *AclInheritanceArbiter) CheckAccess(path, user string, groups []string, want string) (bool, error) {
	return false, errNotImplemented
}

// Stats reports the object tree occupancy and permission check count.
func (a *AclInheritanceArbiter) Stats() AclStats {
	return AclStats{}
}

// Snapshot exports every object, its owner, group, access entries and default
// entries, plus the permission check count.
func (a *AclInheritanceArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole object tree from a snapshot.
func (a *AclInheritanceArbiter) Restore(data []byte) error {
	return errNotImplemented
}
