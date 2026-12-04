# batch60-go-safety-auth-14

模块路径：`gsb/batch60-go-safety-auth-14`
包名：`task`
实现文件：`acr_negotiation_arbiter.go`
用例目录：`tests/`

## 题面

认证上下文要求在提供方不支持时被静默换成更弱的方法，多个可接受值之间的选择在重复请求下还会变化；没有交集时请求没有失败关闭，而是落到了一个默认方法上；登记后的待决请求没有数量上限，恢复后待决状态全部丢失。需要在模块 `gsb/batch60-go-safety-auth-14` 的文件 `acr_negotiation_arbiter.go` 中，以包名 `task` 实现核心类型 `AcrNegotiationArbiter`，负责方法注册、请求登记、确定性选择、满足确认、待决预算与状态统计。

公开接口：NewAcrNegotiationArbiter(cfg AcrConfig) *AcrNegotiationArbiter；Config() AcrConfig；SetNow(now time.Time)；RegisterMethod(acr string, strength int) error；Request(requestID, subjectID string, acrValues []string) (Negotiation, error)；Select(requestID string) (Negotiation, error)；Satisfy(requestID, acr string) (Negotiation, error)；Lookup(requestID string) (Negotiation, bool)；RequestsFor(subjectID string) []Negotiation；Stats() AcrStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

故障与边界：
1. RegisterMethod 要求方法标识非空、强度为正，重复注册返回 ErrMethodExists；方法按注册顺序保留。
2. Request 要求请求标识与主体非空，可接受值一至八个、去重后不得有空项，否则 ErrInvalidRequest；请求标识全局唯一，重复返回 ErrRequestExists。
3. 请求中的可接受值必须整体复制保存，调用方之后修改切片不得影响已登记请求。
4. 每个主体的待决请求数受 MaxPendingPerSubject 限制，达到上限返回 ErrPendingBudget；非正上限表示不限制；满足或拒绝后释放名额。
5. Select 在请求状态为已请求时，从已注册方法与被请求值的交集中选择强度最高的方法；强度相同按方法标识字典序最小者；结果必须可复现。
6. 交集为空时请求进入已拒绝并返回 ErrNoAcceptableAcr，不得落到任何未请求的方法；已拒绝请求重复选择仍返回同一拒绝结果。
7. Select 对已选择或已满足请求是幂等的，返回原选择与原选择时刻；对未知请求返回 ErrRequestNotFound。
8. Satisfy 只接受已选择状态；未选择返回 ErrNotSelected，已拒绝返回 ErrInvalidState；方法标识必须等于已选方法，否则返回 ErrAcrMismatch；成功后进入已满足。
9. 已满足请求重复确认同一方法视为成功，确认其他方法返回 ErrAcrMismatch；已满足与已拒绝都是终态，后注册的方法不得改变已有拒绝。
10. Lookup 返回单个请求；RequestsFor 按创建时刻与请求标识返回某主体的全部请求；未知主体返回空集合。
11. Stats 返回方法数、请求总数、待决数（已请求与已选择之和）、已选择数、已满足数、已拒绝数与无交集拒绝数。
12. 快照必须保留方法强度与注册顺序、全部请求的可接受值、选择结果、状态、时刻、计数与配置；恢复后待决请求可继续选择，已拒绝请求不得复活；空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有内容不变；Config 返回构造时的待决上限。

硬约束：同一请求的并发选择必须返回同一方法与同一选择时刻，选择计数只增加一次（并发/原子，确定性）；交集为空必须失败关闭，不得落到未请求的方法（失败关闭/确定性）；待决数量是主体级预算，达到上限必须拒绝新请求（上限/预算）；方法、请求、状态与计数必须随快照往返，恢复后已拒绝请求不得被后注册方法复活（快照/恢复）。

请交回无交集请求的拒绝计数、同一请求重复选择得到的同一方法，以及恢复后待决请求的数量。

## 运行方式

```bash
go test ./...
```
