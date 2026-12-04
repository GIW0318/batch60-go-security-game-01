package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering certificates, maintaining trust anchors
// and building or validating chain paths.
var (
	ErrInvalidRequest      = errors.New("invalid request")
	ErrInvalidCertificate  = errors.New("invalid certificate")
	ErrCertificateExists   = errors.New("certificate already exists")
	ErrCertificateNotFound = errors.New("certificate not found")
	ErrCertificateExpired  = errors.New("certificate not valid at current time")
	ErrNoValidChain        = errors.New("no valid chain")
	ErrChainInvalid        = errors.New("chain invalid")
	ErrBadSnapshot         = errors.New("malformed chain snapshot")
)

// ChainConfig carries the bound on the number of certificates in one chain.
// A non-positive value is treated as the default bound.
type ChainConfig struct {
	MaxDepth int
}

// Certificate is one linkable certificate. Subject and KeyID together identify
// one certificate identity; cross-signed variants keep the same identity.
type Certificate struct {
	ID        string
	Subject   string
	Issuer    string
	KeyID     string
	NotBefore int64
	NotAfter  int64
}

// ChainPath is one leaf-to-anchor chain in order.
type ChainPath struct {
	IDs  []string
	Leaf string
	Root string
}

// ChainStats reports the current builder occupancy and work counters.
type ChainStats struct {
	Certificates int
	TrustAnchors int
	Builds       int
	Selections   int
}

// ChainPathBuilder owns the certificate store, trust anchor set and the
// deterministic candidate path builder.
type ChainPathBuilder struct {
	cfg ChainConfig
	now int64
	mu  sync.Mutex
}

// NewChainPathBuilder builds an empty builder with the given depth bound.
func NewChainPathBuilder(cfg ChainConfig) *ChainPathBuilder {
	return &ChainPathBuilder{cfg: cfg}
}

// Config returns the depth bound the builder was created with.
func (b *ChainPathBuilder) Config() ChainConfig {
	return b.cfg
}

// SetNow moves the logical clock used for certificate validity checks.
func (b *ChainPathBuilder) SetNow(unixSeconds int64) {
	b.now = unixSeconds
}

// AddCertificate registers one certificate.
func (b *ChainPathBuilder) AddCertificate(cert Certificate) error {
	return errNotImplemented
}

// RemoveCertificate removes one certificate and drops it from the trust anchor
// set when it was an anchor.
func (b *ChainPathBuilder) RemoveCertificate(certID string) error {
	return errNotImplemented
}

// SetTrustAnchors replaces the whole trust anchor set.
func (b *ChainPathBuilder) SetTrustAnchors(ids []string) error {
	return errNotImplemented
}

// TrustAnchors returns the current trust anchor IDs in sorted order.
func (b *ChainPathBuilder) TrustAnchors() []string {
	return nil
}

// BuildChains returns every valid chain that starts at the leaf.
func (b *ChainPathBuilder) BuildChains(leafID string) ([]ChainPath, error) {
	return nil, errNotImplemented
}

// SelectChain returns the shortest valid chain, breaking ties by ID order.
func (b *ChainPathBuilder) SelectChain(leafID string) (ChainPath, error) {
	return ChainPath{}, errNotImplemented
}

// ValidateChain checks one explicit certificate sequence.
func (b *ChainPathBuilder) ValidateChain(ids []string) error {
	return errNotImplemented
}

// Stats reports certificate, anchor, build and selection counts.
func (b *ChainPathBuilder) Stats() ChainStats {
	return ChainStats{}
}

// Snapshot exports certificates, trust anchors, clock and counters.
func (b *ChainPathBuilder) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole builder state from a snapshot.
func (b *ChainPathBuilder) Restore(data []byte) error {
	return errNotImplemented
}
