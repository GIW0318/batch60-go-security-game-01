# batch60-go-game-av-01

模块路径：`gsb/batch60-go-game-av-01`
包名：`task`
实现文件：`subtitle_cue_resolver.go`
用例目录：`tests/`

## 题面

字幕时间轴在两条字幕重叠时给出了错误的一条：同一时刻同时显示两条字幕，优先级低的那条覆盖了优先级高的那条；向前跳转后，已经结束的字幕仍然停留在画面上；快照恢复后当前时刻回到起点，已过期字幕重新变成可显示。需要在模块 `gsb/batch60-go-game-av-01` 的文件 `subtitle_cue_resolver.go` 中实现包名 `task`、核心类型 `SubtitleCueResolver` 的字幕时间轴裁决器，负责字幕登记、优先级调整、时间推进、跳转、当前结果查询与快照恢复。

公开接口：NewSubtitleCueResolver(cfg ResolverConfig) (*SubtitleCueResolver, error)；Config() ResolverConfig；AddCue(cueID string, startTick, endTick int64, priority int, text string) error；RemoveCue(cueID string) error；SetPriority(cueID string, priority int) error；AdvanceTo(tick int64) (DisplayResult, error)；JumpTo(tick int64) (DisplayResult, error)；Current() (DisplayResult, bool)；CurrentTick() int64；Cue(cueID string) (CueView, bool)；Cues() []CueView；Stats() ResolverStats；Reset()；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. ResolverConfig 的 MaxCues 必须为正，否则返回 ErrInvalidConfig；字幕标识与文本不能为空，起始时刻不能为负，结束时刻必须严格大于起始时刻，优先级不能为负，否则返回 ErrInvalidCue。
2. 重复字幕标识返回 ErrCueExists；字幕总数超过 MaxCues 返回 ErrCueBudget 且不登记；新字幕状态为已排期。
3. RemoveCue 删除字幕及其状态，未知标识返回 ErrCueNotFound；SetPriority 只接受非负优先级，未知标识返回 ErrCueNotFound，负值返回 ErrInvalidCue。
4. AdvanceTo 的时刻必须严格大于当前时刻，否则返回 ErrTickOrder，当前时刻、当前结果与状态都不变；首次推进可以落在任意非负时刻。
5. JumpTo 允许跳到任意非负时刻，包括向前与向后；负数返回 ErrTickOrder；跳转必须重新计算当前结果，不得沿用跳转前的结果。
6. 每次推进或跳转先把结束时刻不晚于当前时刻的字幕置为已过期；已过期字幕不得复活，也不得再参与显示选择。
7. 显示选择只考虑起始时刻不晚于当前时刻且当前时刻小于结束时刻的字幕；优先级最高者被选中，优先级相同取起始时刻更早者，仍然相同取字幕标识更小者。
8. 同一时刻最多给出一条显示结果；没有候选字幕时可见标记为假；被选中的字幕若尚未显示过则转为显示中，显示中表示至少被选中过一次且尚未过期。
9. 当前结果必须保留时刻、字幕标识、文本与可见标记；Current 在没有成功推进或跳转前返回 false；CurrentTick 在初始状态返回负一。
10. Cues 按起始时刻升序、相同时按标识升序返回稳定副本；统计给出字幕总数、已排期、显示中、已过期数量以及推进与跳转次数；Reset 清空字幕、当前时刻、当前结果与统计，时刻回到负一。
11. 快照必须保留全部字幕、优先级、状态、字幕上限、当前时刻、当前结果与统计；恢复后时间必须从原值继续，已过期字幕不得因恢复而重新可显示，下一次推进不得接受快照之前的时刻。
12. 空载荷或无法识别的快照返回 ErrBadSnapshot 且时间轴不变；并发推进同一时刻只能有一个成功，其余返回 ErrTickOrder，显示结果与统计不得重复累加。

硬约束：同一时刻只取优先级最高的一条字幕，优先级、起始时刻与标识的裁决顺序固定，重复推进与并发推进不得漂移（顺序/确定性）；当前时刻、字幕状态、当前结果与统计必须随快照完整往返，恢复后不得回退（快照/恢复）；字幕总数受上限约束，超限失败关闭（上限/预算）；时间推进与跳转必须原子，只能有一个结果生效（并发/原子）。

请交回完全重叠字幕的裁决结果、跳转越过结束时刻后的可见性，以及恢复前后当前时刻与字幕状态的对照。

## 运行方式

```bash
go test ./...
```
