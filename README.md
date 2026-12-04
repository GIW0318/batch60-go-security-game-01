# batch60-go-safety-vuln-01

模块路径：`gsb/batch60-go-safety-vuln-01`
包名：`task`
实现文件：`version_range_matcher.go`
用例目录：`tests/`

## 题面

三个扫描任务对同一份漏洞公告给出了互不相同的受影响结论：同一台主机上的组件在两次比对中先被判为受影响、后又被判为已修复，跨纪元的版本甚至出现高低颠倒；预发布版本落在区间端点时，一次被算进区间，一次被排除。下游的补丁安排因此无法确定哪些主机真正需要处置。范围是 gsb/batch60-go-safety-vuln-01 的 version_range_matcher.go，包名 task，核心类型 VersionRangeMatcher，负责版本解析、版本比较、受影响区间登记、候选判定、区间状态与快照恢复。

公开接口：NewVersionRangeMatcher(cfg MatchConfig) *VersionRangeMatcher；Config() MatchConfig；AddRange(spec RangeSpec) error；RemoveRange(id string) error；Ranges() []RangeSpec；ParseVersion(text string) (Version, error)；CompareVersions(a, b string) (int, error)；Classify(rangeID, version string) (Verdict, error)；ClassifyAll(rangeID string, versions []string) ([]Verdict, error)；Status(rangeID string) (RangeStatus, bool)；Stats() MatcherStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 版本写作“纪元:主.次.修补.修订-预发布”，纪元与前四段数字缺省按零处理；预发布段由点分隔，空段非法；解析失败返回 ErrInvalidVersion，解析结果保留原始文本。
2. 比较顺序固定为纪元、主、次、修补、修订、预发布；纪元大者恒为大，不得被主版本大小反转；预发布小于同版本正式版；比较结果以负、零、正表示小于、等于、大于。
3. 区间登记要求标识与组件名非空，否则返回 ErrInvalidRange；引入版本必须可解析，修复版本为空表示开区间；两者都存在时引入必须严格小于修复，否则返回 ErrInvalidRange。
4. 同一标识重复登记返回 ErrRangeExists；区间数量受 MaxRanges 限制，达到上限返回 ErrRangeBudget 且不改变已有区间，移除区间后名额释放。
5. 判定只使用当前区间：低于引入版本为候选，达到或高于修复版本为已修复，其余为受影响；修复版本为空时不存在已修复状态。
6. 引入端点本身属于受影响，修复端点本身属于已修复；预发布端点是否落入区间必须与比较顺序一致，不能按字符串前缀判断。
7. 未登记区间返回 ErrRangeNotFound；版本非法返回 ErrInvalidVersion；失败判定不得增加任何计数。
8. ClassifyAll 按输入顺序返回同样长度的判定结果，遇到第一个非法版本即失败，且不留下部分计数。
9. Status 返回区间当前候选、受影响、已修复与已评估计数；未知区间返回 false；Stats 汇总区间数、各状态计数、已评估总数与已移除数。
10. RemoveRange 移除区间并使 Status 不再可见；未知标识返回 ErrRangeNotFound；同一标识可以重新登记并从头计数。
11. 快照必须保留全部区间、边界、各状态计数、已评估总数与已移除数；恢复后计数从原值继续，已移除区间不得复活；空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有内容不变。

硬约束：并发/原子，同一区间上的并发判定必须逐次计数，最终总数与调用次数一致，不能丢失或重复；顺序/确定性，区间列表按标识排序，判定结果只由版本与边界决定，与登记顺序无关；上限/预算，区间数达到 MaxRanges 后新登记必须失败关闭；快照/恢复，计数、移除记录与区间边界必须整体往返，恢复失败不得破坏现有内容。

请交回同一版本在三个区间上的判定序列、移除区间前后的状态计数，以及恢复快照后继续判定得到的计数。

## 运行方式

```bash
go test ./...
```
