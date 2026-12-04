package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while tracking QPACK blocked streams and the dynamic table
// insert count.
var (
	ErrInvalidStream  = errors.New("invalid stream")
	ErrNoBlockNeeded  = errors.New("stream does not need blocking")
	ErrStreamBlocked  = errors.New("stream already tracked")
	ErrBlockedBudget  = errors.New("blocked stream budget exhausted")
	ErrStreamNotFound = errors.New("stream not found")
	ErrInsertCount    = errors.New("insert count must increase")
	ErrBadSnapshot    = errors.New("malformed qpack guard snapshot")
)

// QpackGuardConfig carries the bound on streams that may stay blocked at the
// same time. A non-positive value means no bound.
type QpackGuardConfig struct {
	MaxBlockedStreams int
}

// QpackStreamState is the tracking state of one stream.
type QpackStreamState string

// Stream tracking states.
const (
	QpackBlocked QpackStreamState = "blocked"
	QpackReady   QpackStreamState = "ready"
)

// QpackStreamInfo describes one tracked stream and its required insert count.
type QpackStreamInfo struct {
	StreamID            uint64           `json:"streamID"`
	RequiredInsertCount uint64           `json:"requiredInsertCount"`
	State               QpackStreamState `json:"state"`
}

// QpackGuardStats reports the insert count and the tracked stream counts.
type QpackGuardStats struct {
	InsertCount uint64
	Blocked     int
	Ready       int
	Released    int
}

// QpackBlockedGuard owns the dynamic table insert count and the streams that
// wait for inserts before their header blocks can be decoded.
type QpackBlockedGuard struct {
	cfg QpackGuardConfig
	mu  sync.Mutex
}

// NewQpackBlockedGuard builds an empty guard with the given bound.
func NewQpackBlockedGuard(cfg QpackGuardConfig) *QpackBlockedGuard {
	return &QpackBlockedGuard{cfg: cfg}
}

// Config returns the limits the guard was built with.
func (g *QpackBlockedGuard) Config() QpackGuardConfig {
	return g.cfg
}

// Advance raises the dynamic table insert count and moves every blocked stream
// whose required count is now satisfied to the ready state.
func (g *QpackBlockedGuard) Advance(count uint64) error {
	return errNotImplemented
}

// Block records that a stream waits for the given insert count. Repeating the
// same block for a stream does not consume another budget slot.
func (g *QpackBlockedGuard) Block(streamID, requiredInsertCount uint64) error {
	return errNotImplemented
}

// Release drops a tracked stream and returns its blocked budget, whether it is
// still blocked or already ready.
func (g *QpackBlockedGuard) Release(streamID uint64) error {
	return errNotImplemented
}

// State returns the tracking state of one stream.
func (g *QpackBlockedGuard) State(streamID uint64) (QpackStreamInfo, bool) {
	return QpackStreamInfo{}, false
}

// Blocked returns the blocked stream identifiers in ascending order.
func (g *QpackBlockedGuard) Blocked() []uint64 {
	return nil
}

// Ready returns the stream identifiers that became ready and were not released
// yet, in ascending order.
func (g *QpackBlockedGuard) Ready() []uint64 {
	return nil
}

// Stats reports the insert count and the blocked, ready and released counts.
func (g *QpackBlockedGuard) Stats() QpackGuardStats {
	return QpackGuardStats{}
}

// Snapshot exports the insert count, the released count, the bound and every
// tracked stream.
func (g *QpackBlockedGuard) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole guard state from a snapshot.
func (g *QpackBlockedGuard) Restore(data []byte) error {
	return errNotImplemented
}

// qpackSnapshot is the serialized form of the guard.
type qpackSnapshot struct {
	Version     int               `json:"version"`
	Config      QpackGuardConfig  `json:"config"`
	InsertCount uint64            `json:"insertCount"`
	Released    int               `json:"released"`
	Streams     []QpackStreamInfo `json:"streams"`
}
