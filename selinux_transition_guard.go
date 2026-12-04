package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering domains, rules and transitions.
var (
	ErrInvalidRequest       = errors.New("invalid request")
	ErrDomainExists         = errors.New("domain already defined")
	ErrDomainBudget         = errors.New("domain budget exhausted")
	ErrUnknownDomain        = errors.New("unknown domain")
	ErrBooleanExists        = errors.New("boolean already defined")
	ErrBooleanNotFound      = errors.New("boolean not found")
	ErrSelfTransition       = errors.New("self transition is not allowed")
	ErrRuleExists           = errors.New("transition rule already exists")
	ErrRuleNotFound         = errors.New("transition rule not found")
	ErrRuleBudget           = errors.New("transition rule budget exhausted")
	ErrTransitionDenied     = errors.New("transition denied")
	ErrBooleanDenied        = errors.New("boolean disables the transition")
	ErrPendingBudget        = errors.New("pending transition budget exhausted")
	ErrTransitionNotFound   = errors.New("transition not found")
	ErrAlreadyCommitted     = errors.New("transition already committed")
	ErrTransitionAborted    = errors.New("transition already aborted")
	ErrTransitionNotPending = errors.New("transition is not pending")
	ErrBadSnapshot          = errors.New("malformed transition snapshot")
)

// SelinuxConfig carries the limits enforced by the guard.
type SelinuxConfig struct {
	MaxDomains int
	MaxRules   int
	MaxPending int
}

// DomainInfo describes one defined domain.
type DomainInfo struct {
	Name  string
	Rules int
}

// BooleanInfo describes one policy boolean.
type BooleanInfo struct {
	Name  string
	Value bool
}

// TransitionState is one state of a domain transition request.
type TransitionState string

// Transition states.
const (
	TransitionPending   TransitionState = "pending"
	TransitionCommitted TransitionState = "committed"
	TransitionDenied    TransitionState = "denied"
	TransitionAborted   TransitionState = "aborted"
)

// Transition is one two-phase domain transition.
type Transition struct {
	ID     string
	Source string
	Target string
	State  TransitionState
	Seq    int
}

// SelinuxStats reports the rule matrix and transition states.
type SelinuxStats struct {
	Domains   int
	Booleans  int
	Rules     int
	Pending   int
	Committed int
	Denied    int
	Aborted   int
	Rejected  int
}

// SelinuxTransitionGuard owns domains, booleans, rules and transitions.
type SelinuxTransitionGuard struct {
	cfg SelinuxConfig
	mu  sync.Mutex
}

// NewSelinuxTransitionGuard builds an empty guard with the given limits.
func NewSelinuxTransitionGuard(cfg SelinuxConfig) *SelinuxTransitionGuard {
	return &SelinuxTransitionGuard{cfg: cfg}
}

// Config returns the limits the guard was built with.
func (g *SelinuxTransitionGuard) Config() SelinuxConfig {
	return g.cfg
}

// DefineDomain registers one domain.
func (g *SelinuxTransitionGuard) DefineDomain(name string) error {
	return errNotImplemented
}

// DefineBoolean registers one policy boolean with its initial value.
func (g *SelinuxTransitionGuard) DefineBoolean(name string, value bool) error {
	return errNotImplemented
}

// SetBoolean changes the current value of one boolean.
func (g *SelinuxTransitionGuard) SetBoolean(name string, value bool) error {
	return errNotImplemented
}

// Boolean returns the current value of one boolean.
func (g *SelinuxTransitionGuard) Boolean(name string) (BooleanInfo, bool) {
	return BooleanInfo{}, false
}

// Allow adds an unconditional transition rule.
func (g *SelinuxTransitionGuard) Allow(source, target string) error {
	return errNotImplemented
}

// AllowWhen adds a conditional transition rule bound to one boolean.
func (g *SelinuxTransitionGuard) AllowWhen(source, target, boolean string) error {
	return errNotImplemented
}

// Deny removes one transition rule.
func (g *SelinuxTransitionGuard) Deny(source, target string) error {
	return errNotImplemented
}

// Check evaluates one transition against the current rules and booleans.
func (g *SelinuxTransitionGuard) Check(source, target string) error {
	return errNotImplemented
}

// Begin creates a pending transition request.
func (g *SelinuxTransitionGuard) Begin(source, target string) (Transition, error) {
	return Transition{}, errNotImplemented
}

// Commit re-evaluates and completes one pending transition.
func (g *SelinuxTransitionGuard) Commit(transitionID string) (Transition, error) {
	return Transition{}, errNotImplemented
}

// Abort cancels one pending transition.
func (g *SelinuxTransitionGuard) Abort(transitionID string) error {
	return errNotImplemented
}

// Stats reports domains, booleans, rules and transition states.
func (g *SelinuxTransitionGuard) Stats() SelinuxStats {
	return SelinuxStats{}
}

// Snapshot exports domains, booleans, rules and transitions.
func (g *SelinuxTransitionGuard) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole guard state from a snapshot.
func (g *SelinuxTransitionGuard) Restore(data []byte) error {
	return errNotImplemented
}
