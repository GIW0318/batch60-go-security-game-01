# batch60-go-game-dev-06

模块路径：`gsb/batch60-go-game-dev-06`
包名：`task`
实现文件：`dispel_priority_arbiter.go`
用例目录：`tests/`

## 题面

战斗中的状态效果叠加到多层后，驱散表现开始不一致：同一优先级的两层效果，后施加的先被驱散；带有保护标记的关键效果也会被低级驱散带走；过期结算还会把仍有剩余帧数的效果提前清掉。效果都挂在目标身上，同一种效果可以多次施加，每次施加都有独立的编号与剩余帧数。范围是 gsb/batch60-go-game-dev-06 的 dispel_priority_arbiter.go，包名 task，核心类型 DispelPriorityArbiter，负责效果施加、按优先级驱散、按帧数过期与统计，失败统一用导出的错误值表达。驱散与过期都只影响活动集合，历史效果仍然可以查询。

公开接口：NewDispelPriorityArbiter(cfg EffectConfig) *DispelPriorityArbiter；Config() EffectConfig；Apply(targetID, kind string, priority int, protected bool, duration int) (Effect, error)；Dispel(targetID string, upToPriority, count int) ([]Effect, error)；Expire(targetID string, ticks int) ([]Effect, error)；Lookup(effectID int64) (Effect, bool)；Active(targetID string) []Effect；EffectCount(targetID string) int；Stats() DispelStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

行为与边界：
1. 施加效果要求目标与效果类型非空、优先级非负、持续帧数为正，否则返回 ErrInvalidRequest。
2. 每次施加分配严格递增的效果编号与施加序号，初始状态为已施加。
3. 每个目标的活动效果数量受 MaxEffectsPerUnit 限制，达到上限返回 ErrEffectBudget 且不产生效果；非正上限表示不限制。
4. 驱散要求次数为正、优先级上限非负，否则返回 ErrInvalidRequest；目标没有任何效果记录返回 ErrTargetNotFound。
5. 驱散只选择优先级不高于上限的活动效果，按优先级从高到低处理；同优先级时按施加顺序从早到晚处理。
6. 驱散数量不得超过请求次数；被驱散的效果状态变为已驱散并从活动集合移除，返回顺序与实际处理顺序一致。
7. 带保护标记的效果不会被驱散选中，即使其优先级在上限之内；保护标记不影响过期。
8. Expire 按帧数扣减全部活动效果的剩余帧数，扣到 0 或以下的效果状态变为已过期并从活动集合移除。
9. 过期返回本次到期的效果，按施加序号升序排列；未到期效果只减少剩余帧数。
10. Lookup 返回包括已驱散与已过期在内的历史效果；Active 只返回活动效果并按施加序号升序；EffectCount 返回活动效果数量。
11. Stats 返回有过效果记录的目标数、活动效果数、已驱散数与已过期数；快照必须包含编号与施加序号水位、全部效果及其状态与剩余帧数，恢复后新效果编号必须继续递增。
12. 空载荷或无法识别的快照返回 ErrBadSnapshot 且现有内容不变；同一目标并发施加效果时编号不得重复，不同施加之间不得出现半成品状态。

硬约束：顺序与原子，同一优先级必须按施加顺序处理，并发施加不得产生重复编号或半成品；快照与恢复，效果状态、剩余帧数与编号水位必须整体往返，恢复后不得重新发放已用编号。

请交回同优先级效果的驱散顺序、受保护效果在驱散前后的活动列表，以及过期与驱散后的统计计数，并说明只剩部分帧数的效果在过期后的剩余值。

## 运行方式

```bash
go test ./...
```
