# batch60-go-game-dev-11

模块路径：`gsb/batch60-go-game-dev-11`
包名：`task`
实现文件：`tournament_seed_arbiter.go`
用例目录：`tests/`

## 题面

锦标赛排位公布后，两名同组选手被放进了首轮相遇的相邻槽位；一名选手退赛后，原来的槽位空着，后续选手没有向前补位，赛程出现空洞；裁判组手工补位后，同组选手仍然在首轮相遇；锁定名单后仍能继续报名，导致已公布的对阵与名单不一致。需要在模块 `gsb/batch60-go-game-dev-11` 的文件 `tournament_seed_arbiter.go` 中实现包名 `task`、核心类型 `TournamentSeedArbiter` 的种子位仲裁器，按排名、报名顺序与同组回避规则分配槽位，并支持退赛与锁定。

公开接口：
NewTournamentSeedArbiter(cfg ArbiterConfig) *TournamentSeedArbiter
Config() ArbiterConfig
RegisterPlayer(player SeedPlayer) error
AssignSlots() ([]SeedAssignment, error)
Withdraw(playerID string) ([]SeedAssignment, error)
Lock() error
Assignment(playerID string) (SeedAssignment, bool)
Layout() []SeedAssignment
State() string
Stats() ArbiterStats
Snapshot() ([]byte, error)
Restore(data []byte) error

需要落地的行为：
1. 玩家标识、组标识都必须非空，排名至少为一，否则返回 ErrInvalidRequest；重复玩家返回 ErrPlayerExists；MaxPlayers 为正时是硬上限，超过返回 ErrLimitExceeded，非正表示不限制。
2. RegisterPlayer 只在未分配状态接受，其他状态返回 ErrState；报名序号从一递增。
3. AssignSlots 只在未分配状态执行；按排名升序、排名相同按报名序号升序依次放入槽位，排名相同不得用其他顺序打散；成功后状态变为已分配，并返回按槽位编号升序排列的分配记录。
4. 每个选手放入编号最小且可用的空槽；同组选手不得落在同一对相邻槽位（一与二、三与四依次成对），否则继续向后寻找；回避检查只看同一对槽位，不跨对推算。
5. 没有可用槽位时返回 ErrSlotExhausted，本次分配整体不生效，状态保持未分配且不留下任何已分配槽位。
6. 槽位编号从一开始连续；分配完成后 Layout 按槽位编号升序返回全部已分配记录，记录包含玩家、槽位、排名、组与锁定标记，槽位编号不得重复。
7. Assignment 返回指定玩家的分配记录，未分配或未知玩家返回 false。
8. Lock 只在已分配状态执行，成功后状态为已锁定并把全部记录标记为锁定；重复锁定或从未分配直接锁定返回 ErrState。
9. 已锁定状态拒绝报名与退赛，返回 ErrState。
10. Withdraw 只在已分配状态接受，未知玩家返回 ErrPlayerUnknown；退赛后剩余选手按第 3、4 条重新排位，槽位保持从一连续，不留空洞，重排后的槽位编号与名单人数一致，并返回重排后的完整布局。
11. Stats 返回玩家数、已分配数、累计退赛数与当前状态字符串，统计按当前状态实时计算。
12. Snapshot 保留报名序号、玩家、槽位分配、锁定标记与状态；Restore 拒绝空载荷或损坏载荷并返回 ErrBadSnapshot，现有状态不变；恢复后仍可继续锁定或退赛。

硬约束：分配、退赛重排与锁定必须在同一步结算，并发报名同一玩家只能有一个成功（并发/原子）；分配失败必须整体回滚，不能留下半张对阵表（原子）；快照恢复后不得丢失报名顺序或把已锁定状态退回（快照/恢复）；槽位数与玩家数都是硬上限，无法满足回避时失败关闭（上限/预算）。

请交回一次同组回避前后的槽位编号、一名选手退赛后剩余选手的槽位与统计，以及锁定后再次报名被拒绝的状态结论。

## 运行方式

```bash
go test ./...
```
