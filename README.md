# batch60-go-safety-auth-15

模块路径：`gsb/batch60-go-safety-auth-15`
包名：`task`
实现文件：`session_fixation_guard.go`
用例目录：`tests/`

## 题面

登录完成后，登录前拿到的匿名标识仍然可以访问受保护接口，攻击者预先放置的标识没有被切断；同一账号在两个入口同时登录后，两个会话都能通过校验；轮换后的旧标识在状态恢复后被重新放回可用集合。需要在模块 `gsb/batch60-go-safety-auth-15` 的文件 `session_fixation_guard.go` 中，以包名 `task` 实现核心类型 `SessionFixationGuard`，负责匿名会话建立、登录轮换、会话使用、主动轮换、登出、活动会话查询与状态统计。匿名会话只是登录前的占位标识，登录一旦完成就必须换成新的标识；主体与活动会话的对应关系必须唯一，恢复后也不能出现两个可用标识。

公开接口：NewSessionFixationGuard(cfg SessionConfig) *SessionFixationGuard；Config() SessionConfig；SetNow(now time.Time)；CreateAnonymous() (Session, error)；Login(anonymousID, subjectID string) (Session, error)；Use(sessionID string) (Session, error)；Rotate(sessionID string) (Session, error)；Logout(sessionID string) error；Lookup(sessionID string) (Session, bool)；ActiveFor(subjectID string) (Session, bool)；Stats() SessionStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

故障与边界：
1. CreateAnonymous 生成互不重复的确定性标识，初始状态为匿名；活动匿名会话数受 MaxAnonymousSessions 限制，达到上限返回 ErrAnonymousBudget；非正上限表示不限制。
2. Login 要求匿名标识与主体非空；未知标识返回 ErrSessionNotFound；已认证、已轮换或已撤销标识返回 ErrSessionNotAnonymous。
3. 登录成功后旧匿名标识立即进入已轮换，新标识进入已认证并记录主体、前序标识与认证时刻；新旧标识不得相同。
4. 每个主体最多保留一个活动已认证会话；新登录必须让该主体此前的已认证会话进入已撤销，旧会话不再计入活动数。
5. Use 只接受匿名与已认证状态；已轮换或已撤销返回 ErrSessionInactive；未知标识返回 ErrSessionNotFound；参数为空返回 ErrInvalidRequest。
6. Rotate 只接受已认证会话，生成同一主体的新标识并让原标识进入已轮换；匿名会话返回 ErrSessionNotAuthenticated；已轮换或已撤销返回 ErrSessionInactive。
7. Logout 将匿名或已认证会话置为已撤销；已撤销会话重复登出视为成功；已轮换会话返回 ErrSessionInactive；未知标识返回 ErrSessionNotFound。
8. ActiveFor 返回主体当前唯一的活动已认证会话；主体没有活动会话时返回 false。
9. Stats 返回各状态数量、出现过的非空主体数、创建总数、登录总数与主动轮换总数。
10. 快照必须保留全部会话记录、状态、前序关系、时刻、标识序列、计数与配置；恢复后已轮换与已撤销记录保持原状态，新标识不得与恢复出的标识重复。
11. 同一会话的并发轮换只能有一个赢家，其余返回 ErrSessionInactive；同一主体的并发登录只能留下一个活动会话，另一个必须失败关闭。
12. 空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有内容不变；Config 返回构造时的匿名上限。

硬约束：登录轮换必须原子完成，旧匿名标识在登录返回后不得再被使用（并发/原子）；同一主体的活动会话唯一，并发登录只能有一个赢家（并发/原子）；各状态、标识序列与计数必须随快照往返，恢复后已轮换和已撤销标识不得回到可用集合（快照/恢复）。

请交回登录前后标识的变化、同一账号顺序登录后的活动会话数，以及恢复后已轮换与已撤销记录的计数。

## 运行方式

```bash
go test ./...
```
