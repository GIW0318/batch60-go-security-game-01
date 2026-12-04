# batch60-go-safety-auth-02

模块路径：`gsb/batch60-go-safety-auth-02`
包名：`task`
实现文件：`logout_token_ledger.go`
用例目录：`tests/`

## 题面

登出令牌在被消费之后仍能再次触发会话撤销，已过期的令牌在恢复快照后也会被当成新令牌接收；同一标识换一个签发方重放时，原签发方的消费记录还会被覆盖。需要在模块 `gsb/batch60-go-safety-auth-02` 的文件 `logout_token_ledger.go` 中实现包名 `task`、核心类型 `LogoutTokenLedger` 的登出令牌账本，按签发方与令牌标识记录签发、消费和过期三种状态，并守住单点认证会话的撤销边界，账本必须在令牌被消费、过期或重复出现时给出稳定且可核查的结论。

公开接口：NewLogoutTokenLedger(cfg LogoutLedgerConfig) *LogoutTokenLedger；Config() LogoutLedgerConfig；SetNow(now time.Time)；RecordIssued(issuer, jti string, expiresAt time.Time) error；Consume(issuer, jti string) error；Lookup(issuer, jti string) (LogoutTokenRecord, bool)；Sweep() int；IssuerCount(issuer string) int；Stats() LogoutLedgerStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 签发方与令牌标识都必须非空，到期时刻必须严格晚于模块时钟，否则返回 ErrInvalidRequest。
2. 新令牌状态为 issued，记录签发时刻与到期时刻；同一签发方同一标识在 issued 状态重复签发视为成功，保留首次签发时刻与到期时刻。
3. 已消费或已过期的标识不得重新签发，返回 ErrTokenReplayed。
4. Consume 遇到未知标识返回 ErrTokenUnknown，遇到已消费标识返回 ErrTokenReplayed，遇到已过期标识返回 ErrTokenExpired。
5. Consume 在模块时钟达到或超过到期时刻时把记录转为 expired，返回 ErrTokenExpired，不得记为已消费。
6. 成功消费把状态转为 consumed 并记录消费时刻，同一标识只能成功一次。
7. 同一令牌标识在不同签发方下是两条独立记录，一个签发方的消费、过期或重放不得改变另一个签发方的记录；换签发方重放未在该签发方签发的标识必须按未知处理，查询也按签发方隔离。
8. Sweep 把所有已签发且到期时刻不晚于模块时钟的记录转为 expired，返回本次状态变化数；已消费记录不受影响。
9. 账本按 MaxEntries 限制保留记录总数；新增记录超过上限返回 ErrLedgerBudget 且不写入；已有 issued 记录的重复签发仍视为成功；已消费与已过期记录仍占用名额。
10. Lookup 返回记录副本；IssuerCount 返回某签发方的记录数；未知标识返回 false，未知签发方返回 0，副本之外的内部状态不可见。
11. Stats 返回 issued、consumed、expired 数量与不同签发方数量；状态统计只按当前状态计数，签发方数量按仍保留记录的签发方计算。
12. 快照必须保留三种状态、签发/到期/消费时刻与上限；恢复后已消费标识仍拒绝重放，已过期标识仍拒绝消费；空载荷或无法识别的载荷返回 ErrBadSnapshot 且账本不变，恢复后的记录上限仍按原值继续生效。

硬约束：同一标识的消费必须原子，重复消费只能有一个成功（并发/原子）；同一签发方同一标识的重复签发必须幂等并保留首次记录（幂等/顺序）；状态从 issued 到 consumed 或 expired 后不可回退（顺序/单调）；记录总数受 MaxEntries 限制，超限失败关闭（上限/预算）。

请交回重复登出令牌的拒绝结果、过期令牌的状态迁移记录，以及恢复前后已消费集合的对照。

## 运行方式

```bash
go test ./...
```
