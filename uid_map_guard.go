package task

import (
	"encoding/json"
	"errors"
	"sort"
	"sync"
	"unicode"
)

const (
	rootNamespaceID = "root"
	snapshotVersion = 1
	uint32SpaceSize = uint64(1) << 32
)

// Errors reported while building and querying UID mappings.
var (
	ErrInvalidRequest    = errors.New("invalid request")
	ErrNamespaceExists   = errors.New("namespace already exists")
	ErrNamespaceNotFound = errors.New("namespace not found")
	ErrNamespaceBudget   = errors.New("namespace budget exhausted")
	ErrInvalidRange      = errors.New("invalid id range")
	ErrRangeBudget       = errors.New("range budget exhausted")
	ErrOutsideNotOwned   = errors.New("outside range is not owned by the parent")
	ErrInsideOverlap     = errors.New("inside ranges overlap")
	ErrOutsideOverlap    = errors.New("outside ranges overlap")
	ErrRangeNotFound     = errors.New("range not found")
	ErrRangeInUse        = errors.New("range is referenced by a child namespace")
	ErrRootNamespace     = errors.New("root namespace cannot be removed")
	ErrNamespaceInUse    = errors.New("namespace still has ranges or children")
	ErrBadSnapshot       = errors.New("malformed mapping snapshot")
)

// UidMapConfig carries the owner range and the limits enforced by the guard.
type UidMapConfig struct {
	MaxNamespaces int
	MaxRanges     int
	HostStart     uint32
	HostCount     uint32
}

// UidRange is one inside to outside interval mapping.
type UidRange struct {
	InsideStart  uint32
	OutsideStart uint32
	Count        uint32
}

// NamespaceInfo describes one user namespace.
type NamespaceInfo struct {
	ID     string
	Parent string
	Ranges int
	Mapped uint64
}

// Translation is one resolved identifier pair.
type Translation struct {
	Namespace string
	Inside    uint32
	Outside   uint32
}

// UidMapStats reports the namespace tree and mapping occupancy.
type UidMapStats struct {
	Namespaces int
	Ranges     int
	Mapped     uint64
	Rejected   int
}

type namespaceRecord struct {
	ID     string
	Parent string
	Ranges []UidRange
}

type snapshotNamespace struct {
	ID     string     `json:"id"`
	Parent string     `json:"parent"`
	Ranges []UidRange `json:"ranges"`
}

type guardSnapshot struct {
	Version    int                 `json:"version"`
	Rejected   int                 `json:"rejected"`
	Namespaces []snapshotNamespace `json:"namespaces"`
}

// UidMapGuard owns user namespaces and their UID mappings.
type UidMapGuard struct {
	cfg        UidMapConfig
	mu         sync.Mutex
	namespaces map[string]*namespaceRecord
	rejected   int
}

// NewUidMapGuard builds a guard with the root namespace.
func NewUidMapGuard(cfg UidMapConfig) *UidMapGuard {
	return &UidMapGuard{
		cfg: cfg,
		namespaces: map[string]*namespaceRecord{
			rootNamespaceID: {
				ID:     rootNamespaceID,
				Ranges: []UidRange{},
			},
		},
	}
}

// Config returns the configuration the guard was built with.
func (g *UidMapGuard) Config() UidMapConfig {
	return g.cfg
}

func (g *UidMapGuard) rejectLocked(err error) error {
	g.rejected++
	return err
}

func validNamespaceID(id string) bool {
	if id == "" {
		return false
	}
	for _, r := range id {
		if r == '/' || unicode.IsSpace(r) {
			return false
		}
	}
	return true
}

func validInterval(start, count uint32) bool {
	return count != 0 && uint64(start)+uint64(count) <= uint32SpaceSize
}

func intervalsOverlap(firstStart, firstCount, secondStart, secondCount uint32) bool {
	firstEnd := uint64(firstStart) + uint64(firstCount)
	secondEnd := uint64(secondStart) + uint64(secondCount)
	return uint64(firstStart) < secondEnd && uint64(secondStart) < firstEnd
}

func intervalContains(ownerStart, ownerCount, start, count uint32) bool {
	ownerEnd := uint64(ownerStart) + uint64(ownerCount)
	end := uint64(start) + uint64(count)
	return uint64(start) >= uint64(ownerStart) && end <= ownerEnd
}

func unionContains(ranges []UidRange, start, count uint32) bool {
	targetEnd := uint64(start) + uint64(count)
	cursor := uint64(start)

	for _, candidate := range ranges {
		rangeStart := uint64(candidate.InsideStart)
		rangeEnd := rangeStart + uint64(candidate.Count)
		if rangeEnd <= cursor {
			continue
		}
		if rangeStart > cursor {
			return false
		}
		if rangeEnd >= targetEnd {
			return true
		}
		cursor = rangeEnd
	}
	return cursor >= targetEnd
}

func hasInsideOverlap(ranges []UidRange, start, count uint32) bool {
	for _, candidate := range ranges {
		if intervalsOverlap(candidate.InsideStart, candidate.Count, start, count) {
			return true
		}
	}
	return false
}

func hasOutsideOverlap(ranges []UidRange, start, count uint32) bool {
	for _, candidate := range ranges {
		if intervalsOverlap(candidate.OutsideStart, candidate.Count, start, count) {
			return true
		}
	}
	return false
}

func cloneUidRanges(ranges []UidRange) []UidRange {
	copied := make([]UidRange, len(ranges))
	copy(copied, ranges)
	return copied
}

func (g *UidMapGuard) outsideOwnedLocked(namespace *namespaceRecord, outsideStart, count uint32) bool {
	if namespace.ID == rootNamespaceID {
		return intervalContains(g.cfg.HostStart, g.cfg.HostCount, outsideStart, count)
	}

	parent := g.namespaces[namespace.Parent]
	if parent == nil {
		return false
	}
	return unionContains(parent.Ranges, outsideStart, count)
}

// CreateNamespace registers one child namespace.
func (g *UidMapGuard) CreateNamespace(id, parent string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if !validNamespaceID(id) {
		return g.rejectLocked(ErrInvalidRequest)
	}
	if _, exists := g.namespaces[id]; exists {
		return g.rejectLocked(ErrNamespaceExists)
	}
	if _, ok := g.namespaces[parent]; !ok {
		return g.rejectLocked(ErrNamespaceNotFound)
	}
	if len(g.namespaces) >= g.cfg.MaxNamespaces {
		return g.rejectLocked(ErrNamespaceBudget)
	}

	g.namespaces[id] = &namespaceRecord{
		ID:     id,
		Parent: parent,
		Ranges: []UidRange{},
	}
	return nil
}

// RemoveNamespace removes an empty, unreferenced child namespace.
func (g *UidMapGuard) RemoveNamespace(id string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	namespace, ok := g.namespaces[id]
	if !ok {
		return g.rejectLocked(ErrNamespaceNotFound)
	}
	if id == rootNamespaceID {
		return g.rejectLocked(ErrRootNamespace)
	}
	if len(namespace.Ranges) != 0 {
		return g.rejectLocked(ErrNamespaceInUse)
	}
	for _, candidate := range g.namespaces {
		if candidate.Parent == id {
			return g.rejectLocked(ErrNamespaceInUse)
		}
	}

	delete(g.namespaces, id)
	return nil
}

// MapRange adds one inside to outside interval mapping.
func (g *UidMapGuard) MapRange(nsID string, insideStart, outsideStart, count uint32) (UidRange, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if !validInterval(insideStart, count) || !validInterval(outsideStart, count) {
		return UidRange{}, g.rejectLocked(ErrInvalidRange)
	}

	namespace, ok := g.namespaces[nsID]
	if !ok {
		return UidRange{}, g.rejectLocked(ErrNamespaceNotFound)
	}
	if len(namespace.Ranges) >= g.cfg.MaxRanges {
		return UidRange{}, g.rejectLocked(ErrRangeBudget)
	}
	if !g.outsideOwnedLocked(namespace, outsideStart, count) {
		return UidRange{}, g.rejectLocked(ErrOutsideNotOwned)
	}
	if hasInsideOverlap(namespace.Ranges, insideStart, count) {
		return UidRange{}, g.rejectLocked(ErrInsideOverlap)
	}
	if hasOutsideOverlap(namespace.Ranges, outsideStart, count) {
		return UidRange{}, g.rejectLocked(ErrOutsideOverlap)
	}

	mapped := UidRange{
		InsideStart:  insideStart,
		OutsideStart: outsideStart,
		Count:        count,
	}
	insertAt := sort.Search(len(namespace.Ranges), func(i int) bool {
		return namespace.Ranges[i].InsideStart >= insideStart
	})
	namespace.Ranges = append(namespace.Ranges, UidRange{})
	copy(namespace.Ranges[insertAt+1:], namespace.Ranges[insertAt:])
	namespace.Ranges[insertAt] = mapped

	return mapped, nil
}

// UnmapRange removes one exactly matching interval mapping.
func (g *UidMapGuard) UnmapRange(nsID string, insideStart, count uint32) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	namespace, ok := g.namespaces[nsID]
	if !ok {
		return g.rejectLocked(ErrNamespaceNotFound)
	}

	index := sort.Search(len(namespace.Ranges), func(i int) bool {
		return namespace.Ranges[i].InsideStart >= insideStart
	})
	if index == len(namespace.Ranges) ||
		namespace.Ranges[index].InsideStart != insideStart ||
		namespace.Ranges[index].Count != count {
		return g.rejectLocked(ErrRangeNotFound)
	}
	target := namespace.Ranges[index]

	for _, child := range g.namespaces {
		if child.Parent != nsID {
			continue
		}
		for _, referenced := range child.Ranges {
			if intervalsOverlap(
				referenced.OutsideStart, referenced.Count,
				target.InsideStart, target.Count,
			) {
				return g.rejectLocked(ErrRangeInUse)
			}
		}
	}

	namespace.Ranges = append(namespace.Ranges[:index], namespace.Ranges[index+1:]...)
	return nil
}

// LookupInside resolves one inside identifier to its outside identifier.
func (g *UidMapGuard) LookupInside(nsID string, inside uint32) (Translation, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	namespace, ok := g.namespaces[nsID]
	if !ok {
		return Translation{}, false
	}

	index := sort.Search(len(namespace.Ranges), func(i int) bool {
		return namespace.Ranges[i].InsideStart > inside
	}) - 1
	if index < 0 {
		return Translation{}, false
	}

	rangeRecord := namespace.Ranges[index]
	offset := uint64(inside) - uint64(rangeRecord.InsideStart)
	if offset >= uint64(rangeRecord.Count) {
		return Translation{}, false
	}

	return Translation{
		Namespace: namespace.ID,
		Inside:    inside,
		Outside:   uint32(uint64(rangeRecord.OutsideStart) + offset),
	}, true
}

// LookupOutside resolves one outside identifier back to its inside identifier.
func (g *UidMapGuard) LookupOutside(nsID string, outside uint32) (Translation, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	namespace, ok := g.namespaces[nsID]
	if !ok {
		return Translation{}, false
	}

	for _, rangeRecord := range namespace.Ranges {
		if outside < rangeRecord.OutsideStart {
			continue
		}
		offset := uint64(outside) - uint64(rangeRecord.OutsideStart)
		if offset >= uint64(rangeRecord.Count) {
			continue
		}
		return Translation{
			Namespace: namespace.ID,
			Inside:    uint32(uint64(rangeRecord.InsideStart) + offset),
			Outside:   outside,
		}, true
	}

	return Translation{}, false
}

// Ranges returns a copy of the mappings of one namespace.
func (g *UidMapGuard) Ranges(nsID string) ([]UidRange, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	namespace, ok := g.namespaces[nsID]
	if !ok {
		return nil, false
	}
	return cloneUidRanges(namespace.Ranges), true
}

// Namespace returns information about one namespace.
func (g *UidMapGuard) Namespace(id string) (NamespaceInfo, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	namespace, ok := g.namespaces[id]
	if !ok {
		return NamespaceInfo{}, false
	}

	var mapped uint64
	for _, rangeRecord := range namespace.Ranges {
		mapped += uint64(rangeRecord.Count)
	}
	return NamespaceInfo{
		ID:     namespace.ID,
		Parent: namespace.Parent,
		Ranges: len(namespace.Ranges),
		Mapped: mapped,
	}, true
}

// Stats reports namespace and range occupancy.
func (g *UidMapGuard) Stats() UidMapStats {
	g.mu.Lock()
	defer g.mu.Unlock()

	stats := UidMapStats{
		Namespaces: len(g.namespaces),
		Rejected:   g.rejected,
	}
	for _, namespace := range g.namespaces {
		stats.Ranges += len(namespace.Ranges)
		for _, rangeRecord := range namespace.Ranges {
			stats.Mapped += uint64(rangeRecord.Count)
		}
	}
	return stats
}

// Snapshot exports the namespace tree and all mappings.
func (g *UidMapGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	snapshot := guardSnapshot{
		Version:    snapshotVersion,
		Rejected:   g.rejected,
		Namespaces: make([]snapshotNamespace, 0, len(g.namespaces)),
	}
	for _, namespace := range g.namespaces {
		snapshot.Namespaces = append(snapshot.Namespaces, snapshotNamespace{
			ID:     namespace.ID,
			Parent: namespace.Parent,
			Ranges: cloneUidRanges(namespace.Ranges),
		})
	}
	sort.Slice(snapshot.Namespaces, func(i, j int) bool {
		return snapshot.Namespaces[i].ID < snapshot.Namespaces[j].ID
	})

	return json.Marshal(snapshot)
}

func validateSnapshot(cfg UidMapConfig, snapshot *guardSnapshot) (map[string]*namespaceRecord, error) {
	if snapshot.Version != snapshotVersion || snapshot.Rejected < 0 {
		return nil, ErrBadSnapshot
	}
	if len(snapshot.Namespaces) == 0 || len(snapshot.Namespaces) > cfg.MaxNamespaces {
		return nil, ErrBadSnapshot
	}

	records := make(map[string]*namespaceRecord, len(snapshot.Namespaces))
	for _, item := range snapshot.Namespaces {
		if !validNamespaceID(item.ID) {
			return nil, ErrBadSnapshot
		}
		if _, exists := records[item.ID]; exists {
			return nil, ErrBadSnapshot
		}

		ranges := cloneUidRanges(item.Ranges)
		if len(ranges) > cfg.MaxRanges {
			return nil, ErrBadSnapshot
		}
		for _, rangeRecord := range ranges {
			if !validInterval(rangeRecord.InsideStart, rangeRecord.Count) ||
				!validInterval(rangeRecord.OutsideStart, rangeRecord.Count) {
				return nil, ErrBadSnapshot
			}
		}

		sort.Slice(ranges, func(i, j int) bool {
			return ranges[i].InsideStart < ranges[j].InsideStart
		})
		for i := 0; i < len(ranges); i++ {
			for j := i + 1; j < len(ranges); j++ {
				if intervalsOverlap(
					ranges[i].InsideStart, ranges[i].Count,
					ranges[j].InsideStart, ranges[j].Count,
				) || intervalsOverlap(
					ranges[i].OutsideStart, ranges[i].Count,
					ranges[j].OutsideStart, ranges[j].Count,
				) {
					return nil, ErrBadSnapshot
				}
			}
		}

		records[item.ID] = &namespaceRecord{
			ID:     item.ID,
			Parent: item.Parent,
			Ranges: ranges,
		}
	}

	root, ok := records[rootNamespaceID]
	if !ok || root.Parent != "" {
		return nil, ErrBadSnapshot
	}
	for _, record := range records {
		if record.ID == rootNamespaceID {
			continue
		}
		if record.Parent == "" || record.Parent == record.ID {
			return nil, ErrBadSnapshot
		}
		if _, exists := records[record.Parent]; !exists {
			return nil, ErrBadSnapshot
		}
	}

	visited := make(map[string]bool, len(records))
	queue := []string{rootNamespaceID}
	visited[rootNamespaceID] = true
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		for _, record := range records {
			if record.Parent == current && !visited[record.ID] {
				visited[record.ID] = true
				queue = append(queue, record.ID)
			}
		}
	}
	if len(visited) != len(records) {
		return nil, ErrBadSnapshot
	}

	for id, record := range records {
		for _, rangeRecord := range record.Ranges {
			if id == rootNamespaceID {
				if !intervalContains(
					cfg.HostStart, cfg.HostCount,
					rangeRecord.OutsideStart, rangeRecord.Count,
				) {
					return nil, ErrBadSnapshot
				}
			} else {
				parent := records[record.Parent]
				if !unionContains(parent.Ranges, rangeRecord.OutsideStart, rangeRecord.Count) {
					return nil, ErrBadSnapshot
				}
			}
		}
	}

	return records, nil
}

// Restore replaces the whole mapping state from a snapshot.
func (g *UidMapGuard) Restore(data []byte) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snapshot guardSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}

	records, err := validateSnapshot(g.cfg, &snapshot)
	if err != nil {
		return ErrBadSnapshot
	}

	g.namespaces = records
	g.rejected = snapshot.Rejected
	return nil
}
