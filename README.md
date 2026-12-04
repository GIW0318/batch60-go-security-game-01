# batch60-go-safety-auth-03

模块路径：`gsb/batch60-go-safety-auth-03`
包名：`task`
实现文件：`saml_correlation_ledger.go`
用例目录：`tests/`

## 题面

认证请求与认证回执的关联在重复投递后发生错位：同一条回执被两个请求同时认领，已经消费的断言又出现在新的关联里；恢复快照后，已消费的请求还能重新匹配。需要在模块 `gsb/batch60-go-safety-auth-03` 的文件 `saml_correlation_ledger.go` 中实现包名 `task`、核心类型 `SamlCorrelationLedger` 的断言关联账本，负责请求登记、回执匹配、一次性消费与关联查询，保证每条断言凭据只被一个请求使用，并在任何读取路径上都能核对关联结果。

公开接口：NewSamlCorrelationLedger(cfg SamlLedgerConfig) *SamlCorrelationLedger；Config() SamlLedgerConfig；SetNow(now time.Time)；BeginRequest(requestID, relayState string) (SamlRequest, error)；Match(requestID, responseID, assertionID string) (SamlCorrelation, error)；Consume(requestID string) (SamlCorrelation, error)；LookupRequest(requestID string) (SamlRequest, bool)；LookupResponse(responseID string) (SamlCorrelation, bool)；AssertionConsumed(assertionID string) bool；Stats() SamlLedgerStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. BeginRequest 要求请求标识非空；重复标识返回 ErrRequestExists；超过 MaxRequests 返回 ErrRequestBudget；新请求状态 pending、版本 1，并记录中继状态与创建时刻。
2. Match 要求请求、回执、断言三个标识都非空，否则返回 ErrInvalidRequest；未知请求返回 ErrRequestUnknown，且不记录回执或断言。
3. 已消费请求不得再匹配，返回 ErrRequestConsumed。
4. pending 请求匹配未被使用的回执与断言后转为 matched，绑定两个标识并把版本加一。
5. 回执标识全局只能用一次：已被任何请求绑定或消费时返回 ErrResponseReplayed；断言标识同样只能用一次，已被绑定或消费时返回 ErrAssertionReplayed，同一标识不得被两个请求共同持有。
6. 已 matched 请求收到不同回执或不同断言时返回 ErrResponseMismatch，原绑定保持不变；同一回执重复投递必须返回 ErrResponseReplayed，不得改变状态，匹配失败也不得改变版本或消费时刻。
7. 回执先于请求到达时按未知请求处理，不得预绑定，也不得让之后建立的同名请求直接变成已消费。
8. Consume 未知请求返回 ErrRequestUnknown；pending 请求返回 ErrRequestNotMatched；已消费请求返回 ErrRequestConsumed。
9. Consume 成功把请求与断言转为已消费并记录消费时刻，版本加一；同一请求只能成功消费一次，断言此后不得再被任何请求使用。
10. LookupRequest 返回请求副本；LookupResponse 按回执标识返回已绑定关联；AssertionConsumed 只在断言真正消费后为真；未知标识返回 false，返回的记录不得反向修改账本。
11. Stats 返回请求总数、pending/matched/consumed 数、已绑定回执数与已消费断言数，计数以当前状态为准。
12. 快照必须保留请求状态、版本、绑定关系、消费时刻与两个一次性标识集合；恢复后已消费请求不得复活，已用回执或断言仍须拒绝；空载荷或无法识别的载荷返回 ErrBadSnapshot 且账本不变，恢复后的统计与查询结果必须与原账本一致。

硬约束：同一请求的匹配与消费必须原子，同一回执或断言只能被一个请求认领（并发/原子）；请求按 pending→matched→consumed 单向迁移，消费后不可回退（顺序/单调）；快照往返必须保留一次性标识集合，恢复后不得重新发放（快照/恢复）；请求总数受 MaxRequests 限制，超限失败关闭（上限/预算）。

请交回重复投递与乱序到达的拒绝结果、消费前后的关联表，以及恢复后已消费断言的核对结论。

## 运行方式

```bash
go test ./...
```
