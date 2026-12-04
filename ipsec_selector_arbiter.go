package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while proposing, installing and narrowing traffic
// selectors.
var (
	ErrInvalidSelector  = errors.New("invalid selector")
	ErrInvalidTuple     = errors.New("invalid five tuple")
	ErrSelectorExists   = errors.New("selector already exists")
	ErrSelectorNotFound = errors.New("selector not found")
	ErrAlreadyInstalled = errors.New("selector already installed")
	ErrNotInstalled     = errors.New("selector not installed")
	ErrWidenedSelector  = errors.New("selector would be widened")
	ErrNoSelector       = errors.New("no selector matches the tuple")
	ErrSelectorBudget   = errors.New("selector budget exhausted")
	ErrBadSnapshot      = errors.New("malformed selector snapshot")
)

// ArbiterConfig carries the upper bound on the number of selectors the
// arbiter keeps in proposed and installed states. A non-positive value means
// no bound.
type ArbiterConfig struct {
	MaxSelectors int
}

// PortRange is an inclusive port interval. From and To both zero means any
// port. Otherwise From must be at least one and To must not be smaller than
// From.
type PortRange struct {
	From int
	To   int
}

// SelectorSpec describes one traffic selector.
type SelectorSpec struct {
	Name     string
	SrcCIDR  string
	DstCIDR  string
	Protocol int
	SrcPorts PortRange
	DstPorts PortRange
}

// FiveTuple is one packet classification input.
type FiveTuple struct {
	SrcAddr  string
	DstAddr  string
	Protocol int
	SrcPort  int
	DstPort  int
}

// SelectorInfo is the effective view of one selector name.
type SelectorInfo struct {
	Name      string
	Spec      SelectorSpec
	Installed bool
}

// Selection reports which installed selector matched a tuple.
type Selection struct {
	Name        string
	Installed   bool
	Specificity int
}

// ArbiterStats reports how many selectors are proposed, installed and
// withdrawn.
type ArbiterStats struct {
	Proposed  int
	Installed int
	Withdrawn int
}

type selectorEntry struct {
	spec      SelectorSpec
	installed bool
	order     int
}

// IpsecSelectorArbiter holds proposed traffic selectors, installs them and
// resolves a five tuple to the most specific installed selector.
type IpsecSelectorArbiter struct {
	cfg       ArbiterConfig
	entries   map[string]*selectorEntry
	order     int
	withdrawn int
	mu        sync.Mutex
}

// NewIpsecSelectorArbiter builds an empty arbiter with the given selector
// bound.
func NewIpsecSelectorArbiter(cfg ArbiterConfig) *IpsecSelectorArbiter {
	return &IpsecSelectorArbiter{cfg: cfg, entries: make(map[string]*selectorEntry)}
}

// Config returns the selector bound the arbiter was built with.
func (a *IpsecSelectorArbiter) Config() ArbiterConfig {
	return a.cfg
}

// Propose validates a selector and keeps it in the proposed state.
func (a *IpsecSelectorArbiter) Propose(spec SelectorSpec) error {
	return errNotImplemented
}

// Install moves a proposed selector into the installed state.
func (a *IpsecSelectorArbiter) Install(name string) error {
	return errNotImplemented
}

// Narrow replaces an installed selector with a more specific version. Every
// field of the new selector must stay inside the installed one.
func (a *IpsecSelectorArbiter) Narrow(name string, spec SelectorSpec) error {
	return errNotImplemented
}

// Withdraw removes a proposed or installed selector and frees its name.
func (a *IpsecSelectorArbiter) Withdraw(name string) error {
	return errNotImplemented
}

// Select resolves a five tuple to the most specific installed selector.
func (a *IpsecSelectorArbiter) Select(tuple FiveTuple) (Selection, error) {
	return Selection{}, errNotImplemented
}

// Lookup returns the effective selector stored under one name.
func (a *IpsecSelectorArbiter) Lookup(name string) (SelectorInfo, bool) {
	return SelectorInfo{}, false
}

// Stats reports proposed, installed and withdrawn selector counts.
func (a *IpsecSelectorArbiter) Stats() ArbiterStats {
	return ArbiterStats{}
}

// Snapshot exports proposed and installed selectors in insertion order.
func (a *IpsecSelectorArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole arbiter state from a snapshot.
func (a *IpsecSelectorArbiter) Restore(data []byte) error {
	return errNotImplemented
}
