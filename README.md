# batch60-go-game-dev-05

模块路径：`gsb/batch60-go-game-dev-05`
包名：`task`
实现文件：`damage_resolution_chain.go`
用例目录：`tests/`

## 题面

一次群体技能命中后，战斗结算出现两类偏差：带有免疫标记的目标既没有掉血，却仍被算入抗性减伤；生命只剩少量时吃到超额伤害，生命值变成负数，护盾也被错误地补回。同一场战斗里不同伤害类型叠加，免疫、抗性、护盾与生命之间的先后顺序一旦错位，结果就无法复现。范围是 gsb/batch60-go-game-dev-05 的 damage_resolution_chain.go，包名 task，核心类型 DamageResolutionChain，负责伤害包按固定顺序经过免疫、抗性、护盾与生命，失败统一用导出的错误值表达。结算只依赖内存中的目标配置与包序列，不涉及随机数与真实帧循环。

公开接口：NewDamageResolutionChain() *DamageResolutionChain；AddTarget(targetID string, maxHealth, shield int) error；RemoveTarget(targetID string) error；SetResistance(targetID, kind string, percent int) error；SetShield(targetID string, shield int) error；GrantImmunity(targetID, kind string) error；RevokeImmunity(targetID, kind string) error；Resolve(packet DamagePacket) (DamageResult, error)；Target(targetID string) (DamageTarget, bool)；Stats() DamageStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

行为与边界：
1. 目标标识必须非空，最大生命必须为正，初始护盾必须非负；重复添加返回 ErrTargetExists，移除不存在目标返回 ErrTargetNotFound，移除目标时同时清除该目标的序号水位。
2. 抗性百分比必须在 0 到 100 之间，否则返回 ErrInvalidRequest；未知目标上的配置操作返回 ErrTargetNotFound；重复授予或撤销同一免疫视为成功。
3. 伤害包必须包含非空来源、非空伤害类型、正伤害量与正整数序号，否则返回 ErrInvalidRequest。
4. 每个目标的包序号必须严格递增；重复或更小的序号返回 ErrStalePacket，并且不改变生命、护盾与统计。
5. 结算顺序固定为免疫、抗性、护盾、生命：免疫命中时抗性与护盾都不参与，结果标记免疫，生命与护盾不变。
6. 抗性按整数向下取整扣除，剩余伤害先由护盾吸收，护盾不足时才触及生命。
7. 生命最低为 0，超出部分记入溢出，不得回滚已经扣减的护盾或生命，也不得把溢出转成治疗。
8. 目标生命为 0 后仍可接收后续序号的包，但实际扣减为 0，溢出按剩余伤害记录；非法包仍按规则拒绝。
9. 结算结果必须给出原始伤害、免疫标记、抗性扣除、护盾吸收、实际扣减、溢出以及结算后的生命与护盾。
10. Stats 返回目标数、已结算包数、免疫命中数、溢出总量与全部目标当前生命总和。
11. 快照必须包含目标生命、护盾、抗性与免疫配置、每个目标的序号水位与统计；恢复后旧序号仍被拒绝，新序号继续生效；空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有内容不变。
12. 同一目标并发提交相同序号的包时只能有一个成功，其余返回 ErrStalePacket，生命只扣减一次。

硬约束：顺序与确定性，结算必须严格按免疫、抗性、护盾、生命的固定顺序执行，同一包序列在任何执行顺序下得到相同结果，任何阶段的扣除都不得被后续阶段覆盖；快照与恢复，生命、护盾、免疫与抗性配置以及序号水位必须整体往返，恢复后不得重新接受旧序号。

请交回免疫与抗性同时存在时的结算结果、超额伤害的生命与溢出数值，以及同序号并发的拒绝记录，并说明每次结算中各阶段的扣除量。

## 运行方式

```bash
go test ./...
```
