package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

// Errors reported while recording and consuming logout tokens.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrTokenUnknown   = errors.New("logout token unknown")
	ErrTokenReplayed  = errors.New("logout token replayed")
	ErrTokenExpired   = errors.New("logout token expired")
	ErrLedgerBudget   = errors.New("logout token ledger budget exhausted")
	ErrBadSnapshot    = errors.New("malformed logout ledger snapshot")
)

// Token status values kept by the ledger.
const (
	TokenStatusIssued   = "issued"
	TokenStatusConsumed = "consumed"
	TokenStatusExpired  = "expired"
)

const (
	snapshotMagic   = "gsb/batch60-go-safety-auth-02/logout-token-ledger"
	snapshotVersion = 1
)

// LogoutLedgerConfig bounds the number of tokens retained by one ledger. A
// non-positive value means no bound.
type LogoutLedgerConfig struct {
	MaxEntries int
}

// LogoutTokenRecord is one logout token as seen by one issuer.
type LogoutTokenRecord struct {
	Issuer     string
	JTI        string
	Status     string
	IssuedAt   time.Time
	ExpiresAt  time.Time
	ConsumedAt time.Time
}

// LogoutLedgerStats reports the current ledger occupancy.
type LogoutLedgerStats struct {
	Issued   int
	Consumed int
	Expired  int
	Issuers  int
}

// snapshotEnvelope is the versioned wire format of a ledger snapshot.
type snapshotEnvelope struct {
	Magic      string              `json:"magic"`
	Version    int                 `json:"version"`
	MaxEntries int                 `json:"max_entries"`
	Records    []LogoutTokenRecord `json:"records"`
}

// LogoutTokenLedger owns the issued, consumed and expired logout tokens of
// every issuer it has seen. All access is serialized by mu so the lookup and
// state transition of a (issuer, jti) pair is atomic and the terminal states
// (consumed/expired) can never be rolled back.
type LogoutTokenLedger struct {
	cfg     LogoutLedgerConfig
	now     time.Time
	records map[string]map[string]LogoutTokenRecord
	mu      sync.Mutex
}

// NewLogoutTokenLedger builds an empty ledger with the given bound.
func NewLogoutTokenLedger(cfg LogoutLedgerConfig) *LogoutTokenLedger {
	return &LogoutTokenLedger{
		cfg:     cfg,
		records: make(map[string]map[string]LogoutTokenRecord),
	}
}

// Config returns the limits the ledger was built with.
func (l *LogoutTokenLedger) Config() LogoutLedgerConfig {
	return l.cfg
}

// SetNow moves the module clock used for issuance and expiry checks.
func (l *LogoutTokenLedger) SetNow(now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.now = now
}

// totalEntriesLocked returns how many records are retained across issuers.
// Callers must hold l.mu.
func (l *LogoutTokenLedger) totalEntriesLocked() int {
	total := 0
	for _, byJTI := range l.records {
		total += len(byJTI)
	}
	return total
}

// RecordIssued records one logout token issued by one issuer.
func (l *LogoutTokenLedger) RecordIssued(issuer, jti string, expiresAt time.Time) error {
	if strings.TrimSpace(issuer) == "" || strings.TrimSpace(jti) == "" {
		return ErrInvalidRequest
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	// The deadline must be strictly after the module clock at issue time.
	if !expiresAt.After(l.now) {
		return ErrInvalidRequest
	}

	byJTI := l.records[issuer]
	if existing, ok := byJTI[jti]; ok {
		// A duplicate issuance while the first token is still outstanding is
		// idempotent: the first issuance time and expiry are preserved. A
		// terminal record (consumed or expired) rejects re-issuance as replay.
		if existing.Status == TokenStatusIssued {
			return nil
		}
		return ErrTokenReplayed
	}

	if l.cfg.MaxEntries > 0 && l.totalEntriesLocked() >= l.cfg.MaxEntries {
		return ErrLedgerBudget
	}

	if byJTI == nil {
		byJTI = make(map[string]LogoutTokenRecord)
		l.records[issuer] = byJTI
	}
	byJTI[jti] = LogoutTokenRecord{
		Issuer:    issuer,
		JTI:       jti,
		Status:    TokenStatusIssued,
		IssuedAt:  l.now,
		ExpiresAt: expiresAt,
	}
	return nil
}

// Consume consumes one issued logout token.
func (l *LogoutTokenLedger) Consume(issuer, jti string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	record, ok := l.records[issuer][jti]
	if !ok {
		return ErrTokenUnknown
	}

	switch record.Status {
	case TokenStatusConsumed:
		return ErrTokenReplayed
	case TokenStatusExpired:
		return ErrTokenExpired
	}

	// Reaching the deadline (inclusive) moves an outstanding token to expired;
	// it is never recorded as consumed.
	if !l.now.Before(record.ExpiresAt) {
		record.Status = TokenStatusExpired
		l.records[issuer][jti] = record
		return ErrTokenExpired
	}

	record.Status = TokenStatusConsumed
	record.ConsumedAt = l.now
	l.records[issuer][jti] = record
	return nil
}

// Lookup returns a copy of one token record; mutating the returned value does
// not affect ledger state.
func (l *LogoutTokenLedger) Lookup(issuer, jti string) (LogoutTokenRecord, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	record, ok := l.records[issuer][jti]
	return record, ok
}

// Sweep marks every issued token whose expiry deadline is at or before the
// module clock as expired and returns how many records changed status.
// Consumed and already-expired records are left untouched.
func (l *LogoutTokenLedger) Sweep() int {
	l.mu.Lock()
	defer l.mu.Unlock()

	changed := 0
	for _, byJTI := range l.records {
		for jti, record := range byJTI {
			if record.Status != TokenStatusIssued || l.now.Before(record.ExpiresAt) {
				continue
			}
			record.Status = TokenStatusExpired
			byJTI[jti] = record
			changed++
		}
	}
	return changed
}

// IssuerCount returns the number of retained tokens of one issuer.
func (l *LogoutTokenLedger) IssuerCount(issuer string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.records[issuer])
}

// Stats reports token counts by current status and the number of issuers that
// still retain at least one record.
func (l *LogoutTokenLedger) Stats() LogoutLedgerStats {
	l.mu.Lock()
	defer l.mu.Unlock()

	stats := LogoutLedgerStats{}
	for _, byJTI := range l.records {
		if len(byJTI) == 0 {
			continue
		}
		stats.Issuers++
		for _, record := range byJTI {
			switch record.Status {
			case TokenStatusIssued:
				stats.Issued++
			case TokenStatusConsumed:
				stats.Consumed++
			case TokenStatusExpired:
				stats.Expired++
			}
		}
	}
	return stats
}

// Snapshot exports every retained record, all timestamps and the configured
// entry limit in a versioned JSON envelope.
func (l *LogoutTokenLedger) Snapshot() ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	records := make([]LogoutTokenRecord, 0, l.totalEntriesLocked())
	for _, byJTI := range l.records {
		for _, record := range byJTI {
			records = append(records, record)
		}
	}
	sort.Slice(records, func(i, j int) bool {
		if records[i].Issuer != records[j].Issuer {
			return records[i].Issuer < records[j].Issuer
		}
		return records[i].JTI < records[j].JTI
	})

	return json.Marshal(snapshotEnvelope{
		Magic:      snapshotMagic,
		Version:    snapshotVersion,
		MaxEntries: l.cfg.MaxEntries,
		Records:    records,
	})
}

// Restore replaces the whole ledger state from a snapshot. The payload is fully
// decoded and validated before any state is touched; an empty or unrecognized
// payload returns ErrBadSnapshot and leaves the ledger unchanged. The limit
// stored in the snapshot becomes the active limit.
func (l *LogoutTokenLedger) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return ErrBadSnapshot
	}
	if envelope.Magic != snapshotMagic || envelope.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	restored := make(map[string]map[string]LogoutTokenRecord, len(envelope.Records))
	for _, record := range envelope.Records {
		if strings.TrimSpace(record.Issuer) == "" || strings.TrimSpace(record.JTI) == "" {
			return ErrBadSnapshot
		}
		switch record.Status {
		case TokenStatusIssued, TokenStatusConsumed, TokenStatusExpired:
		default:
			return ErrBadSnapshot
		}
		byJTI := restored[record.Issuer]
		if byJTI == nil {
			byJTI = make(map[string]LogoutTokenRecord)
			restored[record.Issuer] = byJTI
		}
		if _, duplicated := byJTI[record.JTI]; duplicated {
			return ErrBadSnapshot
		}
		byJTI[record.JTI] = record
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	l.cfg = LogoutLedgerConfig{MaxEntries: envelope.MaxEntries}
	l.records = restored
	return nil
}
