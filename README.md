# batch60-go-game-dev-14

模块路径：`gsb/batch60-go-game-dev-14`
包名：`task`
实现文件：`equipment_wear_ledger.go`
用例目录：`tests/`

## 题面

一件护甲在承受一次超出剩余耐久的攻击后，耐久被扣成了负数，随后每次读取都继续扣减超出部分，装备直接进入损坏；修理时补入的耐久又超过了初始上限，面板显示的耐久比登记值还高。玩家看到同一件装备在损坏与完好之间反复跳动，战斗结算也无法判断它还能不能用。同一件装备在不同战斗里被同时扣减时，结果还会互相覆盖，累计扣减量与耐久差值对不上；同一件装备的操作记录顺序也与实际调用顺序相反。范围是模块 gsb/batch60-go-game-dev-14 的文件 equipment_wear_ledger.go，包名 task，核心类型 EquipmentWearLedger，负责装备登记、磨损与伤害扣减、修理、查询与统计。

公开接口：NewEquipmentWearLedger(cfg WearConfig) *EquipmentWearLedger；Config() WearConfig；Register(equipmentID string, maxDurability int) error；ApplyWear(equipmentID string, amount int) (WearRecord, error)；ApplyDamage(equipmentID string, damage int) (WearRecord, error)；Repair(equipmentID string, amount int) (WearRecord, error)；Lookup(equipmentID string) (WearRecord, bool)；Entries(equipmentID string) ([]WearEntry, error)；Stats() WearStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 登记要求装备标识非空、耐久上限为正，否则返回 ErrInvalidRequest；同一标识重复登记返回 ErrEquipmentExists；初始耐久等于上限，状态为 intact。
2. 磨损数量必须为正，否则返回 ErrInvalidRequest；未知装备返回 ErrEquipmentNotFound；已损坏装备返回 ErrEquipmentBroken；实际扣减量取请求量与当前耐久的较小值，耐久不得为负。
3. 伤害与磨损共用同一份耐久，参数校验、未知与损坏错误相同；一次伤害只结算一次，实际扣减量同样不超过当前耐久。
4. 状态判定：耐久为 0 为 broken；耐久为正且不超过 WornAt 为 worn；其余为 intact；损坏后不再接受磨损与伤害。
5. 修理只对 worn 或 broken 生效，数量必须为正；实际补入量取请求量与上限缺口的较小值；补满后状态为 repaired；未补满且耐久不超过 WornAt 为 worn，否则为 intact。
6. repaired 状态在下一次磨损或伤害后按新的耐久重新落到 intact 或 worn，修理标记不得残留。
7. 满耐久的 intact 或 repaired 装备发起修理返回 ErrNothingToRepair，且不追加记录；未知装备与非法数量分别返回 ErrEquipmentNotFound 与 ErrInvalidRequest。
8. 每次磨损、伤害与修理追加一条记录，包含类型、请求量、实际量与操作后的耐久；记录顺序与调用顺序一致，失败操作不追加记录。
9. Stats 返回装备总数、intact 与 worn 与 broken 与 repaired 各自数量、累计实际扣减与实际修理；累计值只统计真正生效的部分。
10. 同一装备的并发扣减必须串行化，最终耐久不得为负，实际扣减总和等于初始耐久与最终耐久之差；并发下不得出现两次操作都按旧耐久计算。
11. 快照保留上限、当前耐久、状态、累计值和全部记录，恢复后继续扣减与修理从原值接续，记录顺序与状态不得回退；Restore 不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot 且现有装备、记录与统计不变；Config 返回构造时的 WornAt。

硬约束：同一装备的并发扣减必须串行化，成功扣减总量不得超过初始耐久（并发/原子）；累计实际修理只能补足缺口，不得超过上限（上限/预算）；耐久、状态、累计值与记录必须随快照往返，恢复后不得回退（快照/恢复）。

请交回同一装备从完好到损坏的耐久序列、修理补齐后的状态，以及并发扣减前后的总扣减量。

## 运行方式

```bash
go test ./...
```
