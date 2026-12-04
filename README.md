# batch60-go-safety-vuln-04

模块路径：`gsb/batch60-go-safety-vuln-04`
包名：`task`
实现文件：`waf_priority_arbiter.go`
用例目录：`tests/`

## 题面

同一批攻击请求在两条规则同时命中时，一次被放行、一次被阻断；优先级相同的允许规则和阻断规则谁生效取决于规则写入顺序；低优先级的阻断规则还能把高优先级允许规则的结果覆盖掉。规则集合每次加载后的匹配顺序并不一致，同一请求在不同实例上得到不同动作；审计记录只留下最终动作，无法还原是哪几条规则共同抬高了异常分。范围是 gsb/batch60-go-safety-vuln-04 的 waf_priority_arbiter.go，包名 task，核心类型 WafPriorityArbiter，负责规则登记、请求匹配、优先级裁决、异常分汇总与快照恢复。

公开接口：NewWafPriorityArbiter(cfg WafConfig) *WafPriorityArbiter；Config() WafConfig；AddRule(rule Rule) error；RemoveRule(id string) error；Rules() []Rule；Lookup(id string) (Rule, bool)；Matches(req WafRequest) []Rule；Evaluate(req WafRequest) (Decision, error)；Stats() WafStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 规则标识非空且唯一，重复返回 ErrRuleExists；优先级必须为正，动作只能是 block、allow、log，至少配置路径前缀或请求体片段之一，异常分不得为负，否则返回 ErrInvalidRule。
2. 规则数受 MaxRules 限制，达到上限返回 ErrRuleBudget；移除规则后名额释放；未知规则移除返回 ErrRuleNotFound，Lookup 对未知标识返回 false。
3. 匹配采用与语义：配置了路径前缀就要求前缀命中，配置了请求体片段就要求包含，两个都配置时必须同时满足；未配置的维度不参与判断。
4. 匹配结果按优先级从高到低排列，同优先级按规则标识升序排列；Rules 返回同样的全序，不得受登记顺序影响。
5. Evaluate 以匹配结果中的第一条作为裁决规则：block 阻断、allow 放行、log 记录；没有任何规则命中时动作为 pass，规则标识为空。
6. 允许规则只要排在阻断规则之前，就必须放行；低优先级阻断不得覆盖高优先级允许。
7. 同优先级冲突按规则标识升序裁决，不允许按写入时间或映射遍历顺序决定。
8. 异常分为所有命中规则分值之和，与最终动作无关；Decision 同时给出命中规则标识序列与裁决优先级。
9. Evaluate 每次调用都必须完整计数：已评估、阻断、放行、记录与直接通过五类计数与调用次数一致；失败匹配不产生半条记录；Stats 同时给出规则数与移除计数。
10. 快照保留规则集合、全部计数与移除计数；恢复后移除的规则不得复活，计数从原值继续；空载荷或不可识别载荷返回 ErrBadSnapshot 且现有内容不变。
11. 并发评估与规则增删必须原子：同一请求的裁决要么看到完整旧规则集，要么看到完整新规则集，计数不得丢失或重复。

硬约束：顺序/确定性，规则全序与裁决只由优先级和标识决定，与登记顺序无关；快照/恢复，规则与计数必须整体往返；并发/原子，评估与增删不得互相看到半更新状态；上限/预算，规则数达到 MaxRules 后必须失败关闭；计数必须在裁决完成时一次性提交并保持稳定。

请交回两条冲突规则的裁决顺序、同一请求的异常分构成，以及恢复快照后继续评估得到的计数。

## 运行方式

```bash
go test ./...
```
