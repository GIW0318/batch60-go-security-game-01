# batch60-go-game-render-04

模块路径：`gsb/batch60-go-game-render-04`
包名：`task`
实现文件：`particle_sort_arbiter.go`
用例目录：`tests/`

## 题面

粒子组在同一深度上绘制时前后顺序在不同帧之间来回变化，半透明边缘出现闪烁；相机沿视线平移后，排序结果整体翻转，近处粒子被画到远处粒子之后；从快照恢复后，粒子的提交序号丢失，同深度粒子按新的顺序重新排列。需要在模块 `gsb/batch60-go-game-render-04` 的文件 `particle_sort_arbiter.go` 中实现包名 `task`、核心类型 `ParticleSortArbiter` 的粒子排序器，按粒子组保存提交顺序、深度、排序状态与帧号，并支持快照恢复。

公开接口：NewParticleSortArbiter(cfg SortConfig) *ParticleSortArbiter；Config() SortConfig；SetFrame(frame int64) error；BeginBatch(batchID string) error；Submit(batchID, particleID string, depth int64) error；UpdateDepth(batchID, particleID string, depth int64) error；ShiftDepths(batchID string, delta int64) error；Sort(batchID string) ([]Particle, error)；Draw(batchID string) error；Order(batchID string) ([]Particle, error)；State(batchID string) (BatchState, error)；Stats() SortStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. BeginBatch 要求粒子组标识非空，重复创建返回 ErrBatchExists；MaxBatches 为正时是粒子组总数硬上限，超过返回 ErrLimitExceeded，非正表示不限制。
2. Submit 要求粒子组存在、粒子标识非空，否则返回 ErrBatchUnknown 或 ErrInvalidRequest；深度必须落在闭区间 -1000000 到 1000000。
3. 同一粒子组内粒子标识唯一，重复提交返回 ErrParticleExists；提交序号从一按提交顺序递增，作为同深度时的稳定次序。
4. 每个粒子组的粒子数受 MaxParticlesPerBatch 限制，为正时超限返回 ErrLimitExceeded，非正表示不限制；超限提交不得占用序号或留下记录。
5. 只有未排序的粒子组接受 Submit 与 UpdateDepth；已排序或已绘制的组返回 ErrBatchState；UpdateDepth 遇到未知粒子返回 ErrParticleUnknown，深度超出范围返回 ErrInvalidRequest，成功只改深度、不改提交序号。
6. Sort 要求组内至少有一个粒子，空组返回 ErrEmptyBatch；排序按深度从大到小，深度相同时按提交序号从小到大；成功后状态从未排序进入已排序并记录排序帧。
7. 对已排序的组再次 Sort 返回与首次完全相同的顺序，状态和排序帧都保持不变；排序结果只由深度与提交序号决定，不依赖遍历顺序。
8. ShiftDepths 对组内全部粒子的深度同时加上同一个增量，用于表现相机沿视线平移；结果超出深度区间时返回 ErrInvalidRequest 且不改变任何深度；成功后状态与排序帧不变，已有顺序保持。
9. Draw 只接受已排序的组，成功后进入已绘制并记录绘制帧；对已绘制组再次 Draw 返回 ErrBatchState；Order 只在已排序或已绘制时返回顺序副本，否则返回 ErrBatchState。
10. State 返回粒子组状态与粒子数，未知组返回 ErrBatchUnknown；Stats 返回粒子组数、粒子总数、未排序组数、已排序组数与已绘制组数。
11. SetFrame 只接受严格大于当前帧的值，回退或相同返回 ErrFrameOrder；各个组记录的排序帧与绘制帧都必须来自当前帧号。
12. Snapshot 保留粒子组、粒子标识、深度、提交序号、状态、排序帧与绘制帧；Restore 拒绝空载荷或损坏载荷并返回 ErrBadSnapshot，现有内容保持不变；恢复后已排序组继续绘制时，顺序必须与恢复前完全一致。

硬约束：同一粒子组的排序与绘制必须串行结算，排序结果与状态写入在同一临界区内完成（并发/原子）；粒子深度、提交序号、状态与帧号必须随快照往返，恢复后同深度粒子的次序不得改变（快照/恢复）；排序只由深度与提交序号决定，同一批提交在同一帧序下必须得到完全相同的顺序（确定性/帧序）；粒子组数与单组粒子数都有硬上限，超限失败关闭（上限/预算）。

请交回一次重复提交前后的序号与粒子数、一次深度更新后的排序顺序，以及快照恢复后已排序组的绘制顺序与帧号核对结果。

## 运行方式

```bash
go test ./...
```
