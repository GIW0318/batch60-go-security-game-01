package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Errors reported while binding and unbinding input combinations.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrBindingConflict = errors.New("combination already bound to another action")
	ErrBindingBudget   = errors.New("binding budget exhausted")
	ErrBindingNotFound = errors.New("binding not found")
	ErrBadSnapshot     = errors.New("malformed binding snapshot")
)

// ArbiterState is the state of the most recent binding operation.
type ArbiterState int

const (
	ArbiterIdle ArbiterState = iota
	ArbiterBound
	ArbiterConflicted
)

// BindingConfig carries the bound on distinct bound combinations.
type BindingConfig struct {
	MaxBindings int
}

// InputCombo identifies one input combination.
type InputCombo struct {
	Device    string
	Key       string
	Modifiers []string
}

// Binding is one combination mapped to one action identifier.
type Binding struct {
	Combo    InputCombo
	ActionID string
}

// BindingStats reports the current binding occupancy.
type BindingStats struct {
	Bindings  int
	Actions   int
	Conflicts int
	Resets    int
}

// InputBindingArbiter owns the combination-to-action mapping.
type InputBindingArbiter struct {
	cfg BindingConfig

	mu        sync.RWMutex
	bindings  map[comboKey]Binding
	state     ArbiterState
	conflicts int
	resets    int
}

// NewInputBindingArbiter builds an empty arbiter with the given limit.
func NewInputBindingArbiter(cfg BindingConfig) *InputBindingArbiter {
	return &InputBindingArbiter{
		cfg:      cfg,
		bindings: make(map[comboKey]Binding),
		state:    ArbiterIdle,
	}
}

// Config returns the limit the arbiter was built with.
func (a *InputBindingArbiter) Config() BindingConfig {
	return a.cfg
}

// Bind maps one input combination to one action identifier.
func (a *InputBindingArbiter) Bind(combo InputCombo, actionID string) error {
	key, normalized, ok := normalizeCombo(combo)
	actionID = strings.TrimSpace(actionID)
	if !ok || actionID == "" {
		return ErrInvalidRequest
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	if existing, found := a.bindings[key]; found {
		if existing.ActionID == actionID {
			a.state = ArbiterBound
			return nil
		}
		a.conflicts++
		a.state = ArbiterConflicted
		return ErrBindingConflict
	}

	if a.cfg.MaxBindings > 0 && len(a.bindings) >= a.cfg.MaxBindings {
		return ErrBindingBudget
	}

	a.bindings[key] = Binding{Combo: normalized, ActionID: actionID}
	a.state = ArbiterBound
	return nil
}

// Unbind removes one input combination.
func (a *InputBindingArbiter) Unbind(combo InputCombo) error {
	key, _, ok := normalizeCombo(combo)
	if !ok {
		return ErrInvalidRequest
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	if _, found := a.bindings[key]; !found {
		return ErrBindingNotFound
	}
	delete(a.bindings, key)
	return nil
}

// Resolve returns the action identifier bound to a combination.
func (a *InputBindingArbiter) Resolve(combo InputCombo) (string, bool) {
	key, _, ok := normalizeCombo(combo)
	if !ok {
		return "", false
	}

	a.mu.RLock()
	defer a.mu.RUnlock()

	binding, found := a.bindings[key]
	if !found {
		return "", false
	}
	return binding.ActionID, true
}

// Bindings returns every binding in stable order.
func (a *InputBindingArbiter) Bindings() []Binding {
	a.mu.RLock()
	defer a.mu.RUnlock()

	bindings := make([]Binding, 0, len(a.bindings))
	for _, binding := range a.bindings {
		bindings = append(bindings, cloneBinding(binding))
	}
	sort.SliceStable(bindings, func(i, j int) bool {
		return compareBindings(bindings[i], bindings[j]) < 0
	})
	return bindings
}

// Reset clears every binding and counts one reset.
func (a *InputBindingArbiter) Reset() error {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.bindings = make(map[comboKey]Binding)
	a.resets++
	a.state = ArbiterIdle
	return nil
}

// State returns the state of the most recent operation.
func (a *InputBindingArbiter) State() ArbiterState {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.state
}

// Stats reports binding, action, conflict and reset counters.
func (a *InputBindingArbiter) Stats() BindingStats {
	a.mu.RLock()
	defer a.mu.RUnlock()

	actions := make(map[string]struct{}, len(a.bindings))
	for _, binding := range a.bindings {
		actions[binding.ActionID] = struct{}{}
	}
	return BindingStats{
		Bindings:  len(a.bindings),
		Actions:   len(actions),
		Conflicts: a.conflicts,
		Resets:    a.resets,
	}
}

// Snapshot exports the arbiter state.
func (a *InputBindingArbiter) Snapshot() ([]byte, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	snapshot := bindingSnapshot{
		Version:   snapshotVersion,
		Bindings:  make([]Binding, 0, len(a.bindings)),
		State:     a.state,
		Conflicts: a.conflicts,
		Resets:    a.resets,
	}
	for _, binding := range a.bindings {
		snapshot.Bindings = append(snapshot.Bindings, cloneBinding(binding))
	}
	sort.SliceStable(snapshot.Bindings, func(i, j int) bool {
		return compareBindings(snapshot.Bindings[i], snapshot.Bindings[j]) < 0
	})

	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the arbiter state from a snapshot.
func (a *InputBindingArbiter) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snapshot bindingSnapshot
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&snapshot); err != nil {
		return ErrBadSnapshot
	}
	if err := ensureEOF(decoder); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Version != snapshotVersion ||
		snapshot.Bindings == nil ||
		!validState(snapshot.State) ||
		snapshot.Conflicts < 0 ||
		snapshot.Resets < 0 {
		return ErrBadSnapshot
	}

	restored := make(map[comboKey]Binding, len(snapshot.Bindings))
	for _, binding := range snapshot.Bindings {
		key, normalized, ok := normalizeCombo(binding.Combo)
		actionID := strings.TrimSpace(binding.ActionID)
		if !ok || actionID == "" {
			return ErrBadSnapshot
		}
		if _, duplicate := restored[key]; duplicate {
			return ErrBadSnapshot
		}
		restored[key] = Binding{Combo: normalized, ActionID: actionID}
	}
	if a.cfg.MaxBindings > 0 && len(restored) > a.cfg.MaxBindings {
		return ErrBadSnapshot
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	a.bindings = restored
	a.state = snapshot.State
	a.conflicts = snapshot.Conflicts
	a.resets = snapshot.Resets
	return nil
}

const snapshotVersion = 1

type comboKey struct {
	device    string
	key       string
	modifiers string
}

type bindingSnapshot struct {
	Version   int          `json:"version"`
	Bindings  []Binding    `json:"bindings"`
	State     ArbiterState `json:"state"`
	Conflicts int          `json:"conflicts"`
	Resets    int          `json:"resets"`
}

func normalizeCombo(combo InputCombo) (comboKey, InputCombo, bool) {
	device := strings.TrimSpace(combo.Device)
	key := strings.TrimSpace(combo.Key)
	if device == "" || key == "" {
		return comboKey{}, InputCombo{}, false
	}

	seen := make(map[string]struct{}, len(combo.Modifiers))
	modifiers := make([]string, 0, len(combo.Modifiers))
	for _, modifier := range combo.Modifiers {
		modifier = strings.TrimSpace(modifier)
		if modifier == "" {
			return comboKey{}, InputCombo{}, false
		}
		if _, duplicate := seen[modifier]; duplicate {
			continue
		}
		seen[modifier] = struct{}{}
		modifiers = append(modifiers, modifier)
	}
	sort.Strings(modifiers)

	return comboKey{
			device:    device,
			key:       key,
			modifiers: encodeModifiers(modifiers),
		}, InputCombo{
			Device:    device,
			Key:       key,
			Modifiers: modifiers,
		}, true
}

func encodeModifiers(modifiers []string) string {
	var builder strings.Builder
	for _, modifier := range modifiers {
		builder.WriteString(strconv.Itoa(len(modifier)))
		builder.WriteByte(':')
		builder.WriteString(modifier)
	}
	return builder.String()
}

func cloneBinding(binding Binding) Binding {
	return Binding{
		Combo: InputCombo{
			Device:    binding.Combo.Device,
			Key:       binding.Combo.Key,
			Modifiers: append([]string(nil), binding.Combo.Modifiers...),
		},
		ActionID: binding.ActionID,
	}
}

func compareBindings(left, right Binding) int {
	if difference := strings.Compare(left.Combo.Device, right.Combo.Device); difference != 0 {
		return difference
	}
	if difference := strings.Compare(left.Combo.Key, right.Combo.Key); difference != 0 {
		return difference
	}
	if difference := compareModifiers(left.Combo.Modifiers, right.Combo.Modifiers); difference != 0 {
		return difference
	}
	return strings.Compare(left.ActionID, right.ActionID)
}

func compareModifiers(left, right []string) int {
	limit := len(left)
	if len(right) < limit {
		limit = len(right)
	}
	for index := 0; index < limit; index++ {
		if difference := strings.Compare(left[index], right[index]); difference != 0 {
			return difference
		}
	}
	switch {
	case len(left) < len(right):
		return -1
	case len(left) > len(right):
		return 1
	default:
		return 0
	}
}

func validState(state ArbiterState) bool {
	switch state {
	case ArbiterIdle, ArbiterBound, ArbiterConflicted:
		return true
	default:
		return false
	}
}

func ensureEOF(decoder *json.Decoder) error {
	var extra any
	if err := decoder.Decode(&extra); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return err
	}
	return fmt.Errorf("unexpected trailing snapshot data")
}
