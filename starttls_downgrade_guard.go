package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

// Errors reported while registering peers, tracking connections and enforcing
// the encryption policy for outbound mail delivery.
var (
	ErrInvalidRequest      = errors.New("invalid request")
	ErrPeerExists          = errors.New("peer already registered")
	ErrPeerUnknown         = errors.New("peer unknown")
	ErrConnectionExists    = errors.New("connection already open")
	ErrConnectionNotFound  = errors.New("connection not found")
	ErrConnectionRejected  = errors.New("connection rejected")
	ErrConnectionState     = errors.New("connection state does not allow this operation")
	ErrStarttlsUnavailable = errors.New("starttls not advertised")
	ErrTlsHandshake        = errors.New("tls handshake failed")
	ErrPlaintextRefused    = errors.New("plaintext delivery refused")
	ErrBadSnapshot         = errors.New("malformed starttls snapshot")
)

// EncryptionPolicy is the encryption requirement for one peer.
type EncryptionPolicy string

// Encryption policies.
const (
	EncryptionOptional EncryptionPolicy = "optional"
	EncryptionRequired EncryptionPolicy = "required"
)

// ConnectionState is the state of one outbound connection.
type ConnectionState string

// Connection states.
const (
	ConnectionPlain     ConnectionState = "plain"
	ConnectionEncrypted ConnectionState = "encrypted"
	ConnectionRejected  ConnectionState = "rejected"
)

const snapshotVersion = 1

// StarttlsConfig carries the default policy applied to newly registered peers.
type StarttlsConfig struct {
	DefaultPolicy EncryptionPolicy
}

// PeerInfo describes one registered peer and its advertised extensions.
type PeerInfo struct {
	Host       string
	Extensions []string
	Policy     EncryptionPolicy
}

// ConnectionInfo describes one open connection.
type ConnectionInfo struct {
	ID    string
	Host  string
	State ConnectionState
}

// StarttlsStats reports the peer and connection counts and the cumulative
// delivery count.
type StarttlsStats struct {
	Peers     int
	Open      int
	Encrypted int
	Rejected  int
	Delivered int
}

// peerRecord is the internal representation of a registered peer.
type peerRecord struct {
	host       string
	extensions []string
	policy     EncryptionPolicy
}

// advertises reports whether the peer announced the named extension.
func (p *peerRecord) advertises(extension string) bool {
	for _, advertised := range p.extensions {
		if advertised == extension {
			return true
		}
	}
	return false
}

// connectionRecord is the internal representation of an open connection.
type connectionRecord struct {
	id    string
	host  string
	state ConnectionState
}

// StarttlsDowngradeGuard owns peer capabilities, encryption policies and the
// state of every open connection.
type StarttlsDowngradeGuard struct {
	cfg         StarttlsConfig
	mu          sync.Mutex
	peers       map[string]*peerRecord
	connections map[string]*connectionRecord
	delivered   int
}

// NewStarttlsDowngradeGuard builds an empty guard with the given default
// policy.
func NewStarttlsDowngradeGuard(cfg StarttlsConfig) *StarttlsDowngradeGuard {
	return &StarttlsDowngradeGuard{
		cfg:         cfg,
		peers:       make(map[string]*peerRecord),
		connections: make(map[string]*connectionRecord),
	}
}

// Config returns the default policy the guard was built with.
func (g *StarttlsDowngradeGuard) Config() StarttlsConfig {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.cfg
}

// normalizePolicy maps any missing or unrecognized policy to optional
// encryption, which is the fail-open default for new peers.
func normalizePolicy(policy EncryptionPolicy) EncryptionPolicy {
	if policy == EncryptionRequired {
		return EncryptionRequired
	}
	return EncryptionOptional
}

// validPolicy reports whether policy is one of the accepted policies.
func validPolicy(policy EncryptionPolicy) bool {
	return policy == EncryptionOptional || policy == EncryptionRequired
}

// validState reports whether state is a known connection state.
func validState(state ConnectionState) bool {
	return state == ConnectionPlain || state == ConnectionEncrypted || state == ConnectionRejected
}

// normalizeExtensions trims whitespace, upper-cases, drops blanks, removes
// duplicates and sorts the extension names so the stored form is canonical.
func normalizeExtensions(extensions []string) []string {
	seen := make(map[string]struct{}, len(extensions))
	normalized := make([]string, 0, len(extensions))
	for _, extension := range extensions {
		name := strings.ToUpper(strings.TrimSpace(extension))
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		normalized = append(normalized, name)
	}
	sort.Strings(normalized)
	return normalized
}

// RegisterPeer records one peer and the extensions advertised in its greeting.
func (g *StarttlsDowngradeGuard) RegisterPeer(host string, extensions []string) error {
	if host == "" {
		return ErrInvalidRequest
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.peers[host]; ok {
		return ErrPeerExists
	}
	g.peers[host] = &peerRecord{
		host:       host,
		extensions: normalizeExtensions(extensions),
		policy:     normalizePolicy(g.cfg.DefaultPolicy),
	}
	return nil
}

// SetPolicy replaces the encryption policy of a registered peer.
func (g *StarttlsDowngradeGuard) SetPolicy(host string, policy EncryptionPolicy) error {
	if !validPolicy(policy) {
		return ErrInvalidRequest
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	peer, ok := g.peers[host]
	if !ok {
		return ErrPeerUnknown
	}
	peer.policy = policy
	return nil
}

// Peer returns one registered peer and a copy of its advertised extensions.
func (g *StarttlsDowngradeGuard) Peer(host string) (PeerInfo, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	peer, ok := g.peers[host]
	if !ok {
		return PeerInfo{}, false
	}
	return PeerInfo{
		Host:       peer.host,
		Extensions: append([]string(nil), peer.extensions...),
		Policy:     peer.policy,
	}, true
}

// Open starts a plaintext connection to a registered peer.
func (g *StarttlsDowngradeGuard) Open(connectionID, host string) error {
	if connectionID == "" || host == "" {
		return ErrInvalidRequest
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.peers[host]; !ok {
		return ErrPeerUnknown
	}
	if _, ok := g.connections[connectionID]; ok {
		return ErrConnectionExists
	}
	g.connections[connectionID] = &connectionRecord{
		id:    connectionID,
		host:  host,
		state: ConnectionPlain,
	}
	return nil
}

// StartTLS attempts to raise a plaintext connection to encrypted transport. A
// failed handshake (or a peer that does not advertise STARTTLS) rejects the
// connection when the peer policy requires encryption.
func (g *StarttlsDowngradeGuard) StartTLS(connectionID string, handshakeOK bool) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	conn, ok := g.connections[connectionID]
	if !ok {
		return ErrConnectionNotFound
	}
	switch conn.state {
	case ConnectionRejected:
		return ErrConnectionRejected
	case ConnectionEncrypted:
		return ErrConnectionState
	}

	peer := g.peers[conn.host]
	if !peer.advertises("STARTTLS") {
		if peer.policy == EncryptionRequired {
			conn.state = ConnectionRejected
		}
		return ErrStarttlsUnavailable
	}

	if handshakeOK {
		conn.state = ConnectionEncrypted
		return nil
	}

	if peer.policy == EncryptionRequired {
		conn.state = ConnectionRejected
	}
	return ErrTlsHandshake
}

// Deliver performs one delivery attempt. A plaintext connection to a peer that
// requires encryption is rejected and never counted as delivered.
func (g *StarttlsDowngradeGuard) Deliver(connectionID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	conn, ok := g.connections[connectionID]
	if !ok {
		return ErrConnectionNotFound
	}
	switch conn.state {
	case ConnectionRejected:
		return ErrConnectionRejected
	case ConnectionEncrypted:
		g.delivered++
		return nil
	}

	peer := g.peers[conn.host]
	if peer.policy == EncryptionRequired {
		conn.state = ConnectionRejected
		return ErrPlaintextRefused
	}
	g.delivered++
	return nil
}

// Close drops an open connection.
func (g *StarttlsDowngradeGuard) Close(connectionID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.connections[connectionID]; !ok {
		return ErrConnectionNotFound
	}
	delete(g.connections, connectionID)
	return nil
}

// Connection returns the state of one open connection.
func (g *StarttlsDowngradeGuard) Connection(connectionID string) (ConnectionInfo, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	conn, ok := g.connections[connectionID]
	if !ok {
		return ConnectionInfo{}, false
	}
	return ConnectionInfo{ID: conn.id, Host: conn.host, State: conn.state}, true
}

// Stats reports the peer, open, encrypted, rejected and delivered counts.
func (g *StarttlsDowngradeGuard) Stats() StarttlsStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	stats := StarttlsStats{
		Peers:     len(g.peers),
		Open:      len(g.connections),
		Delivered: g.delivered,
	}
	for _, conn := range g.connections {
		switch conn.state {
		case ConnectionEncrypted:
			stats.Encrypted++
		case ConnectionRejected:
			stats.Rejected++
		}
	}
	return stats
}

// Snapshot exports peers, extensions, policies, connections and the delivery
// count.
func (g *StarttlsDowngradeGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	snap := starttlsSnapshot{
		Version:     snapshotVersion,
		Config:      g.cfg,
		Delivered:   g.delivered,
		Peers:       make([]starttlsPeer, 0, len(g.peers)),
		Connections: make([]ConnectionInfo, 0, len(g.connections)),
	}
	for _, peer := range g.peers {
		snap.Peers = append(snap.Peers, starttlsPeer{
			Host:       peer.host,
			Extensions: append([]string(nil), peer.extensions...),
			Policy:     peer.policy,
		})
	}
	for _, conn := range g.connections {
		snap.Connections = append(snap.Connections, ConnectionInfo{
			ID:    conn.id,
			Host:  conn.host,
			State: conn.state,
		})
	}
	sort.Slice(snap.Peers, func(i, j int) bool { return snap.Peers[i].Host < snap.Peers[j].Host })
	sort.Slice(snap.Connections, func(i, j int) bool {
		return snap.Connections[i].ID < snap.Connections[j].ID
	})
	return json.Marshal(snap)
}

// Restore replaces the whole guard state from a snapshot. Any malformed
// snapshot is rejected before the current state is touched.
func (g *StarttlsDowngradeGuard) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var snap starttlsSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Version != snapshotVersion || snap.Delivered < 0 {
		return ErrBadSnapshot
	}

	peers := make(map[string]*peerRecord, len(snap.Peers))
	for _, serialized := range snap.Peers {
		if serialized.Host == "" {
			return ErrBadSnapshot
		}
		if _, ok := peers[serialized.Host]; ok {
			return ErrBadSnapshot
		}
		if !validPolicy(serialized.Policy) {
			return ErrBadSnapshot
		}
		peers[serialized.Host] = &peerRecord{
			host:       serialized.Host,
			extensions: normalizeExtensions(serialized.Extensions),
			policy:     serialized.Policy,
		}
	}

	connections := make(map[string]*connectionRecord, len(snap.Connections))
	for _, serialized := range snap.Connections {
		if serialized.ID == "" || serialized.Host == "" {
			return ErrBadSnapshot
		}
		if _, ok := connections[serialized.ID]; ok {
			return ErrBadSnapshot
		}
		if !validState(serialized.State) {
			return ErrBadSnapshot
		}
		if _, ok := peers[serialized.Host]; !ok {
			return ErrBadSnapshot
		}
		connections[serialized.ID] = &connectionRecord{
			id:    serialized.ID,
			host:  serialized.Host,
			state: serialized.State,
		}
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.cfg = snap.Config
	g.peers = peers
	g.connections = connections
	g.delivered = snap.Delivered
	return nil
}

// starttlsSnapshot is the serialized form of the guard.
type starttlsSnapshot struct {
	Version     int              `json:"version"`
	Config      StarttlsConfig   `json:"config"`
	Delivered   int              `json:"delivered"`
	Peers       []starttlsPeer   `json:"peers"`
	Connections []ConnectionInfo `json:"connections"`
}

// starttlsPeer is one serialized peer.
type starttlsPeer struct {
	Host       string           `json:"host"`
	Extensions []string         `json:"extensions"`
	Policy     EncryptionPolicy `json:"policy"`
}
