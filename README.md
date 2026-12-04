# batch60-go-safety-auth-16

模块路径：`gsb/batch60-go-safety-auth-16`
包名：`task`
实现文件：`api_key_prefix_registry.go`
用例目录：`tests/`

## 题面

已撤销的 API Key 前缀在重建后又被新凭据占用，旧凭据的审计记录因此无法对应；同一前缀在并发签发时出现两条不同归属；已经激活的 key 在到期后仍能通过校验，未激活的 key 也能被直接放行。这些问题让认证侧无法判断一个前缀到底属于谁、是否仍然有效。需要在模块 `gsb/batch60-go-safety-auth-16` 的文件 `api_key_prefix_registry.go` 中实现包名 `task`、核心类型 `ApiKeyPrefixRegistry` 的前缀登记：前缀签发、激活、撤销、校验、按凭据查询以及快照恢复。

公开接口：NewApiKeyPrefixRegistry(cfg ApiKeyPrefixConfig) *ApiKeyPrefixRegistry；Config() ApiKeyPrefixConfig；SetNow(now time.Time)；Issue(prefix, credentialID string, ttl time.Duration) (ApiKeyRecord, error)；Activate(prefix, credentialID string) error；Revoke(prefix string) error；Verify(prefix, credentialID string) error；Lookup(prefix string) (ApiKeyRecord, bool)；ByCredential(credentialID string) []ApiKeyRecord；Stats() ApiKeyPrefixStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 前缀与凭据标识必须非空，存活期必须为正，否则返回 ErrInvalidRequest；任何已经登记过的前缀，包括已撤销和已过期的前缀，再次签发都必须返回 ErrPrefixTaken，且不得覆盖原记录。
2. 新记录处于已签发；Lookup 返回任意状态的前缀记录，未知前缀返回 false；已撤销与已过期记录必须保留可查，作为墓碑。
3. 只有同一凭据可以激活已签发记录；激活后进入已激活并记录首次激活时刻；重复激活返回成功且不改变激活时刻；凭据不符返回 ErrCredentialMismatch，未知前缀返回 ErrKeyUnknown。
4. Verify 只对凭据一致、已激活且未过期的前缀成功；未激活返回 ErrKeyNotActive，过期返回 ErrKeyExpired，撤销返回 ErrKeyRevoked，凭据不符优先返回 ErrCredentialMismatch。
5. 到期判定使用当前时刻大于等于到期时刻；过期记录仍占用前缀，不得释放给新 key；撤销优先于过期，已过期记录仍可被撤销。
6. Revoke 对已签发、已激活或已过期记录都有效并转为已撤销；重复撤销返回成功且保留首次撤销时刻；未知前缀返回 ErrKeyUnknown。
7. 每个凭据同时处于已签发或已激活状态的记录不得超过 MaxKeysPerCredential；超限返回 ErrKeyBudget 且不写入；已撤销与已过期记录不占名额；非正上限表示不限。
8. ByCredential 返回该凭据的全部记录，含撤销与过期，按前缀字典序；Stats 按有效状态分别统计已签发、已激活、已过期、已撤销数量，并统计不同凭据数。
9. 快照保存上限、全部记录及其签发/激活/撤销时刻与墓碑标记；恢复后记录状态、统计、按凭据查询结果和时间戳必须与快照一致，恢复不改变调用方设置的时间基准。
10. Restore 对空载荷、非 JSON、版本不符、空前缀、空凭据、零到期时刻、激活或撤销标记与对应时刻矛盾、重复前缀的载荷返回 ErrBadSnapshot，且现有登记必须保持不变。
11. 并发签发不同前缀必须全部成功且各占一条记录；并发签发相同前缀时只允许一条成功，其余返回 ErrPrefixTaken；预算检查与写入必须原子，不能出现超限写入或两条同前缀记录。

硬约束：前缀登记、激活与撤销必须并发安全且原子；前缀一经签发永久占用，撤销或过期后也不得复用；每个凭据的活跃 key 数量按上限失败关闭；快照必须完整保留墓碑、时刻与上限，恢复后不得复活已撤销记录或回退时间戳；ByCredential 与 Stats 的结果必须可重复。

请交回撤销前缀的墓碑记录、同一凭据达到上限时的失败计数，以及快照往返后仍可验证的有效前缀清单。

## 运行方式

```bash
go test ./...
```
