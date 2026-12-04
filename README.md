# batch60-go-safety-sys-03

模块路径：`gsb/batch60-go-safety-sys-03`
包名：`task`
实现文件：`cloexec_sanitizer.go`
用例目录：`tests/`

## 题面

构建机在调用外部命令前只做了少量字符串层面的保护，实际运行时新拉起的进程仍能写入父进程打开的日志描述符；另有一份从已有描述符复制出来的句柄，在进程映像被替换后依然可写；还有一个本应被关闭的描述符跟着派生进程一路存活。隔离边界因此失效，审计时无法说清哪些描述符跨过了进程边界。需要在模块 `gsb/batch60-go-safety-sys-03` 的文件 `cloexec_sanitizer.go` 中实现包名 `task`、核心类型 `CloexecSanitizer` 的描述符表：登记打开项、设置与清除关闭标记、复制描述符、派生进程、在进程映像替换时清理未标记项、关闭、统计、快照与恢复。描述符只在本模块的内存表中建模，不接触真实系统调用，也不依赖系统时钟。

公开接口：NewCloexecSanitizer(cfg CloexecConfig) *CloexecSanitizer；Config() CloexecConfig；Open(fd int, name string, cloexec bool) error；Mark(fd int) error；ClearMark(fd int) error；Close(fd int) error；Dup(oldFD, newFD int) error；Fork(childID string) error；Exec(processID string) ([]int, error)；List(processID string) ([]FDInfo, error)；Drop(childID string) error；Stats() CloexecStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 描述符编号必须大于零，名称去除空白后不得为空；同一编号重复登记返回 ErrFDExists；登记数量超过 MaxFDs 返回 ErrFDBudget，非正上限表示不限制。
2. Open 的第三个参数决定初始标记；Mark 与 ClearMark 只作用于已登记描述符，未知编号返回 ErrFDNotFound，重复设置或清除同一状态视为成功。
3. Close 释放父进程表中的描述符并归还预算；未知编号返回 ErrFDNotFound；关闭后同一编号可以重新登记。
4. Dup 从已有描述符复制名称与关闭标记到新编号；源编号不存在返回 ErrFDNotFound，目标编号非正或与源相同返回 ErrInvalidRequest，目标已存在返回 ErrFDExists，预算不足返回 ErrFDBudget。
5. Fork 以去除空白后非空且未被占用的子进程标识复制父进程当前全部描述符，子进程表与父进程表相互独立；标识为空、等于 self 或已存在时分别返回 ErrInvalidRequest 或 ErrProcessExists。
6. Exec 对指定进程关闭全部未标记描述符，返回按编号升序排列的已关闭列表；已标记描述符保留；同一进程再次 Exec 返回空列表；进程标识未知返回 ErrProcessNotFound。
7. List 按描述符编号升序返回指定进程的条目副本，修改返回值不影响内部状态；进程标识未知返回 ErrProcessNotFound。
8. Drop 删除一个子进程及其全部描述符，不能删除 self；未知子进程返回 ErrProcessNotFound。
9. Stats 返回父进程打开数、父进程已标记数、子进程数、子进程描述符总数与累计由 Exec 清理的数量；关闭或清理后计数立即变化。
10. 复制后的描述符必须保留原有的关闭标记；派生出的子进程也必须继承未标记描述符，不能在派生时把它们悄悄丢弃。这两条是隔离边界的一部分，必须按描述符原样传递。
11. 快照必须保留父进程表、全部子进程表、标记状态与累计清理数；恢复后的统计、列表和后续操作必须与原对象一致；Restore 拒绝空载荷或无法解析的载荷并返回 ErrBadSnapshot，失败时现有状态不变。

硬约束：并发/原子，同一编号的并发 Open 只能有一个成功，预算不能被并发突破；快照/恢复，父进程表、子进程表、标记与累计清理数必须完整往返；上限/预算，达到 MaxFDs 后必须失败关闭，不允许先超额再回滚。

请交回复制前后两个描述符的名称对照、进程映像替换后仍存活的描述符清单，以及预算耗尽时的成功与失败计数。

## 运行方式

```bash
go test ./...
```
