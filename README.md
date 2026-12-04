# batch60-go-safety-net-12

模块路径：`gsb/batch60-go-safety-net-12`
包名：`task`
实现文件：`cache_poison_guard.go`
用例目录：`tests/`

## 题面

共享缓存把一个带 Authorization 的回包当成匿名变体返回给其他请求；攻击者只改一个未列入 Vary 的转发头，就把已缓存的正常内容替换成自己的版本；同一路径的 Vary 字段调整后，旧变体仍能继续命中。需要在模块 `gsb/batch60-go-safety-net-12` 的文件 `cache_poison_guard.go` 中实现包名 `task`、核心类型 `CachePoisonGuard` 的共享缓存变体防护：变体键策略、敏感回包私有隔离、Vary 变更失效、预算淘汰与审计记录。

公开接口：NewCachePoisonGuard(cfg CachePolicyConfig) *CachePoisonGuard；Config() CachePolicyConfig；SetNow(unixSeconds int64)；Store(req CacheRequest, resp CacheResponse) (CacheEntry, error)；Lookup(req CacheRequest) (LookupResult, error)；Invalidate(path string) int；InvalidateKey(key string) error；Policy(path string) (CachePolicy, bool)；Audit() []AuditEvent；Stats() CacheStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. Store 只接受 GET 或 HEAD 与以斜杠开头的路径，否则返回 ErrInvalidRequest；非 200 回包、Vary 为单独通配符号、Cache-Control 含 no-store 或没有正的 max-age 时返回 ErrNotCacheable；回包正文超过 MaxBodyBytes 返回 ErrBodyTooLarge；被拒存储计入 Rejected。
2. 请求带 Authorization 或 Cookie、回包带有 private 或 Set-Cookie 时按敏感回包处理并标记私有；无凭据请求不得存入私有回包，返回 ErrNotCacheable。路径进入私有策略后，共享存储返回 ErrPrivatePolicy，且不得退回共享。
3. Vary 按逗号拆分后逐项去空白、转小写、去重并排序；单独的通配符号直接拒绝。Policy 返回声明的 Vary、私有标记、代号与条目数；Authorization 与 Cookie 强制进入键但不计入声明列表，切片均为副本。
4. 变体键由路径、代号、声明的 Vary 字段与强制的 Authorization、Cookie 共同构成，规范化后取 SHA-256。缺失头与空值头必须区分；未列入 Vary 的其他请求头不得参与键或改变已缓存内容。
5. max-age 必须为正整数；多个 max-age 取最小值，MaxTTL 为正时再取更小值；到期时刻为存储时刻加有效期，到达即未命中并删除，累计失效数。
6. 首次存储代号为 1；声明 Vary 与私有标记不变时沿用代号；Vary 集合变化或共享转私有时，先作废该路径全部旧变体并累计失效，再把代号加一存入新变体。
7. 私有路径的匿名查询一律未命中；带凭据的查询只有凭据指纹与存储时一致才命中，不同或缺失凭据都未命中。
8. Lookup 在路径未知、条目不存在、已过期、代号过期或私有拒绝时返回未命中且不报错，Reason 记为 miss、expired、stale 或 private；命中返回条目副本与键；命中未命中分别累计，路径非法返回 ErrInvalidRequest。
9. Invalidate 删除路径全部变体、推进代号并返回数量，未知路径返回 0；InvalidateKey 未知键返回 ErrEntryNotFound，空键返回 ErrInvalidRequest。
10. 当前变体总数不得超过 MaxVariants；达到上限时按存储时刻从早到晚淘汰，时刻相同按变体键字典序，淘汰计入 Evicted。MaxVariants、MaxBodyBytes、MaxTTL 非正时表示不限制。
11. 审计保留最近 MaxAuditEvents 条，超出丢弃最旧一条，MaxAuditEvents 非正时不保留；动作含 stored、rejected、hit、miss、invalidated；Stats 返回条目数与命中、未命中、存储、拒绝、失效、淘汰累计数。
12. 同一键重复存储成功并覆盖内容；快照保留路径策略、变体、逻辑时刻、累计计数与审计；恢复空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有状态不变；并发存储同一键必须原子，只能留下一个变体。

硬约束：并发存储、路径失效与快照必须原子，查询只能看到完整旧状态或完整新状态（原子/快照）；变体数、回包正文与审计条数都有硬上限，超限按写明策略淘汰或拒绝（上限/预算）；私有回包与私有路径必须失败关闭，匿名请求不得读取私有变体（失败关闭/防护）；变体键只由声明字段与强制敏感字段决定，同一输入顺序无关（确定性）。

请交回匿名请求命中带 Authorization 变体时的判定、Vary 调整前后旧变体的失效结论，以及变体预算触发淘汰后的条目数。

## 运行方式

```bash
go test ./...
```
