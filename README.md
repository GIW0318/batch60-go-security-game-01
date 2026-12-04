# batch60-go-safety-other-01

模块路径：`gsb/batch60-go-safety-other-01`
包名：`task`
实现文件：`log_redaction_arbiter.go`
用例目录：`tests/`

## 题面

日志采集端输出的事件里仍然出现完整凭据：某个字段按规则替换了，但同一凭据嵌在更深的子对象里被原样写出；带前缀的授权字符串只替换了一部分，前后缀仍能还原出敏感串；已经输出的事件再次渲染时又出现原始值。范围是 gsb/batch60-go-safety-other-01 的 log_redaction_arbiter.go，包名 task，核心类型 LogRedactionArbiter，负责维护字段路径规则与敏感串模式、接收结构化事件、一次性完成脱敏、输出规范化结果，并给出不可逆的存储快照。

公开接口：NewLogRedactionArbiter(cfg Config) *LogRedactionArbiter；Config() Config；AddRule(rule Rule) error；AddRuleSet(rules []Rule) error；RemoveRule(name string) error；RegisterTokenPattern(pattern TokenPattern) error；Submit(kind string, fields map[string]any) (Event, error)；Emit(id EventID) ([]byte, error)；Inspect(id EventID) (Event, bool)；Pending() []EventID；Stats() RedactionStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 规则名与路径都必须非空，路径段不能为空；单星号只匹配一层字段，双星号只能出现在末尾并匹配零层或多层；不合法返回 ErrInvalidRule。
2. 规则重名返回 ErrRuleExists；批量加入整批校验，任一规则非法或重名时一条都不加入。
3. 删除未知规则返回 ErrRuleNotFound；同一路径允许用不同规则名分别加入。
4. 敏感串模式要求前缀非空且最短长度不小于四；重复前缀返回 ErrPatternExists；匹配按前缀长度从长到短进行。
5. Submit 要求事件类别非空、字段非空，只接受字符串、布尔、整数、浮点、空值、映射与切片；其他类型返回 ErrUnsupportedValue，顶层字段记为第一层，嵌套超过 MaxDepth 返回 ErrDepthExceeded。
6. 事件数达到 MaxEvents 后 Submit 返回 ErrEventBudget；失败提交不占用事件标识、不写入事件、不增加事件计数。
7. 被规则路径命中的字符串整段替换为掩码；嵌套映射与切片按路径逐层匹配，匹配结果只取决于路径与数据本身。
8. 未被规则命中的字符串仍要扫描敏感串；命中的片段替换为掩码，片段之前与之后的内容原样保留。
9. 脱敏在 Submit 内一次完成，原始值不进入事件记录、快照或统计；对已经脱敏的值再次处理结果不变。
10. 事件标识按提交顺序单调生成；Emit 只接受已存事件，未知标识返回 ErrEventNotFound，重复 Emit 返回逐字节相同的规范化结果，字段顺序固定。
11. Inspect 返回深拷贝，调用方修改返回值不得影响已存事件；Pending 按提交顺序返回尚未输出的事件标识；Stats 中 Fields 统计规则整段替换次数，Tokens 统计敏感串片段替换次数。
12. 快照包含配置、规则、模式、事件、状态与计数，恢复后已输出事件仍是已输出；空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有内容不变，拒绝计数不得因恢复而减少。

硬约束：Submit 的校验、脱敏与写入是一个原子步骤，任何一步失败都不能留下半脱敏事件；事件状态只能按原始、已脱敏、已输出的顺序推进，已输出事件不得再改字段；规范化输出只由事件内容与规则决定，字段顺序与掩码位置必须稳定；事件数、嵌套深度与规则数都受配置上限约束；快照只保存脱敏后的内容，往返后状态与计数不得回退。

交付：交回规则命中与敏感串命中的字段清单、输出前后的规范化字节对照，以及快照恢复后的脱敏结果；测试文件保持原样，不能跳过或写死固定输入；实现只依赖标准库与本地数据，输出字节与快照结果需自行核验。

## 运行方式

```bash
go test ./...
```
