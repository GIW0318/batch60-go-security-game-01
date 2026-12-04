package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while parsing versions, registering affected ranges and
// classifying candidate versions.
var (
	ErrInvalidVersion = errors.New("invalid version")
	ErrInvalidRange   = errors.New("invalid range")
	ErrRangeExists    = errors.New("range already exists")
	ErrRangeNotFound  = errors.New("range not found")
	ErrRangeBudget    = errors.New("range budget exhausted")
	ErrBadSnapshot    = errors.New("malformed version range snapshot")
)

// MatchConfig carries the bound on registered affected ranges.
type MatchConfig struct {
	MaxRanges int
}

// Version is one parsed version with its epoch, numeric core and prerelease
// identifiers.
type Version struct {
	Epoch      int
	Major      int
	Minor      int
	Patch      int
	Revision   int
	Prerelease []string
	Raw        string
}

// RangeSpec describes one affected range. An empty Fixed value means the range
// is open ended.
type RangeSpec struct {
	ID         string
	Component  string
	Introduced string
	Fixed      string
}

// Verdict is the classification of one candidate version against one range.
type Verdict string

const (
	VerdictCandidate Verdict = "candidate"
	VerdictAffected  Verdict = "affected"
	VerdictFixed     Verdict = "fixed"
)

// RangeStatus reports the classification counts of one range.
type RangeStatus struct {
	ID        string
	Component string
	Candidate int
	Affected  int
	Fixed     int
	Evaluated int
}

// MatcherStats reports the totals of the whole matcher.
type MatcherStats struct {
	Ranges    int
	Evaluated int
	Candidate int
	Affected  int
	Fixed     int
	Removed   int
}

// VersionRangeMatcher owns affected ranges and the classification counters of
// the candidates seen for them.
type VersionRangeMatcher struct {
	cfg MatchConfig
	mu  sync.Mutex
}

// NewVersionRangeMatcher builds an empty matcher with the given bound.
func NewVersionRangeMatcher(cfg MatchConfig) *VersionRangeMatcher {
	return &VersionRangeMatcher{cfg: cfg}
}

// Config returns the limits the matcher was built with.
func (m *VersionRangeMatcher) Config() MatchConfig {
	return m.cfg
}

// AddRange registers one affected range.
func (m *VersionRangeMatcher) AddRange(spec RangeSpec) error {
	return errNotImplemented
}

// RemoveRange removes one affected range and its counters.
func (m *VersionRangeMatcher) RemoveRange(id string) error {
	return errNotImplemented
}

// Ranges returns the registered ranges ordered by identifier.
func (m *VersionRangeMatcher) Ranges() []RangeSpec {
	return nil
}

// ParseVersion parses one version string.
func (m *VersionRangeMatcher) ParseVersion(text string) (Version, error) {
	return Version{}, errNotImplemented
}

// CompareVersions compares two version strings and returns -1, 0 or 1.
func (m *VersionRangeMatcher) CompareVersions(a, b string) (int, error) {
	return 0, errNotImplemented
}

// Classify classifies one candidate version against one registered range.
func (m *VersionRangeMatcher) Classify(rangeID, version string) (Verdict, error) {
	return "", errNotImplemented
}

// ClassifyAll classifies several versions against one range in input order.
func (m *VersionRangeMatcher) ClassifyAll(rangeID string, versions []string) ([]Verdict, error) {
	return nil, errNotImplemented
}

// Status returns the classification counters of one registered range.
func (m *VersionRangeMatcher) Status(rangeID string) (RangeStatus, bool) {
	return RangeStatus{}, false
}

// Stats reports the current totals.
func (m *VersionRangeMatcher) Stats() MatcherStats {
	return MatcherStats{}
}

// Snapshot exports ranges and counters.
func (m *VersionRangeMatcher) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole matcher state from a snapshot.
func (m *VersionRangeMatcher) Restore(data []byte) error {
	return errNotImplemented
}
