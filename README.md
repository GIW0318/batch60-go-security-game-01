# batch60-go-game-render-02

模块路径：`gsb/batch60-go-game-render-02`
包名：`task`
实现文件：`material_variant_cache.go`
用例目录：`tests/`

## 题面

同一份材质换一种质量参数后，缓存仍然命中旧变体，画面沿用了错误的纹理组合；缓存到达上限开始淘汰时，正在被绘制使用的变体被收回，下一帧取回时只能重新编译；从快照恢复后，变体的最近使用帧全部归零，淘汰顺序和恢复前完全不同。需要在模块 `gsb/batch60-go-game-render-02` 的文件 `material_variant_cache.go` 中实现包名 `task`、核心类型 `MaterialVariantCache` 的材质变体缓存，按变体键保存状态、编译帧、最近使用帧、固定计数与编译次数，并支持快照恢复。

公开接口：NewMaterialVariantCache(cfg VariantCacheConfig) *MaterialVariantCache；Config() VariantCacheConfig；SetFrame(frame int64) error；Key(fields VariantFields) (string, error)；Request(key string) (VariantEntry, error)；Compile(key string) (VariantEntry, error)；Acquire(key string) (VariantEntry, error)；Release(key string) error；Evict() ([]string, error)；State(key string) (VariantEntry, error)；Stats() CacheStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. Key 要求材质标识与通道名非空，质量值在 0 到 3 之间，关键词去除首尾空白后不得为空；否则返回 ErrInvalidRequest。
2. 变体键由材质标识、质量、通道名与排序去重后的关键词组成，字段之间使用不会与字段内容混淆的边界编码；同一组字段无论在什么调用顺序下都必须得到同一个键。
3. Request 接受非空键；键首次出现时创建已请求变体并记录请求帧；同一键重复请求返回同一条目，状态与请求帧保持首次值，不重复占用。
4. Compile 只接受已请求变体，成功后进入已编译并记录编译帧、编译次数加一；未知键返回 ErrVariantUnknown，已编译或已淘汰返回 ErrVariantState。
5. Acquire 只接受已编译变体，成功一次固定计数加一并刷新最近使用帧；未知键返回 ErrVariantUnknown，其他状态返回 ErrVariantState。
6. Release 只接受固定计数大于零的变体，成功后计数减一并刷新最近使用帧；未知键返回 ErrVariantUnknown，计数为零返回 ErrNotInUse；固定计数必须成对增减。
7. MaxVariants 为正时是已编译变体数量上限，非正表示不限制；Evict 在未超上限时返回空列表且不改变任何条目。
8. 超出上限时，Evict 从未固定的已编译变体中按最近使用帧从旧到新淘汰，同帧按变体键升序，直到回到上限；正在被使用的变体不得被淘汰，若可淘汰变体耗尽仍未回到上限，只淘汰能淘汰的部分，不报错。
9. 被淘汰变体进入已淘汰状态；对已淘汰键再次 Request 会回到已请求并记录新的请求帧，编译次数保留，之后可以重新 Compile。
10. SetFrame 只接受严格大于当前帧的值，回退或相同返回 ErrFrameOrder；淘汰顺序只由最近使用帧与变体键决定，不得依赖遍历顺序。
11. State 返回变体副本，未知键返回 ErrVariantUnknown；Stats 返回变体总数、已请求数、已编译数、已淘汰数、固定总数与上限值；Evict 返回的键按实际淘汰顺序排列。
12. Snapshot 保留全部变体的状态、固定计数、请求帧、编译帧、最近使用帧与编译次数；Restore 拒绝空载荷或损坏载荷并返回 ErrBadSnapshot，现有内容保持不变；恢复后继续淘汰必须沿用恢复的帧值与键序。

硬约束：同一变体的编译、固定与淘汰必须在同一临界区内结算，并发 Request 同一键只能产生一个条目（并发/原子）；变体键必须由确定字段稳定生成，同一输入不得产生两个键，不同字段组合不得因为拼接边界而混同（确定性）；状态、固定计数与各帧值必须随快照往返，恢复后淘汰顺序不得改变（快照/恢复）；已编译变体数量受上限约束，淘汰不得收回正在使用的变体（上限/预算）。

请交回一次同键重复请求前后的条目数、一次超上限淘汰的键顺序，以及快照恢复后继续淘汰的键顺序与固定计数核对结果。

## 运行方式

```bash
go test ./...
```
