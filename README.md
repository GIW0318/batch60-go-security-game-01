# batch60-go-safety-auth-12

模块路径：`gsb/batch60-go-safety-auth-12`
包名：`task`
实现文件：`delegation_grant_chain.go`
用例目录：`tests/`

## 题面

一条已经撤销的委托仍能被下游拿去授权，绕过直接上级把权限交给第三方也没有被拒绝；委托链的深度在状态恢复后回退，原本受限的传递被放宽；撤销只改了当前节点，链尾仍然处于可用状态。需要在模块 `gsb/batch60-go-safety-auth-12` 的文件 `delegation_grant_chain.go` 中，以包名 `task` 实现核心类型 `DelegationGrantChain`，负责根委托、向下传递、范围收窄、授权校验、撤销传播与链路查询。根委托一旦签发，后续每一次传递都要能回溯到父链；授权结论只取决于链上状态与范围，不依赖调用顺序；撤销是唯一能让链路整体失效的动作，恢复后也必须保持这一点。

公开接口：NewDelegationGrantChain(cfg DelegationConfig) *DelegationGrantChain；Config() DelegationConfig；SetNow(now time.Time)；Grant(rootID, granteeID, scope string) (Delegation, error)；Delegate(actorID, parentGrantID, granteeID, scope string) (Delegation, error)；Authorize(grantID, scope string) error；Revoke(actorID, grantID string) error；Lookup(grantID string) (Delegation, bool)；Chain(grantID string) ([]Delegation, error)；Stats() DelegationStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

故障与边界：
1. Grant 要求委托人与受托人非空且不同，范围按斜杠分段且不得有空段，否则返回 ErrInvalidRequest；根委托深度为零。
2. 同一委托人、受托人与范围的活动根委托重复签发视为成功，返回原记录；范围不同则产生另一条根委托。
3. Delegate 要求委托人与受托人、父委托标识与范围都非空，否则返回 ErrInvalidRequest；父委托未知返回 ErrGrantNotFound，已撤销返回 ErrGrantRevoked；只有当前持有者才能继续向下传递，其他主体返回 ErrNotGrantHolder。
4. 传递范围只能等于或窄于父范围，按斜杠前缀判定；放宽或无关范围返回 ErrScopeNotCovered。
5. MaxDepth 限制从根算起的最大层数；父层达到上限时返回 ErrDepthLimit；负数表示不限制，零表示根委托不能再向下传递。
6. 同一父委托、同一受托人、同一范围的重复传递视为成功并返回原记录；父委托第一次传递后进入已传递状态，但仍可继续授权。
7. Authorize 要求目标委托未撤销、全部祖先未撤销、请求范围被目标范围覆盖；未知委托返回 ErrGrantNotFound，祖先或自身已撤销返回 ErrGrantRevoked，范围不被覆盖返回 ErrScopeNotCovered。
8. Revoke 只允许签发该委托的主体执行；其他主体返回 ErrNotGrantIssuer；未知委托返回 ErrGrantNotFound；重复撤销视为成功。
9. 撤销必须沿链传播到全部下游，已撤销记录是终态，不能再被传递或授权。
10. Chain 返回从根到目标的完整路径并按深度递增；未知委托返回 ErrGrantNotFound。
11. Stats 返回委托总数、活动数（已授予与已传递之和）、已传递数、已撤销数与根委托数。
12. 快照必须保留父链、深度、范围、状态、撤销时刻与配置；恢复后已撤销记录不得复活，深度限制按恢复后的配置执行；空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有内容不变；Config 返回构造时的深度上限。

硬约束：并发传递与撤销必须按单一顺序生效，撤销返回后任何授权都不得再成功（顺序/原子）；深度上限是链级预算，达到上限必须失败关闭（上限/预算）；父链、状态、深度与配置必须随快照往返，恢复后不得把已撤销节点恢复为可用（快照/恢复）。

请交回三层委托链的深度与范围、一次撤销后仍然可用的授权数量，以及恢复后链路的顺序。

## 运行方式

```bash
go test ./...
```
