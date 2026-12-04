# batch60-go-safety-sys-05

模块路径：`gsb/batch60-go-safety-sys-05`
包名：`task`
实现文件：`proc_visibility_guard.go`
用例目录：`tests/`

## 题面

一次命名空间调整后，进程查看工具仍能从受控实例列出宿主机进程：本应只看到同一命名空间内的条目，却返回了其他命名空间的进程号与归属信息；撤销策略后旧条目仍会短暂出现，审计记录无法证明可见性已收回。需要在模块 `gsb/batch60-go-safety-sys-05` 的文件 `proc_visibility_guard.go` 中实现包名 `task`、核心类型 `ProcVisibilityGuard` 的进程可见性策略：登记命名空间与进程、应用与撤销策略、查询策略、判定单个进程可见性、枚举可见进程、统计、快照与恢复。两者只在本模块的内存表中建模，不读取真实 /proc，也不依赖系统时钟。

公开接口：NewProcVisibilityGuard() *ProcVisibilityGuard；RegisterNamespace(ns string) error；AddProcess(pid int, namespace, owner, name string) error；RemoveProcess(pid int) error；ApplyPolicy(namespace string, allowUsers []string) (int, error)；RevokePolicy(namespace string) error；Policy(namespace string) (VisibilityPolicy, bool)；Visible(requesterNamespace, requesterUser string, pid int) (ProcessInfo, bool, error)；ListVisible(requesterNamespace, requesterUser string) ([]ProcessInfo, error)；Stats() VisibilityStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. RegisterNamespace 要求命名空间标识去除空白后非空，否则返回 ErrInvalidRequest；重复登记返回 ErrNamespaceExists；成功后计数立即增加。
2. AddProcess 要求进程号大于零、命名空间不得为空白且已登记、归属主体与进程名去除空白后非空；命名空间未知返回 ErrNamespaceNotFound，进程号重复返回 ErrProcessExists；失败不得留下部分进程。
3. ApplyPolicy 要求命名空间已登记，允许列表中的主体去除空白后不得为空；空列表表示只有归属主体能查看自己的进程；每次应用把代数加一并置为 applied，返回代数。
4. 允许列表必须去重并按字典序归一；Policy 返回策略副本，含状态、代数与允许列表，修改副本不影响内部；未知命名空间返回 false。
5. RevokePolicy 把状态置为 revoked，保留代数与允许列表；从未应用过策略的命名空间返回 ErrPolicyNotApplied；已撤销状态再次撤销视为成功；撤销后该命名空间内的进程立即不可见，直到重新应用策略。
6. Visible 要求请求命名空间与请求主体去除空白后非空，否则返回 ErrInvalidRequest；请求命名空间未知返回 ErrNamespaceNotFound；进程号未知返回 ErrProcessNotFound。
7. 只有进程所在命名空间的策略为 applied、请求者位于同一命名空间，且请求者是归属主体或出现在允许列表中时，Visible 才返回进程信息与 true；否则返回零值与 false，不得带出任何元数据。
8. 同一命名空间内，归属主体始终能看到自己的进程；允许列表中的主体可以看到全部进程。不同命名空间的请求者不得看到任何元数据，跨命名空间枚举必须返回空结果。
9. ListVisible 只枚举请求者命名空间内可见的进程，按进程号升序返回；策略未应用或已撤销时返回空列表；请求命名空间未知或请求主体为空分别返回 ErrNamespaceNotFound 或 ErrInvalidRequest。
10. RemoveProcess 删除进程，未知进程号返回 ErrProcessNotFound；删除后 Visible 与 ListVisible 都不再包含该进程；Stats 返回命名空间数、进程数、已应用策略数、判定次数与命中次数，撤销后已应用策略数立即下降。
11. 快照保留命名空间、进程、策略状态、代数、允许列表与判定计数；恢复后的策略查询与可见性结论必须一致，已撤销的策略不得因恢复而重新可见；Restore 拒绝空载荷或无法解析的载荷并返回 ErrBadSnapshot，失败时现有状态不变。

硬约束：并发/原子，策略应用、撤销与判定必须原子完成，判定不得看到半套策略，并发应用后的代数必须连续递增；快照/恢复，命名空间、进程、策略状态、代数、允许列表与计数必须完整往返，恢复后撤销状态与可见性结论不变。

请交回策略应用与撤销前后的同一进程可见性结论、允许列表归一后的策略副本，以及快照恢复后已撤销策略的可见性结果。

## 运行方式

```bash
go test ./...
```
