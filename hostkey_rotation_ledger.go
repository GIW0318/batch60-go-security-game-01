package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"sync"
	"time"
)

// Errors reported while registering hosts and keys, while rotating host keys
// and while checking trust decisions.
var (
	ErrInvalidArgument   = errors.New("invalid argument")
	ErrHostExists        = errors.New("host already registered")
	ErrHostNotFound      = errors.New("host not found")
	ErrNoCurrentKey      = errors.New("host has no current key")
	ErrKeyInUse          = errors.New("key is already in use")
	ErrRotationPending   = errors.New("rotation already pending")
	ErrNoPendingRotation = errors.New("no pending rotation")
	ErrUnknownKey        = errors.New("unknown key")
	ErrBadSnapshot       = errors.New("malformed hostkey ledger snapshot")
)

// HostkeyConfig carries the overlap window that keeps the previous host key
// trusted after a promotion.
type HostkeyConfig struct {
	OverlapWindow time.Duration
}

// RotationWindow describes one pending replacement of a host key.
type RotationWindow struct {
	HostID          string
	NextFingerprint string
	OpenedAt        time.Time
}

// Hostkey is one previous host key that is still inside its overlap window.
type Hostkey struct {
	Fingerprint string
	ExpiresAt   time.Time
}

// HostkeyStatus is the current view of one host: the serving key, the pending
// replacement and every key still inside the overlap window.
type HostkeyStatus struct {
	HostID  string
	Current string
	Pending string
	Overlap []Hostkey
	Retired int
}

// LedgerStats reports how many hosts, pending rotations, overlap keys and
// retired keys the ledger holds.
type LedgerStats struct {
	Hosts   int
	Pending int
	Overlap int
	Retired int
}

type hostState struct {
	current string
	pending string
	overlap []overlapKey
	retired map[string]bool
}

type overlapKey struct {
	fingerprint string
	expiresAt   time.Time
}

// HostkeyRotationLedger tracks host keys through current, pending and retired
// states and decides whether a presented fingerprint is trusted at the module
// clock.
type HostkeyRotationLedger struct {
	cfg   HostkeyConfig
	now   time.Time
	hosts map[string]*hostState
	mu    sync.Mutex
}

func validID(s string) bool {
	return len(bytes.TrimSpace([]byte(s))) > 0
}

// NewHostkeyRotationLedger builds an empty ledger with the given overlap
// window.
func NewHostkeyRotationLedger(cfg HostkeyConfig) *HostkeyRotationLedger {
	return &HostkeyRotationLedger{cfg: cfg, hosts: make(map[string]*hostState)}
}

// Config returns the overlap window the ledger was built with.
func (l *HostkeyRotationLedger) Config() HostkeyConfig {
	return l.cfg
}

// SetNow moves the module clock used for window expiry decisions.
func (l *HostkeyRotationLedger) SetNow(now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.now = now
}

// RegisterHost adds one host to the ledger.
func (l *HostkeyRotationLedger) RegisterHost(hostID string) error {
	if !validID(hostID) {
		return ErrInvalidArgument
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.hosts[hostID]; ok {
		return ErrHostExists
	}
	l.hosts[hostID] = &hostState{retired: make(map[string]bool)}
	return nil
}

// RegisterKey installs the first current key of a host. Registering the
// current key again is accepted; any other key is rejected while a current
// key exists.
func (l *HostkeyRotationLedger) RegisterKey(hostID, fingerprint string) error {
	if !validID(hostID) || !validID(fingerprint) {
		return ErrInvalidArgument
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	host, ok := l.hosts[hostID]
	if !ok {
		return ErrHostNotFound
	}
	if host.current == "" {
		host.current = fingerprint
		return nil
	}
	if host.current == fingerprint {
		return nil
	}
	return ErrKeyInUse
}

// BeginRotation opens a pending replacement for a host. Only one replacement
// may be pending per host.
func (l *HostkeyRotationLedger) BeginRotation(hostID, nextFingerprint string) (RotationWindow, error) {
	if !validID(hostID) || !validID(nextFingerprint) {
		return RotationWindow{}, ErrInvalidArgument
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	host, ok := l.hosts[hostID]
	if !ok {
		return RotationWindow{}, ErrHostNotFound
	}
	if host.current == "" {
		return RotationWindow{}, ErrNoCurrentKey
	}
	if nextFingerprint == host.current {
		return RotationWindow{}, ErrKeyInUse
	}
	if host.pending != "" {
		return RotationWindow{}, ErrRotationPending
	}
	host.pending = nextFingerprint
	return RotationWindow{
		HostID:          hostID,
		NextFingerprint: nextFingerprint,
		OpenedAt:        l.now,
	}, nil
}

// Promote makes the pending key current and moves the previous current key
// into the overlap window.
func (l *HostkeyRotationLedger) Promote(hostID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	host, ok := l.hosts[hostID]
	if !ok {
		return ErrHostNotFound
	}
	if host.pending == "" {
		return ErrNoPendingRotation
	}
	host.overlap = append(host.overlap, overlapKey{
		fingerprint: host.current,
		expiresAt:   l.now.Add(l.cfg.OverlapWindow),
	})
	host.current = host.pending
	host.pending = ""
	return nil
}

// Retire removes a pending or overlapping key so it stops being trusted.
// Retiring an already retired key is accepted.
func (l *HostkeyRotationLedger) Retire(hostID, fingerprint string) error {
	if !validID(hostID) || !validID(fingerprint) {
		return ErrInvalidArgument
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	host, ok := l.hosts[hostID]
	if !ok {
		return ErrHostNotFound
	}
	if fingerprint == host.current {
		return ErrKeyInUse
	}
	if host.retired[fingerprint] {
		return nil
	}
	if fingerprint == host.pending {
		host.pending = ""
		host.retired[fingerprint] = true
		return nil
	}
	for i, key := range host.overlap {
		if key.fingerprint == fingerprint {
			host.overlap = append(host.overlap[:i], host.overlap[i+1:]...)
			host.retired[fingerprint] = true
			return nil
		}
	}
	return ErrUnknownKey
}

// Trust reports whether a fingerprint is trusted for the host at the module
// clock.
func (l *HostkeyRotationLedger) Trust(hostID, fingerprint string) (bool, error) {
	if !validID(fingerprint) {
		return false, ErrInvalidArgument
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	host, ok := l.hosts[hostID]
	if !ok {
		return false, ErrHostNotFound
	}
	if host.retired[fingerprint] {
		return false, nil
	}
	if fingerprint == host.current && host.current != "" {
		return true, nil
	}
	for _, key := range host.overlap {
		if key.fingerprint == fingerprint {
			return key.expiresAt.After(l.now), nil
		}
	}
	return false, nil
}

// Sweep retires every overlap key whose window has closed and returns how many
// keys were retired.
func (l *HostkeyRotationLedger) Sweep(hostID string) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	host, ok := l.hosts[hostID]
	if !ok {
		return 0, ErrHostNotFound
	}
	kept := host.overlap[:0]
	swept := 0
	for _, key := range host.overlap {
		if key.expiresAt.After(l.now) {
			kept = append(kept, key)
			continue
		}
		host.retired[key.fingerprint] = true
		swept++
	}
	host.overlap = kept
	return swept, nil
}

// Status reports the current, pending and overlapping keys of one host.
func (l *HostkeyRotationLedger) Status(hostID string) (HostkeyStatus, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	host, ok := l.hosts[hostID]
	if !ok {
		return HostkeyStatus{}, ErrHostNotFound
	}
	status := HostkeyStatus{
		HostID:  hostID,
		Current: host.current,
		Pending: host.pending,
		Retired: len(host.retired),
	}
	for _, key := range host.overlap {
		status.Overlap = append(status.Overlap, Hostkey{
			Fingerprint: key.fingerprint,
			ExpiresAt:   key.expiresAt,
		})
	}
	return status, nil
}

// Stats reports ledger occupancy.
func (l *HostkeyRotationLedger) Stats() LedgerStats {
	l.mu.Lock()
	defer l.mu.Unlock()
	stats := LedgerStats{Hosts: len(l.hosts)}
	for _, host := range l.hosts {
		if host.pending != "" {
			stats.Pending++
		}
		stats.Overlap += len(host.overlap)
		stats.Retired += len(host.retired)
	}
	return stats
}

const snapshotMagic = "hostkey-rotation-ledger/v1"

type snapshotKey struct {
	Fingerprint string    `json:"fingerprint"`
	ExpiresAt   time.Time `json:"expiresAt"`
}

type snapshotHost struct {
	HostID  string        `json:"hostId"`
	Current string        `json:"current"`
	Pending string        `json:"pending,omitempty"`
	Overlap []snapshotKey `json:"overlap,omitempty"`
	Retired []string      `json:"retired,omitempty"`
}

type snapshot struct {
	Magic         string         `json:"magic"`
	OverlapWindow time.Duration  `json:"overlapWindow"`
	Now           time.Time      `json:"now"`
	Hosts         []snapshotHost `json:"hosts"`
}

// Snapshot exports hosts, keys, overlap windows and retirement marks.
func (l *HostkeyRotationLedger) Snapshot() ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	snap := snapshot{
		Magic:         snapshotMagic,
		OverlapWindow: l.cfg.OverlapWindow,
		Now:           l.now,
	}
	for hostID, host := range l.hosts {
		entry := snapshotHost{
			HostID:  hostID,
			Current: host.current,
			Pending: host.pending,
		}
		for _, key := range host.overlap {
			entry.Overlap = append(entry.Overlap, snapshotKey{
				Fingerprint: key.fingerprint,
				ExpiresAt:   key.expiresAt,
			})
		}
		for fingerprint := range host.retired {
			entry.Retired = append(entry.Retired, fingerprint)
		}
		snap.Hosts = append(snap.Hosts, entry)
	}
	return json.Marshal(snap)
}

// Restore replaces the whole ledger state from a snapshot.
func (l *HostkeyRotationLedger) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var snap snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Magic != snapshotMagic {
		return ErrBadSnapshot
	}
	hosts := make(map[string]*hostState, len(snap.Hosts))
	for _, entry := range snap.Hosts {
		host := &hostState{
			current: entry.Current,
			pending: entry.Pending,
			retired: make(map[string]bool, len(entry.Retired)),
		}
		for _, key := range entry.Overlap {
			host.overlap = append(host.overlap, overlapKey{
				fingerprint: key.Fingerprint,
				expiresAt:   key.ExpiresAt,
			})
		}
		for _, fingerprint := range entry.Retired {
			host.retired[fingerprint] = true
		}
		hosts[entry.HostID] = host
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.cfg = HostkeyConfig{OverlapWindow: snap.OverlapWindow}
	l.now = snap.Now
	l.hosts = hosts
	return nil
}
