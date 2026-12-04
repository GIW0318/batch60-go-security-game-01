# batch60-go-game-dev-12

模块路径：`gsb/batch60-go-game-dev-12`
包名：`task`
实现文件：`spawn_wave_scheduler.go`
用例目录：`tests/`

## 题面

同一帧到达两个刷怪波次时，两波单位一起出现，帧预算被瞬间打满；一个已经生成部分单位的波次被取消后，已经出现的单位仍留在场上，继续参与碰撞，统计里的有效单位数已经对不上；从快照恢复后，帧号回到较早的值，已经开始生成的波次从头再生成一次。需要在模块 `gsb/batch60-go-game-dev-12` 的文件 `spawn_wave_scheduler.go` 中实现包名 `task`、核心类型 `SpawnWaveScheduler` 的刷怪波次调度器，按逻辑帧号推进波次、控制每帧单位预算并处理取消。

公开接口：
NewSpawnWaveScheduler(cfg SchedulerConfig) *SpawnWaveScheduler
Config() SchedulerConfig
AddWave(spec WaveSpec) error
Tick(frame int64) (TickReport, error)
CancelWave(waveID string) error
WaveState(waveID string) (WaveStatus, error)
PendingWaves() []WaveStatus
Units(waveID string) ([]SpawnedUnit, error)
Frame() int64
Stats() SchedulerStats
Snapshot() ([]byte, error)
Restore(data []byte) error

需要落地的行为：
1. 波次标识非空、调度帧号非负、单位数必须为正，否则返回 ErrInvalidRequest；重复波次返回 ErrWaveExists。
2. MaxWaves 为正时是硬上限，超过返回 ErrLimitExceeded；非正表示不限制。
3. 调度帧号必须严格大于最近已处理帧号，否则返回 ErrFrameOrder；同一波次不允许重复调度。
4. Tick 的帧号必须严格大于最近已处理帧号，否则返回 ErrFrameOrder；成功后最近已处理帧号更新为该帧号。
5. 只有调度帧号不晚于当前帧且处于待生成或生成中的波次才算到期；同一时刻多个到期波次按调度帧号升序、波次标识升序排列。
6. 每次 Tick 至多推进一个到期波次；其余到期波次保持原状态，等待后续帧继续。
7. 单次推进最多生成 MaxUnitsPerFrame 个单位，非正预算表示不限制；波次在单位全部生成后立即变为已完成，否则停留在生成中；预算按帧结算，不跨帧累积。
8. 单位标识由波次标识、井号与从一开始的单位序号拼接而成，同一波次多次推进产生的标识不得重复；Units 按序号升序返回已生成单位副本，未知波次返回 ErrWaveUnknown。
9. CancelWave 只接受待生成或生成中的波次，未知波次返回 ErrWaveUnknown，已完成或已取消返回 ErrWaveState。
10. 取消波次时必须作废该波次已经生成的全部单位，使 Units 返回空且统计中的单位数同步减少；取消后 PendingWaves 不再包含该波次；取消是终态，不能恢复为待生成。
11. WaveState 返回波次状态、单位总数与已生成数，未知波次返回 ErrWaveUnknown；PendingWaves 按第 5 条顺序返回待生成与生成中波次。
12. Stats 返回波次总数、待生成数、生成中数、已完成数、已取消数与当前有效单位总数；Snapshot 保留最近帧号、波次状态、已生成单位与计数；Restore 拒绝空载荷或损坏载荷并返回 ErrBadSnapshot，现有状态不变，恢复后帧号必须从原值继续。

硬约束：帧号严格递增，同一帧只推进一个波次，单位生成与波次状态迁移在同一步完成（帧序/原子）；每帧单位预算与波次总数都是硬上限，超限失败关闭（上限/预算）；快照恢复后不得回退帧号、重复生成单位或复活已取消波次（快照/恢复）。

请交回两波同帧到期时逐帧推进的状态与单位数、一次取消前后的有效单位数，以及快照恢复后继续推进的帧号与波次状态。

## 运行方式

```bash
go test ./...
```
