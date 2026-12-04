package task

import (
	"encoding/json"
	"errors"
	"sort"
	"sync"
)

// Errors reported while building and processing the post effect chain.
var (
	ErrInvalidConfig  = errors.New("invalid chain config")
	ErrInvalidEffect  = errors.New("invalid post effect")
	ErrEffectExists   = errors.New("post effect already exists")
	ErrEffectNotFound = errors.New("post effect not found")
	ErrEffectBudget   = errors.New("post effect budget exhausted")
	ErrBadParam       = errors.New("invalid post effect parameter")
	ErrFrameOrder     = errors.New("frame order violated")
	ErrBadInput       = errors.New("invalid frame input")
	ErrBadSnapshot    = errors.New("malformed post effect snapshot")
)

const (
	snapshotMagic   = "gsb/batch60-go-game-render-07/post-effect-chain"
	snapshotVersion = 1
)

// ChainConfig carries the maximum number of effects kept in one chain.
type ChainConfig struct {
	MaxEffects int
}

// EffectKind selects the deterministic luminance transform of one effect.
type EffectKind int

// Supported post effect kinds.
const (
	EffectBrightness EffectKind = iota + 1
	EffectContrast
	EffectInvert
	EffectScale
)

// EffectState is the state of one effect after the most recent frame.
type EffectState int

// Post effect states.
const (
	EffectPending EffectState = iota + 1
	EffectApplied
	EffectBypassed
)

// EffectView is a stable copy of one registered effect.
type EffectView struct {
	EffectID string
	Kind     EffectKind
	Order    int
	Param    int
	Enabled  bool
	State    EffectState
	Applied  int64
}

// FrameResult is the outcome of one processed frame.
type FrameResult struct {
	FrameID  int64
	Input    int
	Output   int
	Applied  []string
	Bypassed []string
}

// ChainStats reports effect occupancy and frame counters.
type ChainStats struct {
	Effects        int
	Enabled        int
	Bypassed       int
	Frames         int64
	RejectedFrames int64
}

type effect struct {
	id      string
	kind    EffectKind
	order   int
	param   int
	enabled bool
	state   EffectState
	applied int64
	workBuf []int
}

type snapshotEffect struct {
	ID      string      `json:"id"`
	Kind    EffectKind  `json:"kind"`
	Order   int         `json:"order"`
	Param   int         `json:"param"`
	Enabled bool        `json:"enabled"`
	State   EffectState `json:"state"`
	Applied int64       `json:"applied"`
}

type snapshotData struct {
	Magic              string           `json:"magic"`
	Version            int              `json:"version"`
	MaxEffects         int              `json:"max_effects"`
	LastFrameID        int64            `json:"last_frame_id"`
	FrameCount         int64            `json:"frame_count"`
	RejectedFrameCount int64            `json:"rejected_frame_count"`
	Effects            []snapshotEffect `json:"effects"`
	LastFrame          *FrameResult     `json:"last_frame,omitempty"`
}

// PostEffectChain owns registered effects, their order, parameters, bypass
// flags and the retained result of the most recent frame.
type PostEffectChain struct {
	cfg                ChainConfig
	mu                 sync.Mutex
	effects            map[string]*effect
	lastFrameID        int64
	hasLastFrame       bool
	frameCount         int64
	rejectedFrameCount int64
	lastResult         *FrameResult
}

// NewPostEffectChain validates the configuration and builds an empty chain.
func NewPostEffectChain(cfg ChainConfig) (*PostEffectChain, error) {
	if cfg.MaxEffects <= 0 {
		return nil, ErrInvalidConfig
	}

	return &PostEffectChain{
		cfg:     cfg,
		effects: make(map[string]*effect),
	}, nil
}

// Config returns the limits the chain was built with.
func (c *PostEffectChain) Config() ChainConfig {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cfg
}

// AddEffect registers one effect with its order and initial parameter.
func (c *PostEffectChain) AddEffect(effectID string, kind EffectKind, order, param int) error {
	if effectID == "" || !validEffectKind(kind) || order <= 0 {
		return ErrInvalidEffect
	}
	if !validEffectParam(kind, param) {
		return ErrBadParam
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if _, exists := c.effects[effectID]; exists {
		return ErrEffectExists
	}
	if len(c.effects) >= c.cfg.MaxEffects {
		return ErrEffectBudget
	}

	c.effects[effectID] = &effect{
		id:      effectID,
		kind:    kind,
		order:   order,
		param:   param,
		enabled: true,
		state:   EffectPending,
	}
	return nil
}

// RemoveEffect removes one effect and its retained state.
func (c *PostEffectChain) RemoveEffect(effectID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	entry, ok := c.effects[effectID]
	if !ok {
		return ErrEffectNotFound
	}
	entry.workBuf = nil
	delete(c.effects, effectID)
	return nil
}

// SetParam replaces the parameter of one registered effect.
func (c *PostEffectChain) SetParam(effectID string, param int) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	entry, ok := c.effects[effectID]
	if !ok {
		return ErrEffectNotFound
	}
	if !validEffectParam(entry.kind, param) {
		return ErrBadParam
	}

	entry.param = param
	return nil
}

// SetEnabled enables or bypasses one registered effect.
func (c *PostEffectChain) SetEnabled(effectID string, enabled bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	entry, ok := c.effects[effectID]
	if !ok {
		return ErrEffectNotFound
	}

	entry.enabled = enabled
	entry.workBuf = nil
	if enabled {
		entry.state = EffectPending
	} else {
		entry.state = EffectBypassed
	}
	return nil
}

// Reorder replaces the order value used by subsequent frames.
func (c *PostEffectChain) Reorder(effectID string, order int) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	entry, ok := c.effects[effectID]
	if !ok {
		return ErrEffectNotFound
	}
	if order <= 0 {
		return ErrInvalidEffect
	}

	entry.order = order
	return nil
}

// Process applies every enabled effect to one frame input.
func (c *PostEffectChain) Process(frameID int64, input int) (FrameResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.hasLastFrame && frameID <= c.lastFrameID {
		c.rejectedFrameCount++
		return FrameResult{}, ErrFrameOrder
	}
	if input < 0 || input > 1000 {
		c.rejectedFrameCount++
		return FrameResult{}, ErrBadInput
	}

	ordered := c.orderedEffectsLocked()
	result := FrameResult{
		FrameID:  frameID,
		Input:    input,
		Applied:  make([]string, 0, len(ordered)),
		Bypassed: make([]string, 0),
	}
	current := input

	for _, entry := range ordered {
		if !entry.enabled {
			entry.state = EffectBypassed
			entry.workBuf = nil
			result.Bypassed = append(result.Bypassed, entry.id)
			continue
		}

		if entry.workBuf == nil {
			entry.workBuf = make([]int, 1)
		}
		entry.workBuf[0] = current
		current = applyEffect(entry.kind, entry.param, current)
		entry.workBuf[0] = current

		entry.state = EffectApplied
		entry.applied++
		result.Applied = append(result.Applied, entry.id)
	}

	result.Output = current
	c.lastFrameID = frameID
	c.hasLastFrame = true
	c.frameCount++
	storedResult := cloneFrameResult(result)
	c.lastResult = &storedResult
	return cloneFrameResult(result), nil
}

// View returns a stable copy of one registered effect.
func (c *PostEffectChain) View(effectID string) (EffectView, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	entry, ok := c.effects[effectID]
	if !ok {
		return EffectView{}, false
	}
	return EffectView{
		EffectID: entry.id,
		Kind:     entry.kind,
		Order:    entry.order,
		Param:    entry.param,
		Enabled:  entry.enabled,
		State:    entry.state,
		Applied:  entry.applied,
	}, true
}

// Order returns effect identifiers in execution order.
func (c *PostEffectChain) Order() []string {
	c.mu.Lock()
	defer c.mu.Unlock()

	ordered := c.orderedEffectsLocked()
	order := make([]string, 0, len(ordered))
	for _, entry := range ordered {
		order = append(order, entry.id)
	}
	return order
}

// LastFrame returns the retained result of the most recent frame.
func (c *PostEffectChain) LastFrame() (FrameResult, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.lastResult == nil {
		return FrameResult{}, false
	}
	return cloneFrameResult(*c.lastResult), true
}

// Stats reports effect occupancy and frame counters.
func (c *PostEffectChain) Stats() ChainStats {
	c.mu.Lock()
	defer c.mu.Unlock()

	stats := ChainStats{
		Effects:        len(c.effects),
		Frames:         c.frameCount,
		RejectedFrames: c.rejectedFrameCount,
	}
	for _, entry := range c.effects {
		if entry.enabled {
			stats.Enabled++
		} else {
			stats.Bypassed++
		}
	}
	return stats
}

// Reset clears effects, order, frame state and counters.
func (c *PostEffectChain) Reset() {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.effects = make(map[string]*effect)
	c.lastFrameID = 0
	c.hasLastFrame = false
	c.frameCount = 0
	c.rejectedFrameCount = 0
	c.lastResult = nil
}

// Snapshot exports effects, order, parameters, states, frame state and
// counters.
func (c *PostEffectChain) Snapshot() ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	payload := snapshotData{
		Magic:              snapshotMagic,
		Version:            snapshotVersion,
		MaxEffects:         c.cfg.MaxEffects,
		LastFrameID:        c.lastFrameID,
		FrameCount:         c.frameCount,
		RejectedFrameCount: c.rejectedFrameCount,
		Effects:            make([]snapshotEffect, 0, len(c.effects)),
	}
	for _, entry := range c.orderedEffectsLocked() {
		payload.Effects = append(payload.Effects, snapshotEffect{
			ID:      entry.id,
			Kind:    entry.kind,
			Order:   entry.order,
			Param:   entry.param,
			Enabled: entry.enabled,
			State:   entry.state,
			Applied: entry.applied,
		})
	}
	if c.lastResult != nil {
		lastFrame := cloneFrameResult(*c.lastResult)
		payload.LastFrame = &lastFrame
	}

	return json.Marshal(payload)
}

// Restore replaces the whole chain state from a snapshot.
func (c *PostEffectChain) Restore(data []byte) error {
	payload, err := decodeSnapshot(data)
	if err != nil {
		return err
	}

	restoredEffects := make(map[string]*effect, len(payload.Effects))
	for _, entry := range payload.Effects {
		restoredEffects[entry.ID] = &effect{
			id:      entry.ID,
			kind:    entry.Kind,
			order:   entry.Order,
			param:   entry.Param,
			enabled: entry.Enabled,
			state:   entry.State,
			applied: entry.Applied,
		}
	}

	var lastResult *FrameResult
	if payload.LastFrame != nil {
		cloned := cloneFrameResult(*payload.LastFrame)
		lastResult = &cloned
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	c.cfg = ChainConfig{MaxEffects: payload.MaxEffects}
	c.effects = restoredEffects
	c.lastFrameID = payload.LastFrameID
	c.hasLastFrame = payload.LastFrame != nil
	c.frameCount = payload.FrameCount
	c.rejectedFrameCount = payload.RejectedFrameCount
	c.lastResult = lastResult
	return nil
}

func (c *PostEffectChain) orderedEffectsLocked() []*effect {
	ordered := make([]*effect, 0, len(c.effects))
	for _, entry := range c.effects {
		ordered = append(ordered, entry)
	}
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].order != ordered[j].order {
			return ordered[i].order < ordered[j].order
		}
		return ordered[i].id < ordered[j].id
	})
	return ordered
}

func decodeSnapshot(data []byte) (*snapshotData, error) {
	if len(data) == 0 {
		return nil, ErrBadSnapshot
	}

	var payload snapshotData
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, ErrBadSnapshot
	}
	if !validSnapshot(&payload) {
		return nil, ErrBadSnapshot
	}
	return &payload, nil
}

func validSnapshot(payload *snapshotData) bool {
	if payload.Magic != snapshotMagic || payload.Version != snapshotVersion {
		return false
	}
	if payload.MaxEffects <= 0 || payload.FrameCount < 0 || payload.RejectedFrameCount < 0 {
		return false
	}
	if len(payload.Effects) > payload.MaxEffects {
		return false
	}

	seen := make(map[string]struct{}, len(payload.Effects))
	for _, entry := range payload.Effects {
		if entry.ID == "" || !validEffectKind(entry.Kind) || entry.Order <= 0 {
			return false
		}
		if !validEffectParam(entry.Kind, entry.Param) || entry.Applied < 0 {
			return false
		}
		if _, exists := seen[entry.ID]; exists {
			return false
		}
		seen[entry.ID] = struct{}{}

		switch entry.State {
		case EffectPending, EffectApplied:
			if !entry.Enabled {
				return false
			}
		case EffectBypassed:
			if entry.Enabled {
				return false
			}
		default:
			return false
		}
	}

	if payload.LastFrame != nil {
		last := payload.LastFrame
		if last.FrameID != payload.LastFrameID ||
			last.Input < 0 || last.Input > 1000 ||
			last.Output < 0 || last.Output > 1000 {
			return false
		}
	}
	return true
}

func validEffectKind(kind EffectKind) bool {
	switch kind {
	case EffectBrightness, EffectContrast, EffectInvert, EffectScale:
		return true
	default:
		return false
	}
}

func validEffectParam(kind EffectKind, param int) bool {
	switch kind {
	case EffectBrightness:
		return -1000 <= param && param <= 1000
	case EffectContrast, EffectScale:
		return 0 <= param && param <= 2000
	case EffectInvert:
		return param == 0
	default:
		return false
	}
}

func applyEffect(kind EffectKind, param, current int) int {
	var next int
	switch kind {
	case EffectBrightness:
		next = current + param
	case EffectContrast:
		next = 500 + (current-500)*param/1000
	case EffectInvert:
		next = 1000 - current
	case EffectScale:
		next = current * param / 1000
	default:
		return clampRenderValue(current)
	}
	return clampRenderValue(next)
}

func clampRenderValue(value int) int {
	if value < 0 {
		return 0
	}
	if value > 1000 {
		return 1000
	}
	return value
}

func cloneFrameResult(result FrameResult) FrameResult {
	cloned := result
	cloned.Applied = append(make([]string, 0, len(result.Applied)), result.Applied...)
	cloned.Bypassed = append(make([]string, 0, len(result.Bypassed)), result.Bypassed...)
	return cloned
}
