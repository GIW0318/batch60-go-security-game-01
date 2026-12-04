# batch60-go-safety-auth-08

模块路径：`gsb/batch60-go-safety-auth-08`
包名：`task`
实现文件：`token_exchange_chain.go`
用例目录：`tests/`

## 题面

一次委托换来的访问凭据在后续交换中反而拿到了更宽的范围，存活期也比上一级更长；已经撤销的上级凭据换出的下级仍然可以继续交换；链路深度接近上限后继续交换没有失败，而是继续下发。委托链必须逐级衰减：每次交换只允许在上级范围与剩余存活期之内收窄，任何权限回升都必须失败关闭。需要在模块 `gsb/batch60-go-safety-auth-08` 的文件 `token_exchange_chain.go` 中实现包名 `task`、核心类型 `TokenExchangeChain` 的委托链：根凭据签发、交换、撤销传播、到期清扫与快照恢复。

公开接口：NewTokenExchangeChain(cfg ChainConfig) *TokenExchangeChain；Config() ChainConfig；SetNow(now time.Time)；IssueRoot(subjectID string, scope []string, lifetime time.Duration) (Grant, error)；Exchange(parentID, subjectID string, scope []string, lifetime time.Duration) (Grant, error)；Revoke(grantID string) (int, error)；Lookup(grantID string) (Grant, bool)；ScopeOf(grantID string) ([]string, error)；SweepExpired() int；Stats() ChainStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 根签发要求主体标识非空，范围至少一项，条目去掉首尾空白后不得为空，重复条目只保留一份并按字典序输出；签发时刻取当前时刻，存活期必须为正，否则返回 ErrInvalidRequest。
2. 单个凭据的范围条目数受 MaxScopeItems 限制，超出返回 ErrScopeBudget 且不产生凭据；非正上限表示不限制。
3. 凭据标识按单调递增序号确定性生成；根凭据深度为 0，交换得到的凭据深度为上级深度加一。
4. Exchange 要求上级凭据存在且未撤销、未到期，否则返回 ErrGrantInactive 或 ErrGrantNotFound；上级标识为空返回 ErrInvalidRequest；主体标识与请求范围都必须有效。
5. 交换范围必须是上级范围的子集；允许相等或更少，不允许出现上级没有的条目，否则返回 ErrScopeExpansion 且不产生凭据。
6. 交换存活期必须为正且不得超过上级剩余存活期；超出返回 ErrLifetimeExpansion；子凭据到期时刻取交换时刻加请求存活期，并且不得晚于上级的到期时刻。
7. 链深度受 MaxChainDepth 限制；超过上限的交换返回 ErrChainDepth 且不产生凭据；非正上限表示不限制。
8. 交换成功后返回的子凭据状态为活动，范围与到期时刻均为收窄后的值；同一上级的多次交换各自独立，不共享可变范围切片。
9. Revoke 把指定凭据及其全部下级一次性置为已撤销并返回本次新撤销的条数；重复撤销返回 0；未知凭据返回 ErrGrantNotFound；撤销必须沿父链向下传播到所有后代。
10. 已撤销或已到期的上级不能被交换；SweepExpired 把已到期且未撤销的凭据转为到期墓碑并返回条数，重复清扫返回 0。
11. Lookup 与 ScopeOf 返回副本；调用方修改返回的范围不得影响登记内容。Stats 返回凭据总数、活动数、已撤销数、到期墓碑数与观察到的最大深度。
12. 快照必须保留父子关系、深度、范围、状态与绝对到期时刻，以及序号；恢复后继续交换仍受同一深度上限约束，撤销上级必须波及恢复前就已存在的后代，新凭据标识不得与恢复前重复；Restore 不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot 且现有内容不变。

硬约束：交换只允许逐级收窄，范围与存活期都不得回升，超过深度上限必须失败关闭（顺序/原子）；凭据状态、父子关系与绝对到期时刻必须随快照往返，恢复后不得复活已撤销的后代（快照/恢复）；同一上级的并发交换必须各自拿到独立凭据，新标识单调递增且不重复（并发/原子）；范围输出顺序只由内容决定（确定性）。

请交回逐级交换后的范围与到期时刻、撤销上级后各后代的可见状态，以及恢复快照后继续交换的深度与标识结果。

## 运行方式

```bash
go test ./...
```
