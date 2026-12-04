# batch60-go-safety-auth-07

模块路径：`gsb/batch60-go-safety-auth-07`
包名：`task`
实现文件：`par_request_registry.go`
用例目录：`tests/`

## 题面

授权请求被推到认证前端后，同一个 request_uri 被第二个调用方领取并换到了令牌；已经领取过的地址再次提交仍然成功；服务重启后领取状态丢失，地址又能被重新领取。request_uri 必须与原调用方凭据绑定并且只能领取一次：签发时记录调用方与绝对到期时刻，领取与消费各只允许一次，跨调用方一律拒绝。需要在模块 `gsb/batch60-go-safety-auth-07` 的文件 `par_request_registry.go` 中实现包名 `task`、核心类型 `ParRequestRegistry` 的推送授权请求登记：签发、领取、消费、撤回、到期清扫与快照恢复。

公开接口：NewParRequestRegistry(cfg ParConfig) *ParRequestRegistry；Config() ParConfig；SetNow(now time.Time)；Issue(clientID string, scope []string) (ParRequest, error)；Claim(requestURI, clientID string) (ParRequest, error)；Consume(requestURI, clientID string) (ParRequest, error)；Withdraw(requestURI string) error；Lookup(requestURI string) (ParRequest, bool)；SweepExpired() int；Stats() ParStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 调用方标识必须非空；范围条目去掉首尾空白后不得为空，重复条目只保留一份，并按字典序固定输出，保证同一组范围在任何顺序下得到同一结果。
2. 签发时生成确定性的 request_uri：由调用方标识与单调递增序号组成，同一登记实例内不得重复；存活期取配置值，到期时刻为签发时刻加存活期，必须为正。
3. 每个调用方同时处于已签发或已领取的请求数受 MaxPendingPerClient 限制，达到上限返回 ErrParBudget 且不产生登记；非正上限表示不限制。
4. Claim 只接受已签发的请求；未知 request_uri 返回 ErrRequestUnknown，调用方不一致返回 ErrClientMismatch，已领取返回 ErrRequestClaimed，已消费返回 ErrRequestConsumed，已撤回返回 ErrRequestWithdrawn，已到期返回 ErrRequestExpired。
5. Claim 成功把状态推进为已领取并记录领取时刻；同一 request_uri 重复领取必须失败，不能刷新到期时刻，也不能改变调用方归属。
6. Consume 要求请求已由同一调用方领取；未领取返回 ErrRequestNotClaimed，其余错误与 Claim 一致；成功后状态推进为已消费并记录消费时刻。
7. Consume 只能成功一次；已消费的请求再次消费返回 ErrRequestConsumed，已到期的请求在领取和消费时都失败关闭。
8. 到期时刻等于当前时刻即视为已到期；SweepExpired 把已到期且仍处于已签发或已领取的请求转为到期墓碑并返回条数，重复清扫返回 0，已消费与已撤回的记录不被清扫。
9. Withdraw 只能撤回已签发或已领取的请求；成功后状态为已撤回，之后的领取与消费都返回 ErrRequestWithdrawn；撤回已消费返回 ErrRequestConsumed，撤回未知地址返回 ErrRequestUnknown，重复撤回返回 ErrRequestWithdrawn。
10. Lookup 返回登记副本，包括调用方、范围、状态与两个时刻；Lookup 与 Stats 都不改变状态。Stats 返回各状态计数与待处理数（已签发加已领取）。
11. 快照必须保留序号、每个请求的调用方归属、范围、状态与绝对到期时刻；恢复后的序号必须从原值继续递增，新签发的 request_uri 不得与恢复前已发出的地址重复，已领取与已消费状态不得回退。
12. Restore 不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot 且现有内容不变；Config 返回构造时的存活期与上限。

硬约束：领取与消费必须各自原子完成，同一 request_uri 的并发领取只能有一个成功，其余请求看到的状态必须是领取前或领取后（并发/原子）；待处理数按调用方计数，达到上限必须失败关闭（上限/预算）；请求状态、序号与绝对到期时刻必须随快照往返，恢复后不得重新发放旧地址（快照/恢复）；范围输出顺序只由内容决定，与提交顺序无关（确定性）。

请交回同一地址在领取前后的状态迁移、到期边界上的失败结论，以及快照恢复后新签发地址与旧序号的关系。

## 运行方式

```bash
go test ./...
```
