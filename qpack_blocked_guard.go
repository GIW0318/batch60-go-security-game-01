package task

import (
	"encoding/json"
	"errors"
	"sort"
	"sync"
)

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

const qpackSnapshotVersion = 1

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

	insertCount uint64
	released    int
	streams     map[uint64]QpackStreamInfo
}

// NewQpackBlockedGuard builds an empty guard with the given bound.
func NewQpackBlockedGuard(cfg QpackGuardConfig) *QpackBlockedGuard {
	return &QpackBlockedGuard{
		cfg:     cfg,
		streams: make(map[uint64]QpackStreamInfo),
	}
}

// Config returns the limits the guard was built with.
func (g *QpackBlockedGuard) Config() QpackGuardConfig {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.cfg
}

// Advance raises the dynamic table insert count and moves every blocked stream
// whose required count is now satisfied to the ready state.
func (g *QpackBlockedGuard) Advance(count uint64) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if count <= g.insertCount {
		return ErrInsertCount
	}
	g.insertCount = count
	for streamID, info := range g.streams {
		if info.State == QpackBlocked && info.RequiredInsertCount <= count {
			info.State = QpackReady
			g.streams[streamID] = info
		}
	}
	return nil
}

// Block records that a stream waits for the given insert count. Repeating the
// same block for a stream does not consume another budget slot.
func (g *QpackBlockedGuard) Block(streamID, requiredInsertCount uint64) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if streamID == 0 {
		return ErrInvalidStream
	}
	if info, ok := g.streams[streamID]; ok {
		if info.State == QpackBlocked && info.RequiredInsertCount == requiredInsertCount {
			return nil
		}
		return ErrStreamBlocked
	}
	if requiredInsertCount <= g.insertCount {
		return ErrNoBlockNeeded
	}
	if g.cfg.MaxBlockedStreams > 0 && g.blockedCountLocked() >= g.cfg.MaxBlockedStreams {
		return ErrBlockedBudget
	}
	g.streams[streamID] = QpackStreamInfo{
		StreamID:            streamID,
		RequiredInsertCount: requiredInsertCount,
		State:               QpackBlocked,
	}
	return nil
}

// Release drops a tracked stream and returns its blocked budget, whether it is
// still blocked or already ready.
func (g *QpackBlockedGuard) Release(streamID uint64) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.streams[streamID]; !ok {
		return ErrStreamNotFound
	}
	delete(g.streams, streamID)
	g.released++
	return nil
}

// State returns the tracking state of one stream.
func (g *QpackBlockedGuard) State(streamID uint64) (QpackStreamInfo, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	info, ok := g.streams[streamID]
	return info, ok
}

// Blocked returns the blocked stream identifiers in ascending order.
func (g *QpackBlockedGuard) Blocked() []uint64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.streamIDsLocked(QpackBlocked)
}

// Ready returns the stream identifiers that became ready and were not released
// yet, in ascending order.
func (g *QpackBlockedGuard) Ready() []uint64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.streamIDsLocked(QpackReady)
}

// Stats reports the insert count and the blocked, ready and released counts.
func (g *QpackBlockedGuard) Stats() QpackGuardStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	stats := QpackGuardStats{
		InsertCount: g.insertCount,
		Released:    g.released,
	}
	for _, info := range g.streams {
		switch info.State {
		case QpackBlocked:
			stats.Blocked++
		case QpackReady:
			stats.Ready++
		}
	}
	return stats
}

// Snapshot exports the insert count, the released count, the bound and every
// tracked stream.
func (g *QpackBlockedGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	streams := make([]QpackStreamInfo, 0, len(g.streams))
	for _, info := range g.streams {
		streams = append(streams, info)
	}
	sort.Slice(streams, func(i, j int) bool {
		return streams[i].StreamID < streams[j].StreamID
	})
	snap := qpackSnapshot{
		Version:     qpackSnapshotVersion,
		Config:      g.cfg,
		InsertCount: g.insertCount,
		Released:    g.released,
		Streams:     streams,
	}
	data, err := json.Marshal(snap)
	if err != nil {
		return nil, ErrBadSnapshot
	}
	return data, nil
}

// Restore replaces the whole guard state from a snapshot.
func (g *QpackBlockedGuard) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var snap qpackSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if snap.Version != qpackSnapshotVersion || snap.Released < 0 {
		return ErrBadSnapshot
	}
	streams := make(map[uint64]QpackStreamInfo, len(snap.Streams))
	blocked := 0
	for _, info := range snap.Streams {
		if info.StreamID == 0 {
			return ErrBadSnapshot
		}
		switch info.State {
		case QpackBlocked:
			if info.RequiredInsertCount <= snap.InsertCount {
				return ErrBadSnapshot
			}
			blocked++
		case QpackReady:
			if info.RequiredInsertCount > snap.InsertCount {
				return ErrBadSnapshot
			}
		default:
			return ErrBadSnapshot
		}
		if _, duplicated := streams[info.StreamID]; duplicated {
			return ErrBadSnapshot
		}
		streams[info.StreamID] = info
	}
	if snap.Config.MaxBlockedStreams > 0 && blocked > snap.Config.MaxBlockedStreams {
		return ErrBadSnapshot
	}

	g.cfg = snap.Config
	g.insertCount = snap.InsertCount
	g.released = snap.Released
	g.streams = streams
	return nil
}

func (g *QpackBlockedGuard) blockedCountLocked() int {
	count := 0
	for _, info := range g.streams {
		if info.State == QpackBlocked {
			count++
		}
	}
	return count
}

func (g *QpackBlockedGuard) streamIDsLocked(state QpackStreamState) []uint64 {
	ids := make([]uint64, 0)
	for streamID, info := range g.streams {
		if info.State == state {
			ids = append(ids, streamID)
		}
	}
	sort.Slice(ids, func(i, j int) bool {
		return ids[i] < ids[j]
	})
	return ids
}

// qpackSnapshot is the serialized form of the guard.
type qpackSnapshot struct {
	Version     int               `json:"version"`
	Config      QpackGuardConfig  `json:"config"`
	InsertCount uint64            `json:"insertCount"`
	Released    int               `json:"released"`
	Streams     []QpackStreamInfo `json:"streams"`
}
