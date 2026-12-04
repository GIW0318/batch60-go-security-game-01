# batch60-go-game-render-01

模块路径：`gsb/batch60-go-game-render-01`
包名：`task`
实现文件：`render_graph_scheduler.go`
用例目录：`tests/`

## 题面

渲染图在同一帧内先执行了依赖尚未完成的通道，输出图像出现整块缺失；把某个可选通道关掉后，它下游的通道一直停在待执行，整帧再也跑不完；从快照恢复后，已经执行过的通道又回到待执行，同一帧的通道被重复执行。需要在模块 `gsb/batch60-go-game-render-01` 的文件 `render_graph_scheduler.go` 中实现包名 `task`、核心类型 `RenderGraphScheduler` 的渲染图调度器，按通道保存依赖、可选标记、执行状态与帧号，并支持快照恢复。

公开接口：NewRenderGraphScheduler(cfg GraphConfig) *RenderGraphScheduler；Config() GraphConfig；SetFrame(frame int64) error；RegisterPass(spec PassSpec) error；Validate() error；Plan() ([]string, error)；State(passID string) (PassState, error)；RunPass(passID string) error；SkipPass(passID string) error；Execute() ([]string, error)；Stats() GraphStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 通道标识必须非空；依赖列表元素必须非空且不得重复，也不得等于通道自身；重复登记返回 ErrPassExists，其余非法输入返回 ErrInvalidRequest。
2. 登记允许依赖尚未登记的通道；Validate 在依赖未登记时返回 ErrPassUnknown，依赖图有环时返回 ErrDependencyCycle；MaxPasses 为正时是通道总数硬上限，超过返回 ErrLimitExceeded。
3. Plan 返回确定的执行顺序：每个通道都排在其全部依赖之后；同一时刻可以执行的通道按登记顺序排列；依赖未登记或存在环时不返回顺序，只返回对应错误。
4. 通道状态从待执行开始；全部依赖都已执行或已跳过时进入就绪；RunPass 只接受就绪通道，否则返回 ErrPassNotReady。
5. RunPass 成功后通道进入已执行，并记录当前帧号；对已执行或已跳过的通道再次执行返回 ErrPassState；未知通道返回 ErrPassUnknown。
6. SkipPass 只接受可选通道，非可选通道返回 ErrNotOptional；通道必须处于就绪，否则 ErrPassNotReady；跳过后通道进入已跳过，视为其依赖已经满足。
7. Execute 按 Plan 顺序执行当前帧所有未跳过的通道，返回实际执行顺序；只要有一个未跳过的通道已经处于已执行，Execute 返回 ErrPassState 且不执行任何通道，已执行集合保持不变。
8. 已跳过的可选通道不会被 Execute 重新执行；跳过只影响该通道自身，依赖它的下游仍按依赖满足处理，不得因为上游可选通道被跳过而停在待执行。
9. SetFrame 只接受严格大于当前帧的值，回退或相同返回 ErrFrameOrder；切到新帧后全部通道回到待执行，帧号随状态一起记录。
10. State 返回通道状态副本，未知通道返回 ErrPassUnknown；Stats 返回通道数、待执行数、就绪数、已执行数与已跳过数。
11. Plan 的顺序只由依赖关系和登记顺序决定，不依赖遍历顺序；同一依赖图在任何调用顺序下都必须得到相同顺序。
12. Snapshot 保留通道定义、可选标记、状态、帧号与跳过记录；Restore 拒绝空载荷或损坏载荷并返回 ErrBadSnapshot，现有状态保持不变；恢复后 SetFrame 的新帧号必须仍大于恢复的帧号。

硬约束：同一通道在同一帧内只能执行一次，Execute 的前置检查与状态写入必须原子完成（并发/原子）；通道状态、帧号与跳过记录必须随快照往返，恢复后不得重复执行已完成的通道（快照/恢复）；执行顺序严格受依赖拓扑约束，可选通道跳过不得破坏下游依赖（顺序/确定性）；通道总数有硬上限，超限失败关闭（上限/预算）。

请交回一次依赖未就绪时执行被拒绝的状态、一次可选通道跳过后其自身与下游的结论，以及快照恢复后帧号与执行集合的核对结果。

## 运行方式

```bash
go test ./...
```
