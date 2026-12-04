# batch60-go-game-av-02

模块路径：`gsb/batch60-go-game-av-02`
包名：`task`
实现文件：`av_drift_estimator.go`
用例目录：`tests/`

## 题面

播放器的音画在长时间运行后逐渐错位，画面比声音晚了几十毫秒，语音口型对不上；每次重新对齐又会让时间轴来回抖动，短时间内多次校正互相抵消。需要实现模块 `gsb/batch60-go-game-av-02` 中文件 `av_drift_estimator.go` 的包 `task` 与核心类型 `AvDriftEstimator`，负责按固定样本窗口估计媒体时钟与参考时钟的偏差，并只在偏差超过阈值时给出有上限的校正。

公开接口：NewAvDriftEstimator(cfg AvDriftConfig) *AvDriftEstimator；Config() AvDriftConfig；Observe(mediaMicros, referenceMicros int64) error；Flush() (DriftReport, error)；Reset() error；NoteGap(gapMicros int64) error；Pending() int；State() DriftState；TotalCorrectionMicros() int64；Stats() DriftStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 偏差取参考时钟减媒体时钟的有符号微秒值；两个时间戳任一为负返回 ErrInvalidRequest，且不写入样本，也不增加累计样本数。
2. 样本按固定窗口累积；窗口未满时调用 Flush 返回 ErrWindowNotReady，不改变状态，也不增加成窗计数，缓冲保持原样。
3. 窗口满后按窗口内偏差的算术平均估计；绝对值不超过阈值时状态为已同步，校正量为零，该窗口仍计一次成窗；阈值比较按有符号值取绝对值，等于阈值仍算已同步。
4. 平均偏差超过阈值时状态为已校正，校正量取平均偏差并按 MaxCorrectionMicros 截断；该上限非正表示不截断，校正符号必须与平均偏差一致。
5. 每次 Flush 只消费当前窗口；消费后待处理样本归零，紧接着再次 Flush 返回 ErrWindowNotReady，后到的样本不得被算进已消费窗口。
6. 校正量可正可负，累计校正量按每次实际给出的校正量相加，不得按窗口重置，也不得因为一次反向偏差把累计值抹掉；窗口消费后不得回滚已经给出的校正。
7. Stats 返回累计样本数、成窗数、校正次数、超阈值次数、间隙次数与复位次数，计数只增不减，报告本身不修改历史计数以外的内容。
8. Reset 只丢弃尚未成窗的样本并把状态置为已同步，不改变累计校正量与历史计数；复位后的窗口必须重新积满才能 Flush，复位次数加一。
9. NoteGap 要求间隙为正数，否则返回 ErrInvalidRequest；间隙会丢弃当前未成窗样本并把状态拉回已同步，间隙超过 MaxGapMicros 时还记一次大间隙。
10. 同一窗口内并发 Observe 与 Flush 必须原子，Flush 看到的样本数必须是某个一致时刻的数量；并发的 Flush 不得重复消费同一批样本，任何一次 Observe 要么完整进入当前窗口，要么完整进入下一个窗口。
11. 快照保留未成窗样本、累计校正量、状态与全部计数；恢复后继续观察得到的窗口与未中断时完全一致；空载荷或不可识别载荷返回 ErrBadSnapshot 且现有状态不变。
12. 相同样本序列与相同配置在任意调用顺序下必须产生相同的报告，报告不得依赖真实时钟、随机数或外部设备，两个独立实例处理同一序列也必须得到相同均值与校正。

硬约束：并发/原子性，观察与成窗必须落在同一临界区内，不能让一次观察跨越两个窗口；快照/恢复，窗口内容、累计校正量与计数必须往返一致，恢复后继续观察不能重放已消费样本；确定性/顺序，相同输入序列必须给出相同均值与校正符号，不依赖调用者先后；上限/预算，每次校正受 MaxCorrectionMicros 约束，窗口样本数受 WindowSamples 约束。

请交回超阈值窗口的校正符号与截断结果、复位前后窗口积满所需样本数，以及快照恢复后继续观察得到的首个报告。

## 运行方式

```bash
go test ./...
```
