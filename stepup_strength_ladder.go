package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

// Session status values kept by the ladder.
const (
	SessionStatusPending   = "pending"
	SessionStatusSatisfied = "satisfied"
	SessionStatusExpired   = "expired"
	SessionStatusRevoked   = "revoked"
)

// Errors reported while registering methods, setting policies and satisfying
// step-up requirements.
var (
	ErrInvalidRequest       = errors.New("invalid request")
	ErrMethodExists         = errors.New("authentication method already exists")
	ErrMethodUnknown        = errors.New("authentication method unknown")
	ErrPolicyUnknown        = errors.New("authentication policy unknown")
	ErrSessionExists        = errors.New("step-up session already exists")
	ErrSessionUnknown       = errors.New("step-up session unknown")
	ErrSessionRevoked       = errors.New("step-up session revoked")
	ErrInsufficientStrength = errors.New("authentication method below the policy minimum")
	ErrDowngrade            = errors.New("authentication method weaker than the current grant")
	ErrVersionConflict      = errors.New("version conflict")
	ErrBadSnapshot          = errors.New("malformed step-up snapshot")
)

// StepupConfig carries the strongest accepted method and the lifetime of one
// satisfaction grant.
type StepupConfig struct {
	MaxStrength int
	GrantTTL    time.Duration
}

// StepupMethod is one registered authentication method.
type StepupMethod struct {
	MethodID string
	Strength int
}

// StepupPolicy is one minimum-strength policy.
type StepupPolicy struct {
	PolicyID    string
	MinStrength int
	Revision    int
}

// StepupSession is one session that must satisfy a policy.
type StepupSession struct {
	SessionID   string
	PolicyID    string
	Status      string
	MethodID    string
	Strength    int
	Version     int
	SatisfiedAt time.Time
	ExpiresAt   time.Time
}

// StepupStats reports the current ladder occupancy.
type StepupStats struct {
	Methods   int
	Policies  int
	Sessions  int
	Pending   int
	Satisfied int
	Expired   int
	Revoked   int
}

// policyRecord is the mutable state behind one StepupPolicy.
type policyRecord struct {
	min      int
	revision int
}

// sessionRecord is the mutable state behind one StepupSession. The opening
// instant is retained in snapshots alongside satisfaction and expiry
// instants even though the public StepupSession exposes only the latter two.
type sessionRecord struct {
	sessionID   string
	policyID    string
	status      string
	methodID    string
	strength    int
	version     int
	createdAt   time.Time
	satisfiedAt time.Time
	expiresAt   time.Time
}

func (s *sessionRecord) view() StepupSession {
	return StepupSession{
		SessionID:   s.sessionID,
		PolicyID:    s.policyID,
		Status:      s.status,
		MethodID:    s.methodID,
		Strength:    s.strength,
		Version:     s.version,
		SatisfiedAt: s.satisfiedAt,
		ExpiresAt:   s.expiresAt,
	}
}

// StepupStrengthLadder owns methods, minimum-strength policies and the
// sessions whose strength requirement they describe. All state is guarded by
// a single mutex so that version-checked satisfaction attempts are atomic.
type StepupStrengthLadder struct {
	cfg      StepupConfig
	now      time.Time
	mu       sync.Mutex
	methods  map[string]int
	policies map[string]*policyRecord
	sessions map[string]*sessionRecord
}

// NewStepupStrengthLadder builds an empty ladder with the given limits.
func NewStepupStrengthLadder(cfg StepupConfig) *StepupStrengthLadder {
	return &StepupStrengthLadder{
		cfg:      cfg,
		methods:  make(map[string]int),
		policies: make(map[string]*policyRecord),
		sessions: make(map[string]*sessionRecord),
	}
}

// Config returns the limits the ladder was built with.
func (l *StepupStrengthLadder) Config() StepupConfig {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.cfg
}

// SetNow moves the module clock used for grants and expiry checks.
func (l *StepupStrengthLadder) SetNow(now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.now = now
}

func identifierPresent(id string) bool {
	return strings.TrimSpace(id) != ""
}

// effectiveStatus applies the module clock to a stored status. A satisfied
// grant whose expiry instant has been reached (now >= ExpiresAt) is reported
// as expired; the version is untouched. It is a pure projection and callers
// hold l.mu.
func (l *StepupStrengthLadder) effectiveStatus(s *sessionRecord) string {
	if s.status == SessionStatusSatisfied && !l.now.Before(s.expiresAt) {
		return SessionStatusExpired
	}
	return s.status
}

// refreshExpiry persists the clock-driven satisfied -> expired transition.
// The transition is not a new satisfaction, so it never bumps the version.
// Callers hold l.mu.
func (l *StepupStrengthLadder) refreshExpiry(s *sessionRecord) {
	if s.status == SessionStatusSatisfied && !l.now.Before(s.expiresAt) {
		s.status = SessionStatusExpired
	}
}

// RegisterMethod registers one authentication method with a fixed strength.
func (l *StepupStrengthLadder) RegisterMethod(methodID string, strength int) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !identifierPresent(methodID) || strength < 1 || strength > l.cfg.MaxStrength {
		return ErrInvalidRequest
	}
	if _, exists := l.methods[methodID]; exists {
		return ErrMethodExists
	}
	l.methods[methodID] = strength
	return nil
}

// MethodStrength returns the strength of one method.
func (l *StepupStrengthLadder) MethodStrength(methodID string) (int, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	strength, ok := l.methods[methodID]
	return strength, ok
}

// AdjustPolicy creates one policy or changes its minimum strength. A changed
// floor gets a new revision; repeating the same floor is a no-op.
func (l *StepupStrengthLadder) AdjustPolicy(policyID string, minStrength int) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !identifierPresent(policyID) || minStrength < 1 || minStrength > l.cfg.MaxStrength {
		return ErrInvalidRequest
	}
	policy, exists := l.policies[policyID]
	if !exists {
		l.policies[policyID] = &policyRecord{min: minStrength, revision: 1}
		return nil
	}
	if policy.min == minStrength {
		return nil
	}
	policy.min = minStrength
	policy.revision++
	l.evictBelowFloor(policyID, minStrength)
	return nil
}

// evictBelowFloor invalidates active grants that no longer meet the new
// floor. Affected sessions return to pending with an incremented version and
// their recorded grant is cleared, so the old method cannot keep working.
// Lowering the floor never matches an active grant and never auto-satisfies
// a session. Callers hold l.mu.
func (l *StepupStrengthLadder) evictBelowFloor(policyID string, minStrength int) {
	for _, session := range l.sessions {
		if session.policyID != policyID {
			continue
		}
		if l.effectiveStatus(session) != SessionStatusSatisfied {
			continue
		}
		if session.strength >= minStrength {
			continue
		}
		session.status = SessionStatusPending
		session.methodID = ""
		session.strength = 0
		session.satisfiedAt = time.Time{}
		session.expiresAt = time.Time{}
		session.version++
	}
}

// PolicyMin returns the current minimum strength of one policy.
func (l *StepupStrengthLadder) PolicyMin(policyID string) (int, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	policy, ok := l.policies[policyID]
	if !ok {
		return 0, false
	}
	return policy.min, true
}

// PolicyRevision returns the current revision of one policy.
func (l *StepupStrengthLadder) PolicyRevision(policyID string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	if policy, ok := l.policies[policyID]; ok {
		return policy.revision
	}
	return 0
}

// OpenSession creates one pending session bound to a policy.
func (l *StepupStrengthLadder) OpenSession(sessionID, policyID string) (StepupSession, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !identifierPresent(sessionID) || !identifierPresent(policyID) {
		return StepupSession{}, ErrInvalidRequest
	}
	if _, ok := l.policies[policyID]; !ok {
		return StepupSession{}, ErrPolicyUnknown
	}
	if _, exists := l.sessions[sessionID]; exists {
		return StepupSession{}, ErrSessionExists
	}
	session := &sessionRecord{
		sessionID: sessionID,
		policyID:  policyID,
		status:    SessionStatusPending,
		version:   1,
		createdAt: l.now,
	}
	l.sessions[sessionID] = session
	return session.view(), nil
}

// Satisfy presents one method for a session and records the grant when the
// method meets the policy minimum. The mutex plus the version token make
// concurrent attempts on the same version atomic: only one can commit.
func (l *StepupStrengthLadder) Satisfy(sessionID, methodID string, version int) (StepupSession, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	session, ok := l.sessions[sessionID]
	if !ok {
		return StepupSession{}, ErrSessionUnknown
	}
	if session.status == SessionStatusRevoked {
		return StepupSession{}, ErrSessionRevoked
	}
	if session.version != version {
		return StepupSession{}, ErrVersionConflict
	}
	methodStrength, registered := l.methods[methodID]
	if !registered {
		return StepupSession{}, ErrMethodUnknown
	}
	minStrength := l.policies[session.policyID].min

	effectiveStatus := l.effectiveStatus(session)

	if methodStrength < minStrength {
		return StepupSession{}, ErrInsufficientStrength
	}
	if effectiveStatus == SessionStatusSatisfied && methodStrength < session.strength {
		return StepupSession{}, ErrDowngrade
	}

	session.status = SessionStatusSatisfied
	session.methodID = methodID
	session.strength = methodStrength
	session.satisfiedAt = l.now
	session.expiresAt = l.now.Add(l.cfg.GrantTTL)
	session.version++
	return session.view(), nil
}

// Check returns the current effective state of one session.
func (l *StepupStrengthLadder) Check(sessionID string) (StepupSession, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	session, ok := l.sessions[sessionID]
	if !ok {
		return StepupSession{}, false
	}
	l.refreshExpiry(session)
	return session.view(), true
}

// Revoke permanently revokes one session. Revoking an already revoked
// session is accepted and leaves the record unchanged.
func (l *StepupStrengthLadder) Revoke(sessionID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	session, ok := l.sessions[sessionID]
	if !ok {
		return ErrSessionUnknown
	}
	if session.status == SessionStatusRevoked {
		return nil
	}
	session.status = SessionStatusRevoked
	session.version++
	return nil
}

// Stats reports method, policy and session counts by effective status.
func (l *StepupStrengthLadder) Stats() StepupStats {
	l.mu.Lock()
	defer l.mu.Unlock()
	stats := StepupStats{
		Methods:  len(l.methods),
		Policies: len(l.policies),
		Sessions: len(l.sessions),
	}
	for _, session := range l.sessions {
		switch l.effectiveStatus(session) {
		case SessionStatusPending:
			stats.Pending++
		case SessionStatusSatisfied:
			stats.Satisfied++
		case SessionStatusExpired:
			stats.Expired++
		case SessionStatusRevoked:
			stats.Revoked++
		}
	}
	return stats
}

// Snapshot format marker and schema version.
const (
	snapshotMagic   = "gsb/batch60-go-safety-auth-05/stepup-strength-ladder"
	snapshotVersion = 1
)

// snapshotFile is the serialized representation of the whole ladder.
type snapshotFile struct {
	Magic    string            `json:"magic"`
	Version  int               `json:"version"`
	Config   StepupConfig      `json:"config"`
	Clock    time.Time         `json:"clock"`
	Methods  []StepupMethod    `json:"methods"`
	Policies []StepupPolicy    `json:"policies"`
	Sessions []snapshotSession `json:"sessions"`
}

// snapshotSession preserves the session state together with the opening,
// satisfaction and expiry instants.
type snapshotSession struct {
	SessionID   string    `json:"session_id"`
	PolicyID    string    `json:"policy_id"`
	Status      string    `json:"status"`
	MethodID    string    `json:"method_id"`
	Strength    int       `json:"strength"`
	Version     int       `json:"version"`
	CreatedAt   time.Time `json:"created_at"`
	SatisfiedAt time.Time `json:"satisfied_at"`
	ExpiresAt   time.Time `json:"expires_at"`
}

// Snapshot exports methods, policies and sessions, including revisions and
// every timestamp.
func (l *StepupStrengthLadder) Snapshot() ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	snapshot := snapshotFile{
		Magic:    snapshotMagic,
		Version:  snapshotVersion,
		Config:   l.cfg,
		Clock:    l.now,
		Methods:  make([]StepupMethod, 0, len(l.methods)),
		Policies: make([]StepupPolicy, 0, len(l.policies)),
		Sessions: make([]snapshotSession, 0, len(l.sessions)),
	}
	for methodID, strength := range l.methods {
		snapshot.Methods = append(snapshot.Methods, StepupMethod{MethodID: methodID, Strength: strength})
	}
	for policyID, policy := range l.policies {
		snapshot.Policies = append(snapshot.Policies, StepupPolicy{
			PolicyID:    policyID,
			MinStrength: policy.min,
			Revision:    policy.revision,
		})
	}
	for _, session := range l.sessions {
		snapshot.Sessions = append(snapshot.Sessions, snapshotSession{
			SessionID:   session.sessionID,
			PolicyID:    session.policyID,
			Status:      session.status,
			MethodID:    session.methodID,
			Strength:    session.strength,
			Version:     session.version,
			CreatedAt:   session.createdAt,
			SatisfiedAt: session.satisfiedAt,
			ExpiresAt:   session.expiresAt,
		})
	}
	sort.Slice(snapshot.Methods, func(i, j int) bool {
		return snapshot.Methods[i].MethodID < snapshot.Methods[j].MethodID
	})
	sort.Slice(snapshot.Policies, func(i, j int) bool {
		return snapshot.Policies[i].PolicyID < snapshot.Policies[j].PolicyID
	})
	sort.Slice(snapshot.Sessions, func(i, j int) bool {
		return snapshot.Sessions[i].SessionID < snapshot.Sessions[j].SessionID
	})
	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the whole ladder state from a snapshot. The payload is
// decoded and validated before the live ladder is touched, so an empty or
// unrecognizable payload returns ErrBadSnapshot and leaves the ladder
// unchanged.
func (l *StepupStrengthLadder) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var snapshot snapshotFile
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Magic != snapshotMagic || snapshot.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if err := validateSnapshot(snapshot); err != nil {
		return ErrBadSnapshot
	}

	methods := make(map[string]int, len(snapshot.Methods))
	for _, method := range snapshot.Methods {
		if _, duplicate := methods[method.MethodID]; duplicate {
			return ErrBadSnapshot
		}
		methods[method.MethodID] = method.Strength
	}
	policies := make(map[string]*policyRecord, len(snapshot.Policies))
	for _, policy := range snapshot.Policies {
		if _, duplicate := policies[policy.PolicyID]; duplicate {
			return ErrBadSnapshot
		}
		policies[policy.PolicyID] = &policyRecord{min: policy.MinStrength, revision: policy.Revision}
	}
	sessions := make(map[string]*sessionRecord, len(snapshot.Sessions))
	for _, entry := range snapshot.Sessions {
		if _, duplicate := sessions[entry.SessionID]; duplicate {
			return ErrBadSnapshot
		}
		sessions[entry.SessionID] = &sessionRecord{
			sessionID:   entry.SessionID,
			policyID:    entry.PolicyID,
			status:      entry.Status,
			methodID:    entry.MethodID,
			strength:    entry.Strength,
			version:     entry.Version,
			createdAt:   entry.CreatedAt,
			satisfiedAt: entry.SatisfiedAt,
			expiresAt:   entry.ExpiresAt,
		}
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	l.cfg = snapshot.Config
	l.now = snapshot.Clock
	l.methods = methods
	l.policies = policies
	l.sessions = sessions
	return nil
}

// validateSnapshot checks the structural identity of a decoded payload. Only
// snapshots carrying the magic marker and schema version reach this point.
func validateSnapshot(snapshot snapshotFile) error {
	knownStatus := map[string]bool{
		SessionStatusPending:   true,
		SessionStatusSatisfied: true,
		SessionStatusExpired:   true,
		SessionStatusRevoked:   true,
	}
	policyIDs := make(map[string]bool, len(snapshot.Policies))
	for _, policy := range snapshot.Policies {
		if !identifierPresent(policy.PolicyID) || policy.MinStrength < 1 || policy.Revision < 1 {
			return ErrBadSnapshot
		}
		policyIDs[policy.PolicyID] = true
	}
	for _, method := range snapshot.Methods {
		if !identifierPresent(method.MethodID) || method.Strength < 1 {
			return ErrBadSnapshot
		}
		if snapshot.Config.MaxStrength >= 1 && method.Strength > snapshot.Config.MaxStrength {
			return ErrBadSnapshot
		}
	}
	for _, session := range snapshot.Sessions {
		if !identifierPresent(session.SessionID) || !knownStatus[session.Status] {
			return ErrBadSnapshot
		}
		if !policyIDs[session.PolicyID] {
			return ErrBadSnapshot
		}
		if session.Version < 1 {
			return ErrBadSnapshot
		}
	}
	return nil
}
