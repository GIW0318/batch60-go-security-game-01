# batch60-go-game-render-05

模块路径：`gsb/batch60-go-game-render-05`
包名：`task`
实现文件：`animation_blend_tree.go`
用例目录：`tests/`

## 题面

动画混合图在权重归一后给出的采样结果与配置的权重比例对不上：零权重的叶子分支仍然出现在采样里，并把其他分支的比例压低；把一条分支挂到自己的后代之下时，混合过程直接进入死循环；快照恢复后帧号回到旧值，下一次解析又接受了已经用过的帧。需要在模块 `gsb/batch60-go-game-render-05` 的文件 `animation_blend_tree.go` 中实现包名 `task`、核心类型 `AnimationBlendTree` 的动画混合树，负责节点登记、父子关系调整、叶子权重归一、帧序推进、相位查询与快照恢复。

公开接口：NewAnimationBlendTree(cfg BlendConfig) (*AnimationBlendTree, error)；Config() BlendConfig；AddNode(nodeID, parentID, clipID string, weight int) error；Reparent(nodeID, parentID string) error；RemoveNode(nodeID string) error；SetWeight(nodeID string, weight int) error；Resolve(frameID int64) (BlendResult, error)；Sample(nodeID string) (BlendSample, bool)；LeafOrder() []string；NodeInfo(nodeID string) (BlendNodeInfo, bool)；Phase() BlendPhase；Stats() BlendStats；Reset()；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. BlendConfig 的 MaxNodes 必须为正，否则返回 ErrInvalidConfig；节点标识与片段标识都不能为空，否则返回 ErrInvalidNode；权重为负返回 ErrBadWeight；重复节点返回 ErrNodeExists；父节点不存在返回 ErrParentNotFound。
2. 节点总数受 MaxNodes 限制，超过上限返回 ErrNodeBudget，已有节点、权重与相位都不变。
3. Reparent 把节点挂到指定父节点，空父节点表示改为根；节点不存在返回 ErrNodeNotFound，父节点不存在返回 ErrParentNotFound，挂到自身或自己的后代返回 ErrBlendCycle；根节点深度为一，子节点深度加一。
4. RemoveNode 删除节点及其全部后代，未知节点返回 ErrNodeNotFound；删除后叶子集合与统计立即反映新结构；NodeInfo 对未知节点返回 false。
5. SetWeight 只接受非负权重，未知节点返回 ErrNodeNotFound；任何成功的结构或权重变更都把相位置为混合中，并清除上一次解析留下的采样。
6. Resolve 的帧号必须严格递增，相同或更小的帧号返回 ErrFrameOrder 且不推进帧号、不改变相位与最近采样，只增加拒绝帧数。
7. 归一只针对叶子节点，内部节点的权重不参与；权重为零的叶子不进入采样、不占分母，其他叶子的归一比例不受其影响。
8. 归一结果以千分比表示，全部叶子之和必须恰好为一千；除不尽的余数按叶子顺序补到最后一个正权重叶子上；结果同时给出帧号、总权重、稳定标记与按叶子顺序排列的采样。
9. 叶子顺序按根节点标识升序、同级子节点标识升序做深度优先遍历；同一棵树在任何添加顺序下都必须得到相同的叶子顺序与采样顺序。
10. 没有任何正权重叶子时返回 ErrNoPositiveWeight，帧号不推进；成功解析后相位为已稳定；树初始为空闲，Reset 把结构、帧号、相位与统计全部清空，Stats 返回节点数、叶子数、解析帧数与拒绝帧数。
11. 快照必须保留节点、父关系、权重、节点上限、帧号、相位、统计与最近一次采样；恢复后下一次解析必须使用更大的帧号，不得重新接受快照之前的旧帧号。
12. 并发添加同一节点时只能有一个成功，其余返回 ErrNodeExists；并发调整父子关系与解析不得产生半个节点或互相矛盾的叶子顺序。

硬约束：解析结果与叶子顺序只由节点标识、父关系与权重决定，添加顺序和并发顺序不得改变结果（顺序/确定性）；帧号、相位与最近采样必须随快照完整往返，恢复后不得回退（快照/恢复）；节点总数受上限约束，超限失败关闭（上限/预算）；结构变更与解析必须原子，并发下只能有一个结果生效（并发/原子）。

请交回零权重叶子被排除后的归一权重表、把分支挂到后代时的拒绝结论，以及恢复前后帧号与相位的对照。

## 运行方式

```bash
go test ./...
```
