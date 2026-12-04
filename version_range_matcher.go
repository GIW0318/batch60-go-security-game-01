package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"
	"sync"
)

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

// rangeCounters holds the classification totals for one registration.
type rangeCounters struct {
	Candidate int `json:"candidate"`
	Affected  int `json:"affected"`
	Fixed     int `json:"fixed"`
	Evaluated int `json:"evaluated"`
}

func (c *rangeCounters) record(verdict Verdict) {
	c.Evaluated++
	switch verdict {
	case VerdictCandidate:
		c.Candidate++
	case VerdictAffected:
		c.Affected++
	case VerdictFixed:
		c.Fixed++
	}
}

// rangeState is one registered range with its parsed boundaries and counters.
type rangeState struct {
	spec       RangeSpec
	introduced Version
	fixed      *Version
	counts     rangeCounters
}

// VersionRangeMatcher owns affected ranges and the classification counters of
// the candidates seen for them. All exported methods are safe for concurrent
// use; a single mutex serializes registry changes and counter updates so every
// classification is counted exactly once.
type VersionRangeMatcher struct {
	cfg     MatchConfig
	mu      sync.Mutex
	ranges  map[string]*rangeState
	removed int
}

// NewVersionRangeMatcher builds an empty matcher with the given bound.
func NewVersionRangeMatcher(cfg MatchConfig) *VersionRangeMatcher {
	return &VersionRangeMatcher{
		cfg:    cfg,
		ranges: make(map[string]*rangeState),
	}
}

// Config returns the limits the matcher was built with.
func (m *VersionRangeMatcher) Config() MatchConfig {
	return m.cfg
}

// isAllDigits reports whether s is a non-empty run of ASCII decimal digits.
func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// compareDigitStrings orders two non-empty digit strings by numeric value
// without risking integer overflow on very long runs.
func compareDigitStrings(a, b string) int {
	if len(a) != len(b) {
		if len(a) < len(b) {
			return -1
		}
		return 1
	}
	return strings.Compare(a, b)
}

// comparePrereleaseIdentifier orders two prerelease identifiers. Digit-only
// identifiers compare numerically and sort before alphanumeric identifiers;
// other identifiers compare lexicographically.
func comparePrereleaseIdentifier(a, b string) int {
	aNumeric := isAllDigits(a)
	bNumeric := isAllDigits(b)
	switch {
	case aNumeric && bNumeric:
		return compareDigitStrings(a, b)
	case aNumeric:
		return -1
	case bNumeric:
		return 1
	default:
		return strings.Compare(a, b)
	}
}

// comparePrerelease implements the final comparison component. A version with
// no prerelease is the stable release and is greater than any prerelease of the
// same numeric core; shared identifiers compare segment by segment, and a
// shorter prerelease list sorts first when all shared identifiers are equal.
func comparePrerelease(a, b []string) int {
	if len(a) == 0 && len(b) == 0 {
		return 0
	}
	if len(a) == 0 {
		return 1
	}
	if len(b) == 0 {
		return -1
	}
	shared := len(a)
	if len(b) < shared {
		shared = len(b)
	}
	for i := 0; i < shared; i++ {
		if cmp := comparePrereleaseIdentifier(a[i], b[i]); cmp != 0 {
			return cmp
		}
	}
	if len(a) < len(b) {
		return -1
	}
	if len(a) > len(b) {
		return 1
	}
	return 0
}

// compareVersionsParsed compares two parsed versions in the fixed order
// epoch, major, minor, patch, revision, prerelease and returns -1, 0 or 1.
// The epoch dominates every core segment so a large major version can never
// reverse an epoch ordering.
func compareVersionsParsed(a, b Version) int {
	switch {
	case a.Epoch < b.Epoch:
		return -1
	case a.Epoch > b.Epoch:
		return 1
	}
	switch {
	case a.Major < b.Major:
		return -1
	case a.Major > b.Major:
		return 1
	}
	switch {
	case a.Minor < b.Minor:
		return -1
	case a.Minor > b.Minor:
		return 1
	}
	switch {
	case a.Patch < b.Patch:
		return -1
	case a.Patch > b.Patch:
		return 1
	}
	switch {
	case a.Revision < b.Revision:
		return -1
	case a.Revision > b.Revision:
		return 1
	}
	return comparePrerelease(a.Prerelease, b.Prerelease)
}

// parseVersion parses a version of the form
// "epoch:major.minor.patch.revision-prerelease". The epoch and the four
// numeric core segments default to zero when omitted. The prerelease is a
// dot-separated list of non-empty identifiers. The original text is retained
// in Version.Raw. Any malformed input yields ErrInvalidVersion.
func parseVersion(text string) (Version, error) {
	parsed := Version{Raw: text}
	if text == "" {
		return parsed, ErrInvalidVersion
	}
	rest := text

	if colon := strings.IndexByte(rest, ':'); colon >= 0 {
		epochText := rest[:colon]
		if !isAllDigits(epochText) {
			return parsed, ErrInvalidVersion
		}
		epoch, err := strconv.Atoi(epochText)
		if err != nil {
			return parsed, ErrInvalidVersion
		}
		parsed.Epoch = epoch
		rest = rest[colon+1:]
	}

	if dash := strings.IndexByte(rest, '-'); dash >= 0 {
		prereleaseText := rest[dash+1:]
		rest = rest[:dash]
		if prereleaseText == "" {
			return parsed, ErrInvalidVersion
		}
		parts := strings.Split(prereleaseText, ".")
		prerelease := make([]string, 0, len(parts))
		for _, part := range parts {
			if part == "" {
				return parsed, ErrInvalidVersion
			}
			prerelease = append(prerelease, part)
		}
		parsed.Prerelease = prerelease
	}

	if rest == "" {
		return parsed, ErrInvalidVersion
	}
	coreParts := strings.Split(rest, ".")
	if len(coreParts) > 4 {
		return parsed, ErrInvalidVersion
	}
	var core [4]int
	for i, part := range coreParts {
		if !isAllDigits(part) {
			return parsed, ErrInvalidVersion
		}
		value, err := strconv.Atoi(part)
		if err != nil {
			return parsed, ErrInvalidVersion
		}
		core[i] = value
	}
	parsed.Major = core[0]
	parsed.Minor = core[1]
	parsed.Patch = core[2]
	parsed.Revision = core[3]
	return parsed, nil
}

// ParseVersion parses one version string.
func (m *VersionRangeMatcher) ParseVersion(text string) (Version, error) {
	return parseVersion(text)
}

// CompareVersions compares two version strings and returns -1, 0 or 1.
func (m *VersionRangeMatcher) CompareVersions(a, b string) (int, error) {
	parsedA, err := parseVersion(a)
	if err != nil {
		return 0, err
	}
	parsedB, err := parseVersion(b)
	if err != nil {
		return 0, err
	}
	return compareVersionsParsed(parsedA, parsedB), nil
}

// AddRange registers one affected range.
func (m *VersionRangeMatcher) AddRange(spec RangeSpec) error {
	if strings.TrimSpace(spec.ID) == "" || strings.TrimSpace(spec.Component) == "" {
		return ErrInvalidRange
	}
	introduced, err := parseVersion(spec.Introduced)
	if err != nil {
		return err
	}
	var fixed *Version
	if spec.Fixed != "" {
		parsedFixed, err := parseVersion(spec.Fixed)
		if err != nil {
			return err
		}
		if compareVersionsParsed(introduced, parsedFixed) >= 0 {
			return ErrInvalidRange
		}
		fixed = &parsedFixed
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.ranges[spec.ID]; exists {
		return ErrRangeExists
	}
	// Fail closed at the budget: with MaxRanges <= 0 no range can be added.
	if len(m.ranges) >= m.cfg.MaxRanges {
		return ErrRangeBudget
	}
	m.ranges[spec.ID] = &rangeState{
		spec:       spec,
		introduced: introduced,
		fixed:      fixed,
	}
	return nil
}

// RemoveRange removes one affected range and its counters.
func (m *VersionRangeMatcher) RemoveRange(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.ranges[id]; !ok {
		return ErrRangeNotFound
	}
	delete(m.ranges, id)
	m.removed++
	return nil
}

// Ranges returns the registered ranges ordered by identifier. The returned
// slice is a fresh copy and does not alias matcher state.
func (m *VersionRangeMatcher) Ranges() []RangeSpec {
	m.mu.Lock()
	defer m.mu.Unlock()
	ids := make([]string, 0, len(m.ranges))
	for id := range m.ranges {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	ranges := make([]RangeSpec, 0, len(ids))
	for _, id := range ids {
		ranges = append(ranges, m.ranges[id].spec)
	}
	return ranges
}

// classifyVersion applies the inclusive-endpoint rule to an already parsed
// candidate: strictly below the introduction is a candidate; at or above the
// fixed boundary is fixed (only when a fixed boundary exists); everything
// else is affected.
func classifyVersion(rangeState *rangeState, candidate Version) Verdict {
	if compareVersionsParsed(candidate, rangeState.introduced) < 0 {
		return VerdictCandidate
	}
	if rangeState.fixed != nil && compareVersionsParsed(candidate, *rangeState.fixed) >= 0 {
		return VerdictFixed
	}
	return VerdictAffected
}

// Classify classifies one candidate version against one registered range and
// records exactly one count on success.
func (m *VersionRangeMatcher) Classify(rangeID, version string) (Verdict, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rangeState, ok := m.ranges[rangeID]
	if !ok {
		return "", ErrRangeNotFound
	}
	candidate, err := parseVersion(version)
	if err != nil {
		return "", err
	}
	verdict := classifyVersion(rangeState, candidate)
	rangeState.counts.record(verdict)
	return verdict, nil
}

// ClassifyAll classifies several versions against one range in input order.
// Every version is parsed before any counter is touched, so the first invalid
// version fails the whole batch without leaving partial counts.
func (m *VersionRangeMatcher) ClassifyAll(rangeID string, versions []string) ([]Verdict, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rangeState, ok := m.ranges[rangeID]
	if !ok {
		return nil, ErrRangeNotFound
	}
	parsed := make([]Version, len(versions))
	for i, text := range versions {
		candidate, err := parseVersion(text)
		if err != nil {
			return nil, err
		}
		parsed[i] = candidate
	}
	verdicts := make([]Verdict, len(versions))
	for i, candidate := range parsed {
		verdicts[i] = classifyVersion(rangeState, candidate)
		rangeState.counts.record(verdicts[i])
	}
	return verdicts, nil
}

// Status returns the classification counters of one registered range.
func (m *VersionRangeMatcher) Status(rangeID string) (RangeStatus, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rangeState, ok := m.ranges[rangeID]
	if !ok {
		return RangeStatus{}, false
	}
	return RangeStatus{
		ID:        rangeState.spec.ID,
		Component: rangeState.spec.Component,
		Candidate: rangeState.counts.Candidate,
		Affected:  rangeState.counts.Affected,
		Fixed:     rangeState.counts.Fixed,
		Evaluated: rangeState.counts.Evaluated,
	}, true
}

// Stats reports the current range count, the summed per-state counters of the
// live ranges, the total evaluations and the cumulative number of removals.
func (m *VersionRangeMatcher) Stats() MatcherStats {
	m.mu.Lock()
	defer m.mu.Unlock()
	stats := MatcherStats{
		Ranges:  len(m.ranges),
		Removed: m.removed,
	}
	for _, rangeState := range m.ranges {
		stats.Candidate += rangeState.counts.Candidate
		stats.Affected += rangeState.counts.Affected
		stats.Fixed += rangeState.counts.Fixed
		stats.Evaluated += rangeState.counts.Evaluated
	}
	return stats
}

const (
	snapshotMagic  = "gsb/batch60-go-safety-vuln-01/version-range-matcher"
	snapshotFormat = 1
)

// snapshotPayload is the versioned, self-describing on-disk shape of a full
// matcher state.
type snapshotPayload struct {
	Magic   string          `json:"magic"`
	Format  int             `json:"format"`
	Removed int             `json:"removed"`
	Ranges  []snapshotRange `json:"ranges"`
}

type snapshotRange struct {
	Spec   RangeSpec     `json:"spec"`
	Counts rangeCounters `json:"counts"`
}

// Snapshot exports all ranges, boundaries, per-state counters, the evaluated
// total (derived from the per-range counters) and the removal count as one
// deterministic byte payload.
func (m *VersionRangeMatcher) Snapshot() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	payload := snapshotPayload{
		Magic:   snapshotMagic,
		Format:  snapshotFormat,
		Removed: m.removed,
		Ranges:  make([]snapshotRange, 0, len(m.ranges)),
	}
	ids := make([]string, 0, len(m.ranges))
	for id := range m.ranges {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		rangeState := m.ranges[id]
		payload.Ranges = append(payload.Ranges, snapshotRange{
			Spec:   rangeState.spec,
			Counts: rangeState.counts,
		})
	}
	return json.Marshal(payload)
}

// Restore replaces the whole matcher state from a snapshot. The payload is
// fully decoded and validated before any live state is touched, so an empty
// or unrecognizable/corrupt payload returns ErrBadSnapshot and leaves the
// existing matcher unchanged. Removed ranges are absent from the payload and
// therefore never resurrect; the cumulative removal count is restored.
func (m *VersionRangeMatcher) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Magic != snapshotMagic || payload.Format != snapshotFormat || payload.Removed < 0 {
		return ErrBadSnapshot
	}

	restoredRanges := make(map[string]*rangeState, len(payload.Ranges))
	for _, entry := range payload.Ranges {
		spec := entry.Spec
		if strings.TrimSpace(spec.ID) == "" || strings.TrimSpace(spec.Component) == "" {
			return ErrBadSnapshot
		}
		introduced, err := parseVersion(spec.Introduced)
		if err != nil {
			return ErrBadSnapshot
		}
		rangeState := &rangeState{spec: spec, introduced: introduced}
		if spec.Fixed != "" {
			fixed, err := parseVersion(spec.Fixed)
			if err != nil {
				return ErrBadSnapshot
			}
			if compareVersionsParsed(introduced, fixed) >= 0 {
				return ErrBadSnapshot
			}
			rangeState.fixed = &fixed
		}
		counts := entry.Counts
		if counts.Candidate < 0 || counts.Affected < 0 || counts.Fixed < 0 || counts.Evaluated < 0 ||
			counts.Evaluated != counts.Candidate+counts.Affected+counts.Fixed {
			return ErrBadSnapshot
		}
		rangeState.counts = counts
		if _, duplicate := restoredRanges[spec.ID]; duplicate {
			return ErrBadSnapshot
		}
		restoredRanges[spec.ID] = rangeState
	}

	m.mu.Lock()
	m.ranges = restoredRanges
	m.removed = payload.Removed
	m.mu.Unlock()
	return nil
}
