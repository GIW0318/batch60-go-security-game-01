package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch60-go-game-dev-05"
)

func newDamageChain() *impl.DamageResolutionChain {
	return impl.NewDamageResolutionChain()
}

func mustTarget(t *testing.T, c *impl.DamageResolutionChain, targetID string, maxHealth, shield int) {
	t.Helper()
	if err := c.AddTarget(targetID, maxHealth, shield); err != nil {
		t.Fatalf("AddTarget(%q, %d, %d) failed: %v", targetID, maxHealth, shield, err)
	}
}

func mustResolve(t *testing.T, c *impl.DamageResolutionChain, packet impl.DamagePacket) impl.DamageResult {
	t.Helper()
	result, err := c.Resolve(packet)
	if err != nil {
		t.Fatalf("Resolve(%+v) failed: %v", packet, err)
	}
	return result
}

func TestAddTargetValidatesAndRejectsDuplicates(t *testing.T) {
	c := newDamageChain()
	if err := c.AddTarget(" ", 10, 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank target error = %v, want ErrInvalidRequest", err)
	}
	if err := c.AddTarget("tank-1", 0, 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero health error = %v, want ErrInvalidRequest", err)
	}
	if err := c.AddTarget("tank-1", 10, -1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative shield error = %v, want ErrInvalidRequest", err)
	}
	mustTarget(t, c, "tank-1", 40, 5)
	if err := c.AddTarget("tank-1", 10, 0); !errors.Is(err, impl.ErrTargetExists) {
		t.Fatalf("duplicate target error = %v, want ErrTargetExists", err)
	}
	target, ok := c.Target("tank-1")
	if !ok || target.MaxHealth != 40 || target.Health != 40 || target.Shield != 5 {
		t.Fatalf("target = %+v/%v, want full health 40 and shield 5", target, ok)
	}
	if err := c.RemoveTarget("tank-ghost"); !errors.Is(err, impl.ErrTargetNotFound) {
		t.Fatalf("unknown remove error = %v, want ErrTargetNotFound", err)
	}
}

func TestRemoveTargetResetsSequenceWatermark(t *testing.T) {
	c := newDamageChain()
	mustTarget(t, c, "tank-1", 20, 0)
	mustResolve(t, c, impl.DamagePacket{TargetID: "tank-1", SourceID: "mage-1", Kind: "physical", Amount: 3, Seq: 5})
	if err := c.RemoveTarget("tank-1"); err != nil {
		t.Fatalf("RemoveTarget failed: %v", err)
	}
	mustTarget(t, c, "tank-1", 10, 0)
	target, ok := c.Target("tank-1")
	if !ok || target.Health != 10 {
		t.Fatalf("re-added target = %+v/%v, want full health 10", target, ok)
	}
	result := mustResolve(t, c, impl.DamagePacket{TargetID: "tank-1", SourceID: "mage-1", Kind: "physical", Amount: 3, Seq: 1})
	if result.HealthAfter != 7 {
		t.Fatalf("health after re-added target hit = %d, want 7", result.HealthAfter)
	}
}

func TestSetResistanceValidatesPercent(t *testing.T) {
	c := newDamageChain()
	if err := c.SetResistance("tank-ghost", "fire", 10); !errors.Is(err, impl.ErrTargetNotFound) {
		t.Fatalf("unknown target resistance error = %v, want ErrTargetNotFound", err)
	}
	mustTarget(t, c, "tank-1", 30, 0)
	if err := c.SetResistance("tank-1", " ", 10); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank kind error = %v, want ErrInvalidRequest", err)
	}
	if err := c.SetResistance("tank-1", "fire", -1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative percent error = %v, want ErrInvalidRequest", err)
	}
	if err := c.SetResistance("tank-1", "fire", 101); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("percent above 100 error = %v, want ErrInvalidRequest", err)
	}
	if err := c.SetResistance("tank-1", "fire", 25); err != nil {
		t.Fatalf("SetResistance failed: %v", err)
	}
	target, ok := c.Target("tank-1")
	if !ok || target.Resistances["fire"] != 25 {
		t.Fatalf("resistances = %+v/%v, want fire 25", target.Resistances, ok)
	}
}

func TestSetShieldValidatesNonNegative(t *testing.T) {
	c := newDamageChain()
	if err := c.SetShield("tank-ghost", 1); !errors.Is(err, impl.ErrTargetNotFound) {
		t.Fatalf("unknown target shield error = %v, want ErrTargetNotFound", err)
	}
	mustTarget(t, c, "tank-1", 30, 0)
	if err := c.SetShield("tank-1", -1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative shield error = %v, want ErrInvalidRequest", err)
	}
	if err := c.SetShield("tank-1", 7); err != nil {
		t.Fatalf("SetShield failed: %v", err)
	}
	target, ok := c.Target("tank-1")
	if !ok || target.Shield != 7 || target.Health != 30 {
		t.Fatalf("target = %+v/%v, want shield 7 and health 30", target, ok)
	}
}

func TestImmunityGrantAndRevoke(t *testing.T) {
	c := newDamageChain()
	if err := c.GrantImmunity("tank-ghost", "fire"); !errors.Is(err, impl.ErrTargetNotFound) {
		t.Fatalf("unknown target immunity error = %v, want ErrTargetNotFound", err)
	}
	mustTarget(t, c, "tank-1", 30, 0)
	if err := c.GrantImmunity("tank-1", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank immunity kind error = %v, want ErrInvalidRequest", err)
	}
	if err := c.GrantImmunity("tank-1", "fire"); err != nil {
		t.Fatalf("GrantImmunity failed: %v", err)
	}
	target, ok := c.Target("tank-1")
	if !ok || !target.Immunities["fire"] {
		t.Fatalf("immunities = %+v/%v, want fire", target.Immunities, ok)
	}
	if err := c.RevokeImmunity("tank-1", "fire"); err != nil {
		t.Fatalf("RevokeImmunity failed: %v", err)
	}
	target, ok = c.Target("tank-1")
	if !ok || target.Immunities["fire"] {
		t.Fatalf("immunities after revoke = %+v/%v, want no fire", target.Immunities, ok)
	}
	if err := c.RevokeImmunity("tank-1", "fire"); err != nil {
		t.Fatalf("second revoke should be accepted, got %v", err)
	}
}

func TestResolveHonorsStrictlyIncreasingSequence(t *testing.T) {
	c := newDamageChain()
	mustTarget(t, c, "tank-1", 50, 0)
	first := mustResolve(t, c, impl.DamagePacket{TargetID: "tank-1", SourceID: "mage-1", Kind: "physical", Amount: 5, Seq: 2})
	if first.HealthAfter != 45 {
		t.Fatalf("health after first packet = %d, want 45", first.HealthAfter)
	}
	if _, err := c.Resolve(impl.DamagePacket{TargetID: "tank-1", SourceID: "mage-1", Kind: "physical", Amount: 5, Seq: 2}); !errors.Is(err, impl.ErrStalePacket) {
		t.Fatalf("repeated sequence error = %v, want ErrStalePacket", err)
	}
	if _, err := c.Resolve(impl.DamagePacket{TargetID: "tank-1", SourceID: "mage-1", Kind: "physical", Amount: 5, Seq: 1}); !errors.Is(err, impl.ErrStalePacket) {
		t.Fatalf("older sequence error = %v, want ErrStalePacket", err)
	}
	target, ok := c.Target("tank-1")
	if !ok || target.Health != 45 {
		t.Fatalf("health after stale packets = %+v/%v, want 45", target, ok)
	}
	second := mustResolve(t, c, impl.DamagePacket{TargetID: "tank-1", SourceID: "mage-1", Kind: "physical", Amount: 5, Seq: 3})
	if second.HealthAfter != 40 {
		t.Fatalf("health after newer packet = %d, want 40", second.HealthAfter)
	}
	if stats := c.Stats(); stats.Packets != 2 {
		t.Fatalf("resolved packets = %d, want 2", stats.Packets)
	}
}

func TestResolveRejectsBadPackets(t *testing.T) {
	c := newDamageChain()
	if _, err := c.Resolve(impl.DamagePacket{TargetID: "tank-ghost", SourceID: "mage-1", Kind: "fire", Amount: 5, Seq: 1}); !errors.Is(err, impl.ErrTargetNotFound) {
		t.Fatalf("unknown target packet error = %v, want ErrTargetNotFound", err)
	}
	mustTarget(t, c, "tank-1", 30, 0)
	bad := []impl.DamagePacket{
		{TargetID: "tank-1", SourceID: " ", Kind: "fire", Amount: 5, Seq: 1},
		{TargetID: "tank-1", SourceID: "mage-1", Kind: " ", Amount: 5, Seq: 1},
		{TargetID: "tank-1", SourceID: "mage-1", Kind: "fire", Amount: 0, Seq: 1},
		{TargetID: "tank-1", SourceID: "mage-1", Kind: "fire", Amount: 5, Seq: 0},
	}
	for _, packet := range bad {
		if _, err := c.Resolve(packet); !errors.Is(err, impl.ErrInvalidRequest) {
			t.Fatalf("bad packet %+v error = %v, want ErrInvalidRequest", packet, err)
		}
	}
	target, ok := c.Target("tank-1")
	if !ok || target.Health != 30 {
		t.Fatalf("health after bad packets = %+v/%v, want 30", target, ok)
	}
	if stats := c.Stats(); stats.Packets != 0 {
		t.Fatalf("resolved packets = %d, want 0", stats.Packets)
	}
}

func TestResolveAppliesResistanceWithFloor(t *testing.T) {
	c := newDamageChain()
	mustTarget(t, c, "tank-1", 30, 0)
	if err := c.SetResistance("tank-1", "physical", 30); err != nil {
		t.Fatalf("SetResistance failed: %v", err)
	}
	result := mustResolve(t, c, impl.DamagePacket{TargetID: "tank-1", SourceID: "rogue-1", Kind: "physical", Amount: 10, Seq: 1})
	if result.Incoming != 10 || result.Immune || result.Resisted != 3 || result.Absorbed != 0 || result.Applied != 7 || result.Overkill != 0 {
		t.Fatalf("result = %+v, want 3 resisted and 7 applied", result)
	}
	if result.HealthAfter != 23 || result.ShieldAfter != 0 {
		t.Fatalf("state after hit = health %d shield %d, want 23 and 0", result.HealthAfter, result.ShieldAfter)
	}
}

func TestImmuneTargetTakesNoDamage(t *testing.T) {
	c := newDamageChain()
	mustTarget(t, c, "tank-1", 30, 0)
	if err := c.GrantImmunity("tank-1", "fire"); err != nil {
		t.Fatalf("GrantImmunity failed: %v", err)
	}
	result := mustResolve(t, c, impl.DamagePacket{TargetID: "tank-1", SourceID: "mage-1", Kind: "fire", Amount: 20, Seq: 1})
	if !result.Immune || result.Incoming != 20 || result.Resisted != 0 || result.Absorbed != 0 || result.Applied != 0 || result.Overkill != 0 {
		t.Fatalf("immune result = %+v, want no mitigation and no damage", result)
	}
	if result.HealthAfter != 30 || result.ShieldAfter != 0 {
		t.Fatalf("health/shield = %d/%d, want 30/0", result.HealthAfter, result.ShieldAfter)
	}
	if stats := c.Stats(); stats.ImmuneHits != 1 {
		t.Fatalf("immune hits = %d, want 1", stats.ImmuneHits)
	}
}

func TestShieldAbsorbsBeforeHealth(t *testing.T) {
	c := newDamageChain()
	mustTarget(t, c, "tank-1", 20, 5)
	result := mustResolve(t, c, impl.DamagePacket{TargetID: "tank-1", SourceID: "rogue-1", Kind: "physical", Amount: 8, Seq: 1})
	if result.Resisted != 0 || result.Absorbed != 5 || result.Applied != 3 || result.Overkill != 0 {
		t.Fatalf("result = %+v, want 5 absorbed and 3 applied", result)
	}
	if result.HealthAfter != 17 || result.ShieldAfter != 0 {
		t.Fatalf("health/shield = %d/%d, want 17/0", result.HealthAfter, result.ShieldAfter)
	}
}

func TestFullResistanceBlocksDamage(t *testing.T) {
	c := newDamageChain()
	mustTarget(t, c, "tank-1", 20, 4)
	if err := c.SetResistance("tank-1", "frost", 100); err != nil {
		t.Fatalf("SetResistance failed: %v", err)
	}
	result := mustResolve(t, c, impl.DamagePacket{TargetID: "tank-1", SourceID: "mage-1", Kind: "frost", Amount: 9, Seq: 1})
	if result.Resisted != 9 || result.Absorbed != 0 || result.Applied != 0 || result.Overkill != 0 {
		t.Fatalf("result = %+v, want all damage resisted", result)
	}
	if result.HealthAfter != 20 || result.ShieldAfter != 4 {
		t.Fatalf("health/shield = %d/%d, want 20/4", result.HealthAfter, result.ShieldAfter)
	}
}

func TestStatsAggregateResolutions(t *testing.T) {
	c := newDamageChain()
	mustTarget(t, c, "tank-1", 20, 0)
	mustTarget(t, c, "tank-2", 10, 0)
	if err := c.GrantImmunity("tank-2", "fire"); err != nil {
		t.Fatalf("GrantImmunity failed: %v", err)
	}
	mustResolve(t, c, impl.DamagePacket{TargetID: "tank-1", SourceID: "rogue-1", Kind: "physical", Amount: 5, Seq: 1})
	mustResolve(t, c, impl.DamagePacket{TargetID: "tank-2", SourceID: "mage-1", Kind: "fire", Amount: 7, Seq: 1})
	mustResolve(t, c, impl.DamagePacket{TargetID: "tank-1", SourceID: "rogue-1", Kind: "physical", Amount: 5, Seq: 2})
	stats := c.Stats()
	if stats.Targets != 2 || stats.Packets != 3 || stats.ImmuneHits != 1 {
		t.Fatalf("stats = %+v, want two targets, three packets and one immune hit", stats)
	}
	if stats.OverkillTotal != 0 || stats.HealthTotal != 20 {
		t.Fatalf("totals = %+v, want no overkill and 20 total health", stats)
	}
}

func TestConcurrentSamePacketSingleWinner(t *testing.T) {
	c := newDamageChain()
	mustTarget(t, c, "tank-1", 40, 0)
	packet := impl.DamagePacket{TargetID: "tank-1", SourceID: "rogue-1", Kind: "physical", Amount: 5, Seq: 1}

	const workers = 8
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := c.Resolve(packet)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	successes := 0
	stale := 0
	for err := range errs {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, impl.ErrStalePacket):
			stale++
		default:
			t.Fatalf("unexpected concurrent resolve error: %v", err)
		}
	}
	if successes != 1 || stale != workers-1 {
		t.Fatalf("concurrent result = %d successes and %d stale, want 1 and %d", successes, stale, workers-1)
	}
	target, ok := c.Target("tank-1")
	if !ok || target.Health != 35 {
		t.Fatalf("health after concurrent packet = %+v/%v, want 35", target, ok)
	}
	if stats := c.Stats(); stats.Packets != 1 {
		t.Fatalf("resolved packets = %d, want 1", stats.Packets)
	}
}

func TestSnapshotRestorePreservesCombatState(t *testing.T) {
	c := newDamageChain()
	mustTarget(t, c, "tank-1", 30, 4)
	if err := c.SetResistance("tank-1", "physical", 20); err != nil {
		t.Fatalf("SetResistance failed: %v", err)
	}
	if err := c.GrantImmunity("tank-1", "fire"); err != nil {
		t.Fatalf("GrantImmunity failed: %v", err)
	}
	mustResolve(t, c, impl.DamagePacket{TargetID: "tank-1", SourceID: "mage-1", Kind: "fire", Amount: 20, Seq: 1})
	mustResolve(t, c, impl.DamagePacket{TargetID: "tank-1", SourceID: "rogue-1", Kind: "physical", Amount: 10, Seq: 2})
	data, err := c.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newDamageChain()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	target, ok := restored.Target("tank-1")
	if !ok || target.Health != 26 || target.Shield != 0 || target.Resistances["physical"] != 20 || !target.Immunities["fire"] {
		t.Fatalf("restored target = %+v/%v, want health 26 with preserved defenses", target, ok)
	}
	if restored.Stats() != c.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), c.Stats())
	}
	if _, err := restored.Resolve(impl.DamagePacket{TargetID: "tank-1", SourceID: "rogue-1", Kind: "physical", Amount: 10, Seq: 2}); !errors.Is(err, impl.ErrStalePacket) {
		t.Fatalf("stale sequence after restore error = %v, want ErrStalePacket", err)
	}
	result := mustResolve(t, restored, impl.DamagePacket{TargetID: "tank-1", SourceID: "rogue-1", Kind: "physical", Amount: 10, Seq: 3})
	if result.Resisted != 2 || result.Applied != 8 || result.HealthAfter != 18 {
		t.Fatalf("result after restore = %+v, want 2 resisted and 8 applied", result)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	c := newDamageChain()
	mustTarget(t, c, "tank-1", 30, 2)
	mustResolve(t, c, impl.DamagePacket{TargetID: "tank-1", SourceID: "rogue-1", Kind: "physical", Amount: 4, Seq: 4})
	before := c.Stats()
	if err := c.Restore([]byte("not-a-damage-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := c.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if after := c.Stats(); after != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", after, before)
	}
	target, ok := c.Target("tank-1")
	if !ok || target.Health != 28 || target.Shield != 0 {
		t.Fatalf("target after bad restore = %+v/%v, want health 28 and shield 0", target, ok)
	}
	result := mustResolve(t, c, impl.DamagePacket{TargetID: "tank-1", SourceID: "rogue-1", Kind: "physical", Amount: 4, Seq: 5})
	if result.HealthAfter != 24 {
		t.Fatalf("health after next packet = %d, want 24", result.HealthAfter)
	}
}
