# batch60-go-game-av-03

模块路径：`gsb/batch60-go-game-av-03`
包名：`task`
实现文件：`ducking_priority_arbiter.go`
用例目录：`tests/`

## 题面

剧情语音播放时背景音乐和脚步没有让位，语音结束之后被压低的音轨又停在低增益，没有回到原来的音量；同一段对白连续出现时，已经结束的闪避还会把后续音轨继续压住。需要在模块 `gsb/batch60-go-game-av-03` 的文件 `ducking_priority_arbiter.go` 中实现包 `task` 与核心类型 `DuckingPriorityArbiter`，按分组和优先级决定哪些音轨被压低，并在闪避结束后恢复基础增益。

公开接口：NewDuckingPriorityArbiter(cfg DuckingConfig) *DuckingPriorityArbiter；Config() DuckingConfig；AddTrack(trackID, groupID string, priority int, baseGainMilli int32) error；RemoveTrack(trackID string) error；BeginDuck(trackID string) (DuckReport, error)；EndDuck(trackID string) (DuckReport, error)；GainOf(trackID string) (int32, error)；StateOf(trackID string) (TrackState, error)；ActiveDucks() []string；State() ArbiterState；Stats() DuckingStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 音轨标识与分组标识必须非空，基础增益取 0 到 1000 的千分比，0 表示静音、1000 表示原样，优先级不得为负；非法输入返回 ErrInvalidRequest。
2. 同一分组内音轨标识唯一，重复登记返回 ErrTrackExists；MaxTracks 为正时超过上限返回 ErrTrackBudget，非正表示不限制。
3. 闪避只影响同组中优先级严格更低的音轨；更高优先级与其它分组保持原增益，同组之外的同名音轨也不受影响。
4. 同一音轨重复开始闪避返回 ErrAlreadyDucking；未处于闪避状态的音轨结束闪避返回 ErrNotDucking，未知标识同样返回 ErrInvalidRequest。
5. 开始闪避时，受影响的低优先级音轨目标增益为基础增益减去 DuckAmountMilli，低于 MinGainMilli 时取下限；返回报告按音轨标识升序列出每条受影响音轨的前后增益，未变化的音轨不得出现在列表里。
6. 多条高优先级音轨同时闪避同一低优先级音轨时，压低只按一次计算，不得叠加多次减量，目标增益只由当前仍活动的更高优先级音轨决定。
7. 结束其中一条闪避时，只要仍有更高优先级音轨处于闪避，低优先级音轨必须保持被压低；全部更高优先级闪避结束后才回到基础增益，基础增益在登记时固定，结束闪避不得用压低后的当前值当作新的基础增益。
8. 音轨状态按空闲、已闪避、已恢复迁移；移除正在闪避的音轨等同于先结束它的闪避，再删除登记；移除不存在的音轨返回 ErrTrackNotFound，移除后同名音轨可以重新登记。
9. ActiveDucks 按音轨标识排序返回当前处于闪避的高优先级音轨；Stats 返回登记数、活动闪避数、被压低音轨数与恢复次数，恢复次数按真正回到基础增益的音轨条数累计。
10. 快照保留分组、优先级、基础增益、活动闪避与音轨状态；恢复后继续开始或结束闪避的结果与未中断时一致，且不依赖真实时钟或外部音频设备；空载荷或不可识别载荷返回 ErrBadSnapshot 且现有状态不变。
11. 并发开始与结束闪避必须原子：同一音轨并发开始时只能有一个成功，重复者得到 ErrAlreadyDucking；并发的增益读取不得看到半更新的分组，并发的结束请求不得把仍由其它音轨持有的压低状态提前清掉。
12. 同一组合同一优先级的多条音轨都可以各自开始闪避，但互相之间不得产生压低效果，各自保持登记时的基础增益。

硬约束：顺序/原子，同一音轨的开始与结束必须串行生效，报告里的前后增益必须来自同一时刻；快照/恢复，活动闪避、分组、基础增益与音轨状态必须往返一致；上限/预算，登记数受 MaxTracks 限制，压低后的增益不得低于 MinGainMilli。

请交回一条高优先级音轨开始闪避后同组低优先级音轨的增益变化、叠加闪避结束一条后的活动集合，以及快照恢复后继续结束闪避得到的状态。

## 运行方式

```bash
go test ./...
```
