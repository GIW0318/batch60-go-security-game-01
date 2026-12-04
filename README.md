# batch60-go-safety-sys-01

模块路径：`gsb/batch60-go-safety-sys-01`
包名：`task`
实现文件：`seccomp_inheritance_guard.go`
用例目录：`tests/`

## 题面

子进程 exec 之后可以把父进程安装的隔离策略换成一个更宽松的版本，先前被拒绝的系统调用重新可用；多级继承时，有效集合取决于过滤器挂载的先后，而不是所有过滤器允许集合的交集；同一子进程被并发创建时还出现了两个实例。需要在模块 `gsb/batch60-go-safety-sys-01` 的文件 `seccomp_inheritance_guard.go` 中实现包名 `task`、核心类型 `SeccompInheritanceGuard` 的过滤器继承：进程创建、过滤器安装、fork 继承、exec 收紧、有效集合查询与进程清除。

公开接口：NewSeccompInheritanceGuard(cfg SeccompConfig) *SeccompInheritanceGuard；Config() SeccompConfig；CreateProcess(processID, image string) error；Install(processID, filterID string, allowed []string) error；Fork(parentID, childID string) error；Exec(processID, image, addFilterID string, allowed []string) error；Allowed(processID, syscallName string) (bool, error)；FilterChain(processID string) ([]FilterView, error)；Process(processID string) (ProcessView, bool)；Kill(processID string) error；Stats() SeccompStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. CreateProcess 要求进程标识与镜像名非空；重复进程返回 ErrProcessExists；进程数超过 MaxProcesses 返回 ErrProcessBudget，非正上限表示不限制；新进程不带任何过滤器。
2. Install 要求进程已存在；过滤器标识非空；权限清单中的每个系统调用名非空，入库前去空白、转小写、去重并排序；完全相同的过滤器定义可重复使用。
3. 同一过滤器标识若以不同允许集合再次出现，返回 ErrFilterExists；同一过滤器挂到同一进程视为成功；每个进程的过滤器数超过 MaxFiltersPerProcess 返回 ErrFilterBudget，非正上限表示不限制。
4. Fork 要求父进程存在、子进程标识非空且不存在；子进程复制父进程镜像与完整过滤器链，执行代数为 0；未知父进程返回 ErrProcessNotFound，重复子进程返回 ErrProcessExists。
5. Exec 要求进程存在、镜像名非空；附加过滤器标识为空时允许清单也必须为空，否则返回 ErrInvalidRequest；附加过滤器标识非空时按安装规则登记并挂载，执行代数加一。
6. 一个进程的有效允许集合是所有链上过滤器允许集合的交集；没有任何过滤器时不限制系统调用；某个过滤器的允许集合为空时，该进程拒绝全部系统调用。
7. Exec 只能附加允许集合为当前有效集合子集的过滤器；会放宽有效集合的附加请求返回 ErrFilterRelaxed，放宽拒绝计数加一，镜像、代数与过滤器链都保持不变。
8. 多级继承与多次 exec 的有效集合始终取交集，与过滤器挂载先后、父链复制顺序无关；不得使用并集、最后写入覆盖或按最近一次 exec 重置。
9. Allowed 查询有效集合，未知进程返回 ErrProcessNotFound，空白系统调用名返回 ErrInvalidRequest；过滤器链不改变已查过的结论。
10. FilterChain 按从旧到新返回过滤器视图，允许清单为副本；Process 返回镜像、执行代数与过滤器数；未知进程在 FilterChain 返回 ErrProcessNotFound。
11. Kill 删除进程及其全部后代，Kills 累加实际删除的进程数；未知进程返回 ErrProcessNotFound。
12. Stats 返回当前进程数、全局过滤器定义数、fork 次数、exec 次数、删除进程数与放宽拒绝数；快照保留过滤器定义、进程树与父子关系、镜像、执行代数与累计计数；恢复空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有状态不变；并发创建同一子进程只能成功一次。

硬约束：fork、exec 与 kill 必须原子，任何被拒绝的 exec 都不得留下半个过滤器或半个镜像切换（并发/原子）；过滤器定义、进程树、执行代数与计数必须随快照往返，恢复后父子关系与有效集合不得改变（快照/恢复）；每个进程的过滤器数量与进程总数都有硬上限（上限/预算）；有效集合只取交集，继承后不得放宽（失败关闭/顺序）。

请交回 exec 前后同一系统调用的允许结论、多级继承后的有效集合，以及同一子进程并发创建时的成功计数。

## 运行方式

```bash
go test ./...
```
