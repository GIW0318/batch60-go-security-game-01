# batch60-go-game-render-03

模块路径：`gsb/batch60-go-game-render-03`
包名：`task`
实现文件：`virtual_texture_page_table.go`
用例目录：`tests/`

## 题面

视角切到远处后，同一纹理不同 mip 的页返回了同一个物理槽，近处细节直接变成模糊的大块；采样尚未结束时缓存开始回收，正在采样的页被换出，下一帧读到的内容与上一帧不一致；从快照恢复后，槽位分配从零重新开始，与恢复前驻留的页发生覆盖。需要在模块 `gsb/batch60-go-game-render-03` 的文件 `virtual_texture_page_table.go` 中实现包名 `task`、核心类型 `VirtualTexturePageTable` 的虚拟纹理页表，按纹理、mip 与页坐标保存驻留状态、物理槽位、固定计数与最近使用帧，并支持快照恢复。

公开接口：NewVirtualTexturePageTable(cfg PageTableConfig) *VirtualTexturePageTable；Config() PageTableConfig；SetFrame(frame int64) error；PageKey(textureID string, mip, x, y int) (string, error)；RequestPage(textureID string, mip, x, y int) (PageEntry, error)；PinPage(textureID string, mip, x, y int) (PageEntry, error)；UnpinPage(textureID string, mip, x, y int) error；Evict() ([]PageEntry, error)；Resolve(textureID string, mip, x, y int) (PageEntry, bool)；InvalidateTexture(textureID string) (int, error)；Stats() PageTableStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. PageKey 要求纹理标识非空、mip 与页坐标都不为负，否则返回 ErrInvalidRequest；键由纹理标识、mip、横坐标与纵坐标共同决定。
2. 不同 mip 的同一坐标属于不同的页，不得因为坐标相同而共用页表项或物理槽位；页表映射必须唯一。
3. RequestPage 在页未映射或已淘汰时把它变为已驻留并分配一个物理槽，记录驻留帧；页已驻留时只刷新最近使用帧，不重复占用槽位。
4. 物理槽按最小空闲槽号分配，槽位释放后优先复用更小的槽号；MaxSlots 为正时是物理槽硬上限，非正表示不限制。
5. 槽位不足时按最近使用帧从旧到新淘汰未固定的驻留页，同帧按页键升序；正在采样的页不得被淘汰；可淘汰页耗尽仍无空槽时返回 ErrSlotBudget，本次请求不改变任何页的状态。
6. PinPage 只接受已驻留页，否则返回 ErrPageNotResident；固定一次计数加一并刷新最近使用帧，重复固定累加计数。
7. UnpinPage 要求固定计数大于零，否则返回 ErrNotPinned；未驻留页返回 ErrPageNotResident；减一后刷新最近使用帧。
8. Evict 释放全部未固定驻留页中超出 MaxSlots 的部分，按最近使用帧从旧到新、同帧按页键升序淘汰，返回被淘汰页列表；未超预算时返回空列表且不改变任何页。
9. InvalidateTexture 释放该纹理全部未固定的驻留页并归还槽位，返回释放数量；未知纹理返回 ErrTextureUnknown；正在采样的页保留。
10. Resolve 对已驻留页返回页副本与 true；未映射、已淘汰或未知纹理返回零值与 false；Stats 返回纹理数、页数、驻留数、已淘汰数、固定总数、已用槽位与上限值。
11. SetFrame 只接受严格大于当前帧的值，回退或相同返回 ErrFrameOrder；槽位与淘汰顺序只由帧值、页键与槽号决定，不得依赖遍历顺序。
12. Snapshot 保留纹理记录、全部页的状态、物理槽位、固定计数、驻留帧与最近使用帧；Restore 拒绝空载荷或损坏载荷并返回 ErrBadSnapshot，现有内容保持不变；恢复后分配槽位与淘汰必须从恢复的槽位占用和帧值继续。

硬约束：同一页的并发请求只能占用一个物理槽，槽位分配与淘汰在同一临界区内完成（并发/原子）；页状态、槽位、固定计数与帧值必须随快照往返，恢复后不得覆盖仍然驻留的页（快照/恢复）；槽位分配与淘汰顺序必须确定，同一组输入必须得到相同的槽位与淘汰序列（确定性/顺序）；物理槽有硬上限，超限时失败关闭（上限/预算）。

请交回一次不同 mip 同坐标请求前后的页表槽位、一次固定计数增减后的驻留状态，以及快照恢复后继续分配的槽位与淘汰顺序核对结果。

## 运行方式

```bash
go test ./...
```
