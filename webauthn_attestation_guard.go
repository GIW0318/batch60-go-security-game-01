package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

// Errors reported while registering attestation records, checking
// certificate chains and moving trust states.
var (
	ErrInvalidRequest           = errors.New("invalid request")
	ErrInvalidAAGUID            = errors.New("invalid aaguid")
	ErrUnsupportedFormat        = errors.New("unsupported attestation format")
	ErrCredentialExists         = errors.New("attestation already registered")
	ErrAttestationNotFound      = errors.New("attestation not found")
	ErrAttestationBudget        = errors.New("attestation budget exhausted")
	ErrRootExists               = errors.New("trust root already exists")
	ErrRootUnknown              = errors.New("trust root unknown")
	ErrEmptyChain               = errors.New("empty certificate chain")
	ErrChainTooLong             = errors.New("certificate chain too long")
	ErrChainBroken              = errors.New("certificate chain broken")
	ErrSelfSignedChain          = errors.New("self signed certificate in chain")
	ErrUntrustedRoot            = errors.New("attestation root not trusted")
	ErrAAGUIDNotAllowed         = errors.New("aaguid not allowed")
	ErrUserPresenceRequired     = errors.New("user presence required")
	ErrUserVerificationRequired = errors.New("user verification required")
	ErrAttestationRejected      = errors.New("attestation already rejected")
	ErrAttestationRevoked       = errors.New("attestation revoked")
	ErrNotTrusted               = errors.New("attestation not trusted")
	ErrAlreadyVerified          = errors.New("attestation already verified")
	ErrAlreadyRevoked           = errors.New("attestation already revoked")
	ErrBadSnapshot              = errors.New("malformed attestation snapshot")
)

const (
	statusPending  = "pending"
	statusTrusted  = "trusted"
	statusRejected = "rejected"
	statusRevoked  = "revoked"

	snapshotFormat  = "webauthn-attestation-guard"
	snapshotVersion = 1
)

// AttestationPolicy carries the trust rules applied to every registration
// and verification. A non-positive bound means no bound.
type AttestationPolicy struct {
	RequireUserVerification bool
	AllowedFormats          []string
	AllowedAAGUIDs          []string
	MaxPendingAttestations  int
	MaxChainLength          int
}

// TrustRoot is one registered trust anchor that certificate chains may end
// at.
type TrustRoot struct {
	RootID  string
	Subject string
	KeyID   string
}

// Certificate is one attestation chain entry. SignerKeyID names the key that
// issued this certificate, so child.Issuer and child.SignerKeyID must match
// parent.Subject and parent.KeyID.
type Certificate struct {
	Subject     string
	Issuer      string
	KeyID       string
	SignerKeyID string
	IsCA        bool
	SelfSigned  bool
}

// AuthenticatorFlags records what the authenticator asserted about the user.
type AuthenticatorFlags struct {
	UserPresent  bool
	UserVerified bool
}

// AttestationRecord is one registered credential together with its
// attestation inputs, trust state and timestamps.
type AttestationRecord struct {
	CredentialID string
	SubjectID    string
	AAGUID       string
	Format       string
	Flags        AuthenticatorFlags
	Chain        []Certificate
	Status       string
	RootID       string
	RegisteredAt time.Time
	VerifiedAt   time.Time
	RejectedAt   time.Time
	RevokedAt    time.Time
}

// AttestationStats reports the current trust state of the guard.
type AttestationStats struct {
	Total          int
	Pending        int
	Trusted        int
	Rejected       int
	Revoked        int
	TrustRoots     int
	AllowedAAGUIDs int
	Verifications  int
	Rejections     int
}

// WebauthnAttestationGuard owns the attestation policy, the trust root set,
// the AAGUID allow list and the registered attestation records.
type WebauthnAttestationGuard struct {
	cfg            AttestationPolicy
	now            time.Time
	mu             sync.Mutex
	roots          map[string]TrustRoot
	allowedAAGUIDs map[string]struct{}
	records        map[string]*AttestationRecord
	verifications  int
	rejections     int
}

// NewWebauthnAttestationGuard builds an empty guard with the given policy.
func NewWebauthnAttestationGuard(cfg AttestationPolicy) *WebauthnAttestationGuard {
	cfg = normalizePolicy(cfg)
	return &WebauthnAttestationGuard{
		cfg:            cfg,
		roots:          make(map[string]TrustRoot),
		allowedAAGUIDs: aaguidSet(cfg.AllowedAAGUIDs),
		records:        make(map[string]*AttestationRecord),
	}
}

// Config returns the policy currently in effect.
func (g *WebauthnAttestationGuard) Config() AttestationPolicy {
	g.mu.Lock()
	defer g.mu.Unlock()
	return copyPolicy(g.cfg)
}

// SetNow moves the module clock used for record timestamps.
func (g *WebauthnAttestationGuard) SetNow(now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.now = now
}

// AddTrustRoot registers one trust anchor used to anchor certificate chains.
func (g *WebauthnAttestationGuard) AddTrustRoot(root TrustRoot) error {
	root.RootID = strings.TrimSpace(root.RootID)
	if strings.TrimSpace(root.Subject) == "" || strings.TrimSpace(root.KeyID) == "" || root.RootID == "" {
		return ErrInvalidRequest
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.roots[root.RootID]; ok {
		return ErrRootExists
	}
	g.roots[root.RootID] = root
	return nil
}

// RemoveTrustRoot removes one trust anchor by identifier.
func (g *WebauthnAttestationGuard) RemoveTrustRoot(rootID string) error {
	rootID = strings.TrimSpace(rootID)
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.roots[rootID]; !ok {
		return ErrRootUnknown
	}
	delete(g.roots, rootID)
	return nil
}

// SetAllowedAAGUIDs replaces the authenticator model allow list.
func (g *WebauthnAttestationGuard) SetAllowedAAGUIDs(aaguids []string) error {
	list, err := strictAAGUIDs(aaguids)
	if err != nil {
		return err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.cfg.AllowedAAGUIDs = list
	g.allowedAAGUIDs = aaguidSet(list)
	return nil
}

// Register stores one attestation request in the pending state.
func (g *WebauthnAttestationGuard) Register(credentialID, subjectID, aaguid, format string, chain []Certificate, flags AuthenticatorFlags) (AttestationRecord, error) {
	credentialID = strings.TrimSpace(credentialID)
	subjectID = strings.TrimSpace(subjectID)
	aaguid = strings.ToLower(strings.TrimSpace(aaguid))
	format = strings.ToLower(strings.TrimSpace(format))

	if credentialID == "" || subjectID == "" {
		return AttestationRecord{}, ErrInvalidRequest
	}
	if !validAAGUID(aaguid) {
		return AttestationRecord{}, ErrInvalidAAGUID
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if !formatAllowed(format, g.cfg.AllowedFormats) {
		return AttestationRecord{}, ErrUnsupportedFormat
	}
	if _, ok := g.records[credentialID]; ok {
		return AttestationRecord{}, ErrCredentialExists
	}
	if g.cfg.MaxPendingAttestations > 0 && g.pendingLocked() >= g.cfg.MaxPendingAttestations {
		return AttestationRecord{}, ErrAttestationBudget
	}

	rec := &AttestationRecord{
		CredentialID: credentialID,
		SubjectID:    subjectID,
		AAGUID:       aaguid,
		Format:       format,
		Flags:        flags,
		Chain:        copyChain(chain),
		Status:       statusPending,
		RegisteredAt: g.now,
	}
	g.records[credentialID] = rec
	return copyRecord(rec), nil
}

// Verify checks one pending attestation and moves it to trusted or rejected.
func (g *WebauthnAttestationGuard) Verify(credentialID string) (AttestationRecord, error) {
	credentialID = strings.TrimSpace(credentialID)
	g.mu.Lock()
	defer g.mu.Unlock()

	rec, ok := g.records[credentialID]
	if !ok {
		return AttestationRecord{}, ErrAttestationNotFound
	}

	switch rec.Status {
	case statusPending:
	case statusTrusted:
		return copyRecord(rec), ErrAlreadyVerified
	case statusRejected:
		return copyRecord(rec), ErrAttestationRejected
	case statusRevoked:
		return copyRecord(rec), ErrAttestationRevoked
	default:
		return AttestationRecord{}, ErrAttestationNotFound
	}

	if !formatAllowed(rec.Format, g.cfg.AllowedFormats) {
		return g.rejectLocked(rec, ErrUnsupportedFormat)
	}

	rootID, err := g.validateChainLocked(rec)
	if err != nil {
		return g.rejectLocked(rec, err)
	}

	rec.Status = statusTrusted
	rec.RootID = rootID
	rec.VerifiedAt = g.now
	g.verifications++
	return copyRecord(rec), nil
}

// Revoke moves one trusted attestation to the terminal revoked state.
func (g *WebauthnAttestationGuard) Revoke(credentialID string) error {
	credentialID = strings.TrimSpace(credentialID)
	g.mu.Lock()
	defer g.mu.Unlock()

	rec, ok := g.records[credentialID]
	if !ok {
		return ErrAttestationNotFound
	}
	switch rec.Status {
	case statusTrusted:
	case statusPending:
		return ErrNotTrusted
	case statusRejected:
		return ErrAttestationRejected
	case statusRevoked:
		return ErrAlreadyRevoked
	default:
		return ErrAttestationNotFound
	}

	rec.Status = statusRevoked
	rec.RevokedAt = g.now
	return nil
}

// Lookup returns one attestation record copy.
func (g *WebauthnAttestationGuard) Lookup(credentialID string) (AttestationRecord, bool) {
	credentialID = strings.TrimSpace(credentialID)
	g.mu.Lock()
	defer g.mu.Unlock()
	rec, ok := g.records[credentialID]
	if !ok {
		return AttestationRecord{}, false
	}
	return copyRecord(rec), true
}

// List returns every attestation record of one subject ordered by credential
// identifier.
func (g *WebauthnAttestationGuard) List(subjectID string) []AttestationRecord {
	subjectID = strings.TrimSpace(subjectID)
	g.mu.Lock()
	defer g.mu.Unlock()

	out := make([]AttestationRecord, 0, len(g.records))
	for _, rec := range g.records {
		if rec.SubjectID == subjectID {
			out = append(out, copyRecord(rec))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CredentialID < out[j].CredentialID
	})
	return out
}

// Stats reports record counts, policy sizes and verification counters.
func (g *WebauthnAttestationGuard) Stats() AttestationStats {
	g.mu.Lock()
	defer g.mu.Unlock()

	stats := AttestationStats{
		Total:          len(g.records),
		TrustRoots:     len(g.roots),
		AllowedAAGUIDs: len(g.cfg.AllowedAAGUIDs),
		Verifications:  g.verifications,
		Rejections:     g.rejections,
	}
	for _, rec := range g.records {
		switch rec.Status {
		case statusPending:
			stats.Pending++
		case statusTrusted:
			stats.Trusted++
		case statusRejected:
			stats.Rejected++
		case statusRevoked:
			stats.Revoked++
		}
	}
	return stats
}

type snapshotPayload struct {
	Format        string              `json:"format"`
	Version       int                 `json:"version"`
	Policy        AttestationPolicy   `json:"policy"`
	TrustRoots    []TrustRoot         `json:"trust_roots"`
	Records       []AttestationRecord `json:"records"`
	Verifications int                 `json:"verifications"`
	Rejections    int                 `json:"rejections"`
}

// Snapshot exports the policy, trust roots, allow list and every record.
func (g *WebauthnAttestationGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	payload := snapshotPayload{
		Format:        snapshotFormat,
		Version:       snapshotVersion,
		Policy:        copyPolicy(g.cfg),
		TrustRoots:    make([]TrustRoot, 0, len(g.roots)),
		Records:       make([]AttestationRecord, 0, len(g.records)),
		Verifications: g.verifications,
		Rejections:    g.rejections,
	}
	for _, root := range g.roots {
		payload.TrustRoots = append(payload.TrustRoots, root)
	}
	sort.Slice(payload.TrustRoots, func(i, j int) bool {
		return payload.TrustRoots[i].RootID < payload.TrustRoots[j].RootID
	})
	for _, rec := range g.records {
		payload.Records = append(payload.Records, copyRecord(rec))
	}
	sort.Slice(payload.Records, func(i, j int) bool {
		return payload.Records[i].CredentialID < payload.Records[j].CredentialID
	})
	return json.Marshal(payload)
}

// Restore replaces the whole guard state from a snapshot.
func (g *WebauthnAttestationGuard) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Format != snapshotFormat || payload.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	policy, err := strictPolicy(payload.Policy)
	if err != nil {
		return ErrBadSnapshot
	}

	roots := make(map[string]TrustRoot, len(payload.TrustRoots))
	for _, root := range payload.TrustRoots {
		root.RootID = strings.TrimSpace(root.RootID)
		if root.RootID == "" || strings.TrimSpace(root.Subject) == "" || strings.TrimSpace(root.KeyID) == "" {
			return ErrBadSnapshot
		}
		if _, ok := roots[root.RootID]; ok {
			return ErrBadSnapshot
		}
		roots[root.RootID] = root
	}

	records := make(map[string]*AttestationRecord, len(payload.Records))
	for _, rec := range payload.Records {
		rec.CredentialID = strings.TrimSpace(rec.CredentialID)
		if rec.CredentialID == "" || !knownStatus(rec.Status) {
			return ErrBadSnapshot
		}
		if _, ok := records[rec.CredentialID]; ok {
			return ErrBadSnapshot
		}
		rec.Chain = copyChain(rec.Chain)
		recCopy := rec
		records[rec.CredentialID] = &recCopy
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.cfg = policy
	g.roots = roots
	g.allowedAAGUIDs = aaguidSet(policy.AllowedAAGUIDs)
	g.records = records
	g.verifications = payload.Verifications
	g.rejections = payload.Rejections
	return nil
}

func (g *WebauthnAttestationGuard) pendingLocked() int {
	n := 0
	for _, rec := range g.records {
		if rec.Status == statusPending {
			n++
		}
	}
	return n
}

func (g *WebauthnAttestationGuard) rejectLocked(rec *AttestationRecord, cause error) (AttestationRecord, error) {
	rec.Status = statusRejected
	rec.RejectedAt = g.now
	g.rejections++
	return copyRecord(rec), cause
}

func (g *WebauthnAttestationGuard) validateChainLocked(rec *AttestationRecord) (string, error) {
	chain := rec.Chain
	if len(chain) == 0 {
		return "", ErrEmptyChain
	}
	if g.cfg.MaxChainLength > 0 && len(chain) > g.cfg.MaxChainLength {
		return "", ErrChainTooLong
	}
	for _, cert := range chain {
		if selfSigned(cert) {
			return "", ErrSelfSignedChain
		}
	}
	for i := 0; i+1 < len(chain); i++ {
		if chain[i].Issuer != chain[i+1].Subject || chain[i].SignerKeyID != chain[i+1].KeyID {
			return "", ErrChainBroken
		}
	}

	root, ok := g.matchRootLocked(chain[len(chain)-1])
	if !ok {
		return "", ErrUntrustedRoot
	}
	if _, ok := g.allowedAAGUIDs[rec.AAGUID]; !ok {
		return "", ErrAAGUIDNotAllowed
	}
	if !rec.Flags.UserPresent {
		return "", ErrUserPresenceRequired
	}
	if g.cfg.RequireUserVerification && !rec.Flags.UserVerified {
		return "", ErrUserVerificationRequired
	}
	return root.RootID, nil
}

func (g *WebauthnAttestationGuard) matchRootLocked(cert Certificate) (TrustRoot, bool) {
	var best TrustRoot
	found := false
	for _, root := range g.roots {
		if root.Subject == cert.Issuer && root.KeyID == cert.SignerKeyID {
			if !found || root.RootID < best.RootID {
				best = root
				found = true
			}
		}
	}
	return best, found
}

func selfSigned(cert Certificate) bool {
	if cert.SelfSigned {
		return true
	}
	return cert.Subject != "" && cert.Issuer != "" && cert.KeyID != "" && cert.SignerKeyID != "" &&
		cert.Subject == cert.Issuer && cert.KeyID == cert.SignerKeyID
}

func formatAllowed(format string, allowed []string) bool {
	format = strings.ToLower(strings.TrimSpace(format))
	for _, candidate := range allowed {
		if strings.ToLower(strings.TrimSpace(candidate)) == format {
			return true
		}
	}
	return false
}

func validAAGUID(aaguid string) bool {
	if len(aaguid) != 32 {
		return false
	}
	for _, r := range aaguid {
		switch {
		case r >= '0' && r <= '9':
		case r >= 'a' && r <= 'f':
		default:
			return false
		}
	}
	return true
}

func strictAAGUIDs(aaguids []string) ([]string, error) {
	seen := make(map[string]struct{}, len(aaguids))
	out := make([]string, 0, len(aaguids))
	for _, raw := range aaguids {
		aaguid := strings.ToLower(strings.TrimSpace(raw))
		if !validAAGUID(aaguid) {
			return nil, ErrInvalidAAGUID
		}
		if _, ok := seen[aaguid]; ok {
			continue
		}
		seen[aaguid] = struct{}{}
		out = append(out, aaguid)
	}
	sort.Strings(out)
	return out, nil
}

func normalizeAAGUIDs(aaguids []string) []string {
	seen := make(map[string]struct{}, len(aaguids))
	out := make([]string, 0, len(aaguids))
	for _, raw := range aaguids {
		aaguid := strings.ToLower(strings.TrimSpace(raw))
		if !validAAGUID(aaguid) {
			continue
		}
		if _, ok := seen[aaguid]; ok {
			continue
		}
		seen[aaguid] = struct{}{}
		out = append(out, aaguid)
	}
	sort.Strings(out)
	return out
}

func normalizeFormats(formats []string) []string {
	seen := make(map[string]struct{}, len(formats))
	out := make([]string, 0, len(formats))
	for _, raw := range formats {
		format := strings.ToLower(strings.TrimSpace(raw))
		if format == "" {
			continue
		}
		if _, ok := seen[format]; ok {
			continue
		}
		seen[format] = struct{}{}
		out = append(out, format)
	}
	return out
}

func normalizePolicy(cfg AttestationPolicy) AttestationPolicy {
	cfg.AllowedFormats = normalizeFormats(cfg.AllowedFormats)
	cfg.AllowedAAGUIDs = normalizeAAGUIDs(cfg.AllowedAAGUIDs)
	return cfg
}

func strictPolicy(cfg AttestationPolicy) (AttestationPolicy, error) {
	list, err := strictAAGUIDs(cfg.AllowedAAGUIDs)
	if err != nil {
		return AttestationPolicy{}, err
	}
	cfg.AllowedFormats = normalizeFormats(cfg.AllowedFormats)
	cfg.AllowedAAGUIDs = list
	return cfg, nil
}

func aaguidSet(aaguids []string) map[string]struct{} {
	set := make(map[string]struct{}, len(aaguids))
	for _, aaguid := range aaguids {
		set[aaguid] = struct{}{}
	}
	return set
}

func copyPolicy(cfg AttestationPolicy) AttestationPolicy {
	cfg.AllowedFormats = copyStrings(cfg.AllowedFormats)
	cfg.AllowedAAGUIDs = copyStrings(cfg.AllowedAAGUIDs)
	return cfg
}

func copyStrings(in []string) []string {
	if in == nil {
		return nil
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}

func copyChain(in []Certificate) []Certificate {
	if in == nil {
		return nil
	}
	out := make([]Certificate, len(in))
	copy(out, in)
	return out
}

func copyRecord(rec *AttestationRecord) AttestationRecord {
	out := *rec
	out.Chain = copyChain(rec.Chain)
	return out
}

func knownStatus(status string) bool {
	switch status {
	case statusPending, statusTrusted, statusRejected, statusRevoked:
		return true
	default:
		return false
	}
}
