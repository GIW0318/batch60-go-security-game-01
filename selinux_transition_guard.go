package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"unicode"
)

// Errors reported while registering domains, rules and transitions.
var (
	ErrInvalidRequest       = errors.New("invalid request")
	ErrDomainExists         = errors.New("domain already defined")
	ErrDomainBudget         = errors.New("domain budget exhausted")
	ErrUnknownDomain        = errors.New("unknown domain")
	ErrBooleanExists        = errors.New("boolean already defined")
	ErrBooleanNotFound      = errors.New("boolean not found")
	ErrSelfTransition       = errors.New("self transition is not allowed")
	ErrRuleExists           = errors.New("transition rule already exists")
	ErrRuleNotFound         = errors.New("transition rule not found")
	ErrRuleBudget           = errors.New("transition rule budget exhausted")
	ErrTransitionDenied     = errors.New("transition denied")
	ErrBooleanDenied        = errors.New("boolean disables the transition")
	ErrPendingBudget        = errors.New("pending transition budget exhausted")
	ErrTransitionNotFound   = errors.New("transition not found")
	ErrAlreadyCommitted     = errors.New("transition already committed")
	ErrTransitionAborted    = errors.New("transition already aborted")
	ErrTransitionNotPending = errors.New("transition is not pending")
	ErrBadSnapshot          = errors.New("malformed transition snapshot")
)

// SelinuxConfig carries the limits enforced by the guard.
type SelinuxConfig struct {
	MaxDomains int
	MaxRules   int
	MaxPending int
}

// DomainInfo describes one defined domain.
type DomainInfo struct {
	Name  string
	Rules int
}

// BooleanInfo describes one policy boolean.
type BooleanInfo struct {
	Name  string
	Value bool
}

// TransitionState is one state of a domain transition request.
type TransitionState string

// Transition states.
const (
	TransitionPending   TransitionState = "pending"
	TransitionCommitted TransitionState = "committed"
	TransitionDenied    TransitionState = "denied"
	TransitionAborted   TransitionState = "aborted"
)

// Transition is one two-phase domain transition.
type Transition struct {
	ID     string
	Source string
	Target string
	State  TransitionState
	Seq    int
}

// SelinuxStats reports the rule matrix and transition states.
type SelinuxStats struct {
	Domains   int
	Booleans  int
	Rules     int
	Pending   int
	Committed int
	Denied    int
	Aborted   int
	Rejected  int
}

type ruleKey struct {
	source string
	target string
}

type ruleRecord struct {
	Source  string
	Target  string
	Boolean string
}

type transitionRecord struct {
	ID     string
	Seq    int
	Source string
	Target string
	State  TransitionState
}

const (
	snapshotFormat  = "gsb/batch60-go-safety-sys-11/selinux-transition-guard"
	snapshotVersion = 1
)

type snapshotDocument struct {
	Format      string               `json:"format"`
	Version     int                  `json:"version"`
	Domains     []string             `json:"domains"`
	Booleans    []snapshotBoolean    `json:"booleans"`
	Rules       []snapshotRule       `json:"rules"`
	Transitions []snapshotTransition `json:"transitions"`
	NextSeq     int                  `json:"next_seq"`
	Rejected    int                  `json:"rejected"`
}

type snapshotBoolean struct {
	Name  string `json:"name"`
	Value bool   `json:"value"`
}

type snapshotRule struct {
	Source  string `json:"source"`
	Target  string `json:"target"`
	Boolean string `json:"boolean,omitempty"`
}

type snapshotTransition struct {
	ID     string          `json:"id"`
	Seq    int             `json:"seq"`
	Source string          `json:"source"`
	Target string          `json:"target"`
	State  TransitionState `json:"state"`
}

// SelinuxTransitionGuard owns domains, booleans, rules and transitions.
type SelinuxTransitionGuard struct {
	cfg SelinuxConfig
	mu  sync.Mutex

	domainOrder []string
	domains     map[string]struct{}

	booleanOrder []string
	booleans     map[string]bool

	ruleOrder []ruleKey
	rules     map[ruleKey]*ruleRecord

	transitionOrder []string
	transitions     map[string]*transitionRecord

	nextSeq  int
	rejected int
}

// NewSelinuxTransitionGuard builds an empty guard with the given limits.
func NewSelinuxTransitionGuard(cfg SelinuxConfig) *SelinuxTransitionGuard {
	return &SelinuxTransitionGuard{
		cfg:         cfg,
		domains:     make(map[string]struct{}),
		booleans:    make(map[string]bool),
		rules:       make(map[ruleKey]*ruleRecord),
		transitions: make(map[string]*transitionRecord),
	}
}

// Config returns the limits the guard was built with.
func (g *SelinuxTransitionGuard) Config() SelinuxConfig {
	return g.cfg
}

func validPolicyName(name string) bool {
	if name == "" {
		return false
	}
	return !strings.ContainsFunc(name, unicode.IsSpace)
}

func transitionView(transition *transitionRecord) Transition {
	return Transition{
		ID:     transition.ID,
		Source: transition.Source,
		Target: transition.Target,
		State:  transition.State,
		Seq:    transition.Seq,
	}
}

func (g *SelinuxTransitionGuard) evaluateLocked(source, target string) error {
	if !validPolicyName(source) || !validPolicyName(target) {
		return ErrInvalidRequest
	}
	if _, exists := g.domains[source]; !exists {
		return ErrUnknownDomain
	}
	if _, exists := g.domains[target]; !exists {
		return ErrUnknownDomain
	}
	if source == target {
		return ErrSelfTransition
	}

	rule, exists := g.rules[ruleKey{source: source, target: target}]
	if !exists {
		return ErrTransitionDenied
	}
	if rule.Boolean != "" {
		enabled, exists := g.booleans[rule.Boolean]
		if !exists {
			return ErrBooleanNotFound
		}
		if !enabled {
			return ErrBooleanDenied
		}
	}
	return nil
}

func (g *SelinuxTransitionGuard) countTransitionsLocked(state TransitionState) int {
	count := 0
	for _, transition := range g.transitions {
		if transition.State == state {
			count++
		}
	}
	return count
}

// DefineDomain registers one domain.
func (g *SelinuxTransitionGuard) DefineDomain(name string) error {
	if !validPolicyName(name) {
		return ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if _, exists := g.domains[name]; exists {
		return ErrDomainExists
	}
	if len(g.domains) >= g.cfg.MaxDomains {
		return ErrDomainBudget
	}

	g.domains[name] = struct{}{}
	g.domainOrder = append(g.domainOrder, name)
	return nil
}

// DefineBoolean registers one policy boolean with its initial value.
func (g *SelinuxTransitionGuard) DefineBoolean(name string, value bool) error {
	if !validPolicyName(name) {
		return ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if _, exists := g.booleans[name]; exists {
		return ErrBooleanExists
	}

	g.booleans[name] = value
	g.booleanOrder = append(g.booleanOrder, name)
	return nil
}

// SetBoolean changes the current value of one boolean.
func (g *SelinuxTransitionGuard) SetBoolean(name string, value bool) error {
	if !validPolicyName(name) {
		return ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if _, exists := g.booleans[name]; !exists {
		return ErrBooleanNotFound
	}
	g.booleans[name] = value
	return nil
}

// Boolean returns the current value of one boolean.
func (g *SelinuxTransitionGuard) Boolean(name string) (BooleanInfo, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	value, exists := g.booleans[name]
	return BooleanInfo{Name: name, Value: value}, exists
}

func (g *SelinuxTransitionGuard) defineRule(source, target, booleanName string, conditional bool) error {
	if !validPolicyName(source) || !validPolicyName(target) {
		return ErrInvalidRequest
	}
	if conditional && !validPolicyName(booleanName) {
		return ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if _, exists := g.domains[source]; !exists {
		return ErrUnknownDomain
	}
	if _, exists := g.domains[target]; !exists {
		return ErrUnknownDomain
	}
	if source == target {
		return ErrSelfTransition
	}

	key := ruleKey{source: source, target: target}
	if _, exists := g.rules[key]; exists {
		return ErrRuleExists
	}
	if conditional {
		if _, exists := g.booleans[booleanName]; !exists {
			return ErrBooleanNotFound
		}
	}
	if len(g.rules) >= g.cfg.MaxRules {
		return ErrRuleBudget
	}

	g.rules[key] = &ruleRecord{
		Source:  source,
		Target:  target,
		Boolean: booleanName,
	}
	g.ruleOrder = append(g.ruleOrder, key)
	return nil
}

// Allow adds an unconditional transition rule.
func (g *SelinuxTransitionGuard) Allow(source, target string) error {
	return g.defineRule(source, target, "", false)
}

// AllowWhen adds a conditional transition rule bound to one boolean.
func (g *SelinuxTransitionGuard) AllowWhen(source, target, boolean string) error {
	return g.defineRule(source, target, boolean, true)
}

// Deny removes one transition rule.
func (g *SelinuxTransitionGuard) Deny(source, target string) error {
	if !validPolicyName(source) || !validPolicyName(target) {
		return ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if _, exists := g.domains[source]; !exists {
		return ErrUnknownDomain
	}
	if _, exists := g.domains[target]; !exists {
		return ErrUnknownDomain
	}

	key := ruleKey{source: source, target: target}
	if _, exists := g.rules[key]; !exists {
		return ErrRuleNotFound
	}

	delete(g.rules, key)
	for index, existing := range g.ruleOrder {
		if existing == key {
			g.ruleOrder = append(g.ruleOrder[:index], g.ruleOrder[index+1:]...)
			break
		}
	}
	return nil
}

// Check evaluates one transition against the current rules and booleans.
func (g *SelinuxTransitionGuard) Check(source, target string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if err := g.evaluateLocked(source, target); err != nil {
		g.rejected++
		return err
	}
	return nil
}

// Begin creates a pending transition request.
func (g *SelinuxTransitionGuard) Begin(source, target string) (Transition, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if err := g.evaluateLocked(source, target); err != nil {
		g.rejected++
		return Transition{}, err
	}
	if g.countTransitionsLocked(TransitionPending) >= g.cfg.MaxPending {
		g.rejected++
		return Transition{}, ErrPendingBudget
	}

	g.nextSeq++
	sequence := g.nextSeq
	transitionID := fmt.Sprintf("tr-%d", sequence)
	transition := &transitionRecord{
		ID:     transitionID,
		Seq:    sequence,
		Source: source,
		Target: target,
		State:  TransitionPending,
	}
	g.transitions[transitionID] = transition
	g.transitionOrder = append(g.transitionOrder, transitionID)
	return transitionView(transition), nil
}

// Commit re-evaluates and completes one pending transition.
func (g *SelinuxTransitionGuard) Commit(transitionID string) (Transition, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	transition, exists := g.transitions[transitionID]
	if !exists {
		g.rejected++
		return Transition{}, ErrTransitionNotFound
	}

	switch transition.State {
	case TransitionCommitted:
		g.rejected++
		return transitionView(transition), ErrAlreadyCommitted
	case TransitionAborted:
		g.rejected++
		return transitionView(transition), ErrTransitionAborted
	case TransitionDenied:
		g.rejected++
		return transitionView(transition), ErrTransitionDenied
	case TransitionPending:
		if err := g.evaluateLocked(transition.Source, transition.Target); err != nil {
			transition.State = TransitionDenied
			g.rejected++
			return transitionView(transition), err
		}
		transition.State = TransitionCommitted
		return transitionView(transition), nil
	default:
		g.rejected++
		return transitionView(transition), ErrTransitionNotFound
	}
}

// Abort cancels one pending transition.
func (g *SelinuxTransitionGuard) Abort(transitionID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	transition, exists := g.transitions[transitionID]
	if !exists {
		return ErrTransitionNotFound
	}
	if transition.State != TransitionPending {
		return ErrTransitionNotPending
	}

	transition.State = TransitionAborted
	return nil
}

// Stats reports domains, booleans, rules and transition states.
func (g *SelinuxTransitionGuard) Stats() SelinuxStats {
	g.mu.Lock()
	defer g.mu.Unlock()

	return SelinuxStats{
		Domains:   len(g.domainOrder),
		Booleans:  len(g.booleanOrder),
		Rules:     len(g.ruleOrder),
		Pending:   g.countTransitionsLocked(TransitionPending),
		Committed: g.countTransitionsLocked(TransitionCommitted),
		Denied:    g.countTransitionsLocked(TransitionDenied),
		Aborted:   g.countTransitionsLocked(TransitionAborted),
		Rejected:  g.rejected,
	}
}

func validateSnapshotDocument(document *snapshotDocument) error {
	if document.Format != snapshotFormat || document.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	domainSet := make(map[string]struct{}, len(document.Domains))
	for _, name := range document.Domains {
		if !validPolicyName(name) {
			return ErrBadSnapshot
		}
		if _, exists := domainSet[name]; exists {
			return ErrBadSnapshot
		}
		domainSet[name] = struct{}{}
	}

	booleanSet := make(map[string]bool, len(document.Booleans))
	for _, boolean := range document.Booleans {
		if !validPolicyName(boolean.Name) {
			return ErrBadSnapshot
		}
		if _, exists := booleanSet[boolean.Name]; exists {
			return ErrBadSnapshot
		}
		booleanSet[boolean.Name] = boolean.Value
	}

	ruleSet := make(map[ruleKey]struct{}, len(document.Rules))
	for _, rule := range document.Rules {
		if !validPolicyName(rule.Source) || !validPolicyName(rule.Target) {
			return ErrBadSnapshot
		}
		if _, exists := domainSet[rule.Source]; !exists {
			return ErrBadSnapshot
		}
		if _, exists := domainSet[rule.Target]; !exists {
			return ErrBadSnapshot
		}
		if rule.Source == rule.Target {
			return ErrBadSnapshot
		}

		key := ruleKey{source: rule.Source, target: rule.Target}
		if _, exists := ruleSet[key]; exists {
			return ErrBadSnapshot
		}
		ruleSet[key] = struct{}{}

		if rule.Boolean != "" {
			if !validPolicyName(rule.Boolean) {
				return ErrBadSnapshot
			}
			if _, exists := booleanSet[rule.Boolean]; !exists {
				return ErrBadSnapshot
			}
		}
	}

	transitionSet := make(map[string]struct{}, len(document.Transitions))
	sequenceSet := make(map[int]struct{}, len(document.Transitions))
	maxSequence := 0
	for _, transition := range document.Transitions {
		if transition.ID == "" || transition.Seq <= 0 {
			return ErrBadSnapshot
		}
		if !validPolicyName(transition.Source) || !validPolicyName(transition.Target) {
			return ErrBadSnapshot
		}
		if _, exists := domainSet[transition.Source]; !exists {
			return ErrBadSnapshot
		}
		if _, exists := domainSet[transition.Target]; !exists {
			return ErrBadSnapshot
		}
		switch transition.State {
		case TransitionPending, TransitionCommitted, TransitionDenied, TransitionAborted:
		default:
			return ErrBadSnapshot
		}
		if _, exists := transitionSet[transition.ID]; exists {
			return ErrBadSnapshot
		}
		if _, exists := sequenceSet[transition.Seq]; exists {
			return ErrBadSnapshot
		}
		transitionSet[transition.ID] = struct{}{}
		sequenceSet[transition.Seq] = struct{}{}
		if transition.Seq > maxSequence {
			maxSequence = transition.Seq
		}
	}

	if document.NextSeq < maxSequence || document.Rejected < 0 {
		return ErrBadSnapshot
	}
	return nil
}

// Snapshot exports domains, booleans, rules and transitions.
func (g *SelinuxTransitionGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	document := snapshotDocument{
		Format:   snapshotFormat,
		Version:  snapshotVersion,
		NextSeq:  g.nextSeq,
		Rejected: g.rejected,
		Domains:  append([]string(nil), g.domainOrder...),
	}

	for _, name := range g.booleanOrder {
		document.Booleans = append(document.Booleans, snapshotBoolean{
			Name:  name,
			Value: g.booleans[name],
		})
	}
	for _, key := range g.ruleOrder {
		rule := g.rules[key]
		document.Rules = append(document.Rules, snapshotRule{
			Source:  rule.Source,
			Target:  rule.Target,
			Boolean: rule.Boolean,
		})
	}
	for _, id := range g.transitionOrder {
		transition := g.transitions[id]
		document.Transitions = append(document.Transitions, snapshotTransition{
			ID:     transition.ID,
			Seq:    transition.Seq,
			Source: transition.Source,
			Target: transition.Target,
			State:  transition.State,
		})
	}

	return json.Marshal(document)
}

// Restore replaces all guard state with a validated snapshot.
func (g *SelinuxTransitionGuard) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var document snapshotDocument
	if err := json.Unmarshal(data, &document); err != nil {
		return ErrBadSnapshot
	}
	if err := validateSnapshotDocument(&document); err != nil {
		return err
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	domains := make(map[string]struct{}, len(document.Domains))
	domainOrder := make([]string, 0, len(document.Domains))
	for _, name := range document.Domains {
		domains[name] = struct{}{}
		domainOrder = append(domainOrder, name)
	}

	booleans := make(map[string]bool, len(document.Booleans))
	booleanOrder := make([]string, 0, len(document.Booleans))
	for _, boolean := range document.Booleans {
		booleans[boolean.Name] = boolean.Value
		booleanOrder = append(booleanOrder, boolean.Name)
	}

	rules := make(map[ruleKey]*ruleRecord, len(document.Rules))
	ruleOrder := make([]ruleKey, 0, len(document.Rules))
	for _, rule := range document.Rules {
		key := ruleKey{source: rule.Source, target: rule.Target}
		rules[key] = &ruleRecord{
			Source:  rule.Source,
			Target:  rule.Target,
			Boolean: rule.Boolean,
		}
		ruleOrder = append(ruleOrder, key)
	}

	transitions := make(map[string]*transitionRecord, len(document.Transitions))
	transitionOrder := make([]string, 0, len(document.Transitions))
	for _, transition := range document.Transitions {
		transitions[transition.ID] = &transitionRecord{
			ID:     transition.ID,
			Seq:    transition.Seq,
			Source: transition.Source,
			Target: transition.Target,
			State:  transition.State,
		}
		transitionOrder = append(transitionOrder, transition.ID)
	}

	g.domains = domains
	g.domainOrder = domainOrder
	g.booleans = booleans
	g.booleanOrder = booleanOrder
	g.rules = rules
	g.ruleOrder = ruleOrder
	g.transitions = transitions
	g.transitionOrder = transitionOrder
	g.nextSeq = document.NextSeq
	g.rejected = document.Rejected
	return nil
}
