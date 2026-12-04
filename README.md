# batch60-go-game-dev-01

模块路径：`gsb/batch60-go-game-dev-01`
包名：`task`
实现文件：`fixed_step_accumulator.go`
用例目录：`tests/`

## 题面

低帧率场景下模拟被一次大帧间隔推进了过多固定步，角色穿过碰撞体；把同一个帧间隔拆成多次调用后，模拟结果又与一次调用不同；某些调用端上报零间隔时，步进计数仍然增加；回放同一段输入时，帧计划里的余数还会随调用次数漂移，同一段录像得到不同的步号区间。范围是 gsb/batch60-go-game-dev-01 的 fixed_step_accumulator.go，包名 task，核心类型 FixedStepAccumulator，负责把帧间隔折算成固定步、维护累积余数与步号、限制单帧步数并保留可恢复的帧计划。

公开接口：NewFixedStepAccumulator(cfg Config) (*FixedStepAccumulator, error)；Config() Config；Advance(frameID int64, deltaTicks int64) (FramePlan, error)；SetStepTicks(ticks int64) error；SetMaxStepsPerFrame(n int) error；PendingTicks() int64；StepIndex() int64；LastFrame() int64；PlanByFrame(frameID int64) (FramePlan, bool)；Phase() Phase；Reset()；Stats() AccumulatorStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 构造要求固定步长、单帧步数上限与历史条数上限都为正，否则返回 ErrInvalidConfig。
2. 帧号必须严格大于上一帧，重复或回退返回 ErrFrameOrder，且不改变累积量、步号与统计。
3. 帧间隔小于等于零一律拒绝并返回 ErrInvalidDelta；零间隔不得推进任何固定步，也不得改变累积量与最近帧。
4. 累积量加帧间隔后按固定步长取整得到应执行步数，不足一步的余数保留到下一帧，余数始终小于固定步长。
5. 每次执行的步号从上一值连续加一，步记录的模拟刻度等于步号乘以当前固定步长，帧内步按升序排列；相同起始状态与相同帧序列必须得到相同步号与余数。
6. 单帧执行步数受 MaxStepsPerFrame 限制；超出预算的整步被丢弃并计入丢弃步数，不足一步的部分仍保留为余数。
7. 执行步数为零时相位为累积中，不产生步记录；执行步数大于零时相位为已步进，并记录该帧的步列表。
8. 帧计划包含帧号、执行步数、丢弃步数、余数与步号区间；历史只保留最近 MaxHistory 帧，超出的最旧计划被移除；同一帧号的计划不得覆盖已有记录，淘汰顺序按帧号从旧到新。
9. SetStepTicks 与 SetMaxStepsPerFrame 只影响后续帧，已有累积量、步号与历史计划不变；非法值返回 ErrInvalidConfig。
10. Reset 清空累积量、步号、最近帧与历史计划，计数归零并回到空闲相位，之后帧号可重新从任意正值开始。
11. PlanByFrame 对已淘汰或从未出现的帧号返回 false；Stats 返回已接受帧数、执行步数、丢弃步数、拒绝帧数与当前累积量。
12. 快照包含配置、累积量、步号、最近帧、历史计划与统计；恢复后下一次帧号必须继续递增，空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有内容不变。

硬约束：帧号、累积量与步号的更新在同一把锁内一次完成，被拒绝的帧不得留下部分累积；固定步只按整数刻度推进，不读取真实时钟；单帧步数与历史计划条数都受配置上限约束；相同输入序列必须产生逐项一致的帧计划与统计；快照往返后时钟、历史计划与计数必须逐项一致。

交付：交回大帧间隔被拆分后的步号区间、丢弃步数与余数的对照，以及快照恢复后继续推进的帧计划；实现只依赖标准库与本地数据，帧序与恢复推进需自行验证；测试文件保持原样，不能跳过或写死固定输入。

## 运行方式

```bash
go test ./...
```
