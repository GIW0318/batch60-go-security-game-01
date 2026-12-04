package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering peers and replacing their allowed
// address blocks.
var (
	ErrInvalidPeer  = errors.New("invalid peer")
	ErrPeerExists   = errors.New("peer already registered")
	ErrPeerNotFound = errors.New("peer not found")
	ErrInvalidBlock = errors.New("invalid allowed address block")
	ErrBlockOwned   = errors.New("address block belongs to another peer")
	ErrBlockBudget  = errors.New("allowed block budget exhausted")
	ErrBadSnapshot  = errors.New("malformed allowed-ips snapshot")
)

// AllowedIPsConfig carries the upper bound on the number of address blocks
// one peer may hold. A non-positive value means no bound.
type AllowedIPsConfig struct {
	MaxBlocksPerPeer int
}

// PeerAssignment is the effective allowed address set of one peer.
type PeerAssignment struct {
	PeerID   string
	Blocks   []string
	Revision int
}

// ReplacerStats reports peers, assigned blocks and completed replacements.
type ReplacerStats struct {
	Peers        int
	Blocks       int
	Replacements int
}

type peerState struct {
	blocks   []string
	revision int
}

// AllowedIpsReplacer owns per-peer allowed address blocks and applies whole
// replacements atomically.
type AllowedIpsReplacer struct {
	cfg          AllowedIPsConfig
	peers        map[string]*peerState
	replacements int
	mu           sync.Mutex
}

// NewAllowedIpsReplacer builds an empty replacer with the given per-peer
// block bound.
func NewAllowedIpsReplacer(cfg AllowedIPsConfig) *AllowedIpsReplacer {
	return &AllowedIpsReplacer{cfg: cfg, peers: make(map[string]*peerState)}
}

// Config returns the per-peer block bound the replacer was built with.
func (r *AllowedIpsReplacer) Config() AllowedIPsConfig {
	return r.cfg
}

// AddPeer registers one peer.
func (r *AllowedIpsReplacer) AddPeer(peerID string) error {
	return errNotImplemented
}

// RemovePeer removes one peer and releases its address blocks.
func (r *AllowedIpsReplacer) RemovePeer(peerID string) error {
	return errNotImplemented
}

// Replace validates the whole address set and applies it atomically. On any
// validation failure the peer keeps its previous set.
func (r *AllowedIpsReplacer) Replace(peerID string, blocks []string) (PeerAssignment, error) {
	return PeerAssignment{}, errNotImplemented
}

// Owner returns the peer that owns the most specific block covering the given
// address or prefix.
func (r *AllowedIpsReplacer) Owner(block string) (string, bool) {
	return "", false
}

// Blocks returns the canonical sorted blocks of one peer.
func (r *AllowedIpsReplacer) Blocks(peerID string) ([]string, error) {
	return nil, errNotImplemented
}

// Validate checks that every block parses and that the set has no duplicate
// or overlapping blocks.
func (r *AllowedIpsReplacer) Validate(blocks []string) error {
	return errNotImplemented
}

// Stats reports peer count, assigned block count and completed replacements.
func (r *AllowedIpsReplacer) Stats() ReplacerStats {
	return ReplacerStats{}
}

// Snapshot exports peers, their blocks, revisions and replacement count.
func (r *AllowedIpsReplacer) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole replacer state from a snapshot.
func (r *AllowedIpsReplacer) Restore(data []byte) error {
	return errNotImplemented
}
