package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch60-go-game-dev-14"
)

func newWearLedger(wornAt int) *impl.EquipmentWearLedger {
	return impl.NewEquipmentWearLedger(impl.WearConfig{WornAt: wornAt})
}

func mustRegisterGear(t *testing.T, l *impl.EquipmentWearLedger, equipmentID string, max int) {
	t.Helper()
	if err := l.Register(equipmentID, max); err != nil {
		t.Fatalf("Register(%q, %d) failed: %v", equipmentID, max, err)
	}
}

func mustWear(t *testing.T, l *impl.EquipmentWearLedger, equipmentID string, amount int) impl.WearRecord {
	t.Helper()
	record, err := l.ApplyWear(equipmentID, amount)
	if err != nil {
		t.Fatalf("ApplyWear(%q, %d) failed: %v", equipmentID, amount, err)
	}
	return record
}

func mustDamage(t *testing.T, l *impl.EquipmentWearLedger, equipmentID string, damage int) impl.WearRecord {
	t.Helper()
	record, err := l.ApplyDamage(equipmentID, damage)
	if err != nil {
		t.Fatalf("ApplyDamage(%q, %d) failed: %v", equipmentID, damage, err)
	}
	return record
}

func mustRepair(t *testing.T, l *impl.EquipmentWearLedger, equipmentID string, amount int) impl.WearRecord {
	t.Helper()
	record, err := l.Repair(equipmentID, amount)
	if err != nil {
		t.Fatalf("Repair(%q, %d) failed: %v", equipmentID, amount, err)
	}
	return record
}

func TestRegisterValidatesAndRejectsDuplicates(t *testing.T) {
	l := newWearLedger(3)
	if err := l.Register(" ", 10); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank equipment error = %v, want ErrInvalidRequest", err)
	}
	if err := l.Register("e1", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero durability cap error = %v, want ErrInvalidRequest", err)
	}
	mustRegisterGear(t, l, "e1", 10)
	if err := l.Register("e1", 20); !errors.Is(err, impl.ErrEquipmentExists) {
		t.Fatalf("duplicate equipment error = %v, want ErrEquipmentExists", err)
	}
	record, ok := l.Lookup("e1")
	if !ok || record.State != "intact" || record.Durability != 10 || record.MaxDurability != 10 {
		t.Fatalf("record = %+v/%v, want intact at 10/10", record, ok)
	}
}

func TestWearReducesDurabilityAndChangesState(t *testing.T) {
	l := newWearLedger(3)
	mustRegisterGear(t, l, "e1", 10)
	record := mustWear(t, l, "e1", 3)
	if record.Durability != 7 || record.State != "intact" || record.TotalApplied != 3 {
		t.Fatalf("record after first wear = %+v, want 7 intact with 3 applied", record)
	}
	record = mustWear(t, l, "e1", 4)
	if record.Durability != 3 || record.State != "worn" || record.TotalApplied != 7 {
		t.Fatalf("record after second wear = %+v, want 3 worn with 7 applied", record)
	}
}

func TestWearToZeroBreaksEquipment(t *testing.T) {
	l := newWearLedger(3)
	mustRegisterGear(t, l, "e1", 10)
	record := mustWear(t, l, "e1", 10)
	if record.Durability != 0 || record.State != "broken" {
		t.Fatalf("record after lethal wear = %+v, want broken at 0", record)
	}
	if _, err := l.ApplyWear("e1", 1); !errors.Is(err, impl.ErrEquipmentBroken) {
		t.Fatalf("wear on broken equipment error = %v, want ErrEquipmentBroken", err)
	}
	if stats := l.Stats(); stats.Broken != 1 {
		t.Fatalf("stats = %+v, want one broken piece", stats)
	}
}

func TestDamageDeductsDurability(t *testing.T) {
	l := newWearLedger(3)
	mustRegisterGear(t, l, "e1", 10)
	record := mustDamage(t, l, "e1", 2)
	if record.Durability != 8 || record.State != "intact" || record.TotalApplied != 2 {
		t.Fatalf("record after damage = %+v, want 8 intact with 2 applied", record)
	}
	entries, err := l.Entries("e1")
	if err != nil {
		t.Fatalf("Entries failed: %v", err)
	}
	if len(entries) != 1 || entries[0].Kind != "damage" || entries[0].Applied != 2 {
		t.Fatalf("entries = %+v, want one damage record of 2", entries)
	}
}

func TestWearAndDamageRejectBadInput(t *testing.T) {
	l := newWearLedger(3)
	if _, err := l.ApplyWear("ghost", 1); !errors.Is(err, impl.ErrEquipmentNotFound) {
		t.Fatalf("wear unknown equipment error = %v, want ErrEquipmentNotFound", err)
	}
	if _, err := l.ApplyWear("ghost", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero wear error = %v, want ErrInvalidRequest", err)
	}
	if _, err := l.ApplyDamage("ghost", -2); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative damage error = %v, want ErrInvalidRequest", err)
	}
	mustRegisterGear(t, l, "e1", 10)
	if _, err := l.ApplyDamage("e1", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero damage error = %v, want ErrInvalidRequest", err)
	}
	if stats := l.Stats(); stats.Intact != 1 || stats.Operations != 0 {
		t.Fatalf("stats after rejected operations = %+v, want one intact piece and no operations", stats)
	}
}

func TestRepairRestoresMissingDurability(t *testing.T) {
	l := newWearLedger(3)
	mustRegisterGear(t, l, "e1", 10)
	mustWear(t, l, "e1", 4)
	record := mustRepair(t, l, "e1", 4)
	if record.Durability != 10 || record.State != "repaired" || record.TotalRepaired != 4 || record.Repairs != 1 {
		t.Fatalf("record after repair = %+v, want repaired at 10 with 4 restored", record)
	}
	record = mustWear(t, l, "e1", 1)
	if record.Durability != 9 || record.State != "intact" {
		t.Fatalf("record after wear following repair = %+v, want 9 intact", record)
	}
}

func TestRepairFromBrokenState(t *testing.T) {
	l := newWearLedger(3)
	mustRegisterGear(t, l, "e1", 10)
	mustWear(t, l, "e1", 10)
	record := mustRepair(t, l, "e1", 3)
	if record.Durability != 3 || record.State != "worn" {
		t.Fatalf("record after partial repair = %+v, want 3 worn", record)
	}
	record = mustRepair(t, l, "e1", 7)
	if record.Durability != 10 || record.State != "repaired" || record.TotalRepaired != 10 || record.Repairs != 2 {
		t.Fatalf("record after full repair = %+v, want repaired at 10 with 10 restored", record)
	}
}

func TestRepairRejectsBadInput(t *testing.T) {
	l := newWearLedger(3)
	if _, err := l.Repair("ghost", 1); !errors.Is(err, impl.ErrEquipmentNotFound) {
		t.Fatalf("repair unknown equipment error = %v, want ErrEquipmentNotFound", err)
	}
	if _, err := l.Repair("ghost", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero repair error = %v, want ErrInvalidRequest", err)
	}
	mustRegisterGear(t, l, "e1", 10)
	if _, err := l.Repair("e1", 5); !errors.Is(err, impl.ErrNothingToRepair) {
		t.Fatalf("repair at cap error = %v, want ErrNothingToRepair", err)
	}
	entries, err := l.Entries("e1")
	if err != nil {
		t.Fatalf("Entries failed: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("entries after rejected repair = %+v, want none", entries)
	}
}

func TestBrokenEquipmentRejectsWearAndDamage(t *testing.T) {
	l := newWearLedger(3)
	mustRegisterGear(t, l, "e1", 10)
	mustDamage(t, l, "e1", 10)
	if _, err := l.ApplyWear("e1", 1); !errors.Is(err, impl.ErrEquipmentBroken) {
		t.Fatalf("wear on broken error = %v, want ErrEquipmentBroken", err)
	}
	if _, err := l.ApplyDamage("e1", 1); !errors.Is(err, impl.ErrEquipmentBroken) {
		t.Fatalf("damage on broken error = %v, want ErrEquipmentBroken", err)
	}
	if record, _ := l.Lookup("e1"); record.Durability != 0 || record.State != "broken" {
		t.Fatalf("broken record = %+v, want zero durability", record)
	}
}

func TestEntriesKeepOperationOrderAndAmounts(t *testing.T) {
	l := newWearLedger(3)
	mustRegisterGear(t, l, "e1", 10)
	mustWear(t, l, "e1", 2)
	mustDamage(t, l, "e1", 3)
	mustRepair(t, l, "e1", 1)
	entries, err := l.Entries("e1")
	if err != nil {
		t.Fatalf("Entries failed: %v", err)
	}
	if len(entries) != 3 {
		t.Fatalf("entry count = %d, want 3", len(entries))
	}
	wantKinds := []string{"wear", "damage", "repair"}
	wantApplied := []int{2, 3, 1}
	wantDurability := []int{8, 5, 6}
	for i, entry := range entries {
		if entry.Kind != wantKinds[i] || entry.Applied != wantApplied[i] || entry.Durability != wantDurability[i] {
			t.Fatalf("entry %d = %+v, want kind %q applied %d durability %d", i, entry, wantKinds[i], wantApplied[i], wantDurability[i])
		}
	}
}

func TestStatsCountEquipmentByState(t *testing.T) {
	l := newWearLedger(3)
	mustRegisterGear(t, l, "e-intact", 10)
	mustRegisterGear(t, l, "e-worn", 10)
	mustWear(t, l, "e-worn", 8)
	mustRegisterGear(t, l, "e-broken", 10)
	mustWear(t, l, "e-broken", 10)
	mustRegisterGear(t, l, "e-repaired", 10)
	mustWear(t, l, "e-repaired", 5)
	mustRepair(t, l, "e-repaired", 5)
	mustRegisterGear(t, l, "e-worn2", 10)
	mustWear(t, l, "e-worn2", 9)
	stats := l.Stats()
	if stats.Equipment != 5 || stats.Intact != 1 || stats.Worn != 2 || stats.Broken != 1 || stats.Repaired != 1 {
		t.Fatalf("state counts = %+v, want 5 equipment split 1/2/1/1", stats)
	}
	if stats.AppliedDamage != 32 || stats.RepairedPoints != 5 || stats.Operations != 5 {
		t.Fatalf("totals = %+v, want 32 applied, 5 repaired and 5 operations", stats)
	}
}

func TestConcurrentWearNeverExceedsDurability(t *testing.T) {
	l := newWearLedger(3)
	mustRegisterGear(t, l, "e1", 100)

	const workers = 200
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := l.ApplyWear("e1", 1)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)

	successes := 0
	failures := 0
	for err := range errs {
		if err == nil {
			successes++
			continue
		}
		if !errors.Is(err, impl.ErrEquipmentBroken) {
			t.Fatalf("concurrent wear error = %v, want ErrEquipmentBroken", err)
		}
		failures++
	}
	if successes != 100 || failures != 100 {
		t.Fatalf("successes/failures = %d/%d, want 100/100", successes, failures)
	}
	record, _ := l.Lookup("e1")
	if record.Durability != 0 || record.State != "broken" || record.TotalApplied != 100 {
		t.Fatalf("final record = %+v, want broken at 0 with 100 applied", record)
	}
}

func TestSnapshotRestorePreservesLedger(t *testing.T) {
	l := newWearLedger(3)
	mustRegisterGear(t, l, "e1", 10)
	mustRegisterGear(t, l, "e2", 20)
	mustWear(t, l, "e1", 4)
	mustDamage(t, l, "e2", 5)
	mustRepair(t, l, "e1", 2)
	data, err := l.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}

	restored := newWearLedger(3)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	for _, equipmentID := range []string{"e1", "e2"} {
		before, _ := l.Lookup(equipmentID)
		after, ok := restored.Lookup(equipmentID)
		if !ok || after != before {
			t.Fatalf("restored %q = %+v/%v, want %+v", equipmentID, after, ok, before)
		}
	}
	beforeEntries, _ := l.Entries("e2")
	afterEntries, _ := restored.Entries("e2")
	if len(beforeEntries) != len(afterEntries) || len(afterEntries) != 1 {
		t.Fatalf("restored entries = %+v, want %+v", afterEntries, beforeEntries)
	}
	if restored.Stats() != l.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), l.Stats())
	}
	record := mustWear(t, restored, "e1", 5)
	if record.Durability != 3 || record.State != "worn" {
		t.Fatalf("record after restore and wear = %+v, want 3 worn", record)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	l := newWearLedger(3)
	mustRegisterGear(t, l, "e1", 10)
	mustWear(t, l, "e1", 3)
	if err := l.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := l.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if record, ok := l.Lookup("e1"); !ok || record.Durability != 7 {
		t.Fatalf("record after bad restore = %+v/%v, want durability 7", record, ok)
	}
	if err := l.Register("e1", 20); !errors.Is(err, impl.ErrEquipmentExists) {
		t.Fatalf("duplicate register after bad restore error = %v, want ErrEquipmentExists", err)
	}
}

func TestLookupUnknownAndConfig(t *testing.T) {
	l := impl.NewEquipmentWearLedger(impl.WearConfig{WornAt: 4})
	if l.Config().WornAt != 4 {
		t.Fatalf("Config = %+v, want worn threshold 4", l.Config())
	}
	if _, ok := l.Lookup("ghost"); ok {
		t.Fatal("Lookup reported unknown equipment")
	}
	mustRegisterGear(t, l, "e1", 12)
	record, ok := l.Lookup("e1")
	if !ok || record.Durability != 12 || record.State != "intact" {
		t.Fatalf("Lookup = %+v/%v, want intact at 12", record, ok)
	}
}
