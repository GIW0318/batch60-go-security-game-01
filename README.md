# batch60-go-safety-auth-04

模块路径：`gsb/batch60-go-safety-auth-04`
包名：`task`
实现文件：`scim_bulk_sequencer.go`
用例目录：`tests/`

## 题面

成组身份变更在中间一步失败后留下了半完成结果：前面的资源已经写入，后面的依赖操作却被拒绝，重复提交同一组操作还会把同一个标识再应用一次。需要在模块 `gsb/batch60-go-safety-auth-04` 的文件 `scim_bulk_sequencer.go` 中实现包名 `task`、核心类型 `ScimBulkSequencer` 的成组操作排序器，负责计划校验、依赖排序、按序应用、整体拒绝与权限审计记录的稳定落点，排序器必须让一次成组提交要么全部落地，要么完全不留痕迹。

公开接口：NewScimBulkSequencer(cfg ScimBulkConfig) *ScimBulkSequencer；Config() ScimBulkConfig；SetNow(now time.Time)；Submit(planID string, ops []BulkOperation) (BulkPlan, error)；Execute(planID string) (BulkPlan, error)；Plan(planID string) (BulkPlan, bool)；Resource(path string) (BulkResource, bool)；Resources() []BulkResource；Stats() ScimBulkStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. Submit 要求计划标识非空、操作数至少 1 且不超过 MaxOpsPerPlan，否则返回 ErrInvalidRequest 或 ErrPlanTooLarge；重复计划标识返回 ErrPlanExists，计划标识去除空白后不得为空。
2. 每个操作必须有非空 BulkID、POST/PUT/PATCH/DELETE 之一的方法和非空路径，否则返回 ErrInvalidRequest。
3. DependsOn 只能引用同一计划中位于当前操作之前的 BulkID；前向、未知或自引用返回 ErrDependencyOrder，依赖列表本身不得包含空标识。
4. 同一计划内 BulkID 重复返回 ErrDuplicateBulkID，整个计划不写入。
5. Submit 成功只保存 pending 计划与版本 1，不改变任何资源，计划记录创建时刻与初始版本。
6. Execute 未知计划返回 ErrPlanUnknown；已 applied 或 rejected 的计划返回 ErrPlanExecuted。
7. 执行严格按操作顺序：POST 要求路径不存在，PUT/PATCH/DELETE 要求路径存在；任一操作失败时整个计划转为 rejected，此前已应用的资源必须回滚，全部结果标为 rejected，并返回 ErrOperationFailed；回滚必须恢复资源值、版本与更新时刻，不能只删除新建路径。
8. 全部操作成功时计划转为 applied，逐个结果给出 applied 与当前资源版本，POST 的结果版本为 1，PUT 与 PATCH 在旧版本上加一，DELETE 记为删除前的版本，资源值与版本按操作顺序推进，结果顺序与操作顺序一致。
9. 已由更早成功计划应用过的 BulkID，出现在新计划中时整个计划在 Submit 阶段返回 ErrBulkIDReused，不得部分生效。
10. Resource 返回资源副本，Resources 按路径升序返回全部资源；未知路径返回 false；Stats 返回计划数、pending/applied/rejected 数、资源数与已应用操作数；资源副本被调用方修改后不得影响下一次读取。
11. 快照必须保留计划、结果、资源版本与已应用标识集合；恢复后 applied 计划仍不可再次执行，pending 计划可以继续执行，空载荷或无法识别的载荷返回 ErrBadSnapshot 且状态不变，恢复后下一次成功执行的版本必须从原值继续递增。
12. 同一计划的并发 Execute 只能有一次成功，同一计划标识的并发 Submit 只能写入一次，其余尝试返回 ErrPlanExecuted 或 ErrPlanExists，且这些失败尝试不得改变资源。

硬约束：同一计划的操作必须按依赖顺序原子应用，任一失败不得留下半完成资源（顺序/原子）；已执行计划与已应用 BulkID 不得重复生效（幂等/顺序）；资源版本随操作单调推进，整体拒绝不得跳号（确定性）；计划大小受 MaxOpsPerPlan 限制，超限失败关闭（上限/预算）。

请交回依赖操作的执行顺序、计划被整体拒绝时的资源对照，以及重复提交的幂等结论。

## 运行方式

```bash
go test ./...
```
