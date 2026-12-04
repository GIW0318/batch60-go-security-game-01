# ArchetypeMigrationLedger 实现与验证报告

任务：`gsb/batch60-go-game-dev-02`（包 `task`），文件 `archetype_migration_ledger.go`。
官方测试 `tests/test_archetype_migration_ledger_test.go` 保持原样（`md5` 与 `HEAD` 一致，未修改、未跳过）。

## 改动概览

- `archetype_migration_ledger.go`：将 `errNotImplemented` 桩实现替换为完整实现。
  - 单一 `sync.Mutex` 临界区；`Spawn/Despawn/AddComponent/RemoveComponent/Migrate` 的所有校验都在状态发布前完成，组件集合替换、原型计数增减、代号（Gen）递增在同一次加锁提交内可见。
  - 句柄 = `{ID 实体序号(从 1 单调递增，失败不前进、不复用), Gen 实体代号(从 1 起，每次成功变更 +1)}`；所有读接口与写接口校验最新代号，旧代号一律失败。
  - 原型键 = 组件名升序后用 `|` 连接，空集合为 `""`；计数 map 在计数归零时删除键，`ArchetypeCount` 直接查表。
  - `Migrate` 先校验目标集合（空名/空白名/重复名/超 `MaxComponentsPerEntity` → `ErrInvalidComponent`，注意迁移超上限按题面返回 `ErrInvalidComponent` 而非 `ErrComponentBudget`），再校验句柄；共有组件保留原值、新组件零值、未列出组件移除。
  - `RemoveComponent` 按官方 `TestStatsCountMutations` 锁定的错误优先级：实体存在 → 组件存在（缺失返回 `ErrComponentMissing`）→ 句柄代号匹配（陈旧返回 `ErrHandleStale`）；任何情况下陈旧句柄都到不了提交步。
  - `Snapshot` 输出带 magic/version 的 JSON 信封，含 config、nextID（实体序号水位）、counts、Stats、逐实体 `{id,gen,archetype,components(按名升序)}`。
  - `Restore` 先在局部变量上完成 JSON 解析与全部一致性校验（magic/version、config 为正、ID/Gen 合法、组件名非空无重复且不超上限、原型键可由组件名重算且与记录一致、快照 counts 与实体重建计数逐项相等、Stats 的 Entities/Archetypes 与集合一致），全部通过后才加锁整体替换；任一失败返回包装 `ErrBadSnapshot` 且现有内容不变。恢复后逐实体 Gen 与 nextID 均从快照值继续。
  - `Rejected` 只统计五个写操作的失败调用；`Snapshot/Restore` 不改动统计。`HandlesIssued` 统计 Spawn 与每次成功的 Add/Remove/Migrate 返回的新句柄。
- `verification/main.go`：新增的独立验证程序（仅标准库 + 本地模块），打印下列三份交付数据，并包含 5000 步随机模型校验、快照随机往返、32/16 goroutine 重复提交与同原型并发守恒检查。运行：`go run ./verification`（本沙箱需 `GOCACHE=/tmp/gocache GOPATH=/tmp/gopath`）。

## 官方测试结果

```
go test ./... -count=1            -> ok  gsb/batch60-go-game-dev-02/tests
go test ./tests/ -v               -> 15/15 PASS（TestNewValidatesConfig ... TestSnapshotRestorePreservesLedger）
go test ./... -race -count=3     -> ok（无 data race）
go test ./... -count=10 -shuffle=on -> ok
gofmt -l .                        -> 无输出；go vet ./... -> 无告警
```

## 交付数据（`go run ./verification` 原始输出，断言 0 失败）

```text
========================================================================
交付数据 1 / SECTION 1: 迁移前后组件集合与原型计数对照
========================================================================

[迁移前] 实体组件集合（输入顺序故意打乱，视图按名升序）:
  handle {ID:1 Gen:1}       -> ID=1 Gen=1 archetype="hp|mp|shield" components={hp=10, mp=5, shield=7}
  handle {ID:2 Gen:1}       -> ID=2 Gen=1 archetype="hp|mp" components={hp=1, mp=2}
  handle {ID:3 Gen:1}       -> ID=3 Gen=1 archetype="hp|mp" components={hp=3, mp=4}
  handle {ID:4 Gen:1}       -> ID=4 Gen=1 archetype="stamina" components={stamina=9}
  原型计数: "hp|mp|shield"=1  "hp|mp"=2  "stamina"=1  "<empty>"=0  "energy|hp|mp"=0
  Stats: {Entities:4 Archetypes:3 Migrations:0 ComponentAdds:0 ComponentRemoves:0 Rejected:0 HandlesIssued:4}

[迁移后] E1 Migrate(target=[mp, energy, hp]): 共有 hp/mp 保留原值, 新组件 energy=0, 未列出 shield 移除
  E1 新句柄 {ID:1 Gen:2} -> ID=1 Gen=2 archetype="energy|hp|mp" components={energy=0, hp=10, mp=5}
  校验: hp=10(保留10) mp=5(保留5) energy=0(新零值,ok=true) shield存在=false(应为false)

[同原型迁移] E2 target=[mp, hp] 与源原型 hp|mp 相同(仅顺序不同): {ID:2 Gen:1} -> {ID:2 Gen:2}, Gen 1->2
[空原型迁移] E4 target=nil -> ID=4 Gen=2 archetype="" components={}

[全部迁移后] 原型计数对照:
  迁移前计数: "hp|mp|shield"=1  "hp|mp"=2  "stamina"=1  "<empty>"=0  "energy|hp|mp"=0
  迁移后计数: "hp|mp|shield"=0  "hp|mp"=2  "stamina"=0  "<empty>"=1  "energy|hp|mp"=1
  Stats: {Entities:4 Archetypes:3 Migrations:3 ComponentAdds:0 ComponentRemoves:0 Rejected:0 HandlesIssued:7}
  守恒校验: 活跃原型计数之和 = 4 = Stats.Entities = 4

========================================================================
交付数据 2 / SECTION 2: 失败迁移后句柄代号(Gen)验证数据
========================================================================
初始: Spawn {a=7} -> handle {ID:1 Gen:1} (ID=1 Gen=1), ArchetypeOf="a", count(a)=1
  失败迁移 重复目标名 [b,b]                  -> err=ErrInvalidComponent (want ErrInvalidComponent) | 失败后 Entity(h0): Gen=1 Archetype="a" 组件={a=7} count(a)=1
  失败迁移 空白目标名 [" "]                  -> err=ErrInvalidComponent (want ErrInvalidComponent) | 失败后 Entity(h0): Gen=1 Archetype="a" 组件={a=7} count(a)=1
  失败迁移 超组件上限 4 名(cap=3)             -> err=ErrInvalidComponent (want ErrInvalidComponent) | 失败后 Entity(h0): Gen=1 Archetype="a" 组件={a=7} count(a)=1

成功迁移 [a,b]: {ID:1 Gen:1} -> {ID:1 Gen:2} (Gen 1->2); a 保留值 7, b 零值; count(a)=0 count(a|b)=1
  失败迁移 当前句柄+重复 [b,b]              -> err=ErrInvalidComponent | Entity(h1) ok=true Gen=2 Arch="a|b" 组件={a=7, b=0}; d可见=false(value=0)
  失败迁移 当前句柄+空白 [" ",c]            -> err=ErrInvalidComponent | Entity(h1) ok=true Gen=2 Arch="a|b" 组件={a=7, b=0}; d可见=false(value=0)
  失败迁移 当前句柄+超限 [d,e,f,g]          -> err=ErrInvalidComponent | Entity(h1) ok=true Gen=2 Arch="a|b" 组件={a=7, b=0}; d可见=false(value=0)
  旧代号 h0{ID:1,Gen:1} 再迁移 [z] -> err=ErrHandleStale (want ErrHandleStale)
  旧代号读取: Entity(h0)=false  Component(h0,a)=false  ArchetypeOf(h0)=false (均应为 false)

恢复后成功迁移 [b,c]: {ID:1 Gen:2} -> {ID:1 Gen:3} (Gen 2->3) -> ID=1 Gen=3 archetype="b|c" components={b=0, c=0}
  保留 b=0(应为0,来自上轮新组件) 新 c=0 ok=true 旧 a 存在=false(应false)

[题面回归序列] 失败迁移 -> 新增组件 -> 下一次迁移不得携带泄漏组件:
  Spawn {a=1} Gen1; 失败迁移[a,a] -> ErrInvalidComponent (Gen仍1); Add z=9 -> {ID:1 Gen:2} Gen2, Arch="a|z" count(a|z)=1
  随后迁移 [b] -> ID=1 Gen=3 archetype="b" components={b=0}; count(a|z)=0(应0) count(b)=1(应1)
  结论: 失败迁移零副作用, 后续迁移只携带目标集合与共有值。

========================================================================
交付数据 3 / SECTION 3: 快照恢复后的实体视图
========================================================================
快照字节数=499
快照内容:
{"magic":"gsb/batch60-go-game-dev-02/archetype-migration-ledger","version":1,"config":{"MaxEntities":16,"MaxComponentsPerEntity":5},"next_id":4,"counts":{"a|d":1,"b|c":1},"stats":{"Entities":2,"Archetypes":2,"Migrations":1,"ComponentAdds":1,"ComponentRemoves":0,"Rejected":0,"HandlesIssued":5},"entities":[{"id":1,"gen":2,"archetype":"b|c","components":[{"Name":"b","Value":2},{"Name":"c","Value":0}]},{"id":2,"gen":2,"archetype":"a|d","components":[{"Name":"a","Value":3},{"Name":"d","Value":4}]}]}
导出时 Stats: {Entities:2 Archetypes:2 Migrations:1 ComponentAdds:1 ComponentRemoves:0 Rejected:0 HandlesIssued:5}

恢复目标 ledger 初始配置={MaxEntities:2,MaxComponentsPerEntity:1}; 恢复后 Config={MaxEntities:16 MaxComponentsPerEntity:5} (应等于导出配置 {16 5})
恢复后 Stats: {Entities:2 Archetypes:2 Migrations:1 ComponentAdds:1 ComponentRemoves:0 Rejected:0 HandlesIssued:5}

恢复后的实体视图（使用导出时的句柄）:
  句柄 {ID:1 Gen:2} -> EntityView{Handle:{ID:1 Gen:2} Archetype:"b|c" Components:{b=2, c=0}}
  句柄 {ID:2 Gen:2} -> EntityView{Handle:{ID:2 Gen:2} Archetype:"a|d" Components:{a=3, d=4}}
  ArchetypeCount: b|c=1 (应1), a|d=1 (应1), zzz=0 (应0, 已 Despawn), <empty>=0

恢复后继续迁移 e1 [c,d]: {ID:1 Gen:2} -> {ID:1 Gen:3} (快照中 Gen=2, 必须从 2 继续递增而不是回到 1)
  新视图: ID=1 Gen=3 archetype="c|d" components={c=0, d=0}
  三次非法 Restore(nil / 垃圾文本 / 计数篡改) 均返回 ErrBadSnapshot; 之后 Stats={Entities:2 Archetypes:2 Migrations:2 ComponentAdds:1 ComponentRemoves:0 Rejected:0 HandlesIssued:6} 与非法恢复前一致, e1 仍为 Gen3

========================================================================
交付数据 4 / SECTION 4: 随机化模型校验（5000 步，seed=20261205，含非法输入/旧句柄/并发外的全操作）
========================================================================
  5000 步随机操作后: 视图/排序/值、代号失效、计数与守恒、Stats 逐项全部与独立模型一致。
  随机状态快照 -> 新配置 ledger Restore: 计数/Entity/Stats/代号全部一致。

========================================================================
交付数据 5 / SECTION 5: 并发重复提交原子性（补充官方并发测试）
========================================================================
  32 个 goroutine 用同一 Gen1 句柄重复 Migrate(a->b): 成功=1  ErrHandleStale=31
  计数: count(a)=0 count(b)=1; Stats.Migrations=1 Rejected=31; 赢家新句柄 Gen=2 视图=ID=1 Gen=2 archetype="b" components={b=0}
  16 goroutine 同原型 Migrate(a->[a]): 成功=1; 最终 count(a)=1 (守恒=1); Stats={Entities:1 Archetypes:1 Migrations:1 ComponentAdds:0 ComponentRemoves:0 Rejected:15 HandlesIssued:2}

========================================================================
VERIFICATION RESULT: ALL CHECKS PASSED (官方 15 测试 + 本程序全部断言)
```

## 关键结论

- **迁移前后对照**：E1 `{hp=10, mp=5, shield=7}`（键 `hp|mp|shield`，计数 1）迁移到 `[mp, energy, hp]` 后为 `{energy=0, hp=10, mp=5}`（键 `energy|hp|mp`，计数 1）；源键计数归 0 并消失。E2 同原型（仅目标顺序不同）迁移后 Gen 1→2，`hp|mp` 计数经“减一再加一”保持 2。E4 迁移到空目标后键 `""` 计数 1。活跃原型计数之和恒等于 `Stats.Entities=4`。
- **失败迁移代号数据**：三类非法目标（重复/空白/超限）在 Gen=1 与 Gen=2 两个阶段各尝试一次，错误均为 `ErrInvalidComponent`，事后 `Entity` 显示 Gen 不变、原型与组件不变、被拒组件（如 `d`）不出现；旧 Gen=1 句柄的迁移返回 `ErrHandleStale`，且 `Entity/Component/ArchetypeOf` 全部返回 false。题面回归序列（失败迁移→Add `z=9`→迁移 `[b]`）证明 `z/a` 不会被带入目标，最终仅 `{b=0}`，计数 `a|z=0、b=1`。
- **快照恢复视图**：快照 JSON 中两实体分别为 `{ID:1 Gen:2 archetype:"b|c" components:{b=2,c=0}}` 与 `{ID:2 Gen:2 archetype:"a|d" components:{a=3,d=4}}`；恢复到配置 `{MaxEntities:2,MaxComponentsPerEntity:1}` 的新 ledger 后 `Config()` 采纳为 `{16,5}`，`Stats` 与导出逐项相等，两个旧句柄读出的视图与值完全一致；继续迁移返回 Gen=3（从快照 Gen=2 递增，未回到 1）。`nil`/垃圾文本/计数篡改三次 Restore 均返回 `ErrBadSnapshot` 且统计与视图不变。
- **原子性与守恒（自行验证）**：5000 步带种子随机操作（Spawn/Despawn/Add/Remove/Migrate，混合非法输入、旧代号句柄、未知 ID）每 250 步及终态与独立模型比对：视图排序与值、当前句柄、旧 Gen 不可读、各原型计数、计数总和=实体数、Stats 七个字段全部一致；随机状态快照恢复到另一 ledger 后同样全部一致。并发上 32 个 goroutine 用同一 Gen1 句柄重复迁移仅 1 个成功、31 个 `ErrHandleStale`，源计数 0/目标计数 1、`Migrations=1`；16 goroutine 同原型迁移仅 1 个成功且 `count("a")=1` 守恒。

## 复现命令

```bash
cd /home/admin/feedback/uid67787
go test ./...                 # 官方 15 个用例
go test ./tests/ -race -count=3
go run ./verification         # 三份交付数据 + 原子性/守恒 property 校验
```

> 本沙箱默认 `GOCACHE` 路径只读，执行 Go 命令时附加 `GOCACHE=/tmp/gocache GOPATH=/tmp/gopath` 即可；在常规环境无需该变量。
