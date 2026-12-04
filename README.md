# batch60-go-safety-net-06

模块路径：`gsb/batch60-go-safety-net-06`
包名：`task`
实现文件：`ipsec_selector_arbiter.go`
用例目录：`tests/`

## 题面

一处站点到站点的加密隧道在调整安全策略后出现流量黑洞：发往同一网段的报文有时被更宽的选择器接走，有时干脆匹配不到；把已安装的选择器收窄后，原本被排除的端口又重新可用；还有一次安装动作只完成了一半，选择器停留在既非提议也非生效的中间形态。排查发现，重叠的流量选择器缺少统一的裁决顺序，选择器的状态推进与收窄约束也没有写死，租户流量因此无法稳定隔离。需要在模块 `gsb/batch60-go-safety-net-06` 的文件 `ipsec_selector_arbiter.go` 中实现包名 `task`、核心类型 `IpsecSelectorArbiter` 的流量选择器裁决器，覆盖提议、安装、收窄、撤回、五元组匹配、统计与快照。

公开接口：NewIpsecSelectorArbiter(cfg ArbiterConfig) *IpsecSelectorArbiter；Config() ArbiterConfig；Propose(spec SelectorSpec) error；Install(name string) error；Narrow(name string, spec SelectorSpec) error；Withdraw(name string) error；Select(tuple FiveTuple) (Selection, error)；Lookup(name string) (SelectorInfo, bool)；Stats() ArbiterStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 选择器名与源、目的前缀都必须非空且可解析；端口区间要么两端为 0 表示任意，要么起点至少为 1、终点不小于起点且不超过 65535；协议限定在 0 到 255。任何不合规的提议返回 ErrInvalidSelector 且不占用名额。
2. 同名选择器在提议或安装状态下都只能存在一份，重复提议返回 ErrSelectorExists；选择器总数受 MaxSelectors 限制，达到上限返回 ErrSelectorBudget，非正上限表示不限制，撤回后名额释放。
3. Install 只接受已提议的名字，未知名字返回 ErrSelectorNotFound；重复安装返回 ErrAlreadyInstalled；安装必须是一次完成的原子迁移，并发安装同名选择器只能有一个成功。
4. Select 只在已安装集合内匹配，没有匹配返回 ErrNoSelector；仅处于提议状态的选择器不参与匹配。
5. 匹配同时要求源地址落在源前缀、目的地址落在目的前缀、协议相等或选择器协议为 0、端口落在对应区间或区间为任意；五元组本身非法时（地址不可解析、协议越界、端口越界）返回 ErrInvalidTuple。
6. 多条已安装选择器覆盖同一五元组时，按前缀长度之和、协议明确程度、端口区间宽度依次比较，最具体者胜出；完全并列时以名字字典序最小者胜出，结果必须确定。
7. Narrow 只作用于已安装选择器：未安装返回 ErrNotInstalled，未知名字返回 ErrSelectorNotFound；新选择器的源前缀、目的前缀都必须落在原前缀内，协议不得从明确值变回任意，端口区间不得超出原区间，任何放宽返回 ErrWidenedSelector 且原选择器保持不变。
8. Withdraw 可移除提议或已安装的选择器，未知名字返回 ErrSelectorNotFound；撤回后名字可再次提议，已安装数量与提议数量同步减少。
9. Lookup 返回选择器当前生效的内容与是否已安装；只提议未安装时第二返回值为 false；未知名字为 false。
10. Stats 分别汇总提议中、已安装与已撤回的数量；安装只改变前两项，不改变已撤回计数。
11. 快照保留全部提议与已安装选择器、它们的插入顺序、配置上限与已撤回计数；恢复后匹配与收窄结果必须与恢复前一致，配置上限以快照为准；Restore 拒绝空载荷、空对象或无法识别的载荷并返回 ErrBadSnapshot，失败时不得部分覆盖现有选择器。

硬约束：安装与收窄必须原子生效，失败时原选择器一字不动（并发/原子）；选择器集合、插入顺序与配置上限必须随快照往返（快照/恢复）；同一五元组的裁决只由选择器内容决定，与安装先后无关（确定性/顺序）；选择器总数受上限约束，达到上限必须失败关闭（上限/预算）。

请交回重叠选择器的裁决结果、收窄前后的匹配差异，以及并发安装的成功与失败计数。

## 运行方式

```bash
go test ./...
```

模块路径 `gsb/batch60-go-safety-net-06`，根包 `task`，实现文件 `ipsec_selector_arbiter.go`。
