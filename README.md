# batch60-go-safety-net-07

模块路径：`gsb/batch60-go-safety-net-07`
包名：`task`
实现文件：`allowed_ips_replacer.go`
用例目录：`tests/`

## 题面

一条加密隧道的对端地址集合更新之后，部分前缀在两个对端之间来回易手：更换其中一个对端的地址块时，另一个对端仍在使用的地址块被悄悄接管；另一次替换在写到一半时失败，旧地址块丢了，新地址块只生效了一部分，租户流量落到了错误的对端，不同对端的流量也无法稳定隔离。审计发现，地址块没有唯一的归属约束，整组替换也不是原子提交，快照里还缺少每个对端的修订号。需要在模块 `gsb/batch60-go-safety-net-07` 的文件 `allowed_ips_replacer.go` 中实现包名 `task`、核心类型 `AllowedIpsReplacer` 的对端地址集合替换器，覆盖对端登记、移除、整组替换、归属查询、地址块读取、校验、统计与快照。

公开接口：NewAllowedIpsReplacer(cfg AllowedIPsConfig) *AllowedIpsReplacer；Config() AllowedIPsConfig；AddPeer(peerID string) error；RemovePeer(peerID string) error；Replace(peerID string, blocks []string) (PeerAssignment, error)；Owner(block string) (string, bool)；Blocks(peerID string) ([]string, error)；Validate(blocks []string) error；Stats() ReplacerStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 对端标识必须非空；重复登记返回 ErrPeerExists，移除未知对端返回 ErrPeerNotFound，空标识统一返回 ErrInvalidPeer。
2. 地址块必须是可解析的前缀；保存前去掉首尾空白并把主机位清零，按字符串升序返回。
3. 同一对端的一组地址块不得重复、不得互相包含，违反返回 ErrInvalidBlock；单个对端的地址块数量受 MaxBlocksPerPeer 限制，超限返回 ErrBlockBudget，非正上限表示不限制；Validate 对不合规集合返回 ErrInvalidBlock，对合规集合返回 nil。
4. Replace 必须是整组原子提交：任意一块校验失败或超限，旧地址集合与修订号都保持不变；成功提交后修订号加一，返回本次生效的地址集合。
5. 空集合是合法的替换，表示清空该对端的全部地址块，修订号同样加一。
6. 同一地址块只能归属一个对端；替换时若新地址块与另一个对端的地址块相同或互相包含，返回 ErrBlockOwned，且两个对端的地址集合都保持不变。
7. Owner 接受单个地址或前缀，返回覆盖它的对端；没有覆盖时第二值为 false；输入不可解析也返回 false。
8. Blocks 对未知对端返回 ErrPeerNotFound，对已知对端返回排序后的副本，调用方修改返回值不得影响内部状态。
9. RemovePeer 移除对端并释放其地址块；释放后的地址块可被其他对端重新声明，移除一个对端不影响其他对端的地址集合。
10. Stats 汇总对端数、已分配地址块数与成功替换次数；清空与重新替换都计入替换次数。
11. 快照保留每个对端的地址块、修订号、全局替换次数与单对端上限；恢复后 Blocks、Owner 与下一次替换的修订号必须与恢复前衔接；Restore 拒绝空载荷、空对象或无法识别的载荷并返回 ErrBadSnapshot，失败时不得部分覆盖。

硬约束：Replace 必须原子生效，失败时旧集合、修订号与替换计数都不变（并发/原子）；地址集合、修订号与上限必须随快照往返（快照/恢复）；同一地址块的归属在任意并发替换下都只能有一个对端（并发/归属）；地址块数量受上限约束，超限必须失败关闭（上限/预算）。

请交回同一地址块的归属结论、整组替换前后的修订号，以及并发替换后最终地址集合的大小。

## 运行方式

```bash
go test ./...
```

模块路径 `gsb/batch60-go-safety-net-07`，根包 `task`，实现文件 `allowed_ips_replacer.go`。
