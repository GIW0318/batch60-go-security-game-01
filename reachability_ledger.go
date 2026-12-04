package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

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

type edgeKey struct {
	from string
	to   string
}

// ReachabilityLedger owns symbols, call edges, the entry point and the
// reachability states computed from them.
type ReachabilityLedger struct {
	cfg        LedgerConfig
	mu         sync.Mutex
	symbols    map[string]SymbolState
	edges      map[edgeKey]struct{}
	out        map[string]map[string]struct{}
	in         map[string]map[string]struct{}
	entry      string
	hasEntry   bool
	generation int
}

// NewReachabilityLedger builds an empty ledger with the given bounds.
func NewReachabilityLedger(cfg LedgerConfig) *ReachabilityLedger {
	return &ReachabilityLedger{
		cfg:     cfg,
		symbols: make(map[string]SymbolState),
		edges:   make(map[edgeKey]struct{}),
		out:     make(map[string]map[string]struct{}),
		in:      make(map[string]map[string]struct{}),
	}
}

// Config returns the limits the ledger was built with.
func (l *ReachabilityLedger) Config() LedgerConfig {
	return l.cfg
}

// AddSymbol registers one symbol.
func (l *ReachabilityLedger) AddSymbol(name string) error {
	if strings.TrimSpace(name) == "" {
		return ErrInvalidRequest
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.symbols[name]; ok {
		return ErrSymbolExists
	}
	if l.cfg.MaxSymbols > 0 && len(l.symbols) >= l.cfg.MaxSymbols {
		return ErrSymbolBudget
	}
	l.symbols[name] = SymbolUnreached
	return nil
}

// AddEdge registers one call edge.
func (l *ReachabilityLedger) AddEdge(from, to string) error {
	if strings.TrimSpace(from) == "" || strings.TrimSpace(to) == "" {
		return ErrInvalidRequest
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.symbols[from]; !ok {
		return ErrSymbolNotFound
	}
	if _, ok := l.symbols[to]; !ok {
		return ErrSymbolNotFound
	}
	key := edgeKey{from: from, to: to}
	if _, ok := l.edges[key]; ok {
		return nil
	}
	if l.cfg.MaxEdges > 0 && len(l.edges) >= l.cfg.MaxEdges {
		return ErrEdgeBudget
	}
	l.edges[key] = struct{}{}
	if l.out[from] == nil {
		l.out[from] = make(map[string]struct{})
	}
	l.out[from][to] = struct{}{}
	if l.in[to] == nil {
		l.in[to] = make(map[string]struct{})
	}
	l.in[to][from] = struct{}{}
	return nil
}

// RemoveEdge removes one call edge.
func (l *ReachabilityLedger) RemoveEdge(from, to string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	key := edgeKey{from: from, to: to}
	if _, ok := l.edges[key]; !ok {
		return ErrEdgeNotFound
	}
	delete(l.edges, key)
	delete(l.out[from], to)
	if len(l.out[from]) == 0 {
		delete(l.out, from)
	}
	delete(l.in[to], from)
	if len(l.in[to]) == 0 {
		delete(l.in, to)
	}
	return nil
}

// SetEntry marks one registered symbol as the entry point.
func (l *ReachabilityLedger) SetEntry(name string) error {
	if strings.TrimSpace(name) == "" {
		return ErrInvalidRequest
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.symbols[name]; !ok {
		return ErrSymbolNotFound
	}
	l.entry = name
	l.hasEntry = true
	return nil
}

// Entry returns the current entry symbol and whether one is set.
func (l *ReachabilityLedger) Entry() (string, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.entry, l.hasEntry
}

// Recompute walks the graph from the entry point and returns the number of
// reachable symbols.
func (l *ReachabilityLedger) Recompute() (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.hasEntry {
		return 0, ErrNoEntry
	}
	visited := map[string]bool{l.entry: true}
	queue := []string{l.entry}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		neighbors := make([]string, 0, len(l.out[cur]))
		for next := range l.out[cur] {
			neighbors = append(neighbors, next)
		}
		sort.Strings(neighbors)
		for _, next := range neighbors {
			if !visited[next] {
				visited[next] = true
				queue = append(queue, next)
			}
		}
	}
	for name, state := range l.symbols {
		switch {
		case !visited[name]:
			l.symbols[name] = SymbolUnreached
		case state != SymbolConfirmed:
			l.symbols[name] = SymbolReached
		}
	}
	l.generation++
	return len(visited), nil
}

// Reachable reports whether one symbol is reachable in the last recompute.
func (l *ReachabilityLedger) Reachable(name string) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	state, ok := l.symbols[name]
	if !ok {
		return false, ErrSymbolNotFound
	}
	return state == SymbolReached || state == SymbolConfirmed, nil
}

// State returns the current state of one symbol.
func (l *ReachabilityLedger) State(name string) (SymbolState, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	state, ok := l.symbols[name]
	if !ok {
		return "", false
	}
	return state, true
}

// Confirm promotes one reached symbol to confirmed.
func (l *ReachabilityLedger) Confirm(name string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	state, ok := l.symbols[name]
	if !ok {
		return ErrSymbolNotFound
	}
	switch state {
	case SymbolConfirmed:
		return nil
	case SymbolReached:
		l.symbols[name] = SymbolConfirmed
		return nil
	default:
		return ErrSymbolNotReached
	}
}

// Symbols returns every symbol ordered by name.
func (l *ReachabilityLedger) Symbols() []SymbolInfo {
	l.mu.Lock()
	defer l.mu.Unlock()
	names := make([]string, 0, len(l.symbols))
	for name := range l.symbols {
		names = append(names, name)
	}
	sort.Strings(names)
	infos := make([]SymbolInfo, 0, len(names))
	for _, name := range names {
		infos = append(infos, SymbolInfo{
			Name:     name,
			State:    l.symbols[name],
			Inbound:  len(l.in[name]),
			Outbound: len(l.out[name]),
		})
	}
	return infos
}

// Stats reports the current totals.
func (l *ReachabilityLedger) Stats() ReachabilityStats {
	l.mu.Lock()
	defer l.mu.Unlock()
	stats := ReachabilityStats{
		Symbols:    len(l.symbols),
		Edges:      len(l.edges),
		Generation: l.generation,
	}
	for _, state := range l.symbols {
		switch state {
		case SymbolReached:
			stats.Reached++
		case SymbolConfirmed:
			stats.Confirmed++
		default:
			stats.Unreached++
		}
	}
	return stats
}

const snapshotVersion = 1

type snapshotSymbol struct {
	Name  string      `json:"name"`
	State SymbolState `json:"state"`
}

type snapshotEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type snapshotData struct {
	Version    int              `json:"version"`
	Symbols    []snapshotSymbol `json:"symbols"`
	Edges      []snapshotEdge   `json:"edges"`
	Entry      string           `json:"entry"`
	HasEntry   bool             `json:"hasEntry"`
	Generation int              `json:"generation"`
}

// Snapshot exports symbols, edges, entry and states.
func (l *ReachabilityLedger) Snapshot() ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	names := make([]string, 0, len(l.symbols))
	for name := range l.symbols {
		names = append(names, name)
	}
	sort.Strings(names)
	data := snapshotData{
		Version:    snapshotVersion,
		Symbols:    make([]snapshotSymbol, 0, len(names)),
		Edges:      make([]snapshotEdge, 0, len(l.edges)),
		Entry:      l.entry,
		HasEntry:   l.hasEntry,
		Generation: l.generation,
	}
	for _, name := range names {
		data.Symbols = append(data.Symbols, snapshotSymbol{Name: name, State: l.symbols[name]})
	}
	keys := make([]edgeKey, 0, len(l.edges))
	for key := range l.edges {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].from != keys[j].from {
			return keys[i].from < keys[j].from
		}
		return keys[i].to < keys[j].to
	})
	for _, key := range keys {
		data.Edges = append(data.Edges, snapshotEdge{From: key.from, To: key.to})
	}
	return json.Marshal(data)
}

// Restore replaces the whole ledger state from a snapshot.
func (l *ReachabilityLedger) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var snap snapshotData
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	symbols := make(map[string]SymbolState, len(snap.Symbols))
	for _, sym := range snap.Symbols {
		if strings.TrimSpace(sym.Name) == "" {
			return ErrBadSnapshot
		}
		switch sym.State {
		case SymbolUnreached, SymbolReached, SymbolConfirmed:
		default:
			return ErrBadSnapshot
		}
		if _, ok := symbols[sym.Name]; ok {
			return ErrBadSnapshot
		}
		symbols[sym.Name] = sym.State
	}
	if l.cfg.MaxSymbols > 0 && len(symbols) > l.cfg.MaxSymbols {
		return ErrBadSnapshot
	}
	edges := make(map[edgeKey]struct{}, len(snap.Edges))
	out := make(map[string]map[string]struct{})
	in := make(map[string]map[string]struct{})
	for _, edge := range snap.Edges {
		if _, ok := symbols[edge.From]; !ok {
			return ErrBadSnapshot
		}
		if _, ok := symbols[edge.To]; !ok {
			return ErrBadSnapshot
		}
		key := edgeKey{from: edge.From, to: edge.To}
		if _, ok := edges[key]; ok {
			return ErrBadSnapshot
		}
		edges[key] = struct{}{}
		if out[edge.From] == nil {
			out[edge.From] = make(map[string]struct{})
		}
		out[edge.From][edge.To] = struct{}{}
		if in[edge.To] == nil {
			in[edge.To] = make(map[string]struct{})
		}
		in[edge.To][edge.From] = struct{}{}
	}
	if l.cfg.MaxEdges > 0 && len(edges) > l.cfg.MaxEdges {
		return ErrBadSnapshot
	}
	if snap.HasEntry {
		if _, ok := symbols[snap.Entry]; !ok {
			return ErrBadSnapshot
		}
	}
	if snap.Generation < 0 {
		return ErrBadSnapshot
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.symbols = symbols
	l.edges = edges
	l.out = out
	l.in = in
	l.entry = snap.Entry
	l.hasEntry = snap.HasEntry
	l.generation = snap.Generation
	return nil
}
