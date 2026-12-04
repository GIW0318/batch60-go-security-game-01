# batch60-go-safety-sys-11

模块路径：`gsb/batch60-go-safety-sys-11`
包名：`task`
实现文件：`selinux_transition_guard.go`
用例目录：`tests/`

## 题面

布尔值关闭后，先前发起的域迁移仍然完成；没有允许规则的域对在提交时被放行；同一个待处理迁移被两次提交，两次都成功。这些问题让域隔离策略失去约束力，审计记录也无法说明某次迁移到底依据了哪一版布尔值。需要在模块 `gsb/batch60-go-safety-sys-11` 的文件 `selinux_transition_guard.go` 中实现包名 `task`、核心类型 `SelinuxTransitionGuard` 的域迁移守卫：域登记、布尔登记、允许矩阵、两阶段迁移、中止与快照恢复。

公开接口：NewSelinuxTransitionGuard(cfg SelinuxConfig) *SelinuxTransitionGuard；Config() SelinuxConfig；DefineDomain(name string) error；DefineBoolean(name string, value bool) error；SetBoolean(name string, value bool) error；Boolean(name string) (BooleanInfo, bool)；Allow(source, target string) error；AllowWhen(source, target, boolean string) error；Deny(source, target string) error；Check(source, target string) error；Begin(source, target string) (Transition, error)；Commit(transitionID string) (Transition, error)；Abort(transitionID string) error；Stats() SelinuxStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 域名与布尔名都必须非空且不含空白；非法名字返回 ErrInvalidRequest；重复域名返回 ErrDomainExists，重复布尔名返回 ErrBooleanExists；未定义返回 ErrUnknownDomain 或 ErrBooleanNotFound。
2. 域名数量超过 MaxDomains 返回 ErrDomainBudget；规则数量超过 MaxRules 返回 ErrRuleBudget；失败不得留下半条规则。
3. Allow 要求源域与目标域都已定义且不相同，自迁移返回 ErrSelfTransition；同一域对只能有一条规则，重复返回 ErrRuleExists。
4. AllowWhen 额外要求布尔已定义，并把规则绑定到该布尔；布尔为真时规则放行，为假时 Check 返回 ErrBooleanDenied。
5. Deny 只删除已存在的域对规则，未知规则返回 ErrRuleNotFound；删除后规则数与统计立即变化，但已完成的迁移不受影响。
6. Check 只读取当前规则与当前布尔值，不做任何状态变更；未定义域返回 ErrUnknownDomain，自迁移返回 ErrSelfTransition，没有规则返回 ErrTransitionDenied，条件不满足返回 ErrBooleanDenied。
7. Begin 复用 Check 的判定，成功时生成从 1 开始逐次递增的迁移标识与序号，并置为待处理；待处理数达到 MaxPending 返回 ErrPendingBudget，判定失败不得创建迁移。
8. Commit 必须在提交时重新读取规则与布尔值：布尔已关闭返回 ErrBooleanDenied，规则已被删除返回 ErrTransitionDenied，并把该迁移置为已拒绝。
9. Commit 成功把待处理迁移置为已完成；对已完成迁移再次提交返回 ErrAlreadyCommitted，对已中止迁移提交返回 ErrTransitionAborted，未知迁移返回 ErrTransitionNotFound。
10. Abort 只作用于待处理迁移，置为已中止；其他状态返回 ErrTransitionNotPending；中止后不再占用待处理名额。
11. Stats 返回域名数、布尔数、规则数、各状态迁移数与拒绝次数；拒绝次数在规则判定、开始与提交失败时递增；SetBoolean 改变布尔后，后续 Check、Begin 与 Commit 立即使用新值。
12. 快照保留域、布尔当前值、规则及其绑定布尔、迁移状态与序号；恢复后待处理迁移仍是待处理，已完成不得回到待处理，已拒绝不得复活；空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有内容不变。

硬约束：同一待处理迁移的并发提交只能有一个成功，其余调用必须看到已完成状态（并发/原子）；规则判定与迁移状态推进必须在同一个锁步内完成，不能出现已拒绝迁移又被提交（原子）；域、布尔、规则与迁移状态必须随快照往返，恢复后不得让旧判定重新生效（快照/恢复）；域数、规则数与待处理数都有硬上限，超限失败关闭（上限/预算）；同一域对的规则身份固定，重复声明不得改变既有规则（确定性/顺序）。

请交回布尔值关闭后待处理迁移的提交结论、未允许域对的判定结果，以及恢复快照后待处理迁移再次提交的状态迁移结果。

## 运行方式

```bash
go test ./...
```
