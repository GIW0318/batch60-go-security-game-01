# batch60-go-safety-vuln-05

模块路径：`gsb/batch60-go-safety-vuln-05`
包名：`task`
实现文件：`component_identity_resolver.go`
用例目录：`tests/`

## 题面

同一份漏洞物料清单在两个扫描器合并后出现重复组件：命名空间不同的同名组件被并成一条，版本区间只部分重叠的组件又被拆成两条；删除一个来源的组件后，合并结果还保留着已经消失的版本边界。合并后的组件计数与各扫描器的登记次数对不上，区分过的身份在下一次登记时又被自动并回原身份，区间并集也偶尔丢掉一端，审计记录也无法解释差异来自哪一次登记。范围是 gsb/batch60-go-safety-vuln-05 的 component_identity_resolver.go，包名 task，核心类型 ComponentIdentityResolver，负责组件登记、身份合并、身份区分、区间并集与快照恢复。

公开接口：NewComponentIdentityResolver(cfg ResolverConfig) *ComponentIdentityResolver；Config() ResolverConfig；AddComponent(c Component) (Identity, error)；RemoveComponent(componentID string) error；Lookup(identityID string) (Identity, bool)；Identities() []Identity；Components() []Component；Distinguish(identityID string) error；CompareVersions(a, b string) (int, error)；Stats() ResolverStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 组件标识、命名空间与名称都必须非空，任一为空返回 ErrInvalidComponent；组件标识必须唯一，重复返回 ErrComponentExists；版本区间下界必须可解析，不可解析返回 ErrInvalidVersion；上界为空表示精确版本，下界大于上界返回 ErrInvalidComponent。
2. 组件数受 MaxComponents 限制，身份数受 MaxIdentities 限制；达到上限分别返回 ErrComponentBudget 与 ErrIdentityBudget，且不改变已有身份。
3. 命名空间与名称都相同的组件，若版本区间相交，合并到同一身份，身份区间取并集，组件计数加一，状态转为已合并。
4. 命名空间相同、名称相同但版本区间不相交的组件，建立不同身份，各自保持候选状态，不得强行合并；名称不同的组件同样保持不同身份。
5. 命名空间不同但名称相同的组件必须保持不同身份，即使版本区间完全重合也不得合并。
6. 身份标识一旦分配保持不变；相同命名空间、名称与版本区间的并发登记只能产生一个身份，组件计数必须等于成功登记次数。
7. RemoveComponent 只移除指定组件，未知组件返回 ErrComponentNotFound；身份内仍有其他组件时重新计算区间并集，只剩一个组件且此前未被显式区分时状态回到候选，已区分身份保持已区分；最后一个组件移除后身份消失。
8. Distinguish 把身份标记为已区分并关闭自动合并，空身份标识返回 ErrInvalidComponent，未知身份返回 ErrIdentityNotFound；之后相同坐标的组件登记必须建立新身份，原身份保持已区分。
9. Lookup 返回身份当前状态、组件计数与区间；未知身份返回 false；Identities 按身份标识升序排列，Components 按组件标识升序排列；Stats 汇总组件数、身份数、各状态数与移除数。
10. CompareVersions 按点分数字段逐段比较，缺省段按零处理，段数不同但数值相等视为相等；非法版本返回 ErrInvalidVersion。
11. 快照保留组件、身份、区间、状态、标识分配进度与移除计数；恢复后新身份标识不得与已有标识冲突，已区分状态不得丢失；空载荷或不可识别载荷返回 ErrBadSnapshot 且现有内容不变。

硬约束：原子/快照，相同坐标的并发登记只能合并一次，组件计数不得丢失；快照/恢复，组件、身份、区间、状态与标识分配进度必须整体往返；上限/预算，组件数与身份数达到上限后必须失败关闭；确定性，身份标识与排序视图不受登记顺序影响。

请交回重叠区间合并后的身份区间、区分标记生效前后的身份数量，以及恢复快照后继续登记得到的组件计数。

## 运行方式

```bash
go test ./...
```
