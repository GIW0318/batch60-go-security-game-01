# batch60-go-game-dev-16

模块路径：`gsb/batch60-go-game-dev-16`
包名：`task`
实现文件：`housing_placement_arbiter.go`
用例目录：`tests/`

## 题面

家园里一件旋转后的家具压住了相邻地块，拆除后原地仍显示被占用，新的家具无法放在空出来的格子上；同一格被两个放置请求同时占用时，两边都返回成功，导致两件家具重叠。面板上的空闲格数量与真实摆放也对不上；同一件家具连续旋转多次后，占用的格子与显示尺寸各说各话，回到原来的角度时反而变不回原尺寸；地块边界与占用状态在重启后也会丢失。范围是模块 gsb/batch60-go-game-dev-16 的文件 housing_placement_arbiter.go，包名 task，核心类型 HousingPlacementArbiter，负责地块预留、放置、旋转、拆除、占用查询与统计。

公开接口：NewHousingPlacementArbiter(cfg HousingConfig) *HousingPlacementArbiter；Config() HousingConfig；Reserve(objectID string, x, y, w, h int) error；CancelReserve(objectID string) error；Place(objectID string) (Placement, error)；Rotate(objectID string, quarterTurns int) (Placement, error)；Remove(objectID string) error；Lookup(objectID string) (Placement, bool)；OccupantAt(x, y int) (string, bool)；Stats() HousingStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 预留要求对象标识非空、宽高为正，否则返回 ErrInvalidRequest；原点为负或矩形超出地块返回 ErrOutOfBounds；同一标识重复预留返回 ErrObjectExists。
2. 任一格已被预留或放置对象占用时，预留返回 ErrCellOccupied，且不得留下部分占用；预留成功后对象为 reserved，OccupantAt 对覆盖的每一格返回该对象。
3. 放置把 reserved 推进到 placed；未知对象返回 ErrObjectNotFound；已放置或已拆除返回 ErrInvalidState。
4. 取消预留只对 reserved 有效；取消后对象不再存在并释放其占用格；非预留状态返回 ErrInvalidState，未知对象返回 ErrObjectNotFound。
5. 旋转使用 0 到 3 的四分之一圈，其他值返回 ErrInvalidRequest；旋转是绝对角度，奇数圈交换原始宽高，原点不变；旋转后的矩形必须在地块内，否则返回 ErrOutOfBounds。
6. 旋转后的实际占格不得与除自身外的任何已预留或已放置对象重叠，冲突返回 ErrCellOccupied，失败时对象保持旋转前的尺寸与角度。
7. 拆除只对 placed 有效，拆除后对象为 removed 并立即释放其占用的格；reserved 不能拆除，重复拆除返回 ErrInvalidState。
8. Lookup 返回对象当前尺寸、角度与状态，removed 仍可查询；未知对象返回 false。
9. Stats 返回 reserved、placed、removed 各自数量与当前被预留或放置占用的格数；removed 不计入占用格。
10. 同一格的并发预留只能有一个成功，其余返回 ErrCellOccupied；不得出现两个对象同时占用同一格。
11. 快照保留地块配置、对象原始宽高、当前角度、状态与占用关系，恢复后旋转、拆除与占用判断必须按快照继续，不得把 removed 重新算作占用；Restore 不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot 且现有对象与占用不变；Config 返回构造时的地块宽高。

硬约束：同一格的并发预留只能有一个对象成功，失败方不得留下残留占用（并发/原子）；旋转按绝对角度与原始宽高计算，任何调用顺序下同一角度得到相同包围盒（确定性/顺序）；对象必须落在地块边界内，越界必须失败关闭（上限/预算）；原始宽高、角度、状态与占用关系必须随快照往返，恢复后不得丢失（快照/恢复）。

请交回旋转前后包围盒的宽高变化、同一格并发预留的成功数量，以及拆除前后查询到的对象状态。

## 运行方式

```bash
go test ./...
```
