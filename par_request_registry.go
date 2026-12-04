package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while issuing, claiming, consuming and withdrawing pushed
// authorization requests.
var (
	ErrInvalidRequest    = errors.New("invalid request")
	ErrParBudget         = errors.New("pending request budget exhausted")
	ErrRequestUnknown    = errors.New("request uri unknown")
	ErrClientMismatch    = errors.New("request uri belongs to another client")
	ErrRequestClaimed    = errors.New("request uri already claimed")
	ErrRequestConsumed   = errors.New("request uri already consumed")
	ErrRequestNotClaimed = errors.New("request uri not claimed")
	ErrRequestWithdrawn  = errors.New("request uri withdrawn")
	ErrRequestExpired    = errors.New("request uri expired")
	ErrBadSnapshot       = errors.New("malformed par snapshot")
)

// ParConfig carries the lifetime and the per-client pending bound.
type ParConfig struct {
	RequestTTL          time.Duration
	MaxPendingPerClient int
}

// ParState is the lifecycle state of one pushed authorization request.
type ParState string

// Pushed authorization request states.
const (
	ParIssued    ParState = "issued"
	ParClaimed   ParState = "claimed"
	ParConsumed  ParState = "consumed"
	ParExpired   ParState = "expired"
	ParWithdrawn ParState = "withdrawn"
)

// ParRequest is one request_uri registration.
type ParRequest struct {
	RequestURI string
	ClientID   string
	Scope      []string
	State      ParState
	IssuedAt   time.Time
	ExpiresAt  time.Time
	ClaimedAt  time.Time
	ConsumedAt time.Time
}

// ParStats reports the current registration occupancy.
type ParStats struct {
	Issued    int
	Claimed   int
	Consumed  int
	Expired   int
	Withdrawn int
	Pending   int
}

type parRecord struct {
	request ParRequest
}

// ParRequestRegistry owns pushed authorization request registrations and the
// one-time claim and consumption of their request_uri.
type ParRequestRegistry struct {
	cfg      ParConfig
	now      time.Time
	mu       sync.Mutex
	seq      int64
	requests map[string]*parRecord
}

// NewParRequestRegistry builds an empty registry with the given lifetime and
// per-client bound.
func NewParRequestRegistry(cfg ParConfig) *ParRequestRegistry {
	return &ParRequestRegistry{cfg: cfg, requests: make(map[string]*parRecord)}
}

// Config returns the limits the registry was built with.
func (r *ParRequestRegistry) Config() ParConfig {
	return r.cfg
}

// SetNow moves the module clock used for issuance, claim and expiry.
func (r *ParRequestRegistry) SetNow(now time.Time) {
	r.now = now
}

// Issue registers a new pushed authorization request for one client.
func (r *ParRequestRegistry) Issue(clientID string, scope []string) (ParRequest, error) {
	return ParRequest{}, errNotImplemented
}

// Claim marks a request_uri as claimed by the original client.
func (r *ParRequestRegistry) Claim(requestURI, clientID string) (ParRequest, error) {
	return ParRequest{}, errNotImplemented
}

// Consume marks a claimed request_uri as consumed.
func (r *ParRequestRegistry) Consume(requestURI, clientID string) (ParRequest, error) {
	return ParRequest{}, errNotImplemented
}

// Withdraw retires an issued or claimed request_uri.
func (r *ParRequestRegistry) Withdraw(requestURI string) error {
	return errNotImplemented
}

// Lookup returns a copy of one request registration.
func (r *ParRequestRegistry) Lookup(requestURI string) (ParRequest, bool) {
	return ParRequest{}, false
}

// SweepExpired moves expired registrations into the expired tombstone state.
func (r *ParRequestRegistry) SweepExpired() int {
	return 0
}

// Stats reports the registration counts by state.
func (r *ParRequestRegistry) Stats() ParStats {
	return ParStats{}
}

// Snapshot exports the sequence and all request registrations.
func (r *ParRequestRegistry) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole registry state from a snapshot.
func (r *ParRequestRegistry) Restore(data []byte) error {
	return errNotImplemented
}
