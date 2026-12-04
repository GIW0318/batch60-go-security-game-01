package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// Request status values kept by the correlation ledger.
const (
	RequestStatusPending  = "pending"
	RequestStatusMatched  = "matched"
	RequestStatusConsumed = "consumed"
)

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

// SamlCorrelationLedger owns authentication requests, the responses bound to
// them and the assertions already consumed.
type SamlCorrelationLedger struct {
	cfg SamlLedgerConfig
	now time.Time
	mu  sync.Mutex
}

// NewSamlCorrelationLedger builds an empty ledger with the given bound.
func NewSamlCorrelationLedger(cfg SamlLedgerConfig) *SamlCorrelationLedger {
	return &SamlCorrelationLedger{cfg: cfg}
}

// Config returns the limits the ledger was built with.
func (l *SamlCorrelationLedger) Config() SamlLedgerConfig {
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
	return SamlRequest{}, errNotImplemented
}

// Match binds one response and one assertion to a pending request.
func (l *SamlCorrelationLedger) Match(requestID, responseID, assertionID string) (SamlCorrelation, error) {
	return SamlCorrelation{}, errNotImplemented
}

// Consume consumes the correlation of one matched request.
func (l *SamlCorrelationLedger) Consume(requestID string) (SamlCorrelation, error) {
	return SamlCorrelation{}, errNotImplemented
}

// LookupRequest returns one authentication request.
func (l *SamlCorrelationLedger) LookupRequest(requestID string) (SamlRequest, bool) {
	return SamlRequest{}, false
}

// LookupResponse returns the correlation bound to one response identifier.
func (l *SamlCorrelationLedger) LookupResponse(responseID string) (SamlCorrelation, bool) {
	return SamlCorrelation{}, false
}

// AssertionConsumed reports whether an assertion has been consumed.
func (l *SamlCorrelationLedger) AssertionConsumed(assertionID string) bool {
	return false
}

// Stats reports request counts by status plus the number of bound responses
// and consumed assertions.
func (l *SamlCorrelationLedger) Stats() SamlLedgerStats {
	return SamlLedgerStats{}
}

// Snapshot exports every request and correlation.
func (l *SamlCorrelationLedger) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole ledger state from a snapshot.
func (l *SamlCorrelationLedger) Restore(data []byte) error {
	return errNotImplemented
}
