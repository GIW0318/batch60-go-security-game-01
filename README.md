# batch60-go-safety-vuln-02

模块路径：`gsb/batch60-go-safety-vuln-02`
包名：`task`
实现文件：`vex_status_arbiter.go`
用例目录：`tests/`

## 题面

同一个漏洞组件同时收到两条相互矛盾的可利用性声明时，输出结果在两次查询之间来回变化；声明被撤回后，组件仍显示原来的结论；不同来源的声明谁先写入，谁就长期占优。下游因此无法判断某个组件到底该不该继续阻断构建。两台扫描器对同一批组件给出的结论分别落在不同状态，汇总端只能看到最后一次写入的结果，无法解释同一组件在不同查询里为何给出相反答案。组件的处置清单因此反复调整，审计记录也无法证明哪条声明真正生效。范围是 gsb/batch60-go-safety-vuln-02 的 vex_status_arbiter.go，包名 task，核心类型 VexStatusArbiter，负责声明登记、状态优先级合并、撤回、组件结论与快照恢复。

公开接口：NewVexStatusArbiter(cfg ArbiterConfig) *VexStatusArbiter；Config() ArbiterConfig；AddStatement(id, component string, status VexStatus) (VexStatement, error)；Withdraw(statementID string) error；Resolve(component string) (ComponentStatus, bool)；Recompute(component string) (ComponentStatus, error)；Lookup(statementID string) (VexStatement, bool)；Statements(component string) []VexStatement；Priority(status VexStatus) int；Stats() ArbiterStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 声明标识与组件名必须非空，为空返回 ErrInvalidRequest；状态只能是 unknown、affected、not_affected、fixed 之一，否则返回 ErrInvalidVexStatus。
2. 标识全局唯一，重复返回 ErrStatementExists；活动声明数量受 MaxStatements 限制，达到上限返回 ErrStatementBudget，撤回后名额释放。
3. 状态优先级固定为 fixed 高于 not_affected，高于 affected，高于 unknown；Priority 对合法状态返回同一组常量，非法状态返回零。
4. 同一组件存在多条活动声明时，Resolve 返回优先级最高的状态；同优先级以登记序号更大者为准，序号只增不回收。
5. 撤回只作用于活动声明；未知标识返回 ErrStatementNotFound，已撤回返回 ErrStatementAlreadyWithdrawn，失败撤回不改变任何组件结论。
6. 撤回当前最高优先级声明后，组件结论必须立即回落到剩余活动声明中的最高优先级；没有剩余活动声明或组件从未出现时 Resolve 返回 false。
7. Recompute 重新合并指定组件的活动声明并返回当前结论；未知组件返回 ErrStatementNotFound；重复调用结果稳定且不改变登记序号。
8. Lookup 返回声明及其撤回标记与序号，未知标识返回 false；Statements 只返回该组件仍活动的声明，并按序号升序排列；Resolve 同时给出该组件的活动声明数与已撤回声明数。
9. 组件一旦没有活动声明，不得继续保留旧结论；Stats 分别统计已见组件数、活动声明数、已撤回声明数与当前最大序号。
10. 快照必须保留全部声明、撤回标记、登记序号与组件集合；恢复后新增声明的序号必须从原最大值继续，不得复用；已撤回声明不得复活。
11. Restore 不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot 且现有内容不变；Config 返回构造时的上限。

硬约束：顺序/原子，声明登记与撤回必须整体生效，并发登记同一组件时序号不得重复，组件结论只能由完整声明集合得出；快照/恢复，活动声明、撤回标记与序号必须随快照往返；上限/预算，活动声明数达到 MaxStatements 后必须失败关闭，撤回后才能继续登记；确定性，同一组合法声明在任何登记顺序下都必须得到相同结论。

请交回同一组件在冲突声明下的结论、撤回最高优先级声明后的回落结论，以及恢复快照后继续登记得到的序号。

## 运行方式

```bash
go test ./...
```
