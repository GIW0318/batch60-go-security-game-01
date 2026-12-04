package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"sort"
	"strings"
	"sync"
)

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
	cfg       WearConfig
	mu        sync.Mutex
	equipment map[string]*equipmentState
}

type equipmentState struct {
	equipmentID   string
	maxDurability int
	durability    int
	state         string
	totalApplied  int
	totalRepaired int
	repairs       int
	entries       []WearEntry
}

// NewEquipmentWearLedger builds an empty ledger with the given wear threshold.
func NewEquipmentWearLedger(cfg WearConfig) *EquipmentWearLedger {
	return &EquipmentWearLedger{
		cfg:       cfg,
		equipment: make(map[string]*equipmentState),
	}
}

// Config returns the wear threshold the ledger was built with.
func (l *EquipmentWearLedger) Config() WearConfig {
	return l.cfg
}

// Register records one piece of equipment with its durability cap.
func (l *EquipmentWearLedger) Register(equipmentID string, maxDurability int) error {
	if strings.TrimSpace(equipmentID) == "" || maxDurability <= 0 {
		return ErrInvalidRequest
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	if _, ok := l.equipment[equipmentID]; ok {
		return ErrEquipmentExists
	}
	if l.equipment == nil {
		l.equipment = make(map[string]*equipmentState)
	}
	l.equipment[equipmentID] = &equipmentState{
		equipmentID:   equipmentID,
		maxDurability: maxDurability,
		durability:    maxDurability,
		state:         "intact",
	}
	return nil
}

// ApplyWear deducts ordinary wear from the remaining durability.
func (l *EquipmentWearLedger) ApplyWear(equipmentID string, amount int) (WearRecord, error) {
	return l.applyDeduction(equipmentID, amount, "wear")
}

// ApplyDamage deducts combat damage from the remaining durability.
func (l *EquipmentWearLedger) ApplyDamage(equipmentID string, damage int) (WearRecord, error) {
	return l.applyDeduction(equipmentID, damage, "damage")
}

func (l *EquipmentWearLedger) applyDeduction(equipmentID string, amount int, kind string) (WearRecord, error) {
	if amount <= 0 {
		return WearRecord{}, ErrInvalidRequest
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	equipment, ok := l.equipment[equipmentID]
	if !ok {
		return WearRecord{}, ErrEquipmentNotFound
	}
	if equipment.state == "broken" {
		return WearRecord{}, ErrEquipmentBroken
	}

	applied := amount
	if applied > equipment.durability {
		applied = equipment.durability
	}
	equipment.durability -= applied
	equipment.totalApplied += applied
	equipment.state = l.stateForDurability(equipment.durability)
	equipment.entries = append(equipment.entries, WearEntry{
		EquipmentID: equipmentID,
		Kind:        kind,
		Requested:   amount,
		Applied:     applied,
		Durability:  equipment.durability,
	})

	return equipment.record(), nil
}

// Repair restores missing durability without going over the cap.
func (l *EquipmentWearLedger) Repair(equipmentID string, amount int) (WearRecord, error) {
	if amount <= 0 {
		return WearRecord{}, ErrInvalidRequest
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	equipment, ok := l.equipment[equipmentID]
	if !ok {
		return WearRecord{}, ErrEquipmentNotFound
	}

	gap := equipment.maxDurability - equipment.durability
	if gap <= 0 {
		return equipment.record(), ErrNothingToRepair
	}

	applied := amount
	if applied > gap {
		applied = gap
	}
	equipment.durability += applied
	equipment.totalRepaired += applied
	equipment.repairs++
	if equipment.durability == equipment.maxDurability {
		equipment.state = "repaired"
	} else {
		equipment.state = l.stateForDurability(equipment.durability)
	}
	equipment.entries = append(equipment.entries, WearEntry{
		EquipmentID: equipmentID,
		Kind:        "repair",
		Requested:   amount,
		Applied:     applied,
		Durability:  equipment.durability,
	})

	return equipment.record(), nil
}

// Lookup returns the durability state of one piece of equipment.
func (l *EquipmentWearLedger) Lookup(equipmentID string) (WearRecord, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()

	equipment, ok := l.equipment[equipmentID]
	if !ok {
		return WearRecord{}, false
	}
	return equipment.record(), true
}

// Entries returns the ordered operation records of one piece of equipment.
func (l *EquipmentWearLedger) Entries(equipmentID string) ([]WearEntry, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	equipment, ok := l.equipment[equipmentID]
	if !ok {
		return nil, ErrEquipmentNotFound
	}
	entries := make([]WearEntry, len(equipment.entries))
	copy(entries, equipment.entries)
	return entries, nil
}

// Stats reports equipment by state and the applied durability totals.
func (l *EquipmentWearLedger) Stats() WearStats {
	l.mu.Lock()
	defer l.mu.Unlock()

	stats := WearStats{Equipment: len(l.equipment)}
	for _, equipment := range l.equipment {
		switch equipment.state {
		case "intact":
			stats.Intact++
		case "worn":
			stats.Worn++
		case "broken":
			stats.Broken++
		case "repaired":
			stats.Repaired++
		}
		stats.AppliedDamage += equipment.totalApplied
		stats.RepairedPoints += equipment.totalRepaired
		stats.Operations += len(equipment.entries)
	}
	return stats
}

// Snapshot exports equipment states, totals and operation records.
func (l *EquipmentWearLedger) Snapshot() ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	ids := make([]string, 0, len(l.equipment))
	for equipmentID := range l.equipment {
		ids = append(ids, equipmentID)
	}
	sort.Strings(ids)

	snapshot := wearSnapshot{
		Version:   wearSnapshotVersion,
		Equipment: make([]snapshotEquipment, 0, len(ids)),
	}
	for _, equipmentID := range ids {
		equipment := l.equipment[equipmentID]
		entries := make([]WearEntry, len(equipment.entries))
		copy(entries, equipment.entries)
		snapshot.Equipment = append(snapshot.Equipment, snapshotEquipment{
			EquipmentID:   equipment.equipmentID,
			MaxDurability: equipment.maxDurability,
			Durability:    equipment.durability,
			State:         equipment.state,
			TotalApplied:  equipment.totalApplied,
			TotalRepaired: equipment.totalRepaired,
			Repairs:       equipment.repairs,
			Entries:       entries,
		})
	}

	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, ErrBadSnapshot
	}
	return data, nil
}

// Restore replaces the whole ledger state from a snapshot.
func (l *EquipmentWearLedger) Restore(data []byte) error {
	if len(bytes.TrimSpace(data)) == 0 {
		return ErrBadSnapshot
	}

	var snapshot wearSnapshot
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&snapshot); err != nil {
		return ErrBadSnapshot
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return ErrBadSnapshot
	}
	if snapshot.Version != wearSnapshotVersion {
		return ErrBadSnapshot
	}

	equipment := make(map[string]*equipmentState, len(snapshot.Equipment))
	for _, item := range snapshot.Equipment {
		state, err := validateSnapshotEquipment(item)
		if err != nil {
			return ErrBadSnapshot
		}
		if _, exists := equipment[state.equipmentID]; exists {
			return ErrBadSnapshot
		}
		equipment[state.equipmentID] = state
	}

	l.mu.Lock()
	l.equipment = equipment
	l.mu.Unlock()
	return nil
}

func (l *EquipmentWearLedger) stateForDurability(durability int) string {
	if durability == 0 {
		return "broken"
	}
	if durability <= l.cfg.WornAt {
		return "worn"
	}
	return "intact"
}

func (e *equipmentState) record() WearRecord {
	return WearRecord{
		EquipmentID:   e.equipmentID,
		MaxDurability: e.maxDurability,
		Durability:    e.durability,
		State:         e.state,
		TotalApplied:  e.totalApplied,
		TotalRepaired: e.totalRepaired,
		Repairs:       e.repairs,
	}
}

const wearSnapshotVersion = 1

type wearSnapshot struct {
	Version   int                 `json:"version"`
	Equipment []snapshotEquipment `json:"equipment"`
}

type snapshotEquipment struct {
	EquipmentID   string      `json:"equipment_id"`
	MaxDurability int         `json:"max_durability"`
	Durability    int         `json:"durability"`
	State         string      `json:"state"`
	TotalApplied  int         `json:"total_applied"`
	TotalRepaired int         `json:"total_repaired"`
	Repairs       int         `json:"repairs"`
	Entries       []WearEntry `json:"entries"`
}

func validateSnapshotEquipment(item snapshotEquipment) (*equipmentState, error) {
	if strings.TrimSpace(item.EquipmentID) == "" || item.MaxDurability <= 0 {
		return nil, ErrBadSnapshot
	}
	if item.Durability < 0 || item.Durability > item.MaxDurability {
		return nil, ErrBadSnapshot
	}
	switch item.State {
	case "intact", "worn", "broken", "repaired":
	default:
		return nil, ErrBadSnapshot
	}
	if item.Durability == 0 && item.State != "broken" {
		return nil, ErrBadSnapshot
	}
	if item.Durability > 0 && item.State == "broken" {
		return nil, ErrBadSnapshot
	}
	if item.State == "repaired" && item.Durability != item.MaxDurability {
		return nil, ErrBadSnapshot
	}
	if item.TotalApplied < 0 || item.TotalRepaired < 0 || item.Repairs < 0 {
		return nil, ErrBadSnapshot
	}
	if int64(item.TotalApplied)-int64(item.TotalRepaired) != int64(item.MaxDurability-item.Durability) {
		return nil, ErrBadSnapshot
	}

	durability := item.MaxDurability
	var totalApplied, totalRepaired, repairs int
	for _, entry := range item.Entries {
		if entry.EquipmentID != item.EquipmentID || entry.Requested <= 0 || entry.Applied <= 0 {
			return nil, ErrBadSnapshot
		}
		if entry.Applied > entry.Requested {
			return nil, ErrBadSnapshot
		}

		switch entry.Kind {
		case "wear", "damage":
			if durability <= 0 {
				return nil, ErrBadSnapshot
			}
			applied := entry.Requested
			if applied > durability {
				applied = durability
			}
			if entry.Applied != applied {
				return nil, ErrBadSnapshot
			}
			durability -= applied
			totalApplied += applied
		case "repair":
			gap := item.MaxDurability - durability
			if gap <= 0 {
				return nil, ErrBadSnapshot
			}
			applied := entry.Requested
			if applied > gap {
				applied = gap
			}
			if entry.Applied != applied {
				return nil, ErrBadSnapshot
			}
			durability += applied
			totalRepaired += applied
			repairs++
		default:
			return nil, ErrBadSnapshot
		}
		if durability < 0 || durability > item.MaxDurability || entry.Durability != durability {
			return nil, ErrBadSnapshot
		}
	}

	if durability != item.Durability || totalApplied != item.TotalApplied || totalRepaired != item.TotalRepaired || repairs != item.Repairs {
		return nil, ErrBadSnapshot
	}

	entries := make([]WearEntry, len(item.Entries))
	copy(entries, item.Entries)
	return &equipmentState{
		equipmentID:   item.EquipmentID,
		maxDurability: item.MaxDurability,
		durability:    item.Durability,
		state:         item.State,
		totalApplied:  item.TotalApplied,
		totalRepaired: item.TotalRepaired,
		repairs:       item.Repairs,
		entries:       entries,
	}, nil
}
