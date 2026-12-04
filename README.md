# batch60-go-game-dev-10

模块路径：`gsb/batch60-go-game-dev-10`
包名：`task`
实现文件：`season_rating_resetter.go`
用例目录：`tests/`

## 题面

赛季切换后，一部分整个赛季没有参赛的玩家仍保留原来的段位，和活跃玩家的压缩结果混在一起；压缩进行到一半时仍有新玩家报名，导致同一批定级使用了不同的旧段位；从快照恢复后，压缩中的赛季回到活跃状态，已经算好的新段位丢失。需要在模块 `gsb/batch60-go-game-dev-10` 的文件 `season_rating_resetter.go` 中实现包名 `task`、核心类型 `SeasonRatingResetter` 的赛季段位重置器，按赛季维护报名顺序、活跃标记、旧段位与压缩结果。

公开接口：
NewSeasonRatingResetter(cfg ResetterConfig) *SeasonRatingResetter
Config() ResetterConfig
SetNow(now time.Time)
CreateSeason(seasonID string) error
Enroll(seasonID, playerID string, rank, mmr int) error
RecordMatch(seasonID, playerID string) error
BeginCompression(seasonID string) error
ApplyCompression(seasonID string) ([]RatingChange, error)
SeasonState(seasonID string) (SeasonInfo, error)
Rating(seasonID, playerID string) (RatingEntry, error)
Stats() ResetterStats
Snapshot() ([]byte, error)
Restore(data []byte) error

需要落地的行为：
1. 赛季标识非空，重复创建返回 ErrSeasonExists；新赛季状态为活跃。
2. Enroll 要求玩家标识非空、段位至少为一、MMR 非负，否则返回 ErrInvalidRequest；未知赛季返回 ErrSeasonUnknown，非活跃状态返回 ErrSeasonState。
3. 同一赛季玩家标识唯一，重复报名返回 ErrPlayerExists；MaxPlayers 为正时是硬上限，超过返回 ErrLimitExceeded；非正表示不限制。
4. 报名顺序从一递增，作为并列段位的定级顺序；RecordMatch 只在活跃赛季接受，未知赛季返回 ErrSeasonUnknown，未知玩家返回 ErrPlayerUnknown，成功一次把玩家标记为活跃并把参赛场次加一。
5. BeginCompression 只接受活跃赛季，未知赛季返回 ErrSeasonUnknown，其他状态返回 ErrSeasonState；成功后赛季进入压缩中，并一次性算好全部玩家的压缩后段位。
6. 压缩规则：活跃玩家新段位为旧段位的一半向下取整，最低为一段；非活跃玩家在此基础再降一段，最低为一段；MMR 原样保留。
7. 压缩中与已定级赛季拒绝报名和记录参赛，返回 ErrSeasonState；压缩结果只由 BeginCompression 时的旧段位与活跃标记决定。
8. ApplyCompression 只接受压缩中赛季，未知赛季返回 ErrSeasonUnknown，其他状态返回 ErrSeasonState；成功后把全部压缩结果写入段位记录，赛季进入已定级，并返回变更列表。
9. 变更列表按报名顺序排列；并列新段位也按报名顺序稳定输出，旧段位、新段位、旧 MMR、新 MMR、活跃标记与参赛场次都必须完整。
10. SeasonState 返回赛季状态与玩家数；Rating 返回玩家段位记录副本，未知赛季返回 ErrSeasonUnknown，未知玩家返回 ErrPlayerUnknown。
11. Stats 返回赛季数、活跃赛季数、压缩中赛季数、已定级赛季数与玩家总数。
12. Snapshot 保留赛季状态、报名顺序、活跃标记、旧段位、MMR、参赛场次与压缩结果；Restore 拒绝空载荷或损坏载荷并返回 ErrBadSnapshot，现有状态不变；恢复后压缩中赛季必须能继续完成定级。

硬约束：开始压缩与报名、记录参赛互斥，压缩结果在同一步固化，压缩期间不得插入新的旧段位（顺序/原子）；快照恢复后不得把压缩中赛季退回活跃，也不得丢失已算好的压缩结果（快照/恢复）；非活跃玩家必须参与压缩且不得保住原段位（顺序）；每赛季玩家数有硬上限，超限失败关闭（上限/预算）。

请交回活跃玩家与非活跃玩家压缩前后的段位对照、压缩期间一次报名被拒绝的状态结论，以及快照恢复后继续定级的变更列表。

## 运行方式

```bash
go test ./...
```
