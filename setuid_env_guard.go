package task

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
)

// Errors reported while inheriting, cleaning and executing environments.
var (
	ErrInvalidEnvVar   = errors.New("invalid environment variable")
	ErrDuplicateEnvVar = errors.New("duplicate environment variable")
	ErrVarBudget       = errors.New("environment budget exhausted")
	ErrBlockNotFound   = errors.New("environment block not found")
	ErrNotSanitized    = errors.New("environment block not sanitized")
	ErrAlreadyExecuted = errors.New("environment block already executed")
	ErrBadSnapshot     = errors.New("malformed environment snapshot")
)

// EnvConfig carries the limits enforced by the guard.
type EnvConfig struct {
	MaxVars       int
	MaxValueBytes int
}

// EnvVar is one environment assignment.
type EnvVar struct {
	Name  string
	Value string
}

// EnvBlockState is one state of the environment lifecycle.
type EnvBlockState string

// Environment block states.
const (
	EnvInherited EnvBlockState = "inherited"
	EnvCleaned   EnvBlockState = "cleaned"
	EnvExecuted  EnvBlockState = "executed"
)

// EnvBlock is one inherited environment and its cleaned form.
type EnvBlock struct {
	ID       string
	State    EnvBlockState
	Vars     []EnvVar
	Stripped []string
	Sequence int
}

// EnvStats reports the environment blocks held by the guard.
type EnvStats struct {
	Blocks    int
	Inherited int
	Cleaned   int
	Executed  int
	Vars      int
	Stripped  int
	Rejected  int
}

// envBlock is the internal record. original always holds the variables as
// inherited while vars holds the variables kept after sanitization.
type envBlock struct {
	id       string
	sequence int
	state    EnvBlockState
	original []EnvVar
	vars     []EnvVar
	stripped []string
}

// snapshotFormat is the on-disk representation used by Snapshot and Restore.
type snapshotFormat struct {
	Version  int             `json:"version"`
	NextSeq  int             `json:"next_seq"`
	Rejected int             `json:"rejected"`
	Blocks   []snapshotBlock `json:"blocks"`
}

type snapshotBlock struct {
	ID       string        `json:"id"`
	Sequence int           `json:"sequence"`
	State    EnvBlockState `json:"state"`
	Original []EnvVar      `json:"original"`
	Vars     []EnvVar      `json:"vars"`
	Stripped []string      `json:"stripped"`
}

// SetuidEnvGuard owns inherited environments and their execution states.
type SetuidEnvGuard struct {
	cfg      EnvConfig
	mu       sync.Mutex
	blocks   map[string]*envBlock
	order    []string
	nextSeq  int
	rejected int
}

// NewSetuidEnvGuard builds an empty guard with the given limits.
func NewSetuidEnvGuard(cfg EnvConfig) *SetuidEnvGuard {
	return &SetuidEnvGuard{
		cfg:     cfg,
		blocks:  make(map[string]*envBlock),
		nextSeq: 1,
	}
}

// Config returns the limits the guard was built with.
func (g *SetuidEnvGuard) Config() EnvConfig {
	return g.cfg
}

// validNameAndValue enforces the lexical rules from the specification.
func validNameAndValue(name, value string) bool {
	if name == "" || strings.ContainsRune(name, '=') {
		return false
	}
	if strings.ContainsRune(name, 0) || strings.ContainsRune(value, 0) {
		return false
	}
	first := true
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r == '_':
		case !first && r >= '0' && r <= '9':
		default:
			return false
		}
		first = false
	}
	return true
}

// dangerousName applies the fixed uppercase rule used during sanitization.
func dangerousName(name string) bool {
	upper := strings.ToUpper(name)
	if strings.HasPrefix(upper, "LD_") {
		return true
	}
	if strings.HasPrefix(upper, "LC_") {
		return true
	}
	switch upper {
	case "GLIBC_TUNABLES", "GCONV_PATH", "GETCONF_DIR", "LOCPATH",
		"NLSPATH", "HOSTALIASES", "MALLOC_TRACE", "RES_OPTIONS",
		"TMPDIR", "TZ", "BASH_ENV", "SHELLOPTS", "IFS", "ENV",
		"LANG", "LANGUAGE":
		return true
	}
	return false
}

func copyVars(vars []EnvVar) []EnvVar {
	if len(vars) == 0 {
		return nil
	}
	out := make([]EnvVar, len(vars))
	copy(out, vars)
	return out
}

func copyNames(names []string) []string {
	if len(names) == 0 {
		return nil
	}
	out := make([]string, len(names))
	copy(out, names)
	return out
}

func (b *envBlock) view() EnvBlock {
	return EnvBlock{
		ID:       b.id,
		State:    b.state,
		Vars:     copyVars(b.vars),
		Stripped: copyNames(b.stripped),
		Sequence: b.sequence,
	}
}

// Inherit captures one environment block.
func (g *SetuidEnvGuard) Inherit(vars []EnvVar) (EnvBlock, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.cfg.MaxVars > 0 && len(vars) > g.cfg.MaxVars {
		g.rejected++
		return EnvBlock{}, ErrVarBudget
	}

	seen := make(map[string]struct{}, len(vars))
	for _, v := range vars {
		if !validNameAndValue(v.Name, v.Value) {
			g.rejected++
			return EnvBlock{}, ErrInvalidEnvVar
		}
		if _, dup := seen[v.Name]; dup {
			g.rejected++
			return EnvBlock{}, ErrDuplicateEnvVar
		}
		seen[v.Name] = struct{}{}
		if g.cfg.MaxValueBytes > 0 && len(v.Value) > g.cfg.MaxValueBytes {
			g.rejected++
			return EnvBlock{}, ErrVarBudget
		}
	}

	seq := g.nextSeq
	g.nextSeq++
	id := blockID(seq)
	block := &envBlock{
		id:       id,
		sequence: seq,
		state:    EnvInherited,
		original: copyVars(vars),
		vars:     copyVars(vars),
	}
	g.blocks[id] = block
	g.order = append(g.order, id)
	return block.view(), nil
}

func blockID(seq int) string {
	return "env-" + strconvItoa(seq)
}

// strconvItoa avoids pulling strconv solely for one conversion.
func strconvItoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// Sanitize strips dangerous variables from one block.
func (g *SetuidEnvGuard) Sanitize(blockID string) (EnvBlock, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	block, ok := g.blocks[blockID]
	if !ok {
		g.rejected++
		return EnvBlock{}, ErrBlockNotFound
	}
	switch block.state {
	case EnvCleaned:
		return block.view(), nil
	case EnvExecuted:
		g.rejected++
		return EnvBlock{}, ErrAlreadyExecuted
	}

	kept := make([]EnvVar, 0, len(block.original))
	stripped := make([]string, 0)
	for _, v := range block.original {
		if dangerousName(v.Name) {
			stripped = append(stripped, v.Name)
			continue
		}
		kept = append(kept, v)
	}
	block.vars = kept
	block.stripped = stripped
	block.state = EnvCleaned
	return block.view(), nil
}

// Execute marks one cleaned block as executed.
func (g *SetuidEnvGuard) Execute(blockID string) (EnvBlock, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	block, ok := g.blocks[blockID]
	if !ok {
		g.rejected++
		return EnvBlock{}, ErrBlockNotFound
	}
	switch block.state {
	case EnvInherited:
		g.rejected++
		return EnvBlock{}, ErrNotSanitized
	case EnvExecuted:
		g.rejected++
		return EnvBlock{}, ErrAlreadyExecuted
	}
	block.state = EnvExecuted
	return block.view(), nil
}

// Inspect returns a copy of one block.
func (g *SetuidEnvGuard) Inspect(blockID string) (EnvBlock, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	block, ok := g.blocks[blockID]
	if !ok {
		return EnvBlock{}, false
	}
	return block.view(), true
}

// StrippedNames returns the variables removed from one block.
func (g *SetuidEnvGuard) StrippedNames(blockID string) ([]string, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	block, ok := g.blocks[blockID]
	if !ok {
		return nil, false
	}
	return copyNames(block.stripped), true
}

// Stats reports block states and counters.
func (g *SetuidEnvGuard) Stats() EnvStats {
	g.mu.Lock()
	defer g.mu.Unlock()

	stats := EnvStats{
		Blocks:   len(g.blocks),
		Rejected: g.rejected,
	}
	for _, id := range g.order {
		block := g.blocks[id]
		switch block.state {
		case EnvInherited:
			stats.Inherited++
		case EnvCleaned:
			stats.Cleaned++
		case EnvExecuted:
			stats.Executed++
		}
		stats.Vars += len(block.vars)
		stats.Stripped += len(block.stripped)
	}
	return stats
}

// Snapshot exports blocks and their states.
func (g *SetuidEnvGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	snap := snapshotFormat{
		Version:  1,
		NextSeq:  g.nextSeq,
		Rejected: g.rejected,
		Blocks:   make([]snapshotBlock, 0, len(g.order)),
	}
	for _, id := range g.order {
		block := g.blocks[id]
		snap.Blocks = append(snap.Blocks, snapshotBlock{
			ID:       block.id,
			Sequence: block.sequence,
			State:    block.state,
			Original: copyVars(block.original),
			Vars:     copyVars(block.vars),
			Stripped: copyNames(block.stripped),
		})
	}
	return json.Marshal(snap)
}

// Restore replaces the whole guard state from a snapshot.
func (g *SetuidEnvGuard) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var snap snapshotFormat
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Version != 1 || snap.NextSeq < 1 || len(snap.Blocks) == 0 {
		return ErrBadSnapshot
	}

	blocks := make(map[string]*envBlock, len(snap.Blocks))
	order := make([]string, 0, len(snap.Blocks))
	maxSeq := 0
	for _, sb := range snap.Blocks {
		if sb.ID == "" || sb.Sequence < 1 {
			return ErrBadSnapshot
		}
		if _, dup := blocks[sb.ID]; dup {
			return ErrBadSnapshot
		}
		switch sb.State {
		case EnvInherited, EnvCleaned, EnvExecuted:
		default:
			return ErrBadSnapshot
		}
		for _, v := range sb.Original {
			if !validNameAndValue(v.Name, v.Value) {
				return ErrBadSnapshot
			}
		}
		for _, v := range sb.Vars {
			if !validNameAndValue(v.Name, v.Value) {
				return ErrBadSnapshot
			}
		}
		if sb.State == EnvCleaned || sb.State == EnvExecuted {
			for _, v := range sb.Vars {
				if dangerousName(v.Name) {
					return ErrBadSnapshot
				}
			}
		}
		if sb.Sequence > maxSeq {
			maxSeq = sb.Sequence
		}
		blocks[sb.ID] = &envBlock{
			id:       sb.ID,
			sequence: sb.Sequence,
			state:    sb.State,
			original: copyVars(sb.Original),
			vars:     copyVars(sb.Vars),
			stripped: copyNames(sb.Stripped),
		}
		order = append(order, sb.ID)
	}
	if snap.NextSeq <= maxSeq {
		return ErrBadSnapshot
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.blocks = blocks
	g.order = order
	g.nextSeq = snap.NextSeq
	g.rejected = snap.Rejected
	return nil
}
