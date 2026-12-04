package task

import (
	"encoding/json"
	"errors"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Errors reported while managing zones, rules and transfer grants.
var (
	ErrInvalidRequest   = errors.New("invalid request")
	ErrInvalidZone      = errors.New("invalid zone")
	ErrZoneExists       = errors.New("zone already exists")
	ErrZoneNotFound     = errors.New("zone not found")
	ErrInvalidRule      = errors.New("invalid acl rule")
	ErrRuleExists       = errors.New("acl rule already exists")
	ErrRuleNotFound     = errors.New("acl rule not found")
	ErrRuleBudget       = errors.New("acl rule budget exhausted")
	ErrInvalidSource    = errors.New("invalid source address")
	ErrTransferDenied   = errors.New("transfer denied")
	ErrTransferNotFound = errors.New("transfer not found")
	ErrTransferState    = errors.New("transfer state does not allow the operation")
	ErrPendingBudget    = errors.New("pending transfer budget exhausted")
	ErrStaleGrant       = errors.New("transfer grant is stale")
	ErrBadSnapshot      = errors.New("malformed acl snapshot")
)

// TransferState is the lifecycle state of one zone transfer grant.
type TransferState string

// Transfer grant states.
const (
	TransferPending     TransferState = "pending"
	TransferDenied      TransferState = "denied"
	TransferTransferred TransferState = "transferred"
	TransferAborted     TransferState = "aborted"
	TransferStale       TransferState = "stale"
)

// AxfrAclConfig carries hard bounds on rules and pending grants.
type AxfrAclConfig struct {
	MaxRules   int
	MaxPending int
}

// AxfrRule is one explicit allow or deny entry. Zone may be one zone name or
// the single wildcard "*".
type AxfrRule struct {
	ID    string
	Zone  string
	CIDR  string
	Allow bool
}

// Transfer is one zone transfer grant.
type Transfer struct {
	ID        string
	Zone      string
	Source    string
	State     TransferState
	Revision  int64
	StartedAt int64
}

// AxfrDecision is the pure authorization decision for one source and zone.
type AxfrDecision struct {
	Allowed bool
	RuleID  string
}

// AxfrStats reports current occupancy and cumulative outcomes.
type AxfrStats struct {
	Zones       int
	Rules       int
	Pending     int
	Authorized  int
	Denied      int
	Transferred int
	Stale       int
}

// AxfrAclGuard owns zones, validation rules and outstanding transfer grants.
type AxfrAclGuard struct {
	cfg AxfrAclConfig
	now int64

	revision        int64
	zones           map[string]struct{}
	rules           map[string]*aclRule
	ruleOrder       []string
	transfers       map[string]*Transfer
	transferOrder   []string
	pending         int
	nextTransferSeq int64

	authorized  int
	denied      int
	transferred int
	stale       int

	mu sync.Mutex
}

type aclRule struct {
	rule     AxfrRule
	network  *net.IPNet
	ipv4     bool
	wildcard bool
}

const (
	aclSnapshotFormat  = "gsb-batch60-axfr-acl-guard"
	aclSnapshotVersion = 1
)

type snapshotRule struct {
	ID    string `json:"id"`
	Zone  string `json:"zone"`
	CIDR  string `json:"cidr"`
	Allow bool   `json:"allow"`
}

type snapshotCounters struct {
	Authorized  int `json:"authorized"`
	Denied      int `json:"denied"`
	Transferred int `json:"transferred"`
	Stale       int `json:"stale"`
}

type aclSnapshot struct {
	Format          string           `json:"format"`
	Version         int              `json:"version"`
	Revision        int64            `json:"revision"`
	Now             int64            `json:"now"`
	NextTransferSeq int64            `json:"next_transfer_seq"`
	Zones           []string         `json:"zones"`
	Rules           []snapshotRule   `json:"rules"`
	Transfers       []Transfer       `json:"transfers"`
	Counters        snapshotCounters `json:"counters"`
}

// NewAxfrAclGuard builds an empty guard with fail-closed defaults.
func NewAxfrAclGuard(cfg AxfrAclConfig) *AxfrAclGuard {
	return &AxfrAclGuard{
		cfg:             cfg,
		zones:           make(map[string]struct{}),
		rules:           make(map[string]*aclRule),
		transfers:       make(map[string]*Transfer),
		nextTransferSeq: 1,
	}
}

// Config returns the bounds the guard was built with.
func (g *AxfrAclGuard) Config() AxfrAclConfig {
	return g.cfg
}

// SetNow moves the logical clock recorded on new grants.
func (g *AxfrAclGuard) SetNow(unixSeconds int64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.now = unixSeconds
}

func normalizeZone(zone string) string {
	zone = strings.TrimSpace(zone)
	zone = strings.ToLower(zone)
	return strings.TrimRight(zone, ".")
}

func normalizeRuleID(id string) string {
	return strings.TrimSpace(id)
}

func parseRuleCIDR(raw string) (*net.IPNet, bool, error) {
	_, network, err := net.ParseCIDR(strings.TrimSpace(raw))
	if err != nil || network == nil {
		return nil, false, ErrInvalidRule
	}
	ones, bits := network.Mask.Size()
	if ones < 0 || ones > bits || (bits != 32 && bits != 128) {
		return nil, false, ErrInvalidRule
	}
	ipv4 := bits == 32
	return network, ipv4, nil
}

func parseSource(source string) (net.IP, bool, error) {
	source = strings.TrimSpace(source)
	ip := net.ParseIP(source)
	if ip == nil {
		return nil, false, ErrInvalidSource
	}
	return ip, !strings.Contains(source, ":"), nil
}

func validateRule(rule AxfrRule, zones map[string]struct{}) (*aclRule, error) {
	id := normalizeRuleID(rule.ID)
	if id == "" {
		return nil, ErrInvalidRule
	}
	zone := normalizeZone(rule.Zone)
	if zone == "" {
		return nil, ErrZoneNotFound
	}
	wildcard := zone == "*"
	if !wildcard {
		if _, ok := zones[zone]; !ok {
			return nil, ErrZoneNotFound
		}
	}
	network, ipv4, err := parseRuleCIDR(rule.CIDR)
	if err != nil {
		return nil, err
	}
	return &aclRule{
		rule: AxfrRule{
			ID:    id,
			Zone:  zone,
			CIDR:  network.String(),
			Allow: rule.Allow,
		},
		network:  network,
		ipv4:     ipv4,
		wildcard: wildcard,
	}, nil
}

func (r *aclRule) matches(zone string, source net.IP, sourceIPv4 bool) bool {
	if !r.wildcard && r.rule.Zone != zone {
		return false
	}
	if r.ipv4 != sourceIPv4 {
		return false
	}
	return r.network.Contains(source)
}

func (g *AxfrAclGuard) decisionLocked(zone string, source net.IP, sourceIPv4 bool) AxfrDecision {
	var allowID string
	for _, id := range g.ruleOrder {
		rule, ok := g.rules[id]
		if !ok || !rule.matches(zone, source, sourceIPv4) {
			continue
		}
		if !rule.rule.Allow {
			return AxfrDecision{RuleID: id}
		}
		if allowID == "" {
			allowID = id
		}
	}
	if allowID != "" {
		return AxfrDecision{Allowed: true, RuleID: allowID}
	}
	return AxfrDecision{}
}

func (g *AxfrAclGuard) ensureStateLocked() {
	if g.zones == nil {
		g.zones = make(map[string]struct{})
	}
	if g.rules == nil {
		g.rules = make(map[string]*aclRule)
	}
	if g.transfers == nil {
		g.transfers = make(map[string]*Transfer)
	}
	if g.nextTransferSeq <= 0 {
		g.nextTransferSeq = 1
	}
}

func (g *AxfrAclGuard) invalidatePendingLocked() {
	for _, id := range g.transferOrder {
		transfer := g.transfers[id]
		if transfer != nil && transfer.State == TransferPending {
			transfer.State = TransferStale
			g.pending--
			g.stale++
		}
	}
}

func (g *AxfrAclGuard) changeRevisionLocked() {
	g.revision++
	g.invalidatePendingLocked()
}

func (g *AxfrAclGuard) nextTransferIDLocked() string {
	if g.nextTransferSeq <= 0 {
		g.nextTransferSeq = 1
	}
	for {
		id := "xfr-" + strconv.FormatInt(g.nextTransferSeq, 10)
		g.nextTransferSeq++
		if _, exists := g.transfers[id]; !exists {
			return id
		}
	}
}

// AddZone registers one authoritative zone.
func (g *AxfrAclGuard) AddZone(zone string) error {
	zone = normalizeZone(zone)
	if zone == "" {
		return ErrInvalidRequest
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureStateLocked()
	if _, ok := g.zones[zone]; ok {
		return ErrZoneExists
	}
	g.zones[zone] = struct{}{}
	g.changeRevisionLocked()
	return nil
}

// RemoveZone removes one zone and every rule that targets it.
func (g *AxfrAclGuard) RemoveZone(zone string) error {
	zone = normalizeZone(zone)
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.zones[zone]; !ok {
		return ErrZoneNotFound
	}
	delete(g.zones, zone)

	kept := g.ruleOrder[:0]
	for _, id := range g.ruleOrder {
		rule := g.rules[id]
		if rule != nil && rule.rule.Zone == zone {
			delete(g.rules, id)
			continue
		}
		kept = append(kept, id)
	}
	g.ruleOrder = kept
	g.changeRevisionLocked()
	return nil
}

// AddRule adds one explicit allow or deny entry.
func (g *AxfrAclGuard) AddRule(rule AxfrRule) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureStateLocked()
	parsed, err := validateRule(rule, g.zones)
	if err != nil {
		return err
	}
	if _, ok := g.rules[parsed.rule.ID]; ok {
		return ErrRuleExists
	}
	if g.cfg.MaxRules > 0 && len(g.rules) >= g.cfg.MaxRules {
		return ErrRuleBudget
	}
	g.rules[parsed.rule.ID] = parsed
	g.ruleOrder = append(g.ruleOrder, parsed.rule.ID)
	g.changeRevisionLocked()
	return nil
}

// RemoveRule removes one rule by ID.
func (g *AxfrAclGuard) RemoveRule(ruleID string) error {
	ruleID = normalizeRuleID(ruleID)
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.rules[ruleID]; !ok {
		return ErrRuleNotFound
	}
	delete(g.rules, ruleID)
	kept := g.ruleOrder[:0]
	for _, id := range g.ruleOrder {
		if id != ruleID {
			kept = append(kept, id)
		}
	}
	g.ruleOrder = kept
	g.changeRevisionLocked()
	return nil
}

// Evaluate returns the fail-closed authorization decision without creating a
// grant.
func (g *AxfrAclGuard) Evaluate(zone, source string) (AxfrDecision, error) {
	sourceIP, sourceIPv4, err := parseSource(source)
	if err != nil {
		return AxfrDecision{}, err
	}
	zone = normalizeZone(zone)

	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.zones[zone]; !ok {
		return AxfrDecision{}, ErrZoneNotFound
	}
	return g.decisionLocked(zone, sourceIP, sourceIPv4), nil
}

// Begin records one requested transfer.
func (g *AxfrAclGuard) Begin(zone, source string) (Transfer, error) {
	sourceIP, sourceIPv4, err := parseSource(source)
	if err != nil {
		return Transfer{}, err
	}
	zone = normalizeZone(zone)

	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureStateLocked()
	if _, ok := g.zones[zone]; !ok {
		return Transfer{}, ErrZoneNotFound
	}
	decision := g.decisionLocked(zone, sourceIP, sourceIPv4)
	if !decision.Allowed {
		g.denied++
		return Transfer{State: TransferDenied}, ErrTransferDenied
	}
	if g.cfg.MaxPending > 0 && g.pending >= g.cfg.MaxPending {
		return Transfer{}, ErrPendingBudget
	}

	transfer := &Transfer{
		ID:        g.nextTransferIDLocked(),
		Zone:      zone,
		Source:    strings.TrimSpace(source),
		State:     TransferPending,
		Revision:  g.revision,
		StartedAt: g.now,
	}
	g.transfers[transfer.ID] = transfer
	g.transferOrder = append(g.transferOrder, transfer.ID)
	g.pending++
	g.authorized++
	return *transfer, nil
}

// Complete marks one pending grant as transferred.
func (g *AxfrAclGuard) Complete(transferID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	transfer, ok := g.transfers[transferID]
	if !ok {
		return ErrTransferNotFound
	}
	switch transfer.State {
	case TransferPending:
		if transfer.Revision != g.revision {
			transfer.State = TransferStale
			g.pending--
			g.stale++
			return ErrStaleGrant
		}
		transfer.State = TransferTransferred
		g.pending--
		g.transferred++
		return nil
	case TransferTransferred:
		return nil
	case TransferAborted:
		return ErrTransferState
	case TransferStale:
		return ErrStaleGrant
	default:
		return ErrTransferState
	}
}

// Abort releases one pending grant without transferring.
func (g *AxfrAclGuard) Abort(transferID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	transfer, ok := g.transfers[transferID]
	if !ok {
		return ErrTransferNotFound
	}
	switch transfer.State {
	case TransferPending:
		if transfer.Revision != g.revision {
			transfer.State = TransferStale
			g.pending--
			g.stale++
			return ErrStaleGrant
		}
		transfer.State = TransferAborted
		g.pending--
		return nil
	case TransferAborted:
		return nil
	case TransferStale:
		return ErrStaleGrant
	case TransferTransferred:
		return ErrTransferState
	default:
		return ErrTransferState
	}
}

// Stats reports zones, rules, pending grants and cumulative outcomes.
func (g *AxfrAclGuard) Stats() AxfrStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	return AxfrStats{
		Zones:       len(g.zones),
		Rules:       len(g.rules),
		Pending:     g.pending,
		Authorized:  g.authorized,
		Denied:      g.denied,
		Transferred: g.transferred,
		Stale:       g.stale,
	}
}

// Snapshot exports zones, rules, revision, grants and counters.
func (g *AxfrAclGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	zones := make([]string, 0, len(g.zones))
	for zone := range g.zones {
		zones = append(zones, zone)
	}
	sort.Strings(zones)

	rules := make([]snapshotRule, 0, len(g.rules))
	for _, id := range g.ruleOrder {
		rule, ok := g.rules[id]
		if !ok {
			continue
		}
		rules = append(rules, snapshotRule{
			ID:    rule.rule.ID,
			Zone:  rule.rule.Zone,
			CIDR:  rule.rule.CIDR,
			Allow: rule.rule.Allow,
		})
	}

	transfers := make([]Transfer, 0, len(g.transfers))
	for _, id := range g.transferOrder {
		transfer, ok := g.transfers[id]
		if ok {
			transfers = append(transfers, *transfer)
		}
	}

	payload := aclSnapshot{
		Format:          aclSnapshotFormat,
		Version:         aclSnapshotVersion,
		Revision:        g.revision,
		Now:             g.now,
		NextTransferSeq: g.nextTransferSeq,
		Zones:           zones,
		Rules:           rules,
		Transfers:       transfers,
		Counters: snapshotCounters{
			Authorized:  g.authorized,
			Denied:      g.denied,
			Transferred: g.transferred,
			Stale:       g.stale,
		},
	}
	return json.Marshal(payload)
}

// Restore replaces the whole guard state from a snapshot.
func (g *AxfrAclGuard) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var payload aclSnapshot
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Format != aclSnapshotFormat || payload.Version != aclSnapshotVersion {
		return ErrBadSnapshot
	}
	if payload.Revision < 0 || payload.NextTransferSeq < 0 {
		return ErrBadSnapshot
	}

	zones := make(map[string]struct{}, len(payload.Zones))
	for _, zone := range payload.Zones {
		zone = normalizeZone(zone)
		if zone == "" {
			return ErrBadSnapshot
		}
		if _, ok := zones[zone]; ok {
			return ErrBadSnapshot
		}
		zones[zone] = struct{}{}
	}

	rules := make(map[string]*aclRule, len(payload.Rules))
	ruleOrder := make([]string, 0, len(payload.Rules))
	for _, item := range payload.Rules {
		parsed, err := validateRule(AxfrRule{
			ID:    item.ID,
			Zone:  item.Zone,
			CIDR:  item.CIDR,
			Allow: item.Allow,
		}, zones)
		if err != nil {
			return ErrBadSnapshot
		}
		if _, ok := rules[parsed.rule.ID]; ok {
			return ErrBadSnapshot
		}
		rules[parsed.rule.ID] = parsed
		ruleOrder = append(ruleOrder, parsed.rule.ID)
	}
	transfers := make(map[string]*Transfer, len(payload.Transfers))
	transferOrder := make([]string, 0, len(payload.Transfers))
	pending := 0
	transferred := 0
	stale := 0
	for _, item := range payload.Transfers {
		if item.ID == "" {
			return ErrBadSnapshot
		}
		if _, ok := transfers[item.ID]; ok {
			return ErrBadSnapshot
		}
		switch item.State {
		case TransferPending, TransferTransferred, TransferAborted, TransferStale:
		default:
			return ErrBadSnapshot
		}
		if net.ParseIP(strings.TrimSpace(item.Source)) == nil {
			return ErrBadSnapshot
		}
		if item.State == TransferPending && item.Revision != payload.Revision {
			return ErrBadSnapshot
		}
		copy := item
		transfers[copy.ID] = &copy
		transferOrder = append(transferOrder, copy.ID)
		switch copy.State {
		case TransferPending:
			pending++
		case TransferTransferred:
			transferred++
		case TransferStale:
			stale++
		}
	}
	if payload.Counters.Authorized != len(transfers) ||
		payload.Counters.Transferred != transferred ||
		payload.Counters.Stale != stale ||
		payload.Counters.Denied < 0 {
		return ErrBadSnapshot
	}
	nextTransferSeq := payload.NextTransferSeq
	if nextTransferSeq == 0 {
		for _, id := range transferOrder {
			prefix := "xfr-"
			if !strings.HasPrefix(id, prefix) {
				continue
			}
			seq, err := strconv.ParseInt(strings.TrimPrefix(id, prefix), 10, 64)
			if err == nil && seq >= nextTransferSeq {
				nextTransferSeq = seq + 1
			}
		}
		if nextTransferSeq == 0 {
			nextTransferSeq = 1
		}
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.zones = zones
	g.rules = rules
	g.ruleOrder = ruleOrder
	g.transfers = transfers
	g.transferOrder = transferOrder
	g.pending = pending
	g.nextTransferSeq = nextTransferSeq
	g.revision = payload.Revision
	g.now = payload.Now
	g.authorized = payload.Counters.Authorized
	g.denied = payload.Counters.Denied
	g.transferred = payload.Counters.Transferred
	g.stale = payload.Counters.Stale
	return nil
}
