# log_redaction_arbiter 交付核验报告

- 任务：`gsb/batch60-go-safety-other-01`，包 `task`
- 实现文件：`log_redaction_arbiter.go`（唯一改动的实现文件；`tests/test_log_redaction_arbiter_test.go` 保持原样，未修改、未跳过）
- 验证命令：`go test -v -count=1 ./...`（15/15 通过）、`go test -race -count=1 ./...`（通过）、以及 `/tmp/verify67783` 下仅依赖公开 API 的独立核验程序（`VERIFY RESULT: ALL CHECKS PASSED`）

## 1. 规则命中与敏感串命中字段清单

核验场景配置：规则 `auth.credential`（精确）、`prod.*.api_key`（单层通配）、`trace.span.secret`（精确深层）；模式 `tok_`/`MinLen=8`、`Bearer `/`MinLen=12`、`sk-`/`MinLen=16`；掩码 `[REDACTED]`。

规则整段替换（`Stats.Fields`，共 4 次）：

| 字段路径 | 原始值（仅核验用，不入库） | 落库/输出值 | 命中规则 |
| --- | --- | --- | --- |
| `auth.credential` | `pw-super-secret-123` | `[REDACTED]` | `auth-credential` = `auth.credential` |
| `prod.us.api_key` | `AKIA1234567890ABCDEF` | `[REDACTED]` | `prod-api-keys` = `prod.*.api_key` |
| `prod.eu.api_key` | `sk-live-aaaaaaaaaaaaaaaa` | `[REDACTED]` | `prod-api-keys` = `prod.*.api_key`（规则优先，不再做片段扫描） |
| `trace.span.secret` | `trace-secret-xyz` | `[REDACTED]` | `trace-secret` = `trace.span.secret` |

敏感串片段替换（`Stats.Tokens`，共 6 个片段，分布在 5 个字符串叶子）：

| 字段路径 | 替换前 | 替换后 | 命中模式 |
| --- | --- | --- | --- |
| `header` | `Authorization: Bearer abcdef12345678` | `Authorization: [REDACTED]` | `Bearer ` + 14 个后续字字符（≥12），整段前缀+凭据一起掩码 |
| `note` | `rotation token tok_zzzz9999 done` | `rotation token [REDACTED] done` | `tok_` + `zzzz9999`（8） |
| `backup` | `sk-aaaaaaaaaaaaaaaaaaaa` | `[REDACTED]` | `sk-` + 20 个 `a`（≥16） |
| `tags[0]` | `tok_deadbeef` | `[REDACTED]` | `tok_` + `deadbeef`（8）；切片逐元素按同一路径遍历 |
| `multi` | `first tok_abcd1234 then tok_efgh5678 end` | `first [REDACTED] then [REDACTED] end` | 同串两个 `tok_` 片段，计 2 次 |

未命中的字符串（`service`、`auth.user`、`prod.*.region`、`trace.span.name`、`tags[1]` 等）与布尔/整数/浮点/空值原样保留；`Stats` 实测 `{Events:1 Emitted:0 Rules:3 Patterns:3 Fields:4 Tokens:6 Rejected:0}`。

针对题面三个泄漏点的结论：深层子对象凭据由递归路径遍历 + `*`/`**` 规则覆盖（`prod.*.api_key` 命中两个区域子对象）；带前缀授权串按“前缀 +  maximal word run”整段替换，`Bearer ` 前缀本身也在片段内被掩码，不存在前后缀残留可还原；脱敏在 `Submit` 内一次性完成，存储的只有脱敏树，`Emit` 只序列化已存事件，重复 `Emit` 逐字节相同，再次提交已脱敏字段结果 DeepEqual 不变。

## 2. 输出前后的规范化字节对照

“前”= 对原始输入直接做 `encoding/json` 规范化（即朴素采集端会写出的泄漏字节，仅用于对照，实现中从不落库）；“后”= `Emit` 实际返回的规范化字节（两次 `Emit` 完全相同；map 键按字典序固定，结构体字段顺序固定）。

前（raw canonical，含完整凭据）：

```json
{"auth":{"credential":"pw-super-secret-123","user":"ada"},"backup":"sk-aaaaaaaaaaaaaaaaaaaa","header":"Authorization: Bearer abcdef12345678","metrics":{"active":true,"count":7,"nothing":null,"ratio":0.5},"multi":"first tok_abcd1234 then tok_efgh5678 end","note":"rotation token tok_zzzz9999 done","prod":{"eu":{"api_key":"sk-live-aaaaaaaaaaaaaaaa","region":"eu-west-1"},"us":{"api_key":"AKIA1234567890ABCDEF","region":"us-east-1"}},"service":"gateway","tags":["tok_deadbeef","plain-tag"],"trace":{"span":{"name":"span-1","secret":"trace-secret-xyz"}}}
```

后（`Emit` 规范化输出，重复调用逐字节一致）：

```json
{"ID":1,"Kind":"ingest","Fields":{"auth":{"credential":"[REDACTED]","user":"ada"},"backup":"[REDACTED]","header":"Authorization: [REDACTED]","metrics":{"active":true,"count":7,"nothing":null,"ratio":0.5},"multi":"first [REDACTED] then [REDACTED] end","note":"rotation token [REDACTED] done","prod":{"eu":{"api_key":"[REDACTED]","region":"eu-west-1"},"us":{"api_key":"[REDACTED]","region":"us-east-1"}},"service":"gateway","tags":["[REDACTED]","plain-tag"],"trace":{"span":{"name":"span-1","secret":"[REDACTED]"}}},"State":2}
```

核验断言：上述全部真实凭据串（含 `abcdef12345678`、`zzzz9999`、`abcd1234`、`efgh5678`、`deadbeef` 等）均不出现在 Emit 字节、Inspect 存储树与快照字节中（快照中仅按契约保留已注册的模式前缀配置，如 `"Bearer "`，不含任何凭据值）。

## 3. 快照恢复后的脱敏结果

`Snapshot()` 输出自描述 JSON（`format=gsb-log-redaction-arbiter-snapshot`、`version=1`），包含 Config、Rules、Patterns、Events（提交顺序、ID、Kind、State、脱敏字段树）、NextID 与全部计数；字段树使用带类型标签的编码，整数/浮点/布尔/nil 往返后保持 Go 类型（实测恢复后 `metrics.count` 仍为 `int(7)`、`metrics.ratio` 为 `float64(0.5)`）。

恢复到一个 `Config{MaxEvents:1, MaxDepth:1, Mask:"WRONG-MASK"}` 的全新 Arbiter 后：

- `Config()` 与源 Arbiter 完全相等（恢复为快照内配置 `{MaxEvents:64 MaxDepth:6 Mask:"[REDACTED]"}`）；
- `Stats()` 与快照前完全相等；
- 已输出事件 `ID=1` 的 `State == StateEmitted`，`Pending()` 仅剩未输出的 replay 事件；
- `restored.Emit(1)` 与快照前 `Emit` 字节逐字节相等（见上节“后”）；
- 恢复后继续 `Submit`，新 ID 单调接续（`3`），事件计数累加；携带 `Rejected=1` 的快照恢复后拒绝计数保留，恢复后的失败提交继续累加；
- `Restore(nil)`、`Restore([]byte("not-a-snapshot"))`、`Restore(未知 format)` 均返回 `ErrBadSnapshot`，且现有状态与计数完全不变（先全量校验、后整体换态）。

恢复后事件字段（`Inspect` 深拷贝视图）：

```json
{"auth":{"credential":"[REDACTED]","user":"ada"},"backup":"[REDACTED]","header":"Authorization: [REDACTED]","metrics":{"active":true,"count":7,"nothing":null,"ratio":0.5},"multi":"first [REDACTED] then [REDACTED] end","note":"rotation token [REDACTED] done","prod":{"eu":{"api_key":"[REDACTED]","region":"eu-west-1"},"us":{"api_key":"[REDACTED]","region":"us-east-1"}},"service":"gateway","tags":["[REDACTED]","plain-tag"],"trace":{"span":{"name":"span-1","secret":"[REDACTED]"}}}
```

## 4. 测试与自检证据

`go test -v -count=1 ./...`：15 个用例全部 `--- PASS`（规则校验/批量原子/删除/模式校验/事件与类型深度校验/规则掩码/通配路径/片段扫描/类型保留/Emit 确定性与幂等/Inspect 深拷贝/Pending 顺序/预算/并发原子/快照恢复）；`go test -race` 通过；`go test -count=5` 稳定通过；`go vet ./...` 无告警；`gofmt` 干净。

独立核验程序额外覆盖：非法路径表（空段、`a..b`、`a.**.b`、`a*b`、`***` 等）、`**` 零层匹配自身、最长前缀优先的嵌套前缀、片段前后缀保留、失败提交不占 ID/事件/计数、MaxDepth 边界（2 层放行、3 层拒绝）、MaxEvents 预算、选择性 Emit 后的 Pending 顺序、Inspect 变异隔离、快照坏载荷三类拒绝与计数不变。

复现方式：

```bash
cd /home/admin/feedback/uid67783
go test -count=1 ./...
# 独立公开 API 核验程序位于 /tmp/verify67783（go.mod 用 replace 指向本模块）
cd /tmp/verify67783 && go run .
```
