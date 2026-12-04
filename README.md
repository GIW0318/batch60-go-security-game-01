# batch60-go-game-render-06

模块路径：`gsb/batch60-go-game-render-06`
包名：`task`
实现文件：`camera_clip_guard.go`
用例目录：`tests/`

## 题面

相机视锥在近远面配置被改动后出现边界错判：近面被写到远面之后仍被接受，透视投影下位于侧边界之外的点被判成视锥内，正交投影又把同一深度的点按透视比例裁剪；快照恢复后相机版本回到旧值，重复分类还会返回不同排序。需要在模块 `gsb/batch60-go-game-render-06` 的文件 `camera_clip_guard.go` 中实现包名 `task`、核心类型 `CameraClipGuard` 的相机裁剪守卫，负责投影模式切换、近远面设置、视点登记、单点与批量分类、版本推进与快照恢复。

公开接口：NewCameraClipGuard(cfg CameraConfig) (*CameraClipGuard, error)；Config() CameraConfig；Revision() int64；SetProjection(mode ProjectionMode) error；SetClipPlanes(near, far float64) error；AddPoint(pointID string, position Vec3, radius float64) error；RemovePoint(pointID string) error；Classify(pointID string) (ClipResult, error)；ClassifyAll() ([]ClipResult, error)；LastPoint(pointID string) (ClipResult, bool)；Stats() ClipStats；Reset()；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. CameraConfig 的投影模式只能取透视或正交，未知模式返回 ErrInvalidProjection；近面必须为正且严格小于远面，否则返回 ErrClipPlaneOrder；宽高比必须为正；透视模式的视场角必须在零到一百八十度之间；正交模式的半宽与半高必须为正；视点上限 MaxPoints 必须为正，否则返回 ErrInvalidConfig。
2. SetClipPlanes 只接受正近面和更大的远面，近面不小于远面返回 ErrClipPlaneOrder，配置与版本都不变；成功设置把版本加一。
3. SetProjection 只接受两种合法模式，未知模式返回 ErrInvalidProjection；切到正交模式时半宽与半高必须已经为正，否则返回 ErrInvalidConfig；成功切换把版本加一。
4. AddPoint 要求视点标识非空、半径非负，否则返回 ErrInvalidRequest；重复标识返回 ErrPointExists；超过 MaxPoints 返回 ErrPointBudget 且不登记。
5. RemovePoint 删除视点及其最近分类结果，未知标识返回 ErrPointNotFound；删除不改变相机版本。
6. 相机位于原点并朝正 Z 方向观察；透视投影的横向边界随深度线性放大，正交投影的横向边界固定为半宽与半高，与深度无关。
7. 分类使用近面、远面、左右上下六个平面的有符号距离：全部距离不小于半径判为视锥内，任一距离不大于负半径判为已剔除，其余判为已裁剪；结果同时给出到最近平面的有符号距离。
8. 批量分类必须按视点标识升序返回，重复调用得到相同的顺序与判定；统计分别累计视锥内、已裁剪、已剔除的数量，并给出当前视点总数。
9. 单点分类只接受已登记标识，未知标识返回 ErrPointNotFound 并计入拒绝数；LastPoint 只返回最近一次单点或批量分类的结果，没有结果时返回 false。
10. 版本只在投影模式或裁剪面改变时递增，增删视点与分类都不改变版本；相同配置重复设置也必须让版本前进；初始版本为零，Reset 清空视点、最近判定与统计并把版本归零。
11. 快照必须保留投影模式、近远面、视场角、宽高比、正交半宽半高、视点上限、版本、全部视点、最近判定与统计；恢复后版本从原值继续递增，下一次设置不得回到旧版本。
12. 空载荷或无法识别的快照返回 ErrBadSnapshot 且现有配置、视点与判定不变；并发批量分类必须返回一致的判定集合，不能读到写了一半的视点表。

硬约束：分类结果与批量顺序只由相机配置和视点决定，重复分类与并发分类不得漂移（确定性/快照）；版本、配置、视点与最近判定必须随快照完整往返，恢复后不得回退（快照/恢复）；视点总数受上限约束，超限失败关闭（上限/预算）；配置变更与分类必须原子，不能出现新旧裁剪面混用（并发/原子）。

请交回近远面反转被拒的结论、正交与透视在同一深度上的边界差值，以及恢复前后版本号与分类结果的对照。

## 运行方式

```bash
go test ./...
```
