package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering equipment and applying wear, damage or
// repairs.
var (
	ErrInvalidRequest    = errors.New("invalid request")
	ErrEquipmentExists   = errors.New("equipment already registered")
	ErrEquipmentNotFound = errors.New("equipment not found")
	ErrEquipmentBroken   = errors.New("equipment is broken")
	ErrNothingToRepair   = errors.New("equipment has no missing durability")
	ErrBadSnapshot       = errors.New("malformed wear snapshot")
)

// WearConfig carries the durability threshold at or below which a piece of
// equipment is considered worn.
type WearConfig struct {
	WornAt int
}

// WearRecord is the visible durability state of one piece of equipment.
type WearRecord struct {
	EquipmentID   string
	MaxDurability int
	Durability    int
	State         string
	TotalApplied  int
	TotalRepaired int
	Repairs       int
}

// WearEntry records one applied wear, damage or repair operation.
type WearEntry struct {
	EquipmentID string
	Kind        string
	Requested   int
	Applied     int
	Durability  int
}

// WearStats reports equipment by state and the durability totals applied.
type WearStats struct {
	Equipment      int
	Intact         int
	Worn           int
	Broken         int
	Repaired       int
	AppliedDamage  int
	RepairedPoints int
	Operations     int
}

// EquipmentWearLedger owns registered equipment, their durability and the
// ordered record of applied operations.
type EquipmentWearLedger struct {
	cfg WearConfig
	mu  sync.Mutex
}

// NewEquipmentWearLedger builds an empty ledger with the given wear threshold.
func NewEquipmentWearLedger(cfg WearConfig) *EquipmentWearLedger {
	return &EquipmentWearLedger{cfg: cfg}
}

// Config returns the wear threshold the ledger was built with.
func (l *EquipmentWearLedger) Config() WearConfig {
	return l.cfg
}

// Register records one piece of equipment with its durability cap.
func (l *EquipmentWearLedger) Register(equipmentID string, maxDurability int) error {
	return errNotImplemented
}

// ApplyWear deducts ordinary wear from the remaining durability.
func (l *EquipmentWearLedger) ApplyWear(equipmentID string, amount int) (WearRecord, error) {
	return WearRecord{}, errNotImplemented
}

// ApplyDamage deducts combat damage from the remaining durability.
func (l *EquipmentWearLedger) ApplyDamage(equipmentID string, damage int) (WearRecord, error) {
	return WearRecord{}, errNotImplemented
}

// Repair restores missing durability without going over the cap.
func (l *EquipmentWearLedger) Repair(equipmentID string, amount int) (WearRecord, error) {
	return WearRecord{}, errNotImplemented
}

// Lookup returns the durability state of one piece of equipment.
func (l *EquipmentWearLedger) Lookup(equipmentID string) (WearRecord, bool) {
	return WearRecord{}, false
}

// Entries returns the ordered operation records of one piece of equipment.
func (l *EquipmentWearLedger) Entries(equipmentID string) ([]WearEntry, error) {
	return nil, errNotImplemented
}

// Stats reports equipment by state and the applied durability totals.
func (l *EquipmentWearLedger) Stats() WearStats {
	return WearStats{}
}

// Snapshot exports equipment states, totals and operation records.
func (l *EquipmentWearLedger) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole ledger state from a snapshot.
func (l *EquipmentWearLedger) Restore(data []byte) error {
	return errNotImplemented
}
