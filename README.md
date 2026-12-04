# batch60-go-game-other-01

模块路径：`gsb/batch60-go-game-other-01`
包名：`task`
实现文件：`input_binding_arbiter.go`
用例目录：`tests/`

## 题面

同一组按键在改键后仍触发旧操作，玩家按下组合键时两个操作同时生效；重置默认设置后，个别按键还保留着上一次的绑定；把同一功能换到另一个组合后，旧组合仍然能解析出操作。需要在模块 `gsb/batch60-go-game-other-01` 的文件 `input_binding_arbiter.go` 中实现包 `task` 与核心类型 `InputBindingArbiter`，维护输入组合到操作标识的映射，拒绝重复占用并在复位时清空映射。

公开接口：NewInputBindingArbiter(cfg BindingConfig) *InputBindingArbiter；Config() BindingConfig；Bind(combo InputCombo, actionID string) error；Unbind(combo InputCombo) error；Resolve(combo InputCombo) (string, bool)；Bindings() []Binding；Reset() error；State() ArbiterState；Stats() BindingStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 设备、按键与操作标识必须非空，修饰键不得为空串，首尾空白按空串处理；非法输入返回 ErrInvalidRequest，不写入映射。
2. 一个输入组合只能绑定一个操作；同一组合再次绑定相同操作视为成功且不新增条目，绑定不同操作返回 ErrBindingConflict 并计一次冲突，冲突拒绝时不得覆盖原绑定。
3. 一个操作可以绑定多个输入组合；不同设备上的同名按键属于不同组合，互不冲突，但每个组合仍只能指向一个操作。
4. 组合等价按设备、按键和修饰键集合判断，修饰键顺序与重复不影响等价关系，两个只在修饰键排列上不同的组合不能同时占用。
5. MaxBindings 为正时绑定条目不得超过上限，超出返回 ErrBindingBudget；重复绑定同一组合同一操作不占新名额；非正表示不限制，上限只统计不同组合的数量。
6. Unbind 要求组合存在，否则返回 ErrBindingNotFound；解绑只移除该组合，不影响同一操作的其它组合，未知组合解绑不产生副作用。
7. Resolve 返回组合当前绑定的操作；未绑定或组合非法时返回空串与 false，不产生副作用，也不返回错误。
8. Bindings 按设备、按键、修饰键与操作标识稳定排序返回全部条目，便于比较两份映射，同一组合只出现一次。
9. Reset 清空全部绑定、计一次复位并回到未绑定状态；连续复位不报错，复位计数累计，复位后再次绑定按新映射重新计算上限。
10. Stats 返回当前绑定数、操作数、冲突次数与复位次数；状态按未绑定、已绑定、冲突迁移，成功绑定进入已绑定，冲突拒绝进入冲突，复位回到未绑定，状态只反映最近一次操作结果。
11. 快照保留全部绑定、状态与计数；恢复后解析结果与未中断时一致，且不包含临时输入设备状态；空载荷或不可识别载荷返回 ErrBadSnapshot 且现有状态不变。
12. 并发绑定同一组合的不同操作只能有一个成功，其余返回 ErrBindingConflict；并发的解析不得看到半写入的绑定，并发解绑也不得把成功绑定从结果里抹掉。

硬约束：原子/顺序，绑定、解绑与冲突计数必须整体生效，冲突不得留下半条记录；快照/恢复，映射、状态与计数必须往返一致，恢复后同一组合的解析值不得变化；上限/预算，绑定条目受 MaxBindings 限制，重复绑定不得绕过上限。

请交回同一组合绑定两个操作时的拒绝结果与当前解析值、重置两次后的复位计数，以及快照恢复后同一组合的解析结果。

## 运行方式

```bash
go test ./...
```
