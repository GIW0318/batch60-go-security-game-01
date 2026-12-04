# batch60-go-safety-net-09

模块路径：`gsb/batch60-go-safety-net-09`
包名：`task`
实现文件：`deflate_context_guard.go`
用例目录：`tests/`

## 题面

一条长连接的压缩上下文在接管方向上出现了错位：服务端把本应保留的字典提前清空，发送侧又拿着重置前的旧字典继续发送消息，接收端解出的载荷整体偏移；同一连接上两条消息同时进入压缩路径时，后一条覆盖了前一条的上下文，连接随后再也无法解压。审计发现，上下文接管没有按协商方向推进，重置也没有留下可校验的代际标记。需要在模块 `gsb/batch60-go-safety-net-09` 的文件 `deflate_context_guard.go` 中实现包名 `task`、核心类型 `DeflateContextGuard` 的压缩上下文守卫，覆盖会话开启、关闭、帧开始、帧提交、上下文重置、状态查询、统计与快照。

公开接口：NewDeflateContextGuard(cfg DeflateConfig) *DeflateContextGuard；Config() DeflateConfig；OpenSession(connID string, negotiated []string) error；CloseSession(connID string) error；BeginFrame(connID string, direction string) (FrameToken, error)；CommitFrame(token string) (int, error)；ResetContext(connID string, direction string) (int, error)；State(connID string) (SessionState, bool)；Stats() DeflateStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 连接标识必须非空；协商方向只能取发送侧到接收侧、接收侧到发送侧两个值，至少一个且不得重复，违反返回 ErrInvalidDirection；连接标识为空返回 ErrInvalidConn。
2. 同一连接标识只能开启一个会话，重复返回 ErrSessionExists；会话总数受 MaxSessions 限制，超限返回 ErrSessionBudget，非正上限表示不限制，关闭后名额释放。
3. BeginFrame 要求会话存在，未知连接返回 ErrSessionNotFound；方向字符串非法返回 ErrInvalidDirection，方向合法但未参与协商返回 ErrDirectionNotNegotiated。
4. 每个方向同一时刻只允许一个未提交帧；已有未提交帧时再次开始返回 ErrContextBusy，且不得改动原有帧凭据。启动成功返回的帧凭据必须带上连接、方向、当前代际、字典标记与全局递增序号。
5. CommitFrame 只接受当前未提交的帧凭据；未知、重复提交或属于已关闭会话的帧凭据返回 ErrStaleToken；提交成功后该方向的未提交状态清空，已提交计数加一，代际保持不变。
6. 协商方向内的连续帧共享同一字典标记，提交不会推进代际；未协商方向不得开始或提交任何帧。
7. ResetContext 只作用于已协商方向，未协商返回 ErrDirectionNotNegotiated，方向字符串非法返回 ErrInvalidDirection；该方向仍有未提交帧时重置返回 ErrContextBusy。
8. 重置成功后该方向代际加一，新的帧凭据必须使用新字典标记，旧代际的帧凭据不得再被提交；重置不得影响另一方向的代际。
9. CloseSession 移除会话并使其未提交帧凭据全部失效，未知连接返回 ErrSessionNotFound；State 对未知连接或已关闭会话返回第二值 false，BeginFrame 返回 ErrSessionNotFound。
10. State 返回规范化排序后的协商方向、两个方向的代际、未提交帧数、已提交帧数与重置次数，发送侧方向对应 ClientEpoch、接收侧方向对应 ServerEpoch；Stats 汇总会话数、已提交帧数、重置数、提交被拒次数与当前未提交帧数。
11. 快照保留会话、协商方向、两向代际、未提交帧凭据、序号、累计计数与配置上限；恢复后 State、CommitFrame 与后续序号必须衔接，配置上限以快照为准；Restore 拒绝空载荷、空对象或无法识别的载荷并返回 ErrBadSnapshot，失败时不得部分覆盖。

硬约束：BeginFrame 与 CommitFrame 的凭据推进必须按方向串行且原子，任何提交都不能跨代际（顺序/原子）；会话、代际、未提交帧凭据与累计计数必须随快照往返（快照/恢复）；会话数受上限约束，超限必须失败关闭（上限/预算）。

请交回重置前后帧凭据的代际差、两个方向的提交计数，以及恢复后继续提交的帧序号。

## 运行方式

```bash
go test ./...
```

模块路径 `gsb/batch60-go-safety-net-09`，根包 `task`，实现文件 `deflate_context_guard.go`。
