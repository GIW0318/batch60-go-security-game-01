package task

import (
	"encoding/json"
	"errors"
	"net/netip"
	"sort"
	"strings"
	"sync"
)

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
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cfg
}

// AddPeer registers one peer.
func (r *AllowedIpsReplacer) AddPeer(peerID string) error {
	peerID = strings.TrimSpace(peerID)
	if peerID == "" {
		return ErrInvalidPeer
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.peers[peerID]; ok {
		return ErrPeerExists
	}
	r.peers[peerID] = &peerState{blocks: []string{}}
	return nil
}

// RemovePeer removes one peer and releases its address blocks.
func (r *AllowedIpsReplacer) RemovePeer(peerID string) error {
	peerID = strings.TrimSpace(peerID)
	if peerID == "" {
		return ErrInvalidPeer
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.peers[peerID]; !ok {
		return ErrPeerNotFound
	}
	delete(r.peers, peerID)
	return nil
}

// Replace validates the whole address set and applies it atomically. On any
// validation failure the peer keeps its previous set, revision and the
// global replacement count.
func (r *AllowedIpsReplacer) Replace(peerID string, blocks []string) (PeerAssignment, error) {
	peerID = strings.TrimSpace(peerID)
	if peerID == "" {
		return PeerAssignment{}, ErrInvalidPeer
	}

	canonical, err := normalizeBlocks(blocks)
	if err != nil {
		return PeerAssignment{}, err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	state, ok := r.peers[peerID]
	if !ok {
		return PeerAssignment{}, ErrPeerNotFound
	}

	if r.cfg.MaxBlocksPerPeer > 0 && len(canonical) > r.cfg.MaxBlocksPerPeer {
		return PeerAssignment{}, ErrBlockBudget
	}

	for otherID, other := range r.peers {
		if otherID == peerID {
			continue
		}
		for _, block := range canonical {
			for _, otherBlock := range other.blocks {
				owned, err := blocksOverlap(block, otherBlock)
				if err != nil {
					return PeerAssignment{}, ErrInvalidBlock
				}
				if owned {
					return PeerAssignment{}, ErrBlockOwned
				}
			}
		}
	}

	state.blocks = canonical
	state.revision++
	r.replacements++

	return PeerAssignment{
		PeerID:   peerID,
		Blocks:   cloneBlocks(canonical),
		Revision: state.revision,
	}, nil
}

// Owner returns the peer that owns the most specific block covering the given
// address or prefix. Unparsable input reports no owner.
func (r *AllowedIpsReplacer) Owner(block string) (string, bool) {
	addr, err := netip.ParseAddr(strings.TrimSpace(block))
	if err != nil {
		prefix, prefixErr := netip.ParsePrefix(strings.TrimSpace(block))
		if prefixErr != nil {
			return "", false
		}
		addr = prefix.Addr()
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	owner := ""
	bestBits := -1
	for peerID, state := range r.peers {
		for _, stored := range state.blocks {
			prefix, err := netip.ParsePrefix(stored)
			if err != nil {
				continue
			}
			if prefix.Contains(addr) && prefix.Bits() > bestBits {
				bestBits = prefix.Bits()
				owner = peerID
			}
		}
	}
	if owner == "" {
		return "", false
	}
	return owner, true
}

// Blocks returns the canonical sorted blocks of one peer as an independent
// copy.
func (r *AllowedIpsReplacer) Blocks(peerID string) ([]string, error) {
	peerID = strings.TrimSpace(peerID)
	if peerID == "" {
		return nil, ErrInvalidPeer
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	state, ok := r.peers[peerID]
	if !ok {
		return nil, ErrPeerNotFound
	}
	return cloneBlocks(state.blocks), nil
}

// Validate checks that every block parses, hosts bits are masked and that
// the set has no duplicate or overlapping blocks.
func (r *AllowedIpsReplacer) Validate(blocks []string) error {
	_, err := normalizeBlocks(blocks)
	return err
}

// Stats reports peer count, assigned block count and completed replacements.
func (r *AllowedIpsReplacer) Stats() ReplacerStats {
	r.mu.Lock()
	defer r.mu.Unlock()

	assigned := 0
	for _, state := range r.peers {
		assigned += len(state.blocks)
	}
	return ReplacerStats{
		Peers:        len(r.peers),
		Blocks:       assigned,
		Replacements: r.replacements,
	}
}

type snapshotPeer struct {
	Blocks   []string `json:"blocks"`
	Revision int      `json:"revision"`
}

type snapshotFormat struct {
	Version          int                     `json:"version"`
	MaxBlocksPerPeer int                     `json:"max_blocks_per_peer"`
	Replacements     int                     `json:"replacements"`
	Peers            map[string]snapshotPeer `json:"peers"`
}

// Snapshot exports peers, their blocks, revisions, the replacement count and
// the per-peer block bound.
func (r *AllowedIpsReplacer) Snapshot() ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	peers := make(map[string]snapshotPeer, len(r.peers))
	for peerID, state := range r.peers {
		peers[peerID] = snapshotPeer{
			Blocks:   cloneBlocks(state.blocks),
			Revision: state.revision,
		}
	}
	payload, err := json.Marshal(snapshotFormat{
		Version:          1,
		MaxBlocksPerPeer: r.cfg.MaxBlocksPerPeer,
		Replacements:     r.replacements,
		Peers:            peers,
	})
	if err != nil {
		return nil, err
	}
	return payload, nil
}

// Restore replaces the whole replacer state from a snapshot. Any malformed
// payload is rejected with ErrBadSnapshot and leaves the current state
// untouched.
func (r *AllowedIpsReplacer) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snap snapshotFormat
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Version != 1 || snap.Peers == nil || snap.Replacements < 0 {
		return ErrBadSnapshot
	}

	cfg := AllowedIPsConfig{MaxBlocksPerPeer: snap.MaxBlocksPerPeer}
	peers := make(map[string]*peerState, len(snap.Peers))
	for peerID, entry := range snap.Peers {
		if strings.TrimSpace(peerID) == "" {
			return ErrBadSnapshot
		}
		if entry.Revision < 0 || entry.Blocks == nil {
			return ErrBadSnapshot
		}
		canonical, err := normalizeBlocks(entry.Blocks)
		if err != nil {
			return ErrBadSnapshot
		}
		if cfg.MaxBlocksPerPeer > 0 && len(canonical) > cfg.MaxBlocksPerPeer {
			return ErrBadSnapshot
		}
		if _, exists := peers[peerID]; exists {
			return ErrBadSnapshot
		}
		peers[peerID] = &peerState{blocks: canonical, revision: entry.Revision}
	}

	for peerID, state := range peers {
		for otherID, other := range peers {
			if otherID == peerID {
				continue
			}
			for _, block := range state.blocks {
				for _, otherBlock := range other.blocks {
					overlap, err := blocksOverlap(block, otherBlock)
					if err != nil {
						return ErrBadSnapshot
					}
					if overlap {
						return ErrBadSnapshot
					}
				}
			}
		}
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.cfg = cfg
	r.peers = peers
	r.replacements = snap.Replacements
	return nil
}

// normalizeBlocks trims, parses and masks every block and rejects duplicate
// or mutually containing blocks. The result is sorted by string.
func normalizeBlocks(blocks []string) ([]string, error) {
	canonical := make([]string, 0, len(blocks))
	seen := make(map[string]struct{}, len(blocks))
	for _, raw := range blocks {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(raw))
		if err != nil {
			return nil, ErrInvalidBlock
		}
		prefix = prefix.Masked()
		formatted := prefix.String()
		if _, dup := seen[formatted]; dup {
			return nil, ErrInvalidBlock
		}
		seen[formatted] = struct{}{}
		canonical = append(canonical, formatted)
	}

	for i := 0; i < len(canonical); i++ {
		for j := i + 1; j < len(canonical); j++ {
			overlap, err := blocksOverlap(canonical[i], canonical[j])
			if err != nil {
				return nil, ErrInvalidBlock
			}
			if overlap {
				return nil, ErrInvalidBlock
			}
		}
	}

	sort.Strings(canonical)
	return canonical, nil
}

// blocksOverlap reports whether two canonical prefixes are equal or one
// contains the other.
func blocksOverlap(a, b string) (bool, error) {
	prefixA, err := netip.ParsePrefix(a)
	if err != nil {
		return false, err
	}
	prefixB, err := netip.ParsePrefix(b)
	if err != nil {
		return false, err
	}
	if prefixA.Bits() <= prefixB.Bits() {
		return prefixA.Contains(prefixB.Addr()), nil
	}
	return prefixB.Contains(prefixA.Addr()), nil
}

func cloneBlocks(blocks []string) []string {
	clone := make([]string, len(blocks))
	copy(clone, blocks)
	return clone
}
