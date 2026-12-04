package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// Plan status values kept by the sequencer.
const (
	PlanStatusPending  = "pending"
	PlanStatusApplied  = "applied"
	PlanStatusRejected = "rejected"
)

// Result status values reported per operation.
const (
	ResultStatusApplied  = "applied"
	ResultStatusRejected = "rejected"
)

// Errors reported while validating and executing bulk plans.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrPlanExists      = errors.New("bulk plan already exists")
	ErrPlanUnknown     = errors.New("bulk plan unknown")
	ErrPlanExecuted    = errors.New("bulk plan already executed")
	ErrPlanTooLarge    = errors.New("bulk plan exceeds the operation budget")
	ErrDuplicateBulkID = errors.New("duplicate bulk identifier")
	ErrDependencyOrder = errors.New("dependency is not an earlier operation")
	ErrBulkIDReused    = errors.New("bulk identifier already applied")
	ErrOperationFailed = errors.New("bulk operation rejected the plan")
	ErrBadSnapshot     = errors.New("malformed bulk snapshot")
)

// ScimBulkConfig bounds the number of operations in one plan. A non-positive
// value means no bound.
type ScimBulkConfig struct {
	MaxOpsPerPlan int
}

// BulkOperation is one requested identity change inside a plan.
type BulkOperation struct {
	BulkID    string
	Method    string
	Path      string
	DependsOn []string
	Payload   string
}

// BulkResult is the outcome of one operation.
type BulkResult struct {
	BulkID   string
	Method   string
	Path     string
	Status   string
	Revision int
}

// BulkPlan is one submitted group of operations.
type BulkPlan struct {
	PlanID     string
	Status     string
	Operations []BulkOperation
	Results    []BulkResult
	Version    int
	CreatedAt  time.Time
	ExecutedAt time.Time
}

// BulkResource is one resource touched by an applied plan.
type BulkResource struct {
	Path      string
	Value     string
	Revision  int
	UpdatedAt time.Time
}

// ScimBulkStats reports the current sequencer occupancy.
type ScimBulkStats struct {
	Plans      int
	Pending    int
	Applied    int
	Rejected   int
	Resources  int
	AppliedOps int
}

// ScimBulkSequencer validates plans, applies dependent operations in order
// and keeps the resource revisions they produce.
type ScimBulkSequencer struct {
	cfg ScimBulkConfig
	now time.Time
	mu  sync.Mutex
}

// NewScimBulkSequencer builds an empty sequencer with the given bound.
func NewScimBulkSequencer(cfg ScimBulkConfig) *ScimBulkSequencer {
	return &ScimBulkSequencer{cfg: cfg}
}

// Config returns the limits the sequencer was built with.
func (s *ScimBulkSequencer) Config() ScimBulkConfig {
	return s.cfg
}

// SetNow moves the module clock used for plan and resource timestamps.
func (s *ScimBulkSequencer) SetNow(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.now = now
}

// Submit validates one plan and stores it as pending.
func (s *ScimBulkSequencer) Submit(planID string, ops []BulkOperation) (BulkPlan, error) {
	return BulkPlan{}, errNotImplemented
}

// Execute applies every operation of one pending plan in order.
func (s *ScimBulkSequencer) Execute(planID string) (BulkPlan, error) {
	return BulkPlan{}, errNotImplemented
}

// Plan returns one stored plan.
func (s *ScimBulkSequencer) Plan(planID string) (BulkPlan, bool) {
	return BulkPlan{}, false
}

// Resource returns one resource produced by an applied plan.
func (s *ScimBulkSequencer) Resource(path string) (BulkResource, bool) {
	return BulkResource{}, false
}

// Resources returns every resource ordered by path.
func (s *ScimBulkSequencer) Resources() []BulkResource {
	return nil
}

// Stats reports plan counts, resource count and applied operation count.
func (s *ScimBulkSequencer) Stats() ScimBulkStats {
	return ScimBulkStats{}
}

// Snapshot exports plans, resources and the applied identifier ledger.
func (s *ScimBulkSequencer) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole sequencer state from a snapshot.
func (s *ScimBulkSequencer) Restore(data []byte) error {
	return errNotImplemented
}
