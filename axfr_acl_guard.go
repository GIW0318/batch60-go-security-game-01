package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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
	mu  sync.Mutex
}

// NewAxfrAclGuard builds an empty guard with fail-closed defaults.
func NewAxfrAclGuard(cfg AxfrAclConfig) *AxfrAclGuard {
	return &AxfrAclGuard{cfg: cfg}
}

// Config returns the bounds the guard was built with.
func (g *AxfrAclGuard) Config() AxfrAclConfig {
	return g.cfg
}

// SetNow moves the logical clock recorded on new grants.
func (g *AxfrAclGuard) SetNow(unixSeconds int64) {
	g.now = unixSeconds
}

// AddZone registers one authoritative zone.
func (g *AxfrAclGuard) AddZone(zone string) error {
	return errNotImplemented
}

// RemoveZone removes one zone and every rule that targets it.
func (g *AxfrAclGuard) RemoveZone(zone string) error {
	return errNotImplemented
}

// AddRule adds one explicit allow or deny entry.
func (g *AxfrAclGuard) AddRule(rule AxfrRule) error {
	return errNotImplemented
}

// RemoveRule removes one rule by ID.
func (g *AxfrAclGuard) RemoveRule(ruleID string) error {
	return errNotImplemented
}

// Evaluate returns the fail-closed authorization decision without creating a
// grant.
func (g *AxfrAclGuard) Evaluate(zone, source string) (AxfrDecision, error) {
	return AxfrDecision{}, errNotImplemented
}

// Begin records one requested transfer.
func (g *AxfrAclGuard) Begin(zone, source string) (Transfer, error) {
	return Transfer{}, errNotImplemented
}

// Complete marks one pending grant as transferred.
func (g *AxfrAclGuard) Complete(transferID string) error {
	return errNotImplemented
}

// Abort releases one pending grant without transferring.
func (g *AxfrAclGuard) Abort(transferID string) error {
	return errNotImplemented
}

// Stats reports zones, rules, pending grants and cumulative outcomes.
func (g *AxfrAclGuard) Stats() AxfrStats {
	return AxfrStats{}
}

// Snapshot exports zones, rules, revision, grants and counters.
func (g *AxfrAclGuard) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole guard state from a snapshot.
func (g *AxfrAclGuard) Restore(data []byte) error {
	return errNotImplemented
}
