# batch60-go-safety-net-11

模块路径：`gsb/batch60-go-safety-net-11`
包名：`task`
实现文件：`axfr_acl_guard.go`
用例目录：`tests/`

## 题面

某区域传送守护器把一次传送交给了一个不在允许网段内的来源，只因为权限规则表里存在一条更宽的子网匹配；另一个来源在允许规则被删掉后，仍凭先前授权继续把区域传完；未配置任何规则的区域默认也被放行。需要在模块 `gsb/batch60-go-safety-net-11` 的文件 `axfr_acl_guard.go` 中实现包名 `task`、核心类型 `AxfrAclGuard` 的区域传送访问控制：区域登记、访问权限策略维护、失败关闭判定、传送授权与状态迁移。

公开接口：NewAxfrAclGuard(cfg AxfrAclConfig) *AxfrAclGuard；Config() AxfrAclConfig；SetNow(unixSeconds int64)；AddZone(zone string) error；RemoveZone(zone string) error；AddRule(rule AxfrRule) error；RemoveRule(ruleID string) error；Evaluate(zone, source string) (AxfrDecision, error)；Begin(zone, source string) (Transfer, error)；Complete(transferID string) error；Abort(transferID string) error；Stats() AxfrStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 区域名去空白、转小写并去掉结尾点；空区域返回 ErrInvalidRequest，重复区域返回 ErrZoneExists，移除未知区域返回 ErrZoneNotFound。
2. 规则 ID 必须非空且唯一；规则区域必须是已登记区域或单独的通配符号 `*`；CIDR 必须可解析，前缀长度必须落在所属地址族范围内，否则返回 ErrInvalidRule；规则总数超过 MaxRules 返回 ErrRuleBudget，非正上限表示不限制。
3. 源地址必须是合法 IP，否则返回 ErrInvalidSource；区域未登记返回 ErrZoneNotFound。
4. 精确规则只对其区域生效，通配规则对所有区域生效；规则与来源的地址族必须一致，IPv4 规则不得匹配 IPv6 来源，反之亦然。
5. 拒绝规则优先于允许规则：任一命中拒绝即拒绝；否则任一命中允许即允许；没有任何命中时默认拒绝。
6. 每次区域或规则变更都推进访问控制代号；Begin 记录当时的代号。
7. Begin 被拒时返回 ErrTransferDenied 与拒绝状态，不占用待完成名额；获准时创建待完成传送，ID 由模块分配，并记录区域、来源、起始时刻与代号。
8. 待完成传送数量受 MaxPending 限制；达到上限返回 ErrPendingBudget 且不创建传送；非正上限表示不限制。
9. 区域或规则发生变更后，变更前签发的未完成传送立即作废；旧传送再次 Complete 返回 ErrStaleGrant，不得继续传完。
10. Complete 把待完成传送转为已传送，重复 Complete 成功且不重复计数；已中止返回 ErrTransferState，未知传送返回 ErrTransferNotFound；Abort 把待完成转为已中止，重复 Abort 成功。
11. 子网前缀越界或规则地址无法解析时必须按无效规则拒绝，失败关闭，不能退化成匹配全部来源；来源地址非法、规则缺失与区域未知同样一律拒绝。
12. 快照保留区域、规则、代号、待完成与已结束传送、累计计数与逻辑时刻；恢复空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有状态不变；Stats 返回区域数、规则数、待完成数、累计授权数、拒绝数、已传送数与作废数。

硬约束：失败关闭是默认语义，缺省、前缀越界、地址族不匹配与规则缺失都必须拒绝（失败关闭）；区域与规则变更、Begin、Complete 与快照必须原子，并发 Begin 不得突破待完成上限（并发/原子）；区域、规则、访问控制代号、传送状态与逻辑时刻必须随快照往返，恢复后旧传送不得重新变成可完成（快照/恢复）。

请交回缺省拒绝的判定、同一来源在允许与拒绝规则并存时的最终结论，以及待完成传送在规则变更前后的状态。

## 运行方式

```bash
go test ./...
```
