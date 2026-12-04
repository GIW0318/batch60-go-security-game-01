# batch60-go-safety-auth-01

模块路径：`gsb/batch60-go-safety-auth-01`
包名：`task`
实现文件：`backup_state_guard.go`
用例目录：`tests/`

## 题面

凭据在启用后出现的备份标志回退和签名计数倒退，使同一条凭据在两台设备之间呈现出互相矛盾的状态：一端显示可同步，另一端却用更小的计数通过校验，快照恢复后旧计数还会被重新接受。需要在模块 `gsb/batch60-go-safety-auth-01` 的文件 `backup_state_guard.go` 中实现包名 `task`、核心类型 `BackupStateGuard` 的凭据备份状态守卫，负责凭据登记、启用、备份可用与已同步标志、签名计数推进和撤销，并保证同一凭据在任何读取路径上都给出一致的备份标志与计数。

公开接口：NewBackupStateGuard(cfg BackupGuardConfig) *BackupStateGuard；Config() BackupGuardConfig；SetNow(now time.Time)；Register(credentialID, userID string) (CredentialRecord, error)；Activate(credentialID string) error；MarkEligible(credentialID string, version int, eligible bool) (CredentialRecord, error)；MarkSynced(credentialID string, version int, synchronized bool) (CredentialRecord, error)；RecordAssertion(credentialID, deviceID string, version int, counter uint32) (CredentialRecord, error)；Revoke(credentialID string) error；Get(credentialID string) (CredentialRecord, bool)；List(userID string) []CredentialRecord；Stats() BackupStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 凭据标识与用户标识都必须非空；重复凭据返回 ErrCredentialExists；超过 MaxCredentials 返回 ErrCredentialBudget；新记录状态为 pending、版本为 1、两个备份标志为假、计数为 0。
2. Activate 只把 pending 记录移到 active；对 active 重复调用视为成功且不改变版本；未知凭据返回 ErrCredentialNotFound。
3. 已撤销记录一律返回 ErrCredentialRevoked，撤销本身重复调用视为成功。
4. MarkEligible 只接受 active 且版本匹配的记录；版本不符返回 ErrVersionConflict 且记录不变；备份可用标志一旦为真不得再置假，置假返回 ErrFlagRegression；重复置真视为成功。
5. MarkSynced 要求记录已备份可用，否则返回 ErrNotBackupEligible；已同步标志一旦为真不得回退，回退返回 ErrFlagRegression；重复置真视为成功。
6. RecordAssertion 只接受 active 且版本匹配的记录；首次断言把设备标识绑定到凭据；未同步的可同步凭据换到另一设备时返回 ErrDeviceMismatch。
7. 签名计数必须严格递增：首次计数可以是 0，此后新计数必须大于已记录值；相等或更小返回 ErrCounterRegression 且计数、版本都不变。可同步凭据在第二台设备上出现更小计数时同样必须拒绝。
8. 每次成功变更把版本加一；快照必须保留版本、计数、设备、两个备份标志与撤销状态；恢复后继续使用原版本，下一次变更不得回到旧版本。
9. Restore 不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot 且现有记录不变。
10. Get 返回记录副本，List 按凭据标识升序返回该用户的全部记录；未知凭据与未知用户分别返回 false 与空列表。
11. Stats 返回总数、pending 数、active 数、撤销数、备份可用数与已同步数；已撤销记录不得再计入 active。
12. 同一凭据同一版本的并发更新只能有一个成功，其余返回 ErrVersionConflict；并发撤销与断言之间，撤销后的记录不得再被任何断言改写。

硬约束：同一凭据的版本更新必须原子，同一版本只能有一个结果生效（并发/原子）；版本、计数、备份标志与撤销状态必须随快照完整往返，恢复后不得回退（快照/恢复）；签名计数只增不减，换设备也不能放宽（单调/顺序）；记录上限按凭据总数计，达到上限必须失败关闭（上限/预算）。

请交回可同步凭据在第二设备上的计数结论、备份标志回退的拒绝结果，以及快照恢复前后的版本与计数对照。

## 运行方式

```bash
go test ./...
```
