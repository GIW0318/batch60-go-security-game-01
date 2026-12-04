# batch60-go-safety-sys-07

模块路径：`gsb/batch60-go-safety-sys-07`
包名：`task`
实现文件：`inotify_watch_budget.go`
用例目录：`tests/`

## 题面

监视服务的描述符在上周的一次批量登记后迅速耗尽：同一路径被反复登记却每次都占用一份预算，释放掉的监视也没有把预算还回来，最终新路径无法再登记。审计时发现描述符编号与存活监视的数量对不上，事件分发也开始漏掉部分路径。需要在模块 `gsb/batch60-go-safety-sys-07` 的文件 `inotify_watch_budget.go` 中实现包名 `task`、核心类型 `InotifyWatchBudget` 的监视预算与类别策略：登记监视、更新标志、释放、查询、列出、分发事件、统计、快照与恢复。监视只在本模块的内存表中建模，不创建真实监视描述符，也不依赖真实文件系统。

公开接口：NewInotifyWatchBudget(cfg WatchConfig) *InotifyWatchBudget；Config() WatchConfig；Add(path, flags string) (int, error)；Update(path, flags string) error；Remove(path string) error；Get(path string) (Watch, bool)；List() []Watch；Dispatch(eventPath, eventFlag string) ([]int, error)；Stats() WatchStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 路径必须是以 "/" 开头的虚拟绝对路径，根 "/" 可以作为监视路径；路径不得包含 ".."、空片段或尾部斜杠；非法路径返回 ErrInvalidRequest。
2. 标志串由逗号分隔的类别组成，类别只能是 attrib、create、delete、modify、move；至少一个类别，空片段、未知类别按非法处理，重复类别按一次处理；登记后按字母序归一并以逗号连接。
3. Add 为新路径分配从 1 开始递增的描述符，描述符退休后也不复用；预算为正时，存活监视数达到 MaxWatches 后新路径返回 ErrWatchBudget，非正预算表示不限制。
4. 同一路径已在监视中且标志归一后相同，Add 返回原描述符且不重复占用预算；标志不同返回 ErrWatchExists，调用方必须走 Update；Update 不改变描述符。
5. Update 只替换已有监视的标志；路径不存在返回 ErrWatchNotFound；标志非法返回 ErrInvalidRequest 且原标志不变。
6. Remove 释放一个监视并让描述符退休；路径不存在返回 ErrWatchNotFound；重复释放返回 ErrWatchNotFound；释放后的预算必须立即归还，后续登记不得因为旧监视仍占着名额而失败。
7. Get 返回监视副本与是否存在；List 按路径字典序返回全部监视副本；修改返回值不影响内部状态。
8. Dispatch 按事件路径与类别返回匹配的描述符升序列表：监视路径等于事件路径，或事件路径位于该监视路径之下时匹配；根监视匹配全部路径；类别不在监视标志中则不匹配；没有匹配返回空列表。
9. Dispatch 的路径与类别必须合法，否则返回 ErrInvalidRequest；每次成功分发到的一个监视计一次投递，Stats 返回存活监视数、预算、下一个描述符与累计投递数。
10. 快照必须保留全部监视、标志、描述符、下一个描述符与累计投递数；恢复后的列表、统计、查询与后续登记必须与原对象一致，新监视的描述符不得回退或重用。
11. Restore 拒绝空载荷或无法解析的载荷并返回 ErrBadSnapshot，失败时现有监视不变；并发 Add 必须原子占用预算并分配唯一描述符，不能突破 MaxWatches 或产生重复描述符。

硬约束：预算/原子，并发登记必须原子占用预算，达到 MaxWatches 后失败关闭；快照/恢复，监视、标志、描述符与累计投递数必须完整往返；顺序/确定性，描述符单调递增且分发结果按升序排列。

请交回标志归一前后的对照、事件分发命中的描述符列表、预算耗尽时的成功与失败计数，并说明描述符退休后的编号走向。

## 运行方式

```bash
go test ./...
```
