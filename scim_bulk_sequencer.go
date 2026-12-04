package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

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

const (
	snapshotMagic   = "scim-bulk-sequencer"
	snapshotVersion = 1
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

	mu          sync.Mutex
	plans       map[string]*BulkPlan
	resources   map[string]BulkResource
	appliedBulk map[string]struct{}
}

// NewScimBulkSequencer builds an empty sequencer with the given bound.
func NewScimBulkSequencer(cfg ScimBulkConfig) *ScimBulkSequencer {
	return &ScimBulkSequencer{
		cfg:         cfg,
		plans:       make(map[string]*BulkPlan),
		resources:   make(map[string]BulkResource),
		appliedBulk: make(map[string]struct{}),
	}
}

// Config returns the limits the sequencer was built with.
func (s *ScimBulkSequencer) Config() ScimBulkConfig {
	s.mu.Lock()
	defer s.mu.Unlock()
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
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initializeLocked()

	if strings.TrimSpace(planID) == "" {
		return BulkPlan{}, ErrInvalidRequest
	}
	if len(ops) == 0 {
		return BulkPlan{}, ErrInvalidRequest
	}
	if s.cfg.MaxOpsPerPlan > 0 && len(ops) > s.cfg.MaxOpsPerPlan {
		return BulkPlan{}, ErrPlanTooLarge
	}

	seen := make(map[string]struct{}, len(ops))
	for i := range ops {
		op := &ops[i]
		if strings.TrimSpace(op.BulkID) == "" {
			return BulkPlan{}, ErrInvalidRequest
		}
		if !validMethod(op.Method) {
			return BulkPlan{}, ErrInvalidRequest
		}
		if strings.TrimSpace(op.Path) == "" {
			return BulkPlan{}, ErrInvalidRequest
		}
		if _, exists := seen[op.BulkID]; exists {
			return BulkPlan{}, ErrDuplicateBulkID
		}
		for _, dependency := range op.DependsOn {
			if strings.TrimSpace(dependency) == "" {
				return BulkPlan{}, ErrDependencyOrder
			}
			if _, exists := seen[dependency]; !exists {
				return BulkPlan{}, ErrDependencyOrder
			}
		}
		seen[op.BulkID] = struct{}{}
	}

	if _, exists := s.plans[planID]; exists {
		return BulkPlan{}, ErrPlanExists
	}
	for i := range ops {
		if _, reused := s.appliedBulk[ops[i].BulkID]; reused {
			return BulkPlan{}, ErrBulkIDReused
		}
	}

	plan := &BulkPlan{
		PlanID:     planID,
		Status:     PlanStatusPending,
		Operations: cloneOperations(ops),
		Version:    1,
		CreatedAt:  s.clockLocked(),
	}
	s.plans[planID] = plan
	return clonePlan(plan), nil
}

// Execute applies every operation of one pending plan in order.
func (s *ScimBulkSequencer) Execute(planID string) (BulkPlan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	plan, exists := s.plans[planID]
	if !exists {
		return BulkPlan{}, ErrPlanUnknown
	}
	if plan.Status != PlanStatusPending {
		return BulkPlan{}, ErrPlanExecuted
	}

	now := s.clockLocked()
	for i := range plan.Operations {
		if _, reused := s.appliedBulk[plan.Operations[i].BulkID]; reused {
			rejectPlan(plan, now)
			return clonePlan(plan), ErrBulkIDReused
		}
	}

	backups := make(map[string]resourceBackup)
	results := make([]BulkResult, 0, len(plan.Operations))
	for i := range plan.Operations {
		op := plan.Operations[i]
		backupResource(backups, s.resources, op.Path)

		result, ok := s.applyOperationLocked(op, now)
		if !ok {
			restoreResources(s.resources, backups)
			rejectPlan(plan, now)
			return clonePlan(plan), ErrOperationFailed
		}
		results = append(results, result)
	}

	for i := range plan.Operations {
		s.appliedBulk[plan.Operations[i].BulkID] = struct{}{}
	}
	plan.Status = PlanStatusApplied
	plan.Results = results
	plan.ExecutedAt = now
	return clonePlan(plan), nil
}

// Plan returns one stored plan.
func (s *ScimBulkSequencer) Plan(planID string) (BulkPlan, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	plan, exists := s.plans[planID]
	if !exists {
		return BulkPlan{}, false
	}
	return clonePlan(plan), true
}

// Resource returns one resource produced by an applied plan.
func (s *ScimBulkSequencer) Resource(path string) (BulkResource, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	resource, exists := s.resources[path]
	return resource, exists
}

// Resources returns every resource ordered by path.
func (s *ScimBulkSequencer) Resources() []BulkResource {
	s.mu.Lock()
	defer s.mu.Unlock()

	paths := make([]string, 0, len(s.resources))
	for path := range s.resources {
		paths = append(paths, path)
	}
	sort.Strings(paths)

	resources := make([]BulkResource, 0, len(paths))
	for _, path := range paths {
		resources = append(resources, s.resources[path])
	}
	return resources
}

// Stats reports plan counts, resource count and applied operation count.
func (s *ScimBulkSequencer) Stats() ScimBulkStats {
	s.mu.Lock()
	defer s.mu.Unlock()

	stats := ScimBulkStats{
		Plans:     len(s.plans),
		Resources: len(s.resources),
	}
	for _, plan := range s.plans {
		switch plan.Status {
		case PlanStatusPending:
			stats.Pending++
		case PlanStatusApplied:
			stats.Applied++
			for i := range plan.Results {
				if plan.Results[i].Status == ResultStatusApplied {
					stats.AppliedOps++
				}
			}
		case PlanStatusRejected:
			stats.Rejected++
		}
	}
	return stats
}

// Snapshot exports plans, resources and the applied identifier ledger.
func (s *ScimBulkSequencer) Snapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	snapshot := bulkSnapshot{
		Magic:          snapshotMagic,
		FormatVersion:  snapshotVersion,
		Config:         s.cfg,
		Now:            s.now,
		Plans:          make([]BulkPlan, 0, len(s.plans)),
		Resources:      make([]BulkResource, 0, len(s.resources)),
		AppliedBulkIDs: make([]string, 0, len(s.appliedBulk)),
	}

	planIDs := make([]string, 0, len(s.plans))
	for planID := range s.plans {
		planIDs = append(planIDs, planID)
	}
	sort.Strings(planIDs)
	for _, planID := range planIDs {
		snapshot.Plans = append(snapshot.Plans, clonePlan(s.plans[planID]))
	}

	paths := make([]string, 0, len(s.resources))
	for path := range s.resources {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		snapshot.Resources = append(snapshot.Resources, s.resources[path])
	}

	for bulkID := range s.appliedBulk {
		snapshot.AppliedBulkIDs = append(snapshot.AppliedBulkIDs, bulkID)
	}
	sort.Strings(snapshot.AppliedBulkIDs)

	return json.Marshal(snapshot)
}

// Restore replaces the whole sequencer state from a snapshot.
func (s *ScimBulkSequencer) Restore(data []byte) error {
	state, err := decodeSnapshot(data)
	if err != nil {
		return ErrBadSnapshot
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg = state.cfg
	s.now = state.now
	s.plans = state.plans
	s.resources = state.resources
	s.appliedBulk = state.appliedBulk
	return nil
}

type bulkSnapshot struct {
	Magic          string         `json:"magic"`
	FormatVersion  int            `json:"format_version"`
	Config         ScimBulkConfig `json:"config"`
	Now            time.Time      `json:"now"`
	Plans          []BulkPlan     `json:"plans"`
	Resources      []BulkResource `json:"resources"`
	AppliedBulkIDs []string       `json:"applied_bulk_ids"`
}

type restoredState struct {
	cfg         ScimBulkConfig
	now         time.Time
	plans       map[string]*BulkPlan
	resources   map[string]BulkResource
	appliedBulk map[string]struct{}
}

type resourceBackup struct {
	resource BulkResource
	exists   bool
}

func (s *ScimBulkSequencer) clockLocked() time.Time {
	if s.now.IsZero() {
		return time.Now().UTC()
	}
	return s.now
}

func (s *ScimBulkSequencer) initializeLocked() {
	if s.plans == nil {
		s.plans = make(map[string]*BulkPlan)
	}
	if s.resources == nil {
		s.resources = make(map[string]BulkResource)
	}
	if s.appliedBulk == nil {
		s.appliedBulk = make(map[string]struct{})
	}
}

func (s *ScimBulkSequencer) applyOperationLocked(op BulkOperation, now time.Time) (BulkResult, bool) {
	current, exists := s.resources[op.Path]
	result := BulkResult{
		BulkID: op.BulkID,
		Method: op.Method,
		Path:   op.Path,
		Status: ResultStatusApplied,
	}

	switch op.Method {
	case "POST":
		if exists {
			return BulkResult{}, false
		}
		current = BulkResource{
			Path:      op.Path,
			Value:     op.Payload,
			Revision:  1,
			UpdatedAt: now,
		}
		s.resources[op.Path] = current
		result.Revision = current.Revision
	case "PUT":
		if !exists {
			return BulkResult{}, false
		}
		current.Value = op.Payload
		current.Revision++
		current.UpdatedAt = now
		s.resources[op.Path] = current
		result.Revision = current.Revision
	case "PATCH":
		if !exists {
			return BulkResult{}, false
		}
		current.Value += op.Payload
		current.Revision++
		current.UpdatedAt = now
		s.resources[op.Path] = current
		result.Revision = current.Revision
	case "DELETE":
		if !exists {
			return BulkResult{}, false
		}
		result.Revision = current.Revision
		delete(s.resources, op.Path)
	default:
		return BulkResult{}, false
	}

	return result, true
}

func backupResource(backups map[string]resourceBackup, resources map[string]BulkResource, path string) {
	if _, tracked := backups[path]; tracked {
		return
	}
	resource, exists := resources[path]
	backups[path] = resourceBackup{resource: resource, exists: exists}
}

func restoreResources(resources map[string]BulkResource, backups map[string]resourceBackup) {
	for path, backup := range backups {
		if backup.exists {
			resources[path] = backup.resource
		} else {
			delete(resources, path)
		}
	}
}

func rejectPlan(plan *BulkPlan, now time.Time) {
	results := make([]BulkResult, 0, len(plan.Operations))
	for i := range plan.Operations {
		op := plan.Operations[i]
		results = append(results, BulkResult{
			BulkID: op.BulkID,
			Method: op.Method,
			Path:   op.Path,
			Status: ResultStatusRejected,
		})
	}
	plan.Status = PlanStatusRejected
	plan.Results = results
	plan.ExecutedAt = now
}

func validMethod(method string) bool {
	switch method {
	case "POST", "PUT", "PATCH", "DELETE":
		return true
	default:
		return false
	}
}

func cloneOperations(ops []BulkOperation) []BulkOperation {
	cloned := make([]BulkOperation, len(ops))
	copy(cloned, ops)
	for i := range cloned {
		if ops[i].DependsOn != nil {
			cloned[i].DependsOn = append([]string(nil), ops[i].DependsOn...)
		}
	}
	return cloned
}

func clonePlan(plan *BulkPlan) BulkPlan {
	cloned := *plan
	cloned.Operations = cloneOperations(plan.Operations)
	if plan.Results != nil {
		cloned.Results = append([]BulkResult(nil), plan.Results...)
	}
	return cloned
}

func decodeSnapshot(data []byte) (restoredState, error) {
	if len(data) == 0 {
		return restoredState{}, ErrBadSnapshot
	}

	var snapshot bulkSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return restoredState{}, ErrBadSnapshot
	}
	if snapshot.Magic != snapshotMagic || snapshot.FormatVersion != snapshotVersion {
		return restoredState{}, ErrBadSnapshot
	}

	state := restoredState{
		cfg:         snapshot.Config,
		now:         snapshot.Now,
		plans:       make(map[string]*BulkPlan, len(snapshot.Plans)),
		resources:   make(map[string]BulkResource, len(snapshot.Resources)),
		appliedBulk: make(map[string]struct{}, len(snapshot.AppliedBulkIDs)),
	}

	for _, bulkID := range snapshot.AppliedBulkIDs {
		if strings.TrimSpace(bulkID) == "" {
			return restoredState{}, ErrBadSnapshot
		}
		if _, exists := state.appliedBulk[bulkID]; exists {
			return restoredState{}, ErrBadSnapshot
		}
		state.appliedBulk[bulkID] = struct{}{}
	}

	appliedFromPlans := make(map[string]struct{}, len(state.appliedBulk))
	for i := range snapshot.Plans {
		plan := snapshot.Plans[i]
		if strings.TrimSpace(plan.PlanID) == "" {
			return restoredState{}, ErrBadSnapshot
		}
		if _, exists := state.plans[plan.PlanID]; exists {
			return restoredState{}, ErrBadSnapshot
		}
		if err := validateRestoredPlan(&plan, state.appliedBulk, appliedFromPlans); err != nil {
			return restoredState{}, err
		}
		state.plans[plan.PlanID] = &plan
	}
	for bulkID := range state.appliedBulk {
		if _, exists := appliedFromPlans[bulkID]; !exists {
			return restoredState{}, ErrBadSnapshot
		}
	}

	for _, resource := range snapshot.Resources {
		if strings.TrimSpace(resource.Path) == "" || resource.Revision < 1 {
			return restoredState{}, ErrBadSnapshot
		}
		if _, exists := state.resources[resource.Path]; exists {
			return restoredState{}, ErrBadSnapshot
		}
		state.resources[resource.Path] = resource
	}

	return state, nil
}

func validateRestoredPlan(plan *BulkPlan, appliedBulk, appliedFromPlans map[string]struct{}) error {
	if plan.Status != PlanStatusPending && plan.Status != PlanStatusApplied && plan.Status != PlanStatusRejected {
		return ErrBadSnapshot
	}
	if plan.Version < 1 {
		return ErrBadSnapshot
	}
	if len(plan.Operations) == 0 {
		return ErrBadSnapshot
	}

	seen := make(map[string]struct{}, len(plan.Operations))
	for i := range plan.Operations {
		op := &plan.Operations[i]
		if strings.TrimSpace(op.BulkID) == "" || !validMethod(op.Method) || strings.TrimSpace(op.Path) == "" {
			return ErrBadSnapshot
		}
		if _, exists := seen[op.BulkID]; exists {
			return ErrBadSnapshot
		}
		for _, dependency := range op.DependsOn {
			if strings.TrimSpace(dependency) == "" {
				return ErrBadSnapshot
			}
			if _, exists := seen[dependency]; !exists {
				return ErrBadSnapshot
			}
		}
		seen[op.BulkID] = struct{}{}
	}

	switch plan.Status {
	case PlanStatusPending:
		if len(plan.Results) != 0 {
			return ErrBadSnapshot
		}
	case PlanStatusApplied, PlanStatusRejected:
		if len(plan.Results) != len(plan.Operations) {
			return ErrBadSnapshot
		}
		for i := range plan.Results {
			result := &plan.Results[i]
			op := &plan.Operations[i]
			if result.BulkID != op.BulkID || result.Method != op.Method || result.Path != op.Path {
				return ErrBadSnapshot
			}
			if plan.Status == PlanStatusApplied && result.Status != ResultStatusApplied {
				return ErrBadSnapshot
			}
			if plan.Status == PlanStatusRejected && result.Status != ResultStatusRejected {
				return ErrBadSnapshot
			}
			if plan.Status == PlanStatusApplied && result.Revision < 1 {
				return ErrBadSnapshot
			}
			if plan.Status == PlanStatusApplied {
				if _, exists := appliedBulk[result.BulkID]; !exists {
					return ErrBadSnapshot
				}
				if _, exists := appliedFromPlans[result.BulkID]; exists {
					return ErrBadSnapshot
				}
				appliedFromPlans[result.BulkID] = struct{}{}
			}
		}
	}
	return nil
}
