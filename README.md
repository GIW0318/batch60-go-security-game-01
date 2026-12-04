# batch60-go-game-av-04

模块路径：`gsb/batch60-go-game-av-04`
包名：`task`
实现文件：`recording_segment_roller.go`
用例目录：`tests/`

## 题面

录制进程在一次异常退出后重启，重新建立索引时最后一个分段被重复提交，相邻两个分段覆盖了同一段帧区间，播放器在同一位置反复解码，时间轴向后跳；人工检查还发现有的分段边界落在非关键帧上，后续分段无法独立解码。需要在模块 `gsb/batch60-go-game-av-04` 的文件 `recording_segment_roller.go` 中实现包 `task` 与核心类型 `RecordingSegmentRoller`，管理录制的滚动分段，并保证分段只在关键帧边界封口、异常恢复后分段互不重叠。

公开接口：NewRecordingSegmentRoller(cfg RecordingConfig) *RecordingSegmentRoller；Config() RecordingConfig；StartSegment(startFrame int64, keyframe bool) (RecordingSegment, error)；AppendFrame(frameIndex int64, keyframe bool, bytes int64) error；BeginSeal(boundaryFrame int64) (RecordingSegment, error)；CommitSeal() (RecordingSegment, error)；Recover() (RecoveryReport, error)；ActiveSegment() (RecordingSegment, bool)；Segments() []RecordingSegment；SegmentByID(id uint64) (RecordingSegment, bool)；Stats() RecordingStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 分段只能从关键帧开始；起始帧为负返回 ErrInvalidRequest，keyframe 为 false 返回 ErrNotKeyframe，起始帧本身记为分段内第一个关键帧位置。
2. 同一时刻只允许一个未封口分段；已有打开或封口中的分段时再次开始返回 ErrSegmentOpen，不允许悄悄覆盖或回退已有分段。
3. 新分段起始帧必须大于上一个已封口分段的结束帧，否则返回 ErrSegmentOverlap；允许在结束帧之后留空档，结束帧仍是封口边界。
4. 追加帧的序号必须连续，首个追加帧等于起始帧加一，之后逐帧加一；不连续返回 ErrInvalidRequest，字节数为负同样拒绝，起始帧不计入追加帧数。
5. 没有活动分段时追加或封口返回 ErrNoActiveSegment；封口中的分段不能再追加帧，返回 ErrNotOpen；活动分段查询在封口中仍能返回当前分段。
6. 封口分两步：BeginSeal 记录边界帧并把状态置为封口中，边界帧必须等于当前最后帧；CommitSeal 把状态置为已封口并返回最终分段；封口中不能再开始新分段，必须提交或恢复。
7. 边界帧必须是已追加的关键帧；不在关键帧边界封口必须拒绝并保持分段打开，关键帧标记只能在追加当时记录，不能事后补记。
8. 封口提交后 Stats 的分段数、已封口数、帧数与字节数必须与分段记录一致，SegmentByID 能按编号取回；帧数与字节只按实际追加累计。
9. 恢复时，处于封口中的分段按已记录的边界提交为已封口；打开分段保持打开；分段编号必须继续递增，已封口分段不回退。
10. 恢复后若封口分段与后续分段覆盖同一帧区间，必须以不重叠为准修正边界，修正后的结束帧必须小于后续分段起始帧；修正不了的旧分段整段丢弃并计数。
11. 快照保留全部分段、下一编号与追加游标；恢复后继续追加与封口的结果与未中断时一致，下一次封口沿用递增编号；空载荷或不可识别载荷返回 ErrBadSnapshot 且现有状态不变。
12. 并发追加同一序号只能有一个成功，其余返回 ErrInvalidRequest；并发的封口与追加不得产生半提交分段，同一分段并发提交封口也只能有一个成功。

硬约束：原子/顺序，封口的两步与追加游标必须整体生效，提交前后的分段状态不能被其它操作看到中间态；快照/恢复，分段边界、编号与游标必须往返一致，恢复后不得重新发放已用编号；上限/预算，分段与帧计数必须与写入字节一致，不允许负数累计。

请交回一次关键帧封口后的分段边界与帧字节计数、异常退出恢复到已封口所需的步骤，以及恢复后新旧分段的边界关系。

## 运行方式

```bash
go test ./...
```
