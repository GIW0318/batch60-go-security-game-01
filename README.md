# batch60-go-game-render-07

模块路径：`gsb/batch60-go-game-render-07`
包名：`task`
实现文件：`post_effect_chain.go`
用例目录：`tests/`

## 题面

后处理效果在启用与旁路之间切换后，画面输入被重复改写：被旁路的效果仍然占着一个工作缓冲并把数值传给下一级，调整效果顺序后实际处理顺序仍是旧顺序；快照恢复后帧号与效果计数回退，下一帧重复应用了已经应用过的效果。需要在模块 `gsb/batch60-go-game-render-07` 的文件 `post_effect_chain.go` 中实现包名 `task`、核心类型 `PostEffectChain` 的后处理效果链，负责效果登记、参数校验、启用与旁路、顺序调整、帧处理、结果查询与快照恢复。

公开接口：NewPostEffectChain(cfg ChainConfig) (*PostEffectChain, error)；Config() ChainConfig；AddEffect(effectID string, kind EffectKind, order, param int) error；RemoveEffect(effectID string) error；SetParam(effectID string, param int) error；SetEnabled(effectID string, enabled bool) error；Reorder(effectID string, order int) error；Process(frameID int64, input int) (FrameResult, error)；View(effectID string) (EffectView, bool)；Order() []string；LastFrame() (FrameResult, bool)；Stats() ChainStats；Reset()；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. ChainConfig 的 MaxEffects 必须为正，否则返回 ErrInvalidConfig；效果标识为空、效果种类未知或顺序不为正都返回 ErrInvalidEffect。
2. 效果参数按种类校验：亮度取负一千到一千，对比度与缩放取零到两千，反相只接受零；越界返回 ErrBadParam；重复效果返回 ErrEffectExists，超过 MaxEffects 返回 ErrEffectBudget；新效果初始为待应用。
3. SetParam 只接受已登记效果，未知标识返回 ErrEffectNotFound；参数越界返回 ErrBadParam 且原参数不变；RemoveEffect 删除效果及其状态，后续帧不再应用。
4. SetEnabled 为假时把效果置为已旁路并释放它的工作缓冲，为真时置为待应用；未知标识返回 ErrEffectNotFound；启用标记变化不重置应用次数。
5. Reorder 只接受正顺序，未知标识返回 ErrEffectNotFound；新顺序必须在下一帧处理时生效，不得沿用旧顺序。
6. Process 的帧号必须严格递增，否则返回 ErrFrameOrder；输入必须落在零到一千之间，否则返回 ErrBadInput；两种失败都不推进帧号、不改变效果状态，但累加拒绝帧数。
7. 处理顺序按顺序值升序排列，顺序值相同按效果标识升序；已旁路效果必须完全跳过，不得改写下游输入，也不得占用工作缓冲。
8. 亮度做加法，对比度围绕五百按千分比拉伸，反相用一千减去当前值，缩放按千分比相乘；每一步结果都裁剪到零到一千。
9. 处理结果按实际执行顺序列出已应用效果与已旁路效果；成功应用的效果置为已应用并累加应用次数，旁路效果置为已旁路。
10. LastFrame 返回最近一次成功处理的结果，没有结果时返回 false；View 与 Order 返回稳定副本，Order 包含已旁路效果在内的执行顺序，统计给出效果总数、启用数、旁路数、帧数与拒绝帧数；Reset 清空效果、帧号、最近结果与统计。
11. 快照必须保留效果种类、顺序、参数、启用标记、状态、应用次数、效果上限、帧号、统计与最近结果；恢复后下一帧必须使用更大的帧号，不得重复接受已经处理过的帧。
12. 空载荷或无法识别的快照返回 ErrBadSnapshot 且现有链不变；并发处理同一帧时只能有一个成功，其余返回 ErrFrameOrder，效果的应用次数不得重复累加。

硬约束：效果严格按固定顺序值处理，同序按标识升序，旁路效果不参与也不改变下游输入（顺序/确定性）；帧号、效果状态、应用次数与最近结果必须随快照完整往返，恢复后不得回退（快照/恢复）；效果总数受上限约束，超限失败关闭（上限/预算）；同一帧的并发处理必须原子，只能有一个结果生效（并发/原子）。

请交回旁路效果前后的下游输入值、效果重排后的实际处理序列，以及恢复前后帧号与效果计数的对照。

## 运行方式

```bash
go test ./...
```
