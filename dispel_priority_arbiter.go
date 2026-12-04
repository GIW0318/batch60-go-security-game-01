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

// Errors reported while applying, dispelling and expiring status effects.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrTargetNotFound = errors.New("target not found")
	ErrEffectBudget   = errors.New("active effect budget exhausted")
	ErrBadSnapshot    = errors.New("malformed effect snapshot")
)

// EffectConfig carries the bound on active effects kept for one target. A
// non-positive value means no bound.
type EffectConfig struct {
	MaxEffectsPerUnit int
}

// EffectState is the life state of one applied effect.
type EffectState int

// Effect states from active to closed.
const (
	EffectActive EffectState = iota
	EffectDispelled
	EffectExpired
)

// Effect is one status effect applied to one target.
type Effect struct {
	ID         int64
	TargetID   string
	Kind       string
	Priority   int
	Protected  bool
	Remaining  int
	AppliedSeq int64
	State      EffectState
}

// DispelStats reports the current occupancy of the arbiter.
type DispelStats struct {
	Units     int
	Active    int
	Dispelled int
	Expired   int
}

// DispelPriorityArbiter owns the effect stack of every target.
type DispelPriorityArbiter struct {
	cfg EffectConfig

	mu sync.Mutex

	idWatermark  int64
	seqWatermark int64
	effects      map[int64]*Effect
	targets      map[string]*targetEffects
}

type targetEffects struct {
	active []*Effect
}

const snapshotVersion = "dispel-priority-arbiter-v1"

type snapshotDocument struct {
	Version      string       `json:"version"`
	Config       EffectConfig `json:"config"`
	IDWatermark  int64        `json:"id_watermark"`
	SeqWatermark int64        `json:"seq_watermark"`
	Effects      []Effect     `json:"effects"`
}

// NewDispelPriorityArbiter builds an empty arbiter with the given bound.
func NewDispelPriorityArbiter(cfg EffectConfig) *DispelPriorityArbiter {
	return &DispelPriorityArbiter{
		cfg:     cfg,
		effects: make(map[int64]*Effect),
		targets: make(map[string]*targetEffects),
	}
}

// Config returns the limit the arbiter was built with.
func (a *DispelPriorityArbiter) Config() EffectConfig {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg
}

// Apply adds one effect to one target and returns it.
func (a *DispelPriorityArbiter) Apply(targetID, kind string, priority int, protected bool, duration int) (Effect, error) {
	if strings.TrimSpace(targetID) == "" || strings.TrimSpace(kind) == "" || priority < 0 || duration <= 0 {
		return Effect{}, ErrInvalidRequest
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	a.ensureState()
	target := a.targets[targetID]
	if target == nil {
		target = &targetEffects{}
	}
	if a.cfg.MaxEffectsPerUnit > 0 && len(target.active) >= a.cfg.MaxEffectsPerUnit {
		return Effect{}, ErrEffectBudget
	}

	a.idWatermark++
	a.seqWatermark++
	effect := &Effect{
		ID:         a.idWatermark,
		TargetID:   targetID,
		Kind:       kind,
		Priority:   priority,
		Protected:  protected,
		Remaining:  duration,
		AppliedSeq: a.seqWatermark,
		State:      EffectActive,
	}

	a.effects[effect.ID] = effect
	target.active = append(target.active, effect)
	a.targets[targetID] = target
	return *effect, nil
}

// Dispel removes up to count active effects with priority at or below the
// given bound, highest priority first.
func (a *DispelPriorityArbiter) Dispel(targetID string, upToPriority, count int) ([]Effect, error) {
	if upToPriority < 0 || count <= 0 {
		return nil, ErrInvalidRequest
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	a.ensureState()
	target, ok := a.targets[targetID]
	if !ok {
		return nil, ErrTargetNotFound
	}

	candidates := make([]*Effect, 0, len(target.active))
	for _, effect := range target.active {
		if effect.State == EffectActive && !effect.Protected && effect.Priority <= upToPriority {
			candidates = append(candidates, effect)
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].Priority != candidates[j].Priority {
			return candidates[i].Priority > candidates[j].Priority
		}
		return candidates[i].AppliedSeq < candidates[j].AppliedSeq
	})
	if count < len(candidates) {
		candidates = candidates[:count]
	}

	if len(candidates) == 0 {
		return []Effect{}, nil
	}

	dispelled := make([]Effect, 0, len(candidates))
	removed := make(map[int64]struct{}, len(candidates))
	for _, effect := range candidates {
		effect.State = EffectDispelled
		dispelled = append(dispelled, *effect)
		removed[effect.ID] = struct{}{}
	}
	target.active = filterActive(target.active, removed)
	return dispelled, nil
}

// Expire advances every active effect of one target by the given number of
// frames and returns the effects that reached zero.
func (a *DispelPriorityArbiter) Expire(targetID string, ticks int) ([]Effect, error) {
	if ticks <= 0 {
		return nil, ErrInvalidRequest
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	a.ensureState()
	target, ok := a.targets[targetID]
	if !ok {
		return nil, ErrTargetNotFound
	}

	expired := make([]Effect, 0, len(target.active))
	kept := make([]*Effect, 0, len(target.active))
	for _, effect := range target.active {
		if effect.State != EffectActive {
			continue
		}
		if effect.Remaining <= ticks {
			effect.Remaining = 0
			effect.State = EffectExpired
			expired = append(expired, *effect)
			continue
		}
		effect.Remaining -= ticks
		kept = append(kept, effect)
	}
	target.active = kept

	sort.Slice(expired, func(i, j int) bool {
		return expired[i].AppliedSeq < expired[j].AppliedSeq
	})
	return expired, nil
}

// Lookup returns one effect including dispelled and expired ones.
func (a *DispelPriorityArbiter) Lookup(effectID int64) (Effect, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.ensureState()
	effect, ok := a.effects[effectID]
	if !ok {
		return Effect{}, false
	}
	return *effect, true
}

// Active returns the active effects of one target ordered by application
// sequence.
func (a *DispelPriorityArbiter) Active(targetID string) []Effect {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.ensureState()
	target := a.targets[targetID]
	if target == nil {
		return nil
	}
	active := make([]Effect, 0, len(target.active))
	for _, effect := range target.active {
		if effect.State == EffectActive {
			active = append(active, *effect)
		}
	}
	sort.Slice(active, func(i, j int) bool {
		return active[i].AppliedSeq < active[j].AppliedSeq
	})
	return active
}

// EffectCount returns the number of active effects of one target.
func (a *DispelPriorityArbiter) EffectCount(targetID string) int {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.ensureState()
	target := a.targets[targetID]
	if target == nil {
		return 0
	}
	count := 0
	for _, effect := range target.active {
		if effect.State == EffectActive {
			count++
		}
	}
	return count
}

// Stats reports targets with effects, active effects, dispelled effects and
// expired effects.
func (a *DispelPriorityArbiter) Stats() DispelStats {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.ensureState()
	stats := DispelStats{Units: len(a.targets)}
	for _, effect := range a.effects {
		switch effect.State {
		case EffectActive:
			stats.Active++
		case EffectDispelled:
			stats.Dispelled++
		case EffectExpired:
			stats.Expired++
		}
	}
	return stats
}

// Snapshot exports effects and their identifiers.
func (a *DispelPriorityArbiter) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.ensureState()
	effects := make([]Effect, 0, len(a.effects))
	for _, effect := range a.effects {
		effects = append(effects, *effect)
	}
	sort.Slice(effects, func(i, j int) bool {
		return effects[i].AppliedSeq < effects[j].AppliedSeq
	})

	document := snapshotDocument{
		Version:      snapshotVersion,
		Config:       a.cfg,
		IDWatermark:  a.idWatermark,
		SeqWatermark: a.seqWatermark,
		Effects:      effects,
	}
	data, err := json.Marshal(document)
	if err != nil {
		return nil, fmt.Errorf("snapshot effect state: %w", err)
	}
	return data, nil
}

// Restore replaces the whole arbiter state from a snapshot.
func (a *DispelPriorityArbiter) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var document snapshotDocument
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&document); err != nil {
		return ErrBadSnapshot
	}
	if err := ensureDecoderEOF(decoder); err != nil {
		return ErrBadSnapshot
	}
	if document.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	restored, err := buildRestoredState(document)
	if err != nil {
		return ErrBadSnapshot
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	a.cfg = document.Config
	a.idWatermark = document.IDWatermark
	a.seqWatermark = document.SeqWatermark
	a.effects = restored.effects
	a.targets = restored.targets
	return nil
}

func (a *DispelPriorityArbiter) ensureState() {
	if a.effects == nil {
		a.effects = make(map[int64]*Effect)
	}
	if a.targets == nil {
		a.targets = make(map[string]*targetEffects)
	}
}

func filterActive(effects []*Effect, removed map[int64]struct{}) []*Effect {
	kept := make([]*Effect, 0, len(effects))
	for _, effect := range effects {
		if effect.State != EffectActive {
			continue
		}
		if _, ok := removed[effect.ID]; ok {
			continue
		}
		kept = append(kept, effect)
	}
	return kept
}

func ensureDecoderEOF(decoder *json.Decoder) error {
	var extra any
	err := decoder.Decode(&extra)
	if errors.Is(err, io.EOF) {
		return nil
	}
	if err == nil {
		return errors.New("multiple values")
	}
	return err
}

func buildRestoredState(document snapshotDocument) (*DispelPriorityArbiter, error) {
	state := &DispelPriorityArbiter{
		effects: make(map[int64]*Effect, len(document.Effects)),
		targets: make(map[string]*targetEffects),
	}

	seenIDs := make(map[int64]struct{}, len(document.Effects))
	seenSeqs := make(map[int64]struct{}, len(document.Effects))
	var maxID, maxSeq int64
	for index := range document.Effects {
		effect := document.Effects[index]
		if effect.ID <= 0 || effect.AppliedSeq <= 0 {
			return nil, ErrBadSnapshot
		}
		if strings.TrimSpace(effect.TargetID) == "" || strings.TrimSpace(effect.Kind) == "" || effect.Priority < 0 || effect.Remaining < 0 {
			return nil, ErrBadSnapshot
		}
		switch effect.State {
		case EffectActive:
			if effect.Remaining == 0 {
				return nil, ErrBadSnapshot
			}
		case EffectDispelled:
		case EffectExpired:
			if effect.Remaining != 0 {
				return nil, ErrBadSnapshot
			}
		default:
			return nil, ErrBadSnapshot
		}
		if _, ok := seenIDs[effect.ID]; ok {
			return nil, ErrBadSnapshot
		}
		if _, ok := seenSeqs[effect.AppliedSeq]; ok {
			return nil, ErrBadSnapshot
		}
		seenIDs[effect.ID] = struct{}{}
		seenSeqs[effect.AppliedSeq] = struct{}{}
		if effect.ID > maxID {
			maxID = effect.ID
		}
		if effect.AppliedSeq > maxSeq {
			maxSeq = effect.AppliedSeq
		}
	}
	if document.IDWatermark < maxID || document.SeqWatermark < maxSeq {
		return nil, ErrBadSnapshot
	}

	sortedEffects := append([]Effect(nil), document.Effects...)
	sort.Slice(sortedEffects, func(i, j int) bool {
		return sortedEffects[i].AppliedSeq < sortedEffects[j].AppliedSeq
	})
	for index := range sortedEffects {
		effect := sortedEffects[index]
		stored := effect
		state.effects[stored.ID] = &stored
		target := state.targets[stored.TargetID]
		if target == nil {
			target = &targetEffects{}
			state.targets[stored.TargetID] = target
		}
		if stored.State == EffectActive {
			target.active = append(target.active, &stored)
		}
	}

	state.idWatermark = document.IDWatermark
	state.seqWatermark = document.SeqWatermark
	state.cfg = document.Config
	return state, nil
}
