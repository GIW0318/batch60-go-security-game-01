package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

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
	cfg AttestationPolicy
	now time.Time
	mu  sync.Mutex
}

// NewWebauthnAttestationGuard builds an empty guard with the given policy.
func NewWebauthnAttestationGuard(cfg AttestationPolicy) *WebauthnAttestationGuard {
	return &WebauthnAttestationGuard{cfg: cfg}
}

// Config returns the policy currently in effect.
func (g *WebauthnAttestationGuard) Config() AttestationPolicy {
	return g.cfg
}

// SetNow moves the module clock used for record timestamps.
func (g *WebauthnAttestationGuard) SetNow(now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.now = now
}

// AddTrustRoot registers one trust anchor used to anchor certificate chains.
func (g *WebauthnAttestationGuard) AddTrustRoot(root TrustRoot) error {
	return errNotImplemented
}

// RemoveTrustRoot removes one trust anchor by identifier.
func (g *WebauthnAttestationGuard) RemoveTrustRoot(rootID string) error {
	return errNotImplemented
}

// SetAllowedAAGUIDs replaces the authenticator model allow list.
func (g *WebauthnAttestationGuard) SetAllowedAAGUIDs(aaguids []string) error {
	return errNotImplemented
}

// Register stores one attestation request in the pending state.
func (g *WebauthnAttestationGuard) Register(credentialID, subjectID, aaguid, format string, chain []Certificate, flags AuthenticatorFlags) (AttestationRecord, error) {
	return AttestationRecord{}, errNotImplemented
}

// Verify checks one pending attestation and moves it to trusted or rejected.
func (g *WebauthnAttestationGuard) Verify(credentialID string) (AttestationRecord, error) {
	return AttestationRecord{}, errNotImplemented
}

// Revoke moves one trusted attestation to the terminal revoked state.
func (g *WebauthnAttestationGuard) Revoke(credentialID string) error {
	return errNotImplemented
}

// Lookup returns one attestation record copy.
func (g *WebauthnAttestationGuard) Lookup(credentialID string) (AttestationRecord, bool) {
	return AttestationRecord{}, false
}

// List returns every attestation record of one subject ordered by credential
// identifier.
func (g *WebauthnAttestationGuard) List(subjectID string) []AttestationRecord {
	return nil
}

// Stats reports record counts, policy sizes and verification counters.
func (g *WebauthnAttestationGuard) Stats() AttestationStats {
	return AttestationStats{}
}

// Snapshot exports the policy, trust roots, allow list and every record.
func (g *WebauthnAttestationGuard) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole guard state from a snapshot.
func (g *WebauthnAttestationGuard) Restore(data []byte) error {
	return errNotImplemented
}
