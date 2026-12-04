# batch60-go-safety-net-10

模块路径：`gsb/batch60-go-safety-net-10`
包名：`task`
实现文件：`chain_path_builder.go`
用例目录：`tests/`

## 题面

同一叶证书在两条候选路径上分别命中不同中间证书后，构建结果把交叉签名的同一份证书放了两次；另一些请求沿着签发关系绕回自身，却仍被当成有效链返回。使用方还发现，过期中间证书被静默替换成另一条路径，最短链和同长链的先后顺序每次都不一样，运维侧无法判断哪条链才是当前应选的路径。需要在模块 `gsb/batch60-go-safety-net-10` 的文件 `chain_path_builder.go` 中实现包名 `task`、核心类型 `ChainPathBuilder` 的证书链路径构建与选择：证书登记、信任锚维护、候选链构建、最短链选择与链校验。

公开接口：NewChainPathBuilder(cfg ChainConfig) *ChainPathBuilder；Config() ChainConfig；SetNow(unixSeconds int64)；AddCertificate(cert Certificate) error；RemoveCertificate(certID string) error；SetTrustAnchors(ids []string) error；TrustAnchors() []string；BuildChains(leafID string) ([]ChainPath, error)；SelectChain(leafID string) (ChainPath, error)；ValidateChain(ids []string) error；Stats() ChainStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 证书的 ID、Subject、Issuer 与 KeyID 都必须非空，NotAfter 必须严格大于 NotBefore，否则返回 ErrInvalidCertificate；重复 ID 返回 ErrCertificateExists。
2. 信任锚只能用已登记的证书 ID 指定；整批替换并在内部去重、排序；未知 ID 返回 ErrCertificateNotFound，空白项返回 ErrInvalidRequest；移除证书时同步移除其信任锚标记。
3. 构建时叶 ID 为空返回 ErrInvalidRequest，未知返回 ErrCertificateNotFound；没有任何可用候选链返回 ErrNoValidChain。
4. 证书在当前逻辑时刻满足 NotBefore 小于等于当前时刻且当前时刻小于 NotAfter 才算有效；过期或尚未生效的证书不得进入链，叶证书本身无效时同样返回 ErrNoValidChain。
5. 链从叶证书开始，沿 Issuer 找到 Subject 相同的下一张证书，直到当前证书 ID 属于信任锚集合；信任锚证书计入链尾，叶证书本身是信任锚时链只含一张。
6. 链长不得超过 MaxDepth；MaxDepth 非正时按 8 处理；超过上限的候选链直接丢弃。
7. BuildChains 返回全部有效链，短链在前；长度相同的链按各证书 ID 用大于号连接后的字典序排列。
8. SelectChain 返回 BuildChains 的第一条；没有候选返回 ErrNoValidChain；每次成功选择只增加选择计数，不额外增加构建计数。
9. ValidateChain 检查显式给出的序列：空序列返回 ErrInvalidRequest，未知 ID 返回 ErrCertificateNotFound，签发关系断开、未落在信任锚或长度超限返回 ErrChainInvalid，任一证书失效返回 ErrCertificateExpired。
10. 同一证书身份由 Subject 与 KeyID 共同确定；一张链里同一身份只能出现一次，交叉签名产生的两个证书副本不得同时入链，出现重复身份的候选链必须丢弃。
11. 签发关系成环时，环上的候选链必须丢弃，不得返回，也不得让整次构建失败。
12. 快照保留证书、信任锚、逻辑时刻与构建选择计数；恢复空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有状态不变；Stats 返回证书数、信任锚数、构建数与选择数。

硬约束：并发登记、构建与快照只能看到完整状态，不得读到半张证书或半组信任锚（并发/原子）；候选链的顺序与选择结果必须只由证书内容与 ID 决定，同一输入在任何调用顺序下都相同（确定性/顺序）；证书、信任锚、逻辑时刻与计数必须随快照往返，恢复后不得丢失过期判断所依赖的时刻（快照/恢复）。

请交回最短链与同长链的选择顺序、过期证书被排除后的候选数，以及恢复前后同一叶证书得到的链列表。

## 运行方式

```bash
go test ./...
```
