package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

// Errors reported while registering, withdrawing and merging VEX statements.
var (
	ErrInvalidRequest            = errors.New("invalid request")
	ErrInvalidVexStatus          = errors.New("invalid vex status")
	ErrStatementExists           = errors.New("statement already exists")
	ErrStatementNotFound         = errors.New("statement not found")
	ErrStatementAlreadyWithdrawn = errors.New("statement already withdrawn")
	ErrStatementBudget           = errors.New("statement budget exhausted")
	ErrBadSnapshot               = errors.New("malformed vex snapshot")
)

const (
	priorityUnknown     = 1
	priorityAffected    = 2
	priorityNotAffected = 3
	priorityFixed       = 4
)

const (
	snapshotFormat  = "gsb/batch60-go-safety-vuln-02/vex-status-arbiter"
	snapshotVersion = 1
)

// ArbiterConfig carries the bound on active statements.
type ArbiterConfig struct {
	MaxStatements int
}

// VexStatus is one exploitability status carried by a statement.
type VexStatus string

const (
	VexUnknown     VexStatus = "unknown"
	VexAffected    VexStatus = "affected"
	VexNotAffected VexStatus = "not_affected"
	VexFixed       VexStatus = "fixed"
)

// VexStatement is one registered declaration.
type VexStatement struct {
	ID        string
	Component string
	Status    VexStatus
	Sequence  int
	Withdrawn bool
}

// ComponentStatus is the merged conclusion of one component.
type ComponentStatus struct {
	Component   string
	Status      VexStatus
	StatementID string
	Active      int
	Withdrawn   int
}

// ArbiterStats reports the current statement occupancy.
type ArbiterStats struct {
	Components       int
	ActiveStatements int
	Withdrawn        int
	Sequence         int
}

type vexSnapshot struct {
	Format     string         `json:"format"`
	Version    int            `json:"version"`
	Sequence   int            `json:"sequence"`
	Components []string       `json:"components"`
	Statements []VexStatement `json:"statements"`
}

// VexStatusArbiter owns declarations and merges them into one conclusion per
// component.
type VexStatusArbiter struct {
	cfg        ArbiterConfig
	mu         sync.Mutex
	statements map[string]VexStatement
	components map[string]struct{}
	sequence   int
}

// NewVexStatusArbiter builds an empty arbiter with the given bound.
func NewVexStatusArbiter(cfg ArbiterConfig) *VexStatusArbiter {
	return &VexStatusArbiter{
		cfg:        cfg,
		statements: make(map[string]VexStatement),
		components: make(map[string]struct{}),
	}
}

// Config returns the limits the arbiter was built with.
func (a *VexStatusArbiter) Config() ArbiterConfig {
	return a.cfg
}

// AddStatement registers one VEX statement and assigns the next sequence.
func (a *VexStatusArbiter) AddStatement(id, component string, status VexStatus) (VexStatement, error) {
	if strings.TrimSpace(id) == "" || strings.TrimSpace(component) == "" {
		return VexStatement{}, ErrInvalidRequest
	}
	if priorityOf(status) == 0 {
		return VexStatement{}, ErrInvalidVexStatus
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	if a.statements == nil {
		a.statements = make(map[string]VexStatement)
	}
	if a.components == nil {
		a.components = make(map[string]struct{})
	}

	if _, exists := a.statements[id]; exists {
		return VexStatement{}, ErrStatementExists
	}
	if a.activeStatementCountLocked() >= a.cfg.MaxStatements {
		return VexStatement{}, ErrStatementBudget
	}

	a.sequence++
	statement := VexStatement{
		ID:        id,
		Component: component,
		Status:    status,
		Sequence:  a.sequence,
	}
	a.statements[id] = statement
	a.components[component] = struct{}{}

	return statement, nil
}

// Withdraw retires one active statement.
func (a *VexStatusArbiter) Withdraw(statementID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	statement, exists := a.statements[statementID]
	if !exists {
		return ErrStatementNotFound
	}
	if statement.Withdrawn {
		return ErrStatementAlreadyWithdrawn
	}

	statement.Withdrawn = true
	a.statements[statementID] = statement
	return nil
}

// Resolve returns the merged conclusion of one component.
func (a *VexStatusArbiter) Resolve(component string) (ComponentStatus, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	status, active, _ := a.mergeLocked(component)
	return status, active
}

// Recompute merges the active statements of one component again.
func (a *VexStatusArbiter) Recompute(component string) (ComponentStatus, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	status, active, seen := a.mergeLocked(component)
	if !seen {
		return ComponentStatus{}, ErrStatementNotFound
	}
	if !active {
		return ComponentStatus{
			Component: component,
			Active:    0,
			Withdrawn: status.Withdrawn,
		}, nil
	}
	return status, nil
}

// Lookup returns one statement and its withdrawal flag.
func (a *VexStatusArbiter) Lookup(statementID string) (VexStatement, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	statement, exists := a.statements[statementID]
	return statement, exists
}

// Statements returns the active statements of one component ordered by
// sequence.
func (a *VexStatusArbiter) Statements(component string) []VexStatement {
	a.mu.Lock()
	defer a.mu.Unlock()

	statements := make([]VexStatement, 0)
	for _, statement := range a.statements {
		if statement.Component == component && !statement.Withdrawn {
			statements = append(statements, statement)
		}
	}
	sort.Slice(statements, func(i, j int) bool {
		return statements[i].Sequence < statements[j].Sequence
	})
	return statements
}

// Priority returns the merge priority of one status.
func (a *VexStatusArbiter) Priority(status VexStatus) int {
	return priorityOf(status)
}

// Stats reports components, active statements, withdrawals and the highest
// sequence assigned.
func (a *VexStatusArbiter) Stats() ArbiterStats {
	a.mu.Lock()
	defer a.mu.Unlock()

	stats := ArbiterStats{
		Components: len(a.components),
		Sequence:   a.sequence,
	}
	for _, statement := range a.statements {
		if statement.Withdrawn {
			stats.Withdrawn++
		} else {
			stats.ActiveStatements++
		}
	}
	return stats
}

// Snapshot exports statements, withdrawal flags and sequences.
func (a *VexStatusArbiter) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	components := make([]string, 0, len(a.components))
	for component := range a.components {
		components = append(components, component)
	}
	sort.Strings(components)

	statements := make([]VexStatement, 0, len(a.statements))
	for _, statement := range a.statements {
		statements = append(statements, statement)
	}
	sort.Slice(statements, func(i, j int) bool {
		return statements[i].Sequence < statements[j].Sequence
	})

	snapshot := vexSnapshot{
		Format:     snapshotFormat,
		Version:    snapshotVersion,
		Sequence:   a.sequence,
		Components: components,
		Statements: statements,
	}
	return json.Marshal(snapshot)
}

// Restore replaces the whole arbiter state from a snapshot.
func (a *VexStatusArbiter) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snapshot vexSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if err := validateSnapshot(snapshot); err != nil {
		return ErrBadSnapshot
	}

	statements := make(map[string]VexStatement, len(snapshot.Statements))
	components := make(map[string]struct{}, len(snapshot.Components))
	for _, statement := range snapshot.Statements {
		statements[statement.ID] = statement
		components[statement.Component] = struct{}{}
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	a.statements = statements
	a.components = components
	a.sequence = snapshot.Sequence
	return nil
}

func priorityOf(status VexStatus) int {
	switch status {
	case VexUnknown:
		return priorityUnknown
	case VexAffected:
		return priorityAffected
	case VexNotAffected:
		return priorityNotAffected
	case VexFixed:
		return priorityFixed
	default:
		return 0
	}
}

func (a *VexStatusArbiter) activeStatementCountLocked() int {
	count := 0
	for _, statement := range a.statements {
		if !statement.Withdrawn {
			count++
		}
	}
	return count
}

// mergeLocked derives the conclusion solely from the complete statement set.
// The boolean result reports whether at least one active statement exists.
func (a *VexStatusArbiter) mergeLocked(component string) (ComponentStatus, bool, bool) {
	result := ComponentStatus{Component: component}
	seen := false
	var winner VexStatement
	hasWinner := false

	for _, statement := range a.statements {
		if statement.Component != component {
			continue
		}
		seen = true

		if statement.Withdrawn {
			result.Withdrawn++
			continue
		}
		result.Active++

		if !hasWinner || dominates(statement, winner) {
			winner = statement
			hasWinner = true
		}
	}

	if !hasWinner {
		return result, false, seen
	}

	result.Status = winner.Status
	result.StatementID = winner.ID
	return result, true, true
}

func dominates(candidate, current VexStatement) bool {
	candidatePriority := priorityOf(candidate.Status)
	currentPriority := priorityOf(current.Status)
	if candidatePriority != currentPriority {
		return candidatePriority > currentPriority
	}
	return candidate.Sequence > current.Sequence
}

func validateSnapshot(snapshot vexSnapshot) error {
	if snapshot.Format != snapshotFormat || snapshot.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if snapshot.Sequence < 0 {
		return ErrBadSnapshot
	}

	seenIDs := make(map[string]struct{}, len(snapshot.Statements))
	seenSequences := make(map[int]struct{}, len(snapshot.Statements))
	components := make(map[string]struct{}, len(snapshot.Components))
	maxSequence := 0

	for _, statement := range snapshot.Statements {
		if strings.TrimSpace(statement.ID) == "" || strings.TrimSpace(statement.Component) == "" {
			return ErrBadSnapshot
		}
		if priorityOf(statement.Status) == 0 || statement.Sequence <= 0 {
			return ErrBadSnapshot
		}
		if _, exists := seenIDs[statement.ID]; exists {
			return ErrBadSnapshot
		}
		if _, exists := seenSequences[statement.Sequence]; exists {
			return ErrBadSnapshot
		}

		seenIDs[statement.ID] = struct{}{}
		seenSequences[statement.Sequence] = struct{}{}
		components[statement.Component] = struct{}{}
		if statement.Sequence > maxSequence {
			maxSequence = statement.Sequence
		}
	}

	if snapshot.Sequence != maxSequence {
		return ErrBadSnapshot
	}
	if len(snapshot.Components) != len(components) {
		return ErrBadSnapshot
	}

	seenComponents := make(map[string]struct{}, len(snapshot.Components))
	for _, component := range snapshot.Components {
		if strings.TrimSpace(component) == "" {
			return ErrBadSnapshot
		}
		if _, exists := components[component]; !exists {
			return ErrBadSnapshot
		}
		if _, exists := seenComponents[component]; exists {
			return ErrBadSnapshot
		}
		seenComponents[component] = struct{}{}
	}

	return nil
}
