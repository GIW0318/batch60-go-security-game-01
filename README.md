# batch60-go-safety-auth-13

模块路径：`gsb/batch60-go-safety-auth-13`
包名：`task`
实现文件：`cert_subject_binding.go`
用例目录：`tests/`

## 题面

证书续期之后，持有旧版本证书的调用方仍能继续写入绑定主体；通配符主体被拿去匹配多级域名，越过了单层边界；续期与撤销同时发生时，两个动作都报告成功，绑定状态互相覆盖。需要在模块 `gsb/batch60-go-safety-auth-13` 的文件 `cert_subject_binding.go` 中，以包名 `task` 实现核心类型 `CertSubjectBinding`，负责主体绑定、版本续期、写入授权、撤销、主体匹配与状态统计。绑定记录的版本是写入门槛，主体模式是主机门槛，两道门槛必须同时满足；续期次数与已用版本要能从快照中还原；外卡只覆盖左侧一个域名层级，裸域和更深的子域都不在覆盖范围内；撤销后绑定保持终态，任何旧版本都不能借恢复重新获得写入能力。

公开接口：NewCertSubjectBinding(cfg BindingConfig) *CertSubjectBinding；Config() BindingConfig；SetNow(now time.Time)；Bind(accountID, subject string, version int) (SubjectBinding, error)；Renew(accountID string, fromVersion, toVersion int, newSubject string) (SubjectBinding, error)；Authorize(accountID string, version int, host string) error；Revoke(accountID string, version int) error；Lookup(accountID string) (SubjectBinding, bool)；SubjectMatches(pattern, host string) bool；Stats() BindingStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

故障与边界：
1. Bind 要求账号与主体非空、版本为正；主体只能是完整域名或以星号加点开头的外卡形式，其他形式返回 ErrInvalidRequest。
2. 账号没有记录时才能建立绑定；已有活动绑定返回 ErrBindingExists，已撤销绑定返回 ErrBindingRevoked。
3. SubjectMatches 对完整域名做大小写不敏感的精确比较；外卡只匹配恰好一个左侧域名层级，不匹配裸域也不跨越多层。
4. Authorize 要求账号存在、绑定未撤销、版本等于当前版本、主机匹配主体；未知账号返回 ErrBindingNotFound，已撤销返回 ErrBindingRevoked，旧版本返回 ErrStaleVersion，主机不匹配返回 ErrSubjectMismatch。
5. 成功的 Authorize 增加允许计数；版本过期或主机不匹配增加拒绝计数；参数为空或版本非正返回 ErrInvalidRequest。
6. Renew 要求 fromVersion 等于当前版本，否则返回 ErrVersionConflict；toVersion 必须大于 fromVersion，否则返回 ErrInvalidRequest；已撤销绑定返回 ErrBindingRevoked。
7. Renew 将绑定推进到新版本并立即让旧版本失效；newSubject 为空表示沿用原主体，非空则必须通过主体校验并整体替换。
8. 每个绑定的续期次数受 MaxRenewalsPerBinding 限制；达到上限返回 ErrRenewalBudget 且版本与主体都不变；非正上限表示不限制。
9. Revoke 只接受当前版本；旧版本返回 ErrStaleVersion；当前版本重复撤销视为成功；已撤销绑定不能再续期、不能再建立新绑定。
10. Lookup 返回账号当前绑定，包括已撤销记录；未知账号返回 false。
11. Stats 返回账号数、活动数、已撤销数、续期总数、允许写入数与拒绝写入数。
12. 快照必须保留主体、当前版本、已用续期次数、状态、各时刻与配置；恢复后旧版本仍然是过期状态；空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有内容不变；Config 返回构造时的续期上限。

硬约束：同一 fromVersion 的并发续期只能有一个赢家，其余返回 ErrVersionConflict（并发/原子）；续期与撤销必须线性化，不能同时成功（顺序/原子）；续期次数是绑定级预算，达到上限必须失败关闭（上限/预算）；版本、主体、状态与计数必须随快照往返，恢复后不得让旧版本重新可写（快照/恢复）。

请交回旧版本在续期后的拒绝原因、通配符主体的匹配边界，以及恢复后各账号的当前版本号。

## 运行方式

```bash
go test ./...
```
