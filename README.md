# batch60-go-game-dev-09

模块路径：`gsb/batch60-go-game-dev-09`
包名：`task`
实现文件：`achievement_progress_merger.go`
用例目录：`tests/`

## 题面

成就进度从多个战斗分片合并时，同一个进度事件被重复上报，成就进度增加了两次；较旧的事件在较新事件之后到达，把已经累计的进度覆盖回较小值；从快照恢复后，最后合并序号丢失，旧事件又被当作新事件接受。需要在模块 `gsb/batch60-go-game-dev-09` 的文件 `achievement_progress_merger.go` 中实现包名 `task`、核心类型 `AchievementProgressMerger` 的成就进度合并器，按成就保存目标值、最后合并序号、累计进度与解锁状态。

公开接口：
NewAchievementProgressMerger(cfg MergerConfig) *AchievementProgressMerger
Config() MergerConfig
SetNow(now time.Time)
DefineAchievement(def AchievementDef) error
Merge(event MergeEvent) (AchievementState, error)
MergeBatch(events []MergeEvent) ([]AchievementState, error)
State(achievementID string) (AchievementState, error)
Unlocked() []AchievementState
Stats() MergerStats
Snapshot() ([]byte, error)
Restore(data []byte) error

需要落地的行为：
1. 成就标识非空、目标值为正、奖励经验非负；重复定义返回 ErrAchievementExists，其余非法输入返回 ErrInvalidRequest。
2. MaxAchievements 为正时是硬上限，超过返回 ErrLimitExceeded；非正表示不限制。
3. Merge 要求事件标识、成就标识非空，序号至少为一，增量必须为正，否则返回 ErrInvalidRequest；未知成就返回 ErrAchievementUnknown。
4. 只有序号严格大于该成就最后合并序号的事件才能增加进度；序号等于或小于最后序号的事件视为过期，返回 ErrStaleEvent，进度与最后序号都不改变，过期计数加一。
5. 合并时进度按目标值封顶，超过目标的增量丢弃；成功合并后最后序号更新为该事件序号，累计合并数加一。
6. 进度首次达到目标值时成就解锁，解锁时刻取模块时钟；已解锁成就继续接受更高序号事件，但进度保持目标值。
7. Merge 返回合并后的状态副本；State 返回指定成就状态，未知成就返回 ErrAchievementUnknown。
8. MergeBatch 先校验整批事件；任一事件非法返回 ErrInvalidRequest，引用未知成就返回 ErrAchievementUnknown，且已有效事件也不得写入；全部合法时按传入顺序合并。
9. MergeBatch 中同一成就的多个事件按顺序处理，最终返回涉及成就的状态列表，按成就标识升序排列且每个成就只出现一次。
10. Unlocked 按成就标识升序返回全部已解锁成就的状态副本。
11. Stats 返回成就数、已解锁数、累计合并事件数与累计过期事件数。
12. Snapshot 保留成就定义、进度、最后序号、累计合并数、解锁时刻与模块时钟；Restore 拒绝空载荷或损坏载荷并返回 ErrBadSnapshot，现有状态不变；恢复后过期事件仍必须被拒绝；恢复后继续合并时，新事件的序号必须仍大于恢复的最后序号。

硬约束：同一成就的并发合并必须串行结算，序号推进与进度增加在同一临界区内完成（并发/原子）；整批合并要么全部生效要么全部不生效（原子）；最后序号、进度与解锁状态必须随快照往返，恢复后不得让旧事件重新增加进度（快照/恢复）；解锁时刻固定为首次达到目标值的模块时钟，不得随后续合并改变；成就总数有硬上限，超限失败关闭（上限/预算）。

请交回一次重复事件与一次过期事件前后的进度和最后序号、一批含未知成就的合并请求前后各成就进度对照，以及快照恢复后继续合并的序号结论。

## 运行方式

```bash
go test ./...
```
