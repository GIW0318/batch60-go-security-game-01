# batch60-go-safety-other-02

模块路径：`gsb/batch60-go-safety-other-02`
包名：`task`
实现文件：`algorithm_deprecation_guard.go`
用例目录：`tests/`

## 题面

签名服务在切换算法策略后仍接受旧算法：调用方把已弃用算法写成别名，校验直接放行；另一个调用方使用允许列表中的算法但密钥长度明显不足，也被签出了结果；把算法标成已阻断后，别名请求仍然通过；老调用端继续带旧别名调用，新策略只在规范名上生效，同一算法因此出现两种相反结果。范围是 gsb/batch60-go-safety-other-02 的 algorithm_deprecation_guard.go，包名 task，核心类型 AlgorithmDeprecationGuard，负责登记算法与别名、维护允许与弃用状态、按密钥长度下限授权，并给出可恢复的策略快照。

公开接口：NewAlgorithmDeprecationGuard(cfg Config) *AlgorithmDeprecationGuard；Config() Config；Register(spec AlgorithmSpec) error；Canonical(name string) (string, bool)；Deprecate(name string) error；Block(name string) error；Authorize(algorithm string, keyBits int) (Decision, error)；Status(name string) (AlgorithmState, bool)；Policy(name string) (AlgorithmPolicy, bool)；Aliases(name string) []string；Stats() GuardStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 算法规范名非空、别名列表中的每一项非空、最小密钥位数为正；不合法返回 ErrInvalidSpec 且整次登记不生效。
2. 规范名重复返回 ErrAlgorithmExists；别名不得等于任何规范名或已登记别名，冲突返回 ErrAliasConflict，且不能留下部分别名。
3. 算法数量达到 MaxAlgorithms 后返回 ErrAlgorithmBudget。
4. Canonical 对规范名与别名都返回规范名，名称区分大小写；未知名称返回 false。
5. Deprecate 把已允许算法转为已弃用；重复弃用视为成功且状态不变；未知算法返回 ErrAlgorithmUnknown。
6. Block 只能从已弃用进入已阻断；从已允许直接阻断返回 ErrInvalidTransition 且状态不变；重复阻断返回 ErrAlreadyBlocked。
7. Status、Policy、Deprecate 与 Block 对别名和规范名返回同一结果；Policy 包含规范名、最小密钥位数、状态与别名副本，别名按升序排列。
8. Authorize 先解析名称，未知返回 ErrAlgorithmUnknown；已弃用返回 ErrAlgorithmDeprecated，已阻断返回 ErrAlgorithmBlocked。
9. 状态拒绝优先于长度校验：已弃用或已阻断的请求即使给足密钥长度也不得通过，错误不得被长度结果覆盖。
10. 只有已允许算法才继续校验密钥：非正返回 ErrInvalidKeyBits，低于下限返回 ErrKeyTooShort，等于下限视为通过。
11. 通过时返回 Decision，包含规范名、请求名、密钥位数、状态与允许标记；只有成功的授权计入通过计数，所有授权失败计入拒绝计数；失败时返回零值 Decision，不得携带允许标记；Stats 中 Refused 汇总授权失败，Rejected 汇总登记与状态操作失败。
12. 快照包含算法、别名、状态与计数；恢复后别名冲突关系与状态保持，已阻断算法不得回到已允许；状态查询对未知名称返回 false，且不改变任何计数；空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有内容不变。

硬约束：登记与状态迁移在同一把锁内原子完成，别名冲突或非法迁移不能留下部分写入；状态只能按已允许、已弃用、已阻断单向推进，阻断不可撤销；同一请求重复授权结果一致，计数只随成功状态迁移增加；算法数量、别名数量与密钥下限都是硬约束；别名解析结果必须可重复，登记顺序不得影响规范名归属；快照恢复后状态、别名与计数必须与导出时一致。

交付：交回别名解析与状态拒绝的对照、密钥长度边界的授权结论，以及快照恢复前后的状态清单；别名与长度边界需自行验证；实现只依赖标准库与本地数据，测试文件保持原样，不能跳过或写死固定输入。

## 运行方式

```bash
go test ./...
```
