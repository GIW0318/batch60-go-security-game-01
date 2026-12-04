# batch60-go-safety-net-02

模块路径：`gsb/batch60-go-safety-net-02`
包名：`task`
实现文件：`qpack_blocked_guard.go`
用例目录：`tests/`

## 题面

动态表插入计数推进后，已经满足条件的流仍被记在阻塞名单里；某条流被取消后，它的阻塞名额没有归还，后续流被误判为超过上限；同一条流重复登记阻塞时占用了两个名额，真实并发度因此被低估，阻塞流之间也无法隔离；插入计数推进与流登记交错时，名单、名额和统计还会互相矛盾。需要在模块 `gsb/batch60-go-safety-net-02` 的文件 `qpack_blocked_guard.go` 中实现包名 `task`、核心类型 `QpackBlockedGuard` 在同一会话内对阻塞流的看护：插入计数推进、阻塞登记、取消释放、就绪流转以及快照恢复。

公开接口：NewQpackBlockedGuard(cfg QpackGuardConfig) *QpackBlockedGuard；Config() QpackGuardConfig；Advance(count uint64) error；Block(streamID, requiredInsertCount uint64) error；Release(streamID uint64) error；State(streamID uint64) (QpackStreamInfo, bool)；Blocked() []uint64；Ready() []uint64；Stats() QpackGuardStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 插入计数从 0 开始；Advance 只接受严格大于当前值的计数，相等或更小返回 ErrInsertCount，且不改变任何状态；插入计数只能向前推进，不能回退。
2. Block 要求流标识非零，否则返回 ErrInvalidStream；要求插入计数必须大于当前插入计数，否则返回 ErrNoBlockNeeded。
3. 新阻塞流进入已阻塞并占用一个名额；同一流以相同要求重复登记返回成功且不得重复占用名额，以不同要求登记返回 ErrStreamBlocked。
4. 已经就绪但尚未释放的流再次登记返回 ErrStreamBlocked；必须先 Release 才能重新登记该流。
5. 阻塞流数量受 MaxBlockedStreams 限制；达到上限时 Block 返回 ErrBlockedBudget，不写入且不改变名单；被拒绝的登记不得占用名额；非正上限表示不限。
6. Advance 把所有要求计数不大于新插入计数的阻塞流转为就绪，并立即释放它们占用的阻塞名额；其余流保持阻塞。
7. Release 对已阻塞或已就绪流都有效，移除跟踪并释放名额；未知流返回 ErrStreamNotFound；重复释放按未知流处理。
8. State 返回流的阻塞或就绪状态与要求计数；已释放流不再可查；State 对未来流返回 false；状态查询不得改变名单或名额占用。
9. Blocked 与 Ready 分别按流标识升序返回，同一流只能出现在一个名单中；Stats 报告插入计数、阻塞数、就绪数与累计释放数。
10. 快照保存上限、插入计数、累计释放数与全部阻塞/就绪流；恢复后名单、名额占用、统计必须一致，恢复后的阻塞流仍受上限约束，已释放流不得被重新计入名单。
11. Restore 拒绝空载荷、非 JSON、版本不符、重复流标识、非法状态、阻塞流要求已被满足或就绪流要求尚未满足的快照，返回 ErrBadSnapshot 且现有状态不变。

硬约束：插入计数只能单调增加；阻塞登记与释放必须原子，同一流不得占用两个名额；阻塞名额按上限失败关闭，就绪与释放必须立即归还名额；快照必须保留名额占用与插入计数，恢复后不得把已释放流重新计入；Blocked 与 Ready 的顺序必须确定，阻塞转就绪的过程不得遗漏或多算名额。

请交回超过阻塞上限时的拒绝计数、插入推进后转就绪的流清单，以及恢复快照后仍占用名额的阻塞流与当前插入计数。

## 运行方式

```bash
go test ./...
```
