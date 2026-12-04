# batch60-go-safety-vuln-06

模块路径：`gsb/batch60-go-safety-vuln-06`
包名：`task`
实现文件：`namespace_shadow_guard.go`
用例目录：`tests/`

## 题面

依赖安装连续出现同一类异常：请求落在官方命名空间下的组件，被一个路径更短、归属不同的包抢先解析；把这个包换成更高版本后，问题依旧。另一个现场是，官方命名空间刚刚登记完成，之前已经允许发布的同名包仍能继续被解析，直到服务重启才暴露。范围是 gsb/batch60-go-safety-vuln-06 的 namespace_shadow_guard.go，包名 task，核心类型 NamespaceShadowGuard，负责登记官方与社区命名空间、发布包记录、判断遮蔽状态、在解析时失败关闭，并给出可恢复的策略快照。

公开接口：NewNamespaceShadowGuard(cfg Config) *NamespaceShadowGuard；Config() Config；RegisterNamespace(spec NamespaceSpec) error；NamespaceOwner(path string) (string, bool)；Publish(spec PackageSpec) (Package, error)；Resolve(path, version string) (Resolution, error)；Inspect(path, version string) (Package, bool)；StateOf(path, version string) (PackageState, bool)；Block(path, version, reason string) error；Namespaces() []string；Stats() GuardStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 命名空间路径与归属者都必须非空，路径不能以斜杠开头或结尾，也不能出现连续斜杠；不合法返回 ErrInvalidNamespace 且不改变已有登记。
2. 同一路径重复登记且归属者与官方标记一致视为成功；归属者不同返回 ErrNamespaceOwned；已登记的社区命名空间可转为官方，转换时保留原归属者并立即重新判定已有包。
3. 发布包要求命名空间已登记、名称非空、版本为三段数字、归属者非空；命名空间未登记返回 ErrNamespaceUnknown，其余不合法返回 ErrInvalidPackage 或 ErrInvalidVersion，且不写入任何记录。
4. 同一坐标与版本重复发布返回 ErrPackageExists；同一坐标的不同版本可以并存。
5. 包坐标等于某个官方命名空间、或是某个官方命名空间的严格路径前缀、或位于官方命名空间之内但归属者与命名空间归属者不同，发布后必须处于已遮蔽状态。
6. 位于官方命名空间内且归属者一致的包保持已允许；作用域包与非作用域包按各自坐标区分，命名空间与短名相同也不互相顶替。
7. 官方命名空间登记后要重新检查全部已有包，新构成遮蔽的包从已允许转为已遮蔽；已经阻断的包保持阻断，统计随之更新。
8. 解析先按最长的已登记命名空间确定管辖范围；路径为空返回 ErrInvalidPackage，不在任何命名空间之内返回 ErrNamespaceUnknown。
9. 解析时按最长包坐标匹配，候选包可以来自更短的命名空间；同一坐标存在多个版本时，给出精确版本则取该版本，版本为空则取数字最大者，缺失返回 ErrPackageNotFound，版本格式不合法返回 ErrInvalidVersion。
10. 命中已遮蔽的包时必须在同一次解析中转为已阻断并返回 ErrShadowBlocked，此后任何版本都不再放行；命中已手工阻断的包返回 ErrPackageBlocked。
11. Block 只对已存在的包生效，阻断不可撤销，重复阻断返回 ErrAlreadyBlocked，未知包返回 ErrPackageNotFound；包数量达到 MaxPackages 后新发布返回 ErrPackageBudget 且状态不变。
12. 快照必须包含命名空间、包记录、全部状态与计数；恢复后已阻断的包不得复活，已遮蔽的包不得退回已允许；空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有内容不变。

硬约束：发布、登记与解析都在同一把锁内完成，遮蔽判定与状态迁移要么全部生效要么全部不变；同一包被并发解析与阻断时，解析要么在阻断前成功、要么在阻断后失败，不能返回中间状态；版本选择与坐标匹配只依赖已登记数据，重复执行结果一致；快照往返后统计、状态与阻断原因必须逐项一致。

交付：交回遮蔽成立的坐标对照、阻断前后的解析结论，以及快照恢复前后的状态清单；实现只依赖标准库与本地数据；测试文件保持原样，不能跳过或写死固定输入，并发与恢复场景需自行验证。

## 运行方式

```bash
go test ./...
```
