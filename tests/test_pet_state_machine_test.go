package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch60-go-game-dev-15"
)

func newPetMachine(max int) *impl.PetStateMachine {
	return impl.NewPetStateMachine(impl.PetConfig{MaxPets: max})
}

func mustSpawnPet(t *testing.T, m *impl.PetStateMachine, petID, ownerID string, maxHP int) {
	t.Helper()
	if err := m.Spawn(petID, ownerID, maxHP); err != nil {
		t.Fatalf("Spawn(%q, %q, %d) failed: %v", petID, ownerID, maxHP, err)
	}
}

func mustFollowPet(t *testing.T, m *impl.PetStateMachine, petID string) {
	t.Helper()
	if err := m.Follow(petID); err != nil {
		t.Fatalf("Follow(%q) failed: %v", petID, err)
	}
}

func mustAttackPet(t *testing.T, m *impl.PetStateMachine, petID, targetID string) {
	t.Helper()
	if err := m.Attack(petID, targetID); err != nil {
		t.Fatalf("Attack(%q, %q) failed: %v", petID, targetID, err)
	}
}

func TestSpawnValidatesAndRejectsDuplicates(t *testing.T) {
	m := newPetMachine(2)
	if err := m.Spawn(" ", "owner-1", 10); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank pet error = %v, want ErrInvalidRequest", err)
	}
	if err := m.Spawn("pet-1", "", 10); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank owner error = %v, want ErrInvalidRequest", err)
	}
	if err := m.Spawn("pet-1", "owner-1", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero health cap error = %v, want ErrInvalidRequest", err)
	}
	mustSpawnPet(t, m, "pet-1", "owner-1", 10)
	if err := m.Spawn("pet-1", "owner-2", 10); !errors.Is(err, impl.ErrPetExists) {
		t.Fatalf("duplicate pet error = %v, want ErrPetExists", err)
	}
	mustSpawnPet(t, m, "pet-2", "owner-1", 10)
	if err := m.Spawn("pet-3", "owner-1", 10); !errors.Is(err, impl.ErrPetLimit) {
		t.Fatalf("third pet error = %v, want ErrPetLimit", err)
	}
	pet, ok := m.Lookup("pet-1")
	if !ok || pet.State != "idle" || pet.HP != 10 || pet.MaxHP != 10 || pet.OwnerID != "owner-1" {
		t.Fatalf("pet = %+v/%v, want idle pet owned by owner-1", pet, ok)
	}
}

func TestFollowIsIdempotent(t *testing.T) {
	m := newPetMachine(2)
	mustSpawnPet(t, m, "pet-1", "owner-1", 10)
	mustFollowPet(t, m, "pet-1")
	if pet, _ := m.Lookup("pet-1"); pet.State != "follow" {
		t.Fatalf("state = %q, want follow", pet.State)
	}
	mustFollowPet(t, m, "pet-1")
	if pet, _ := m.Lookup("pet-1"); pet.State != "follow" {
		t.Fatalf("state after repeated follow = %q, want follow", pet.State)
	}
}

func TestAttackRequiresFollowState(t *testing.T) {
	m := newPetMachine(2)
	mustSpawnPet(t, m, "pet-1", "owner-1", 10)
	if err := m.Attack("pet-1", "target-1"); !errors.Is(err, impl.ErrInvalidTransition) {
		t.Fatalf("attack from idle error = %v, want ErrInvalidTransition", err)
	}
	mustFollowPet(t, m, "pet-1")
	if err := m.Attack("pet-1", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank target error = %v, want ErrInvalidRequest", err)
	}
	mustAttackPet(t, m, "pet-1", "target-1")
	pet, _ := m.Lookup("pet-1")
	if pet.State != "attack" || pet.TargetID != "target-1" {
		t.Fatalf("pet after attack = %+v, want attack on target-1", pet)
	}
}

func TestRetargetRequiresAttackingState(t *testing.T) {
	m := newPetMachine(2)
	mustSpawnPet(t, m, "pet-1", "owner-1", 10)
	mustFollowPet(t, m, "pet-1")
	if err := m.Retarget("pet-1", "target-2"); !errors.Is(err, impl.ErrInvalidTransition) {
		t.Fatalf("retarget while following error = %v, want ErrInvalidTransition", err)
	}
	mustAttackPet(t, m, "pet-1", "target-1")
	if err := m.Retarget("pet-1", ""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank retarget error = %v, want ErrInvalidRequest", err)
	}
	if err := m.Retarget("pet-1", "target-2"); err != nil {
		t.Fatalf("Retarget(target-2) failed: %v", err)
	}
	if err := m.Retarget("pet-1", "target-2"); err != nil {
		t.Fatalf("repeated Retarget(target-2) failed: %v", err)
	}
	if pet, _ := m.Lookup("pet-1"); pet.TargetID != "target-2" || pet.State != "attack" {
		t.Fatalf("pet after retarget = %+v, want attack on target-2", pet)
	}
}

func TestTargetLostRequiresAttackingState(t *testing.T) {
	m := newPetMachine(2)
	mustSpawnPet(t, m, "pet-1", "owner-1", 10)
	mustFollowPet(t, m, "pet-1")
	if err := m.TargetLost("pet-1"); !errors.Is(err, impl.ErrInvalidTransition) {
		t.Fatalf("target lost while following error = %v, want ErrInvalidTransition", err)
	}
	if err := m.TargetLost("pet-ghost"); !errors.Is(err, impl.ErrPetNotFound) {
		t.Fatalf("target lost unknown pet error = %v, want ErrPetNotFound", err)
	}
}

func TestDamageDownsPetAtZero(t *testing.T) {
	m := newPetMachine(2)
	mustSpawnPet(t, m, "pet-1", "owner-1", 10)
	mustFollowPet(t, m, "pet-1")
	pet, err := m.ApplyDamage("pet-1", 4)
	if err != nil || pet.HP != 6 || pet.State != "follow" {
		t.Fatalf("pet after first damage = %+v/%v, want 6 follow", pet, err)
	}
	pet, err = m.ApplyDamage("pet-1", 6)
	if err != nil || pet.HP != 0 || pet.State != "down" || pet.TargetID != "" {
		t.Fatalf("pet after lethal damage = %+v/%v, want down at zero", pet, err)
	}
}

func TestDownPetRejectsFollowAttackAndDamage(t *testing.T) {
	m := newPetMachine(2)
	mustSpawnPet(t, m, "pet-1", "owner-1", 10)
	if _, err := m.ApplyDamage("pet-1", 10); err != nil {
		t.Fatalf("lethal damage failed: %v", err)
	}
	if err := m.Follow("pet-1"); !errors.Is(err, impl.ErrPetDown) {
		t.Fatalf("follow down pet error = %v, want ErrPetDown", err)
	}
	if err := m.Attack("pet-1", "target-1"); !errors.Is(err, impl.ErrPetDown) {
		t.Fatalf("attack down pet error = %v, want ErrPetDown", err)
	}
	if _, err := m.ApplyDamage("pet-1", 1); !errors.Is(err, impl.ErrPetDown) {
		t.Fatalf("damage down pet error = %v, want ErrPetDown", err)
	}
}

func TestReviveRestoresIdleAtFullHealth(t *testing.T) {
	m := newPetMachine(2)
	mustSpawnPet(t, m, "pet-1", "owner-1", 12)
	if _, err := m.ApplyDamage("pet-1", 12); err != nil {
		t.Fatalf("lethal damage failed: %v", err)
	}
	if err := m.Revive("pet-1"); err != nil {
		t.Fatalf("Revive failed: %v", err)
	}
	pet, _ := m.Lookup("pet-1")
	if pet.State != "idle" || pet.HP != 12 || pet.TargetID != "" {
		t.Fatalf("pet after revive = %+v, want idle at 12", pet)
	}
	if err := m.Revive("pet-1"); !errors.Is(err, impl.ErrInvalidTransition) {
		t.Fatalf("revive idle pet error = %v, want ErrInvalidTransition", err)
	}
}

func TestNotifyOwnerDownRequiresKnownOwner(t *testing.T) {
	m := newPetMachine(2)
	if _, err := m.NotifyOwnerDown("owner-ghost"); !errors.Is(err, impl.ErrOwnerNotFound) {
		t.Fatalf("unknown owner error = %v, want ErrOwnerNotFound", err)
	}
}

func TestDespawnRemovesPet(t *testing.T) {
	m := newPetMachine(2)
	mustSpawnPet(t, m, "pet-1", "owner-1", 10)
	if err := m.Despawn("pet-1"); err != nil {
		t.Fatalf("Despawn failed: %v", err)
	}
	if _, ok := m.Lookup("pet-1"); ok {
		t.Fatal("despawned pet is still visible")
	}
	if err := m.Despawn("pet-1"); !errors.Is(err, impl.ErrPetNotFound) {
		t.Fatalf("second despawn error = %v, want ErrPetNotFound", err)
	}
	if stats := m.Stats(); stats.Total != 0 {
		t.Fatalf("stats after despawn = %+v, want no pets", stats)
	}
}

func TestConcurrentDamageStopsAtZero(t *testing.T) {
	m := newPetMachine(2)
	mustSpawnPet(t, m, "pet-1", "owner-1", 5)

	const workers = 20
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := m.ApplyDamage("pet-1", 1)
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
		if !errors.Is(err, impl.ErrPetDown) {
			t.Fatalf("concurrent damage error = %v, want ErrPetDown", err)
		}
		failures++
	}
	if successes != 5 || failures != 15 {
		t.Fatalf("successes/failures = %d/%d, want 5/15", successes, failures)
	}
	pet, _ := m.Lookup("pet-1")
	if pet.HP != 0 || pet.State != "down" {
		t.Fatalf("final pet = %+v, want down at zero", pet)
	}
}

func TestSnapshotRestorePreservesPets(t *testing.T) {
	m := newPetMachine(4)
	mustSpawnPet(t, m, "pet-1", "owner-a", 10)
	mustSpawnPet(t, m, "pet-2", "owner-b", 20)
	mustFollowPet(t, m, "pet-1")
	mustFollowPet(t, m, "pet-2")
	mustAttackPet(t, m, "pet-2", "target-9")
	if _, err := m.ApplyDamage("pet-2", 5); err != nil {
		t.Fatalf("ApplyDamage failed: %v", err)
	}
	data, err := m.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}

	restored := newPetMachine(4)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	for _, petID := range []string{"pet-1", "pet-2"} {
		before, _ := m.Lookup(petID)
		after, ok := restored.Lookup(petID)
		if !ok || after != before {
			t.Fatalf("restored %q = %+v/%v, want %+v", petID, after, ok, before)
		}
	}
	if restored.Stats() != m.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), m.Stats())
	}
	pet, err := restored.ApplyDamage("pet-1", 3)
	if err != nil || pet.HP != 7 || pet.State != "follow" {
		t.Fatalf("pet after restore and damage = %+v/%v, want 7 follow", pet, err)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	m := newPetMachine(2)
	mustSpawnPet(t, m, "pet-1", "owner-1", 10)
	if err := m.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := m.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if _, ok := m.Lookup("pet-1"); !ok {
		t.Fatal("bad restore removed the existing pet")
	}
	if err := m.Spawn("pet-1", "owner-2", 10); !errors.Is(err, impl.ErrPetExists) {
		t.Fatalf("duplicate spawn after bad restore error = %v, want ErrPetExists", err)
	}
}

func TestStatsCountPetsByState(t *testing.T) {
	m := newPetMachine(6)
	mustSpawnPet(t, m, "pet-1", "owner-1", 10)
	mustSpawnPet(t, m, "pet-2", "owner-1", 10)
	mustSpawnPet(t, m, "pet-3", "owner-1", 10)
	mustSpawnPet(t, m, "pet-4", "owner-1", 10)
	mustFollowPet(t, m, "pet-1")
	mustFollowPet(t, m, "pet-2")
	mustAttackPet(t, m, "pet-2", "target-1")
	if _, err := m.ApplyDamage("pet-3", 10); err != nil {
		t.Fatalf("ApplyDamage failed: %v", err)
	}
	stats := m.Stats()
	if stats.Total != 4 || stats.Idle != 1 || stats.Following != 1 || stats.Attacking != 1 || stats.Down != 1 {
		t.Fatalf("stats = %+v, want 4 pets split 1/1/1/1", stats)
	}
}

func TestLookupUnknownAndConfig(t *testing.T) {
	m := impl.NewPetStateMachine(impl.PetConfig{MaxPets: 3})
	if m.Config().MaxPets != 3 {
		t.Fatalf("Config = %+v, want pet bound 3", m.Config())
	}
	if _, ok := m.Lookup("pet-ghost"); ok {
		t.Fatal("Lookup reported an unknown pet")
	}
	mustSpawnPet(t, m, "pet-1", "owner-1", 10)
	if pet, ok := m.Lookup("pet-1"); !ok || pet.State != "idle" {
		t.Fatalf("Lookup = %+v/%v, want an idle pet", pet, ok)
	}
}
