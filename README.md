# batch60-go-game-dev-08

模块路径：`gsb/batch60-go-game-dev-08`
包名：`task`
实现文件：`quest_objective_ledger.go`
用例目录：`tests/`

## 题面

同一场战斗里同一个击杀事件被重复投递后，任务目标计数直接翻倍；后一个目标在前一个目标尚未完成时就被推进，任务提前显示为可交付；从快照恢复后，已经完成的目标又回到未完成，重复事件也重新被计入。需要在模块 `gsb/batch60-go-game-dev-08` 的文件 `quest_objective_ledger.go` 中实现包名 `task`、核心类型 `QuestObjectiveLedger` 的任务目标进度登记，按任务保存目标进度、事件去重记录、完成与领取状态，并支持快照恢复。

公开接口：
NewQuestObjectiveLedger(cfg LedgerConfig) *QuestObjectiveLedger
Config() LedgerConfig
SetNow(now time.Time)
RegisterQuest(spec QuestSpec) error
ApplyEvent(questID, objectiveID, eventID string, amount int) (QuestState, error)
Progress(questID string) (QuestState, error)
Claim(questID string) (int, error)
ResetQuest(questID string) error
Stats() LedgerStats
Snapshot() ([]byte, error)
Restore(data []byte) error

需要落地的行为：
1. 任务标识与目标标识都必须非空，目标至少一项，目标标识不得重复，目标值必须为正；重复登记同一任务返回 ErrQuestExists，其余非法输入返回 ErrInvalidRequest。
2. MaxObjectivesPerQuest 与 MaxTrackedQuests 为正时是硬上限，超过返回 ErrLimitExceeded；非正表示不限制。
3. ApplyEvent 要求任务与目标存在，未知任务返回 ErrQuestUnknown，未知目标返回 ErrObjectiveUnknown；事件标识为空或数量非正返回 ErrInvalidRequest。
4. 只有当前已解锁目标可以推进：排在前面的目标都达到目标值时才解锁下一个；否则返回 ErrObjectiveLocked，本次不改变任何进度，也不记录事件。
5. 同一任务内事件标识唯一；已经记录过的事件再次投递返回 ErrEventReplayed，进度与完成状态保持原样，累计接受事件数也不增加。
6. 单次事件推进量超过剩余目标值时按剩余值封顶，进度不得超过目标值；首次成功推进后任务状态从未激活变为进行中。
7. 全部目标达到目标值后任务变为已完成，完成时刻取模块时钟；完成后再投递任何事件返回 ErrQuestCompleted。
8. Claim 只在已完成且未领取时返回奖励经验并标记已领取；未完成返回 ErrNotComplete，重复领取返回 ErrAlreadyClaimed。
9. ResetQuest 把未领取任务的目标进度、完成标记与事件记录全部清空并回到未激活；未知任务返回 ErrQuestUnknown，已领取任务返回 ErrAlreadyClaimed，重置后同一事件标识可以重新使用。
10. Progress 返回任务状态副本，修改返回的目标进度切片不得影响内部记录；未知任务返回 ErrQuestUnknown。
11. Stats 返回任务数、进行中数、已完成数、已领取数与累计接受事件数；同一任务的事件按接受顺序保持稳定。
12. Snapshot 保留任务定义、目标进度、事件记录、完成与领取状态以及模块时钟；Restore 拒绝空载荷或损坏载荷并返回 ErrBadSnapshot，现有记录保持不变；恢复后再次投递已记录事件仍必须被拒绝。

硬约束：同一任务同一事件的并发投递只能成功一次，其他调用返回 ErrEventReplayed 且总进度只增加一次（并发/原子）；进度、事件记录与完成状态必须随快照往返，恢复后不得复活已完成任务或忘记已记录事件（快照/恢复）；目标推进受前置顺序约束，乱序事件不得越过未完成目标（顺序/幂等）；每个任务的目标数与总任务数都有硬上限，超限失败关闭（上限/预算）。

请交回一次重复事件前后的目标计数与累计接受事件数、一次前置目标未完成时投递后续目标的状态结论，以及快照恢复后任务完成与领取标记的核对结果。

## 运行方式

```bash
go test ./...
```
