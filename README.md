# batch60-go-game-dev-04

模块路径：`gsb/batch60-go-game-dev-04`
包名：`task`
实现文件：`visibility_mask_ledger.go`
用例目录：`tests/`

## 题面

对局进行到中段，队伍的战争迷雾出现两类异常：队友共享视野时，整片从未探索过的地图被直接点亮；玩家断线重连后，之前已经探索过的区域又退回未探索状态，下一次移动还得从头再走一遍。网格是矩形，坐标从左上角开始按整数编号，视野按方格半径计算，不含遮挡；同一支队伍里的玩家各自移动，视野应当按人合并，而不是把整块地图一次性共享。范围是 gsb/batch60-go-game-dev-04 的 visibility_mask_ledger.go，包名 task，核心类型 VisibilityMaskLedger，负责队伍、玩家与逐帧可见性，失败统一用导出的错误值表达。

公开接口：NewVisibilityMaskLedger(cfg VisibilityConfig) *VisibilityMaskLedger；Config() VisibilityConfig；JoinTeam(teamID, playerID string) error；MovePlayer(playerID string, x, y int) error；SetSightRadius(playerID string, radius int) error；BeginFrame(frame int) error；RevealForTeam(teamID string) error；TileState(teamID string, x, y int) (TileState, error)；VisibleTiles(teamID string) ([]TileCoord, error)；Player(playerID string) (VisibilityPlayer, bool)；DisconnectPlayer(playerID string) error；ReconnectPlayer(playerID string, x, y int) error；Stats() VisibilityStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

行为与边界：
1. 网格宽高必须为正，队伍与玩家标识必须非空，否则返回 ErrInvalidRequest；查询未知队伍的格子状态返回 ErrTeamNotFound。
2. 每个玩家只归属一个队伍，加入时位于左上角 (0,0)，视野半径为 0，状态为在线；重复加入同一队伍视为成功，加入其他队伍返回 ErrPlayerInAnotherTeam。
3. 玩家坐标必须落在网格内，越界返回 ErrOutOfBounds；视野半径必须非负，0 表示只点亮所在格；未知玩家返回 ErrPlayerNotFound。
4. BeginFrame 只接受严格递增的帧号，重复或更小的帧号返回 ErrStaleFrame，且不改变任何可见状态；进入新帧时清空所有队伍的当前可见集合。
5. RevealForTeam 由该队伍全部在线玩家的位置与半径重新计算当前可见集合，并把新点亮的格子标记为已探索；离线玩家不贡献视野。
6. 格子状态只有未探索、已探索、当前可见三种；当前可见的格子必然同时属于已探索。
7. 移动玩家只改变位置，不影响当前帧已经算出的可见集合，必须在新帧重新计算后才生效。
8. 玩家断线后，其贡献的当前可见在下一帧消失，但已探索记录必须保留；对已离线玩家再次断线返回 ErrPlayerOffline。
9. 队伍共享视野只合并各在线玩家真实点亮的格子，不得把队伍看到的其他格子记为可见或已探索。
10. 玩家重连后恢复在线与位置，队伍此前积累的已探索记录必须保留，重连本身不直接改变当前可见集合；对已在线玩家重连返回 ErrPlayerOnline。
11. Stats 返回队伍数、玩家数、在线玩家数、全部队伍的已探索格子总数、当前可见格子总数与当前帧号；VisibleTiles 按横坐标升序、横坐标相同按纵坐标升序返回。
12. 快照必须包含队伍、玩家在线状态与位置、视野半径、已探索集合、当前可见集合与帧号；恢复后帧号从原值继续，旧帧号不得再被接受；空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有内容不变。

硬约束：顺序与确定性，同一玩家集合与同一帧序列必须得到完全相同的可见与已探索集合，帧号只能递增；快照与恢复，已探索集合、当前可见集合和帧号必须整体往返，恢复后不得丢失探索记录或回退帧号。

请交回逐帧的可见与已探索变化、跨帧的格子状态数据，以及重连前后的队伍探索记录，并给出每支队伍当前可见格子的排序结果。

## 运行方式

```bash
go test ./...
```
