package task

import (
	"encoding/json"
	"errors"
	"net"
	"sort"
	"strings"
	"sync"
)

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
	srcNet    *net.IPNet
	dstNet    *net.IPNet
}

const snapshotMagic = "ipsec-selector-arbiter/v1"

type snapshotSelector struct {
	Spec      SelectorSpec `json:"spec"`
	Installed bool         `json:"installed"`
	Order     int          `json:"order"`
}

type arbiterSnapshot struct {
	Magic     string             `json:"magic"`
	Config    ArbiterConfig      `json:"config"`
	Withdrawn int                `json:"withdrawn"`
	Selectors []snapshotSelector `json:"selectors"`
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
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg
}

// Propose validates a selector and keeps it in the proposed state.
func (a *IpsecSelectorArbiter) Propose(spec SelectorSpec) error {
	if err := validateSpec(spec); err != nil {
		return err
	}
	srcNet, dstNet, err := parseNetworks(spec)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, exists := a.entries[spec.Name]; exists {
		return ErrSelectorExists
	}
	if a.cfg.MaxSelectors > 0 && len(a.entries) >= a.cfg.MaxSelectors {
		return ErrSelectorBudget
	}
	a.entries[spec.Name] = &selectorEntry{
		spec:   spec,
		order:  a.order,
		srcNet: srcNet,
		dstNet: dstNet,
	}
	a.order++
	return nil
}

// Install moves a proposed selector into the installed state.
func (a *IpsecSelectorArbiter) Install(name string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	entry, ok := a.entries[name]
	if !ok {
		return ErrSelectorNotFound
	}
	if entry.installed {
		return ErrAlreadyInstalled
	}
	entry.installed = true
	return nil
}

// Narrow replaces an installed selector with a more specific version. Every
// field of the new selector must stay inside the installed one.
func (a *IpsecSelectorArbiter) Narrow(name string, spec SelectorSpec) error {
	if err := validateSpec(spec); err != nil {
		return err
	}
	srcNet, dstNet, err := parseNetworks(spec)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	entry, ok := a.entries[name]
	if !ok {
		return ErrSelectorNotFound
	}
	if !entry.installed {
		return ErrNotInstalled
	}
	if !prefixWithin(entry.srcNet, srcNet) || !prefixWithin(entry.dstNet, dstNet) {
		return ErrWidenedSelector
	}
	if !protocolWithin(entry.spec.Protocol, spec.Protocol) {
		return ErrWidenedSelector
	}
	if !portsWithin(entry.spec.SrcPorts, spec.SrcPorts) ||
		!portsWithin(entry.spec.DstPorts, spec.DstPorts) {
		return ErrWidenedSelector
	}
	entry.spec = spec
	entry.srcNet = srcNet
	entry.dstNet = dstNet
	return nil
}

// Withdraw removes a proposed or installed selector and frees its name.
func (a *IpsecSelectorArbiter) Withdraw(name string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.entries[name]; !ok {
		return ErrSelectorNotFound
	}
	delete(a.entries, name)
	a.withdrawn++
	return nil
}

// Select resolves a five tuple to the most specific installed selector.
func (a *IpsecSelectorArbiter) Select(tuple FiveTuple) (Selection, error) {
	if err := validateTuple(tuple); err != nil {
		return Selection{}, err
	}
	srcIP := net.ParseIP(tuple.SrcAddr)
	dstIP := net.ParseIP(tuple.DstAddr)
	a.mu.Lock()
	defer a.mu.Unlock()
	var best *selectorEntry
	for _, entry := range a.entries {
		if !entry.installed || !entry.matches(tuple, srcIP, dstIP) {
			continue
		}
		if best == nil || moreSpecific(entry, best) {
			best = entry
		}
	}
	if best == nil {
		return Selection{}, ErrNoSelector
	}
	return Selection{
		Name:        best.spec.Name,
		Installed:   true,
		Specificity: prefixOnes(best.srcNet) + prefixOnes(best.dstNet),
	}, nil
}

// Lookup returns the effective selector stored under one name.
func (a *IpsecSelectorArbiter) Lookup(name string) (SelectorInfo, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	entry, ok := a.entries[name]
	if !ok {
		return SelectorInfo{}, false
	}
	return SelectorInfo{Name: entry.spec.Name, Spec: entry.spec, Installed: entry.installed}, true
}

// Stats reports proposed, installed and withdrawn selector counts.
func (a *IpsecSelectorArbiter) Stats() ArbiterStats {
	a.mu.Lock()
	defer a.mu.Unlock()
	stats := ArbiterStats{Withdrawn: a.withdrawn}
	for _, entry := range a.entries {
		if entry.installed {
			stats.Installed++
		} else {
			stats.Proposed++
		}
	}
	return stats
}

// Snapshot exports proposed and installed selectors in insertion order.
func (a *IpsecSelectorArbiter) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	selectors := make([]snapshotSelector, 0, len(a.entries))
	for _, entry := range a.entries {
		selectors = append(selectors, snapshotSelector{
			Spec:      entry.spec,
			Installed: entry.installed,
			Order:     entry.order,
		})
	}
	sort.Slice(selectors, func(i, j int) bool {
		return selectors[i].Order < selectors[j].Order
	})
	return json.Marshal(arbiterSnapshot{
		Magic:     snapshotMagic,
		Config:    a.cfg,
		Withdrawn: a.withdrawn,
		Selectors: selectors,
	})
}

// Restore replaces the whole arbiter state from a snapshot.
func (a *IpsecSelectorArbiter) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var snap arbiterSnapshot
	if err := json.Unmarshal(data, &snap); err != nil || snap.Magic != snapshotMagic {
		return ErrBadSnapshot
	}
	if snap.Withdrawn < 0 {
		return ErrBadSnapshot
	}
	entries := make(map[string]*selectorEntry, len(snap.Selectors))
	maxOrder := -1
	for _, item := range snap.Selectors {
		if err := validateSpec(item.Spec); err != nil {
			return ErrBadSnapshot
		}
		if _, exists := entries[item.Spec.Name]; exists {
			return ErrBadSnapshot
		}
		srcNet, dstNet, err := parseNetworks(item.Spec)
		if err != nil {
			return ErrBadSnapshot
		}
		entries[item.Spec.Name] = &selectorEntry{
			spec:      item.Spec,
			installed: item.Installed,
			order:     item.Order,
			srcNet:    srcNet,
			dstNet:    dstNet,
		}
		if item.Order > maxOrder {
			maxOrder = item.Order
		}
	}
	if snap.Config.MaxSelectors > 0 && len(entries) > snap.Config.MaxSelectors {
		return ErrBadSnapshot
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.cfg = snap.Config
	a.entries = entries
	a.withdrawn = snap.Withdrawn
	a.order = maxOrder + 1
	return nil
}

func validateSpec(spec SelectorSpec) error {
	if strings.TrimSpace(spec.Name) == "" {
		return ErrInvalidSelector
	}
	if _, _, err := parseNetworks(spec); err != nil {
		return err
	}
	if spec.Protocol < 0 || spec.Protocol > 255 {
		return ErrInvalidSelector
	}
	if !validPortRange(spec.SrcPorts) || !validPortRange(spec.DstPorts) {
		return ErrInvalidSelector
	}
	return nil
}

func parseNetworks(spec SelectorSpec) (*net.IPNet, *net.IPNet, error) {
	srcIP, srcNet, err := net.ParseCIDR(spec.SrcCIDR)
	if err != nil || srcIP == nil {
		return nil, nil, ErrInvalidSelector
	}
	dstIP, dstNet, err := net.ParseCIDR(spec.DstCIDR)
	if err != nil || dstIP == nil {
		return nil, nil, ErrInvalidSelector
	}
	return srcNet, dstNet, nil
}

func validPortRange(portRange PortRange) bool {
	if portRange.From == 0 && portRange.To == 0 {
		return true
	}
	return portRange.From >= 1 &&
		portRange.To >= portRange.From &&
		portRange.To <= 65535
}

func validateTuple(tuple FiveTuple) error {
	if net.ParseIP(tuple.SrcAddr) == nil || net.ParseIP(tuple.DstAddr) == nil {
		return ErrInvalidTuple
	}
	if tuple.Protocol < 0 || tuple.Protocol > 255 {
		return ErrInvalidTuple
	}
	if tuple.SrcPort < 0 || tuple.SrcPort > 65535 ||
		tuple.DstPort < 0 || tuple.DstPort > 65535 {
		return ErrInvalidTuple
	}
	return nil
}

func (e *selectorEntry) matches(tuple FiveTuple, srcIP, dstIP net.IP) bool {
	if !e.srcNet.Contains(srcIP) || !e.dstNet.Contains(dstIP) {
		return false
	}
	if e.spec.Protocol != 0 && e.spec.Protocol != tuple.Protocol {
		return false
	}
	if !portContains(e.spec.SrcPorts, tuple.SrcPort) ||
		!portContains(e.spec.DstPorts, tuple.DstPort) {
		return false
	}
	return true
}

func portContains(portRange PortRange, port int) bool {
	if portRange.From == 0 && portRange.To == 0 {
		return true
	}
	return port >= portRange.From && port <= portRange.To
}

func moreSpecific(candidate, current *selectorEntry) bool {
	candidateSum := prefixOnes(candidate.srcNet) + prefixOnes(candidate.dstNet)
	currentSum := prefixOnes(current.srcNet) + prefixOnes(current.dstNet)
	if candidateSum != currentSum {
		return candidateSum > currentSum
	}
	candidateProto := protoScore(candidate)
	currentProto := protoScore(current)
	if candidateProto != currentProto {
		return candidateProto > currentProto
	}
	candidateWidth := portWidth(candidate.spec.SrcPorts) + portWidth(candidate.spec.DstPorts)
	currentWidth := portWidth(current.spec.SrcPorts) + portWidth(current.spec.DstPorts)
	if candidateWidth != currentWidth {
		return candidateWidth < currentWidth
	}
	return candidate.spec.Name < current.spec.Name
}

func prefixOnes(network *net.IPNet) int {
	ones, _ := network.Mask.Size()
	return ones
}

func protoScore(entry *selectorEntry) int {
	if entry.spec.Protocol != 0 {
		return 1
	}
	return 0
}

func portWidth(portRange PortRange) int {
	if portRange.From == 0 && portRange.To == 0 {
		return 65536
	}
	return portRange.To - portRange.From + 1
}

func prefixWithin(outer, inner *net.IPNet) bool {
	outerOnes, outerBits := outer.Mask.Size()
	innerOnes, innerBits := inner.Mask.Size()
	if outerBits != innerBits {
		return false
	}
	return innerOnes >= outerOnes
}

func protocolWithin(oldProtocol, newProtocol int) bool {
	if oldProtocol == 0 {
		return true
	}
	if newProtocol == 0 {
		return false
	}
	return newProtocol == oldProtocol
}

func portsWithin(oldRange, newRange PortRange) bool {
	if oldRange.From == 0 && oldRange.To == 0 {
		return true
	}
	if newRange.From == 0 && newRange.To == 0 {
		return false
	}
	return newRange.From >= oldRange.From && newRange.To <= oldRange.To
}
