package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering methods, accepting requests, selecting a
// method and confirming satisfaction.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrMethodExists    = errors.New("authentication method already registered")
	ErrRequestExists   = errors.New("request id already used")
	ErrRequestNotFound = errors.New("request not found")
	ErrNoAcceptableAcr = errors.New("no acceptable authentication context")
	ErrNotSelected     = errors.New("request has not been selected")
	ErrAcrMismatch     = errors.New("confirmed method differs from the selection")
	ErrInvalidState    = errors.New("request is in an invalid state")
	ErrPendingBudget   = errors.New("pending request budget exhausted")
	ErrBadSnapshot     = errors.New("malformed negotiation snapshot")
)

// AcrConfig carries the bound on pending negotiations kept for one subject.
// A non-positive value means no bound.
type AcrConfig struct {
	MaxPendingPerSubject int
}

// NegotiationState is the lifecycle position of one authentication request.
type NegotiationState string

const (
	// NegotiationStateRequested marks a request that has not been evaluated.
	NegotiationStateRequested NegotiationState = "requested"
	// NegotiationStateSelected marks a request with a chosen method.
	NegotiationStateSelected NegotiationState = "selected"
	// NegotiationStateSatisfied marks a request whose chosen method was
	// confirmed.
	NegotiationStateSatisfied NegotiationState = "satisfied"
	// NegotiationStateRejected marks a request with no acceptable method.
	NegotiationStateRejected NegotiationState = "rejected"
)

// AcrMethod is one authentication method the service supports.
type AcrMethod struct {
	Acr          string
	Strength     int
	RegisteredAt time.Time
}

// Negotiation is one authentication request and its deterministic selection.
type Negotiation struct {
	RequestID        string
	SubjectID        string
	Requested        []string
	SelectedAcr      string
	SelectedStrength int
	State            NegotiationState
	CreatedAt        time.Time
	SelectedAt       time.Time
	SatisfiedAt      time.Time
	RejectedAt       time.Time
}

// AcrStats reports method and request occupancy.
type AcrStats struct {
	Methods        int
	Requests       int
	Pending        int
	Selected       int
	Satisfied      int
	Rejected       int
	NoIntersection int
}

// AcrNegotiationArbiter owns supported authentication methods and the
// negotiation state of every request.
type AcrNegotiationArbiter struct {
	cfg AcrConfig
	now time.Time
	mu  sync.Mutex
}

// NewAcrNegotiationArbiter builds an empty arbiter with the given bound.
func NewAcrNegotiationArbiter(cfg AcrConfig) *AcrNegotiationArbiter {
	return &AcrNegotiationArbiter{cfg: cfg}
}

// Config returns the limits the arbiter was built with.
func (a *AcrNegotiationArbiter) Config() AcrConfig {
	return a.cfg
}

// SetNow moves the module clock used for request timestamps.
func (a *AcrNegotiationArbiter) SetNow(now time.Time) {
	a.now = now
}

// RegisterMethod adds one supported authentication method with its strength.
func (a *AcrNegotiationArbiter) RegisterMethod(acr string, strength int) error {
	return errNotImplemented
}

// Request records one authentication request with its ordered acceptable
// values.
func (a *AcrNegotiationArbiter) Request(requestID, subjectID string, acrValues []string) (Negotiation, error) {
	return Negotiation{}, errNotImplemented
}

// Select chooses the strongest supported requested method and rejects the
// request when the intersection is empty.
func (a *AcrNegotiationArbiter) Select(requestID string) (Negotiation, error) {
	return Negotiation{}, errNotImplemented
}

// Satisfy confirms that the selected method was used for the request.
func (a *AcrNegotiationArbiter) Satisfy(requestID, acr string) (Negotiation, error) {
	return Negotiation{}, errNotImplemented
}

// Lookup returns one request.
func (a *AcrNegotiationArbiter) Lookup(requestID string) (Negotiation, bool) {
	return Negotiation{}, false
}

// RequestsFor returns the requests of one subject in creation order.
func (a *AcrNegotiationArbiter) RequestsFor(subjectID string) []Negotiation {
	return nil
}

// Stats reports methods, requests and negotiation outcomes.
func (a *AcrNegotiationArbiter) Stats() AcrStats {
	return AcrStats{}
}

// Snapshot exports methods, requests and counters.
func (a *AcrNegotiationArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole arbiter state from a snapshot.
func (a *AcrNegotiationArbiter) Restore(data []byte) error {
	return errNotImplemented
}
