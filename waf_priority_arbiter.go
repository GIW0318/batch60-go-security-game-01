package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering rules and evaluating requests.
var (
	ErrInvalidRule  = errors.New("invalid rule")
	ErrRuleExists   = errors.New("rule already exists")
	ErrRuleNotFound = errors.New("rule not found")
	ErrRuleBudget   = errors.New("rule budget exhausted")
	ErrBadSnapshot  = errors.New("malformed waf snapshot")
)

// WafConfig carries the bound on registered rules.
type WafConfig struct {
	MaxRules int
}

// RuleAction is the action taken by one rule.
type RuleAction string

const (
	ActionBlock RuleAction = "block"
	ActionAllow RuleAction = "allow"
	ActionLog   RuleAction = "log"
	ActionPass  RuleAction = "pass"
)

// Rule is one match rule with its priority and anomaly weight.
type Rule struct {
	ID           string
	Priority     int
	Action       RuleAction
	PathPrefix   string
	BodyContains string
	Score        int
}

// WafRequest is one request evaluated by the arbiter.
type WafRequest struct {
	Method string
	Path   string
	Body   string
}

// Decision is the outcome of one evaluation.
type Decision struct {
	Action   RuleAction
	RuleID   string
	Priority int
	Score    int
	Matched  []string
}

// WafStats reports the rule count and the evaluation counters.
type WafStats struct {
	Rules     int
	Evaluated int
	Blocked   int
	Allowed   int
	Logged    int
	Passed    int
	Removed   int
}

// WafPriorityArbiter owns rules and decides requests by priority and fixed
// identifier order.
type WafPriorityArbiter struct {
	cfg WafConfig
	mu  sync.Mutex
}

// NewWafPriorityArbiter builds an empty arbiter with the given bound.
func NewWafPriorityArbiter(cfg WafConfig) *WafPriorityArbiter {
	return &WafPriorityArbiter{cfg: cfg}
}

// Config returns the limits the arbiter was built with.
func (a *WafPriorityArbiter) Config() WafConfig {
	return a.cfg
}

// AddRule registers one rule.
func (a *WafPriorityArbiter) AddRule(rule Rule) error {
	return errNotImplemented
}

// RemoveRule removes one rule.
func (a *WafPriorityArbiter) RemoveRule(id string) error {
	return errNotImplemented
}

// Rules returns every rule in decision order.
func (a *WafPriorityArbiter) Rules() []Rule {
	return nil
}

// Lookup returns one rule.
func (a *WafPriorityArbiter) Lookup(id string) (Rule, bool) {
	return Rule{}, false
}

// Matches returns the matched rules in decision order.
func (a *WafPriorityArbiter) Matches(req WafRequest) []Rule {
	return nil
}

// Evaluate decides one request.
func (a *WafPriorityArbiter) Evaluate(req WafRequest) (Decision, error) {
	return Decision{}, errNotImplemented
}

// Stats reports rules and evaluation counters.
func (a *WafPriorityArbiter) Stats() WafStats {
	return WafStats{}
}

// Snapshot exports rules and counters.
func (a *WafPriorityArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole arbiter state from a snapshot.
func (a *WafPriorityArbiter) Restore(data []byte) error {
	return errNotImplemented
}
