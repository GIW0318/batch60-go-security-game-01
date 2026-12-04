package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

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

const (
	defaultMaxDepth = 8
	snapshotMagic   = "gsb-batch60-go-safety-net-10/chain-path-builder"
	snapshotVersion = 1
)

type certificateIdentity struct {
	subject string
	keyID   string
}

type snapshotPayload struct {
	Magic        string        `json:"magic"`
	Version      int           `json:"version"`
	Now          int64         `json:"now"`
	Certificates []Certificate `json:"certificates"`
	Anchors      []string      `json:"anchors"`
	Builds       int           `json:"builds"`
	Selections   int           `json:"selections"`
}

// ChainPathBuilder owns the certificate store, trust anchor set and the
// deterministic candidate path builder.
type ChainPathBuilder struct {
	cfg        ChainConfig
	now        int64
	mu         sync.Mutex
	certs      map[string]Certificate
	anchors    map[string]struct{}
	builds     int
	selections int
}

// NewChainPathBuilder builds an empty builder with the given depth bound.
func NewChainPathBuilder(cfg ChainConfig) *ChainPathBuilder {
	return &ChainPathBuilder{
		cfg:     cfg,
		certs:   make(map[string]Certificate),
		anchors: make(map[string]struct{}),
	}
}

// Config returns the depth bound the builder was created with.
func (b *ChainPathBuilder) Config() ChainConfig {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.cfg
}

// SetNow moves the logical clock used for certificate validity checks.
func (b *ChainPathBuilder) SetNow(unixSeconds int64) {
	b.mu.Lock()
	b.now = unixSeconds
	b.mu.Unlock()
}

// AddCertificate registers one certificate.
func (b *ChainPathBuilder) AddCertificate(cert Certificate) error {
	if !isWellFormedCertificate(cert) {
		return ErrInvalidCertificate
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, exists := b.certs[cert.ID]; exists {
		return ErrCertificateExists
	}
	b.certs[cert.ID] = cert
	return nil
}

// RemoveCertificate removes one certificate and drops it from the trust anchor
// set when it was an anchor.
func (b *ChainPathBuilder) RemoveCertificate(certID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, exists := b.certs[certID]; !exists {
		return ErrCertificateNotFound
	}
	delete(b.certs, certID)
	delete(b.anchors, certID)
	return nil
}

// SetTrustAnchors replaces the whole trust anchor set.
func (b *ChainPathBuilder) SetTrustAnchors(ids []string) error {
	for _, id := range ids {
		if strings.TrimSpace(id) == "" {
			return ErrInvalidRequest
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, id := range ids {
		if _, exists := b.certs[id]; !exists {
			return ErrCertificateNotFound
		}
	}
	nextAnchors := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		nextAnchors[id] = struct{}{}
	}
	b.anchors = nextAnchors
	return nil
}

// TrustAnchors returns the current trust anchor IDs in sorted order.
func (b *ChainPathBuilder) TrustAnchors() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return sortedAnchorIDs(b.anchors)
}

// BuildChains returns every valid chain that starts at the leaf.
func (b *ChainPathBuilder) BuildChains(leafID string) ([]ChainPath, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if strings.TrimSpace(leafID) == "" {
		return nil, ErrInvalidRequest
	}
	if _, exists := b.certs[leafID]; !exists {
		return nil, ErrCertificateNotFound
	}
	b.builds++
	return b.enumerateChainsLocked(leafID)
}

// SelectChain returns the shortest valid chain, breaking ties by ID order.
func (b *ChainPathBuilder) SelectChain(leafID string) (ChainPath, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	chains, err := b.enumerateChainsLocked(leafID)
	if err != nil {
		return ChainPath{}, err
	}
	b.selections++
	return chains[0], nil
}

// ValidateChain checks one explicit certificate sequence.
func (b *ChainPathBuilder) ValidateChain(ids []string) error {
	if len(ids) == 0 {
		return ErrInvalidRequest
	}
	b.mu.Lock()
	defer b.mu.Unlock()

	certs := make([]Certificate, len(ids))
	for index, id := range ids {
		cert, exists := b.certs[id]
		if !exists {
			return ErrCertificateNotFound
		}
		certs[index] = cert
	}

	for _, cert := range certs {
		if !certificateIsActive(cert, b.now) {
			return ErrCertificateExpired
		}
	}

	if len(ids) > b.effectiveMaxDepth() {
		return ErrChainInvalid
	}
	if _, anchored := b.anchors[ids[len(ids)-1]]; !anchored {
		return ErrChainInvalid
	}
	for index := 0; index+1 < len(ids); index++ {
		if certs[index].Issuer != certs[index+1].Subject {
			return ErrChainInvalid
		}
	}
	return nil
}

// Stats reports certificate, anchor, build and selection counts.
func (b *ChainPathBuilder) Stats() ChainStats {
	b.mu.Lock()
	defer b.mu.Unlock()
	return ChainStats{
		Certificates: len(b.certs),
		TrustAnchors: len(b.anchors),
		Builds:       b.builds,
		Selections:   b.selections,
	}
}

// Snapshot exports certificates, trust anchors, clock and counters.
func (b *ChainPathBuilder) Snapshot() ([]byte, error) {
	b.mu.Lock()
	payload := snapshotPayload{
		Magic:        snapshotMagic,
		Version:      snapshotVersion,
		Now:          b.now,
		Certificates: make([]Certificate, 0, len(b.certs)),
		Anchors:      sortedAnchorIDs(b.anchors),
		Builds:       b.builds,
		Selections:   b.selections,
	}
	for _, cert := range b.certs {
		payload.Certificates = append(payload.Certificates, cert)
	}
	sort.Slice(payload.Certificates, func(i, j int) bool {
		return payload.Certificates[i].ID < payload.Certificates[j].ID
	})
	b.mu.Unlock()

	data, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the whole builder state from a snapshot.
func (b *ChainPathBuilder) Restore(data []byte) error {
	if len(strings.TrimSpace(string(data))) == 0 {
		return ErrBadSnapshot
	}
	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Magic != snapshotMagic || payload.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	certs := make(map[string]Certificate, len(payload.Certificates))
	for _, cert := range payload.Certificates {
		if !isWellFormedCertificate(cert) {
			return ErrBadSnapshot
		}
		if _, duplicate := certs[cert.ID]; duplicate {
			return ErrBadSnapshot
		}
		certs[cert.ID] = cert
	}
	anchors := make(map[string]struct{}, len(payload.Anchors))
	for _, id := range payload.Anchors {
		if strings.TrimSpace(id) == "" {
			return ErrBadSnapshot
		}
		if _, registered := certs[id]; !registered {
			return ErrBadSnapshot
		}
		anchors[id] = struct{}{}
	}

	b.mu.Lock()
	b.certs = certs
	b.anchors = anchors
	b.now = payload.Now
	b.builds = payload.Builds
	b.selections = payload.Selections
	b.mu.Unlock()
	return nil
}

func (b *ChainPathBuilder) effectiveMaxDepth() int {
	if b.cfg.MaxDepth <= 0 {
		return defaultMaxDepth
	}
	return b.cfg.MaxDepth
}

func isWellFormedCertificate(cert Certificate) bool {
	return strings.TrimSpace(cert.ID) != "" &&
		strings.TrimSpace(cert.Subject) != "" &&
		strings.TrimSpace(cert.Issuer) != "" &&
		strings.TrimSpace(cert.KeyID) != "" &&
		cert.NotAfter > cert.NotBefore
}

func certificateIsActive(cert Certificate, now int64) bool {
	return cert.NotBefore <= now && now < cert.NotAfter
}

func sortedAnchorIDs(anchors map[string]struct{}) []string {
	ids := make([]string, 0, len(anchors))
	for id := range anchors {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func sortChainPaths(chains []ChainPath) {
	sort.Slice(chains, func(i, j int) bool {
		first, second := chains[i], chains[j]
		if len(first.IDs) != len(second.IDs) {
			return len(first.IDs) < len(second.IDs)
		}
		firstKey := strings.Join(first.IDs, ">")
		secondKey := strings.Join(second.IDs, ">")
		if firstKey != secondKey {
			return firstKey < secondKey
		}
		for index := 0; index < len(first.IDs); index++ {
			if first.IDs[index] != second.IDs[index] {
				return first.IDs[index] < second.IDs[index]
			}
		}
		return false
	})
}

// enumerateChainsLocked performs the deterministic depth-first walk over the
// issuer->subject graph. The caller must hold b.mu.
func (b *ChainPathBuilder) enumerateChainsLocked(leafID string) ([]ChainPath, error) {
	leaf, exists := b.certs[leafID]
	if !exists {
		return nil, ErrCertificateNotFound
	}
	now := b.now
	if !certificateIsActive(leaf, now) {
		return nil, ErrNoValidChain
	}

	maxDepth := b.effectiveMaxDepth()
	bySubject := make(map[string][]Certificate, len(b.certs))
	for _, cert := range b.certs {
		bySubject[cert.Subject] = append(bySubject[cert.Subject], cert)
	}
	for subject := range bySubject {
		candidates := bySubject[subject]
		sort.Slice(candidates, func(i, j int) bool {
			return candidates[i].ID < candidates[j].ID
		})
	}

	var chains []ChainPath
	pathIDs := make([]string, 0, maxDepth)
	pathCerts := make([]Certificate, 0, maxDepth)
	usedIDs := make(map[string]struct{})
	usedIdentities := make(map[certificateIdentity]struct{})

	var walk func(current Certificate)
	walk = func(current Certificate) {
		if _, isAnchor := b.anchors[current.ID]; isAnchor {
			ids := append(make([]string, 0, len(pathIDs)), pathIDs...)
			chains = append(chains, ChainPath{IDs: ids, Leaf: leafID, Root: current.ID})
			return
		}
		if len(pathCerts) >= maxDepth {
			return
		}

		for _, next := range bySubject[current.Issuer] {
			if !certificateIsActive(next, now) {
				continue
			}
			if _, repeated := usedIDs[next.ID]; repeated {
				continue
			}
			identity := certificateIdentity{subject: next.Subject, keyID: next.KeyID}
			if _, repeated := usedIdentities[identity]; repeated {
				continue
			}

			pathIDs = append(pathIDs, next.ID)
			pathCerts = append(pathCerts, next)
			usedIDs[next.ID] = struct{}{}
			usedIdentities[identity] = struct{}{}

			walk(next)

			delete(usedIDs, next.ID)
			delete(usedIdentities, identity)
			pathIDs = pathIDs[:len(pathIDs)-1]
			pathCerts = pathCerts[:len(pathCerts)-1]
		}
	}

	pathIDs = append(pathIDs, leaf.ID)
	pathCerts = append(pathCerts, leaf)
	usedIDs[leaf.ID] = struct{}{}
	usedIdentities[certificateIdentity{subject: leaf.Subject, keyID: leaf.KeyID}] = struct{}{}
	walk(leaf)

	if len(chains) == 0 {
		return nil, ErrNoValidChain
	}
	sortChainPaths(chains)
	return chains, nil
}
