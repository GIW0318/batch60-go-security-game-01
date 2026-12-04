package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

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
	return errNotImplemented
}

// RegisterKey installs the first current key of a host. Registering the
// current key again is accepted; any other key is rejected while a current
// key exists.
func (l *HostkeyRotationLedger) RegisterKey(hostID, fingerprint string) error {
	return errNotImplemented
}

// BeginRotation opens a pending replacement for a host. Only one replacement
// may be pending per host.
func (l *HostkeyRotationLedger) BeginRotation(hostID, nextFingerprint string) (RotationWindow, error) {
	return RotationWindow{}, errNotImplemented
}

// Promote makes the pending key current and moves the previous current key
// into the overlap window.
func (l *HostkeyRotationLedger) Promote(hostID string) error {
	return errNotImplemented
}

// Retire removes a pending or overlapping key so it stops being trusted.
// Retiring an already retired key is accepted.
func (l *HostkeyRotationLedger) Retire(hostID, fingerprint string) error {
	return errNotImplemented
}

// Trust reports whether a fingerprint is trusted for the host at the module
// clock.
func (l *HostkeyRotationLedger) Trust(hostID, fingerprint string) (bool, error) {
	return false, errNotImplemented
}

// Sweep retires every overlap key whose window has closed and returns how many
// keys were retired.
func (l *HostkeyRotationLedger) Sweep(hostID string) (int, error) {
	return 0, errNotImplemented
}

// Status reports the current, pending and overlapping keys of one host.
func (l *HostkeyRotationLedger) Status(hostID string) (HostkeyStatus, error) {
	return HostkeyStatus{}, errNotImplemented
}

// Stats reports ledger occupancy.
func (l *HostkeyRotationLedger) Stats() LedgerStats {
	return LedgerStats{}
}

// Snapshot exports hosts, keys, overlap windows and retirement marks.
func (l *HostkeyRotationLedger) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole ledger state from a snapshot.
func (l *HostkeyRotationLedger) Restore(data []byte) error {
	return errNotImplemented
}
