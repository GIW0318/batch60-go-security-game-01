# batch60-go-game-dev-13

模块路径：`gsb/batch60-go-game-dev-13`
包名：`task`
实现文件：`loot_roll_arbiter.go`
用例目录：`tests/`

## 题面

一个首领被击败后，掉落分配界面同时出现了两个赢家：同一件物品被两名玩家各拿走一次，而最早掷出最高数值的玩家反而没有记录。进一步观察发现，结算请求在边缘节点被重复提交，两次都生成了结果；另外有一名已经离开的玩家仍被算进候选，平局时获胜者也随请求顺序变化。这些现象让掉落记录无法确认归属，必须让每次掉落只产生一个可追溯的结果。范围是模块 gsb/batch60-go-game-dev-13 的文件 loot_roll_arbiter.go，包名 task，核心类型 LootRollArbiter，负责会话开启、参与者登记、掷骰记录、结算与作废。

公开接口：NewLootRollArbiter(cfg LootRollConfig) *LootRollArbiter；Config() LootRollConfig；OpenSession(sessionID, itemID string, players []string) error；JoinSession(sessionID, playerID string) error；LeaveSession(sessionID, playerID string) error；SubmitRoll(sessionID, playerID string, roll int) error；Settle(sessionID string) (LootResult, error)；Lookup(sessionID string) (LootSession, bool)；VoidSession(sessionID string) error；Stats() LootRollStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 会话标识、物品标识和玩家标识都必须非空；玩家列表不得为空且不得重复，空白或重复返回 ErrInvalidRequest；同一会话标识只能开启一次，再次开启返回 ErrSessionExists。
2. 开启后会话处于 opened；人数上限由 MaxParticipants 决定，非正数表示不设限；达到上限后加入返回 ErrSessionFull，且人数保持不变。
3. 加入只允许在 opened 或 rolling 阶段；重复加入同一玩家视为成功且人数不变；已结算返回 ErrSessionSettled，已作废返回 ErrSessionVoided。
4. 离开只允许在结算前；未加入的玩家离开返回 ErrPlayerNotJoined；离开会移除该玩家的候选资格；结算后离开返回 ErrSessionSettled。
5. 掷骰要求玩家已在会话中，未知玩家返回 ErrPlayerNotJoined；掷骰取值必须是 1 到 100，越界返回 ErrRollOutOfRange；同一玩家只能提交一次，再次提交返回 ErrDuplicateRoll 且保留首次结果。
6. 第一条有效掷骰把会话从 opened 推进到 rolling；掷骰记录按提交顺序保留；Lookup 返回参与人数、掷骰条数、当前状态与获胜者。
7. 结算要求至少一条掷骰，否则返回 ErrNoRolls 且会话保持原状态；获胜者取最高掷骰结果，结果相同按加入会话的先后顺序，先加入者获胜；结算后状态为 settled 并记录获胜者与获胜数值。
8. 同一会话只能结算一次；再次结算返回 ErrSessionSettled，获胜者、物品与数值都不得改变；作废的会话结算返回 ErrSessionVoided。
9. 作废只允许在结算前；作废后状态为 voided，之后的加入、掷骰与结算都返回 ErrSessionVoided；重复作废同样返回 ErrSessionVoided。
10. 快照必须保留每个会话的物品、状态、参与者加入顺序、全部掷骰、获胜者和作废标记；恢复后继续掷骰与结算必须沿用原有顺序，已结算的会话不得重新结算。
11. Restore 不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot 且现有会话、掷骰与统计保持不变；Config 返回构造时的上限；Stats 返回会话总数、各状态数量与掷骰总条数，已作废与已结算的会话仍计入总数。

硬约束：同一会话的并发结算只能产生一个获胜者，其余调用返回已结算错误且不改变结果（并发/原子）；加入顺序决定平局归属，恢复后的顺序必须与快照一致（幂等/顺序）；参与者数量受上限约束，达到上限必须失败关闭（上限/预算）；会话状态、掷骰与获胜结果必须随快照往返，恢复后不得回到更早的状态（快照/恢复）。

请交回同一会话两次结算的返回差异、平局候选的加入顺序记录，以及快照恢复前后的会话状态与掷骰条数。

## 运行方式

```bash
go test ./...
```
