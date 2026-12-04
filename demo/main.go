package main

import (
	"errors"
	"fmt"
	"os"

	task "gsb/batch60-go-safety-vuln-01"
)

func check(cond bool, msg string) {
	if !cond {
		fmt.Fprintln(os.Stderr, "ASSERT FAILED:", msg)
		os.Exit(1)
	}
}

func specBound(m *task.VersionRangeMatcher, id string, field string) string {
	for _, r := range m.Ranges() {
		if r.ID == id {
			if field == "fixed" {
				if r.Fixed == "" {
					return "<open>"
				}
				return r.Fixed
			}
			return r.Introduced
		}
	}
	return "?"
}

func main() {
	m := task.NewVersionRangeMatcher(task.MatchConfig{MaxRanges: 16})

	mustAdd := func(id, component, introduced, fixed string) {
		err := m.AddRange(task.RangeSpec{ID: id, Component: component, Introduced: introduced, Fixed: fixed})
		check(err == nil, fmt.Sprintf("AddRange(%s): %v", id, err))
	}

	fmt.Println("============================================================")
	fmt.Println("batch60-go-safety-vuln-01 VersionRangeMatcher 判定回放报告")
	fmt.Println("============================================================")

	// 三个区间：同一主机组件 svc-agent 的三条受影响边界，对应三个扫描结论。
	mustAdd("r-alpha", "svc-agent", "1.0.0-rc1", "2.0.0")
	mustAdd("r-beta", "svc-agent", "1.0.0", "2.0.0")
	mustAdd("r-gamma", "svc-agent", "0.9.0", "1.0.0")

	fmt.Println("\n[1] 已登记区间（Ranges 按标识排序，与登记顺序无关）")
	for _, r := range m.Ranges() {
		fmt.Printf("  %-8s component=%-10s introduced=%-12s fixed=%s\n",
			r.ID, r.Component, r.Introduced, r.Fixed)
	}
	ids := make([]string, 0, 3)
	for _, r := range m.Ranges() {
		ids = append(ids, r.ID)
	}
	check(fmt.Sprint(ids) == "[r-alpha r-beta r-gamma]", "sorted range ids")

	// 交付物一：同一版本在三个区间上的判定序列。
	const hostVersion = "1.0.0-rc1"
	fmt.Printf("\n[2] 同一版本 V=%s 在三个区间上的判定序列\n", hostVersion)
	order := []string{"r-alpha", "r-beta", "r-gamma"}
	wantSequence := []task.Verdict{task.VerdictAffected, task.VerdictCandidate, task.VerdictAffected}
	sequence := make([]task.Verdict, 0, len(order))
	for i, id := range order {
		verdict, err := m.Classify(id, hostVersion)
		check(err == nil, fmt.Sprintf("Classify(%s, %s): %v", id, hostVersion, err))
		sequence = append(sequence, verdict)
		fmt.Printf("  %-8s [%s, %s) -> %-9s (期望 %s)\n",
			id, specBound(m, id, "introduced"), specBound(m, id, "fixed"), verdict, wantSequence[i])
		check(verdict == wantSequence[i], fmt.Sprintf("sequence %s = %s, want %s", id, verdict, wantSequence[i]))
	}
	fmt.Printf("  >>> 判定序列: %v\n", sequence)
	check(fmt.Sprint(sequence) == "[affected candidate affected]", "verdict sequence")

	// 顺序规则自检：纪元主导、核心数值序、预发布小于正式版。
	fmt.Println("\n[3] 版本比较顺序自检（纪元 > 主 > 次 > 修补 > 修订 > 预发布）")
	compareCases := []struct {
		a, b string
		want int
	}{
		{"2:0.1.0", "1:2.0.0", 1}, // 跨纪元：纪元大者恒大，主版本不反转
		{"1:99.99.99", "2:0.0.0", -1},
		{"1.0.0-rc1", "1.0.0", -1}, // 预发布小于同版本正式版
		{"1.0.0", "1.0.0-rc1", 1},
		{"1.0.0-rc1", "1.0.0-rc1", 0},
		{"1.0.0-rc2", "1.0.0-rc1", 1},
		{"1.0.0-alpha.1", "1.0.0-alpha", 1},
		{"1.2.3.1", "1.2.3", 1},
		{"1.10.0", "1.9.9", 1},
	}
	for _, tc := range compareCases {
		got, err := m.CompareVersions(tc.a, tc.b)
		check(err == nil, fmt.Sprintf("CompareVersions(%q,%q): %v", tc.a, tc.b, err))
		fmt.Printf("  Compare(%-16q, %-14q) = %+d (期望 %+d)\n", tc.a, tc.b, got, tc.want)
		check(got == tc.want, fmt.Sprintf("compare %s vs %s", tc.a, tc.b))
	}

	// 交付物二：移除区间前后的状态计数。
	fmt.Println("\n[4] 移除区间 r-beta 前后的状态计数")
	for _, version := range []string{"1.0.0", "1.5.0", "2.0.0"} {
		verdict, err := m.Classify("r-beta", version)
		check(err == nil, "Classify r-beta "+version)
		fmt.Printf("  Classify(r-beta, %-8s) -> %s\n", version, verdict)
	}
	before, ok := m.Status("r-beta")
	check(ok, "Status(r-beta) before removal must be visible")
	fmt.Printf("  移除前 Status(r-beta) = %+v\n", before)
	check(before.Candidate == 1 && before.Affected == 2 && before.Fixed == 1 && before.Evaluated == 4,
		"r-beta counts before removal")
	statsBefore := m.Stats()
	fmt.Printf("  移除前 Stats()        = %+v\n", statsBefore)
	check(statsBefore.Ranges == 3 && statsBefore.Evaluated == 6 && statsBefore.Candidate == 1 &&
		statsBefore.Affected == 4 && statsBefore.Fixed == 1 && statsBefore.Removed == 0,
		"stats before removal")

	check(m.RemoveRange("r-beta") == nil, "RemoveRange(r-beta)")
	after, ok := m.Status("r-beta")
	fmt.Printf("  移除后 Status(r-beta) = %+v, visible=%v\n", after, ok)
	check(!ok, "Status(r-beta) must be hidden after removal")
	statsAfter := m.Stats()
	fmt.Printf("  移除后 Stats()        = %+v\n", statsAfter)
	check(statsAfter.Ranges == 2 && statsAfter.Evaluated == 2 && statsAfter.Candidate == 0 &&
		statsAfter.Affected == 2 && statsAfter.Fixed == 0 && statsAfter.Removed == 1,
		"stats after removal")
	err := m.RemoveRange("r-beta")
	check(errors.Is(err, task.ErrRangeNotFound), "second RemoveRange must be ErrRangeNotFound")
	fmt.Printf("  再次 RemoveRange(r-beta) -> %v\n", err)

	// 交付物三：快照恢复后继续判定的计数。
	fmt.Println("\n[5] 快照 -> 恢复 -> 继续判定")
	data, err := m.Snapshot()
	check(err == nil, "Snapshot")
	fmt.Printf("  Snapshot() 载荷 %d 字节\n", len(data))

	restored := task.NewVersionRangeMatcher(task.MatchConfig{MaxRanges: 16})
	check(restored.Restore(data) == nil, "Restore snapshot")
	restoredIDs := make([]string, 0, 2)
	for _, r := range restored.Ranges() {
		restoredIDs = append(restoredIDs, r.ID)
	}
	fmt.Printf("  恢复后 Ranges() = %v（已移除的 r-beta 不得复活）\n", restoredIDs)
	check(fmt.Sprint(restoredIDs) == "[r-alpha r-gamma]", "restored range ids")
	statsRestored := restored.Stats()
	fmt.Printf("  恢复后 Stats()  = %+v（与快照时刻一致，计数从原值继续）\n", statsRestored)
	check(statsRestored == statsAfter, "restored stats equal pre-snapshot stats")
	if _, visible := restored.Status("r-beta"); visible {
		fmt.Fprintln(os.Stderr, "ASSERT FAILED: removed range resurrected")
		os.Exit(1)
	}

	badSnapshotStats := restored.Stats()
	check(errors.Is(restored.Restore(nil), task.ErrBadSnapshot), "nil snapshot -> ErrBadSnapshot")
	check(errors.Is(restored.Restore([]byte("not-a-snapshot")), task.ErrBadSnapshot), "garbage snapshot -> ErrBadSnapshot")
	check(restored.Stats() == badSnapshotStats, "failed restore must not change state")
	fmt.Println("  空载荷/无法识别载荷均返回 ErrBadSnapshot，且现有计数保持不变")

	continued1, err := restored.Classify("r-alpha", hostVersion)
	check(err == nil, "post-restore classify r-alpha")
	fmt.Printf("  继续 Classify(r-alpha, %s) -> %s\n", hostVersion, continued1)
	check(continued1 == task.VerdictAffected, "continued r-alpha verdict")
	continued2, err := restored.Classify("r-gamma", hostVersion)
	check(err == nil, "post-restore classify r-gamma")
	fmt.Printf("  继续 Classify(r-gamma, %s) -> %s\n", hostVersion, continued2)
	check(continued2 == task.VerdictAffected, "continued r-gamma verdict")
	batch, err := restored.ClassifyAll("r-alpha", []string{"1.0.0", "2.0.0"})
	check(err == nil, "post-restore ClassifyAll")
	fmt.Printf("  继续 ClassifyAll(r-alpha, [1.0.0 2.0.0]) -> %v\n", batch)
	check(len(batch) == 2 && batch[0] == task.VerdictAffected && batch[1] == task.VerdictFixed,
		"continued batch verdicts")

	finalAlpha, ok := restored.Status("r-alpha")
	check(ok, "final status r-alpha")
	finalGamma, ok := restored.Status("r-gamma")
	check(ok, "final status r-gamma")
	finalStats := restored.Stats()
	fmt.Printf("  继续后 Status(r-alpha) = %+v\n", finalAlpha)
	fmt.Printf("  继续后 Status(r-gamma) = %+v\n", finalGamma)
	fmt.Printf("  继续后 Stats()          = %+v\n", finalStats)
	check(finalAlpha.Candidate == 0 && finalAlpha.Affected == 3 && finalAlpha.Fixed == 1 && finalAlpha.Evaluated == 4,
		"final r-alpha counts")
	check(finalGamma.Candidate == 0 && finalGamma.Affected == 2 && finalGamma.Fixed == 0 && finalGamma.Evaluated == 2,
		"final r-gamma counts")
	check(finalStats.Ranges == 2 && finalStats.Evaluated == 6 && finalStats.Candidate == 0 &&
		finalStats.Affected == 5 && finalStats.Fixed == 1 && finalStats.Removed == 1,
		"final aggregate stats")

	// 补充：同一标识移除后可重新登记并从头计数。
	check(m.AddRange(task.RangeSpec{ID: "r-beta", Component: "svc-agent", Introduced: "1.0.0", Fixed: "2.0.0"}) == nil,
		"re-register r-beta")
	reused, ok := m.Status("r-beta")
	check(ok && reused.Evaluated == 0 && reused.Candidate == 0 && reused.Affected == 0 && reused.Fixed == 0,
		"re-registered r-beta starts from zero")
	fmt.Printf("\n[6] 原匹配器中 r-beta 重新登记后 Status = %+v（从头计数）\n", reused)

	// 补充：ClassifyAll 遇非法版本整体失败、不留部分计数。
	beforeBatch := m.Stats()
	_, err = m.ClassifyAll("r-alpha", []string{"1.5.0", "broken-version"})
	check(errors.Is(err, task.ErrInvalidVersion), "ClassifyAll bad version -> ErrInvalidVersion")
	check(m.Stats() == beforeBatch, "failed ClassifyAll leaves counts unchanged")
	fmt.Printf("\n[7] ClassifyAll([1.5.0, broken]) -> %v；失败前后 Stats 不变 %+v\n", err, beforeBatch)

	fmt.Println("\nALL SCENARIO CHECKS PASSED")
}
