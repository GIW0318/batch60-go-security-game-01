package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

// Errors reported while registering namespaces, publishing packages and
// resolving dependency paths.
var (
	ErrInvalidNamespace = errors.New("invalid namespace")
	ErrNamespaceExists  = errors.New("namespace already registered")
	ErrNamespaceOwned   = errors.New("namespace owned by another owner")
	ErrNamespaceUnknown = errors.New("namespace not registered")
	ErrInvalidPackage   = errors.New("invalid package spec")
	ErrInvalidVersion   = errors.New("invalid version")
	ErrPackageExists    = errors.New("package already exists")
	ErrPackageNotFound  = errors.New("package not found")
	ErrPackageBudget    = errors.New("package budget exhausted")
	ErrShadowBlocked    = errors.New("package blocked by namespace shadowing")
	ErrPackageBlocked   = errors.New("package blocked by policy")
	ErrAlreadyBlocked   = errors.New("package already blocked")
	ErrBadSnapshot      = errors.New("malformed namespace shadow snapshot")
)

const (
	snapshotFormatName    = "gsb/batch60-go-safety-vuln-06/namespace-shadow-guard"
	snapshotFormatVersion = 1
)

var automaticShadowReason = ErrShadowBlocked.Error()

// Config carries the hard bound on published package records. A non-positive
// value means no bound.
type Config struct {
	MaxPackages int
}

// NamespaceSpec describes one namespace registration.
type NamespaceSpec struct {
	Path     string
	Owner    string
	Official bool
}

// PackageSpec describes one package publication.
type PackageSpec struct {
	Namespace string
	Name      string
	Version   string
	Owner     string
	Scoped    bool
}

// PackageState is the lifecycle of one package record.
type PackageState int

// Package states.
const (
	StateAllowed PackageState = iota
	StateShadowed
	StateBlocked
)

// Package is one published package record.
type Package struct {
	Namespace   string
	Name        string
	Version     string
	Owner       string
	Scoped      bool
	State       PackageState
	BlockReason string
}

// Resolution is the outcome of resolving one dependency path.
type Resolution struct {
	Path    string
	Version string
	Package Package
}

// GuardStats reports namespace, package and resolution counters.
type GuardStats struct {
	OfficialNamespaces  int
	CommunityNamespaces int
	Packages            int
	Allowed             int
	Shadowed            int
	Blocked             int
	Resolutions         int
	Refusals            int
	Rejected            int
}

type packageRecord struct {
	pkg           Package
	shadowBlocked bool
}

type snapshotPayload struct {
	Format     string            `json:"format"`
	Version    int               `json:"version"`
	Namespaces []NamespaceSpec   `json:"namespaces"`
	Packages   []snapshotPackage `json:"packages"`
	Stats      GuardStats        `json:"stats"`
}

type snapshotPackage struct {
	Package
	ShadowBlocked bool `json:"shadowBlocked"`
}

// NamespaceShadowGuard owns namespace registrations, package records and the
// shadowing decisions taken while resolving dependency paths.
type NamespaceShadowGuard struct {
	cfg        Config
	mu         sync.Mutex
	namespaces map[string]NamespaceSpec
	packages   map[string]map[string]*packageRecord
	stats      GuardStats
}

// NewNamespaceShadowGuard builds an empty guard with the given package bound.
func NewNamespaceShadowGuard(cfg Config) *NamespaceShadowGuard {
	return &NamespaceShadowGuard{
		cfg:        cfg,
		namespaces: make(map[string]NamespaceSpec),
		packages:   make(map[string]map[string]*packageRecord),
	}
}

// Config returns the limits the guard was built with.
func (g *NamespaceShadowGuard) Config() Config {
	return g.cfg
}

// RegisterNamespace registers one community namespace or one official
// namespace. Registering the same path again with the same owner and the same
// official flag is accepted; an existing community namespace may be upgraded
// to official when the owner matches.
func (g *NamespaceShadowGuard) RegisterNamespace(spec NamespaceSpec) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if !validNamespacePath(spec.Path) || !nonBlank(spec.Owner) {
		return ErrInvalidNamespace
	}

	if existing, ok := g.namespaces[spec.Path]; ok {
		if existing.Owner != spec.Owner {
			return ErrNamespaceOwned
		}
		if existing.Official == spec.Official {
			return nil
		}
		if existing.Official || !spec.Official {
			return ErrNamespaceExists
		}

		existing.Official = true
		g.namespaces[spec.Path] = existing
		g.stats.CommunityNamespaces--
		g.stats.OfficialNamespaces++
		g.reevaluateShadowStatesLocked()
		return nil
	}

	g.namespaces[spec.Path] = spec
	if spec.Official {
		g.stats.OfficialNamespaces++
		g.reevaluateShadowStatesLocked()
	} else {
		g.stats.CommunityNamespaces++
	}
	return nil
}

// NamespaceOwner reports the owner and registration flag of one namespace.
func (g *NamespaceShadowGuard) NamespaceOwner(path string) (string, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	namespace, ok := g.namespaces[path]
	if !ok {
		return "", false
	}
	return namespace.Owner, true
}

// Publish records one package version and decides whether it shadows an
// official namespace.
func (g *NamespaceShadowGuard) Publish(spec PackageSpec) (Package, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if !nonBlank(spec.Name) || !nonBlank(spec.Owner) {
		return Package{}, ErrInvalidPackage
	}
	if !validThreePartVersion(spec.Version) {
		return Package{}, ErrInvalidVersion
	}
	if _, ok := g.namespaces[spec.Namespace]; !ok {
		return Package{}, ErrNamespaceUnknown
	}

	coordinate := packageCoordinate(spec.Namespace, spec.Name)
	versions := g.packages[coordinate]
	if versions != nil {
		if _, exists := versions[spec.Version]; exists {
			return Package{}, ErrPackageExists
		}
	}
	if g.cfg.MaxPackages > 0 && g.stats.Packages >= g.cfg.MaxPackages {
		return Package{}, ErrPackageBudget
	}

	pkg := Package{
		Namespace: spec.Namespace,
		Name:      spec.Name,
		Version:   spec.Version,
		Owner:     spec.Owner,
		Scoped:    spec.Scoped,
		State:     StateAllowed,
	}
	if g.isShadowedByOfficialLocked(pkg) {
		pkg.State = StateShadowed
	}

	if versions == nil {
		versions = make(map[string]*packageRecord)
		g.packages[coordinate] = versions
	}
	versions[spec.Version] = &packageRecord{pkg: pkg}

	g.stats.Packages++
	if pkg.State == StateAllowed {
		g.stats.Allowed++
	} else {
		g.stats.Shadowed++
	}
	return pkg, nil
}

// Resolve selects the most specific package for a dependency path, honouring
// the requested version when one is given.
func (g *NamespaceShadowGuard) Resolve(path, version string) (Resolution, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if !nonBlank(path) {
		g.stats.Rejected++
		return Resolution{}, ErrInvalidPackage
	}
	if version != "" && !validThreePartVersion(version) {
		g.stats.Rejected++
		return Resolution{}, ErrInvalidVersion
	}
	if g.longestNamespacePrefixLocked(path) == "" {
		g.stats.Rejected++
		return Resolution{}, ErrNamespaceUnknown
	}

	coordinate, versions := g.longestPackageCoordinateLocked(path)
	if coordinate == "" {
		g.stats.Rejected++
		return Resolution{}, ErrPackageNotFound
	}

	record := selectVersionLocked(versions, version)
	if record == nil {
		g.stats.Rejected++
		return Resolution{}, ErrPackageNotFound
	}

	switch record.pkg.State {
	case StateBlocked:
		g.stats.Refusals++
		if record.shadowBlocked {
			return Resolution{}, ErrShadowBlocked
		}
		return Resolution{}, ErrPackageBlocked
	case StateShadowed:
		record.pkg.State = StateBlocked
		record.pkg.BlockReason = automaticShadowReason
		record.shadowBlocked = true
		g.stats.Shadowed--
		g.stats.Blocked++
		g.stats.Refusals++
		return Resolution{}, ErrShadowBlocked
	default:
		g.stats.Resolutions++
		return Resolution{
			Path:    path,
			Version: record.pkg.Version,
			Package: record.pkg,
		}, nil
	}
}

// Inspect returns one package record without changing guard state.
func (g *NamespaceShadowGuard) Inspect(path, version string) (Package, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	record := g.findPackageLocked(path, version)
	if record == nil {
		return Package{}, false
	}
	return record.pkg, true
}

// StateOf returns the state of one package record.
func (g *NamespaceShadowGuard) StateOf(path, version string) (PackageState, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	record := g.findPackageLocked(path, version)
	if record == nil {
		return StateAllowed, false
	}
	return record.pkg.State, true
}

// Block permanently blocks one package record for the given reason.
func (g *NamespaceShadowGuard) Block(path, version, reason string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	record := g.findPackageLocked(path, version)
	if record == nil {
		return ErrPackageNotFound
	}
	if record.pkg.State == StateBlocked {
		return ErrAlreadyBlocked
	}

	previousState := record.pkg.State
	record.pkg.State = StateBlocked
	record.pkg.BlockReason = reason
	record.shadowBlocked = false
	g.stats.Blocked++
	switch previousState {
	case StateAllowed:
		g.stats.Allowed--
	case StateShadowed:
		g.stats.Shadowed--
	}
	return nil
}

// Namespaces returns all registered namespace paths in ascending order.
func (g *NamespaceShadowGuard) Namespaces() []string {
	g.mu.Lock()
	defer g.mu.Unlock()

	paths := make([]string, 0, len(g.namespaces))
	for path := range g.namespaces {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	return paths
}

// Stats reports namespace, package and resolution counters.
func (g *NamespaceShadowGuard) Stats() GuardStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.stats
}

// Snapshot exports namespaces, package records, states and counters.
func (g *NamespaceShadowGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	payload := snapshotPayload{
		Format:     snapshotFormatName,
		Version:    snapshotFormatVersion,
		Namespaces: make([]NamespaceSpec, 0, len(g.namespaces)),
		Packages:   make([]snapshotPackage, 0, g.stats.Packages),
		Stats:      g.stats,
	}

	for _, namespace := range g.namespaces {
		payload.Namespaces = append(payload.Namespaces, namespace)
	}
	sort.Slice(payload.Namespaces, func(i, j int) bool {
		return payload.Namespaces[i].Path < payload.Namespaces[j].Path
	})

	coordinates := make([]string, 0, len(g.packages))
	for coordinate := range g.packages {
		coordinates = append(coordinates, coordinate)
	}
	sort.Strings(coordinates)

	for _, coordinate := range coordinates {
		versions := g.packages[coordinate]
		versionStrings := make([]string, 0, len(versions))
		for version := range versions {
			versionStrings = append(versionStrings, version)
		}
		sort.Strings(versionStrings)
		for _, version := range versionStrings {
			record := versions[version]
			payload.Packages = append(payload.Packages, snapshotPackage{
				Package:       record.pkg,
				ShadowBlocked: record.shadowBlocked,
			})
		}
	}

	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the whole guard state from a snapshot.
func (g *NamespaceShadowGuard) Restore(data []byte) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if len(strings.TrimSpace(string(data))) == 0 {
		return ErrBadSnapshot
	}

	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Format != snapshotFormatName || payload.Version != snapshotFormatVersion {
		return ErrBadSnapshot
	}

	namespaces := make(map[string]NamespaceSpec, len(payload.Namespaces))
	officialCount := 0
	communityCount := 0
	for _, namespace := range payload.Namespaces {
		if !validNamespacePath(namespace.Path) || !nonBlank(namespace.Owner) {
			return ErrBadSnapshot
		}
		if _, exists := namespaces[namespace.Path]; exists {
			return ErrBadSnapshot
		}
		namespaces[namespace.Path] = namespace
		if namespace.Official {
			officialCount++
		} else {
			communityCount++
		}
	}
	if payload.Stats.OfficialNamespaces != officialCount ||
		payload.Stats.CommunityNamespaces != communityCount {
		return ErrBadSnapshot
	}

	packages := make(map[string]map[string]*packageRecord)
	stateCounts := [3]int{}
	for _, snapshotRecord := range payload.Packages {
		pkg := snapshotRecord.Package
		if !nonBlank(pkg.Namespace) || !nonBlank(pkg.Name) || !nonBlank(pkg.Owner) {
			return ErrBadSnapshot
		}
		if !validThreePartVersion(pkg.Version) {
			return ErrBadSnapshot
		}
		if pkg.State < StateAllowed || pkg.State > StateBlocked {
			return ErrBadSnapshot
		}
		if pkg.State != StateBlocked && pkg.BlockReason != "" {
			return ErrBadSnapshot
		}
		if _, ok := namespaces[pkg.Namespace]; !ok {
			return ErrBadSnapshot
		}

		coordinate := packageCoordinate(pkg.Namespace, pkg.Name)
		versions := packages[coordinate]
		if versions == nil {
			versions = make(map[string]*packageRecord)
			packages[coordinate] = versions
		}
		if _, exists := versions[pkg.Version]; exists {
			return ErrBadSnapshot
		}

		packageCopy := pkg
		versions[pkg.Version] = &packageRecord{
			pkg:           packageCopy,
			shadowBlocked: snapshotRecord.ShadowBlocked,
		}
		stateCounts[pkg.State]++
	}

	if payload.Stats.Packages != len(payload.Packages) ||
		payload.Stats.Allowed != stateCounts[StateAllowed] ||
		payload.Stats.Shadowed != stateCounts[StateShadowed] ||
		payload.Stats.Blocked != stateCounts[StateBlocked] ||
		payload.Stats.Resolutions < 0 ||
		payload.Stats.Refusals < 0 ||
		payload.Stats.Rejected < 0 {
		return ErrBadSnapshot
	}

	g.namespaces = namespaces
	g.packages = packages
	g.stats = payload.Stats
	return nil
}

func (g *NamespaceShadowGuard) findPackageLocked(path, version string) *packageRecord {
	versions := g.packages[path]
	if versions == nil {
		return nil
	}
	return versions[version]
}

func (g *NamespaceShadowGuard) longestNamespacePrefixLocked(path string) string {
	best := ""
	for candidate := range g.namespaces {
		if !hasPathPrefix(path, candidate) {
			continue
		}
		if best == "" || pathSegmentCount(candidate) > pathSegmentCount(best) ||
			(pathSegmentCount(candidate) == pathSegmentCount(best) && candidate > best) {
			best = candidate
		}
	}
	return best
}

func (g *NamespaceShadowGuard) longestPackageCoordinateLocked(path string) (string, map[string]*packageRecord) {
	best := ""
	for coordinate := range g.packages {
		if !hasPathPrefix(path, coordinate) {
			continue
		}
		if best == "" || pathSegmentCount(coordinate) > pathSegmentCount(best) ||
			(pathSegmentCount(coordinate) == pathSegmentCount(best) && coordinate > best) {
			best = coordinate
		}
	}
	if best == "" {
		return "", nil
	}
	return best, g.packages[best]
}

func (g *NamespaceShadowGuard) reevaluateShadowStatesLocked() {
	for _, versions := range g.packages {
		for _, record := range versions {
			if record.pkg.State != StateAllowed {
				continue
			}
			if g.isShadowedByOfficialLocked(record.pkg) {
				record.pkg.State = StateShadowed
				g.stats.Allowed--
				g.stats.Shadowed++
			}
		}
	}
}

func (g *NamespaceShadowGuard) isShadowedByOfficialLocked(pkg Package) bool {
	coordinate := packageCoordinate(pkg.Namespace, pkg.Name)
	for officialPath, namespace := range g.namespaces {
		if !namespace.Official {
			continue
		}
		if coordinate == officialPath || isStrictPathPrefix(coordinate, officialPath) {
			return true
		}
		if hasPathPrefix(coordinate, officialPath) && pkg.Owner != namespace.Owner {
			return true
		}
	}
	return false
}

func selectVersionLocked(versions map[string]*packageRecord, requested string) *packageRecord {
	if requested != "" {
		return versions[requested]
	}

	var best *packageRecord
	for _, record := range versions {
		if best == nil || compareVersions(record.pkg.Version, best.pkg.Version) > 0 ||
			(compareVersions(record.pkg.Version, best.pkg.Version) == 0 && record.pkg.Version > best.pkg.Version) {
			best = record
		}
	}
	return best
}

func packageCoordinate(namespace, name string) string {
	return namespace + "/" + name
}

func validNamespacePath(path string) bool {
	if !nonBlank(path) {
		return false
	}
	if strings.HasPrefix(path, "/") || strings.HasSuffix(path, "/") {
		return false
	}
	return !strings.Contains(path, "//")
}

func validThreePartVersion(version string) bool {
	parts := strings.Split(version, ".")
	if len(parts) != 3 {
		return false
	}
	for _, part := range parts {
		if part == "" {
			return false
		}
		for _, character := range part {
			if character < '0' || character > '9' {
				return false
			}
		}
	}
	return true
}

func nonBlank(value string) bool {
	return strings.TrimSpace(value) != ""
}

func hasPathPrefix(path, prefix string) bool {
	return path == prefix || strings.HasPrefix(path, prefix+"/")
}

func isStrictPathPrefix(prefix, path string) bool {
	return strings.HasPrefix(path, prefix+"/")
}

func pathSegmentCount(path string) int {
	return strings.Count(path, "/") + 1
}

func compareVersions(left, right string) int {
	leftParts := strings.Split(left, ".")
	rightParts := strings.Split(right, ".")
	for index := 0; index < 3; index++ {
		if comparison := compareNumericSegments(leftParts[index], rightParts[index]); comparison != 0 {
			return comparison
		}
	}
	return 0
}

func compareNumericSegments(left, right string) int {
	left = strings.TrimLeft(left, "0")
	right = strings.TrimLeft(right, "0")
	if len(left) != len(right) {
		if len(left) > len(right) {
			return 1
		}
		return -1
	}
	if left > right {
		return 1
	}
	if left < right {
		return -1
	}
	return 0
}
