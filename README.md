# batch60-go-game-dev-07

模块路径：`gsb/batch60-go-game-dev-07`
包名：`task`
实现文件：`craft_slot_arbiter.go`
用例目录：`tests/`

## 题面

制作台只有有限槽位，玩家取消制作后材料没有回到背包，槽位却一直显示被占用；两件制作同时抢最后一个槽位时又都能开始，结果其中一件把材料扣了两次。制作台的槽位在整局中固定，玩家通过补充材料反复开始与结束制作，任何一次取消都必须把占用还原。范围是 gsb/batch60-go-game-dev-07 的 craft_slot_arbiter.go，包名 task，核心类型 CraftSlotArbiter，负责材料补充、开始制作、完成、取消与槽位统计，失败统一用导出的错误值表达。任务与材料都保存在内存里，不依赖真实计时器。

公开接口：NewCraftSlotArbiter(cfg CraftConfig) *CraftSlotArbiter；Config() CraftConfig；AddMaterials(playerID, kind string, qty int) error；Materials(playerID string) (map[string]int, error)；StartCraft(playerID, recipe string, materials map[string]int) (CraftJob, error)；Complete(jobID int64) (CraftJob, error)；Cancel(jobID int64) (CraftJob, error)；Job(jobID int64) (CraftJob, bool)；Jobs() []CraftJob；FreeSlots() int；Stats() CraftStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

行为与边界：
1. 玩家与配方标识必须非空；材料表不能为空且每种材料数量必须为正，否则返回 ErrInvalidRequest。
2. 补充材料数量必须为正；未登记的玩家在首次补充时建立记录，Materials 返回材料副本，未知玩家返回 ErrPlayerNotFound。
3. StartCraft 必须在材料足够且存在空闲槽位时才能开始；材料不足返回 ErrMaterialsInsufficient，没有空闲槽位返回 ErrNoSlotAvailable；未登记的玩家按材料为零处理。
4. 开始制作时一次性扣除全部材料并占用编号最小的空闲槽位；任何一步失败都不得扣材料、不得占槽位，两个检查要么全做要么全不做。
5. 制作任务初始为制作中，编号严格递增；同一玩家可以同时进行多个制作，但每个制作都必须独占一个槽位。
6. Complete 只接受制作中的任务，完成后材料保持已消耗，槽位立即释放；对已完成或已取消的任务返回 ErrJobClosed，未知编号返回 ErrJobNotFound。
7. Cancel 只接受制作中的任务，取消时把该任务扣除的全部材料原样退回玩家背包并释放槽位；重复取消返回 ErrJobClosed，材料不得重复退回。
8. 槽位总数来自构造配置，FreeSlots 返回当前空闲槽位数；槽位总数非正时任何制作都不能开始。
9. Jobs 返回全部任务并按编号升序；Job 返回任务副本，其中的材料表必须与内部状态隔离。
10. Stats 返回玩家数、任务数、进行中数量、已完成数量、已取消数量与空闲槽位数。
11. 快照必须包含槽位总数、任务编号水位、全部任务及其材料表、玩家材料表；恢复后新任务编号继续递增，进行中任务仍占用原槽位；空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有内容不变。
12. 多个制作同时争抢最后一个槽位时只能有一个成功，其余返回 ErrNoSlotAvailable 且材料保持原样；同一任务并发取消只能有一次成功。

硬约束：预算与原子，扣材料与占槽位必须同时成立或同时不成立，空闲槽位不得超过配置总数；快照与恢复，槽位占用、任务状态、材料表与编号水位必须整体往返，恢复后不得丢失进行中的任务。

请交回取消制作后的材料与槽位变化、最后一个槽位被争抢时的成功数量，以及恢复后继续制作的编号与槽位记录，并说明材料扣除与槽位占用是否同时发生。

## 运行方式

```bash
go test ./...
```
