# batch60-go-game-render-08

模块路径：`gsb/batch60-go-game-render-08`
包名：`task`
实现文件：`command_buffer_recycler.go`
用例目录：`tests/`

## 题面

命令缓冲在一个帧内被提前复用：缓冲还在录制阶段就被下一次申请拿走，提交尚未完成的缓冲又被回收给别的录制者；帧栅栏没有推进时回收依然成功，快照恢复后缓冲代号与栅栏回退，旧引用还能继续提交。需要在模块 `gsb/batch60-go-game-render-08` 的文件 `command_buffer_recycler.go` 中实现包名 `task`、核心类型 `CommandBufferRecycler` 的命令缓冲回收器，负责帧推进、缓冲申请、提交、回收、栅栏推进、状态查询与快照恢复。

公开接口：NewCommandBufferRecycler(cfg RecyclerConfig) (*CommandBufferRecycler, error)；Config() RecyclerConfig；BeginFrame(frameID int64) error；Acquire(owner string) (BufferLease, error)；Submit(lease BufferLease) error；Release(lease BufferLease) error；Fence(frameID int64) (int, error)；Buffer(lease BufferLease) (CommandBuffer, bool)；Buffers() []CommandBuffer；CurrentFrame() int64；LastFenced() int64；Stats() RecyclerStats；Reset()；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. RecyclerConfig 的 BufferBudget 必须为正，否则返回 ErrInvalidConfig。
2. BeginFrame 的帧号必须为正且严格大于当前帧，否则返回 ErrFrameOrder；上一帧仍有录制中的缓冲时返回 ErrFrameBusy，当前帧不变。
3. Acquire 必须已有活动帧且归属者标识非空，否则分别返回 ErrNoActiveFrame 与 ErrInvalidRequest；优先复用代号最小的已回收缓冲，没有可复用缓冲且未达上限时分配新缓冲，达到上限返回 ErrBufferBudget。
4. 缓冲代号按分配顺序稳定生成，首次为 cb-1；每次复用保持代号不变并把租约版本加一，租约同时携带代号与版本，旧版本的租约不得再操作同一缓冲。
5. Submit 只接受录制中的缓冲，未知代号返回 ErrBufferNotFound，版本不符返回 ErrStaleLease，状态不符返回 ErrBufferState；提交后状态为已提交。
6. Fence 的帧号必须落在一到当前帧之间且严格大于上次栅栏帧，否则返回 ErrFrameOrder；成功推进返回本帧之后可以回收的已提交缓冲数量。
7. Release 只接受已提交缓冲，版本不符返回 ErrStaleLease，缓冲所属帧尚未越过栅栏返回 ErrFencePending，状态不符返回 ErrBufferState；回收后状态为已回收并清空归属者。
8. 录制中的缓冲不得被再次申请，必须等提交并越过栅栏、完成回收后才能重新出现；已回收缓冲的旧租约不得再提交或回收。
9. Buffers 按缓冲代号升序返回全部缓冲的稳定副本，包含当前状态、所属帧、归属者与代号版本；Buffer 对未知或过期租约返回 false。
10. 统计给出缓冲总数、录制中、已提交、已回收数量，以及成功推进的帧数与栅栏数；CurrentFrame 与 LastFenced 在未推进时返回零；Reset 清空帧、栅栏、缓冲与统计并从 cb-1 重新分配。
11. 快照必须保留当前帧、上次栅栏帧、全部缓冲状态、代号版本、缓冲预算与统计；恢复后下一次 BeginFrame 必须使用更大的帧号，下一次分配的新代号不得与恢复前重复。
12. 空载荷或无法识别的快照返回 ErrBadSnapshot 且现有缓冲不变；并发申请必须原子地守住预算，并发提交同一租约只能有一个成功，其余返回状态错误。

硬约束：缓冲状态只允许从录制中到已提交再到已回收，未提交不得复用，未越栅栏不得回收（顺序/确定性）；当前帧、栅栏帧、缓冲状态与代号版本必须随快照完整往返，恢复后不得回退（快照/恢复）；缓冲总数受预算约束，超限失败关闭（上限/预算）；并发申请与提交必须原子，租约版本只能有一个生效（并发/原子）。

请交回未提交缓冲再次申请时的结论、回收后旧租约提交的拒绝结果，以及恢复前后帧号与缓冲代号的对照。

## 运行方式

```bash
go test ./...
```
