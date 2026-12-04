package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// DefaultMask replaces every sensitive fragment that is not overridden by the
// configuration.
const DefaultMask = "[REDACTED]"

// Errors reported while configuring rules and while accepting or emitting
// structured log events.
var (
	ErrInvalidConfig    = errors.New("invalid redaction config")
	ErrInvalidRule      = errors.New("invalid redaction rule")
	ErrRuleExists       = errors.New("redaction rule already exists")
	ErrRuleNotFound     = errors.New("redaction rule not found")
	ErrInvalidPattern   = errors.New("invalid token pattern")
	ErrPatternExists    = errors.New("token pattern already registered")
	ErrInvalidEvent     = errors.New("invalid log event")
	ErrUnsupportedValue = errors.New("unsupported field value")
	ErrDepthExceeded    = errors.New("event depth exceeded")
	ErrEventBudget      = errors.New("event budget exhausted")
	ErrEventNotFound    = errors.New("log event not found")
	ErrBadSnapshot      = errors.New("malformed redaction snapshot")
)

// Config carries event and depth bounds plus the replacement mask. A
// non-positive bound means no bound. An empty mask selects DefaultMask.
type Config struct {
	MaxEvents int
	MaxDepth  int
	Mask      string
}

// Rule masks every string reached by one dot-separated field path. A single
// star matches one segment; a trailing double star matches zero or more
// remaining segments.
type Rule struct {
	Name string
	Path string
}

// TokenPattern describes one sensitive prefix and the minimum number of
// following word characters that make a fragment sensitive.
type TokenPattern struct {
	Prefix string
	MinLen int
}

// EventID is the submission-order identifier of one log event.
type EventID int64

// EventState is the lifecycle of one log event.
type EventState int

// Event states.
const (
	StateRaw EventState = iota
	StateRedacted
	StateEmitted
)

// Event is one accepted log event.
type Event struct {
	ID     EventID
	Kind   string
	Fields map[string]any
	State  EventState
}

// RedactionStats reports accepted, emitted and redacted counters.
type RedactionStats struct {
	Events   int
	Emitted  int
	Rules    int
	Patterns int
	Fields   int
	Tokens   int
	Rejected int
}

const (
	snapshotFormat  = "gsb-log-redaction-arbiter-snapshot"
	snapshotVersion = 1
)

// LogRedactionArbiter owns redaction rules, token patterns and the accepted
// log events.
type LogRedactionArbiter struct {
	cfg Config
	mu  sync.Mutex

	rules     map[string]Rule
	ruleOrder []string

	// patterns is kept sorted by Prefix length descending so that the longest
	// prefix wins at every scan position.
	patterns []TokenPattern

	events map[EventID]*Event
	order  []EventID
	nextID EventID

	fieldsRedacted int
	tokensRedacted int
	emittedCount   int
	rejectedCount  int
}

// NewLogRedactionArbiter builds an empty arbiter with the given bounds.
func NewLogRedactionArbiter(cfg Config) *LogRedactionArbiter {
	if cfg.Mask == "" {
		cfg.Mask = DefaultMask
	}
	return &LogRedactionArbiter{
		cfg:    cfg,
		rules:  make(map[string]Rule),
		events: make(map[EventID]*Event),
	}
}

// Config returns the normalized configuration.
func (a *LogRedactionArbiter) Config() Config {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg
}

// parseRulePath validates a dot-separated rule path and returns its segments.
// A single "*" matches exactly one layer; "**" is only legal as the final
// segment and matches zero or more remaining layers.
func parseRulePath(path string) ([]string, error) {
	if strings.TrimSpace(path) == "" {
		return nil, ErrInvalidRule
	}
	segments := strings.Split(path, ".")
	for index, segment := range segments {
		if segment == "" || strings.TrimSpace(segment) == "" {
			return nil, ErrInvalidRule
		}
		switch segment {
		case "*":
			// One wildcard layer.
		case "**":
			if index != len(segments)-1 {
				return nil, ErrInvalidRule
			}
		default:
			if strings.ContainsRune(segment, '*') {
				return nil, ErrInvalidRule
			}
		}
	}
	return segments, nil
}

func validateRule(rule Rule) ([]string, error) {
	if strings.TrimSpace(rule.Name) == "" {
		return nil, ErrInvalidRule
	}
	return parseRulePath(rule.Path)
}

// rulePathMatches reports whether a concrete dotted key path is covered by a
// validated rule path. Matching depends only on the two paths.
func rulePathMatches(ruleSegments, fieldPath []string) bool {
	ruleIndex := 0
	for _, segment := range fieldPath {
		if ruleIndex >= len(ruleSegments) {
			return false
		}
		ruleSegment := ruleSegments[ruleIndex]
		if ruleSegment == "**" {
			// The trailing double star consumes this segment and every
			// segment that follows.
			return true
		}
		if ruleSegment != "*" && ruleSegment != segment {
			return false
		}
		ruleIndex++
	}
	if ruleIndex == len(ruleSegments) {
		return true
	}
	return ruleIndex == len(ruleSegments)-1 && ruleSegments[ruleIndex] == "**"
}

func (a *LogRedactionArbiter) pathIsRuleMatched(fieldPath []string) bool {
	for _, name := range a.ruleOrder {
		rule := a.rules[name]
		segments, err := parseRulePath(rule.Path)
		if err != nil {
			continue
		}
		if rulePathMatches(segments, fieldPath) {
			return true
		}
	}
	return false
}

func validateTokenPattern(pattern TokenPattern) error {
	if strings.TrimSpace(pattern.Prefix) == "" || pattern.MinLen < 4 {
		return ErrInvalidPattern
	}
	return nil
}

func sortTokenPatterns(patterns []TokenPattern) {
	sort.SliceStable(patterns, func(i, j int) bool {
		return len(patterns[i].Prefix) > len(patterns[j].Prefix)
	})
}

// isWordByte reports whether b belongs to the ASCII word character class
// [0-9A-Za-z_] used to extend a sensitive prefix fragment.
func isWordByte(b byte) bool {
	return b == '_' ||
		(b >= '0' && b <= '9') ||
		(b >= 'A' && b <= 'Z') ||
		(b >= 'a' && b <= 'z')
}

// scanTokenFragments replaces every sensitive fragment found in input. Each
// fragment is the registered prefix followed by a maximal run of word
// characters whose length is at least pattern.MinLen. Text before and after a
// fragment is preserved. Patterns are tried from the longest prefix to the
// shortest at every scan position.
func scanTokenFragments(input string, patterns []TokenPattern, mask string) (string, int) {
	var output strings.Builder
	output.Grow(len(input))
	replacements := 0

	for position := 0; position < len(input); {
		fragmentEnd := 0
		matched := false
		for _, pattern := range patterns {
			if !strings.HasPrefix(input[position:], pattern.Prefix) {
				continue
			}
			wordStart := position + len(pattern.Prefix)
			wordEnd := wordStart
			for wordEnd < len(input) && isWordByte(input[wordEnd]) {
				wordEnd++
			}
			if wordEnd-wordStart < pattern.MinLen {
				continue
			}
			output.WriteString(mask)
			replacements++
			fragmentEnd = wordEnd
			matched = true
			break
		}
		if matched {
			position = fragmentEnd
			continue
		}
		output.WriteByte(input[position])
		position++
	}
	return output.String(), replacements
}

// AddRule adds one redaction rule.
func (a *LogRedactionArbiter) AddRule(rule Rule) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if _, err := validateRule(rule); err != nil {
		return err
	}
	if _, exists := a.rules[rule.Name]; exists {
		return ErrRuleExists
	}
	a.rules[rule.Name] = rule
	a.ruleOrder = append(a.ruleOrder, rule.Name)
	return nil
}

// AddRuleSet adds a batch of rules atomically: either every rule is accepted
// or none is.
func (a *LogRedactionArbiter) AddRuleSet(rules []Rule) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	// Validate the whole batch against existing names and inside the batch
	// before touching the stored rule set.
	pending := make(map[string]Rule, len(rules))
	for _, rule := range rules {
		if _, err := validateRule(rule); err != nil {
			return err
		}
		if _, exists := a.rules[rule.Name]; exists {
			return ErrRuleExists
		}
		if _, duplicate := pending[rule.Name]; duplicate {
			return ErrRuleExists
		}
		pending[rule.Name] = rule
	}

	for _, rule := range rules {
		a.rules[rule.Name] = rule
		a.ruleOrder = append(a.ruleOrder, rule.Name)
	}
	return nil
}

// RemoveRule removes one rule by name.
func (a *LogRedactionArbiter) RemoveRule(name string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if _, exists := a.rules[name]; !exists {
		return ErrRuleNotFound
	}
	delete(a.rules, name)
	for index, ruleName := range a.ruleOrder {
		if ruleName == name {
			a.ruleOrder = append(a.ruleOrder[:index], a.ruleOrder[index+1:]...)
			break
		}
	}
	return nil
}

// RegisterTokenPattern registers one sensitive prefix.
func (a *LogRedactionArbiter) RegisterTokenPattern(pattern TokenPattern) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if err := validateTokenPattern(pattern); err != nil {
		return err
	}
	for _, existing := range a.patterns {
		if existing.Prefix == pattern.Prefix {
			return ErrPatternExists
		}
	}
	a.patterns = append(a.patterns, pattern)
	sortTokenPatterns(a.patterns)
	return nil
}

// redactEventFields validates and redacts a top-level event field map into a
// brand-new tree. The original map is never mutated and only the redacted
// tree is returned.
func (a *LogRedactionArbiter) redactEventFields(fields map[string]any) (map[string]any, int, int, error) {
	result := make(map[string]any, len(fields))
	fieldHits := 0
	tokenHits := 0

	keys := make([]string, 0, len(fields))
	for key := range fields {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	for _, key := range keys {
		value, fieldHit, tokenHit, err := a.redactValue(fields[key], []string{key}, 1)
		if err != nil {
			return nil, 0, 0, err
		}
		result[key] = value
		fieldHits += fieldHit
		tokenHits += tokenHit
	}
	return result, fieldHits, tokenHits, nil
}

// redactValue walks one value at the given dotted key path. depth is the
// number of map-key layers from the root (top-level fields are layer one).
// Slices are traversed element by element while keeping the enclosing field
// path; nested maps inside slices extend the path with their keys.
func (a *LogRedactionArbiter) redactValue(value any, fieldPath []string, depth int) (any, int, int, error) {
	if a.cfg.MaxDepth > 0 && depth > a.cfg.MaxDepth {
		return nil, 0, 0, ErrDepthExceeded
	}

	switch typed := value.(type) {
	case nil:
		return nil, 0, 0, nil
	case string:
		if a.pathIsRuleMatched(fieldPath) {
			return a.cfg.Mask, 1, 0, nil
		}
		redacted, hits := scanTokenFragments(typed, a.patterns, a.cfg.Mask)
		return redacted, 0, hits, nil
	case bool:
		return typed, 0, 0, nil
	case int:
		return typed, 0, 0, nil
	case int8:
		return typed, 0, 0, nil
	case int16:
		return typed, 0, 0, nil
	case int32:
		return typed, 0, 0, nil
	case int64:
		return typed, 0, 0, nil
	case uint:
		return typed, 0, 0, nil
	case uint8:
		return typed, 0, 0, nil
	case uint16:
		return typed, 0, 0, nil
	case uint32:
		return typed, 0, 0, nil
	case uint64:
		return typed, 0, 0, nil
	case float32:
		return typed, 0, 0, nil
	case float64:
		return typed, 0, 0, nil
	case map[string]any:
		result := make(map[string]any, len(typed))
		fieldHits := 0
		tokenHits := 0

		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)

		for _, key := range keys {
			childPath := make([]string, len(fieldPath)+1)
			copy(childPath, fieldPath)
			childPath[len(fieldPath)] = key

			child, fieldHit, tokenHit, err := a.redactValue(typed[key], childPath, depth+1)
			if err != nil {
				return nil, 0, 0, err
			}
			result[key] = child
			fieldHits += fieldHit
			tokenHits += tokenHit
		}
		return result, fieldHits, tokenHits, nil
	case []any:
		result := make([]any, len(typed))
		fieldHits := 0
		tokenHits := 0
		for index, element := range typed {
			child, fieldHit, tokenHit, err := a.redactValue(element, fieldPath, depth)
			if err != nil {
				return nil, 0, 0, err
			}
			result[index] = child
			fieldHits += fieldHit
			tokenHits += tokenHit
		}
		return result, fieldHits, tokenHits, nil
	default:
		return nil, 0, 0, ErrUnsupportedValue
	}
}

// cloneAny returns a deep copy of a stored redacted value tree.
func cloneAny(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		result := make(map[string]any, len(typed))
		for key, element := range typed {
			result[key] = cloneAny(element)
		}
		return result
	case []any:
		result := make([]any, len(typed))
		for index, element := range typed {
			result[index] = cloneAny(element)
		}
		return result
	default:
		return value
	}
}

func cloneEvent(event *Event) Event {
	fields, _ := cloneAny(event.Fields).(map[string]any)
	return Event{
		ID:     event.ID,
		Kind:   event.Kind,
		Fields: fields,
		State:  event.State,
	}
}

// Submit validates and redacts one event, then stores only the redacted copy.
// Validation, redaction and insertion happen as one atomic step: the fresh
// redacted tree is fully built before any state is touched.
func (a *LogRedactionArbiter) Submit(kind string, fields map[string]any) (Event, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if strings.TrimSpace(kind) == "" || len(fields) == 0 {
		a.rejectedCount++
		return Event{}, ErrInvalidEvent
	}
	if a.cfg.MaxEvents > 0 && len(a.order) >= a.cfg.MaxEvents {
		a.rejectedCount++
		return Event{}, ErrEventBudget
	}

	redacted, fieldHits, tokenHits, err := a.redactEventFields(fields)
	if err != nil {
		a.rejectedCount++
		return Event{}, err
	}

	a.nextID++
	eventID := a.nextID
	stored := &Event{
		ID:     eventID,
		Kind:   kind,
		Fields: redacted,
		State:  StateRedacted,
	}
	a.events[eventID] = stored
	a.order = append(a.order, eventID)
	a.fieldsRedacted += fieldHits
	a.tokensRedacted += tokenHits

	return cloneEvent(stored), nil
}

// Emit renders one stored event as canonical JSON and marks it as emitted.
// Repeated calls return byte-identical output and count the emission once.
func (a *LogRedactionArbiter) Emit(id EventID) ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	event, exists := a.events[id]
	if !exists {
		return nil, ErrEventNotFound
	}
	if event.State == StateRedacted {
		event.State = StateEmitted
		a.emittedCount++
	}
	data, err := json.Marshal(event)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Inspect returns a deep copy of one stored event.
func (a *LogRedactionArbiter) Inspect(id EventID) (Event, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	event, exists := a.events[id]
	if !exists {
		return Event{}, false
	}
	return cloneEvent(event), true
}

// Pending returns the identifiers of events that have not been emitted yet,
// in submission order.
func (a *LogRedactionArbiter) Pending() []EventID {
	a.mu.Lock()
	defer a.mu.Unlock()

	pending := make([]EventID, 0, len(a.order))
	for _, id := range a.order {
		if a.events[id].State != StateEmitted {
			pending = append(pending, id)
		}
	}
	return pending
}

// Stats reports accepted, emitted and redacted counters.
func (a *LogRedactionArbiter) Stats() RedactionStats {
	a.mu.Lock()
	defer a.mu.Unlock()

	return RedactionStats{
		Events:   len(a.order),
		Emitted:  a.emittedCount,
		Rules:    len(a.rules),
		Patterns: len(a.patterns),
		Fields:   a.fieldsRedacted,
		Tokens:   a.tokensRedacted,
		Rejected: a.rejectedCount,
	}
}

// snapshotNode is a type-preserving JSON encoding of an accepted value tree.
// Plain JSON numbers would otherwise collapse integers into float64.
type snapshotNode struct {
	Kind string                   `json:"k"`
	Text string                   `json:"s,omitempty"`
	Bool bool                     `json:"b,omitempty"`
	Map  map[string]*snapshotNode `json:"m,omitempty"`
	List []*snapshotNode          `json:"l,omitempty"`
}

type snapshotEvent struct {
	ID     EventID       `json:"id"`
	Kind   string        `json:"kind"`
	State  EventState    `json:"state"`
	Fields *snapshotNode `json:"fields"`
}

type snapshotFile struct {
	Format   string          `json:"format"`
	Version  int             `json:"version"`
	Config   Config          `json:"config"`
	Rules    []Rule          `json:"rules"`
	Patterns []TokenPattern  `json:"patterns"`
	NextID   EventID         `json:"next_id"`
	Stats    RedactionStats  `json:"stats"`
	Events   []snapshotEvent `json:"events"`
}

func encodeSnapshotNode(value any) (*snapshotNode, error) {
	switch typed := value.(type) {
	case nil:
		return &snapshotNode{Kind: "n"}, nil
	case string:
		return &snapshotNode{Kind: "s", Text: typed}, nil
	case bool:
		return &snapshotNode{Kind: "b", Bool: typed}, nil
	case int:
		return &snapshotNode{Kind: "i", Text: strconv.FormatInt(int64(typed), 10)}, nil
	case int8:
		return &snapshotNode{Kind: "i", Text: strconv.FormatInt(int64(typed), 10)}, nil
	case int16:
		return &snapshotNode{Kind: "i", Text: strconv.FormatInt(int64(typed), 10)}, nil
	case int32:
		return &snapshotNode{Kind: "i", Text: strconv.FormatInt(int64(typed), 10)}, nil
	case int64:
		return &snapshotNode{Kind: "i", Text: strconv.FormatInt(typed, 10)}, nil
	case uint:
		return &snapshotNode{Kind: "u", Text: strconv.FormatUint(uint64(typed), 10)}, nil
	case uint8:
		return &snapshotNode{Kind: "u", Text: strconv.FormatUint(uint64(typed), 10)}, nil
	case uint16:
		return &snapshotNode{Kind: "u", Text: strconv.FormatUint(uint64(typed), 10)}, nil
	case uint32:
		return &snapshotNode{Kind: "u", Text: strconv.FormatUint(uint64(typed), 10)}, nil
	case uint64:
		return &snapshotNode{Kind: "u", Text: strconv.FormatUint(typed, 10)}, nil
	case float32:
		return &snapshotNode{Kind: "f", Text: strconv.FormatFloat(float64(typed), 'g', -1, 64)}, nil
	case float64:
		return &snapshotNode{Kind: "f", Text: strconv.FormatFloat(typed, 'g', -1, 64)}, nil
	case map[string]any:
		node := &snapshotNode{Kind: "m", Map: make(map[string]*snapshotNode, len(typed))}
		for key, element := range typed {
			child, err := encodeSnapshotNode(element)
			if err != nil {
				return nil, err
			}
			node.Map[key] = child
		}
		return node, nil
	case []any:
		node := &snapshotNode{Kind: "l", List: make([]*snapshotNode, len(typed))}
		for index, element := range typed {
			child, err := encodeSnapshotNode(element)
			if err != nil {
				return nil, err
			}
			node.List[index] = child
		}
		return node, nil
	default:
		return nil, errors.New("unsupported snapshot value type")
	}
}

func decodeSnapshotNode(node *snapshotNode) (any, error) {
	if node == nil {
		return nil, errors.New("missing snapshot node")
	}
	switch node.Kind {
	case "n":
		return nil, nil
	case "s":
		return node.Text, nil
	case "b":
		return node.Bool, nil
	case "i":
		number, err := strconv.ParseInt(node.Text, 10, 64)
		if err != nil {
			return nil, err
		}
		return int(number), nil
	case "u":
		number, err := strconv.ParseUint(node.Text, 10, 64)
		if err != nil {
			return nil, err
		}
		return uint(number), nil
	case "f":
		return strconv.ParseFloat(node.Text, 64)
	case "m":
		result := make(map[string]any, len(node.Map))
		for key, child := range node.Map {
			value, err := decodeSnapshotNode(child)
			if err != nil {
				return nil, err
			}
			result[key] = value
		}
		return result, nil
	case "l":
		result := make([]any, len(node.List))
		for index, child := range node.List {
			value, err := decodeSnapshotNode(child)
			if err != nil {
				return nil, err
			}
			result[index] = value
		}
		return result, nil
	default:
		return nil, errors.New("unknown snapshot node kind")
	}
}

// Snapshot exports configuration, rules, patterns, events, states and
// counters. Only redacted event content is serialized.
func (a *LogRedactionArbiter) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	snapshot := snapshotFile{
		Format:   snapshotFormat,
		Version:  snapshotVersion,
		Config:   a.cfg,
		Rules:    make([]Rule, 0, len(a.ruleOrder)),
		Patterns: append([]TokenPattern(nil), a.patterns...),
		NextID:   a.nextID,
		Stats: RedactionStats{
			Events:   len(a.order),
			Emitted:  a.emittedCount,
			Rules:    len(a.rules),
			Patterns: len(a.patterns),
			Fields:   a.fieldsRedacted,
			Tokens:   a.tokensRedacted,
			Rejected: a.rejectedCount,
		},
		Events: make([]snapshotEvent, 0, len(a.order)),
	}

	for _, name := range a.ruleOrder {
		snapshot.Rules = append(snapshot.Rules, a.rules[name])
	}
	for _, id := range a.order {
		event := a.events[id]
		fieldsNode, err := encodeSnapshotNode(event.Fields)
		if err != nil {
			return nil, err
		}
		snapshot.Events = append(snapshot.Events, snapshotEvent{
			ID:     event.ID,
			Kind:   event.Kind,
			State:  event.State,
			Fields: fieldsNode,
		})
	}
	return json.Marshal(snapshot)
}

// Restore replaces the whole arbiter state from a snapshot. Every byte is
// validated before the current state is touched, so an empty or
// unrecognizable payload leaves the arbiter unchanged.
func (a *LogRedactionArbiter) Restore(data []byte) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if len(bytes.TrimSpace(data)) == 0 {
		return ErrBadSnapshot
	}

	var snapshot snapshotFile
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Format != snapshotFormat || snapshot.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	newRules := make(map[string]Rule, len(snapshot.Rules))
	newRuleOrder := make([]string, 0, len(snapshot.Rules))
	for _, rule := range snapshot.Rules {
		if _, err := validateRule(rule); err != nil {
			return ErrBadSnapshot
		}
		if _, duplicate := newRules[rule.Name]; duplicate {
			return ErrBadSnapshot
		}
		newRules[rule.Name] = rule
		newRuleOrder = append(newRuleOrder, rule.Name)
	}

	newPatterns := make([]TokenPattern, 0, len(snapshot.Patterns))
	patternPrefixes := make(map[string]struct{}, len(snapshot.Patterns))
	for _, pattern := range snapshot.Patterns {
		if err := validateTokenPattern(pattern); err != nil {
			return ErrBadSnapshot
		}
		if _, duplicate := patternPrefixes[pattern.Prefix]; duplicate {
			return ErrBadSnapshot
		}
		patternPrefixes[pattern.Prefix] = struct{}{}
		newPatterns = append(newPatterns, pattern)
	}
	sortTokenPatterns(newPatterns)

	newEvents := make(map[EventID]*Event, len(snapshot.Events))
	newOrder := make([]EventID, 0, len(snapshot.Events))
	emittedEvents := 0
	maxEventID := EventID(0)
	for _, stored := range snapshot.Events {
		if stored.Fields == nil || strings.TrimSpace(stored.Kind) == "" || stored.ID <= 0 {
			return ErrBadSnapshot
		}
		fieldsValue, err := decodeSnapshotNode(stored.Fields)
		if err != nil {
			return ErrBadSnapshot
		}
		fields, ok := fieldsValue.(map[string]any)
		if !ok || len(fields) == 0 {
			return ErrBadSnapshot
		}
		if stored.State != StateRaw && stored.State != StateRedacted && stored.State != StateEmitted {
			return ErrBadSnapshot
		}
		if _, duplicate := newEvents[stored.ID]; duplicate {
			return ErrBadSnapshot
		}
		newEvents[stored.ID] = &Event{
			ID:     stored.ID,
			Kind:   stored.Kind,
			Fields: fields,
			State:  stored.State,
		}
		newOrder = append(newOrder, stored.ID)
		if stored.State == StateEmitted {
			emittedEvents++
		}
		if stored.ID > maxEventID {
			maxEventID = stored.ID
		}
	}

	if snapshot.Stats.Events != len(newOrder) ||
		snapshot.Stats.Rules != len(newRules) ||
		snapshot.Stats.Patterns != len(newPatterns) ||
		snapshot.Stats.Emitted != emittedEvents {
		return ErrBadSnapshot
	}

	nextID := snapshot.NextID
	if nextID < maxEventID {
		nextID = maxEventID
	}

	// All validation succeeded: swap the entire state atomically.
	a.cfg = snapshot.Config
	if a.cfg.Mask == "" {
		a.cfg.Mask = DefaultMask
	}
	a.rules = newRules
	a.ruleOrder = newRuleOrder
	a.patterns = newPatterns
	a.events = newEvents
	a.order = newOrder
	a.nextID = nextID
	a.emittedCount = snapshot.Stats.Emitted
	a.fieldsRedacted = snapshot.Stats.Fields
	a.tokensRedacted = snapshot.Stats.Tokens
	a.rejectedCount = snapshot.Stats.Rejected
	return nil
}
