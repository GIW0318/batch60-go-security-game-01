package task

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"
)

// Request status values kept by the correlation ledger.
const (
	RequestStatusPending  = "pending"
	RequestStatusMatched  = "matched"
	RequestStatusConsumed = "consumed"
)

const (
	assertionStateBound    = "bound"
	assertionStateConsumed = "consumed"
)

const snapshotKind = "saml-correlation-ledger-v1"

// Errors reported while correlating assertions with authentication requests.
var (
	ErrInvalidRequest    = errors.New("invalid request")
	ErrRequestExists     = errors.New("authentication request already exists")
	ErrRequestUnknown    = errors.New("authentication request unknown")
	ErrRequestConsumed   = errors.New("authentication request already consumed")
	ErrRequestNotMatched = errors.New("authentication request not matched")
	ErrRequestBudget     = errors.New("authentication request budget exhausted")
	ErrResponseMismatch  = errors.New("response does not match the bound request")
	ErrResponseReplayed  = errors.New("response already used")
	ErrAssertionReplayed = errors.New("assertion already used")
	ErrBadSnapshot       = errors.New("malformed correlation snapshot")
)

// SamlLedgerConfig bounds the number of authentication requests kept by one
// ledger. A non-positive value means no bound.
type SamlLedgerConfig struct {
	MaxRequests int
}

// SamlRequest is one outstanding authentication request.
type SamlRequest struct {
	RequestID   string
	RelayState  string
	Status      string
	ResponseID  string
	AssertionID string
	Version     int
	CreatedAt   time.Time
	ConsumedAt  time.Time
}

// SamlCorrelation is one request to response to assertion binding.
type SamlCorrelation struct {
	RequestID   string
	ResponseID  string
	AssertionID string
	Status      string
	ConsumedAt  time.Time
}

// SamlLedgerStats reports the current correlation occupancy.
type SamlLedgerStats struct {
	Requests   int
	Pending    int
	Matched    int
	Consumed   int
	Responses  int
	Assertions int
}

// assertionBinding records which request owns an assertion and whether that
// assertion is only bound or already consumed.
type assertionBinding struct {
	RequestID string
	State     string
}

// ledgerSnapshot is the portable, JSON-encoded representation of a ledger.
type ledgerSnapshot struct {
	Kind       string                      `json:"kind"`
	Config     SamlLedgerConfig            `json:"config"`
	Now        time.Time                   `json:"now"`
	Requests   map[string]SamlRequest      `json:"requests"`
	Responses  map[string]string           `json:"responses"`
	Assertions map[string]assertionBinding `json:"assertions"`
}

// SamlCorrelationLedger owns authentication requests, the responses bound to
// them and the assertions already consumed. Every operation holds mu, so a
// match or consumption and all of its index updates are atomic.
type SamlCorrelationLedger struct {
	cfg        SamlLedgerConfig
	now        time.Time
	mu         sync.Mutex
	requests   map[string]*SamlRequest
	responses  map[string]string           // responseID -> requestID
	assertions map[string]assertionBinding // assertionID -> owner and state
}

// NewSamlCorrelationLedger builds an empty ledger with the given bound.
func NewSamlCorrelationLedger(cfg SamlLedgerConfig) *SamlCorrelationLedger {
	return &SamlCorrelationLedger{
		cfg:        cfg,
		requests:   make(map[string]*SamlRequest),
		responses:  make(map[string]string),
		assertions: make(map[string]assertionBinding),
	}
}

// Config returns the limits the ledger was built with.
func (l *SamlCorrelationLedger) Config() SamlLedgerConfig {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.cfg
}

// SetNow moves the module clock used for request and consumption timestamps.
func (l *SamlCorrelationLedger) SetNow(now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.now = now
}

// BeginRequest records one pending authentication request.
func (l *SamlCorrelationLedger) BeginRequest(requestID, relayState string) (SamlRequest, error) {
	id := strings.TrimSpace(requestID)
	if id == "" {
		return SamlRequest{}, ErrInvalidRequest
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.requests[id]; ok {
		return SamlRequest{}, ErrRequestExists
	}
	if l.cfg.MaxRequests > 0 && len(l.requests) >= l.cfg.MaxRequests {
		return SamlRequest{}, ErrRequestBudget
	}
	request := &SamlRequest{
		RequestID:  id,
		RelayState: relayState,
		Status:     RequestStatusPending,
		Version:    1,
		CreatedAt:  l.now,
	}
	l.requests[id] = request
	return *request, nil
}

// Match binds one response and one assertion to a pending request.
func (l *SamlCorrelationLedger) Match(requestID, responseID, assertionID string) (SamlCorrelation, error) {
	reqID := strings.TrimSpace(requestID)
	respID := strings.TrimSpace(responseID)
	assertID := strings.TrimSpace(assertionID)
	if reqID == "" || respID == "" || assertID == "" {
		return SamlCorrelation{}, ErrInvalidRequest
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	request, ok := l.requests[reqID]
	if !ok {
		// An early response has no request to bind to and must not leave
		// any trace in the one-time identifier sets.
		return SamlCorrelation{}, ErrRequestUnknown
	}

	if request.Status == RequestStatusConsumed {
		return SamlCorrelation{}, ErrRequestConsumed
	}

	if request.Status == RequestStatusMatched {
		// The one-time identifiers win over the mismatch classification:
		// redelivering the bound response is always a replay, and reusing
		// the bound assertion with another response is a replay too.
		if _, used := l.responses[respID]; used {
			return SamlCorrelation{}, ErrResponseReplayed
		}
		if _, used := l.assertions[assertID]; used {
			return SamlCorrelation{}, ErrAssertionReplayed
		}
		return SamlCorrelation{}, ErrResponseMismatch
	}

	if _, used := l.responses[respID]; used {
		return SamlCorrelation{}, ErrResponseReplayed
	}
	if _, used := l.assertions[assertID]; used {
		return SamlCorrelation{}, ErrAssertionReplayed
	}

	request.Status = RequestStatusMatched
	request.ResponseID = respID
	request.AssertionID = assertID
	request.Version++
	l.responses[respID] = reqID
	l.assertions[assertID] = assertionBinding{RequestID: reqID, State: assertionStateBound}

	return SamlCorrelation{
		RequestID:   reqID,
		ResponseID:  respID,
		AssertionID: assertID,
		Status:      RequestStatusMatched,
	}, nil
}

// Consume consumes the correlation of one matched request.
func (l *SamlCorrelationLedger) Consume(requestID string) (SamlCorrelation, error) {
	id := strings.TrimSpace(requestID)

	l.mu.Lock()
	defer l.mu.Unlock()

	request, ok := l.requests[id]
	if !ok {
		return SamlCorrelation{}, ErrRequestUnknown
	}
	switch request.Status {
	case RequestStatusPending:
		return SamlCorrelation{}, ErrRequestNotMatched
	case RequestStatusConsumed:
		return SamlCorrelation{}, ErrRequestConsumed
	case RequestStatusMatched:
		request.Status = RequestStatusConsumed
		request.Version++
		request.ConsumedAt = l.now
		l.assertions[request.AssertionID] = assertionBinding{
			RequestID: id,
			State:     assertionStateConsumed,
		}
		return SamlCorrelation{
			RequestID:   id,
			ResponseID:  request.ResponseID,
			AssertionID: request.AssertionID,
			Status:      RequestStatusConsumed,
			ConsumedAt:  request.ConsumedAt,
		}, nil
	default:
		return SamlCorrelation{}, ErrInvalidRequest
	}
}

// LookupRequest returns one authentication request.
func (l *SamlCorrelationLedger) LookupRequest(requestID string) (SamlRequest, bool) {
	id := strings.TrimSpace(requestID)
	l.mu.Lock()
	defer l.mu.Unlock()
	request, ok := l.requests[id]
	if !ok {
		return SamlRequest{}, false
	}
	return *request, true
}

// LookupResponse returns the correlation bound to one response identifier.
func (l *SamlCorrelationLedger) LookupResponse(responseID string) (SamlCorrelation, bool) {
	id := strings.TrimSpace(responseID)
	l.mu.Lock()
	defer l.mu.Unlock()
	requestID, ok := l.responses[id]
	if !ok {
		return SamlCorrelation{}, false
	}
	request := l.requests[requestID]
	return SamlCorrelation{
		RequestID:   request.RequestID,
		ResponseID:  request.ResponseID,
		AssertionID: request.AssertionID,
		Status:      request.Status,
		ConsumedAt:  request.ConsumedAt,
	}, true
}

// AssertionConsumed reports whether an assertion has been consumed.
func (l *SamlCorrelationLedger) AssertionConsumed(assertionID string) bool {
	id := strings.TrimSpace(assertionID)
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.assertions[id].State == assertionStateConsumed
}

// Stats reports request counts by status plus the number of bound responses
// and consumed assertions.
func (l *SamlCorrelationLedger) Stats() SamlLedgerStats {
	l.mu.Lock()
	defer l.mu.Unlock()

	stats := SamlLedgerStats{
		Requests:  len(l.requests),
		Responses: len(l.responses),
	}
	for _, request := range l.requests {
		switch request.Status {
		case RequestStatusPending:
			stats.Pending++
		case RequestStatusMatched:
			stats.Matched++
		case RequestStatusConsumed:
			stats.Consumed++
		}
	}
	for _, binding := range l.assertions {
		if binding.State == assertionStateConsumed {
			stats.Assertions++
		}
	}
	return stats
}

// Snapshot exports every request and correlation together with the one-time
// response and assertion identifier sets.
func (l *SamlCorrelationLedger) Snapshot() ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	snap := ledgerSnapshot{
		Kind:       snapshotKind,
		Config:     l.cfg,
		Now:        l.now,
		Requests:   make(map[string]SamlRequest, len(l.requests)),
		Responses:  make(map[string]string, len(l.responses)),
		Assertions: make(map[string]assertionBinding, len(l.assertions)),
	}
	for id, request := range l.requests {
		snap.Requests[id] = *request
	}
	for responseID, requestID := range l.responses {
		snap.Responses[responseID] = requestID
	}
	for assertionID, binding := range l.assertions {
		snap.Assertions[assertionID] = binding
	}
	return json.Marshal(snap)
}

// Restore replaces the whole ledger state from a snapshot. Bad or empty
// payloads return ErrBadSnapshot and leave the current ledger untouched.
func (l *SamlCorrelationLedger) Restore(data []byte) error {
	if len(strings.TrimSpace(string(data))) == 0 {
		return ErrBadSnapshot
	}

	var snap ledgerSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Kind != snapshotKind {
		return ErrBadSnapshot
	}

	requests := make(map[string]*SamlRequest, len(snap.Requests))
	responses := make(map[string]string)
	assertions := make(map[string]assertionBinding)

	for key, record := range snap.Requests {
		if strings.TrimSpace(key) == "" || key != record.RequestID {
			return ErrBadSnapshot
		}
		switch record.Status {
		case RequestStatusPending:
			if record.ResponseID != "" || record.AssertionID != "" ||
				!record.ConsumedAt.IsZero() || record.Version < 1 {
				return ErrBadSnapshot
			}
		case RequestStatusMatched, RequestStatusConsumed:
			if strings.TrimSpace(record.ResponseID) == "" ||
				strings.TrimSpace(record.AssertionID) == "" || record.Version < 1 {
				return ErrBadSnapshot
			}
			if record.Status == RequestStatusMatched && !record.ConsumedAt.IsZero() {
				return ErrBadSnapshot
			}
			if record.Status == RequestStatusConsumed && record.ConsumedAt.IsZero() {
				return ErrBadSnapshot
			}
			if _, dup := responses[record.ResponseID]; dup {
				return ErrBadSnapshot
			}
			responses[record.ResponseID] = record.RequestID
			state := assertionStateBound
			if record.Status == RequestStatusConsumed {
				state = assertionStateConsumed
			}
			if _, dup := assertions[record.AssertionID]; dup {
				return ErrBadSnapshot
			}
			assertions[record.AssertionID] = assertionBinding{
				RequestID: record.RequestID,
				State:     state,
			}
		default:
			return ErrBadSnapshot
		}
		entry := record
		requests[key] = &entry
	}

	if len(responses) != len(snap.Responses) {
		return ErrBadSnapshot
	}
	for responseID, owner := range snap.Responses {
		if responses[responseID] != owner {
			return ErrBadSnapshot
		}
	}
	if len(assertions) != len(snap.Assertions) {
		return ErrBadSnapshot
	}
	for assertionID, binding := range snap.Assertions {
		got, ok := assertions[assertionID]
		if !ok || got != binding {
			return ErrBadSnapshot
		}
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	l.cfg = snap.Config
	l.now = snap.Now
	l.requests = requests
	l.responses = responses
	l.assertions = assertions
	return nil
}
