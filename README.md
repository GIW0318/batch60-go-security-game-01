# batch60-go-game-dev-17

模块路径：`gsb/batch60-go-game-dev-17`
包名：`task`
实现文件：`dungeon_key_ledger.go`
用例目录：`tests/`

## 题面

队伍用同一把副本钥匙进入地下城后，两名成员先后点击进入，系统各自开了一次门，钥匙也被扣了两次；其中一人断线重连后再次进入，界面又显示一次新的开启，而副本里其实只有同一支队伍。更麻烦的是，未使用的钥匙在过期后仍能开门，已经消耗的钥匙却被当成还可以再次发放。范围是模块 gsb/batch60-go-game-dev-17 的文件 dungeon_key_ledger.go，包名 task，核心类型 DungeonKeyLedger，负责钥匙发放、队伍成员、进入、重连、关闭、过期与快照。

公开接口：NewDungeonKeyLedger(cfg KeyConfig) *DungeonKeyLedger；Config() KeyConfig；Issue(keyID, partyID, dungeonID string) error；AddMember(partyID, playerID string) error；RemoveMember(partyID, playerID string) error；Enter(keyID, playerID string) (DungeonRun, error)；Reconnect(keyID, playerID string) (DungeonRun, error)；CloseRun(keyID string) (DungeonRun, error)；ExpireKey(keyID string) error；Lookup(keyID string) (KeyRecord, bool)；PartyMembers(partyID string) ([]string, error)；Stats() KeyStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 发放要求钥匙、队伍与副本标识非空，否则返回 ErrInvalidRequest；同一钥匙标识重复发放返回 ErrKeyExists；发放后状态为 issued，队伍不存在时一并建立。
2. 加入成员要求队伍存在，否则返回 ErrPartyNotFound；成员标识非空；重复加入视为成功；队伍人数上限由 MaxPartySize 决定，非正数不设限，超出返回 ErrPartyFull。
3. 移除成员要求队伍存在且该成员在队伍中，否则返回 ErrMemberNotFound；移除只影响之后的进入资格，不改变已经开启的副本记录。
4. 进入要求钥匙存在、玩家标识非空且属于钥匙所属队伍，否则分别返回 ErrKeyNotFound、ErrInvalidRequest、ErrNotPartyMember；钥匙过期返回 ErrKeyExpired。
5. 首次成功进入把钥匙从 issued 推进到 consumed，并且只开启一个副本运行；运行标识按账本内成功开启顺序连续编号，从 run-0001 起，记录发起玩家、副本标识与当时的队伍人数。
6. 同一钥匙已消耗且运行仍开启时，后续进入返回同一运行，不重复消耗钥匙，也不产生第二个运行标识。
7. 重连只对已消耗的钥匙有效，返回同一运行且不改变钥匙与运行状态；未消耗返回 ErrNoOpenRun，运行已关闭返回 ErrRunClosed。
8. 关闭运行只对已消耗且开启中的钥匙有效；关闭后运行状态为 closed，之后的进入与重连返回 ErrRunClosed；重复关闭返回 ErrRunClosed。
9. 过期只对 issued 钥匙有效，状态变为 expired 且之后不能进入；已消耗钥匙返回 ErrKeyConsumed，已过期钥匙返回 ErrKeyExpired。
10. Lookup 返回钥匙状态、所属队伍、副本、运行标识与当前队伍人数；PartyMembers 按加入顺序返回成员；未知钥匙或队伍分别返回 false 与 ErrPartyNotFound。
11. Stats 返回钥匙总数、issued 与 consumed 与 expired 各自数量与开启中的运行数；快照保留钥匙、队伍成员顺序、运行状态与运行编号进度，恢复后新开启的运行不得复用编号；Restore 不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot 且现有钥匙、队伍与运行保持不变；Config 返回构造时的 MaxPartySize。

硬约束：同一队伍并发加入成员必须受人数上限约束，只能有一个成功，超出者失败关闭（并发/原子、上限/预算）；钥匙消耗与运行标识分配必须幂等且按成功开启顺序连续，重连不得产生第二次消耗（幂等/顺序）；运行状态、成员顺序与编号进度必须随快照往返，恢复后不得复用旧编号（快照/恢复）。

请交回首次进入前后的钥匙状态与运行标识、关闭运行后再次进入的返回差异，以及快照恢复后新运行的编号。

## 运行方式

```bash
go test ./...
```
