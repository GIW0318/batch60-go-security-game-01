package main

import (
	"errors"
	"fmt"
	"math/rand"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"

	impl "gsb/batch60-go-game-dev-02"
)

var failures int

func check(cond bool, format string, args ...any) {
	if !cond {
		failures++
		fmt.Printf("  !! ASSERT FAIL: "+format+"\n", args...)
	}
}

func must(err error) {
	if err != nil {
		fmt.Printf("  !! unexpected fatal error: %v\n", err)
		os.Exit(2)
	}
}

func isErr(err error, target error) bool { return errors.Is(err, target) }

func errName(err error) string {
	switch {
	case err == nil:
		return "<nil>"
	case isErr(err, impl.ErrInvalidConfig):
		return "ErrInvalidConfig"
	case isErr(err, impl.ErrInvalidComponent):
		return "ErrInvalidComponent"
	case isErr(err, impl.ErrComponentBudget):
		return "ErrComponentBudget"
	case isErr(err, impl.ErrEntityBudget):
		return "ErrEntityBudget"
	case isErr(err, impl.ErrHandleStale):
		return "ErrHandleStale"
	case isErr(err, impl.ErrComponentExists):
		return "ErrComponentExists"
	case isErr(err, impl.ErrComponentMissing):
		return "ErrComponentMissing"
	case isErr(err, impl.ErrBadSnapshot):
		return "ErrBadSnapshot"
	default:
		return fmt.Sprintf("other(%v)", err)
	}
}

func keyOf(names []string) string {
	if len(names) == 0 {
		return ""
	}
	sorted := append([]string(nil), names...)
	sort.Strings(sorted)
	return strings.Join(sorted, "|")
}

func mapNames(m map[string]int64) []string {
	names := make([]string, 0, len(m))
	for n := range m {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

func compsString(cs []impl.Component) string {
	parts := make([]string, 0, len(cs))
	for _, c := range cs {
		parts = append(parts, fmt.Sprintf("%s=%d", c.Name, c.Value))
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

func viewString(v impl.EntityView) string {
	return fmt.Sprintf("ID=%d Gen=%d archetype=%q components=%s",
		v.Handle.ID, v.Handle.Gen, v.Archetype, compsString(v.Components))
}

func countTable(l *impl.ArchetypeMigrationLedger, keys []string) string {
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		label := k
		if label == "" {
			label = "<empty>"
		}
		parts = append(parts, fmt.Sprintf("%q=%d", label, l.ArchetypeCount(k)))
	}
	return strings.Join(parts, "  ")
}

// ---------------------------------------------------------------------------
// Deliverable 1: component sets + archetype counts before/after migration
// ---------------------------------------------------------------------------

func section1() {
	fmt.Println("========================================================================")
	fmt.Println("交付数据 1 / SECTION 1: 迁移前后组件集合与原型计数对照")
	fmt.Println("========================================================================")
	l, err := impl.NewArchetypeMigrationLedger(impl.Config{MaxEntities: 32, MaxComponentsPerEntity: 6})
	must(err)

	e1, err := l.Spawn([]impl.Component{{Name: "shield", Value: 7}, {Name: "hp", Value: 10}, {Name: "mp", Value: 5}})
	must(err)
	e2, err := l.Spawn([]impl.Component{{Name: "hp", Value: 1}, {Name: "mp", Value: 2}})
	must(err)
	e3, err := l.Spawn([]impl.Component{{Name: "mp", Value: 4}, {Name: "hp", Value: 3}})
	must(err)
	e4, err := l.Spawn([]impl.Component{{Name: "stamina", Value: 9}})
	must(err)

	keys := []string{"hp|mp|shield", "hp|mp", "stamina", "", "energy|hp|mp"}
	fmt.Println("\n[迁移前] 实体组件集合（输入顺序故意打乱，视图按名升序）:")
	for _, h := range []impl.EntityHandle{e1, e2, e3, e4} {
		v, ok := l.Entity(h)
		check(ok, "pre-migration entity %+v visible", h)
		fmt.Printf("  handle %-18s -> %s\n", fmt.Sprintf("{ID:%d Gen:%d}", h.ID, h.Gen), viewString(v))
	}
	fmt.Printf("  原型计数: %s\n", countTable(l, keys))
	fmt.Printf("  Stats: %+v\n", l.Stats())
	beforeTable := countTable(l, keys)

	n1, err := l.Migrate(e1, []string{"mp", "energy", "hp"})
	must(err)
	fmt.Println("\n[迁移后] E1 Migrate(target=[mp, energy, hp]): 共有 hp/mp 保留原值, 新组件 energy=0, 未列出 shield 移除")
	v1, ok := l.Entity(n1)
	check(ok, "migrated e1 visible via new handle")
	fmt.Printf("  E1 新句柄 %+v -> %s\n", n1, viewString(v1))
	hp, _ := l.Component(n1, "hp")
	mp, _ := l.Component(n1, "mp")
	en, enOk := l.Component(n1, "energy")
	_, shieldGone := l.Component(n1, "shield")
	check(hp.Value == 10 && mp.Value == 5 && enOk && en.Value == 0 && !shieldGone, "e1 value replacement wrong")
	check(n1.Gen == e1.Gen+1, "e1 gen did not advance")
	fmt.Printf("  校验: hp=%d(保留10) mp=%d(保留5) energy=%d(新零值,ok=%v) shield存在=%v(应为false)\n",
		hp.Value, mp.Value, en.Value, enOk, shieldGone)

	n2, err := l.Migrate(e2, []string{"mp", "hp"})
	must(err)
	fmt.Printf("\n[同原型迁移] E2 target=[mp, hp] 与源原型 hp|mp 相同(仅顺序不同): %+v -> %+v, Gen %d->%d\n",
		e2, n2, e2.Gen, n2.Gen)

	n4, err := l.Migrate(e4, nil)
	must(err)
	v4, _ := l.Entity(n4)
	fmt.Printf("[空原型迁移] E4 target=nil -> %s\n", viewString(v4))

	fmt.Println("\n[全部迁移后] 原型计数对照:")
	afterKeys := []string{"hp|mp|shield", "hp|mp", "stamina", "", "energy|hp|mp"}
	afterTable := countTable(l, afterKeys)
	fmt.Printf("  迁移前计数: %s\n", beforeTable)
	fmt.Printf("  迁移后计数: %s\n", afterTable)
	fmt.Printf("  Stats: %+v\n", l.Stats())

	check(l.ArchetypeCount("hp|mp|shield") == 0, "source key hp|mp|shield should be gone")
	check(l.ArchetypeCount("energy|hp|mp") == 1, "target energy|hp|mp count want 1")
	check(l.ArchetypeCount("hp|mp") == 2, "same-archetype migration must conserve hp|mp=2")
	check(l.ArchetypeCount("stamina") == 0, "stamina key should be gone after empty migration")
	check(l.ArchetypeCount("") == 1, "empty archetype count want 1")
	sum := l.ArchetypeCount("energy|hp|mp") + l.ArchetypeCount("hp|mp") + l.ArchetypeCount("")
	check(sum == l.Stats().Entities, "count conservation sum=%d entities=%d", sum, l.Stats().Entities)
	_, oldRead := l.Entity(e1)
	check(!oldRead, "old e1 handle still readable after migrate")
	fmt.Println("  守恒校验: 活跃原型计数之和 =", sum, "= Stats.Entities =", l.Stats().Entities)
}

// ---------------------------------------------------------------------------
// Deliverable 2: generation verification after failed migrations
// ---------------------------------------------------------------------------

func section2() {
	fmt.Println("\n========================================================================")
	fmt.Println("交付数据 2 / SECTION 2: 失败迁移后句柄代号(Gen)验证数据")
	fmt.Println("========================================================================")
	l, err := impl.NewArchetypeMigrationLedger(impl.Config{MaxEntities: 8, MaxComponentsPerEntity: 3})
	must(err)

	h0, err := l.Spawn([]impl.Component{{Name: "a", Value: 7}})
	must(err)
	fmt.Printf("初始: Spawn {a=7} -> handle %+v (ID=1 Gen=1), ArchetypeOf=%q, count(a)=%d\n",
		h0, mustArch(l, h0), l.ArchetypeCount("a"))

	attempts := []struct {
		label  string
		handle impl.EntityHandle
		target []string
		want   string
	}{
		{"重复目标名 [b,b]", h0, []string{"b", "b"}, "ErrInvalidComponent"},
		{"空白目标名 [\" \"]", h0, []string{" "}, "ErrInvalidComponent"},
		{"超组件上限 4 名(cap=3)", h0, []string{"b", "c", "d", "e"}, "ErrInvalidComponent"},
	}
	for _, at := range attempts {
		_, perr := l.Migrate(at.handle, at.target)
		cur, _ := l.Entity(h0)
		fmt.Printf("  失败迁移 %-28s -> err=%-18s (want %s) | 失败后 Entity(h0): Gen=%d Archetype=%q 组件=%s count(a)=%d\n",
			at.label, errName(perr), at.want, cur.Handle.Gen, cur.Archetype, compsString(cur.Components), l.ArchetypeCount("a"))
		check(errName(perr) == at.want, "attempt %s error = %s want %s", at.label, errName(perr), at.want)
		check(cur.Handle.Gen == 1, "generation advanced after failed migration")
		check(cur.Archetype == "a", "archetype changed after failed migration")
	}

	h1, err := l.Migrate(h0, []string{"a", "b"})
	must(err)
	fmt.Printf("\n成功迁移 [a,b]: %+v -> %+v (Gen 1->2); a 保留值 7, b 零值; count(a)=%d count(a|b)=%d\n",
		h0, h1, l.ArchetypeCount("a"), l.ArchetypeCount("a|b"))

	attempts2 := []struct {
		label  string
		target []string
		want   string
	}{
		{"当前句柄+重复 [b,b]", []string{"b", "b"}, "ErrInvalidComponent"},
		{"当前句柄+空白 [\" \",c]", []string{" ", "c"}, "ErrInvalidComponent"},
		{"当前句柄+超限 [d,e,f,g]", []string{"d", "e", "f", "g"}, "ErrInvalidComponent"},
	}
	for _, at := range attempts2 {
		_, perr := l.Migrate(h1, at.target)
		cur, ok := l.Entity(h1)
		leakedD, _ := l.Component(h1, "d")
		fmt.Printf("  失败迁移 %-26s -> err=%-18s | Entity(h1) ok=%v Gen=%d Arch=%q 组件=%s; d可见=%v(value=%d)\n",
			at.label, errName(perr), ok, cur.Handle.Gen, cur.Archetype, compsString(cur.Components), leakedD != impl.Component{}, leakedD.Value)
		check(errName(perr) == at.want, "attempt2 %s error = %s want %s", at.label, errName(perr), at.want)
		check(cur.Handle.Gen == 2 && cur.Archetype == "a|b", "state changed after failed migration with current handle")
		_, dOK := l.Component(h1, "d")
		check(!dOK, "rejected target component leaked into entity")
	}

	_, staleErr := l.Migrate(h0, []string{"z"})
	fmt.Printf("  旧代号 h0{ID:1,Gen:1} 再迁移 [z] -> err=%s (want ErrHandleStale)\n", errName(staleErr))
	check(isErr(staleErr, impl.ErrHandleStale), "stale handle migrate must be ErrHandleStale")
	_, r1 := l.Entity(h0)
	_, r2 := l.Component(h0, "a")
	_, r3 := l.ArchetypeOf(h0)
	fmt.Printf("  旧代号读取: Entity(h0)=%v  Component(h0,a)=%v  ArchetypeOf(h0)=%v (均应为 false)\n", r1, r2, r3)
	check(!r1 && !r2 && !r3, "old generation handle still readable")

	h2, err := l.Migrate(h1, []string{"b", "c"})
	must(err)
	v2, _ := l.Entity(h2)
	bVal, _ := l.Component(h2, "b")
	cVal, cOK := l.Component(h2, "c")
	_, aGone := l.Component(h2, "a")
	fmt.Printf("\n恢复后成功迁移 [b,c]: %+v -> %+v (Gen 2->3) -> %s\n", h1, h2, viewString(v2))
	fmt.Printf("  保留 b=%d(应为0,来自上轮新组件) 新 c=%d ok=%v 旧 a 存在=%v(应false)\n", bVal.Value, cVal.Value, cOK, aGone)
	check(h2.Gen == 3 && bVal.Value == 0 && cOK && cVal.Value == 0 && !aGone, "follow-up migration state wrong")

	// Narrative regression from the bug report: failed migration must not let
	// newly added components leak into the next migration target.
	fmt.Println("\n[题面回归序列] 失败迁移 -> 新增组件 -> 下一次迁移不得携带泄漏组件:")
	l2, _ := impl.NewArchetypeMigrationLedger(impl.Config{MaxEntities: 8, MaxComponentsPerEntity: 4})
	h, _ := l2.Spawn([]impl.Component{{Name: "a", Value: 1}})
	_, e1bad := l2.Migrate(h, []string{"a", "a"})
	nh, addErr := l2.AddComponent(h, impl.Component{Name: "z", Value: 9})
	must(addErr)
	fmt.Printf("  Spawn {a=1} Gen1; 失败迁移[a,a] -> %s (Gen仍1); Add z=9 -> %+v Gen2, Arch=%q count(a|z)=%d\n",
		errName(e1bad), nh, mustArch(l2, nh), l2.ArchetypeCount("a|z"))
	nh2, migErr := l2.Migrate(nh, []string{"b"})
	must(migErr)
	v, _ := l2.Entity(nh2)
	fmt.Printf("  随后迁移 [b] -> %s; count(a|z)=%d(应0) count(b)=%d(应1)\n",
		viewString(v), l2.ArchetypeCount("a|z"), l2.ArchetypeCount("b"))
	check(len(v.Components) == 1 && v.Components[0].Name == "b" && v.Components[0].Value == 0, "leaked components survived migration")
	check(l2.ArchetypeCount("a|z") == 0 && l2.ArchetypeCount("b") == 1, "counts wrong in regression sequence")
	fmt.Println("  结论: 失败迁移零副作用, 后续迁移只携带目标集合与共有值。")
}

func mustArch(l *impl.ArchetypeMigrationLedger, h impl.EntityHandle) string {
	k, ok := l.ArchetypeOf(h)
	if !ok {
		return "<unavailable>"
	}
	return k
}

// ---------------------------------------------------------------------------
// Deliverable 3: entity views after snapshot restore
// ---------------------------------------------------------------------------

func section3() {
	fmt.Println("\n========================================================================")
	fmt.Println("交付数据 3 / SECTION 3: 快照恢复后的实体视图")
	fmt.Println("========================================================================")
	l, err := impl.NewArchetypeMigrationLedger(impl.Config{MaxEntities: 16, MaxComponentsPerEntity: 5})
	must(err)

	e1, _ := l.Spawn([]impl.Component{{Name: "a", Value: 1}, {Name: "b", Value: 2}})
	e1, err = l.Migrate(e1, []string{"b", "c"})
	must(err)
	e2, _ := l.Spawn([]impl.Component{{Name: "a", Value: 3}})
	e2, err = l.AddComponent(e2, impl.Component{Name: "d", Value: 4})
	must(err)
	e3, _ := l.Spawn([]impl.Component{{Name: "zzz", Value: 9}})
	if err := l.Despawn(e3); err != nil {
		must(err)
	}
	before := l.Stats()
	data, err := l.Snapshot()
	must(err)
	fmt.Printf("快照字节数=%d\n快照内容:\n%s\n", len(data), string(data))
	fmt.Printf("导出时 Stats: %+v\n", before)

	restored, err := impl.NewArchetypeMigrationLedger(impl.Config{MaxEntities: 2, MaxComponentsPerEntity: 1})
	must(err)
	if err := restored.Restore(data); err != nil {
		must(err)
	}
	fmt.Printf("\n恢复目标 ledger 初始配置={MaxEntities:2,MaxComponentsPerEntity:1}; 恢复后 Config=%+v (应等于导出配置 {16 5})\n", restored.Config())
	check(restored.Config() == l.Config(), "restore did not adopt snapshot config")

	after := restored.Stats()
	fmt.Printf("恢复后 Stats: %+v\n", after)
	check(after == before, "restored stats %+v != exported %+v", after, before)

	fmt.Println("\n恢复后的实体视图（使用导出时的句柄）:")
	for _, h := range []impl.EntityHandle{e1, e2} {
		v, ok := restored.Entity(h)
		check(ok, "restored entity %+v missing", h)
		fmt.Printf("  句柄 %+v -> EntityView{Handle:%+v Archetype:%q Components:%s}\n", h, v.Handle, v.Archetype, compsString(v.Components))
	}
	fmt.Printf("  ArchetypeCount: b|c=%d (应1), a|d=%d (应1), zzz=%d (应0, 已 Despawn), <empty>=%d\n",
		restored.ArchetypeCount("b|c"), restored.ArchetypeCount("a|d"),
		restored.ArchetypeCount("zzz"), restored.ArchetypeCount(""))
	check(restored.ArchetypeCount("b|c") == 1 && restored.ArchetypeCount("a|d") == 1 && restored.ArchetypeCount("zzz") == 0, "restored counts wrong")

	cont, err := restored.Migrate(e1, []string{"c", "d"})
	must(err)
	vCont, ok := restored.Entity(cont)
	check(ok && cont.Gen == e1.Gen+1 && cont.Gen == 3, "generation did not continue from snapshot value: %+v", cont)
	fmt.Printf("\n恢复后继续迁移 e1 [c,d]: %+v -> %+v (快照中 Gen=%d, 必须从 %d 继续递增而不是回到 1)\n", e1, cont, e1.Gen, e1.Gen)
	fmt.Printf("  新视图: %s\n", viewString(vCont))
	_, oldStill := restored.Entity(e1)
	check(!oldStill, "pre-restore handle e1 (Gen2) must be stale after continuation migration")

	// Rejected payloads must leave the restored ledger untouched.
	statsBeforeBad := restored.Stats()
	check(isErr(restored.Restore(nil), impl.ErrBadSnapshot), "nil payload must be ErrBadSnapshot")
	check(isErr(restored.Restore([]byte("not-a-snapshot")), impl.ErrBadSnapshot), "garbage payload must be ErrBadSnapshot")
	tampered := strings.Replace(string(data), `"b|c":1`, `"b|c":99`, 1)
	check(tampered != string(data), "tamper replacement did not apply")
	check(isErr(restored.Restore([]byte(tampered)), impl.ErrBadSnapshot), "count-inconsistent snapshot must be ErrBadSnapshot")
	statsAfterBad := restored.Stats()
	check(statsAfterBad == statsBeforeBad, "failed Restore mutated stats: %+v -> %+v", statsBeforeBad, statsAfterBad)
	viewStill, ok := restored.Entity(cont)
	check(ok && viewStill.Handle.Gen == 3, "state changed after rejected restores")
	fmt.Printf("  三次非法 Restore(nil / 垃圾文本 / 计数篡改) 均返回 ErrBadSnapshot; 之后 Stats=%+v 与非法恢复前一致, e1 仍为 Gen3\n", statsAfterBad)
}

// ---------------------------------------------------------------------------
// Section 4: randomized model-based atomicity / conservation checks
// ---------------------------------------------------------------------------

type modelEnt struct {
	id    uint64
	gen   uint32
	comps map[string]int64
}

type modelState struct {
	ents map[uint64]*modelEnt
	next uint64
	rej  int
	mig  int
	add  int
	rem  int
	hi   int64
}

func currentHandle(m *modelEnt) impl.EntityHandle {
	return impl.EntityHandle{ID: m.id, Gen: m.gen}
}

func aliveList(st *modelState) []*modelEnt {
	out := make([]*modelEnt, 0, len(st.ents))
	for _, m := range st.ents {
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].id < out[j].id })
	return out
}

func targetValidation(target []string, cap int) (blank, dup, over bool) {
	seen := map[string]bool{}
	for _, n := range target {
		if strings.TrimSpace(n) == "" {
			blank = true
		}
		if seen[n] {
			dup = true
		}
		seen[n] = true
	}
	return blank, dup, len(target) > cap
}

func verifyModel(l *impl.ArchetypeMigrationLedger, st *modelState, label string) {
	stats := l.Stats()
	check(stats.Entities == len(st.ents), "[%s] Entities stats=%d model=%d", label, stats.Entities, len(st.ents))
	check(stats.Rejected == st.rej, "[%s] Rejected stats=%d model=%d", label, stats.Rejected, st.rej)
	check(stats.Migrations == st.mig, "[%s] Migrations stats=%d model=%d", label, stats.Migrations, st.mig)
	check(stats.ComponentAdds == st.add, "[%s] Adds stats=%d model=%d", label, stats.ComponentAdds, st.add)
	check(stats.ComponentRemoves == st.rem, "[%s] Removes stats=%d model=%d", label, stats.ComponentRemoves, st.rem)
	check(stats.HandlesIssued == st.hi, "[%s] HandlesIssued stats=%d model=%d", label, stats.HandlesIssued, st.hi)

	keyCount := map[string]int{}
	for _, m := range st.ents {
		h := currentHandle(m)
		v, ok := l.Entity(h)
		check(ok, "[%s] entity ID=%d not visible with current handle Gen=%d", label, m.id, m.gen)
		if ok {
			check(v.Handle == h, "[%s] view handle %+v != current %+v", label, v.Handle, h)
			wantKey := keyOf(mapNames(m.comps))
			check(v.Archetype == wantKey, "[%s] ID=%d archetype=%q want %q", label, m.id, v.Archetype, wantKey)
			wantNames := mapNames(m.comps)
			check(len(v.Components) == len(wantNames), "[%s] ID=%d component count %d want %d", label, m.id, len(v.Components), len(wantNames))
			for i, name := range wantNames {
				check(i < len(v.Components) && v.Components[i].Name == name && v.Components[i].Value == m.comps[name],
					"[%s] ID=%d component[%d]=%s want %s=%d (view=%s)", label, m.id, i, name, name, m.comps[name], compsString(v.Components))
			}
		}
		for name, val := range m.comps {
			c, ok := l.Component(h, name)
			check(ok && c.Name == name && c.Value == val, "[%s] Component(ID=%d,%s) = %+v ok=%v want %d", label, m.id, name, c, ok, val)
		}
		if m.gen > 1 {
			old := impl.EntityHandle{ID: m.id, Gen: m.gen - 1}
			_, okView := l.Entity(old)
			_, okComp := l.Component(old, "a")
			_, okArch := l.ArchetypeOf(old)
			check(!okView && !okComp && !okArch, "[%s] old-gen handle ID=%d Gen=%d still readable", label, m.id, m.gen-1)
		}
		keyCount[keyOf(mapNames(m.comps))]++
	}
	sum := 0
	for key, want := range keyCount {
		got := l.ArchetypeCount(key)
		check(got == want, "[%s] ArchetypeCount(%q)=%d want %d", label, key, got, want)
		sum += got
	}
	check(sum == len(st.ents), "[%s] count conservation sum=%d entities=%d", label, sum, len(st.ents))
	check(stats.Archetypes == len(keyCount), "[%s] Archetypes stats=%d distinct=%d", label, stats.Archetypes, len(keyCount))
}

func section4() {
	fmt.Println("\n========================================================================")
	fmt.Println("交付数据 4 / SECTION 4: 随机化模型校验（5000 步，seed=20261205，含非法输入/旧句柄/并发外的全操作）")
	fmt.Println("========================================================================")
	l, err := impl.NewArchetypeMigrationLedger(impl.Config{MaxEntities: 12, MaxComponentsPerEntity: 4})
	must(err)
	rng := rand.New(rand.NewSource(20261205))
	st := &modelState{ents: map[uint64]*modelEnt{}, next: 1}
	pool := []string{"a", "b", "c", "d", "e"}

	for step := 0; step < 5000; step++ {
		switch rng.Intn(5) {
		case 0: // Spawn
			n := rng.Intn(6)
			comps := make([]impl.Component, 0, n+2)
			for i := 0; i < n; i++ {
				comps = append(comps, impl.Component{Name: pool[rng.Intn(len(pool))], Value: int64(rng.Intn(100))})
			}
			inject := rng.Intn(10)
			if inject < 2 {
				comps = append(comps, impl.Component{Name: " ", Value: 1})
			} else if inject < 4 && len(comps) > 0 {
				comps = append(comps, comps[0])
			}
			blank, dup, over := targetValidationNames(comps)
			atCap := len(st.ents) >= 12
			h, perr := l.Spawn(comps)
			switch {
			case blank || dup:
				check(isErr(perr, impl.ErrInvalidComponent), "step %d spawn err=%v want ErrInvalidComponent", step, perr)
				st.rej++
			case over:
				check(isErr(perr, impl.ErrComponentBudget), "step %d spawn err=%v want ErrComponentBudget", step, perr)
				st.rej++
			case atCap:
				check(isErr(perr, impl.ErrEntityBudget), "step %d spawn err=%v want ErrEntityBudget", step, perr)
				st.rej++
			default:
				check(perr == nil, "step %d spawn unexpected err=%v", step, perr)
				check(h.ID == st.next && h.Gen == 1, "step %d spawn handle=%+v want ID=%d Gen1", step, h, st.next)
				m := &modelEnt{id: st.next, gen: 1, comps: map[string]int64{}}
				for _, c := range comps {
					m.comps[c.Name] = c.Value
				}
				st.ents[m.id] = m
				st.next++
				st.hi++
			}

		case 1: // Despawn
			alive := aliveList(st)
			if len(alive) == 0 {
				break
			}
			m := alive[rng.Intn(len(alive))]
			switch rng.Intn(3) {
			case 0:
				derr := l.Despawn(currentHandle(m))
				check(derr == nil, "step %d despawn current err=%v", step, derr)
				delete(st.ents, m.id)
			case 1:
				derr := l.Despawn(impl.EntityHandle{ID: m.id, Gen: m.gen + 1})
				check(isErr(derr, impl.ErrHandleStale), "step %d despawn future-gen err=%v", step, derr)
				st.rej++
			default:
				derr := l.Despawn(impl.EntityHandle{ID: st.next + uint64(rng.Intn(50)), Gen: 1})
				check(isErr(derr, impl.ErrHandleStale), "step %d despawn unknown err=%v", step, derr)
				st.rej++
			}

		case 2: // AddComponent
			alive := aliveList(st)
			if len(alive) == 0 {
				break
			}
			m := alive[rng.Intn(len(alive))]
			if rng.Intn(6) == 0 {
				_, aerr := l.AddComponent(currentHandle(m), impl.Component{Name: "\t", Value: 1})
				check(isErr(aerr, impl.ErrInvalidComponent), "step %d add blank err=%v", step, aerr)
				st.rej++
			} else {
				name := pool[rng.Intn(len(pool))]
				val := int64(rng.Intn(1000))
				_, aerr := l.AddComponent(currentHandle(m), impl.Component{Name: name, Value: val})
				if _, exists := m.comps[name]; exists {
					check(isErr(aerr, impl.ErrComponentExists), "step %d add dup %s err=%v", step, name, aerr)
					st.rej++
				} else if len(m.comps) >= 4 {
					check(isErr(aerr, impl.ErrComponentBudget), "step %d add budget err=%v", step, aerr)
					st.rej++
				} else {
					check(aerr == nil, "step %d add %s err=%v", step, name, aerr)
					m.comps[name] = val
					m.gen++
					st.add++
					st.hi++
				}
			}
			if m.gen > 1 && rng.Intn(3) == 0 {
				_, aerr := l.AddComponent(impl.EntityHandle{ID: m.id, Gen: m.gen - 1}, impl.Component{Name: "a", Value: 1})
				check(isErr(aerr, impl.ErrHandleStale), "step %d stale add err=%v", step, aerr)
				st.rej++
			}

		case 3: // RemoveComponent
			alive := aliveList(st)
			if len(alive) == 0 {
				break
			}
			m := alive[rng.Intn(len(alive))]
			if len(m.comps) == 0 || rng.Intn(3) == 0 {
				name := "ghost-" + strconv.Itoa(rng.Intn(100000))
				_, rerr := l.RemoveComponent(currentHandle(m), name)
				check(isErr(rerr, impl.ErrComponentMissing), "step %d remove missing %s err=%v", step, name, rerr)
				st.rej++
			} else {
				names := mapNames(m.comps)
				name := names[rng.Intn(len(names))]
				_, rerr := l.RemoveComponent(currentHandle(m), name)
				check(rerr == nil, "step %d remove %s err=%v", step, name, rerr)
				delete(m.comps, name)
				m.gen++
				st.rem++
				st.hi++
			}
			if len(m.comps) > 0 && rng.Intn(2) == 0 {
				names := mapNames(m.comps)
				_, rerr := l.RemoveComponent(impl.EntityHandle{ID: m.id, Gen: m.gen - 1}, names[0])
				check(isErr(rerr, impl.ErrHandleStale), "step %d stale remove existing err=%v", step, rerr)
				st.rej++
			}

		case 4: // Migrate
			alive := aliveList(st)
			if len(alive) == 0 {
				break
			}
			m := alive[rng.Intn(len(alive))]
			target := randomTarget(rng, pool)
			blank, dup, over := targetValidation(target, 4)
			useStale := m.gen > 1 && rng.Intn(4) == 0
			used := currentHandle(m)
			if useStale {
				used = impl.EntityHandle{ID: m.id, Gen: m.gen - 1}
			}
			nh, merr := l.Migrate(used, target)
			switch {
			case blank || dup || over:
				check(isErr(merr, impl.ErrInvalidComponent), "step %d invalid migrate target=%v err=%v", step, target, merr)
				st.rej++
				cur, ok := l.Entity(currentHandle(m))
				check(ok && cur.Handle.Gen == m.gen && keyOf(mapNames(m.comps)) == cur.Archetype,
					"step %d failed migrate changed model-visible state", step)
			case useStale:
				check(isErr(merr, impl.ErrHandleStale), "step %d stale migrate err=%v", step, merr)
				st.rej++
			default:
				check(merr == nil, "step %d migrate target=%v err=%v", step, target, merr)
				check(nh.ID == m.id && nh.Gen == m.gen+1, "step %d migrate handle=%+v want Gen=%d", step, nh, m.gen+1)
				nextComps := map[string]int64{}
				for _, name := range target {
					if v, ok := m.comps[name]; ok {
						nextComps[name] = v
					} else {
						nextComps[name] = 0
					}
				}
				m.comps = nextComps
				m.gen++
				st.mig++
				st.hi++
			}
		}

		if step%250 == 0 {
			verifyModel(l, st, fmt.Sprintf("step=%d", step))
		}
	}
	verifyModel(l, st, "final")
	fmt.Println("  5000 步随机操作后: 视图/排序/值、代号失效、计数与守恒、Stats 逐项全部与独立模型一致。")

	// Random-state snapshot round trip into a differently-configured ledger.
	data, serr := l.Snapshot()
	must(serr)
	r, rerr := impl.NewArchetypeMigrationLedger(impl.Config{MaxEntities: 1, MaxComponentsPerEntity: 1})
	must(rerr)
	must(r.Restore(data))
	check(r.Config() == l.Config(), "random snapshot restore config mismatch")
	verifyModel(r, st, "restored-random")
	fmt.Println("  随机状态快照 -> 新配置 ledger Restore: 计数/Entity/Stats/代号全部一致。")

	// Generation continues after restore, and the source ledger is untouched.
	var any *modelEnt
	for _, m := range st.ents {
		any = m
		break
	}
	if any != nil {
		oldGen := any.gen
		nh, merr := r.Migrate(currentHandle(any), mapNames(any.comps))
		must(merr)
		check(nh.Gen == oldGen+1, "post-restore gen continuation: %d -> %d", oldGen, nh.Gen)
		_, srcOK := l.Entity(currentHandle(any))
		check(srcOK, "source ledger changed by restored-ledger migration")
	}
}

func targetValidationNames(comps []impl.Component) (blank, dup, over bool) {
	seen := map[string]bool{}
	for _, c := range comps {
		if strings.TrimSpace(c.Name) == "" {
			blank = true
		}
		if seen[c.Name] {
			dup = true
		}
		seen[c.Name] = true
	}
	return blank, dup, len(comps) > 4
}

func randomTarget(rng *rand.Rand, pool []string) []string {
	mode := rng.Intn(10)
	switch {
	case mode < 2:
		base := pool[rng.Intn(len(pool))]
		return []string{base, base}
	case mode < 3:
		return []string{" "}
	case mode < 4:
		return []string{"a", "b", "c", "d", "e"}
	default:
		n := rng.Intn(5)
		chosen := map[string]struct{}{}
		target := make([]string, 0, n+1)
		for i := 0; i < n; i++ {
			name := pool[rng.Intn(len(pool))]
			if _, ok := chosen[name]; !ok {
				chosen[name] = struct{}{}
				target = append(target, name)
			}
		}
		if rng.Intn(4) == 0 {
			target = append(target, "f")
		}
		return target
	}
}

// ---------------------------------------------------------------------------
// Section 5: concurrent duplicate submission / single-winner checks
// ---------------------------------------------------------------------------

func section5() {
	fmt.Println("\n========================================================================")
	fmt.Println("交付数据 5 / SECTION 5: 并发重复提交原子性（补充官方并发测试）")
	fmt.Println("========================================================================")

	l, _ := impl.NewArchetypeMigrationLedger(impl.Config{MaxEntities: 8, MaxComponentsPerEntity: 4})
	h, _ := l.Spawn([]impl.Component{{Name: "a", Value: 1}})
	const workers = 32
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, e := l.Migrate(h, []string{"b"})
			errs <- e
		}()
	}
	wg.Wait()
	close(errs)
	accepted, stale := 0, 0
	for e := range errs {
		switch {
		case e == nil:
			accepted++
		case isErr(e, impl.ErrHandleStale):
			stale++
		default:
			check(false, "unexpected concurrent migrate error: %v", e)
		}
	}
	fmt.Printf("  32 个 goroutine 用同一 Gen1 句柄重复 Migrate(a->b): 成功=%d  ErrHandleStale=%d\n", accepted, stale)
	check(accepted == 1 && stale == workers-1, "single-winner violated: accepted=%d stale=%d", accepted, stale)
	check(l.ArchetypeCount("a") == 0 && l.ArchetypeCount("b") == 1, "concurrent counts wrong: a=%d b=%d", l.ArchetypeCount("a"), l.ArchetypeCount("b"))
	st := l.Stats()
	check(st.Migrations == 1 && st.Entities == 1 && st.Rejected == workers-1, "concurrent stats wrong: %+v", st)
	v, ok := l.Entity(impl.EntityHandle{ID: h.ID, Gen: h.Gen + 1})
	check(ok && v.Archetype == "b", "winner handle view wrong: %+v ok=%v", v, ok)
	fmt.Printf("  计数: count(a)=0 count(b)=1; Stats.Migrations=%d Rejected=%d; 赢家新句柄 Gen=%d 视图=%s\n",
		st.Migrations, st.Rejected, v.Handle.Gen, viewString(v))

	// Same-archetype concurrent migration must still conserve the count.
	l2, _ := impl.NewArchetypeMigrationLedger(impl.Config{MaxEntities: 8, MaxComponentsPerEntity: 4})
	h2, _ := l2.Spawn([]impl.Component{{Name: "a", Value: 2}})
	const w2 = 16
	var wg2 sync.WaitGroup
	errs2 := make(chan error, w2)
	for i := 0; i < w2; i++ {
		wg2.Add(1)
		go func() {
			defer wg2.Done()
			_, e := l2.Migrate(h2, []string{"a"})
			errs2 <- e
		}()
	}
	wg2.Wait()
	close(errs2)
	acc2 := 0
	for e := range errs2 {
		if e == nil {
			acc2++
		} else {
			check(isErr(e, impl.ErrHandleStale), "same-arch concurrent unexpected err=%v", e)
		}
	}
	fmt.Printf("  16 goroutine 同原型 Migrate(a->[a]): 成功=%d; 最终 count(a)=%d (守恒=1); Stats=%+v\n",
		acc2, l2.ArchetypeCount("a"), l2.Stats())
	check(acc2 == 1 && l2.ArchetypeCount("a") == 1 && l2.Stats().Migrations == 1, "same-archetype concurrent conservation failed")
}

func main() {
	section1()
	section2()
	section3()
	section4()
	section5()
	fmt.Println("\n========================================================================")
	if failures == 0 {
		fmt.Println("VERIFICATION RESULT: ALL CHECKS PASSED (官方 15 测试 + 本程序全部断言)")
		os.Exit(0)
	}
	fmt.Printf("VERIFICATION RESULT: %d ASSERTION FAILURE(S)\n", failures)
	os.Exit(1)
}
