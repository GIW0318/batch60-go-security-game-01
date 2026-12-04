package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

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

// LogoutTokenLedger owns the issued, consumed and expired logout tokens of
// every issuer it has seen.
type LogoutTokenLedger struct {
	cfg LogoutLedgerConfig
	now time.Time
	mu  sync.Mutex
}

// NewLogoutTokenLedger builds an empty ledger with the given bound.
func NewLogoutTokenLedger(cfg LogoutLedgerConfig) *LogoutTokenLedger {
	return &LogoutTokenLedger{cfg: cfg}
}

// Config returns the limits the ledger was built with.
func (l *LogoutTokenLedger) Config() LogoutLedgerConfig {
	return l.cfg
}

// SetNow moves the module clock used for consumption and expiry checks.
func (l *LogoutTokenLedger) SetNow(now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.now = now
}

// RecordIssued records one logout token issued by one issuer.
func (l *LogoutTokenLedger) RecordIssued(issuer, jti string, expiresAt time.Time) error {
	return errNotImplemented
}

// Consume consumes one issued logout token.
func (l *LogoutTokenLedger) Consume(issuer, jti string) error {
	return errNotImplemented
}

// Lookup returns one token record.
func (l *LogoutTokenLedger) Lookup(issuer, jti string) (LogoutTokenRecord, bool) {
	return LogoutTokenRecord{}, false
}

// Sweep marks every issued token whose expiry has passed as expired and
// returns how many records changed status.
func (l *LogoutTokenLedger) Sweep() int {
	return 0
}

// IssuerCount returns the number of retained tokens of one issuer.
func (l *LogoutTokenLedger) IssuerCount(issuer string) int {
	return 0
}

// Stats reports token counts by status and the number of issuers.
func (l *LogoutTokenLedger) Stats() LogoutLedgerStats {
	return LogoutLedgerStats{}
}

// Snapshot exports every token record.
func (l *LogoutTokenLedger) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole ledger state from a snapshot.
func (l *LogoutTokenLedger) Restore(data []byte) error {
	return errNotImplemented
}
