package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering algorithms and while authorizing one
// cryptographic request.
var (
	ErrInvalidSpec         = errors.New("invalid algorithm spec")
	ErrAlgorithmExists     = errors.New("algorithm already registered")
	ErrAliasConflict       = errors.New("algorithm alias conflict")
	ErrAlgorithmBudget     = errors.New("algorithm budget exhausted")
	ErrAlgorithmUnknown    = errors.New("algorithm unknown")
	ErrInvalidTransition   = errors.New("invalid algorithm state transition")
	ErrAlreadyBlocked      = errors.New("algorithm already blocked")
	ErrAlgorithmDeprecated = errors.New("algorithm deprecated")
	ErrAlgorithmBlocked    = errors.New("algorithm blocked")
	ErrInvalidKeyBits      = errors.New("invalid key length")
	ErrKeyTooShort         = errors.New("key length below policy")
	ErrBadSnapshot         = errors.New("malformed algorithm policy snapshot")
)

// Config carries the hard bound on registered algorithms. A non-positive
// value means no bound.
type Config struct {
	MaxAlgorithms int
}

// AlgorithmSpec describes one algorithm and its aliases.
type AlgorithmSpec struct {
	Name       string
	Aliases    []string
	MinKeyBits int
}

// AlgorithmState is the lifecycle of one algorithm policy.
type AlgorithmState int

// Algorithm states.
const (
	StateAllowed AlgorithmState = iota
	StateDeprecated
	StateBlocked
)

// AlgorithmPolicy is a read-only view of one registered algorithm.
type AlgorithmPolicy struct {
	Name       string
	MinKeyBits int
	State      AlgorithmState
	Aliases    []string
}

// Decision is the outcome of one authorization request.
type Decision struct {
	Algorithm string
	Requested string
	KeyBits   int
	State     AlgorithmState
	Allowed   bool
}

// GuardStats reports registration and authorization counters.
type GuardStats struct {
	Algorithms int
	Aliases    int
	Deprecated int
	Blocked    int
	Authorized int
	Refused    int
	Rejected   int
}

// AlgorithmDeprecationGuard owns algorithms, aliases and their policy states.
type AlgorithmDeprecationGuard struct {
	cfg Config
	mu  sync.Mutex
}

// NewAlgorithmDeprecationGuard builds an empty guard with the given algorithm
// bound.
func NewAlgorithmDeprecationGuard(cfg Config) *AlgorithmDeprecationGuard {
	return &AlgorithmDeprecationGuard{cfg: cfg}
}

// Config returns the limits the guard was built with.
func (g *AlgorithmDeprecationGuard) Config() Config {
	return g.cfg
}

// Register adds one algorithm with its aliases and minimum key length.
func (g *AlgorithmDeprecationGuard) Register(spec AlgorithmSpec) error {
	return errNotImplemented
}

// Canonical resolves a canonical name or alias to the canonical name.
func (g *AlgorithmDeprecationGuard) Canonical(name string) (string, bool) {
	return "", false
}

// Deprecate moves one allowed algorithm to the deprecated state. Deprecating
// an already deprecated algorithm is accepted.
func (g *AlgorithmDeprecationGuard) Deprecate(name string) error {
	return errNotImplemented
}

// Block moves one deprecated algorithm to the blocked state.
func (g *AlgorithmDeprecationGuard) Block(name string) error {
	return errNotImplemented
}

// Authorize decides whether a request with the given key length may proceed.
func (g *AlgorithmDeprecationGuard) Authorize(algorithm string, keyBits int) (Decision, error) {
	return Decision{}, errNotImplemented
}

// Status returns the state of one algorithm.
func (g *AlgorithmDeprecationGuard) Status(name string) (AlgorithmState, bool) {
	return StateAllowed, false
}

// Policy returns a full read-only policy view of one algorithm.
func (g *AlgorithmDeprecationGuard) Policy(name string) (AlgorithmPolicy, bool) {
	return AlgorithmPolicy{}, false
}

// Aliases returns the aliases of one algorithm in ascending order.
func (g *AlgorithmDeprecationGuard) Aliases(name string) []string {
	return nil
}

// Stats reports registration and authorization counters.
func (g *AlgorithmDeprecationGuard) Stats() GuardStats {
	return GuardStats{}
}

// Snapshot exports algorithms, aliases, states and counters.
func (g *AlgorithmDeprecationGuard) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole guard state from a snapshot.
func (g *AlgorithmDeprecationGuard) Restore(data []byte) error {
	return errNotImplemented
}
