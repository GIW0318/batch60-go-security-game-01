# batch60-go-game-dev-02

模块路径：`gsb/batch60-go-game-dev-02`
包名：`task`
实现文件：`archetype_migration_ledger.go`
用例目录：`tests/`

## 题面

实体在切换原型时组件集合出现半更新：目标原型的组件已经可见，源原型的组件计数却还没减掉；同一次切换被重复提交后，实体被记入两个原型；切换完成后旧句柄仍能继续读取组件；失败迁移之后，实体还停留在源原型，但新增组件已经出现在查询结果里，下一次迁移又把它们带进目标原型。范围是 gsb/batch60-go-game-dev-02 的 archetype_migration_ledger.go，包名 task，核心类型 ArchetypeMigrationLedger，负责创建与移除实体、增删组件、在原型之间迁移组件集合并维护各原型的实体计数。

公开接口：NewArchetypeMigrationLedger(cfg Config) (*ArchetypeMigrationLedger, error)；Config() Config；Spawn(components []Component) (EntityHandle, error)；Despawn(handle EntityHandle) error；AddComponent(handle EntityHandle, comp Component) (EntityHandle, error)；RemoveComponent(handle EntityHandle, name string) (EntityHandle, error)；Migrate(handle EntityHandle, target []string) (EntityHandle, error)；Component(handle EntityHandle, name string) (Component, bool)；Entity(handle EntityHandle) (EntityView, bool)；ArchetypeOf(handle EntityHandle) (string, bool)；ArchetypeCount(key string) int；Stats() LedgerStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 构造要求实体数上限与单实体组件数上限都为正，否则返回 ErrInvalidConfig。
2. Spawn 拒绝重复组件名、空组件名与超过单实体组件上限的输入，分别返回 ErrInvalidComponent 或 ErrComponentBudget，且不创建实体。
3. 实体数达到 MaxEntities 后 Spawn 返回 ErrEntityBudget，实体序号不得前进。
4. 句柄由实体序号与代号组成；Despawn 移除实体并让原型计数减一，已移除或未知句柄返回 ErrHandleStale。
5. AddComponent 只接受当前有效句柄；同名组件已存在返回 ErrComponentExists，达到组件上限返回 ErrComponentBudget，失败时句柄代号与原型计数不变。
6. RemoveComponent 要求组件存在，否则返回 ErrComponentMissing；成功后实体代号加一并返回新句柄，组件值被移除。
7. Migrate 以目标组件名集合一次性替换实体组件：共有组件保留原值，新组件取零值，未列出的组件被移除，目标集合为空表示迁移到无组件原型；原型键由组件名按升序用竖线连接，无组件时为空串，实体视图中的组件也按名称升序排列。
8. Migrate 先校验目标集合，空名、重复名或超过组件上限返回 ErrInvalidComponent，实体、句柄与原型计数全部保持原样。
9. 迁移成功后源原型计数减一、目标原型计数加一、句柄代号加一；实体视图、组件值与原型计数必须在同一次提交后一起可见。
10. 迁移目标可以与源原型相同；相同时仍视为一次有效迁移，代号加一，源计数减一后目标计数加一，最终计数保持守恒。
11. 所有写操作只接受最新句柄；旧代号句柄立即失效，不能用于读取或写入；读接口同样校验句柄代号，旧代号不得读到组件或实体视图。
12. 快照包含配置、实体、组件、代号、原型计数、实体序号与统计；恢复后原型计数必须与实体集合一致，空载荷、无法识别的载荷或计数不一致返回 ErrBadSnapshot 且现有内容不变；恢复后的句柄代号必须从快照中的值继续递增，不能回到一。

硬约束：迁移、组件增删与原型计数更新是一个原子提交，任何校验失败都不能改变实体、句柄或计数；实体代号单调递增，旧代号不得复活；实体数与单实体组件数受配置上限约束；快照恢复后 ArchetypeCount、Entity 与统计必须与导出时逐项一致。

交付：交回迁移前后组件集合与原型计数的对照、失败迁移后句柄代号的验证数据，以及快照恢复后的实体视图；测试文件保持原样，不能跳过或写死固定输入，迁移原子性与计数守恒需自行验证；实现只依赖标准库与本地数据。

## 运行方式

```bash
go test ./...
```
