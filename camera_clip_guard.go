package task

import (
	"encoding/json"
	"errors"
	"math"
	"sort"
	"sync"
)

// Errors reported while configuring the camera and classifying clip points.
var (
	ErrInvalidConfig     = errors.New("invalid camera config")
	ErrInvalidProjection = errors.New("invalid projection mode")
	ErrClipPlaneOrder    = errors.New("invalid clip plane order")
	ErrInvalidRequest    = errors.New("invalid clip request")
	ErrPointExists       = errors.New("clip point already exists")
	ErrPointNotFound     = errors.New("clip point not found")
	ErrPointBudget       = errors.New("clip point budget exhausted")
	ErrBadSnapshot       = errors.New("malformed clip guard snapshot")
)

// ProjectionMode selects how lateral frustum bounds grow with depth.
type ProjectionMode int

// Supported projection modes.
const (
	ProjectionPerspective ProjectionMode = iota + 1
	ProjectionOrthographic
)

// CameraConfig carries the frustum shape and the clip point budget.
type CameraConfig struct {
	Mode       ProjectionMode
	Near       float64
	Far        float64
	FovDegrees float64
	Aspect     float64
	HalfWidth  float64
	HalfHeight float64
	MaxPoints  int
}

// Vec3 is a position in camera space.
type Vec3 struct {
	X float64
	Y float64
	Z float64
}

// ClipVerdict is the classification of one clip point.
type ClipVerdict int

// Clip verdicts.
const (
	VerdictInside ClipVerdict = iota + 1
	VerdictClipped
	VerdictCulled
)

// ClipResult is the retained classification of one clip point.
type ClipResult struct {
	PointID     string
	Verdict     ClipVerdict
	MinDistance float64
}

// ClipStats reports point occupancy and cumulative verdict counters.
type ClipStats struct {
	Points    int
	Evaluated int64
	Inside    int64
	Clipped   int64
	Culled    int64
	Rejected  int64
}

type clipPoint struct {
	position Vec3
	radius   float64
}

// CameraClipGuard owns the frustum configuration, registered clip points and
// the most recent verdict of every point.
type CameraClipGuard struct {
	mu       sync.RWMutex
	cfg      CameraConfig
	revision int64
	points   map[string]clipPoint
	last     map[string]ClipResult
	stats    ClipStats
}

func validateConfig(cfg CameraConfig) error {
	if cfg.Mode != ProjectionPerspective && cfg.Mode != ProjectionOrthographic {
		return ErrInvalidProjection
	}
	if !(cfg.Near > 0) || !(cfg.Near < cfg.Far) {
		return ErrClipPlaneOrder
	}
	if !(cfg.Aspect > 0) {
		return ErrInvalidConfig
	}
	switch cfg.Mode {
	case ProjectionPerspective:
		if !(cfg.FovDegrees > 0) || !(cfg.FovDegrees < 180) {
			return ErrInvalidConfig
		}
	case ProjectionOrthographic:
		if !(cfg.HalfWidth > 0) || !(cfg.HalfHeight > 0) {
			return ErrInvalidConfig
		}
	}
	if cfg.MaxPoints <= 0 {
		return ErrInvalidConfig
	}
	return nil
}

// NewCameraClipGuard validates the configuration and builds an empty guard.
func NewCameraClipGuard(cfg CameraConfig) (*CameraClipGuard, error) {
	if err := validateConfig(cfg); err != nil {
		return nil, err
	}
	return &CameraClipGuard{
		cfg:    cfg,
		points: make(map[string]clipPoint),
		last:   make(map[string]ClipResult),
	}, nil
}

// Config returns the active camera configuration.
func (g *CameraClipGuard) Config() CameraConfig {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.cfg
}

// Revision returns the camera configuration revision.
func (g *CameraClipGuard) Revision() int64 {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.revision
}

// SetProjection switches the projection mode and advances the revision.
func (g *CameraClipGuard) SetProjection(mode ProjectionMode) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if mode != ProjectionPerspective && mode != ProjectionOrthographic {
		return ErrInvalidProjection
	}
	next := g.cfg
	next.Mode = mode
	if mode == ProjectionOrthographic && (!(next.HalfWidth > 0) || !(next.HalfHeight > 0)) {
		return ErrInvalidConfig
	}
	g.cfg = next
	g.revision++
	return nil
}

// SetClipPlanes replaces the near and far planes and advances the revision.
func (g *CameraClipGuard) SetClipPlanes(near, far float64) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !(near > 0) || !(near < far) {
		return ErrClipPlaneOrder
	}
	g.cfg.Near = near
	g.cfg.Far = far
	g.revision++
	return nil
}

// AddPoint registers one clip point with its bounding radius.
func (g *CameraClipGuard) AddPoint(pointID string, position Vec3, radius float64) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if pointID == "" || radius < 0 {
		return ErrInvalidRequest
	}
	if _, ok := g.points[pointID]; ok {
		return ErrPointExists
	}
	if len(g.points) >= g.cfg.MaxPoints {
		return ErrPointBudget
	}
	g.points[pointID] = clipPoint{position: position, radius: radius}
	g.stats.Points = len(g.points)
	return nil
}

// RemovePoint removes one clip point and its retained verdict.
func (g *CameraClipGuard) RemovePoint(pointID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.points[pointID]; !ok {
		return ErrPointNotFound
	}
	delete(g.points, pointID)
	delete(g.last, pointID)
	g.stats.Points = len(g.points)
	return nil
}

// minSignedDistance returns the smallest signed distance from the point to the
// six frustum planes; positive means inside the half-space of every plane.
func minSignedDistance(cfg CameraConfig, p Vec3) float64 {
	near := p.Z - cfg.Near
	far := cfg.Far - p.Z
	var left, right, bottom, top float64
	if cfg.Mode == ProjectionPerspective {
		halfH := math.Tan(cfg.FovDegrees * math.Pi / 360)
		halfW := halfH * cfg.Aspect
		normW := math.Sqrt(1 + halfW*halfW)
		normH := math.Sqrt(1 + halfH*halfH)
		right = (p.Z*halfW - p.X) / normW
		left = (p.X + p.Z*halfW) / normW
		top = (p.Z*halfH - p.Y) / normH
		bottom = (p.Y + p.Z*halfH) / normH
	} else {
		right = cfg.HalfWidth - p.X
		left = p.X + cfg.HalfWidth
		top = cfg.HalfHeight - p.Y
		bottom = p.Y + cfg.HalfHeight
	}
	return math.Min(near, math.Min(far, math.Min(left, math.Min(right, math.Min(bottom, top)))))
}

func classifyPoint(cfg CameraConfig, pointID string, pt clipPoint) ClipResult {
	d := minSignedDistance(cfg, pt.position)
	verdict := VerdictClipped
	if d >= pt.radius {
		verdict = VerdictInside
	} else if d <= -pt.radius {
		verdict = VerdictCulled
	}
	return ClipResult{PointID: pointID, Verdict: verdict, MinDistance: d}
}

func (g *CameraClipGuard) record(result ClipResult) {
	g.last[result.PointID] = result
	g.stats.Evaluated++
	switch result.Verdict {
	case VerdictInside:
		g.stats.Inside++
	case VerdictClipped:
		g.stats.Clipped++
	case VerdictCulled:
		g.stats.Culled++
	}
}

// Classify classifies one registered clip point against the current frustum.
func (g *CameraClipGuard) Classify(pointID string) (ClipResult, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	pt, ok := g.points[pointID]
	if !ok {
		g.stats.Rejected++
		return ClipResult{}, ErrPointNotFound
	}
	result := classifyPoint(g.cfg, pointID, pt)
	g.record(result)
	return result, nil
}

// ClassifyAll classifies every registered point in identifier order.
func (g *CameraClipGuard) ClassifyAll() ([]ClipResult, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	ids := make([]string, 0, len(g.points))
	for id := range g.points {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	results := make([]ClipResult, 0, len(ids))
	for _, id := range ids {
		result := classifyPoint(g.cfg, id, g.points[id])
		g.record(result)
		results = append(results, result)
	}
	return results, nil
}

// LastPoint returns the most recent verdict of one clip point.
func (g *CameraClipGuard) LastPoint(pointID string) (ClipResult, bool) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	result, ok := g.last[pointID]
	return result, ok
}

// Stats reports point occupancy and cumulative verdict counters.
func (g *CameraClipGuard) Stats() ClipStats {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.stats
}

// Reset clears points, retained verdicts, revision and counters.
func (g *CameraClipGuard) Reset() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.points = make(map[string]clipPoint)
	g.last = make(map[string]ClipResult)
	g.stats = ClipStats{}
	g.revision = 0
}

type snapshotPoint struct {
	PointID  string  `json:"point_id"`
	Position Vec3    `json:"position"`
	Radius   float64 `json:"radius"`
}

type snapshotState struct {
	Config   CameraConfig          `json:"config"`
	Revision int64                 `json:"revision"`
	Points   []snapshotPoint       `json:"points"`
	Last     map[string]ClipResult `json:"last"`
	Stats    ClipStats             `json:"stats"`
}

// Snapshot exports config, revision, points, verdicts and counters.
func (g *CameraClipGuard) Snapshot() ([]byte, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	ids := make([]string, 0, len(g.points))
	for id := range g.points {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	state := snapshotState{
		Config:   g.cfg,
		Revision: g.revision,
		Points:   make([]snapshotPoint, 0, len(ids)),
		Last:     make(map[string]ClipResult, len(g.last)),
		Stats:    g.stats,
	}
	for _, id := range ids {
		pt := g.points[id]
		state.Points = append(state.Points, snapshotPoint{PointID: id, Position: pt.position, Radius: pt.radius})
	}
	for id, result := range g.last {
		state.Last[id] = result
	}
	return json.Marshal(state)
}

// Restore replaces the whole guard state from a snapshot.
func (g *CameraClipGuard) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var state snapshotState
	if err := json.Unmarshal(data, &state); err != nil {
		return ErrBadSnapshot
	}
	if err := validateConfig(state.Config); err != nil {
		return ErrBadSnapshot
	}
	if len(state.Points) > state.Config.MaxPoints {
		return ErrBadSnapshot
	}
	points := make(map[string]clipPoint, len(state.Points))
	for _, sp := range state.Points {
		if sp.PointID == "" || sp.Radius < 0 {
			return ErrBadSnapshot
		}
		if _, ok := points[sp.PointID]; ok {
			return ErrBadSnapshot
		}
		points[sp.PointID] = clipPoint{position: sp.Position, radius: sp.Radius}
	}
	last := make(map[string]ClipResult, len(state.Last))
	for id, result := range state.Last {
		if _, ok := points[id]; !ok {
			return ErrBadSnapshot
		}
		last[id] = result
	}
	stats := state.Stats
	stats.Points = len(points)

	g.mu.Lock()
	defer g.mu.Unlock()
	g.cfg = state.Config
	g.revision = state.Revision
	g.points = points
	g.last = last
	g.stats = stats
	return nil
}
