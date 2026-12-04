# batch60-go-safety-auth-10

模块路径：`gsb/batch60-go-safety-auth-10`
包名：`task`
实现文件：`totp_step_window.go`
用例目录：`tests/`

## 题面

双因素认证的动态码在同一个时间步被重复提交仍然验证成功；把时钟回拨后，已经消费过的旧时间步又能再次通过；未来的时间步也能提前提交。时间步窗口必须按凭据维护单调的消费水位：每个时间步最多接受一次，水位以下一律拒绝，未来步与窗口外的步都失败关闭。需要在模块 `gsb/batch60-go-safety-auth-10` 的文件 `totp_step_window.go` 中实现包名 `task`、核心类型 `TotpStepWindow` 的时间步窗口：凭据登记、时间步计算、接受、消费、待处理清扫与快照恢复。

公开接口：NewTotpStepWindow(cfg TotpConfig) *TotpStepWindow；Config() TotpConfig；SetNow(now time.Time)；CurrentStep() int64；Track(credentialID string) error；Submit(credentialID string, step int64) (StepRecord, error)；Verify(credentialID string, step int64) (StepRecord, error)；Lookup(credentialID string) (CredentialState, bool)；SweepExpired() int；Stats() StepStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 凭据标识必须非空并去掉首尾空白；Track 登记凭据，重复登记同一凭据视为成功；未登记的凭据提交或消费返回 ErrCredentialUnknown。
2. CurrentStep 用当前时刻的 Unix 纳秒除以步长取整，步长必须为正；窗口向前允许 WindowBefore 步、向后允许 WindowAfter 步，两者都不得为负。
3. Submit 要求时间步落在当前步减 WindowBefore 到当前步加 WindowAfter 的闭区间内；低于下界返回 ErrStepOutsideWindow，高于上界返回 ErrStepFuture。
4. Submit 还要求时间步高于该凭据的消费水位；低于或等于水位返回 ErrStepReplayed；水位初始为负无穷，只接受严格更大的步。
5. Submit 成功把该步记为已接受、记录接受时刻，并把水位推进到该步；同一凭据同一时间步只能接受一次，已接受但未消费的步再次提交必须失败。
6. 已接受的步保留待处理状态；SweepExpired 把已接受且已经落到窗口下界之外的步清除并返回条数，重复清扫返回 0。
7. Verify 要求该步已经接受且尚未消费；没有接受记录返回 ErrStepNotAccepted，已消费返回 ErrStepConsumed。
8. Verify 成功把状态推进为已消费并记录消费时刻；消费不改变水位，水位只由接受推进。
9. 时钟回拨后，旧时间步即使重新落入窗口也必须按水位拒绝；未来步即使被接受前已经计算出来，只要高于上界仍须失败。
10. Lookup 返回凭据的消费水位、待处理接受数与已消费计数；未登记返回假。Lookup 与 Stats 不改变状态；Stats 返回凭据数、待处理接受数与已消费步数。
11. 快照必须保留每个凭据的水位、待处理接受记录与已消费计数；恢复后水位必须从原值继续生效，待处理记录仍可消费或清扫，已消费步不得重新接受。
12. Restore 不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot 且现有内容不变；Config 返回构造时的步长与两个窗口值。

硬约束：单个凭据的窗口判定、水位推进与接受记录必须在一步内完成，并发提交只能有一个赢家（并发/原子）；水位与待处理记录必须随快照往返，恢复后不得把水位重置为初始值（快照/恢复）；每个时间步最多成功一次，水位以下、未来步与窗口外都必须失败关闭（失败关闭）；同一时刻与同一步长下 CurrentStep 必须稳定（确定性）。

请交回窗口边界上的接受与拒绝结论、同一时间步的成功次数，以及恢复快照后水位与待处理记录的对应关系。

## 运行方式

```bash
go test ./...
```
