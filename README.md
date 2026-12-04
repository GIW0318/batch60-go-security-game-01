# batch60-go-safety-sys-04

模块路径：`gsb/batch60-go-safety-sys-04`
包名：`task`
实现文件：`chroot_escape_guard.go`
用例目录：`tests/`

## 题面

一次目录迁移后，受限目录里的服务仍能读到根之外的文件：某个软链接指向根外路径时解析没有拒绝，连续多级父目录跳转也没有在根处被拦住，最终返回的规范路径落到了约束范围之外。审计记录显示这些请求都被当作正常访问放行，隔离已经失效。需要在模块 `gsb/batch60-go-safety-sys-04` 的文件 `chroot_escape_guard.go` 中实现包名 `task`、核心类型 `ChrootEscapeGuard` 的受限路径解析：登记目录、普通文件与软链接，删除叶子条目，解析虚拟路径，统计，快照与恢复。全部路径只在本模块的内存树中处理，不接触真实文件系统，也不依赖系统时钟。

公开接口：NewChrootEscapeGuard(cfg ChrootConfig) (*ChrootEscapeGuard, error)；Config() ChrootConfig；AddDir(path string) error；AddFile(path string) error；AddSymlink(path, target string) error；Remove(path string) error；Resolve(path string) (string, error)；List() []string；Stats() GuardStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 根路径必须是以 "/" 开头的绝对路径，空白或相对根返回 ErrInvalidRequest；MaxSymlinkHops 非正时按 DefaultSymlinkHops 处理；根目录始终存在且不可重复添加。
2. AddDir、AddFile、AddSymlink 只接受以 "/" 开头的虚拟绝对路径，路径不得包含 ".." 片段；父路径必须存在且为目录，否则分别返回 ErrPathNotFound 或 ErrNotDir；同一路径重复登记返回 ErrPathExists。
3. AddSymlink 的目标不能为空；目标可以是指向根内的绝对虚拟路径，也可以是相对链接所在目录的相对路径；登记时不展开目标。
4. Resolve 接受绝对或相对虚拟路径，空载荷返回 ErrInvalidRequest；相对路径从根开始解析；路径中的空片段与 "." 片段被忽略。
5. Resolve 遇到 ".." 时回退一级；连续多级父目录跳转在根处继续回退必须返回 ErrEscape，不得把路径规范化到根之外。
6. Resolve 遇到软链接时展开其目标并继续处理剩余片段；绝对目标从根重新开始，相对目标以链接所在目录为起点；目标指向根外时同样返回 ErrEscape；展开次数超过 MaxSymlinkHops 返回 ErrSymlinkLoop。
7. 解析结果的每个片段都必须真实存在于受限树中，最终返回不带 "."、".."、重复斜杠和尾部斜杠的规范虚拟路径；根返回 "/"。
8. 路径中某个片段不存在，或已有非目录条目被当作父目录继续解析，返回 ErrPathNotFound；失败请求计入 Rejects。
9. Remove 只能删除叶子条目，根不可删除并返回 ErrInvalidRequest；目录非空返回 ErrDirNotEmpty，不存在返回 ErrPathNotFound；成功删除后该路径不可再解析。
10. List 按字典序返回全部规范路径并包含根；Stats 返回目录数（包含根目录）、文件数、软链接数与成功、拒绝的解析次数；每次变更后计数立即反映。
11. 快照必须保留全部条目、条目类型与解析计数；恢复后的列表、统计和解析结果必须与原对象一致；Restore 拒绝空载荷或无法解析的载荷并返回 ErrBadSnapshot，失败时现有树不变。

硬约束：失败关闭/原子，越界路径和超预算的软链接展开必须在返回前整体拒绝，不得先返回部分结果；快照/恢复，条目、类型与解析计数必须完整往返；上限/预算，软链接展开次数受 MaxSymlinkHops 约束并在超限时立即失败。

请交回软链接展开前后的规范路径、根处连续回退被拒绝的结论，以及删除叶子条目后同一路径的解析结果。

## 运行方式

```bash
go test ./...
```
