# batch60-go-safety-auth-11

模块路径：`gsb/batch60-go-safety-auth-11`
包名：`task`
实现文件：`credential_exclusion_book.go`
用例目录：`tests/`

## 题面

账号下的旧凭据被列入排除登记后，仍能凭同一凭据标识重新完成登记；排除项释放之后，已经作废的凭据又回到可登记集合；两个账号同时提交同一凭据标识时，审计记录里留下了两条有效条目。需要在模块 `gsb/batch60-go-safety-auth-11` 的文件 `credential_exclusion_book.go` 中，以包名 `task` 实现核心类型 `CredentialExclusionBook`，负责账号凭据登记、排除、释放、认证校验、排除查询与状态统计。登记结果要能解释凭据为何被拒绝，排除名额与已释放记录不能互相掩盖；同一凭据的归属只能有一个来源，任何一次状态迁移都必须能从审计记录中还原。

公开接口：NewCredentialExclusionBook(cfg ExclusionConfig) *CredentialExclusionBook；Config() ExclusionConfig；SetNow(now time.Time)；Register(accountID, credentialID, displayName string) (CredentialRecord, error)；Authenticate(accountID, credentialID string) (CredentialRecord, error)；Exclude(accountID, credentialID string) (CredentialRecord, error)；Release(accountID, credentialID string) (CredentialRecord, error)；Lookup(accountID, credentialID string) (CredentialRecord, bool)；ListExclusions(accountID string) ([]CredentialRecord, error)；Stats() ExclusionStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

故障与边界：
1. 账号标识与凭据标识都必须非空，否则返回 ErrInvalidRequest；显示名允许为空，创建后不因重复登记而改写。
2. 同一账号同一凭据的活动记录重复登记视为成功，返回原记录与原创建时刻，不新增条目。
3. 凭据标识在账号之间全局唯一；已被其他账号占用时返回 ErrCredentialConflict，且不产生新记录。
4. 已排除凭据在同一账号再次登记返回 ErrCredentialExcluded；已释放凭据在同一账号再次登记返回 ErrCredentialReleased，释放只归还排除名额，不会让旧凭据恢复可登记。
5. Exclude 只作用于活动记录；未知凭据返回 ErrCredentialNotFound；重复排除视为成功，不重复占用名额，也不改写排除时刻。
6. 每个账号的排除名额受 MaxExclusionsPerAccount 限制；达到上限返回 ErrExclusionBudget，预算拒绝计数加一，记录状态保持不变；非正上限表示不限制。
7. Release 只作用于已排除记录；活动记录返回 ErrNotExcluded；重复释放视为成功；释放后记录进入已释放，排除名额归还。
8. 已释放记录是终态：Authenticate 与 Exclude 都返回 ErrCredentialReleased，Lookup 仍能查到该记录及其释放时刻。
9. Authenticate 对活动记录返回记录本身；已排除返回 ErrCredentialExcluded；已释放返回 ErrCredentialReleased；未知凭据返回 ErrCredentialNotFound。
10. ListExclusions 按凭据标识字典序返回账号当前排除项；账号有记录但没有排除项时返回空集合；账号完全没有记录时返回 ErrAccountNotFound。
11. Stats 返回账号数、活动数、已排除数、已释放数、当前排除项总数与被预算拒绝的次数。
12. 快照必须保留三种状态、显示名、各时刻、预算拒绝计数与配置；恢复后已释放记录仍为终态，排除名额按恢复后的排除项重新计算；空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有内容不变；Config 返回构造时的上限。

硬约束：同一凭据的并发登记只能留下一条活动记录，跨账号并发登记只有一个赢家，其余返回冲突（并发/原子）；排除名额是账号级预算，达到上限必须失败关闭，释放才归还名额（上限/预算）；状态、时刻、拒绝计数与配置必须随快照往返，恢复后不得复活已释放记录（快照/恢复）。

请交回同一凭据跨账号登记的胜负计数、释放前后的排除名额变化，以及恢复后三种状态的分布。

## 运行方式

```bash
go test ./...
```
