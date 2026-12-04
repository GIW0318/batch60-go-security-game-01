package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Errors reported while registering components and resolving identities.
var (
	ErrInvalidComponent  = errors.New("invalid component")
	ErrInvalidVersion    = errors.New("invalid version")
	ErrComponentExists   = errors.New("component already exists")
	ErrComponentNotFound = errors.New("component not found")
	ErrIdentityNotFound  = errors.New("identity not found")
	ErrComponentBudget   = errors.New("component budget exhausted")
	ErrIdentityBudget    = errors.New("identity budget exhausted")
	ErrBadSnapshot       = errors.New("malformed component snapshot")
)

const (
	snapshotFormat  = "component-identity-resolver"
	snapshotVersion = 1
	identityPrefix  = "identity-"
)

// ResolverConfig carries the bounds on components and identities.
type ResolverConfig struct {
	MaxComponents int
	MaxIdentities int
}

// IdentityState is the merge state of one component identity.
type IdentityState string

const (
	IdentityCandidate     IdentityState = "candidate"
	IdentityMerged        IdentityState = "merged"
	IdentityDistinguished IdentityState = "distinguished"
)

// Component is one component reported by a scanner with its version interval.
type Component struct {
	ID          string
	Namespace   string
	Name        string
	VersionLow  string
	VersionHigh string
}

// Identity is one resolved component identity.
type Identity struct {
	ID          string
	Namespace   string
	Name        string
	VersionLow  string
	VersionHigh string
	State       IdentityState
	Components  int
}

// ResolverStats reports components, identities and state counts.
type ResolverStats struct {
	Components    int
	Identities    int
	Candidate     int
	Merged        int
	Distinguished int
	Removed       int
}

type identityRecord struct {
	id            string
	namespace     string
	name          string
	versionLow    string
	versionHigh   string
	distinguished bool
	components    map[string]struct{}
}

func (rec *identityRecord) state() IdentityState {
	if rec.distinguished {
		return IdentityDistinguished
	}
	if len(rec.components) > 1 {
		return IdentityMerged
	}
	return IdentityCandidate
}

func (rec *identityRecord) public() Identity {
	return Identity{
		ID:          rec.id,
		Namespace:   rec.namespace,
		Name:        rec.name,
		VersionLow:  rec.versionLow,
		VersionHigh: rec.versionHigh,
		State:       rec.state(),
		Components:  len(rec.components),
	}
}

// ComponentIdentityResolver owns components and the identities they resolve
// into.
type ComponentIdentityResolver struct {
	cfg ResolverConfig
	mu  sync.RWMutex

	components        map[string]Component
	componentIdentity map[string]string
	identities        map[string]*identityRecord
	nextIdentity      uint64
	removed           int
}

// NewComponentIdentityResolver builds an empty resolver with the given bounds.
func NewComponentIdentityResolver(cfg ResolverConfig) *ComponentIdentityResolver {
	return &ComponentIdentityResolver{
		cfg:               cfg,
		components:        make(map[string]Component),
		componentIdentity: make(map[string]string),
		identities:        make(map[string]*identityRecord),
		nextIdentity:      1,
	}
}

// Config returns the limits the resolver was built with.
func (r *ComponentIdentityResolver) Config() ResolverConfig {
	return r.cfg
}

// AddComponent registers one component and returns its identity.
func (r *ComponentIdentityResolver) AddComponent(c Component) (Identity, error) {
	if strings.TrimSpace(c.ID) == "" || strings.TrimSpace(c.Namespace) == "" || strings.TrimSpace(c.Name) == "" {
		return Identity{}, ErrInvalidComponent
	}

	lowParts, err := parseVersion(c.VersionLow)
	if err != nil {
		return Identity{}, ErrInvalidVersion
	}
	high := c.VersionHigh
	if high == "" {
		high = c.VersionLow
	} else {
		highParts, parseErr := parseVersion(high)
		if parseErr != nil {
			return Identity{}, ErrInvalidVersion
		}
		if compareParsed(lowParts, highParts) > 0 {
			return Identity{}, ErrInvalidComponent
		}
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.components[c.ID]; exists {
		return Identity{}, ErrComponentExists
	}
	if len(r.components) >= r.cfg.MaxComponents {
		return Identity{}, ErrComponentBudget
	}

	matches := r.matchingIdentitiesLocked(c.Namespace, c.Name, c.VersionLow, high)
	if len(matches) == 0 {
		if len(r.identities) >= r.cfg.MaxIdentities {
			return Identity{}, ErrIdentityBudget
		}

		id := r.allocateIdentityIDLocked()
		rec := &identityRecord{
			id:         id,
			namespace:  c.Namespace,
			name:       c.Name,
			components: make(map[string]struct{}),
		}
		r.components[c.ID] = c
		r.componentIdentity[c.ID] = id
		rec.components[c.ID] = struct{}{}
		r.recomputeRangeLocked(rec)
		r.identities[id] = rec
		return rec.public(), nil
	}

	retained := matches[0]
	for _, rec := range matches[1:] {
		for componentID := range rec.components {
			retained.components[componentID] = struct{}{}
			r.componentIdentity[componentID] = retained.id
		}
		delete(r.identities, rec.id)
	}

	r.components[c.ID] = c
	r.componentIdentity[c.ID] = retained.id
	retained.components[c.ID] = struct{}{}
	r.recomputeRangeLocked(retained)
	return retained.public(), nil
}

// RemoveComponent removes one component from its identity.
func (r *ComponentIdentityResolver) RemoveComponent(componentID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.components[componentID]; !ok {
		return ErrComponentNotFound
	}
	identityID, ok := r.componentIdentity[componentID]
	if !ok {
		return ErrComponentNotFound
	}
	rec, ok := r.identities[identityID]
	if !ok {
		return ErrComponentNotFound
	}

	delete(r.components, componentID)
	delete(r.componentIdentity, componentID)
	delete(rec.components, componentID)
	r.removed++

	if len(rec.components) == 0 {
		delete(r.identities, identityID)
		return nil
	}
	r.recomputeRangeLocked(rec)
	return nil
}

// Lookup returns one identity by identifier.
func (r *ComponentIdentityResolver) Lookup(identityID string) (Identity, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	rec, ok := r.identities[identityID]
	if !ok {
		return Identity{}, false
	}
	return rec.public(), true
}

// Identities returns every identity ordered by identifier.
func (r *ComponentIdentityResolver) Identities() []Identity {
	r.mu.RLock()
	defer r.mu.RUnlock()

	ids := make([]string, 0, len(r.identities))
	for id := range r.identities {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	result := make([]Identity, 0, len(ids))
	for _, id := range ids {
		result = append(result, r.identities[id].public())
	}
	return result
}

// Components returns every component ordered by identifier.
func (r *ComponentIdentityResolver) Components() []Component {
	r.mu.RLock()
	defer r.mu.RUnlock()

	ids := make([]string, 0, len(r.components))
	for id := range r.components {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	result := make([]Component, 0, len(ids))
	for _, id := range ids {
		result = append(result, r.components[id])
	}
	return result
}

// Distinguish marks one identity as explicitly distinct and closes automatic
// merging for it.
func (r *ComponentIdentityResolver) Distinguish(identityID string) error {
	if strings.TrimSpace(identityID) == "" {
		return ErrInvalidComponent
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	rec, ok := r.identities[identityID]
	if !ok {
		return ErrIdentityNotFound
	}
	rec.distinguished = true
	return nil
}

// CompareVersions compares two dotted numeric versions.
func (r *ComponentIdentityResolver) CompareVersions(a, b string) (int, error) {
	left, err := parseVersion(a)
	if err != nil {
		return 0, ErrInvalidVersion
	}
	right, err := parseVersion(b)
	if err != nil {
		return 0, ErrInvalidVersion
	}
	return compareParsed(left, right), nil
}

// Stats reports component, identity and state counts.
func (r *ComponentIdentityResolver) Stats() ResolverStats {
	r.mu.RLock()
	defer r.mu.RUnlock()

	stats := ResolverStats{
		Components: len(r.components),
		Identities: len(r.identities),
		Removed:    r.removed,
	}
	for _, rec := range r.identities {
		switch rec.state() {
		case IdentityCandidate:
			stats.Candidate++
		case IdentityMerged:
			stats.Merged++
		case IdentityDistinguished:
			stats.Distinguished++
		}
	}
	return stats
}

type snapshotIdentity struct {
	ID          string        `json:"id"`
	Namespace   string        `json:"namespace"`
	Name        string        `json:"name"`
	VersionLow  string        `json:"versionLow"`
	VersionHigh string        `json:"versionHigh"`
	State       IdentityState `json:"state"`
	Components  []string      `json:"components"`
}

type resolverSnapshot struct {
	Format       string             `json:"format"`
	Version      int                `json:"version"`
	Components   []Component        `json:"components"`
	Identities   []snapshotIdentity `json:"identities"`
	NextIdentity uint64             `json:"nextIdentity"`
	Removed      int                `json:"removed"`
}

// Snapshot exports components, identities and counters.
func (r *ComponentIdentityResolver) Snapshot() ([]byte, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	snapshot := resolverSnapshot{
		Format:       snapshotFormat,
		Version:      snapshotVersion,
		Components:   make([]Component, 0, len(r.components)),
		Identities:   make([]snapshotIdentity, 0, len(r.identities)),
		NextIdentity: r.nextIdentity,
		Removed:      r.removed,
	}

	componentIDs := make([]string, 0, len(r.components))
	for id := range r.components {
		componentIDs = append(componentIDs, id)
	}
	sort.Strings(componentIDs)
	for _, id := range componentIDs {
		snapshot.Components = append(snapshot.Components, r.components[id])
	}

	identityIDs := make([]string, 0, len(r.identities))
	for id := range r.identities {
		identityIDs = append(identityIDs, id)
	}
	sort.Strings(identityIDs)
	for _, id := range identityIDs {
		rec := r.identities[id]
		members := make([]string, 0, len(rec.components))
		for componentID := range rec.components {
			members = append(members, componentID)
		}
		sort.Strings(members)
		snapshot.Identities = append(snapshot.Identities, snapshotIdentity{
			ID:          rec.id,
			Namespace:   rec.namespace,
			Name:        rec.name,
			VersionLow:  rec.versionLow,
			VersionHigh: rec.versionHigh,
			State:       rec.state(),
			Components:  members,
		})
	}

	return json.Marshal(snapshot)
}

// Restore replaces the whole resolver state from a snapshot.
func (r *ComponentIdentityResolver) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	const maxSnapshotSize = 64 << 20
	if len(data) > maxSnapshotSize {
		return ErrBadSnapshot
	}

	var snapshot resolverSnapshot
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&snapshot); err != nil {
		return ErrBadSnapshot
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return ErrBadSnapshot
	}
	if snapshot.Format != snapshotFormat || snapshot.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if snapshot.NextIdentity == 0 || snapshot.Removed < 0 {
		return ErrBadSnapshot
	}

	components := make(map[string]Component, len(snapshot.Components))
	for _, c := range snapshot.Components {
		if strings.TrimSpace(c.ID) == "" || strings.TrimSpace(c.Namespace) == "" || strings.TrimSpace(c.Name) == "" {
			return ErrBadSnapshot
		}
		if _, duplicate := components[c.ID]; duplicate {
			return ErrBadSnapshot
		}
		lowParts, err := parseVersion(c.VersionLow)
		if err != nil {
			return ErrBadSnapshot
		}
		if c.VersionHigh != "" {
			highParts, err := parseVersion(c.VersionHigh)
			if err != nil || compareParsed(lowParts, highParts) > 0 {
				return ErrBadSnapshot
			}
		}
		components[c.ID] = c
	}

	identities := make(map[string]*identityRecord, len(snapshot.Identities))
	componentIdentity := make(map[string]string, len(components))
	var largestGeneration uint64
	for _, stored := range snapshot.Identities {
		if stored.ID == "" || strings.TrimSpace(stored.Namespace) == "" || strings.TrimSpace(stored.Name) == "" {
			return ErrBadSnapshot
		}
		if _, duplicate := identities[stored.ID]; duplicate {
			return ErrBadSnapshot
		}
		generation, ok := identityGeneration(stored.ID)
		if !ok || generation == 0 {
			return ErrBadSnapshot
		}
		if generation > largestGeneration {
			largestGeneration = generation
		}
		if len(stored.Components) == 0 {
			return ErrBadSnapshot
		}

		rec := &identityRecord{
			id:            stored.ID,
			namespace:     stored.Namespace,
			name:          stored.Name,
			versionLow:    stored.VersionLow,
			versionHigh:   stored.VersionHigh,
			distinguished: stored.State == IdentityDistinguished,
			components:    make(map[string]struct{}, len(stored.Components)),
		}
		if _, err := parseVersion(rec.versionLow); err != nil {
			return ErrBadSnapshot
		}
		highParts, err := parseVersion(rec.versionHigh)
		if err != nil {
			return ErrBadSnapshot
		}
		lowParts, _ := parseVersion(rec.versionLow)
		if compareParsed(lowParts, highParts) > 0 {
			return ErrBadSnapshot
		}

		for _, componentID := range stored.Components {
			if _, duplicate := rec.components[componentID]; duplicate {
				return ErrBadSnapshot
			}
			component, ok := components[componentID]
			if !ok {
				return ErrBadSnapshot
			}
			if component.Namespace != stored.Namespace || component.Name != stored.Name {
				return ErrBadSnapshot
			}
			if _, alreadyAssigned := componentIdentity[componentID]; alreadyAssigned {
				return ErrBadSnapshot
			}
			rec.components[componentID] = struct{}{}
			componentIdentity[componentID] = stored.ID
		}

		switch stored.State {
		case IdentityDistinguished:
			rec.distinguished = true
		case IdentityMerged:
			if rec.distinguished || len(rec.components) < 2 {
				return ErrBadSnapshot
			}
		case IdentityCandidate:
			if rec.distinguished || len(rec.components) != 1 {
				return ErrBadSnapshot
			}
		default:
			return ErrBadSnapshot
		}

		low, high := unionRange(components, rec.components)
		if low != rec.versionLow || high != rec.versionHigh {
			return ErrBadSnapshot
		}
		identities[stored.ID] = rec
	}
	if len(componentIdentity) != len(components) {
		return ErrBadSnapshot
	}
	if snapshot.NextIdentity <= largestGeneration {
		return ErrBadSnapshot
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.components = components
	r.componentIdentity = componentIdentity
	r.identities = identities
	r.nextIdentity = snapshot.NextIdentity
	r.removed = snapshot.Removed
	return nil
}

func (r *ComponentIdentityResolver) matchingIdentitiesLocked(namespace, name, low, high string) []*identityRecord {
	ids := make([]string, 0, len(r.identities))
	for id := range r.identities {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	matches := make([]*identityRecord, 0)
	for _, id := range ids {
		rec := r.identities[id]
		if rec.distinguished || rec.namespace != namespace || rec.name != name {
			continue
		}
		if rangesOverlap(rec.versionLow, rec.versionHigh, low, high) {
			matches = append(matches, rec)
		}
	}
	return matches
}

func (r *ComponentIdentityResolver) allocateIdentityIDLocked() string {
	id := fmt.Sprintf("%s%06d", identityPrefix, r.nextIdentity)
	r.nextIdentity++
	return id
}

func (r *ComponentIdentityResolver) recomputeRangeLocked(rec *identityRecord) {
	rec.versionLow, rec.versionHigh = unionRange(r.components, rec.components)
}

func unionRange(components map[string]Component, componentIDs map[string]struct{}) (string, string) {
	ids := make([]string, 0, len(componentIDs))
	for id := range componentIDs {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	var low, high string
	for index, id := range ids {
		component := components[id]
		componentLow := component.VersionLow
		componentHigh := component.VersionHigh
		if componentHigh == "" {
			componentHigh = componentLow
		}
		if index == 0 {
			low, high = componentLow, componentHigh
			continue
		}
		if cmp, err := compareVersionStrings(componentLow, low); err == nil && cmp < 0 {
			low = componentLow
		}
		if cmp, err := compareVersionStrings(componentHigh, high); err == nil && cmp > 0 {
			high = componentHigh
		}
	}
	return low, high
}

func rangesOverlap(lowA, highA, lowB, highB string) bool {
	cmp, err := compareVersionStrings(highA, lowB)
	if err != nil || cmp < 0 {
		return false
	}
	cmp, err = compareVersionStrings(lowA, highB)
	if err != nil {
		return false
	}
	return cmp <= 0
}

func compareVersionStrings(a, b string) (int, error) {
	left, err := parseVersion(a)
	if err != nil {
		return 0, err
	}
	right, err := parseVersion(b)
	if err != nil {
		return 0, err
	}
	return compareParsed(left, right), nil
}

func parseVersion(version string) ([]*big.Int, error) {
	if version == "" {
		return nil, ErrInvalidVersion
	}
	parts := strings.Split(version, ".")
	result := make([]*big.Int, 0, len(parts))
	for _, part := range parts {
		if part == "" {
			return nil, ErrInvalidVersion
		}
		for _, character := range part {
			if character < '0' || character > '9' {
				return nil, ErrInvalidVersion
			}
		}
		value, ok := new(big.Int).SetString(part, 10)
		if !ok {
			return nil, ErrInvalidVersion
		}
		result = append(result, value)
	}
	return result, nil
}

func compareParsed(left, right []*big.Int) int {
	length := len(left)
	if len(right) > length {
		length = len(right)
	}
	zero := new(big.Int)
	for index := 0; index < length; index++ {
		var a, b *big.Int
		if index < len(left) {
			a = left[index]
		} else {
			a = zero
		}
		if index < len(right) {
			b = right[index]
		} else {
			b = zero
		}
		if cmp := a.Cmp(b); cmp != 0 {
			return cmp
		}
	}
	return 0
}

func identityGeneration(id string) (uint64, bool) {
	if !strings.HasPrefix(id, identityPrefix) {
		return 0, false
	}
	number := strings.TrimPrefix(id, identityPrefix)
	if number == "" {
		return 0, false
	}
	generation, err := strconv.ParseUint(number, 10, 64)
	if err != nil {
		return 0, false
	}
	return generation, true
}
