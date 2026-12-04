package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// Errors reported while registering, excluding, releasing and authenticating
// account credentials.
var (
	ErrInvalidRequest     = errors.New("invalid request")
	ErrAccountNotFound    = errors.New("account not found")
	ErrCredentialNotFound = errors.New("credential not found")
	ErrCredentialConflict = errors.New("credential bound to another account")
	ErrCredentialExcluded = errors.New("credential excluded")
	ErrCredentialReleased = errors.New("credential released")
	ErrExclusionBudget    = errors.New("exclusion budget exhausted")
	ErrNotExcluded        = errors.New("credential not excluded")
	ErrBadSnapshot        = errors.New("malformed exclusion snapshot")
)

// ExclusionConfig carries the bound on exclusion entries kept for one
// account. A non-positive value means no bound.
type ExclusionConfig struct {
	MaxExclusionsPerAccount int
}

// CredentialState is the lifecycle position of one registered credential.
type CredentialState string

const (
	// CredentialStateActive marks a credential that can authenticate.
	CredentialStateActive CredentialState = "active"
	// CredentialStateExcluded marks a credential that was put on the
	// account exclusion list.
	CredentialStateExcluded CredentialState = "excluded"
	// CredentialStateReleased marks a credential whose exclusion entry was
	// released. The credential itself stays retired.
	CredentialStateReleased CredentialState = "released"
)

// CredentialRecord is one credential registered for one account.
type CredentialRecord struct {
	AccountID    string
	CredentialID string
	DisplayName  string
	State        CredentialState
	CreatedAt    time.Time
	ExcludedAt   time.Time
	ReleasedAt   time.Time
}

// ExclusionStats reports account and credential occupancy.
type ExclusionStats struct {
	Accounts         int
	Active           int
	Excluded         int
	Released         int
	Exclusions       int
	BudgetRejections int
}

// AuditAction names the kind of append-only book event.
type AuditAction string

const (
	// AuditActionRegister records the creation of a credential record.
	AuditActionRegister AuditAction = "register"
	// AuditActionExclude records an active -> excluded migration.
	AuditActionExclude AuditAction = "exclude"
	// AuditActionRelease records an excluded -> released migration.
	AuditActionRelease AuditAction = "release"
	// AuditActionExcludeBudgetReject records a budget-failed exclusion attempt.
	AuditActionExcludeBudgetReject AuditAction = "exclude_budget_rejected"
)

// AuditEvent is one immutable entry in the book's transition audit trail.
// Every successful lifecycle migration appends exactly one event. Idempotent
// repeats and state-keeping rejections do not move a record and are not
// recorded as migrations.
type AuditEvent struct {
	Seq          int             `json:"seq"`
	Action       AuditAction     `json:"action"`
	AccountID    string          `json:"account_id"`
	CredentialID string          `json:"credential_id"`
	FromState    CredentialState `json:"from_state"`
	ToState      CredentialState `json:"to_state"`
	At           time.Time       `json:"at"`
	Detail       string          `json:"detail,omitempty"`
}

type credentialKey struct {
	account    string
	credential string
}

const (
	snapshotMagic   = "gsb/batch60-go-safety-auth-11/credential-exclusion-book"
	snapshotVersion = 1
)

// snapshotPayload is the versioned JSON envelope written by Snapshot.
type snapshotPayload struct {
	Magic            string             `json:"magic"`
	Version          int                `json:"version"`
	Config           ExclusionConfig    `json:"config"`
	BudgetRejections int                `json:"budget_rejections"`
	Records          []CredentialRecord `json:"records"`
	Audit            []AuditEvent       `json:"audit,omitempty"`
}

// restoredBook is a fully validated snapshot ready to swap into the book.
type restoredBook struct {
	cfg              ExclusionConfig
	budgetRejections int
	records          map[credentialKey]CredentialRecord
	owners           map[string]string
	accounts         map[string]struct{}
	audit            []AuditEvent
}

// CredentialExclusionBook owns account credentials, the exclusion list and
// the terminal released state of retired credentials. All mutating and reading
// operations take the same mutex, so the check-then-act ownership and budget
// decisions are atomic under concurrency.
type CredentialExclusionBook struct {
	cfg ExclusionConfig
	now time.Time

	mu sync.Mutex

	// records is the authoritative store keyed by (account, credential).
	records map[credentialKey]CredentialRecord
	// owners is the global credential identifier -> owning account index.
	// It is the single ownership source that binds one credential identifier
	// to exactly one account.
	owners map[string]string
	// accounts holds every account that owns at least one record.
	accounts map[string]struct{}

	budgetRejections int
	audit            []AuditEvent
}

// NewCredentialExclusionBook builds an empty book with the given bound.
func NewCredentialExclusionBook(cfg ExclusionConfig) *CredentialExclusionBook {
	return &CredentialExclusionBook{
		cfg:      cfg,
		records:  make(map[credentialKey]CredentialRecord),
		owners:   make(map[string]string),
		accounts: make(map[string]struct{}),
	}
}

// Config returns the limits the book was built with (or the config carried by
// the last restored snapshot).
func (b *CredentialExclusionBook) Config() ExclusionConfig {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.cfg
}

// SetNow moves the module clock used for record timestamps.
func (b *CredentialExclusionBook) SetNow(now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.now = now
}

// AuditTrail returns a copy of the append-only transition audit log.
func (b *CredentialExclusionBook) AuditTrail() []AuditEvent {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]AuditEvent(nil), b.audit...)
}

func (b *CredentialExclusionBook) currentTimeLocked() time.Time {
	if !b.now.IsZero() {
		return b.now
	}
	return time.Now()
}

// validIdentifier reports whether an account or credential identifier is
// present. Whitespace-only identifiers are treated as blank. The identifier
// value itself is never trimmed or rewritten.
func validIdentifier(id string) bool {
	return strings.TrimSpace(id) != ""
}

func (b *CredentialExclusionBook) appendAuditLocked(action AuditAction, from, to CredentialState, rec CredentialRecord, at time.Time, detail string) {
	b.audit = append(b.audit, AuditEvent{
		Seq:          len(b.audit) + 1,
		Action:       action,
		AccountID:    rec.AccountID,
		CredentialID: rec.CredentialID,
		FromState:    from,
		ToState:      to,
		At:           at,
		Detail:       detail,
	})
}

// exclusionCountLocked counts the current exclusion entries of one account.
// The quota occupancy is always derived from records in the excluded state,
// so releasing an entry returns the budget exactly once.
func (b *CredentialExclusionBook) exclusionCountLocked(accountID string) int {
	count := 0
	for _, rec := range b.records {
		if rec.AccountID == accountID && rec.State == CredentialStateExcluded {
			count++
		}
	}
	return count
}

// Register binds a credential to an account. Registering an already active
// credential of the same account is accepted and returns the stored record
// with its original creation moment and display name.
func (b *CredentialExclusionBook) Register(accountID, credentialID, displayName string) (CredentialRecord, error) {
	if !validIdentifier(accountID) || !validIdentifier(credentialID) {
		return CredentialRecord{}, ErrInvalidRequest
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	key := credentialKey{account: accountID, credential: credentialID}
	if rec, ok := b.records[key]; ok {
		switch rec.State {
		case CredentialStateActive:
			return rec, nil
		case CredentialStateExcluded:
			return CredentialRecord{}, ErrCredentialExcluded
		case CredentialStateReleased:
			return CredentialRecord{}, ErrCredentialReleased
		default:
			return CredentialRecord{}, ErrCredentialNotFound
		}
	}

	// Global uniqueness: a credential identifier already owned by another
	// account loses the race and creates nothing.
	if owner, taken := b.owners[credentialID]; taken && owner != accountID {
		return CredentialRecord{}, ErrCredentialConflict
	}

	now := b.currentTimeLocked()
	rec := CredentialRecord{
		AccountID:    accountID,
		CredentialID: credentialID,
		DisplayName:  displayName,
		State:        CredentialStateActive,
		CreatedAt:    now,
	}
	b.records[key] = rec
	b.owners[credentialID] = accountID
	b.accounts[accountID] = struct{}{}
	b.appendAuditLocked(AuditActionRegister, "", CredentialStateActive, rec, now, "credential registered")
	return rec, nil
}

// Authenticate reports whether a credential is currently active for an
// account.
func (b *CredentialExclusionBook) Authenticate(accountID, credentialID string) (CredentialRecord, error) {
	if !validIdentifier(accountID) || !validIdentifier(credentialID) {
		return CredentialRecord{}, ErrInvalidRequest
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	rec, ok := b.records[credentialKey{account: accountID, credential: credentialID}]
	if !ok {
		return CredentialRecord{}, ErrCredentialNotFound
	}
	switch rec.State {
	case CredentialStateActive:
		return rec, nil
	case CredentialStateExcluded:
		return CredentialRecord{}, ErrCredentialExcluded
	case CredentialStateReleased:
		return CredentialRecord{}, ErrCredentialReleased
	default:
		return CredentialRecord{}, ErrCredentialNotFound
	}
}

// Exclude moves an active credential to the exclusion list of its account.
// Repeated exclusion is idempotent and keeps the original exclusion moment.
// When the account budget is exhausted the attempt fails closed, the rejection
// counter grows and the record stays active.
func (b *CredentialExclusionBook) Exclude(accountID, credentialID string) (CredentialRecord, error) {
	if !validIdentifier(accountID) || !validIdentifier(credentialID) {
		return CredentialRecord{}, ErrInvalidRequest
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	key := credentialKey{account: accountID, credential: credentialID}
	rec, ok := b.records[key]
	if !ok {
		return CredentialRecord{}, ErrCredentialNotFound
	}

	switch rec.State {
	case CredentialStateExcluded:
		return rec, nil
	case CredentialStateReleased:
		return CredentialRecord{}, ErrCredentialReleased
	case CredentialStateActive:
	default:
		return CredentialRecord{}, ErrCredentialNotFound
	}

	if limit := b.cfg.MaxExclusionsPerAccount; limit > 0 {
		if used := b.exclusionCountLocked(accountID); used >= limit {
			b.budgetRejections++
			b.appendAuditLocked(
				AuditActionExcludeBudgetReject,
				CredentialStateActive,
				CredentialStateActive,
				rec,
				b.currentTimeLocked(),
				fmt.Sprintf("exclusion budget %d exhausted for account %q", limit, accountID),
			)
			return CredentialRecord{}, ErrExclusionBudget
		}
	}

	now := b.currentTimeLocked()
	rec.State = CredentialStateExcluded
	rec.ExcludedAt = now
	b.records[key] = rec
	b.appendAuditLocked(AuditActionExclude, CredentialStateActive, CredentialStateExcluded, rec, now, "credential excluded")
	return rec, nil
}

// Release retires an exclusion entry and gives the account its exclusion
// budget back. The credential itself is never reactivated: the released state
// is terminal. Repeated release is idempotent and keeps the release moment.
func (b *CredentialExclusionBook) Release(accountID, credentialID string) (CredentialRecord, error) {
	if !validIdentifier(accountID) || !validIdentifier(credentialID) {
		return CredentialRecord{}, ErrInvalidRequest
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	key := credentialKey{account: accountID, credential: credentialID}
	rec, ok := b.records[key]
	if !ok {
		return CredentialRecord{}, ErrCredentialNotFound
	}

	switch rec.State {
	case CredentialStateReleased:
		return rec, nil
	case CredentialStateActive:
		return CredentialRecord{}, ErrNotExcluded
	case CredentialStateExcluded:
	default:
		return CredentialRecord{}, ErrCredentialNotFound
	}

	now := b.currentTimeLocked()
	rec.State = CredentialStateReleased
	rec.ReleasedAt = now
	b.records[key] = rec
	b.appendAuditLocked(AuditActionRelease, CredentialStateExcluded, CredentialStateReleased, rec, now, "exclusion released; credential retired")
	return rec, nil
}

// Lookup returns the stored record for one account and credential.
func (b *CredentialExclusionBook) Lookup(accountID, credentialID string) (CredentialRecord, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	rec, ok := b.records[credentialKey{account: accountID, credential: credentialID}]
	return rec, ok
}

// ListExclusions returns the current exclusion entries of one account in
// lexical credential order. An account with records but no exclusions yields
// an empty (non-nil) slice; an account without any record is an error.
func (b *CredentialExclusionBook) ListExclusions(accountID string) ([]CredentialRecord, error) {
	if !validIdentifier(accountID) {
		return nil, ErrInvalidRequest
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	if _, ok := b.accounts[accountID]; !ok {
		return nil, ErrAccountNotFound
	}

	list := make([]CredentialRecord, 0)
	for _, rec := range b.records {
		if rec.AccountID == accountID && rec.State == CredentialStateExcluded {
			list = append(list, rec)
		}
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].CredentialID < list[j].CredentialID
	})
	return list, nil
}

// Stats reports accounts, credential states, exclusion entries and rejected
// exclusion attempts.
func (b *CredentialExclusionBook) Stats() ExclusionStats {
	b.mu.Lock()
	defer b.mu.Unlock()

	stats := ExclusionStats{
		Accounts:         len(b.accounts),
		BudgetRejections: b.budgetRejections,
	}
	for _, rec := range b.records {
		switch rec.State {
		case CredentialStateActive:
			stats.Active++
		case CredentialStateExcluded:
			stats.Excluded++
			stats.Exclusions++
		case CredentialStateReleased:
			stats.Released++
		}
	}
	return stats
}

// Snapshot exports the configuration, budget rejection counter, every record
// with its state and moments, and the audit trail as a versioned JSON payload.
func (b *CredentialExclusionBook) Snapshot() ([]byte, error) {
	b.mu.Lock()
	payload := snapshotPayload{
		Magic:            snapshotMagic,
		Version:          snapshotVersion,
		Config:           b.cfg,
		BudgetRejections: b.budgetRejections,
		Records:          make([]CredentialRecord, 0, len(b.records)),
		Audit:            append([]AuditEvent(nil), b.audit...),
	}
	for _, rec := range b.records {
		payload.Records = append(payload.Records, rec)
	}
	b.mu.Unlock()

	sort.Slice(payload.Records, func(i, j int) bool {
		if payload.Records[i].AccountID != payload.Records[j].AccountID {
			return payload.Records[i].AccountID < payload.Records[j].AccountID
		}
		return payload.Records[i].CredentialID < payload.Records[j].CredentialID
	})

	data, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal credential book snapshot: %w", err)
	}
	return data, nil
}

// Restore replaces the whole book state from a snapshot. A malformed, empty or
// unrecognized payload is rejected with ErrBadSnapshot and leaves the current
// book contents unchanged.
func (b *CredentialExclusionBook) Restore(data []byte) error {
	restored, err := decodeSnapshot(data)
	if err != nil {
		return err
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	b.cfg = restored.cfg
	b.budgetRejections = restored.budgetRejections
	b.records = restored.records
	b.owners = restored.owners
	b.accounts = restored.accounts
	b.audit = restored.audit
	return nil
}

// decodeSnapshot parses and fully validates a snapshot, rebuilding the indexes
// so the swap performed by Restore cannot install an inconsistent state.
func decodeSnapshot(data []byte) (*restoredBook, error) {
	if len(data) == 0 {
		return nil, ErrBadSnapshot
	}

	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	if payload.Magic != snapshotMagic || payload.Version != snapshotVersion {
		return nil, fmt.Errorf("%w: unrecognized snapshot envelope", ErrBadSnapshot)
	}

	restored := &restoredBook{
		cfg:              payload.Config,
		budgetRejections: payload.BudgetRejections,
		records:          make(map[credentialKey]CredentialRecord, len(payload.Records)),
		owners:           make(map[string]string, len(payload.Records)),
		accounts:         make(map[string]struct{}),
		audit:            append([]AuditEvent(nil), payload.Audit...),
	}

	for _, rec := range payload.Records {
		if !validIdentifier(rec.AccountID) || !validIdentifier(rec.CredentialID) {
			return nil, fmt.Errorf("%w: record has an empty identity", ErrBadSnapshot)
		}
		switch rec.State {
		case CredentialStateActive, CredentialStateExcluded, CredentialStateReleased:
		default:
			return nil, fmt.Errorf("%w: unknown credential state %q", ErrBadSnapshot, rec.State)
		}
		if rec.CreatedAt.IsZero() {
			return nil, fmt.Errorf("%w: record %s/%s missing created-at", ErrBadSnapshot, rec.AccountID, rec.CredentialID)
		}
		if rec.State == CredentialStateExcluded && rec.ExcludedAt.IsZero() {
			return nil, fmt.Errorf("%w: excluded record %s/%s missing excluded-at", ErrBadSnapshot, rec.AccountID, rec.CredentialID)
		}
		if rec.State == CredentialStateReleased && rec.ReleasedAt.IsZero() {
			return nil, fmt.Errorf("%w: released record %s/%s missing released-at", ErrBadSnapshot, rec.AccountID, rec.CredentialID)
		}

		key := credentialKey{account: rec.AccountID, credential: rec.CredentialID}
		if _, exists := restored.records[key]; exists {
			return nil, fmt.Errorf("%w: duplicate record for %s/%s", ErrBadSnapshot, rec.AccountID, rec.CredentialID)
		}
		if owner, exists := restored.owners[rec.CredentialID]; exists && owner != rec.AccountID {
			return nil, fmt.Errorf("%w: credential %q bound to multiple accounts", ErrBadSnapshot, rec.CredentialID)
		}

		restored.records[key] = rec
		restored.owners[rec.CredentialID] = rec.AccountID
		restored.accounts[rec.AccountID] = struct{}{}
	}

	return restored, nil
}
