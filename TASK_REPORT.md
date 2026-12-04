# batch60-go-safety-vuln-01 交付报告

实现文件：`version_range_matcher.go`（包 `task`，类型 `VersionRangeMatcher`）。
可复现回放：`go run ./demo`（断言全部通过，原始输出见 `demo/demo-output.txt`）。
验证：`go test -count=1 ./...` 全部通过（内置 15 个用例 + `tests/edge_narrative_67777_test.go` 8 个边界/并发用例），`go test -race ./...` 通过，`go vet ./...` 干净，`gofmt` 无差异。

## 三个区间与同一版本

回放中同一台主机组件 `svc-agent` 登记三条区间（对应三个扫描结论的边界）：

| 区间 ID | Component | Introduced | Fixed | 区间语义 |
|---|---|---|---|---|
| `r-alpha` | `svc-agent` | `1.0.0-rc1` | `2.0.0` | `[1.0.0-rc1, 2.0.0)` |
| `r-beta` | `svc-agent` | `1.0.0` | `2.0.0` | `[1.0.0, 2.0.0)` |
| `r-gamma` | `svc-agent` | `0.9.0` | `1.0.0` | `[0.9.0, 1.0.0)` |

同一版本 `V = 1.0.0-rc1` 在三个区间上的判定序列（按 `r-alpha → r-beta → r-gamma` 顺序）：

| 区间 | 比较依据 | 判定 |
|---|---|---|
| `r-alpha` | `V == 引入端点 1.0.0-rc1`，引入端点属受影响 | `affected` |
| `r-beta` | `1.0.0-rc1 < 1.0.0`（预发布小于同版本正式版），低于引入 | `candidate` |
| `r-gamma` | `0.9.0 <= 1.0.0-rc1 < 1.0.0`，且低于修复端点 | `affected` |

**判定序列：`[affected, candidate, affected]`**。端点归属与结构化比较完全一致，不做字符串前缀判断。

关键顺序自检（均与实现一致）：`Compare("2:0.1.0","1:2.0.0")=+1`（纪元优先，核心 `0.1.0` 再小也不反转）；`Compare("1:99.99.99","2:0.0.0")=-1`；`Compare("1.0.0-rc1","1.0.0")=-1`；`Compare("1.0.0-rc2","1.0.0-rc1")=+1`。

## 移除区间前后的状态计数

对 `r-beta` 在序列判定后追加三次判定：`1.0.0 → affected`、`1.5.0 → affected`、`2.0.0 → fixed`。

移除 `r-beta` 前：

- `Status("r-beta") = {ID:r-beta Component:svc-agent Candidate:1 Affected:2 Fixed:1 Evaluated:4}`
- `Stats() = {Ranges:3 Evaluated:6 Candidate:1 Affected:4 Fixed:1 Removed:0}`
  - `r-alpha`：1 次 affected；`r-beta`：C1/A2/F1/E4；`r-gamma`：1 次 affected。

执行 `RemoveRange("r-beta")` 后：

- `Status("r-beta")` 不可见：`ok=false`（零值 `RangeStatus{}`）；再次移除返回 `ErrRangeNotFound`。
- `Stats() = {Ranges:2 Evaluated:2 Candidate:0 Affected:2 Fixed:0 Removed:1}`（仅剩 `r-alpha`、`r-gamma` 各 1 次 affected；移除数累计为 1）。
- 同一标识 `r-beta` 可重新登记，`Status` 计数从零开始（`Evaluated=0`）。

## 快照恢复后继续判定的计数

在上述移除后状态上 `Snapshot()`（399 字节，含全部区间、边界、各状态计数与 `Removed=1`），恢复到新匹配器 `restored`（同 `MaxRanges=16`）：

- `Ranges() = [r-alpha r-gamma]`，已移除的 `r-beta` 不复活；`Status("r-beta")` 仍不可见。
- 恢复后 `Stats() = {Ranges:2 Evaluated:2 Candidate:0 Affected:2 Fixed:0 Removed:1}`，与快照时刻逐字段相等，计数从原值继续。
- 空载荷、`nil`、`"not-a-snapshot"`、缺 magic/版本错误、计数自相矛盾、坏边界、重复 ID 等载荷均返回 `ErrBadSnapshot`，且现有 `Stats` 与区间不变（先全量校验再整体替换）。

恢复后继续判定：

1. `Classify(r-alpha, "1.0.0-rc1") → affected`（引入端点）
2. `Classify(r-gamma, "1.0.0-rc1") → affected`
3. `ClassifyAll(r-alpha, ["1.0.0","2.0.0"]) → [affected, fixed]`（前者区间内，后者等于修复端点）

继续判定后的计数：

- `Status("r-alpha") = {Candidate:0 Affected:3 Fixed:1 Evaluated:4}`
- `Status("r-gamma") = {Candidate:0 Affected:2 Fixed:0 Evaluated:2}`
- **`Stats() = {Ranges:2 Evaluated:6 Candidate:0 Affected:5 Fixed:1 Removed:1}`**

## 硬约束落地方式

- 并发/原子：单一 `sync.Mutex` 覆盖登记、移除、判定、计数、快照与恢复；`ClassifyAll` 先解析全部版本再统一计数，同区间并发 64×25×3 次判定后 `Evaluated` 与调用次数严格相等（race 下验证）。
- 顺序/确定性：比较顺序固定为纪元→主→次→修补→修订→预发布；`Ranges()` 按 ID 排序；判定只依赖解析后的边界与版本，与登记顺序无关（乱序登记结果一致）。
- 上限/预算：`len(ranges) >= MaxRanges` 即失败关闭返回 `ErrRangeBudget`，不改动已有区间；移除后名额释放；重复 ID 优先返回 `ErrRangeExists`。
- 快照/恢复：带 magic/版本的 JSON 整体往返，保留区间、边界字符串、每区间四项计数与累计移除数；恢复前完整校验，失败不动现有状态；已移除区间不在载荷中，不会复活。
- 失败不计数：未知区间 `ErrRangeNotFound`、非法版本 `ErrInvalidVersion`；`ClassifyAll` 遇第一个非法版本即整体失败且无部分计数。
