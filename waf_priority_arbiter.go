package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
)

// Errors reported while registering rules and evaluating requests.
var (
	ErrInvalidRule  = errors.New("invalid rule")
	ErrRuleExists   = errors.New("rule already exists")
	ErrRuleNotFound = errors.New("rule not found")
	ErrRuleBudget   = errors.New("rule budget exhausted")
	ErrBadSnapshot  = errors.New("malformed waf snapshot")
)

const (
	snapshotVersion = 1
	snapshotKind    = "waf-priority-arbiter"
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
	cfg   WafConfig
	mu    sync.Mutex
	rules map[string]Rule
	stats WafStats
}

type wafSnapshot struct {
	Version int      `json:"version"`
	Kind    string   `json:"kind"`
	Rules   []Rule   `json:"rules"`
	Stats   WafStats `json:"stats"`
}

// NewWafPriorityArbiter builds an empty arbiter with the given bound.
func NewWafPriorityArbiter(cfg WafConfig) *WafPriorityArbiter {
	return &WafPriorityArbiter{
		cfg:   cfg,
		rules: make(map[string]Rule),
	}
}

// Config returns the limits the arbiter was built with.
func (a *WafPriorityArbiter) Config() WafConfig {
	return a.cfg
}

// AddRule registers one rule.
func (a *WafPriorityArbiter) AddRule(rule Rule) error {
	if err := validateRule(rule); err != nil {
		return err
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	if _, ok := a.rules[rule.ID]; ok {
		return ErrRuleExists
	}
	if len(a.rules) >= a.cfg.MaxRules {
		return ErrRuleBudget
	}
	a.rules[rule.ID] = rule
	return nil
}

// RemoveRule removes one rule.
func (a *WafPriorityArbiter) RemoveRule(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if _, ok := a.rules[id]; !ok {
		return ErrRuleNotFound
	}
	delete(a.rules, id)
	a.stats.Removed++
	return nil
}

// Rules returns every rule in decision order.
func (a *WafPriorityArbiter) Rules() []Rule {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.sortedRules()
}

// Lookup returns one rule.
func (a *WafPriorityArbiter) Lookup(id string) (Rule, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	rule, ok := a.rules[id]
	return rule, ok
}

// Matches returns the matched rules in decision order.
func (a *WafPriorityArbiter) Matches(req WafRequest) []Rule {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.matches(req)
}

// Evaluate decides one request.
func (a *WafPriorityArbiter) Evaluate(req WafRequest) (Decision, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	matched := a.matches(req)
	decision := Decision{
		Action:  ActionPass,
		Score:   0,
		Matched: make([]string, 0, len(matched)),
	}
	for _, rule := range matched {
		decision.Score += rule.Score
		decision.Matched = append(decision.Matched, rule.ID)
	}

	if len(matched) > 0 {
		winner := matched[0]
		switch winner.Action {
		case ActionBlock, ActionAllow, ActionLog:
			decision.Action = winner.Action
			decision.RuleID = winner.ID
			decision.Priority = winner.Priority
		default:
			return Decision{}, ErrInvalidRule
		}
	}

	a.stats.Evaluated++
	switch decision.Action {
	case ActionBlock:
		a.stats.Blocked++
	case ActionAllow:
		a.stats.Allowed++
	case ActionLog:
		a.stats.Logged++
	case ActionPass:
		a.stats.Passed++
	}

	return decision, nil
}

// Stats reports rules and evaluation counters.
func (a *WafPriorityArbiter) Stats() WafStats {
	a.mu.Lock()
	defer a.mu.Unlock()

	stats := a.stats
	stats.Rules = len(a.rules)
	return stats
}

// Snapshot exports rules and counters.
func (a *WafPriorityArbiter) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	rules := a.sortedRules()
	stats := a.stats
	stats.Rules = len(rules)
	payload := wafSnapshot{
		Version: snapshotVersion,
		Kind:    snapshotKind,
		Rules:   rules,
		Stats:   stats,
	}
	return json.Marshal(payload)
}

// Restore replaces the whole arbiter state from a snapshot.
func (a *WafPriorityArbiter) Restore(data []byte) error {
	payload, err := decodeSnapshot(data)
	if err != nil {
		return err
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	a.rules = make(map[string]Rule, len(payload.Rules))
	for _, rule := range payload.Rules {
		a.rules[rule.ID] = rule
	}
	payload.Stats.Rules = len(a.rules)
	a.stats = payload.Stats
	return nil
}

func validateRule(rule Rule) error {
	if strings.TrimSpace(rule.ID) == "" {
		return ErrInvalidRule
	}
	if rule.Priority <= 0 {
		return ErrInvalidRule
	}
	switch rule.Action {
	case ActionBlock, ActionAllow, ActionLog:
	default:
		return ErrInvalidRule
	}
	if strings.TrimSpace(rule.PathPrefix) == "" && strings.TrimSpace(rule.BodyContains) == "" {
		return ErrInvalidRule
	}
	if rule.Score < 0 {
		return ErrInvalidRule
	}
	return nil
}

func (a *WafPriorityArbiter) sortedRules() []Rule {
	rules := make([]Rule, 0, len(a.rules))
	for _, rule := range a.rules {
		rules = append(rules, rule)
	}
	sort.Slice(rules, func(i, j int) bool {
		if rules[i].Priority != rules[j].Priority {
			return rules[i].Priority > rules[j].Priority
		}
		return rules[i].ID < rules[j].ID
	})
	return rules
}

func (a *WafPriorityArbiter) matches(req WafRequest) []Rule {
	matched := make([]Rule, 0, len(a.rules))
	for _, rule := range a.sortedRules() {
		if ruleMatches(rule, req) {
			matched = append(matched, rule)
		}
	}
	return matched
}

func ruleMatches(rule Rule, req WafRequest) bool {
	if rule.PathPrefix != "" && !strings.HasPrefix(req.Path, rule.PathPrefix) {
		return false
	}
	if rule.BodyContains != "" && !strings.Contains(req.Body, rule.BodyContains) {
		return false
	}
	return true
}

func decodeSnapshot(data []byte) (wafSnapshot, error) {
	if len(data) == 0 {
		return wafSnapshot{}, fmt.Errorf("%w: empty payload", ErrBadSnapshot)
	}

	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var payload wafSnapshot
	if err := dec.Decode(&payload); err != nil {
		return wafSnapshot{}, fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return wafSnapshot{}, fmt.Errorf("%w: trailing data", ErrBadSnapshot)
	}

	if payload.Version != snapshotVersion || payload.Kind != snapshotKind {
		return wafSnapshot{}, fmt.Errorf("%w: unrecognized format", ErrBadSnapshot)
	}
	if payload.Rules == nil {
		return wafSnapshot{}, fmt.Errorf("%w: missing rules", ErrBadSnapshot)
	}
	if payload.Stats.Rules != len(payload.Rules) ||
		payload.Stats.Evaluated < 0 ||
		payload.Stats.Blocked < 0 ||
		payload.Stats.Allowed < 0 ||
		payload.Stats.Logged < 0 ||
		payload.Stats.Passed < 0 ||
		payload.Stats.Removed < 0 {
		return wafSnapshot{}, fmt.Errorf("%w: invalid counters", ErrBadSnapshot)
	}
	if payload.Stats.Evaluated != payload.Stats.Blocked+payload.Stats.Allowed+payload.Stats.Logged+payload.Stats.Passed {
		return wafSnapshot{}, fmt.Errorf("%w: inconsistent counters", ErrBadSnapshot)
	}

	seen := make(map[string]struct{}, len(payload.Rules))
	for _, rule := range payload.Rules {
		if err := validateRule(rule); err != nil {
			return wafSnapshot{}, fmt.Errorf("%w: invalid rule %q", ErrBadSnapshot, rule.ID)
		}
		if _, ok := seen[rule.ID]; ok {
			return wafSnapshot{}, fmt.Errorf("%w: duplicate rule %q", ErrBadSnapshot, rule.ID)
		}
		seen[rule.ID] = struct{}{}
	}
	return payload, nil
}
