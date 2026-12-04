package task

import (
	"encoding/json"
	"errors"
	"sort"
	"sync"
)

// Errors reported while scheduling and resolving subtitle cues.
var (
	ErrInvalidConfig = errors.New("invalid resolver config")
	ErrInvalidCue    = errors.New("invalid subtitle cue")
	ErrCueExists     = errors.New("subtitle cue already exists")
	ErrCueNotFound   = errors.New("subtitle cue not found")
	ErrCueBudget     = errors.New("subtitle cue budget exhausted")
	ErrTickOrder     = errors.New("tick order violated")
	ErrBadSnapshot   = errors.New("malformed subtitle snapshot")
)

// ResolverConfig carries the maximum number of cues kept on one timeline.
type ResolverConfig struct {
	MaxCues int
}

// CueState is the state of one subtitle cue.
type CueState int

// Subtitle cue states.
const (
	CueScheduled CueState = iota + 1
	CueShowing
	CueExpired
)

// CueView is a stable copy of one subtitle cue.
type CueView struct {
	CueID     string
	StartTick int64
	EndTick   int64
	Priority  int
	Text      string
	State     CueState
}

// DisplayResult is the single cue visible at one timeline tick.
type DisplayResult struct {
	Tick    int64
	CueID   string
	Text    string
	Visible bool
}

// ResolverStats reports cue occupancy and timeline counters.
type ResolverStats struct {
	Cues      int
	Scheduled int
	Showing   int
	Expired   int
	Resolves  int64
	Seeks     int64
}

// SubtitleCueResolver owns the cue timeline, its current tick and the most
// recent display result.
type SubtitleCueResolver struct {
	cfg       ResolverConfig
	mu        sync.Mutex
	cues      map[string]*cue
	current   DisplayResult
	hasResult bool
	tick      int64
	resolves  int64
	seeks     int64
}

type cue struct {
	cueID     string
	startTick int64
	endTick   int64
	priority  int
	text      string
	state     CueState
}

const initialTick int64 = -1

const snapshotVersion = 1

type snapshotPayload struct {
	Version   int            `json:"version"`
	Config    ResolverConfig `json:"config"`
	Cues      []cueRecord    `json:"cues"`
	Tick      int64          `json:"tick"`
	Result    DisplayResult  `json:"result"`
	HasResult bool           `json:"hasResult"`
	Resolves  int64          `json:"resolves"`
	Seeks     int64          `json:"seeks"`
}

type cueRecord struct {
	CueID     string   `json:"cueID"`
	StartTick int64    `json:"startTick"`
	EndTick   int64    `json:"endTick"`
	Priority  int      `json:"priority"`
	Text      string   `json:"text"`
	State     CueState `json:"state"`
}

// NewSubtitleCueResolver validates the configuration and builds an empty
// timeline.
func NewSubtitleCueResolver(cfg ResolverConfig) (*SubtitleCueResolver, error) {
	if cfg.MaxCues <= 0 {
		return nil, ErrInvalidConfig
	}
	return &SubtitleCueResolver{
		cfg:  cfg,
		cues: make(map[string]*cue),
		tick: initialTick,
	}, nil
}

// Config returns the limits the resolver was built with.
func (r *SubtitleCueResolver) Config() ResolverConfig {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cfg
}

// AddCue schedules one subtitle cue on the timeline.
func (r *SubtitleCueResolver) AddCue(cueID string, startTick, endTick int64, priority int, text string) error {
	if cueID == "" || text == "" || startTick < 0 || endTick <= startTick || priority < 0 {
		return ErrInvalidCue
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.cues[cueID]; ok {
		return ErrCueExists
	}
	if len(r.cues) >= r.cfg.MaxCues {
		return ErrCueBudget
	}
	r.cues[cueID] = &cue{
		cueID:     cueID,
		startTick: startTick,
		endTick:   endTick,
		priority:  priority,
		text:      text,
		state:     CueScheduled,
	}
	return nil
}

// RemoveCue removes one subtitle cue and its state.
func (r *SubtitleCueResolver) RemoveCue(cueID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.cues[cueID]; !ok {
		return ErrCueNotFound
	}
	delete(r.cues, cueID)
	return nil
}

// SetPriority replaces the priority of one subtitle cue.
func (r *SubtitleCueResolver) SetPriority(cueID string, priority int) error {
	if priority < 0 {
		return ErrInvalidCue
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	target, ok := r.cues[cueID]
	if !ok {
		return ErrCueNotFound
	}
	target.priority = priority
	return nil
}

// AdvanceTo moves the timeline forward to the next tick.
func (r *SubtitleCueResolver) AdvanceTo(tick int64) (DisplayResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if tick <= r.tick {
		return DisplayResult{}, ErrTickOrder
	}
	r.resolves++
	r.resolve(tick)
	return r.current, nil
}

// JumpTo moves the timeline to any non-negative tick.
func (r *SubtitleCueResolver) JumpTo(tick int64) (DisplayResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if tick < 0 {
		return DisplayResult{}, ErrTickOrder
	}
	r.seeks++
	r.resolve(tick)
	return r.current, nil
}

// Current returns the most recent display result.
func (r *SubtitleCueResolver) Current() (DisplayResult, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.hasResult {
		return DisplayResult{}, false
	}
	return r.current, true
}

// CurrentTick returns the current timeline tick.
func (r *SubtitleCueResolver) CurrentTick() int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.tick
}

// Cue returns a stable copy of one subtitle cue.
func (r *SubtitleCueResolver) Cue(cueID string) (CueView, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	target, ok := r.cues[cueID]
	if !ok {
		return CueView{}, false
	}
	return target.view(), true
}

// Cues returns every cue ordered by start tick and identifier.
func (r *SubtitleCueResolver) Cues() []CueView {
	r.mu.Lock()
	defer r.mu.Unlock()
	views := make([]CueView, 0, len(r.cues))
	for _, target := range r.cues {
		views = append(views, target.view())
	}
	sort.Slice(views, func(i, j int) bool {
		if views[i].StartTick != views[j].StartTick {
			return views[i].StartTick < views[j].StartTick
		}
		return views[i].CueID < views[j].CueID
	})
	return views
}

// Stats reports cue occupancy and timeline counters.
func (r *SubtitleCueResolver) Stats() ResolverStats {
	r.mu.Lock()
	defer r.mu.Unlock()
	stats := ResolverStats{
		Cues:     len(r.cues),
		Resolves: r.resolves,
		Seeks:    r.seeks,
	}
	for _, target := range r.cues {
		switch target.state {
		case CueScheduled:
			stats.Scheduled++
		case CueShowing:
			stats.Showing++
		case CueExpired:
			stats.Expired++
		}
	}
	return stats
}

// Reset clears cues, tick state, results and counters.
func (r *SubtitleCueResolver) Reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cues = make(map[string]*cue)
	r.current = DisplayResult{}
	r.hasResult = false
	r.tick = initialTick
	r.resolves = 0
	r.seeks = 0
}

// Snapshot exports cues, priorities, states, tick state, result and counters.
func (r *SubtitleCueResolver) Snapshot() ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	payload := snapshotPayload{
		Version:   snapshotVersion,
		Config:    r.cfg,
		Cues:      make([]cueRecord, 0, len(r.cues)),
		Tick:      r.tick,
		Result:    r.current,
		HasResult: r.hasResult,
		Resolves:  r.resolves,
		Seeks:     r.seeks,
	}
	for _, target := range r.cues {
		payload.Cues = append(payload.Cues, cueRecord{
			CueID:     target.cueID,
			StartTick: target.startTick,
			EndTick:   target.endTick,
			Priority:  target.priority,
			Text:      target.text,
			State:     target.state,
		})
	}
	sort.Slice(payload.Cues, func(i, j int) bool {
		if payload.Cues[i].StartTick != payload.Cues[j].StartTick {
			return payload.Cues[i].StartTick < payload.Cues[j].StartTick
		}
		return payload.Cues[i].CueID < payload.Cues[j].CueID
	})
	return json.Marshal(payload)
}

// Restore replaces the whole timeline state from a snapshot.
func (r *SubtitleCueResolver) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Version != snapshotVersion || payload.Config.MaxCues <= 0 {
		return ErrBadSnapshot
	}
	if payload.Tick < initialTick {
		return ErrBadSnapshot
	}
	restored := make(map[string]*cue, len(payload.Cues))
	for _, record := range payload.Cues {
		if record.CueID == "" || record.Text == "" ||
			record.StartTick < 0 || record.EndTick <= record.StartTick ||
			record.Priority < 0 {
			return ErrBadSnapshot
		}
		switch record.State {
		case CueScheduled, CueShowing, CueExpired:
		default:
			return ErrBadSnapshot
		}
		if _, dup := restored[record.CueID]; dup {
			return ErrBadSnapshot
		}
		restored[record.CueID] = &cue{
			cueID:     record.CueID,
			startTick: record.StartTick,
			endTick:   record.EndTick,
			priority:  record.Priority,
			text:      record.Text,
			state:     record.State,
		}
	}
	if len(restored) > payload.Config.MaxCues {
		return ErrBadSnapshot
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.cfg = payload.Config
	r.cues = restored
	r.tick = payload.Tick
	r.current = payload.Result
	r.hasResult = payload.HasResult
	r.resolves = payload.Resolves
	r.seeks = payload.Seeks
	return nil
}

// resolve expires finished cues and selects the single visible cue at tick.
// The caller must hold r.mu.
func (r *SubtitleCueResolver) resolve(tick int64) {
	var winner *cue
	for _, target := range r.cues {
		if target.endTick <= tick {
			target.state = CueExpired
			continue
		}
		if target.state == CueExpired {
			continue
		}
		if target.startTick > tick {
			continue
		}
		if winner == nil || target.outranks(winner) {
			winner = target
		}
	}

	result := DisplayResult{Tick: tick}
	if winner != nil {
		if winner.state == CueScheduled {
			winner.state = CueShowing
		}
		result.CueID = winner.cueID
		result.Text = winner.text
		result.Visible = true
	}
	r.tick = tick
	r.current = result
	r.hasResult = true
}

// outranks reports whether c should be selected instead of other.
func (c *cue) outranks(other *cue) bool {
	if c.priority != other.priority {
		return c.priority > other.priority
	}
	if c.startTick != other.startTick {
		return c.startTick < other.startTick
	}
	return c.cueID < other.cueID
}

func (c *cue) view() CueView {
	return CueView{
		CueID:     c.cueID,
		StartTick: c.startTick,
		EndTick:   c.endTick,
		Priority:  c.priority,
		Text:      c.text,
		State:     c.state,
	}
}
