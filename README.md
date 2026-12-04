# batch60-go-safety-net-01

模块路径：`gsb/batch60-go-safety-net-01`
包名：`task`
实现文件：`http2_settings_sequencer.go`
用例目录：`tests/`

## 题面

本地设置还没有被对端确认，发送端就按新窗口发送了不合规的帧长；一条重复的确认把应用水位推进了两格；确认到达次序与发送次序不一致时，较旧的确认反而覆盖了较新的设置。结果是同一组设置在不同会话与节点上生效的值不同，流量控制窗口也无法复现，本地节点与对端记录不一致时更无法判断哪一帧设置已经生效。需要在模块 `gsb/batch60-go-safety-net-01` 的文件 `http2_settings_sequencer.go` 中实现包名 `task`、核心类型 `Http2SettingsSequencer` 的设置帧排序：发送登记、确认水位、生效设置合并以及快照恢复。

公开接口：NewHttp2SettingsSequencer(cfg Http2SettingsConfig) *Http2SettingsSequencer；Config() Http2SettingsConfig；Send(settings []Http2Setting) (uint64, error)；Acknowledge(sequence uint64) error；Frame(sequence uint64) (Http2SettingsFrame, bool)；Watermark() uint64；Effective() []Http2Setting；Pending() int；Stats() Http2SettingsStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. Send 要求设置项非空；标识必须在 1 到 6 之间且同一帧内不得重复；ENABLE_PUSH 只能取 0 或 1；INITIAL_WINDOW_SIZE 不得超过 2^31-1；MAX_FRAME_SIZE 必须在 16384 到 16777215 之间；不合法返回 ErrInvalidSetting 且不消耗序号。
2. 每次成功发送分配从 1 开始严格递增的序号，帧初始为待确认；Frame 返回设置副本，修改返回值不得影响内部记录。
3. Acknowledge 只接受已经发送过的序号；零序号或超过最后发送序号的确认返回 ErrUnknownSequence，且不改变任何状态。
4. 只有紧邻当前水位的下一个序号可以应用；应用后帧状态变为已应用，水位前移，帧内设置合并到生效表。
5. 重复确认已经应用的序号返回成功，但不得再次推进水位、不得增加已应用计数、不得重复合并设置。
6. 大于水位加一的确认返回 ErrOutOfOrder，不推进水位也不改变帧状态；较旧的确认在新确认之后到达时，水位不得回退，也不得把旧设置写回生效表。
7. 生效表按标识合并，后应用帧覆盖同标识的值，未出现的标识保留原值；Effective 按标识升序返回副本，从未应用过任何帧时返回空。
8. 待确认帧数量受 MaxPending 限制；达到上限时 Send 返回 ErrSettingsBudget 且不消耗序号；非正上限表示不限。
9. Pending 只统计待确认帧；Stats 报告已发送、待确认、已应用帧数与生效设置数；Frame 对未来序号或未发送序号返回 false。
10. 快照保存上限、序号计数、水位、每帧的设置与状态；恢复后水位、待确认集合、生效表、帧状态与统计必须一致，恢复后继续确认的帧不得被重复应用。
11. Restore 拒绝空载荷、非 JSON、版本不符、序号不连续、水位与帧状态矛盾或设置非法的快照，返回 ErrBadSnapshot 且现有状态不变。

硬约束：确认必须严格按发送顺序推进，重复与乱序确认都不得改变水位，这是设置回退防护的关键；帧状态、水位与生效表必须在同一临界区原子更新；待确认帧按上限失败关闭；快照恢复后序号与水位必须从原值继续，不能重置为 1；相同输入在任何确认顺序下都必须得到确定的生效表。

请交回确认水位推进前后的帧状态、待确认上限触发时的序号计数，以及恢复后仍可继续确认的待确认帧清单。

## 运行方式

```bash
go test ./...
```
