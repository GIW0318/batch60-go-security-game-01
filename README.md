# batch60-go-safety-sys-02

模块路径：`gsb/batch60-go-safety-sys-02`
包名：`task`
实现文件：`capability_bounding_ledger.go`
用例目录：`tests/`

## 题面

一次 exec 后，先前已经从权限边界集丢弃的能力又出现在有效集合里；创建时环境给出的能力超出初始边界，仍然被直接授予；并发丢弃同一能力时累计丢弃数被加了多次。需要在模块 `gsb/batch60-go-safety-sys-02` 的文件 `capability_bounding_ledger.go` 中实现包名 `task`、核心类型 `CapabilityBoundingLedger` 的能力边界记录：已知集合固定、进程创建与隔离、单调丢弃、exec 重算、有效集合查询与进程清除。

公开接口：NewCapabilityBoundingLedger(cfg CapabilityConfig) *CapabilityBoundingLedger；Config() CapabilityConfig；SetKnown(names []string) error；Known() []string；CreateProcess(processID, image string, environment, initialBounding []string) error；Drop(processID, capability string) error；DropAll(processID string) (int, error)；Exec(processID, image string, requested []string) (ExecResult, error)；Bounding(processID string) ([]string, error)；Effective(processID string) ([]string, error)；Has(processID, capability string) (bool, error)；Kill(processID string) error；Stats() CapabilityStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. SetKnown 只能调用一次；名称去空白、转小写、去重并排序；空清单或空白名称返回 ErrInvalidRequest；再次调用返回 ErrKnownLocked；Known 返回排序后的副本。
2. CreateProcess 要求进程标识与镜像名非空；重复进程返回 ErrProcessExists；进程数超过 MaxProcesses 返回 ErrProcessBudget，非正上限表示不限制。
3. environment 与 initialBounding 中的能力都必须属于已知集合，否则返回 ErrUnknownCapability；initialBounding 为空表示完整已知集合，两者都要去重并排序。
4. 有效集合等于 environment 与当前边界集的交集；environment 中不在初始边界内的能力不授予也不报错，只累计到抑制计数。
5. Drop 把能力从边界集和有效集合中同时移除；重复 Drop 同一能力视为成功但不累计；未知进程返回 ErrProcessNotFound，未知能力返回 ErrUnknownCapability。
6. DropAll 移除边界集全部能力并返回本次新增丢弃数，再次调用返回 0；执行后有效集合为空。
7. Exec 要求进程存在、镜像名非空、请求能力属于已知集合；请求能力若已被丢弃返回 ErrCapabilityDropped，拒绝计数加一且镜像、边界集与有效集合都不变；丢弃结果不得因 exec 恢复。
8. Exec 的授予集合等于请求集合与边界集、environment 的交集；请求中仍在边界集但不在 environment 的能力不授予，列入抑制清单并累计；有效集合整体替换为授予集合，执行次数加一，镜像更新。
9. 请求集合为空时有效集合清空，边界集保持不变；重复请求先去重再计算授予与抑制。
10. Bounding 与 Effective 返回排序后的副本，调用方改写返回值不得影响内部状态；Has 查询有效集合，未知进程或未知能力返回错误。
11. Kill 删除进程及其能力状态，未知进程返回 ErrProcessNotFound；Stats 返回当前进程数与累计丢弃数、执行数、拒绝数与抑制数。
12. 快照保留已知集合、进程、边界集、有效集合、镜像与累计计数；恢复空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有状态不变；并发丢弃同一能力只能累计一次。

硬约束：边界集只能收缩，exec 不得恢复已丢弃能力，请求已丢弃能力必须失败关闭（单调/失败关闭）；并发 Drop、Exec、Kill 与快照必须原子，有效集合不得同时包含已丢弃能力（并发/原子）；已知集合、进程状态、边界集、有效集合与计数必须随快照往返，恢复后不得重新授予已丢弃能力（快照/恢复）；进程数量有硬上限（上限/预算）。

请交回 exec 前后丢弃能力的归属、环境能力与初始边界冲突时的有效集合，以及并发丢弃同一能力后的累计计数。

## 运行方式

```bash
go test ./...
```
