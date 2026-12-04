# batch60-go-safety-net-08

模块路径：`gsb/batch60-go-safety-net-08`
包名：`task`
实现文件：`authority_header_guard.go`
用例目录：`tests/`

## 题面

一条 HTTP/2 入口在接入多张证书后出现了路由绕过：同一个连接上，报文携带的 :authority 与 TLS 握手时的 SNI 指向不同虚拟主机，网关却按 :authority 把请求转发给了不该接收它的后端；攻击者还利用重复的 authority 头与绝对形式的请求目标，让不同解析层各自选中不同的主机。审计日志只记录了放行结果，没有记录拒绝原因，防护策略收紧后旧连接仍在按旧名单放行。需要在模块 `gsb/batch60-go-safety-net-08` 的文件 `authority_header_guard.go` 中实现包名 `task`、核心类型 `AuthorityHeaderGuard` 的权威主机守卫，覆盖策略配置、连接登记、请求校验、审计事件、统计与快照。

公开接口：NewAuthorityHeaderGuard(cfg GuardConfig) *AuthorityHeaderGuard；Config() GuardConfig；ConfigurePolicy(hosts []string) error；PolicyHosts() []string；SetSNI(connID, sni string) error；CloseConnection(connID string) error；LookupConnection(connID string) (ConnectionState, bool)；Check(connID string, req Request) (Decision, error)；AuditLog() []AuditEvent；Stats() GuardStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. ConfigurePolicy 接收主机名列表：逐项去除首尾空白并转为小写，不允许携带 scheme、端口、路径或空白字符，规范化后重复也视为非法；空列表或任一非法主机返回 ErrInvalidPolicy，且原策略与版本号保持不变；PolicyHosts 按升序返回规范化后的名单。
2. 策略整体替换并原子生效：成功后允许集合一次性切换、版本号加一，旧名单立即失效；并发校验只能看到替换前或替换后的完整名单，不能看到半份名单。
3. 未配置策略时 Check 返回 ErrNotConfigured；策略配置成功后才进入已配置状态，后续每次校验按当前版本判定并给出已校验或已拒绝的结论。
4. SetSNI 要求连接标识与 SNI 都非空且 SNI 是合法主机名，违反返回 ErrInvalidRequest；同一连接只能登记一次，重复返回 ErrConnectionExists；连接总数受 MaxConnections 限制，超限返回 ErrConnectionBudget，关闭后名额释放。
5. Check 要求连接存在，未知连接返回 ErrConnectionNotFound，连接标识为空返回 ErrInvalidRequest；CloseConnection 移除连接并释放名额，未知连接返回 ErrConnectionNotFound，关闭后再校验同样返回 ErrConnectionNotFound。
6. 请求的权威主机来自 :authority 或 Host；两者都缺失时拒绝，原因 missing_authority。同一来源出现多个值，或两个来源同时出现且值不一致时，按重复或冲突拒绝；两个来源同时出现且值一致时才可继续。
7. 连接 SNI 必须属于当前允许集合，否则拒绝，原因 sni_not_allowed；权威主机也必须属于当前允许集合，否则拒绝，原因 host_not_allowed。
8. 权威主机解析出的主机名必须与连接 SNI 完全一致（大小写不敏感，端口不参与比较），不一致拒绝，原因 sni_mismatch。
9. 请求目标是源形式（以 / 开头）时继续后续校验；是绝对形式（http:// 或 https:// 开头）时必须解析出主机，且主机与权威主机一致，否则拒绝，原因 absolute_target_mismatch；无法识别的目标形式拒绝，原因 target_malformed。
10. 每次校验都记录一条审计事件，包含递增序号、连接、权威主机、结论、原因与策略版本；审计事件数量受 MaxAuditEvents 限制，超出时只丢弃最旧事件；Stats 汇总连接数、放行数、拒绝数与策略版本。
11. 快照保留策略名单、策略版本、连接与 SNI、放行与拒绝计数、审计事件、审计序号与配置上限；恢复后策略立即可用、计数与序号继续衔接；Restore 拒绝空载荷、空对象或无法识别的载荷并返回 ErrBadSnapshot，失败时不得部分覆盖。

硬约束：策略替换与连接登记必须在同一互斥区内完成，Check 只能读到完整策略版本（原子/顺序）；策略名单、连接、计数与审计事件必须随快照往返，恢复后版本与序号继续衔接（快照/恢复）；审计保留受 MaxAuditEvents 上限约束，超限只能丢弃最旧事件（上限/预算）。

请交回策略收紧前后的放行差异、被拒请求的原因码与审计序号，以及恢复后继续校验得到的结论。

## 运行方式

```bash
go test ./...
```

模块路径 `gsb/batch60-go-safety-net-08`，根包 `task`，实现文件 `authority_header_guard.go`。
