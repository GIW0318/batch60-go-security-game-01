# batch60-go-safety-auth-05

模块路径：`gsb/batch60-go-safety-auth-05`
包名：`task`
实现文件：`stepup_strength_ladder.go`
用例目录：`tests/`

## 题面

高敏感操作要求的认证强度被低强度方法满足，策略收紧后旧会话仍沿用原来的方法；同一会话的并发提升还会互相覆盖，把已经记录的强方法降回弱方法。需要在模块 `gsb/batch60-go-safety-auth-05` 的文件 `stepup_strength_ladder.go` 中实现包名 `task`、核心类型 `StepupStrengthLadder` 的认证强度阶梯，负责方法登记、策略下限、会话满足、授权到期与撤销。

公开接口：NewStepupStrengthLadder(cfg StepupConfig) *StepupStrengthLadder；Config() StepupConfig；SetNow(now time.Time)；RegisterMethod(methodID string, strength int) error；MethodStrength(methodID string) (int, bool)；AdjustPolicy(policyID string, minStrength int) error；PolicyMin(policyID string) (int, bool)；PolicyRevision(policyID string) int；OpenSession(sessionID, policyID string) (StepupSession, error)；Satisfy(sessionID, methodID string, version int) (StepupSession, error)；Check(sessionID string) (StepupSession, bool)；Revoke(sessionID string) error；Stats() StepupStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. RegisterMethod 要求方法标识非空、强度在 1 到 MaxStrength 之间，否则返回 ErrInvalidRequest；重复方法返回 ErrMethodExists；方法强度登记后不可改变。
2. AdjustPolicy 要求策略标识非空、下限在 1 到 MaxStrength 之间，否则返回 ErrInvalidRequest；新策略修订号为 1，下限变化时修订号加一，同一下限重复设置不改变修订号。
3. 策略下限调高后，绑定该策略且当前满足强度低于新下限的会话必须回到 pending 并增加版本，旧方法不得继续生效；下限调低不得自动满足任何会话。
4. OpenSession 要求会话与策略标识非空、策略存在；未知策略返回 ErrPolicyUnknown；重复会话返回 ErrSessionExists；新会话状态 pending、版本 1。
5. Satisfy 要求会话存在且未撤销，版本必须匹配，方法必须已登记；未知会话、撤销会话、版本不符、未知方法分别返回 ErrSessionUnknown、ErrSessionRevoked、ErrVersionConflict、ErrMethodUnknown。
6. 方法强度低于策略当前下限时返回 ErrInsufficientStrength，会话状态、强度、方法、版本与到期时刻都不变。
7. 高强度方法可以满足低强度策略：满足强度大于或等于下限即转为 satisfied；Check 在授权未到期时报告 satisfied。
8. 会话已经满足且尚未到期，再用更弱方法发起满足返回 ErrDowngrade，不得降低已记录的强度或方法。
9. 成功满足把状态转为 satisfied，记录方法、强度、满足时刻与 now+GrantTTL 的到期时刻，并把版本加一；模块时钟达到或超过到期时刻时，Check 与 Stats 必须报告 expired。
10. 同一会话同一版本的并发提升只能有一个成功，其余返回 ErrVersionConflict，且任何失败尝试都不得覆盖已记录的强度。
11. 已过期会话可以用达到当前下限的方法重新满足并获得新到期时刻；已撤销会话不得恢复，重复撤销视为成功；Stats 按有效状态统计方法、策略、会话、pending、satisfied、expired、revoked。
12. 快照必须保留方法强度、策略下限与修订号、会话状态、方法、强度、版本与三个时刻；恢复后到期时刻继续生效，空载荷或无法识别的载荷返回 ErrBadSnapshot 且阶梯不变。

硬约束：同一会话同一版本只能产生一个成功结果（并发/原子）；会话按 pending→satisfied→expired 或 revoked 单向迁移，撤销后不可复活（顺序/单调）；快照往返必须保留策略修订号与全部时刻，恢复后不得重置到期（快照/恢复）；强度上限与授权存活期由配置限定，超范围登记或设置必须失败关闭（上限/预算）。

请交回强度阶梯的匹配结果、弱方法尝试的拒绝记录，以及恢复前后会话状态与到期时刻的对照。

## 运行方式

```bash
go test ./...
```
