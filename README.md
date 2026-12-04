# batch60-go-safety-net-03

模块路径：`gsb/batch60-go-safety-net-03`
包名：`task`
实现文件：`negative_cache_guard.go`
用例目录：`tests/`

## 题面

否定应答在存活期结束后仍被当作有效命中，解析器长期返回不存在；权威侧的 CNAME 已经变化，旧的否定项还在屏蔽新的解析结果；存活期为零的应答被写进缓存后再也没有失效。这些问题让否定缓存从加速手段变成了错误来源，也成为解析链路被攻击的入口，缓存条目、失效计数与代号也无法对应。需要在模块 `gsb/batch60-go-safety-net-03` 的文件 `negative_cache_guard.go` 中实现包名 `task`、核心类型 `NegativeCacheGuard` 的否定缓存看护：写入、命中、续期、指纹观察、失效、清理以及快照恢复。

公开接口：NewNegativeCacheGuard(cfg NegativeCacheConfig) *NegativeCacheGuard；Config() NegativeCacheConfig；SetNow(now time.Time)；Store(name string, qtype uint16, kind NegativeKind, fingerprint string, ttl time.Duration) (NegativeEntry, error)；Lookup(name string, qtype uint16) (NegativeEntry, bool)；Inspect(name string, qtype uint16) (NegativeEntry, bool)；Refresh(name string, qtype uint16, fingerprint string, ttl time.Duration) (NegativeEntry, error)；Observe(name string, qtype uint16, fingerprint string) error；Invalidate(name string, qtype uint16) error；Purge() int；Stats() NegativeCacheStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. Store 要求名称非空、查询类型非零、指纹非空，否则返回 ErrInvalidRequest；种类只能是 nxdomain 或 nodata，否则返回 ErrInvalidKind；存活期必须为正，否则返回 ErrInvalidTTL。
2. 存活期为零的应答不得写入缓存，也不得留下可命中的条目；负存活期同样按非法处理。
3. 存活期超过 MaxTTL 时按 MaxTTL 处理，到期时刻不得超过当前时刻加 MaxTTL；非正 MaxTTL 表示不设上限。
4. 条目写入后处于已缓存；Lookup 只在当前时刻早于到期时刻时命中，等于或晚于到期时刻都不得命中，但条目要保留为已过期供检查。
5. Inspect 返回任意状态的条目，包括已过期；未知键返回 false；Lookup 与 Inspect 都不得改变条目状态、续期或清除条目。
6. Refresh 只更新已存在条目，未知键返回 ErrEntryNotFound；它使用新存活期与新指纹续期，代号加一，并进入已刷新；存活期上限同样生效。
7. Store 对同一个名称与查询类型是覆盖写入，代号加一，覆盖后状态回到已缓存；覆盖不得增加条目总数，并必须立即替换旧指纹与到期时刻。
8. Observe 记录权威侧指纹；指纹与缓存项不同时，旧否定项必须立即失效并计入失效数；指纹相同或键不存在时不改变缓存。
9. Invalidate 删除指定条目并计入失效数，未知键返回 ErrEntryNotFound；Purge 只删除已过期条目并返回删除数量，不得删除仍然有效的条目。
10. 条目总数受 MaxEntries 限制；写入新键前先清理已过期条目，仍然达到上限则返回 ErrCacheBudget 且不写入；同一个键的覆盖不受条目上限影响。
11. 快照保存上限、失效计数与全部条目，包括状态、代号、指纹与时间；恢复后命中结果、统计、代号必须一致，恢复不改变调用方时间基准；Restore 拒绝空载荷、非 JSON、版本不符、重复键、空名称、非法种类或时间矛盾，返回 ErrBadSnapshot 且现有状态不变。

硬约束：同一键的代号必须单调递增；指纹变化必须使旧否定项立即失效，这是重绑定防护的核心，不能继续命中；写入与清理必须原子，达到上限时失败关闭；快照恢复必须保留代号、指纹与失效计数；到期判定只依赖调用方设置的时间基准。

请交回到期前后的命中结论、达到条目上限时的拒绝计数，以及快照往返后仍保持原代号与指纹的条目清单。

## 运行方式

```bash
go test ./...
```
