# batch60-go-safety-net-04

模块路径：`gsb/batch60-go-safety-net-04`
包名：`task`
实现文件：`starttls_downgrade_guard.go`
用例目录：`tests/`

## 题面

对端在问候里没有宣告 STARTTLS，投递仍然按明文发出；握手失败后连接被继续用于明文投递；策略改成必须加密之后，已经建立的旧连接依然可以明文发送。这些情况让加密要求形同虚设，也无法从连接状态判断一次投递是否受保护；连接状态与实际保护强度不一致时，审计也无法证明投递是否加密。需要在模块 `gsb/batch60-go-safety-net-04` 的文件 `starttls_downgrade_guard.go` 中实现包名 `task`、核心类型 `StarttlsDowngradeGuard` 的投递策略看护：对端登记、策略设置、连接打开、加密协商、投递判定以及快照恢复。

公开接口：NewStarttlsDowngradeGuard(cfg StarttlsConfig) *StarttlsDowngradeGuard；Config() StarttlsConfig；RegisterPeer(host string, extensions []string) error；SetPolicy(host string, policy EncryptionPolicy) error；Peer(host string) (PeerInfo, bool)；Open(connectionID, host string) error；StartTLS(connectionID string, handshakeOK bool) error；Deliver(connectionID string) error；Close(connectionID string) error；Connection(connectionID string) (ConnectionInfo, bool)；Stats() StarttlsStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. RegisterPeer 要求主机名非空，重复登记返回 ErrPeerExists；扩展名去掉首尾空白、统一大写、去重并按字典序保存；Peer 返回扩展副本，修改副本不得影响内部记录。
2. 新登记对端使用默认策略；默认策略未设置或无法识别时按可选加密处理。
3. SetPolicy 只接受 optional 或 required，其他值返回 ErrInvalidRequest；未知对端返回 ErrPeerUnknown；策略更新后新打开的连接立即按新策略判定。
4. Open 要求连接标识与主机名非空，主机未登记返回 ErrPeerUnknown，连接标识重复返回 ErrConnectionExists；新连接处于明文状态。
5. StartTLS 只对明文连接有效；未知连接返回 ErrConnectionNotFound，已拒绝连接返回 ErrConnectionRejected，已加密连接返回 ErrConnectionState。
6. 对端未宣告 STARTTLS 时，要求加密的对端连接必须转为已拒绝并返回 ErrStarttlsUnavailable，不得继续明文投递。
7. 握手成功把连接转为已加密，此后投递允许；握手失败时，要求加密的对端必须转为已拒绝并返回 ErrTlsHandshake，可选加密的对端保持明文。
8. Deliver 遇到已拒绝连接返回 ErrConnectionRejected；明文连接在要求加密的策略下必须转为已拒绝并返回 ErrPlaintextRefused，不得计入投递。
9. 可选加密策略下，明文连接允许投递；已加密连接无论策略如何都允许投递；每次成功投递计入累计投递数。
10. Close 移除连接，未知连接返回 ErrConnectionNotFound；关闭后的连接不得再计入打开、已加密或已拒绝数；Stats 报告对端数、当前打开连接数、已加密数、已拒绝数与累计投递数。
11. 快照保存默认策略、对端扩展与策略、连接状态与投递计数；恢复后连接状态、策略和统计必须一致；Restore 拒绝空载荷、非 JSON、版本不符、重复主机或连接、非法策略、连接指向未知主机的快照，返回 ErrBadSnapshot 且现有状态不变。

硬约束：策略判定必须在投递前完成，缺少加密能力或握手失败时必须失败关闭；连接状态迁移与投递计数必须原子；快照必须保留对端策略、连接状态与投递计数，恢复后不得把已拒绝连接改回明文可用；扩展列表的规范化结果必须确定。

请交回强制加密时明文投递的拒绝计数、握手失败后的连接状态，以及恢复快照后仍保持加密与拒绝状态的连接清单。

## 运行方式

```bash
go test ./...
```
