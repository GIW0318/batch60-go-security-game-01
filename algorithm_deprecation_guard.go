package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"sort"
	"strings"
	"sync"
)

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

	algorithms map[string]*algorithmRecord
	aliases    map[string]string
	authorized int
	refused    int
	rejected   int
}

type algorithmRecord struct {
	name       string
	minKeyBits int
	state      AlgorithmState
	aliases    []string
}

// NewAlgorithmDeprecationGuard builds an empty guard with the given algorithm
// bound.
func NewAlgorithmDeprecationGuard(cfg Config) *AlgorithmDeprecationGuard {
	return &AlgorithmDeprecationGuard{
		cfg:        cfg,
		algorithms: make(map[string]*algorithmRecord),
		aliases:    make(map[string]string),
	}
}

// Config returns the limits the guard was built with.
func (g *AlgorithmDeprecationGuard) Config() Config {
	return g.cfg
}

// Register adds one algorithm with its aliases and minimum key length.
func (g *AlgorithmDeprecationGuard) Register(spec AlgorithmSpec) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if !validSpec(spec) {
		g.rejected++
		return ErrInvalidSpec
	}
	if g.algorithms == nil {
		g.algorithms = make(map[string]*algorithmRecord)
	}
	if g.aliases == nil {
		g.aliases = make(map[string]string)
	}
	if _, exists := g.algorithms[spec.Name]; exists {
		g.rejected++
		return ErrAlgorithmExists
	}
	if _, exists := g.aliases[spec.Name]; exists {
		g.rejected++
		return ErrAliasConflict
	}
	if g.cfg.MaxAlgorithms > 0 && len(g.algorithms) >= g.cfg.MaxAlgorithms {
		g.rejected++
		return ErrAlgorithmBudget
	}

	seenAliases := make(map[string]struct{}, len(spec.Aliases))
	for _, alias := range spec.Aliases {
		if alias == spec.Name {
			g.rejected++
			return ErrAliasConflict
		}
		if _, exists := g.algorithms[alias]; exists {
			g.rejected++
			return ErrAliasConflict
		}
		if _, exists := g.aliases[alias]; exists {
			g.rejected++
			return ErrAliasConflict
		}
		if _, exists := seenAliases[alias]; exists {
			g.rejected++
			return ErrAliasConflict
		}
		seenAliases[alias] = struct{}{}
	}

	aliases := cloneStrings(spec.Aliases)
	sort.Strings(aliases)
	g.algorithms[spec.Name] = &algorithmRecord{
		name:       spec.Name,
		minKeyBits: spec.MinKeyBits,
		state:      StateAllowed,
		aliases:    aliases,
	}
	for _, alias := range aliases {
		g.aliases[alias] = spec.Name
	}
	return nil
}

// Canonical resolves a canonical name or alias to the canonical name.
func (g *AlgorithmDeprecationGuard) Canonical(name string) (string, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if canonical, ok := g.aliases[name]; ok {
		return canonical, true
	}
	if _, ok := g.algorithms[name]; ok {
		return name, true
	}
	return "", false
}

// Deprecate moves one allowed algorithm to the deprecated state. Deprecating
// an already deprecated algorithm is accepted.
func (g *AlgorithmDeprecationGuard) Deprecate(name string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	record, ok := g.resolveLocked(name)
	if !ok {
		g.rejected++
		return ErrAlgorithmUnknown
	}
	switch record.state {
	case StateAllowed:
		record.state = StateDeprecated
	case StateDeprecated:
		// Deprecation is idempotent.
	default:
		g.rejected++
		return ErrInvalidTransition
	}
	return nil
}

// Block moves one deprecated algorithm to the blocked state.
func (g *AlgorithmDeprecationGuard) Block(name string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	record, ok := g.resolveLocked(name)
	if !ok {
		g.rejected++
		return ErrAlgorithmUnknown
	}
	switch record.state {
	case StateAllowed:
		g.rejected++
		return ErrInvalidTransition
	case StateDeprecated:
		record.state = StateBlocked
		return nil
	case StateBlocked:
		g.rejected++
		return ErrAlreadyBlocked
	default:
		g.rejected++
		return ErrInvalidTransition
	}
}

// Authorize decides whether a request with the given key length may proceed.
func (g *AlgorithmDeprecationGuard) Authorize(algorithm string, keyBits int) (Decision, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	record, ok := g.resolveLocked(algorithm)
	if !ok {
		g.refused++
		return Decision{}, ErrAlgorithmUnknown
	}
	switch record.state {
	case StateDeprecated:
		g.refused++
		return Decision{}, ErrAlgorithmDeprecated
	case StateBlocked:
		g.refused++
		return Decision{}, ErrAlgorithmBlocked
	case StateAllowed:
		// Continue to the key-length check below.
	default:
		g.refused++
		return Decision{}, ErrAlgorithmUnknown
	}
	if keyBits <= 0 {
		g.refused++
		return Decision{}, ErrInvalidKeyBits
	}
	if keyBits < record.minKeyBits {
		g.refused++
		return Decision{}, ErrKeyTooShort
	}

	g.authorized++
	return Decision{
		Algorithm: record.name,
		Requested: algorithm,
		KeyBits:   keyBits,
		State:     record.state,
		Allowed:   true,
	}, nil
}

// Status returns the state of one algorithm.
func (g *AlgorithmDeprecationGuard) Status(name string) (AlgorithmState, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	record, ok := g.resolveLocked(name)
	if !ok {
		return StateAllowed, false
	}
	return record.state, true
}

// Policy returns a full read-only policy view of one algorithm.
func (g *AlgorithmDeprecationGuard) Policy(name string) (AlgorithmPolicy, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	record, ok := g.resolveLocked(name)
	if !ok {
		return AlgorithmPolicy{}, false
	}
	return AlgorithmPolicy{
		Name:       record.name,
		MinKeyBits: record.minKeyBits,
		State:      record.state,
		Aliases:    cloneStrings(record.aliases),
	}, true
}

// Aliases returns the aliases of one algorithm in ascending order.
func (g *AlgorithmDeprecationGuard) Aliases(name string) []string {
	g.mu.Lock()
	defer g.mu.Unlock()

	record, ok := g.resolveLocked(name)
	if !ok {
		return nil
	}
	return cloneStrings(record.aliases)
}

// Stats reports registration and authorization counters.
func (g *AlgorithmDeprecationGuard) Stats() GuardStats {
	g.mu.Lock()
	defer g.mu.Unlock()

	stats := GuardStats{
		Algorithms: len(g.algorithms),
		Aliases:    len(g.aliases),
		Authorized: g.authorized,
		Refused:    g.refused,
		Rejected:   g.rejected,
	}
	for _, record := range g.algorithms {
		switch record.state {
		case StateDeprecated:
			stats.Deprecated++
		case StateBlocked:
			stats.Blocked++
		}
	}
	return stats
}

// Snapshot exports algorithms, aliases, states and counters.
func (g *AlgorithmDeprecationGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	document := guardSnapshot{
		Format:     snapshotFormat,
		Version:    snapshotVersion,
		Algorithms: make([]algorithmSnapshot, 0, len(g.algorithms)),
		Authorized: g.authorized,
		Refused:    g.refused,
		Rejected:   g.rejected,
	}
	for _, record := range g.algorithms {
		document.Algorithms = append(document.Algorithms, algorithmSnapshot{
			Name:       record.name,
			Aliases:    cloneStrings(record.aliases),
			MinKeyBits: record.minKeyBits,
			State:      record.state,
		})
	}
	sort.Slice(document.Algorithms, func(i, j int) bool {
		return document.Algorithms[i].Name < document.Algorithms[j].Name
	})
	return json.Marshal(document)
}

// Restore replaces the whole guard state from a snapshot.
func (g *AlgorithmDeprecationGuard) Restore(data []byte) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	document, ok := decodeSnapshot(data)
	if !ok {
		return ErrBadSnapshot
	}
	if document.Authorized < 0 || document.Refused < 0 || document.Rejected < 0 {
		return ErrBadSnapshot
	}
	if g.cfg.MaxAlgorithms > 0 && len(document.Algorithms) > g.cfg.MaxAlgorithms {
		return ErrBadSnapshot
	}

	algorithms := make(map[string]*algorithmRecord, len(document.Algorithms))
	aliases := make(map[string]string)
	for _, entry := range document.Algorithms {
		if !validName(entry.Name) || entry.MinKeyBits <= 0 || !validState(entry.State) {
			return ErrBadSnapshot
		}
		if _, exists := algorithms[entry.Name]; exists {
			return ErrBadSnapshot
		}
		if _, exists := aliases[entry.Name]; exists {
			return ErrBadSnapshot
		}

		recordAliases := make([]string, 0, len(entry.Aliases))
		seenAliases := make(map[string]struct{}, len(entry.Aliases))
		for _, alias := range entry.Aliases {
			if !validName(alias) || alias == entry.Name {
				return ErrBadSnapshot
			}
			if _, exists := algorithms[alias]; exists {
				return ErrBadSnapshot
			}
			if _, exists := aliases[alias]; exists {
				return ErrBadSnapshot
			}
			if _, exists := seenAliases[alias]; exists {
				return ErrBadSnapshot
			}
			seenAliases[alias] = struct{}{}
			recordAliases = append(recordAliases, alias)
		}

		sort.Strings(recordAliases)
		algorithms[entry.Name] = &algorithmRecord{
			name:       entry.Name,
			minKeyBits: entry.MinKeyBits,
			state:      entry.State,
			aliases:    recordAliases,
		}
		for _, alias := range recordAliases {
			aliases[alias] = entry.Name
		}
	}

	g.algorithms = algorithms
	g.aliases = aliases
	g.authorized = document.Authorized
	g.refused = document.Refused
	g.rejected = document.Rejected
	return nil
}

const (
	snapshotFormat  = "algorithm-deprecation-guard"
	snapshotVersion = 1
)

type guardSnapshot struct {
	Format     string              `json:"format"`
	Version    int                 `json:"version"`
	Algorithms []algorithmSnapshot `json:"algorithms"`
	Authorized int                 `json:"authorized"`
	Refused    int                 `json:"refused"`
	Rejected   int                 `json:"rejected"`
}

type algorithmSnapshot struct {
	Name       string         `json:"name"`
	Aliases    []string       `json:"aliases"`
	MinKeyBits int            `json:"minKeyBits"`
	State      AlgorithmState `json:"state"`
}

func decodeSnapshot(data []byte) (guardSnapshot, bool) {
	if len(data) == 0 {
		return guardSnapshot{}, false
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var document guardSnapshot
	if err := decoder.Decode(&document); err != nil {
		return guardSnapshot{}, false
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return guardSnapshot{}, false
	}
	if document.Format != snapshotFormat || document.Version != snapshotVersion {
		return guardSnapshot{}, false
	}
	return document, true
}

func validSpec(spec AlgorithmSpec) bool {
	if !validName(spec.Name) || spec.MinKeyBits <= 0 {
		return false
	}
	for _, alias := range spec.Aliases {
		if !validName(alias) {
			return false
		}
	}
	return true
}

func validName(name string) bool {
	return strings.TrimSpace(name) != ""
}

func validState(state AlgorithmState) bool {
	return state == StateAllowed || state == StateDeprecated || state == StateBlocked
}

func (g *AlgorithmDeprecationGuard) resolveLocked(name string) (*algorithmRecord, bool) {
	if canonical, ok := g.aliases[name]; ok {
		record, ok := g.algorithms[canonical]
		return record, ok
	}
	record, ok := g.algorithms[name]
	return record, ok
}

func cloneStrings(values []string) []string {
	if len(values) == 0 {
		return []string{}
	}
	result := make([]string, len(values))
	copy(result, values)
	return result
}
