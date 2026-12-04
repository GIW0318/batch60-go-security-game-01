package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering, updating and releasing watches and while
// dispatching events.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrWatchExists    = errors.New("watch flags conflict")
	ErrWatchNotFound  = errors.New("watch not found")
	ErrWatchBudget    = errors.New("watch budget exhausted")
	ErrBadSnapshot    = errors.New("malformed watch snapshot")
)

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
	cfg WatchConfig
	mu  sync.Mutex
}

// NewInotifyWatchBudget builds an empty watch table with the given budget.
func NewInotifyWatchBudget(cfg WatchConfig) *InotifyWatchBudget {
	return &InotifyWatchBudget{cfg: cfg}
}

// Config returns the watch budget the table was built with.
func (b *InotifyWatchBudget) Config() WatchConfig {
	return b.cfg
}

// Add registers one path watch and returns its descriptor.
func (b *InotifyWatchBudget) Add(path, flags string) (int, error) {
	return 0, errNotImplemented
}

// Update replaces the event flags of an existing watch.
func (b *InotifyWatchBudget) Update(path, flags string) error {
	return errNotImplemented
}

// Remove releases one watch and retires its descriptor.
func (b *InotifyWatchBudget) Remove(path string) error {
	return errNotImplemented
}

// Get returns one watch by path.
func (b *InotifyWatchBudget) Get(path string) (Watch, bool) {
	return Watch{}, false
}

// List returns every watch ordered by path.
func (b *InotifyWatchBudget) List() []Watch {
	return nil
}

// Dispatch returns the descriptors whose watches match one event path and
// event flag.
func (b *InotifyWatchBudget) Dispatch(eventPath, eventFlag string) ([]int, error) {
	return nil, errNotImplemented
}

// Stats reports the watch table occupancy and dispatch count.
func (b *InotifyWatchBudget) Stats() WatchStats {
	return WatchStats{}
}

// Snapshot exports watches, descriptors, the next descriptor and the dispatch
// count.
func (b *InotifyWatchBudget) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole watch table from a snapshot.
func (b *InotifyWatchBudget) Restore(data []byte) error {
	return errNotImplemented
}
