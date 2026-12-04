# batch60-go-safety-auth-06

模块路径：`gsb/batch60-go-safety-auth-06`
包名：`task`
实现文件：`device_binding_migrator.go`
用例目录：`tests/`

## 题面

认证会话在换机后仍然按旧设备放行写入，迁移完成的通知发出后旧设备还能继续提交写请求，同一会话又被第二台设备同时发起迁移，导致设备绑定记录来回跳变。设备绑定记录的迁移必须只允许一个目标设备推进：迁移期间旧设备保留只读能力，任何写入都失败关闭；迁移完成后旧绑定立即失效，新设备从下一代绑定开始生效。需要在模块 `gsb/batch60-go-safety-auth-06` 的文件 `device_binding_migrator.go` 中实现包名 `task`、核心类型 `DeviceBindingMigrator` 的设备绑定迁移：绑定登记、迁移发起、迁移完成与中止、读写裁决、撤销与快照恢复。

公开接口：NewDeviceBindingMigrator(cfg BindingConfig) *DeviceBindingMigrator；Config() BindingConfig；SetNow(now time.Time)；Bind(sessionID, deviceID string) (Binding, error)；BeginMigration(sessionID, newDeviceID string) (Migration, error)；CompleteMigration(sessionID string) (Binding, error)；AbortMigration(sessionID string) (Binding, error)；Revoke(sessionID string) error；AuthorizeRead(sessionID, deviceID string) bool；AuthorizeWrite(sessionID, deviceID string) bool；Lookup(sessionID string) (Binding, bool)；PendingMigration(sessionID string) (Migration, bool)；Stats() BindingStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 会话标识与设备标识都必须非空并去掉首尾空白后使用；空值返回 ErrInvalidRequest。
2. 同一会话只能登记一次绑定；首次登记状态为已绑定、代号为 1，登记时刻与更新时间都取当前时刻；重复登记返回 ErrBindingExists。
3. 只有已绑定的会话可以发起迁移；成功后状态推进为迁移中，迁移记录包含会话、原设备与目标设备，发起时刻取当前时刻；目标设备为空返回 ErrInvalidRequest，与当前设备相同返回 ErrSameDevice，会话不存在返回 ErrBindingNotFound，已撤销返回 ErrBindingRevoked。
4. 同一会话已有迁移进行中时再次发起返回 ErrMigrationInProgress；同时处于迁移中的绑定数受 MaxPendingMigrations 限制，达到上限返回 ErrMigrationBudget 且不改变任何状态；非正上限表示不限制。
5. 迁移期间旧设备可以读、不能写；目标设备在迁移完成前读和写都必须被拒绝。
6. CompleteMigration 要求存在进行中的迁移，会话不存在返回 ErrBindingNotFound，存在但没有进行中的迁移返回 ErrMigrationNotPending；成功后绑定设备切换为目标设备、状态回到已绑定、代号加一，旧的设备标识立即不再具备任何读写能力。
7. AbortMigration 要求存在进行中的迁移，成功后保留原设备与当代号，状态回到已绑定，不消耗也不推进代号；重复中止返回 ErrMigrationNotPending。
8. Revoke 把绑定置为已撤销并清除进行中的迁移；未知会话返回 ErrBindingNotFound，重复撤销返回 ErrBindingRevoked；已撤销的绑定不能读、不能写、不能发起迁移。
9. 旧设备在迁移完成后重放写请求必须被拒绝；两台设备同时以不同目标发起迁移时只能有一个赢家，另一个返回 ErrMigrationInProgress，未赢家的目标设备不得获得任何能力。
10. Lookup 返回绑定当前状态、设备与代号；PendingMigration 只在迁移进行中返回真；两者都不应改变状态；Stats 返回绑定总数、已绑定数、迁移中数、已撤销数与已完成迁移数。
11. 快照必须保留绑定状态、设备、代号、更新时间、进行中的迁移与已完成迁移计数；恢复后代号必须从原值继续递增，进行中的迁移仍可完成或中止，已撤销标记不得丢失。
12. Restore 不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot 且现有内容不变；Config 返回构造时的上限。

硬约束：同一会话的迁移发起、完成、中止与撤销必须在一步内完成，并发请求只能观察到迁移前或迁移后的状态（并发/原子）；绑定代号、进行中的迁移与撤销标记必须随快照往返，恢复后不得回退代号或复活旧设备（快照/恢复）；迁移期间旧设备只读、完成后旧绑定立即失效，任何写入都失败关闭（失败关闭）。

请交回迁移期间旧设备读写裁决、迁移完成后新旧设备的能力差异，以及并发发起迁移时赢家数量与失败计数。

## 运行方式

```bash
go test ./...
```
