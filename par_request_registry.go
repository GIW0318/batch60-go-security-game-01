package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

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

// ParRequestRegistry owns pushed authorization request registrations and the
// one-time claim and consumption of their request_uri.
type ParRequestRegistry struct {
	cfg      ParConfig
	now      time.Time
	mu       sync.Mutex
	seq      int64
	requests map[string]ParRequest
}

// parSnapshot is the on-disk representation used by Snapshot and Restore.
type parSnapshot struct {
	Seq      int64        `json:"seq"`
	Requests []ParRequest `json:"requests"`
}

// NewParRequestRegistry builds an empty registry with the given lifetime and
// per-client bound.
func NewParRequestRegistry(cfg ParConfig) *ParRequestRegistry {
	return &ParRequestRegistry{cfg: cfg, requests: make(map[string]ParRequest)}
}

// Config returns the limits the registry was built with.
func (r *ParRequestRegistry) Config() ParConfig {
	return r.cfg
}

// SetNow moves the module clock used for issuance, claim and expiry.
func (r *ParRequestRegistry) SetNow(now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.now = now
}

// normalizeScope trims every scope entry, drops blanks and duplicates, and
// returns the remaining entries in lexicographic order.
func normalizeScope(scope []string) ([]string, error) {
	seen := make(map[string]struct{}, len(scope))
	cleaned := make([]string, 0, len(scope))
	for _, entry := range scope {
		item := strings.TrimSpace(entry)
		if item == "" {
			return nil, ErrInvalidRequest
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		cleaned = append(cleaned, item)
	}
	sort.Strings(cleaned)
	return cleaned, nil
}

// cloneRequest returns a deep copy so callers can never mutate registry state
// through the slice returned to them.
func cloneRequest(req ParRequest) ParRequest {
	if req.Scope != nil {
		scope := make([]string, len(req.Scope))
		copy(scope, req.Scope)
		req.Scope = scope
	}
	return req
}

// pendingLocked counts the issued or claimed requests owned by one client.
func (r *ParRequestRegistry) pendingLocked(clientID string) int {
	pending := 0
	for _, req := range r.requests {
		if req.ClientID == clientID && (req.State == ParIssued || req.State == ParClaimed) {
			pending++
		}
	}
	return pending
}

// Issue registers a new pushed authorization request for one client.
func (r *ParRequestRegistry) Issue(clientID string, scope []string) (ParRequest, error) {
	if strings.TrimSpace(clientID) == "" {
		return ParRequest{}, ErrInvalidRequest
	}
	cleaned, err := normalizeScope(scope)
	if err != nil {
		return ParRequest{}, err
	}
	if r.cfg.RequestTTL <= 0 {
		return ParRequest{}, ErrInvalidRequest
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if r.cfg.MaxPendingPerClient > 0 && r.pendingLocked(clientID) >= r.cfg.MaxPendingPerClient {
		return ParRequest{}, ErrParBudget
	}

	r.seq++
	requestURI := fmt.Sprintf("urn:par:%s:%d", clientID, r.seq)
	issuedAt := r.now
	req := ParRequest{
		RequestURI: requestURI,
		ClientID:   clientID,
		Scope:      cleaned,
		State:      ParIssued,
		IssuedAt:   issuedAt,
		ExpiresAt:  issuedAt.Add(r.cfg.RequestTTL),
	}
	r.requests[requestURI] = req
	return cloneRequest(req), nil
}

// isExpiredLocked reports whether a request has reached its absolute expiry,
// treating equality with the current clock as expired.
func (r *ParRequestRegistry) isExpiredLocked(req ParRequest) bool {
	return !r.now.Before(req.ExpiresAt)
}

// Claim marks a request_uri as claimed by the original client.
func (r *ParRequestRegistry) Claim(requestURI, clientID string) (ParRequest, error) {
	if strings.TrimSpace(clientID) == "" {
		return ParRequest{}, ErrInvalidRequest
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	req, ok := r.requests[requestURI]
	if !ok {
		return ParRequest{}, ErrRequestUnknown
	}
	if req.ClientID != clientID {
		return ParRequest{}, ErrClientMismatch
	}
	switch req.State {
	case ParClaimed:
		return ParRequest{}, ErrRequestClaimed
	case ParConsumed:
		return ParRequest{}, ErrRequestConsumed
	case ParWithdrawn:
		return ParRequest{}, ErrRequestWithdrawn
	}
	if r.isExpiredLocked(req) {
		return ParRequest{}, ErrRequestExpired
	}
	if req.State != ParIssued {
		return ParRequest{}, ErrRequestExpired
	}

	req.State = ParClaimed
	req.ClaimedAt = r.now
	r.requests[requestURI] = req
	return cloneRequest(req), nil
}

// Consume marks a claimed request_uri as consumed.
func (r *ParRequestRegistry) Consume(requestURI, clientID string) (ParRequest, error) {
	if strings.TrimSpace(clientID) == "" {
		return ParRequest{}, ErrInvalidRequest
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	req, ok := r.requests[requestURI]
	if !ok {
		return ParRequest{}, ErrRequestUnknown
	}
	if req.ClientID != clientID {
		return ParRequest{}, ErrClientMismatch
	}
	switch req.State {
	case ParConsumed:
		return ParRequest{}, ErrRequestConsumed
	case ParWithdrawn:
		return ParRequest{}, ErrRequestWithdrawn
	case ParExpired:
		return ParRequest{}, ErrRequestExpired
	}
	if r.isExpiredLocked(req) {
		return ParRequest{}, ErrRequestExpired
	}
	if req.State != ParClaimed {
		return ParRequest{}, ErrRequestNotClaimed
	}

	req.State = ParConsumed
	req.ConsumedAt = r.now
	r.requests[requestURI] = req
	return cloneRequest(req), nil
}

// Withdraw retires an issued or claimed request_uri.
func (r *ParRequestRegistry) Withdraw(requestURI string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	req, ok := r.requests[requestURI]
	if !ok {
		return ErrRequestUnknown
	}
	switch req.State {
	case ParConsumed:
		return ErrRequestConsumed
	case ParWithdrawn:
		return ErrRequestWithdrawn
	case ParExpired:
		return ErrRequestExpired
	}
	if r.isExpiredLocked(req) {
		return ErrRequestExpired
	}
	if req.State != ParIssued && req.State != ParClaimed {
		return ErrRequestExpired
	}

	req.State = ParWithdrawn
	r.requests[requestURI] = req
	return nil
}

// Lookup returns a copy of one request registration.
func (r *ParRequestRegistry) Lookup(requestURI string) (ParRequest, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	req, ok := r.requests[requestURI]
	if !ok {
		return ParRequest{}, false
	}
	return cloneRequest(req), true
}

// SweepExpired moves expired registrations into the expired tombstone state.
func (r *ParRequestRegistry) SweepExpired() int {
	r.mu.Lock()
	defer r.mu.Unlock()

	swept := 0
	for uri, req := range r.requests {
		if req.State != ParIssued && req.State != ParClaimed {
			continue
		}
		if !r.isExpiredLocked(req) {
			continue
		}
		req.State = ParExpired
		r.requests[uri] = req
		swept++
	}
	return swept
}

// Stats reports the registration counts by state.
func (r *ParRequestRegistry) Stats() ParStats {
	r.mu.Lock()
	defer r.mu.Unlock()

	stats := ParStats{}
	for _, req := range r.requests {
		switch req.State {
		case ParIssued:
			stats.Issued++
			stats.Pending++
		case ParClaimed:
			stats.Claimed++
			stats.Pending++
		case ParConsumed:
			stats.Consumed++
		case ParExpired:
			stats.Expired++
		case ParWithdrawn:
			stats.Withdrawn++
		}
	}
	return stats
}

// Snapshot exports the sequence and all request registrations.
func (r *ParRequestRegistry) Snapshot() ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	requests := make([]ParRequest, 0, len(r.requests))
	for _, req := range r.requests {
		requests = append(requests, cloneRequest(req))
	}
	sort.Slice(requests, func(i, j int) bool {
		return requests[i].RequestURI < requests[j].RequestURI
	})
	data, err := json.Marshal(parSnapshot{Seq: r.seq, Requests: requests})
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	return data, nil
}

// Restore replaces the whole registry state from a snapshot.
func (r *ParRequestRegistry) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snap parSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	if snap.Seq < 0 {
		return ErrBadSnapshot
	}

	next := make(map[string]ParRequest, len(snap.Requests))
	for _, req := range snap.Requests {
		if req.RequestURI == "" || req.ClientID == "" {
			return ErrBadSnapshot
		}
		if _, dup := next[req.RequestURI]; dup {
			return ErrBadSnapshot
		}
		switch req.State {
		case ParIssued, ParClaimed, ParConsumed, ParExpired, ParWithdrawn:
		default:
			return ErrBadSnapshot
		}
		if req.IssuedAt.IsZero() || req.ExpiresAt.IsZero() {
			return ErrBadSnapshot
		}
		next[req.RequestURI] = cloneRequest(req)
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.seq = snap.Seq
	r.requests = next
	return nil
}
