package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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

// PostEffectChain owns registered effects, their order, parameters, bypass
// flags and the retained result of the most recent frame.
type PostEffectChain struct {
	cfg ChainConfig
	mu  sync.Mutex
}

// NewPostEffectChain validates the configuration and builds an empty chain.
func NewPostEffectChain(cfg ChainConfig) (*PostEffectChain, error) {
	return nil, errNotImplemented
}

// Config returns the limits the chain was built with.
func (c *PostEffectChain) Config() ChainConfig {
	return ChainConfig{}
}

// AddEffect registers one effect with its order and initial parameter.
func (c *PostEffectChain) AddEffect(effectID string, kind EffectKind, order, param int) error {
	return errNotImplemented
}

// RemoveEffect removes one effect and its retained state.
func (c *PostEffectChain) RemoveEffect(effectID string) error {
	return errNotImplemented
}

// SetParam replaces the parameter of one registered effect.
func (c *PostEffectChain) SetParam(effectID string, param int) error {
	return errNotImplemented
}

// SetEnabled enables or bypasses one registered effect.
func (c *PostEffectChain) SetEnabled(effectID string, enabled bool) error {
	return errNotImplemented
}

// Reorder replaces the order value used by subsequent frames.
func (c *PostEffectChain) Reorder(effectID string, order int) error {
	return errNotImplemented
}

// Process applies every enabled effect to one frame input.
func (c *PostEffectChain) Process(frameID int64, input int) (FrameResult, error) {
	return FrameResult{}, errNotImplemented
}

// View returns a stable copy of one registered effect.
func (c *PostEffectChain) View(effectID string) (EffectView, bool) {
	return EffectView{}, false
}

// Order returns effect identifiers in execution order.
func (c *PostEffectChain) Order() []string {
	return nil
}

// LastFrame returns the retained result of the most recent frame.
func (c *PostEffectChain) LastFrame() (FrameResult, bool) {
	return FrameResult{}, false
}

// Stats reports effect occupancy and frame counters.
func (c *PostEffectChain) Stats() ChainStats {
	return ChainStats{}
}

// Reset clears effects, order, frame state and counters.
func (c *PostEffectChain) Reset() {}

// Snapshot exports effects, order, parameters, states, frame state and
// counters.
func (c *PostEffectChain) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole chain state from a snapshot.
func (c *PostEffectChain) Restore(data []byte) error {
	return errNotImplemented
}
