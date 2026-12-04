package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while building the call graph and computing reachability.
var (
	ErrInvalidRequest   = errors.New("invalid request")
	ErrSymbolExists     = errors.New("symbol already exists")
	ErrSymbolNotFound   = errors.New("symbol not found")
	ErrSymbolBudget     = errors.New("symbol budget exhausted")
	ErrEdgeBudget       = errors.New("edge budget exhausted")
	ErrEdgeNotFound     = errors.New("edge not found")
	ErrNoEntry          = errors.New("no entry symbol")
	ErrSymbolNotReached = errors.New("symbol not reached")
	ErrBadSnapshot      = errors.New("malformed reachability snapshot")
)

// LedgerConfig carries the bounds on symbols and edges.
type LedgerConfig struct {
	MaxSymbols int
	MaxEdges   int
}

// SymbolState is the reachability state of one symbol.
type SymbolState string

const (
	SymbolUnreached SymbolState = "unreached"
	SymbolReached   SymbolState = "reached"
	SymbolConfirmed SymbolState = "confirmed"
)

// SymbolInfo reports one symbol with its current state and edge counts.
type SymbolInfo struct {
	Name     string
	State    SymbolState
	Inbound  int
	Outbound int
}

// ReachabilityStats reports the graph occupancy and the last recompute.
type ReachabilityStats struct {
	Symbols    int
	Edges      int
	Reached    int
	Confirmed  int
	Unreached  int
	Generation int
}

// ReachabilityLedger owns symbols, call edges, the entry point and the
// reachability states computed from them.
type ReachabilityLedger struct {
	cfg LedgerConfig
	mu  sync.Mutex
}

// NewReachabilityLedger builds an empty ledger with the given bounds.
func NewReachabilityLedger(cfg LedgerConfig) *ReachabilityLedger {
	return &ReachabilityLedger{cfg: cfg}
}

// Config returns the limits the ledger was built with.
func (l *ReachabilityLedger) Config() LedgerConfig {
	return l.cfg
}

// AddSymbol registers one symbol.
func (l *ReachabilityLedger) AddSymbol(name string) error {
	return errNotImplemented
}

// AddEdge registers one call edge.
func (l *ReachabilityLedger) AddEdge(from, to string) error {
	return errNotImplemented
}

// RemoveEdge removes one call edge.
func (l *ReachabilityLedger) RemoveEdge(from, to string) error {
	return errNotImplemented
}

// SetEntry marks one registered symbol as the entry point.
func (l *ReachabilityLedger) SetEntry(name string) error {
	return errNotImplemented
}

// Entry returns the current entry symbol and whether one is set.
func (l *ReachabilityLedger) Entry() (string, bool) {
	return "", false
}

// Recompute walks the graph from the entry point and returns the number of
// reachable symbols.
func (l *ReachabilityLedger) Recompute() (int, error) {
	return 0, errNotImplemented
}

// Reachable reports whether one symbol is reachable in the last recompute.
func (l *ReachabilityLedger) Reachable(name string) (bool, error) {
	return false, errNotImplemented
}

// State returns the current state of one symbol.
func (l *ReachabilityLedger) State(name string) (SymbolState, bool) {
	return "", false
}

// Confirm promotes one reached symbol to confirmed.
func (l *ReachabilityLedger) Confirm(name string) error {
	return errNotImplemented
}

// Symbols returns every symbol ordered by name.
func (l *ReachabilityLedger) Symbols() []SymbolInfo {
	return nil
}

// Stats reports the current totals.
func (l *ReachabilityLedger) Stats() ReachabilityStats {
	return ReachabilityStats{}
}

// Snapshot exports symbols, edges, entry and states.
func (l *ReachabilityLedger) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole ledger state from a snapshot.
func (l *ReachabilityLedger) Restore(data []byte) error {
	return errNotImplemented
}
