# batch60-go-safety-sys-09

模块路径：`gsb/batch60-go-safety-sys-09`
包名：`task`
实现文件：`remount_policy_guard.go`
用例目录：`tests/`

## 题面

一个原本只读的挂载点在重挂载后变成可写；只读源绑定出的目标重挂载后丢掉只读标志；重挂载完成后，绑定与递归属性也从条目上消失。这些现象让只读保护形同虚设，审计时也无法还原路径的生效标志。需要在模块 `gsb/batch60-go-safety-sys-09` 的文件 `remount_policy_guard.go` 中实现包名 `task`、核心类型 `RemountPolicyGuard` 的挂载策略守卫：挂载登记、标志校验、绑定继承、重挂载收窄、卸载与快照恢复。

公开接口：NewRemountPolicyGuard(policy MountPolicy) *RemountPolicyGuard；Policy() MountPolicy；RegisterMount(req MountRequest) (MountEntry, error)；Remount(target string, flags MountFlags) (MountEntry, error)；Lookup(target string) (MountEntry, bool)；List() []MountEntry；Unmount(target string) error；Stats() RemountStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 目标必须是以斜杠开头的绝对路径，源必须非空；目标或源为空、含空字节或不是绝对路径时返回 ErrInvalidRequest；目标重复返回 ErrMountExists。
2. 标志只允许只读、禁止执行、禁止提权、禁止设备、禁止访问时间、绑定与递归七种；出现未知位返回 ErrInvalidFlags。
3. 绑定与递归必须一致：声明绑定却缺少绑定标志、带绑定标志却没有声明绑定、声明递归却不是绑定挂载，都返回 ErrInvalidFlags。
4. 策略按路径分段前缀生效：目标落在只读前缀下必须带只读标志，落在禁止执行前缀下必须带禁止执行标志，落在禁止提权前缀下必须带禁止提权标志，否则返回 ErrPolicyViolation；只是字符串前缀相同但不在同一路径段下的目标不受约束。
5. 挂载数量达到 MaxMounts 后新挂载返回 ErrMountBudget；非正上限表示不限制；失败不得留下半条记录。
6. 绑定挂载的源必须是已登记挂载，源不存在返回 ErrSourceNotFound；绑定目标必须带上源条目的全部限制标志，源为只读时绑定目标缺少只读标志必须拒绝，不能因为目标路径不在只读前缀下就放行。
7. Remount 只接受限制标志；传入绑定或递归等形态标志返回 ErrInvalidFlags；目标不存在返回 ErrMountNotFound。
8. 重挂载只能收窄：新标志必须包含条目当前的全部限制标志；删除只读、禁止执行、禁止提权、禁止设备或禁止访问时间中的任何一项都返回 ErrWidening，条目保持原样。
9. 新标志与当前完全相同时是成功的空操作，不增加重挂载计数；新增限制标志时计数加一，每次失败调用都累加拒绝次数。
10. 重挂载必须保留条目的绑定与递归属性，不得因为只给出限制标志就把形态属性清掉；Lookup 返回副本，调用方改写副本不得影响内部条目。
11. List 按目标路径升序返回全部条目；Unmount 只删除目标条目，未知目标返回 ErrMountNotFound；Stats 分别返回挂载数、只读数、绑定数、重挂载次数与拒绝次数。
12. 快照保留条目、标志、形态属性与重挂载计数；恢复后的条目必须继续满足绑定继承与策略前缀约束；空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有内容不变。

硬约束：同一目标的并发重挂载只能看到完整的旧标志或完整的新标志，不能出现只写了一半限制位的条目（并发/原子）；重挂载与登记都必须在单步内完成，失败时原条目不得被改写（原子）；标志、形态属性与计数必须随快照往返，恢复后不得放宽只读或丢失禁止执行（快照/恢复）；挂载数量有硬上限，超限失败关闭（上限/预算）；List 与快照按目标路径固定排序，结果与登记顺序无关（确定性/顺序）。

请交回绑定目标在源为只读时的标志结论、一次收窄重挂载前后的只读位与禁止执行位，以及恢复快照后绑定与递归属性仍然存在的条目数量。

## 运行方式

```bash
go test ./...
```
