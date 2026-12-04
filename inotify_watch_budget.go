package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

// Errors reported while registering, updating and releasing watches and while
// dispatching events.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrWatchExists    = errors.New("watch flags conflict")
	ErrWatchNotFound  = errors.New("watch not found")
	ErrWatchBudget    = errors.New("watch budget exhausted")
	ErrBadSnapshot    = errors.New("malformed watch snapshot")
)

// allowedCategories is the set of event categories a watch may carry.
var allowedCategories = map[string]bool{
	"attrib": true,
	"create": true,
	"delete": true,
	"modify": true,
	"move":   true,
}

// WatchConfig carries the watch budget. A non-positive value means the table
// is unbounded.
type WatchConfig struct {
	MaxWatches int
}

// Watch is one registered path watch.
type Watch struct {
	Path       string
	Flags      string
	Descriptor int
}

// WatchStats reports the watch table occupancy and dispatch count.
type WatchStats struct {
	Watches        int
	MaxWatches     int
	NextDescriptor int
	Dispatched     int
}

// InotifyWatchBudget owns the watch table of one monitoring service.
type InotifyWatchBudget struct {
	cfg            WatchConfig
	mu             sync.Mutex
	watches        map[string]Watch
	nextDescriptor int
	dispatched     int
}

// snapshotWatch is one watch record as persisted in a snapshot.
type snapshotWatch struct {
	Path       string `json:"path"`
	Flags      string `json:"flags"`
	Descriptor int    `json:"descriptor"`
}

// snapshotFormat is the on-disk representation of a whole watch table.
type snapshotFormat struct {
	NextDescriptor int             `json:"next_descriptor"`
	Dispatched     int             `json:"dispatched"`
	Watches        []snapshotWatch `json:"watches"`
}

// NewInotifyWatchBudget builds an empty watch table with the given budget.
func NewInotifyWatchBudget(cfg WatchConfig) *InotifyWatchBudget {
	return &InotifyWatchBudget{
		cfg:            cfg,
		watches:        map[string]Watch{},
		nextDescriptor: 1,
	}
}

// Config returns the watch budget the table was built with.
func (b *InotifyWatchBudget) Config() WatchConfig {
	return b.cfg
}

// validPath reports whether path is a virtual absolute path: it must start
// with "/", the root itself is allowed, and it must contain no "..", no empty
// segments and no trailing slash.
func validPath(path string) bool {
	if path == "" || path[0] != '/' {
		return false
	}
	if path == "/" {
		return true
	}
	if strings.HasSuffix(path, "/") {
		return false
	}
	for _, segment := range strings.Split(path, "/")[1:] {
		if segment == "" || segment == ".." {
			return false
		}
	}
	return true
}

// normalizeFlags parses a comma-separated category list, trims whitespace,
// rejects empty/unknown categories, drops duplicates and returns the
// alphabetically sorted, comma-joined canonical form.
func normalizeFlags(flags string) (string, error) {
	seen := map[string]bool{}
	categories := make([]string, 0)
	for _, raw := range strings.Split(flags, ",") {
		category := strings.TrimSpace(raw)
		if category == "" || !allowedCategories[category] {
			return "", ErrInvalidRequest
		}
		if !seen[category] {
			seen[category] = true
			categories = append(categories, category)
		}
	}
	if len(categories) == 0 {
		return "", ErrInvalidRequest
	}
	sort.Strings(categories)
	return strings.Join(categories, ","), nil
}

// pathCovers reports whether a watch on watchPath should receive an event for
// eventPath. The root watch covers every path; otherwise the event path must
// equal the watch path or sit below it as a proper sub-path.
func pathCovers(watchPath, eventPath string) bool {
	if watchPath == "/" {
		return true
	}
	if eventPath == watchPath {
		return true
	}
	return strings.HasPrefix(eventPath, watchPath+"/")
}

// flagsContains reports whether the normalized flag list contains category.
func flagsContains(flags, category string) bool {
	for _, item := range strings.Split(flags, ",") {
		if item == category {
			return true
		}
	}
	return false
}

// Add registers one path watch and returns its descriptor.
func (b *InotifyWatchBudget) Add(path, flags string) (int, error) {
	if !validPath(path) {
		return 0, ErrInvalidRequest
	}
	normalized, err := normalizeFlags(flags)
	if err != nil {
		return 0, err
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	if existing, ok := b.watches[path]; ok {
		if existing.Flags == normalized {
			return existing.Descriptor, nil
		}
		return 0, ErrWatchExists
	}
	if b.cfg.MaxWatches > 0 && len(b.watches) >= b.cfg.MaxWatches {
		return 0, ErrWatchBudget
	}

	descriptor := b.nextDescriptor
	b.nextDescriptor++
	b.watches[path] = Watch{
		Path:       path,
		Flags:      normalized,
		Descriptor: descriptor,
	}
	return descriptor, nil
}

// Update replaces the event flags of an existing watch.
func (b *InotifyWatchBudget) Update(path, flags string) error {
	if !validPath(path) {
		return ErrInvalidRequest
	}
	normalized, err := normalizeFlags(flags)
	if err != nil {
		return err
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	existing, ok := b.watches[path]
	if !ok {
		return ErrWatchNotFound
	}
	existing.Flags = normalized
	b.watches[path] = existing
	return nil
}

// Remove releases one watch and retires its descriptor.
func (b *InotifyWatchBudget) Remove(path string) error {
	if !validPath(path) {
		return ErrInvalidRequest
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	if _, ok := b.watches[path]; !ok {
		return ErrWatchNotFound
	}
	delete(b.watches, path)
	return nil
}

// Get returns one watch by path.
func (b *InotifyWatchBudget) Get(path string) (Watch, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()

	watch, ok := b.watches[path]
	return watch, ok
}

// List returns every watch ordered by path.
func (b *InotifyWatchBudget) List() []Watch {
	b.mu.Lock()
	defer b.mu.Unlock()

	out := make([]Watch, 0, len(b.watches))
	for _, watch := range b.watches {
		out = append(out, watch)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Path < out[j].Path
	})
	return out
}

// Dispatch returns the descriptors whose watches match one event path and
// event flag, ordered by ascending descriptor.
func (b *InotifyWatchBudget) Dispatch(eventPath, eventFlag string) ([]int, error) {
	if !validPath(eventPath) {
		return nil, ErrInvalidRequest
	}
	category := strings.TrimSpace(eventFlag)
	if !allowedCategories[category] {
		return nil, ErrInvalidRequest
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	matches := make([]int, 0)
	for _, watch := range b.watches {
		if pathCovers(watch.Path, eventPath) && flagsContains(watch.Flags, category) {
			matches = append(matches, watch.Descriptor)
			b.dispatched++
		}
	}
	sort.Ints(matches)
	return matches, nil
}

// Stats reports the watch table occupancy and dispatch count.
func (b *InotifyWatchBudget) Stats() WatchStats {
	b.mu.Lock()
	defer b.mu.Unlock()

	return WatchStats{
		Watches:        len(b.watches),
		MaxWatches:     b.cfg.MaxWatches,
		NextDescriptor: b.nextDescriptor,
		Dispatched:     b.dispatched,
	}
}

// Snapshot exports watches, descriptors, the next descriptor and the dispatch
// count.
func (b *InotifyWatchBudget) Snapshot() ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	snap := snapshotFormat{
		NextDescriptor: b.nextDescriptor,
		Dispatched:     b.dispatched,
		Watches:        make([]snapshotWatch, 0, len(b.watches)),
	}
	for _, watch := range b.watches {
		snap.Watches = append(snap.Watches, snapshotWatch{
			Path:       watch.Path,
			Flags:      watch.Flags,
			Descriptor: watch.Descriptor,
		})
	}
	sort.Slice(snap.Watches, func(i, j int) bool {
		return snap.Watches[i].Path < snap.Watches[j].Path
	})
	return json.Marshal(snap)
}

// Restore replaces the whole watch table from a snapshot.
func (b *InotifyWatchBudget) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snap snapshotFormat
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}

	restored := make(map[string]Watch, len(snap.Watches))
	usedDescriptors := make(map[int]bool, len(snap.Watches))
	maxDescriptor := 0
	for _, record := range snap.Watches {
		if !validPath(record.Path) {
			return ErrBadSnapshot
		}
		normalized, err := normalizeFlags(record.Flags)
		if err != nil || normalized != record.Flags {
			return ErrBadSnapshot
		}
		if record.Descriptor <= 0 || usedDescriptors[record.Descriptor] {
			return ErrBadSnapshot
		}
		if _, exists := restored[record.Path]; exists {
			return ErrBadSnapshot
		}
		usedDescriptors[record.Descriptor] = true
		restored[record.Path] = Watch{
			Path:       record.Path,
			Flags:      normalized,
			Descriptor: record.Descriptor,
		}
		if record.Descriptor > maxDescriptor {
			maxDescriptor = record.Descriptor
		}
	}
	if snap.NextDescriptor <= maxDescriptor || snap.Dispatched < 0 {
		return ErrBadSnapshot
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	b.watches = restored
	b.nextDescriptor = snap.NextDescriptor
	b.dispatched = snap.Dispatched
	return nil
}
