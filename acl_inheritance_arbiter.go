package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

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

const (
	rootPath = "/"

	tagUser       = "user"
	tagNamedUser  = "named_user"
	tagGroup      = "group"
	tagNamedGroup = "named_group"
	tagMask       = "mask"
	tagOther      = "other"

	snapshotKind    = "gsb/batch60-go-safety-sys-06/AclInheritanceArbiter"
	snapshotVersion = 1
)

type permissionBits uint8

const (
	permRead permissionBits = 1 << iota
	permWrite
	permExecute
)

type aclNode struct {
	Path           string     `json:"path"`
	Directory      bool       `json:"directory"`
	Owner          string     `json:"owner"`
	Group          string     `json:"group"`
	Access         []AclEntry `json:"access"`
	DefaultEntries []AclEntry `json:"default_entries"`
}

type aclSnapshot struct {
	Kind    string     `json:"kind"`
	Version int        `json:"version"`
	Checks  int        `json:"checks"`
	Nodes   []*aclNode `json:"nodes"`
}

// AclInheritanceArbiter owns a virtual object tree with access and default
// ACL entries.
type AclInheritanceArbiter struct {
	mu     sync.Mutex
	nodes  map[string]*aclNode
	checks int
}

// NewAclInheritanceArbiter builds an object tree whose only entry is the root
// directory.
func NewAclInheritanceArbiter() *AclInheritanceArbiter {
	root := &aclNode{
		Path:      rootPath,
		Directory: true,
		Access:    baseDirectoryAccess(),
	}
	return &AclInheritanceArbiter{
		nodes: map[string]*aclNode{rootPath: root},
	}
}

// CreateDir creates one directory below an existing directory and inherits the
// parent default entries.
func (a *AclInheritanceArbiter) CreateDir(path, parent, owner, group string) error {
	return a.createObject(path, parent, owner, group, true)
}

// CreateFile creates one regular file below an existing directory and inherits
// the parent default entries.
func (a *AclInheritanceArbiter) CreateFile(path, parent, owner, group string) error {
	return a.createObject(path, parent, owner, group, false)
}

// SetAccess replaces the access entries of one object.
func (a *AclInheritanceArbiter) SetAccess(path string, entries []AclEntry) error {
	canonical, err := canonicalACL(entries)
	if err != nil {
		return err
	}
	canonical = withComputedMask(canonical)

	a.mu.Lock()
	defer a.mu.Unlock()

	node := a.nodes[path]
	if node == nil {
		return ErrPathNotFound
	}
	node.Access = canonical
	return nil
}

// SetDefault replaces the default entries of one directory.
func (a *AclInheritanceArbiter) SetDefault(path string, entries []AclEntry) error {
	canonical, err := canonicalACL(entries)
	if err != nil {
		return err
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	node := a.nodes[path]
	if node == nil {
		return ErrPathNotFound
	}
	if !node.Directory {
		return ErrNotDir
	}
	node.DefaultEntries = canonical
	return nil
}

// RemoveDefault drops the default entries of one directory.
func (a *AclInheritanceArbiter) RemoveDefault(path string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	node := a.nodes[path]
	if node == nil {
		return ErrPathNotFound
	}
	if !node.Directory {
		return ErrNotDir
	}
	if len(node.DefaultEntries) == 0 {
		return ErrInvalidRequest
	}
	node.DefaultEntries = nil
	return nil
}

// GetAccess returns the access entries of one object in canonical order.
func (a *AclInheritanceArbiter) GetAccess(path string) ([]AclEntry, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	node := a.nodes[path]
	if node == nil {
		return nil, ErrPathNotFound
	}
	return cloneEntries(node.Access), nil
}

// GetDefault returns the default entries of one directory in canonical order.
func (a *AclInheritanceArbiter) GetDefault(path string) ([]AclEntry, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	node := a.nodes[path]
	if node == nil {
		return nil, ErrPathNotFound
	}
	if !node.Directory {
		return nil, ErrNotDir
	}
	return cloneEntries(node.DefaultEntries), nil
}

// CheckAccess reports whether the requested permissions are within the
// effective permissions of one subject.
func (a *AclInheritanceArbiter) CheckAccess(path, user string, groups []string, want string) (bool, error) {
	subject := strings.TrimSpace(user)
	if subject == "" || !validPermissionString(want) {
		return false, ErrInvalidRequest
	}
	wanted, _ := parsePermissions(want)

	groupSet := make(map[string]struct{}, len(groups))
	for _, group := range groups {
		group = strings.TrimSpace(group)
		if group != "" {
			groupSet[group] = struct{}{}
		}
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	node := a.nodes[path]
	if node == nil {
		return false, ErrPathNotFound
	}
	a.checks++

	effective := effectivePermissions(node, subject, groupSet)
	return wanted&^effective == 0, nil
}

// Stats reports the object tree occupancy and permission check count.
func (a *AclInheritanceArbiter) Stats() AclStats {
	a.mu.Lock()
	defer a.mu.Unlock()

	stats := AclStats{Checks: a.checks}
	for _, node := range a.nodes {
		if node.Directory {
			stats.Dirs++
			if len(node.DefaultEntries) > 0 {
				stats.Defaults++
			}
		} else {
			stats.Files++
		}
	}
	return stats
}

// Snapshot exports every object, its owner, group, access entries and default
// entries, plus the permission check count.
func (a *AclInheritanceArbiter) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	nodes := make([]*aclNode, 0, len(a.nodes))
	for _, node := range a.nodes {
		nodes = append(nodes, node)
	}
	sort.Slice(nodes, func(i, j int) bool {
		return nodes[i].Path < nodes[j].Path
	})

	snapshot := aclSnapshot{
		Kind:    snapshotKind,
		Version: snapshotVersion,
		Checks:  a.checks,
		Nodes:   nodes,
	}
	return json.Marshal(snapshot)
}

// Restore replaces the whole object tree from a snapshot.
func (a *AclInheritanceArbiter) Restore(data []byte) error {
	nodes, checks, err := decodeSnapshot(data)
	if err != nil {
		return err
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	a.nodes = nodes
	a.checks = checks
	return nil
}

func (a *AclInheritanceArbiter) createObject(path, parent, owner, group string, directory bool) error {
	owner = strings.TrimSpace(owner)
	group = strings.TrimSpace(group)
	if owner == "" || group == "" {
		return ErrInvalidRequest
	}
	if !strings.HasPrefix(path, rootPath) {
		return ErrInvalidRequest
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	if _, exists := a.nodes[path]; exists {
		return ErrPathExists
	}

	derivedParent, name, ok := splitAbsolutePath(path)
	if !ok || name == "" || derivedParent != parent {
		return ErrInvalidRequest
	}

	parentNode := a.nodes[derivedParent]
	if parentNode == nil {
		return ErrPathNotFound
	}
	if !parentNode.Directory {
		return ErrNotDir
	}

	var access []AclEntry
	var defaultEntries []AclEntry
	if len(parentNode.DefaultEntries) > 0 {
		access = cloneEntries(parentNode.DefaultEntries)
		if directory {
			defaultEntries = cloneEntries(parentNode.DefaultEntries)
		}
	} else if directory {
		access = baseDirectoryAccess()
	} else {
		access = baseFileAccess()
	}

	a.nodes[path] = &aclNode{
		Path:           path,
		Directory:      directory,
		Owner:          owner,
		Group:          group,
		Access:         access,
		DefaultEntries: defaultEntries,
	}
	return nil
}

func splitAbsolutePath(path string) (string, string, bool) {
	if path == rootPath || !strings.HasPrefix(path, rootPath) {
		return "", "", false
	}
	lastSlash := strings.LastIndexByte(path, '/')
	if lastSlash == 0 {
		return rootPath, path[1:], true
	}
	return path[:lastSlash], path[lastSlash+1:], true
}

func canonicalACL(entries []AclEntry) ([]AclEntry, error) {
	if len(entries) == 0 {
		return nil, ErrInvalidRequest
	}

	canonical := cloneEntries(entries)
	tagCounts := make(map[string]int)
	namedUsers := make(map[string]struct{})
	namedGroups := make(map[string]struct{})

	for _, entry := range canonical {
		if !validPermissionString(entry.Perms) {
			return nil, ErrInvalidRequest
		}

		switch entry.Tag {
		case tagUser, tagGroup, tagOther, tagMask:
			tagCounts[entry.Tag]++
		case tagNamedUser:
			if strings.TrimSpace(entry.Qualifier) == "" {
				return nil, ErrInvalidRequest
			}
			if _, exists := namedUsers[entry.Qualifier]; exists {
				return nil, ErrInvalidRequest
			}
			namedUsers[entry.Qualifier] = struct{}{}
		case tagNamedGroup:
			if strings.TrimSpace(entry.Qualifier) == "" {
				return nil, ErrInvalidRequest
			}
			if _, exists := namedGroups[entry.Qualifier]; exists {
				return nil, ErrInvalidRequest
			}
			namedGroups[entry.Qualifier] = struct{}{}
		default:
			return nil, ErrInvalidRequest
		}
	}

	if tagCounts[tagUser] != 1 || tagCounts[tagGroup] != 1 || tagCounts[tagOther] != 1 || tagCounts[tagMask] > 1 {
		return nil, ErrInvalidRequest
	}

	sort.SliceStable(canonical, func(i, j int) bool {
		return entryLess(canonical[i], canonical[j])
	})
	return canonical, nil
}

func withComputedMask(entries []AclEntry) []AclEntry {
	hasMask := false
	maskPermissions := permissionBits(0)
	for _, entry := range entries {
		switch entry.Tag {
		case tagMask:
			hasMask = true
		case tagGroup, tagNamedUser, tagNamedGroup:
			permissions, _ := parsePermissions(entry.Perms)
			maskPermissions |= permissions
		}
	}
	if hasMask {
		return entries
	}

	entries = append(entries, AclEntry{
		Tag:   tagMask,
		Perms: formatPermissions(maskPermissions),
	})
	sort.SliceStable(entries, func(i, j int) bool {
		return entryLess(entries[i], entries[j])
	})
	return entries
}

func entryLess(left, right AclEntry) bool {
	leftRank := tagRank(left.Tag)
	rightRank := tagRank(right.Tag)
	if leftRank != rightRank {
		return leftRank < rightRank
	}
	if left.Tag == tagNamedUser || left.Tag == tagNamedGroup {
		return left.Qualifier < right.Qualifier
	}
	return false
}

func tagRank(tag string) int {
	switch tag {
	case tagUser:
		return 0
	case tagNamedUser:
		return 1
	case tagGroup:
		return 2
	case tagNamedGroup:
		return 3
	case tagMask:
		return 4
	case tagOther:
		return 5
	default:
		return 6
	}
}

func validPermissionString(permissions string) bool {
	previousRank := -1
	for index := 0; index < len(permissions); index++ {
		rank, ok := permissionRank(permissions[index])
		if !ok || rank <= previousRank {
			return false
		}
		previousRank = rank
	}
	return true
}

func permissionRank(character byte) (int, bool) {
	switch character {
	case 'r':
		return 0, true
	case 'w':
		return 1, true
	case 'x':
		return 2, true
	default:
		return 0, false
	}
}

func parsePermissions(permissions string) (permissionBits, bool) {
	result := permissionBits(0)
	for index := 0; index < len(permissions); index++ {
		switch permissions[index] {
		case 'r':
			result |= permRead
		case 'w':
			result |= permWrite
		case 'x':
			result |= permExecute
		default:
			return 0, false
		}
	}
	return result, true
}

func formatPermissions(permissions permissionBits) string {
	var builder strings.Builder
	if permissions&permRead != 0 {
		builder.WriteByte('r')
	}
	if permissions&permWrite != 0 {
		builder.WriteByte('w')
	}
	if permissions&permExecute != 0 {
		builder.WriteByte('x')
	}
	return builder.String()
}

func effectivePermissions(node *aclNode, subject string, groups map[string]struct{}) permissionBits {
	if subject == node.Owner {
		if entry := findTagEntry(node.Access, tagUser); entry != nil {
			permissions, _ := parsePermissions(entry.Perms)
			return permissions
		}
	}

	if entry := findNamedEntry(node.Access, tagNamedUser, subject); entry != nil {
		permissions, _ := parsePermissions(entry.Perms)
		return permissions & maskPermissionBits(node.Access)
	}

	groupPermissions := permissionBits(0)
	groupClassMatched := false
	if node.Group != "" {
		if _, member := groups[node.Group]; member {
			groupClassMatched = true
			if entry := findTagEntry(node.Access, tagGroup); entry != nil {
				permissions, _ := parsePermissions(entry.Perms)
				groupPermissions |= permissions
			}
		}
	}

	for index := range node.Access {
		entry := &node.Access[index]
		if entry.Tag != tagNamedGroup {
			continue
		}
		if _, member := groups[entry.Qualifier]; member {
			groupClassMatched = true
			permissions, _ := parsePermissions(entry.Perms)
			groupPermissions |= permissions
		}
	}

	if groupClassMatched {
		return groupPermissions & maskPermissionBits(node.Access)
	}

	if entry := findTagEntry(node.Access, tagOther); entry != nil {
		permissions, _ := parsePermissions(entry.Perms)
		return permissions
	}
	return 0
}

func maskPermissionBits(entries []AclEntry) permissionBits {
	if entry := findTagEntry(entries, tagMask); entry != nil {
		permissions, _ := parsePermissions(entry.Perms)
		return permissions
	}
	return permRead | permWrite | permExecute
}

func findTagEntry(entries []AclEntry, tag string) *AclEntry {
	for index := range entries {
		if entries[index].Tag == tag {
			return &entries[index]
		}
	}
	return nil
}

func findNamedEntry(entries []AclEntry, tag, qualifier string) *AclEntry {
	for index := range entries {
		if entries[index].Tag == tag && entries[index].Qualifier == qualifier {
			return &entries[index]
		}
	}
	return nil
}

func baseDirectoryAccess() []AclEntry {
	return []AclEntry{
		{Tag: tagUser, Perms: "rwx"},
		{Tag: tagGroup, Perms: "rx"},
		{Tag: tagOther, Perms: "rx"},
	}
}

func baseFileAccess() []AclEntry {
	return []AclEntry{
		{Tag: tagUser, Perms: "rw"},
		{Tag: tagGroup, Perms: "r"},
		{Tag: tagOther, Perms: "r"},
	}
}

func cloneEntries(entries []AclEntry) []AclEntry {
	cloned := make([]AclEntry, len(entries))
	copy(cloned, entries)
	return cloned
}

func decodeSnapshot(data []byte) (map[string]*aclNode, int, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, 0, ErrBadSnapshot
	}

	var snapshot aclSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return nil, 0, ErrBadSnapshot
	}
	if snapshot.Kind != snapshotKind || snapshot.Version != snapshotVersion || snapshot.Checks < 0 || len(snapshot.Nodes) == 0 {
		return nil, 0, ErrBadSnapshot
	}

	nodes := make(map[string]*aclNode, len(snapshot.Nodes))
	rootFound := false
	for _, node := range snapshot.Nodes {
		if node == nil || !strings.HasPrefix(node.Path, rootPath) {
			return nil, 0, ErrBadSnapshot
		}
		if _, exists := nodes[node.Path]; exists {
			return nil, 0, ErrBadSnapshot
		}
		if node.Path == rootPath {
			if !node.Directory {
				return nil, 0, ErrBadSnapshot
			}
			rootFound = true
		}
		if node.Path != rootPath && (strings.TrimSpace(node.Owner) == "" || strings.TrimSpace(node.Group) == "") {
			return nil, 0, ErrBadSnapshot
		}

		access, err := canonicalACL(node.Access)
		if err != nil {
			return nil, 0, ErrBadSnapshot
		}

		var defaultEntries []AclEntry
		if len(node.DefaultEntries) > 0 {
			defaultEntries, err = canonicalACL(node.DefaultEntries)
			if err != nil {
				return nil, 0, ErrBadSnapshot
			}
		}
		if !node.Directory && len(defaultEntries) > 0 {
			return nil, 0, ErrBadSnapshot
		}

		node.Access = access
		node.DefaultEntries = defaultEntries
		nodes[node.Path] = node
	}
	if !rootFound {
		return nil, 0, ErrBadSnapshot
	}

	for path := range nodes {
		if path == rootPath {
			continue
		}
		parent, _, ok := splitAbsolutePath(path)
		if !ok {
			return nil, 0, ErrBadSnapshot
		}
		parentNode := nodes[parent]
		if parentNode == nil || !parentNode.Directory {
			return nil, 0, ErrBadSnapshot
		}
	}

	return nodes, snapshot.Checks, nil
}
