package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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

// CameraClipGuard owns the frustum configuration, registered clip points and
// the most recent verdict of every point.
type CameraClipGuard struct {
	cfg CameraConfig
	mu  sync.Mutex
}

// NewCameraClipGuard validates the configuration and builds an empty guard.
func NewCameraClipGuard(cfg CameraConfig) (*CameraClipGuard, error) {
	return nil, errNotImplemented
}

// Config returns the active camera configuration.
func (g *CameraClipGuard) Config() CameraConfig {
	return CameraConfig{}
}

// Revision returns the camera configuration revision.
func (g *CameraClipGuard) Revision() int64 {
	return 0
}

// SetProjection switches the projection mode and advances the revision.
func (g *CameraClipGuard) SetProjection(mode ProjectionMode) error {
	return errNotImplemented
}

// SetClipPlanes replaces the near and far planes and advances the revision.
func (g *CameraClipGuard) SetClipPlanes(near, far float64) error {
	return errNotImplemented
}

// AddPoint registers one clip point with its bounding radius.
func (g *CameraClipGuard) AddPoint(pointID string, position Vec3, radius float64) error {
	return errNotImplemented
}

// RemovePoint removes one clip point and its retained verdict.
func (g *CameraClipGuard) RemovePoint(pointID string) error {
	return errNotImplemented
}

// Classify classifies one registered clip point against the current frustum.
func (g *CameraClipGuard) Classify(pointID string) (ClipResult, error) {
	return ClipResult{}, errNotImplemented
}

// ClassifyAll classifies every registered point in identifier order.
func (g *CameraClipGuard) ClassifyAll() ([]ClipResult, error) {
	return nil, errNotImplemented
}

// LastPoint returns the most recent verdict of one clip point.
func (g *CameraClipGuard) LastPoint(pointID string) (ClipResult, bool) {
	return ClipResult{}, false
}

// Stats reports point occupancy and cumulative verdict counters.
func (g *CameraClipGuard) Stats() ClipStats {
	return ClipStats{}
}

// Reset clears points, retained verdicts, revision and counters.
func (g *CameraClipGuard) Reset() {}

// Snapshot exports config, revision, points, verdicts and counters.
func (g *CameraClipGuard) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole guard state from a snapshot.
func (g *CameraClipGuard) Restore(data []byte) error {
	return errNotImplemented
}
