package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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

// StarttlsDowngradeGuard owns peer capabilities, encryption policies and the
// state of every open connection.
type StarttlsDowngradeGuard struct {
	cfg StarttlsConfig
	mu  sync.Mutex
}

// NewStarttlsDowngradeGuard builds an empty guard with the given default
// policy.
func NewStarttlsDowngradeGuard(cfg StarttlsConfig) *StarttlsDowngradeGuard {
	return &StarttlsDowngradeGuard{cfg: cfg}
}

// Config returns the default policy the guard was built with.
func (g *StarttlsDowngradeGuard) Config() StarttlsConfig {
	return g.cfg
}

// RegisterPeer records one peer and the extensions advertised in its greeting.
func (g *StarttlsDowngradeGuard) RegisterPeer(host string, extensions []string) error {
	return errNotImplemented
}

// SetPolicy replaces the encryption policy of a registered peer.
func (g *StarttlsDowngradeGuard) SetPolicy(host string, policy EncryptionPolicy) error {
	return errNotImplemented
}

// Peer returns one registered peer and its advertised extensions.
func (g *StarttlsDowngradeGuard) Peer(host string) (PeerInfo, bool) {
	return PeerInfo{}, false
}

// Open starts a plaintext connection to a registered peer.
func (g *StarttlsDowngradeGuard) Open(connectionID, host string) error {
	return errNotImplemented
}

// StartTLS attempts to raise a plaintext connection to encrypted transport. A
// failed handshake rejects the connection when the peer policy requires
// encryption.
func (g *StarttlsDowngradeGuard) StartTLS(connectionID string, handshakeOK bool) error {
	return errNotImplemented
}

// Deliver performs one delivery attempt. A plaintext connection to a peer that
// requires encryption is rejected.
func (g *StarttlsDowngradeGuard) Deliver(connectionID string) error {
	return errNotImplemented
}

// Close drops an open connection.
func (g *StarttlsDowngradeGuard) Close(connectionID string) error {
	return errNotImplemented
}

// Connection returns the state of one open connection.
func (g *StarttlsDowngradeGuard) Connection(connectionID string) (ConnectionInfo, bool) {
	return ConnectionInfo{}, false
}

// Stats reports the peer, open, encrypted, rejected and delivered counts.
func (g *StarttlsDowngradeGuard) Stats() StarttlsStats {
	return StarttlsStats{}
}

// Snapshot exports peers, extensions, policies, connections and the delivery
// count.
func (g *StarttlsDowngradeGuard) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole guard state from a snapshot.
func (g *StarttlsDowngradeGuard) Restore(data []byte) error {
	return errNotImplemented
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
