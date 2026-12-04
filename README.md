# batch60-go-game-av-05

模块路径：`gsb/batch60-go-game-av-05`
包名：`task`
实现文件：`frame_reorder_guard.go`
用例目录：`tests/`

## 题面

解码器按到达顺序交付帧时，后到的 B 帧被提前送显，画面出现一帧倒序；网络抖动又让同一显示序号重复到达，播放位置在两者之间来回；缓冲很快被填满后，新到的帧被直接丢掉，计数里却看不出丢弃发生在哪一步。需要在模块 `gsb/batch60-go-game-av-05` 的文件 `frame_reorder_guard.go` 中实现包 `task` 与核心类型 `FrameReorderGuard`，按显示序号缓冲与输出帧，控制待处理上限，并拒绝过期与超上限的帧。

公开接口：NewFrameReorderGuard(cfg ReorderConfig) *FrameReorderGuard；Config() ReorderConfig；Receive(seq int64, payload string) (ReceiveResult, error)；Next() (ReorderFrame, bool)；Expected() int64；Pending() int；SkipTo(seq int64) (SkipReport, error)；Reset() error；Stats() ReorderStats；BufferedSeqs() []int64；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 显示序号不得为负，载荷不得为空；非法输入返回 ErrInvalidRequest，不改变缓冲，也不增加接收计数。
2. 序号小于当前期望值的帧属于过期帧，返回 ErrFrameStale 并计入过期计数，不进入缓冲；即使内容与已交付帧相同也按过期处理。
3. 缓冲中的帧按显示序号保存；同一序号重复到达时只保留第一次的内容，重复不覆盖原内容，也不占用第二个槽位、不改变待处理数量。
4. Window 必须为正，否则任何接收返回 ErrInvalidRequest；待处理数量达到 Window 上限时，新序号无法进入缓冲并返回 ErrWindowFull；窗口按缓冲条目计数，交付一帧后立即腾出名额。
5. Next 只在当前期望序号已缓冲时输出该帧并把期望值加一；期望序号缺失时不得输出更大序号的帧，输出顺序必须严格等于期望序号递增。
6. SkipTo 把期望值之前尚未到达的序号声明为丢失，丢弃缓冲中落在该区间的帧，返回丢弃数与声明丢失数；目标序号小于当前期望值返回 ErrInvalidRequest，等于当前期望值视为成功空操作。
7. 声明丢失后，期望值提升到目标序号，之前被跳过的序号不再被允许重新进入缓冲；目标序号可以立即接收并输出。
8. Reset 清空缓冲、期望值归零并重置本段计数；之后从序号零重新开始接收，复位本身不报错。
9. Stats 返回接收数、缓冲数、交付数、丢弃数、声明丢失数、过期数与重复数；声明丢失数只统计从未缓冲的序号，丢弃数只统计已缓冲后被丢弃的条目，除复位外计数只增不减。
10. BufferedSeqs 按升序返回当前缓冲中的显示序号，不暴露内部存储，重复序号只出现一次；Expected 返回当前期望序号。
11. 快照保留期望值、缓冲内容与计数；恢复后继续接收与输出得到的帧序列与未中断时一致，且不包含临时通道或外部设备状态；空载荷或不可识别载荷返回 ErrBadSnapshot 且现有状态不变。
12. 并发接收不同序号必须全部原子落入缓冲，待处理数量与接收计数一致；同一序号并发接收只能落一份，并发的 Next 只能交付一次同一帧，接收与输出交错也不得看到半更新缓冲。

硬约束：顺序/预算，交付严格按显示序号推进且待处理受 Window 限制，缺失序号不能被后来的序号绕开；快照/恢复，期望值、缓冲与计数必须往返一致，恢复后不能重复交付；原子性，并发接收与输出不得看到半更新的缓冲。

请交回乱序到达后按显示序号输出的前三个帧、缓冲达到上限时的拒绝计数，以及快照恢复后继续输出得到的序号序列。

## 运行方式

```bash
go test ./...
```
