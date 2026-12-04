# batch60-go-safety-net-05

模块路径：`gsb/batch60-go-safety-net-05`
包名：`task`
实现文件：`hostkey_rotation_ledger.go`
用例目录：`tests/`

## 题面

某个集群在轮换 SSH 主机密钥后，连接方仍然接受已经退役的指纹；另一次轮换只做了一半，旧密钥与新密钥同时出现在信任集合里，而待生效的下一把密钥有时又被直接当成可信。审计记录显示，问题出在主机密钥集合的状态迁移没有被约束：当前、下一把与已退役三种状态之间缺少明确的推进规则，重叠窗口也没有随快照一起保存。需要在模块 `gsb/batch60-go-safety-net-05` 的文件 `hostkey_rotation_ledger.go` 中实现包名 `task`、核心类型 `HostkeyRotationLedger` 的主机密钥轮换记录，覆盖主机登记、首把密钥登记、轮换开启、提升、退役、信任判定、窗口清理以及记录快照。

公开接口：NewHostkeyRotationLedger(cfg HostkeyConfig) *HostkeyRotationLedger；Config() HostkeyConfig；SetNow(now time.Time)；RegisterHost(hostID string) error；RegisterKey(hostID, fingerprint string) error；BeginRotation(hostID, nextFingerprint string) (RotationWindow, error)；Promote(hostID string) error；Retire(hostID, fingerprint string) error；Trust(hostID, fingerprint string) (bool, error)；Sweep(hostID string) (int, error)；Status(hostID string) (HostkeyStatus, error)；Stats() LedgerStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 主机标识与指纹都必须非空；重复登记同一主机返回 ErrHostExists，未知主机返回 ErrHostNotFound。
2. 每台主机只有一把当前密钥；首把登记后，重复登记同一指纹视为成功，登记另一把返回 ErrKeyInUse；尚未登记当前密钥时开启轮换返回 ErrNoCurrentKey。
3. 同一时刻只允许一个待生效密钥：已有待生效密钥时再次开启轮换返回 ErrRotationPending，且不得改动当前密钥与重叠集合；开启成功返回的窗口必须带上主机、下一把指纹与开启时刻，待生效密钥在提升前不得被信任。
4. Promote 只对已有待生效密钥的主机成功，否则返回 ErrNoPendingRotation；提升必须原子完成：下一把成为当前密钥，旧的当前密钥进入重叠集合并记录到期时刻。
5. Trust 只信任当前密钥与仍在重叠窗口内的旧凭据；未知指纹返回 false 且不报错；主机不存在返回 ErrHostNotFound，指纹为空返回 ErrInvalidArgument。
6. Retire 可移除待生效或重叠中的密钥；退役当前密钥返回 ErrKeyInUse；对已退役密钥重复退役视为成功；从未出现过的密钥返回 ErrUnknownKey。
7. Sweep 清理窗口已经关闭的重叠密钥并返回清理数量；窗口未关闭时返回 0，且不得提前移除旧密钥；未知主机返回 ErrHostNotFound。
8. Status 返回当前密钥、待生效密钥、重叠密钥及各自到期时刻，以及已退役密钥数量；未知主机返回 ErrHostNotFound。
9. Stats 汇总主机数、待生效数、重叠数与退役数；退役操作不改变主机数。
10. 快照必须逐字保留每台主机的当前密钥、待生效密钥、重叠窗口、已退役标记以及重叠窗口时长；恢复后不得回到旧状态，待生效密钥与重叠密钥仍按原到期时刻判定。
11. Restore 拒绝空载荷或无法识别的载荷并返回 ErrBadSnapshot，失败时现有记录不得被部分覆盖。

硬约束：同一主机的并发提升只能有一次成功，其余必须返回 ErrNoPendingRotation，任何时刻都只能有一把当前密钥（并发/原子）；重叠窗口、待生效密钥与退役标记必须随快照往返，恢复后不得重新信任已经退役的密钥（快照/恢复）；重叠密钥按到期时刻判定，窗口结束后的信任结果只能为拒绝（顺序/确定性）。

请交回轮换前后 Trust 的判定结果、重叠窗口到期时刻，以及并发提升的成功与失败计数。

## 运行方式

```bash
go test ./...
```

模块路径 `gsb/batch60-go-safety-net-05`，根包 `task`，实现文件 `hostkey_rotation_ledger.go`。
