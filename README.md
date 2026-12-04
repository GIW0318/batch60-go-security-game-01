# batch60-go-safety-sys-12

模块路径：`gsb/batch60-go-safety-sys-12`
包名：`task`
实现文件：`uid_map_guard.go`
用例目录：`tests/`

## 题面

两个映射区间在中间重叠，反查同一个外部标识却得到两条记录；子命名空间把父级尚未映射的外部区间也加进了自己的映射表；撤销一个仍被后代引用的区间后，后代的翻译结果悬空。这些问题让隔离边界出现空洞，审计时也无法判断某个标识究竟属于哪一段映射。需要在模块 `gsb/batch60-go-safety-sys-12` 的文件 `uid_map_guard.go` 中实现包名 `task`、核心类型 `UidMapGuard` 的映射守卫：命名空间树、区间登记、重叠拒绝、父级覆盖校验、反查、撤销与快照恢复。

公开接口：NewUidMapGuard(cfg UidMapConfig) *UidMapGuard；Config() UidMapConfig；CreateNamespace(id, parent string) error；RemoveNamespace(id string) error；MapRange(nsID string, insideStart, outsideStart, count uint32) (UidRange, error)；UnmapRange(nsID string, insideStart, count uint32) error；LookupInside(nsID string, inside uint32) (Translation, bool)；LookupOutside(nsID string, outside uint32) (Translation, bool)；Ranges(nsID string) ([]UidRange, bool)；Namespace(id string) (NamespaceInfo, bool)；Stats() UidMapStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 构造时建立根命名空间 root；命名空间标识必须非空、不含空白与斜杠；非法标识返回 ErrInvalidRequest；重复返回 ErrNamespaceExists，父级不存在返回 ErrNamespaceNotFound，非根命名空间必须给出已存在的父级。
2. 命名空间数量超过 MaxNamespaces 返回 ErrNamespaceBudget；每个命名空间的区间数超过 MaxRanges 返回 ErrRangeBudget；失败不得留下半条区间。
3. MapRange 的计数必须为正，内部区间与外部区间的末尾都不得越过 32 位无符号上限，否则返回 ErrInvalidRange。
4. 根命名空间的外部区间必须完整落在 HostStart 与 HostCount 给出的宿主范围内，越界返回 ErrOutsideNotOwned。
5. 子命名空间的外部区间必须完整落在父级已映射的内部区间并集内，跨越空洞或越过父级边界都返回 ErrOutsideNotOwned。
6. 同一命名空间内，内部区间之间不得重叠，外部区间之间也不得重叠；同一标识只能命中一条映射，首尾相接但不相交的区间是允许的。
7. 映射成功后区间按内部起始值升序保存；Ranges 返回副本，调用方改写副本不得影响内部映射。
8. LookupInside 用内部标识查外部标识，LookupOutside 用外部标识反查内部标识；两者都只命中当前命名空间的区间，未命中返回 false。
9. UnmapRange 必须精确匹配内部起始值与计数；不存在返回 ErrRangeNotFound；仍被后代区间引用的内部区间返回 ErrRangeInUse，不得删除。
10. RemoveNamespace 只能删除没有区间、没有子命名空间的非根命名空间；根返回 ErrRootNamespace，仍被引用返回 ErrNamespaceInUse。
11. Stats 返回命名空间数、区间总数、已映射标识总数与拒绝次数；拒绝次数在登记、映射与撤销失败时递增；Namespace 返回父级、区间数与已映射标识数；未知命名空间返回 false。
12. 快照保留命名空间树与全部区间；恢复时必须重新校验重叠、宿主范围与父级覆盖，恢复后的反查结果与恢复前一致；空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有内容不变。

硬约束：同一命名空间的并发映射必须原子生效，不能出现内部区间已写入而外部区间未写入的半条记录（并发/原子）；重叠判定与区间写入必须在同一个锁步内完成（原子）；命名空间树、区间与父级覆盖关系必须随快照往返，恢复后不得放宽重叠或越界限制（快照/恢复）；命名空间数与区间数都有硬上限，超限失败关闭（上限/预算）；区间按内部起始值固定排序，反查结果只由区间集合决定（确定性/顺序）。

请交回重叠区间被拒绝后保留的区间数量、子命名空间越界映射的判定结果，以及恢复快照后反查同一外部标识命中的区间。

## 运行方式

```bash
go test ./...
```
