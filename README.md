# batch60-go-safety-sys-06

模块路径：`gsb/batch60-go-safety-sys-06`
包名：`task`
实现文件：`acl_inheritance_arbiter.go`
用例目录：`tests/`

## 题面

一次权限迁移后，新建的文件拿到了父目录默认条目之外的有效权限：有人把默认条目里的掩码收紧，但新建对象仍然能按未收紧的组合访问；另一次操作删除了父目录的默认条目，已经存在的旧对象却跟着变了，行为对不上。审计无法复现创建瞬间的权限集合。需要在模块 `gsb/batch60-go-safety-sys-06` 的文件 `acl_inheritance_arbiter.go` 中实现包名 `task`、核心类型 `AclInheritanceArbiter` 的目录默认权限继承：登记目录与文件、设置访问条目、设置与删除默认条目、读取条目、判定有效权限、统计、快照与恢复。所有对象只在本模块的内存树中建模，不接触真实文件系统。

公开接口：NewAclInheritanceArbiter() *AclInheritanceArbiter；CreateDir(path, parent, owner, group string) error；CreateFile(path, parent, owner, group string) error；SetAccess(path string, entries []AclEntry) error；SetDefault(path string, entries []AclEntry) error；RemoveDefault(path string) error；GetAccess(path string) ([]AclEntry, error)；GetDefault(path string) ([]AclEntry, error)；CheckAccess(path, user string, groups []string, want string) (bool, error)；Stats() AclStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 路径必须是以 "/" 开头的虚拟绝对路径，根目录始终存在；CreateDir 与 CreateFile 要求父路径存在且为目录，路径的直接父级必须与 parent 参数一致，否则返回 ErrInvalidRequest；重复路径返回 ErrPathExists，父路径不存在或不是目录返回 ErrPathNotFound 或 ErrNotDir。
2. owner 与 group 去除空白后不得为空；新建目录或文件记录归属主体与归属组。
3. 访问条目必须恰好包含一个 user、一个 group、一个 other；mask 至多一个；named_user 与 named_group 必须带非空限定名，同一类别同一限定名不得重复；缺失必需类别、未知类别或重复条目返回 ErrInvalidRequest。
4. 权限串只能由 r、w、x 组成，字符不得重复且必须按 r、w、x 的顺序出现；空串表示无权限；非法权限串返回 ErrInvalidRequest。
5. SetAccess 替换对象的访问条目；未显式给出 mask 且存在组类条目时，mask 取 group、named_user、named_group 权限的并集；显式 mask 不被重算。
6. GetAccess 按 user、named_user（按限定名字典序）、group、named_group（按限定名字典序）、mask、other 的顺序返回副本；缺失的可选条目跳过；修改返回值不影响内部状态。
7. 目录可以设置默认条目，文件设置默认条目返回 ErrNotDir；默认条目的校验规则与访问条目一致；删除不存在的默认条目返回 ErrInvalidRequest。
8. 新建文件继承父目录的默认条目作为访问条目；父目录没有默认条目时使用基础文件条目 user 为 rw、group 为 r、other 为 r。
9. 新建目录继承父目录的默认条目作为访问条目，同时把同一组条目作为自己的默认条目；父目录没有默认条目时使用基础目录条目 user 为 rwx、group 为 rx、other 为 rx，且新目录没有默认条目。
10. 掩码必须压缩组类条目的有效权限：主体命中 named_user 或组类条目时，最终权限是条目权限与 mask 的交集；归属主体命中 user 条目、其他主体命中 other 条目时不受 mask 影响；删除默认条目只影响之后新建的对象，既有对象的访问条目与默认条目保持不变。
11. CheckAccess 依次按归属主体、named_user、归属组与 named_group 的并集、other 的顺序确定条目，返回请求权限是否为有效权限的子集；want 非法或主体为空返回 ErrInvalidRequest；Stats 返回目录数（包含根目录）、文件数、带默认条目的目录数与判定次数；快照保留全部对象、归属、条目与判定计数，Restore 拒绝空载荷或无法解析的载荷并返回 ErrBadSnapshot，失败时现有状态不变。

硬约束：顺序/原子，条目规范化与掩码合并必须按固定顺序一次完成，并发创建不能看到半套条目；快照/恢复，对象、归属、访问与默认条目必须完整往返；确定性，相同条目集合在任何调用顺序下都返回同一规范顺序与同一有效权限结论。

请交回新建文件与新建目录继承后的条目顺序、掩码生效后的有效权限对照，以及删除默认条目后新建对象的条目集合。

## 运行方式

```bash
go test ./...
```
