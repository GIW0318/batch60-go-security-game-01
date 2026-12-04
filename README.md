# batch60-go-safety-auth-09

模块路径：`gsb/batch60-go-safety-auth-09`
包名：`task`
实现文件：`webauthn_attestation_guard.go`
用例目录：`tests/`

## 题面

注册结果声明的是受信任的 attestation，但证书链末端并不是已登记的信任根，凭据仍进入可用状态；另一类认证器的 AAGUID 不在允许范围内，证书链校验通过后也被当成可信设备接受。攻击者还能自签与信任根同名的证书，让链末端看似由根签发；已撤销记录重新校验时又能回到可用状态。需要在模块 `gsb/batch60-go-safety-auth-09` 的文件 `webauthn_attestation_guard.go` 中实现包名 `task`、核心类型 `WebauthnAttestationGuard` 的 attestation 信任守卫，按信任策略、信任根集合与 AAGUID 允许列表裁决每条记录。

公开接口：NewWebauthnAttestationGuard(cfg AttestationPolicy) *WebauthnAttestationGuard；Config() AttestationPolicy；SetNow(now time.Time)；AddTrustRoot(root TrustRoot) error；RemoveTrustRoot(rootID string) error；SetAllowedAAGUIDs(aaguids []string) error；Register(credentialID, subjectID, aaguid, format string, chain []Certificate, flags AuthenticatorFlags) (AttestationRecord, error)；Verify(credentialID string) (AttestationRecord, error)；Revoke(credentialID string) error；Lookup(credentialID string) (AttestationRecord, bool)；List(subjectID string) []AttestationRecord；Stats() AttestationStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 凭据标识、主体标识、AAGUID 与声明类型去空白后使用；凭据或主体为空返回 ErrInvalidRequest；AAGUID 必须是 32 位十六进制字符并按小写归一，否则返回 ErrInvalidAAGUID；声明类型按小写比较且必须在策略允许集合内，否则返回 ErrUnsupportedFormat；新记录为待验证并记录登记时刻，重复凭据标识返回 ErrCredentialExists。
2. 待验证记录数受 MaxPendingAttestations 限制，达到上限返回 ErrAttestationBudget 且不产生记录，非正不限制；其余状态不占名额。
3. AddTrustRoot 要求 RootID、Subject 与 KeyID 都非空，重复 RootID 返回 ErrRootExists；RemoveTrustRoot 对未知根返回 ErrRootUnknown；移除信任根不回滚已信任记录，但此后校验不得再作锚点。
4. SetAllowedAAGUIDs 替换允许列表，条目按小写归一、去重并按字典序输出，非法条目返回 ErrInvalidAAGUID 且列表不变；空列表表示没有型号可信任；Config 返回当前策略与上限。
5. Verify 只处理待验证记录：链非空且不超过 MaxChainLength（非正不限制）、不含自签名证书、相邻证书的 Issuer 与 SignerKeyID 匹配上一级的 Subject 与 KeyID、末端由已登记信任根签发、AAGUID 在允许列表内、UP 为真、策略要求时 UV 为真；全部满足才置为已信任并记录 RootID 与验证时刻。
6. 任一校验失败都失败关闭：记录置为已拒绝并记录拒绝时刻，返回对应错误（ErrEmptyChain、ErrChainTooLong、ErrSelfSignedChain、ErrChainBroken、ErrUntrustedRoot、ErrAAGUIDNotAllowed、ErrUserPresenceRequired、ErrUserVerificationRequired）；已拒绝记录再次校验返回 ErrAttestationRejected。
7. 未知凭据返回 ErrAttestationNotFound；已信任记录重复校验返回 ErrAlreadyVerified；已撤销记录返回 ErrAttestationRevoked；声明类型被策略移除后，待验证记录校验失败；Lookup 与 List 返回副本，List 按凭据标识升序，且不改变状态；Stats 返回记录总数、各状态数、信任根数、允许条目数与成功/拒绝数。
8. Revoke 只接受已信任记录：待验证返回 ErrNotTrusted，已拒绝返回 ErrAttestationRejected，未知返回 ErrAttestationNotFound，重复撤销返回 ErrAlreadyRevoked；撤销后保留 RootID 与撤销时刻。
9. 即使自签名证书的 Subject 与 KeyID 与已登记信任根一致，也不得作为链末端放行；自签名 attestation 冒用信任根必须按链结构拒绝并进入已拒绝。
10. 信任根有效也不代表型号可接受；AAGUID 不在允许列表时仍必须拒绝，记录进入已拒绝。
11. 快照必须保留策略（含 UV 与两个上限）、信任根集合、AAGUID 允许列表、每条记录的声明类型、证书链、UP/UV 标志、状态、RootID、各时刻与成功/拒绝计数；恢复后待验证记录仍可裁决，已信任与已拒绝不回退，已撤销不复活，恢复后以快照策略为准；Restore 对空或无法识别载荷返回 ErrBadSnapshot 且状态不变。

硬约束：同一凭据的校验与撤销须一步完成，并发校验只能一个成功，其余请求看到裁决前后的状态（原子/快照）；状态只能沿未注册→待验证→已信任/已拒绝 单向推进，撤销仅限已信任且不可回退，证书链按叶到锚点顺序提交，链长度与待验证数量按上限失败关闭（顺序/预算）；策略、信任根、允许列表与记录状态随快照往返。

请交回两类拒绝的判定位置、并发校验成功数，以及恢复后待验证与已撤销记录的可见状态。

## 运行方式

```bash
go test ./...
```
