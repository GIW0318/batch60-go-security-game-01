# batch60-go-safety-sys-10

模块路径：`gsb/batch60-go-safety-sys-10`
包名：`task`
实现文件：`setuid_env_guard.go`
用例目录：`tests/`

## 题面

以更高权限执行前，继承下来的预加载变量仍出现在清理后的环境里；同一个环境块被两次提交执行，两次都成功；变量名换成大小写混合后绕过了剥离。这些问题会让提权进程加载攻击者指定的库，也会让一次执行被重复计入审计。需要在模块 `gsb/batch60-go-safety-sys-10` 的文件 `setuid_env_guard.go` 中实现包名 `task`、核心类型 `SetuidEnvGuard` 的环境清理：环境继承、危险变量剥离、区域设置处理、一次性执行与快照恢复。

公开接口：NewSetuidEnvGuard(cfg EnvConfig) *SetuidEnvGuard；Config() EnvConfig；Inherit(vars []EnvVar) (EnvBlock, error)；Sanitize(blockID string) (EnvBlock, error)；Execute(blockID string) (EnvBlock, error)；Inspect(blockID string) (EnvBlock, bool)；StrippedNames(blockID string) ([]string, bool)；Stats() EnvStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 变量名必须非空、只能由字母、数字与下划线组成且不能以数字开头；名字或值含空字节返回 ErrInvalidEnvVar；名字里不允许出现等号；不满足这些规则返回 ErrInvalidEnvVar。
2. 同一次继承中出现完全相同的变量名返回 ErrDuplicateEnvVar；变量数超过 MaxVars 返回 ErrVarBudget；单个值超过 MaxValueBytes 返回 ErrVarBudget；失败不得创建块。
3. 继承成功后生成单调递增的块标识，块状态为已继承，变量保持原始顺序与原始值；Inspect 返回副本，调用方改写副本不得影响内部记录。
4. 清理只作用于已继承块；未知块返回 ErrBlockNotFound；已执行块返回 ErrAlreadyExecuted；已清理块再次清理是幂等成功，剥离清单与计数不得重复累加。
5. 清理按变量名转大写后判定：以 LD_ 开头的加载器变量、GLIBC_TUNABLES、GCONV_PATH、GETCONF_DIR、LOCPATH、NLSPATH、HOSTALIASES、MALLOC_TRACE、RES_OPTIONS、TMPDIR、TZ、BASH_ENV、SHELLOPTS、IFS 与 ENV 必须剥离。
6. 区域设置变量同样影响解析：LANG、LANGUAGE 以及全部 LC_ 前缀变量在清理时必须剥离，不能只处理其中最显眼的一个。
7. 剥离清单按原环境中的出现顺序记录；保留变量按原顺序返回；清理后的块只含保留变量，危险变量不得以任何大小写形式残留。
8. 清理成功把块从已继承推进到已清理；清理不修改原始继承记录，已清理块再次读取时仍能看到剥离清单。
9. Execute 只接受已清理块；已继承块返回 ErrNotSanitized；已执行块返回 ErrAlreadyExecuted；未知块返回 ErrBlockNotFound。
10. 同一个块只能成功执行一次；重复执行失败关闭；执行成功后块状态为已执行，保留变量与剥离清单保持可查。
11. 快照保留块标识、状态、保留变量、剥离清单与序号；恢复后已执行块不得回到已继承或已清理，已清理块不得重新出现危险变量；空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有内容不变。
12. Stats 返回块数、各状态块数、保留变量总数、已剥离变量总数与拒绝次数；拒绝次数在继承、清理与执行失败时递增。

硬约束：同一次继承的环境在并发清理下只能产生一份剥离清单，保留变量与剥离清单必须同属一次判定（并发/原子）；执行是一次性动作，并发提交同一块只能有一个成功，其余必须失败关闭（幂等/顺序）；块状态与剥离清单必须随快照往返，恢复后不得把已执行块重新放行（快照/恢复）；变量数与单值长度都有硬上限，超限失败关闭（上限/预算）；危险变量判定按名字大写后的固定规则执行，不随输入顺序变化（确定性）。

请交回预加载变量在清理后的残留数量、同一块两次执行的成功次数，以及恢复快照后已清理块中保留变量与剥离清单的一致性结果。

## 运行方式

```bash
go test ./...
```
