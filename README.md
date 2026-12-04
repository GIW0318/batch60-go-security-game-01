# batch60-go-safety-sys-08

模块路径：`gsb/batch60-go-safety-sys-08`
包名：`task`
实现文件：`cgroup_freezer_state.go`
用例目录：`tests/`

## 题面

同一棵 cgroup 树里，父级已经显示为已冻结，子级却还有任务在运行；解冻请求发出后，任务上的冻结标记仍然保留；冻结与解冻几乎同时到达时，节点状态和任务标记对不上。这些现象让隔离边界和审计结论都不再可信，也无法判断某个任务是否真的停止了执行。需要在模块 `gsb/batch60-go-safety-sys-08` 的文件 `cgroup_freezer_state.go` 中实现包名 `task`、核心类型 `CgroupFreezerState` 的冻结状态机：cgroup 树、任务挂载、冻结请求、任务确认、解冻与快照恢复。

公开接口：NewCgroupFreezerState(cfg FreezerConfig) *CgroupFreezerState；Config() FreezerConfig；CreateCgroup(path, parent string) error；RemoveCgroup(path string) error；AttachTask(cgroupPath, taskID string) error；DetachTask(taskID string) error；Freeze(path string) error；FreezeTask(taskID string) error；Thaw(path string) error；State(path string) (CgroupInfo, error)；TaskState(taskID string) (TaskInfo, error)；Stats() FreezerStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 构造时自动建立根 cgroup "/"，根计入 MaxCgroups；路径必须是以斜杠开头、没有空段、没有点段的绝对路径，父子关系必须与路径一致；路径或父子关系非法返回 ErrInvalidRequest；重复创建返回 ErrCgroupExists，父级不存在返回 ErrCgroupNotFound。
2. 任务标识必须非空且全局唯一；同一任务重复挂到同一 cgroup 视为成功，挂到其他 cgroup 返回 ErrTaskExists；任务总数超过 MaxTasks 返回 ErrTaskBudget；只有已解冻的 cgroup 能接收任务。
3. DetachTask 只能移除未冻结任务；任务不存在返回 ErrTaskNotFound；任务所在 cgroup 处于冻结中或已冻结时返回 ErrInvalidState，不能靠迁移任务破坏冻结。
4. RemoveCgroup 先看状态再看内容：根返回 ErrRootCgroup，未知路径返回 ErrCgroupNotFound，冻结中或已冻结返回 ErrInvalidState，仍有子级或任务返回 ErrCgroupNotEmpty。
5. Freeze 只接受已解冻且没有冻结祖先的 cgroup；请求把该 cgroup 及后代中已解冻的节点置为冻结中，不会直接置为已冻结；重复请求返回 ErrInvalidState。
6. 子树内没有任何任务时 Freeze 返回 ErrNoTasks 且不改变任何状态；超过 MaxCgroups 返回 ErrCgroupBudget，超过 MaxTasks 返回 ErrTaskBudget。
7. FreezeTask 只在该任务位于冻结中的子树内生效；重复确认同一任务视为成功且不重复计数；任务不存在返回 ErrTaskNotFound，所在子树无冻结请求返回 ErrInvalidState。
8. 一个 cgroup 只有在它自己和全部后代的任务都已冻结后才能从冻结中变为已冻结；子级仍有未冻结任务时，父级必须停留在冻结中，不得提前报告已冻结。
9. Thaw 作用于整棵子树：冻结中或已冻结的节点全部回到已解冻，子树内任务全部清除冻结标记；已解冻且无冻结节点时是成功的空操作；冻结与解冻并发时只能留下一个终态。
10. 只要存在冻结中或已冻结的祖先，对后代的 Thaw 返回 ErrAncestorFrozen；解冻不得从中间层绕过祖先直接生效。
11. State 返回路径、父级、状态与直属任务数；TaskState 返回任务归属与冻结标记；Stats 分别返回各状态 cgroup 数、任务数、冻结任务数与完成状态迁移的请求次数。
12. 快照保留 cgroup 树、每个节点的状态、任务归属、冻结标记与请求计数；恢复后冻结中的节点不得提前变成已冻结，也不得把已冻结节点降为已解冻；空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有内容不变。

硬约束：同一 cgroup 上的并发 FreezeTask 只能推进一次状态，其余调用必须看到同一终态（并发/原子）；冻结、解冻与任务挂载必须在同一个锁步内完成，不能出现父级已冻结而子级仍可挂任务（并发/原子）；节点状态、任务标记与请求计数必须随快照往返，恢复后不得跳过中间态（快照/恢复）；cgroup 数与任务数都有硬上限，超限失败关闭（上限/预算）；节点状态只能按已解冻、冻结中、已冻结的顺序推进（确定性/顺序）。

请交回父级在子级仍有未冻结任务时的状态、一次完整解冻后子树内任务标记为未冻结的数量，以及恢复快照后再确认任务时的状态迁移结果。

## 运行方式

```bash
go test ./...
```
