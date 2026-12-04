# batch60-go-game-dev-03

模块路径：`gsb/batch60-go-game-dev-03`
包名：`task`
实现文件：`path_corridor_arbiter.go`
用例目录：`tests/`

## 题面

多个单位沿同一条导航路径移动时，后到的单位只要与已有区间有交叠就会覆盖前一个单位的预留，两个单位因此走进同一段走廊并互相卡死；单位取消移动后，被占用的区间又迟迟不释放，后续单位只能绕行。走廊是导航网格上按长度切分的一维区间，多个单位频繁在同一路段做预留与取消，任何一次覆盖都会让寻路结果与实际占位不一致。范围是 gsb/batch60-go-game-dev-03 的 path_corridor_arbiter.go，包名 task，核心类型 PathCorridorArbiter，负责走廊登记、区间预留、释放与占用统计，失败统一用导出的错误值表达。所有状态只保存在内存中，不依赖真实寻路与网络。

公开接口：NewPathCorridorArbiter(cfg CorridorConfig) *PathCorridorArbiter；Config() CorridorConfig；RegisterCorridor(corridorID string, length int64) error；Corridor(corridorID string) (CorridorInfo, bool)；Reserve(corridorID, unitID string, start, end int64) (Reservation, error)；Release(reservationID int64) error；ReleaseUnit(unitID string) int；Lookup(reservationID int64) (Reservation, bool)；Overlaps(corridorID string) []Reservation；Stats() CorridorStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

行为与边界：
1. 走廊标识与单位标识必须非空，长度必须为正；重复登记返回 ErrCorridorExists，未知走廊上的预留操作返回 ErrCorridorNotFound，Corridor 查询未知走廊返回 false。
2. Reserve 要求 0 <= start < end <= 走廊长度，否则返回 ErrInvalidInterval；区间按左闭右开处理，相邻区间不算冲突。
3. 同一走廊上，新预留与任何活动预留只要有交叠就必须返回 ErrCorridorConflict，并且不创建预留、不改变任何计数。
4. 每个单位的活动预留总跨度受 MaxReservedSpanPerUnit 限制；加上新跨度超过上限时返回 ErrSpanBudget，失败后单位原有预留保持不变；非正上限表示不限制。
5. Reserve 成功时分配严格递增的预留编号，记录走廊、单位与区间，状态置为活动。
6. Release 把预留置为已释放并立即归还区间与跨度预算；重复释放返回 ErrReservationClosed，未知编号返回 ErrReservationNotFound。
7. ReleaseUnit 释放该单位全部活动预留并返回释放数量，没有活动预留时返回 0。
8. Lookup 只返回活动预留，已释放或不存在时返回 false；Overlaps 按起点升序返回某条走廊的活动预留，起点相同按编号升序。
9. 快照必须包含走廊表、预留编号水位、全部活动与已释放预留以及统计计数；恢复后新预留编号必须从原有最大值继续递增，不得复用已释放编号。
10. Restore 不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot 且现有内容保持不变；Config 始终返回构造时的上限。
11. Stats 返回走廊数、持有活动预留的单位数、活动预留数、活动区间总跨度与已释放预留数，单位数按当前活动预留去重统计。
12. 并发预留同一走廊的同一区间时只能有一个单位成功，其余单位返回 ErrCorridorConflict，最终活动预留数必须为一。

硬约束：并发与原子，同一走廊区间只能有一个赢家，失败方不得留下半成品预留或部分占用；上限与预算，单位活动跨度总和不得超过 MaxReservedSpanPerUnit，超限必须失败关闭；快照与恢复，编号水位、活动与已释放记录必须随快照往返，恢复后不得重新发放旧编号，也不得让已释放记录重新变成活动。

请交回交叠区间的冲突判定结果、释放后的编号与计数，以及单位跨度达到上限时的拒绝记录，并说明预留在同一走廊上的先后归属。

## 运行方式

```bash
go test ./...
```
