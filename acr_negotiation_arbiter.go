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

const (
	snapshotKind    = "gsb/batch60-go-safety-auth-14/AcrNegotiationArbiter"
	snapshotVersion = 1
)

type snapshotCounters struct {
	NoIntersection int `json:"no_intersection"`
}

type snapshotDocument struct {
	Kind     string           `json:"kind"`
	Version  int              `json:"version"`
	Config   AcrConfig        `json:"config"`
	Methods  []AcrMethod      `json:"methods"`
	Requests []Negotiation    `json:"requests"`
	Counters snapshotCounters `json:"counters"`
}

type restoredState struct {
	cfg            AcrConfig
	methods        []AcrMethod
	methodExists   map[string]struct{}
	requests       map[string]*Negotiation
	requestOrder   []string
	noIntersection int
}

// AcrNegotiationArbiter owns supported authentication methods and the
// negotiation state of every request. All state is guarded by mu so that
// concurrent selection and registration settle exactly once.
type AcrNegotiationArbiter struct {
	cfg AcrConfig
	now time.Time
	mu  sync.Mutex

	methods      []AcrMethod
	methodExists map[string]struct{}

	requests     map[string]*Negotiation
	requestOrder []string

	noIntersection int
}

// NewAcrNegotiationArbiter builds an empty arbiter with the given bound.
func NewAcrNegotiationArbiter(cfg AcrConfig) *AcrNegotiationArbiter {
	return &AcrNegotiationArbiter{
		cfg:          cfg,
		now:          time.Now().UTC(),
		methodExists: make(map[string]struct{}),
		requests:     make(map[string]*Negotiation),
	}
}

// Config returns the limits the arbiter was built with.
func (a *AcrNegotiationArbiter) Config() AcrConfig {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg
}

// SetNow moves the module clock used for request timestamps.
func (a *AcrNegotiationArbiter) SetNow(now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.now = now
}

// RegisterMethod adds one supported authentication method with its strength.
// Methods are retained in registration order.
func (a *AcrNegotiationArbiter) RegisterMethod(acr string, strength int) error {
	if strings.TrimSpace(acr) == "" || strength <= 0 {
		return ErrInvalidRequest
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if _, exists := a.methodExists[acr]; exists {
		return ErrMethodExists
	}
	a.methodExists[acr] = struct{}{}
	a.methods = append(a.methods, AcrMethod{
		Acr:          acr,
		Strength:     strength,
		RegisteredAt: a.now,
	})
	return nil
}

// Request records one authentication request with its ordered acceptable
// values. The acceptable values are copied, so later caller mutations do not
// affect the registered request.
func (a *AcrNegotiationArbiter) Request(requestID, subjectID string, acrValues []string) (Negotiation, error) {
	if strings.TrimSpace(requestID) == "" || strings.TrimSpace(subjectID) == "" {
		return Negotiation{}, ErrInvalidRequest
	}
	if len(acrValues) < 1 || len(acrValues) > 8 {
		return Negotiation{}, ErrInvalidRequest
	}

	values := make([]string, len(acrValues))
	copy(values, acrValues)
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if strings.TrimSpace(value) == "" {
			return Negotiation{}, ErrInvalidRequest
		}
		if _, duplicate := seen[value]; duplicate {
			return Negotiation{}, ErrInvalidRequest
		}
		seen[value] = struct{}{}
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	if _, exists := a.requests[requestID]; exists {
		return Negotiation{}, ErrRequestExists
	}
	if a.cfg.MaxPendingPerSubject > 0 &&
		a.pendingForSubjectLocked(subjectID) >= a.cfg.MaxPendingPerSubject {
		return Negotiation{}, ErrPendingBudget
	}

	record := &Negotiation{
		RequestID: requestID,
		SubjectID: subjectID,
		Requested: values,
		State:     NegotiationStateRequested,
		CreatedAt: a.now,
	}
	a.requests[requestID] = record
	a.requestOrder = append(a.requestOrder, requestID)
	return cloneNegotiation(record), nil
}

// Select chooses the strongest registered method inside the request's
// acceptable intersection. An empty intersection fails closed: the request is
// rejected and no unrequested method is ever chosen.
func (a *AcrNegotiationArbiter) Select(requestID string) (Negotiation, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	record, exists := a.requests[requestID]
	if !exists {
		return Negotiation{}, ErrRequestNotFound
	}

	switch record.State {
	case NegotiationStateRequested:
		chosen := a.chooseLocked(record.Requested)
		if chosen == nil {
			record.State = NegotiationStateRejected
			record.RejectedAt = a.now
			a.noIntersection++
			return cloneNegotiation(record), ErrNoAcceptableAcr
		}
		record.State = NegotiationStateSelected
		record.SelectedAcr = chosen.Acr
		record.SelectedStrength = chosen.Strength
		record.SelectedAt = a.now
		return cloneNegotiation(record), nil
	case NegotiationStateRejected:
		// Terminal failure: repeat calls return the same rejection and never
		// re-evaluate methods registered later.
		return cloneNegotiation(record), ErrNoAcceptableAcr
	case NegotiationStateSelected, NegotiationStateSatisfied:
		// Idempotent: keep the original method and selection timestamp.
		return cloneNegotiation(record), nil
	default:
		return cloneNegotiation(record), ErrInvalidState
	}
}

// Satisfy confirms that the selected method was used for the request.
func (a *AcrNegotiationArbiter) Satisfy(requestID, acr string) (Negotiation, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	record, exists := a.requests[requestID]
	if !exists {
		return Negotiation{}, ErrRequestNotFound
	}

	switch record.State {
	case NegotiationStateRequested:
		return cloneNegotiation(record), ErrNotSelected
	case NegotiationStateRejected:
		return cloneNegotiation(record), ErrInvalidState
	case NegotiationStateSelected:
		if acr != record.SelectedAcr {
			return cloneNegotiation(record), ErrAcrMismatch
		}
		record.State = NegotiationStateSatisfied
		record.SatisfiedAt = a.now
		return cloneNegotiation(record), nil
	case NegotiationStateSatisfied:
		// Repeated confirmation with the same method is success; any other
		// method is a mismatch and the terminal state is untouched.
		if acr != record.SelectedAcr {
			return cloneNegotiation(record), ErrAcrMismatch
		}
		return cloneNegotiation(record), nil
	default:
		return cloneNegotiation(record), ErrInvalidState
	}
}

// Lookup returns one request by id.
func (a *AcrNegotiationArbiter) Lookup(requestID string) (Negotiation, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	record, exists := a.requests[requestID]
	if !exists {
		return Negotiation{}, false
	}
	return cloneNegotiation(record), true
}

// RequestsFor returns all requests of one subject ordered by creation time
// and then request id.
func (a *AcrNegotiationArbiter) RequestsFor(subjectID string) []Negotiation {
	a.mu.Lock()
	defer a.mu.Unlock()

	result := make([]Negotiation, 0)
	for _, requestID := range a.requestOrder {
		record := a.requests[requestID]
		if record.SubjectID == subjectID {
			result = append(result, cloneNegotiation(record))
		}
	}
	sort.SliceStable(result, func(i, j int) bool {
		if result[i].CreatedAt.Equal(result[j].CreatedAt) {
			return result[i].RequestID < result[j].RequestID
		}
		return result[i].CreatedAt.Before(result[j].CreatedAt)
	})
	return result
}

// Stats reports methods, requests and negotiation outcomes. Pending counts
// requests in the requested and selected states.
func (a *AcrNegotiationArbiter) Stats() AcrStats {
	a.mu.Lock()
	defer a.mu.Unlock()

	stats := AcrStats{
		Methods:        len(a.methods),
		Requests:       len(a.requestOrder),
		NoIntersection: a.noIntersection,
	}
	for _, requestID := range a.requestOrder {
		switch a.requests[requestID].State {
		case NegotiationStateRequested:
			stats.Pending++
		case NegotiationStateSelected:
			stats.Pending++
			stats.Selected++
		case NegotiationStateSatisfied:
			stats.Satisfied++
		case NegotiationStateRejected:
			stats.Rejected++
		}
	}
	return stats
}

// Snapshot exports methods (strength and registration order), every request
// (acceptable values, selection, state and timestamps), counters and config.
func (a *AcrNegotiationArbiter) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	snapshot := snapshotDocument{
		Kind:     snapshotKind,
		Version:  snapshotVersion,
		Config:   a.cfg,
		Methods:  make([]AcrMethod, len(a.methods)),
		Requests: make([]Negotiation, 0, len(a.requestOrder)),
		Counters: snapshotCounters{NoIntersection: a.noIntersection},
	}
	copy(snapshot.Methods, a.methods)
	for _, requestID := range a.requestOrder {
		snapshot.Requests = append(snapshot.Requests, cloneNegotiation(a.requests[requestID]))
	}
	return json.Marshal(snapshot)
}

// Restore replaces the whole arbiter state from a snapshot. The payload is
// fully decoded and validated before the live state is touched, so an empty or
// unrecognizable snapshot returns ErrBadSnapshot and leaves the arbiter
// unchanged.
func (a *AcrNegotiationArbiter) Restore(data []byte) error {
	restored, err := decodeSnapshot(data)
	if err != nil {
		return err
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	a.cfg = restored.cfg
	a.methods = restored.methods
	a.methodExists = restored.methodExists
	a.requests = restored.requests
	a.requestOrder = restored.requestOrder
	a.noIntersection = restored.noIntersection
	return nil
}

func (a *AcrNegotiationArbiter) pendingForSubjectLocked(subjectID string) int {
	pending := 0
	for _, requestID := range a.requestOrder {
		record := a.requests[requestID]
		if record.SubjectID != subjectID {
			continue
		}
		if record.State == NegotiationStateRequested || record.State == NegotiationStateSelected {
			pending++
		}
	}
	return pending
}

// chooseLocked returns the strongest registered method contained in the
// request's acceptable values. Equal strengths break on the smallest
// lexicographic Acr id, making every selection reproducible.
func (a *AcrNegotiationArbiter) chooseLocked(acceptable []string) *AcrMethod {
	wanted := make(map[string]struct{}, len(acceptable))
	for _, acr := range acceptable {
		wanted[acr] = struct{}{}
	}

	var best *AcrMethod
	for index := range a.methods {
		method := &a.methods[index]
		if _, ok := wanted[method.Acr]; !ok {
			continue
		}
		if best == nil ||
			method.Strength > best.Strength ||
			(method.Strength == best.Strength && method.Acr < best.Acr) {
			best = method
		}
	}
	return best
}

func cloneNegotiation(record *Negotiation) Negotiation {
	clone := *record
	if record.Requested != nil {
		clone.Requested = append(make([]string, 0, len(record.Requested)), record.Requested...)
	}
	return clone
}

func decodeSnapshot(data []byte) (*restoredState, error) {
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil, ErrBadSnapshot
	}

	var snapshot snapshotDocument
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	if snapshot.Kind != snapshotKind || snapshot.Version != snapshotVersion {
		return nil, ErrBadSnapshot
	}

	state := &restoredState{
		cfg:          snapshot.Config,
		methods:      make([]AcrMethod, 0, len(snapshot.Methods)),
		methodExists: make(map[string]struct{}, len(snapshot.Methods)),
		requests:     make(map[string]*Negotiation, len(snapshot.Requests)),
		requestOrder: make([]string, 0, len(snapshot.Requests)),
	}
	strengthByAcr := make(map[string]int, len(snapshot.Methods))

	for _, method := range snapshot.Methods {
		if strings.TrimSpace(method.Acr) == "" || method.Strength <= 0 {
			return nil, ErrBadSnapshot
		}
		if _, duplicate := state.methodExists[method.Acr]; duplicate {
			return nil, ErrBadSnapshot
		}
		state.methodExists[method.Acr] = struct{}{}
		strengthByAcr[method.Acr] = method.Strength
		state.methods = append(state.methods, method)
	}

	rejected := 0
	for index := range snapshot.Requests {
		request := snapshot.Requests[index]
		if strings.TrimSpace(request.RequestID) == "" || strings.TrimSpace(request.SubjectID) == "" {
			return nil, ErrBadSnapshot
		}
		if len(request.Requested) < 1 || len(request.Requested) > 8 {
			return nil, ErrBadSnapshot
		}
		values := make([]string, len(request.Requested))
		seen := make(map[string]struct{}, len(values))
		for i, value := range request.Requested {
			if strings.TrimSpace(value) == "" {
				return nil, ErrBadSnapshot
			}
			if _, duplicate := seen[value]; duplicate {
				return nil, ErrBadSnapshot
			}
			seen[value] = struct{}{}
			values[i] = value
		}
		if _, duplicate := state.requests[request.RequestID]; duplicate {
			return nil, ErrBadSnapshot
		}

		switch request.State {
		case NegotiationStateRequested:
			if request.SelectedAcr != "" || request.SelectedStrength != 0 {
				return nil, ErrBadSnapshot
			}
		case NegotiationStateSelected, NegotiationStateSatisfied:
			if request.SelectedAcr == "" || request.SelectedStrength <= 0 {
				return nil, ErrBadSnapshot
			}
			strength, ok := strengthByAcr[request.SelectedAcr]
			if !ok || strength != request.SelectedStrength {
				return nil, ErrBadSnapshot
			}
		case NegotiationStateRejected:
			if request.SelectedAcr != "" || request.SelectedStrength != 0 {
				return nil, ErrBadSnapshot
			}
			rejected++
		default:
			return nil, ErrBadSnapshot
		}

		request.Requested = values
		state.requests[request.RequestID] = &request
		state.requestOrder = append(state.requestOrder, request.RequestID)
	}

	if snapshot.Counters.NoIntersection < 0 || snapshot.Counters.NoIntersection != rejected {
		return nil, ErrBadSnapshot
	}
	state.noIntersection = snapshot.Counters.NoIntersection

	return state, nil
}
