# batch60-go-game-dev-15

模块路径：`gsb/batch60-go-game-dev-15`
包名：`task`
实现文件：`pet_state_machine.go`
用例目录：`tests/`

## 题面

战斗结束后，宠物仍停留在攻击状态，对着已经不存在的目标反复出手；主人倒地后，宠物没有回到待命，而是继续参与战斗，直到被另一个目标击倒。进一步观察还发现，同一只宠物倒地后仍能接受跟随指令，生命值与状态对不上，统计里的攻击数量也一直不下降；同一主人的多只宠物在召回时返回顺序不固定，队伍界面的待命数量与真实状态长期对不上，召回过程也没有留下可追溯的记录。范围是模块 gsb/batch60-go-game-dev-15 的文件 pet_state_machine.go，包名 task，核心类型 PetStateMachine，负责宠物生成、跟随、攻击、换目标、伤害、复活、主人召回与快照。

公开接口：NewPetStateMachine(cfg PetConfig) *PetStateMachine；Config() PetConfig；Spawn(petID, ownerID string, maxHP int) error；Lookup(petID string) (Pet, bool)；Follow(petID string) error；Attack(petID, targetID string) error；Retarget(petID, targetID string) error；TargetLost(petID string) error；NotifyOwnerDown(ownerID string) ([]string, error)；ApplyDamage(petID string, amount int) (Pet, error)；Revive(petID string) error；Despawn(petID string) error；Stats() PetStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 生成要求宠物与主人标识非空、生命上限为正，否则返回 ErrInvalidRequest；重复宠物返回 ErrPetExists；初始为待命，生命等于上限；宠物总数受 MaxPets 限制，非正数不设限，超出返回 ErrPetLimit。
2. 跟随让待命宠物进入跟随；重复跟随视为成功；攻击中跟随返回 ErrInvalidTransition；倒地宠物返回 ErrPetDown。
3. 攻击只能从跟随进入，目标标识不得为空；待命直接攻击返回 ErrInvalidTransition；倒地宠物返回 ErrPetDown；进入攻击后记录目标。
4. 换目标只在攻击状态允许，新目标不得为空；其余状态返回 ErrInvalidTransition；同一目标重复设置视为成功。
5. 目标失效只在攻击状态处理，处理后退回待命并清空目标；非攻击状态返回 ErrInvalidTransition。
6. 伤害数量必须为正；未知宠物返回 ErrPetNotFound；倒地宠物返回 ErrPetDown；生命降到 0 进入倒地并清空目标；未到 0 保持当前状态。
7. 复活只对倒地宠物有效，回到待命且生命恢复上限；非倒地返回 ErrInvalidTransition。
8. 主人倒地按主人标识召回其全部未倒地宠物，宠物回到待命并清空目标，倒地宠物保持倒地；主人标识不存在返回 ErrOwnerNotFound；召回结果按生成顺序返回。
9. 移除宠物后查询不到且统计减一；未知宠物返回 ErrPetNotFound；移除后再操作一律按未知处理。
10. Stats 返回总数与待命、跟随、攻击、倒地各自数量；快照保留主人归属、状态、目标、生命与生成顺序，恢复后召回与目标失效仍按原归属工作。
11. Restore 不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot 且现有宠物、状态与统计不变；Config 返回构造时的 MaxPets。

硬约束：同一宠物的并发伤害必须串行化，生命停在 0 后不得继续扣减（并发/原子）；目标失效与主人召回的迁移必须按生成顺序一次完成，不得停留在攻击态（顺序/原子）；宠物数量受上限约束，达到上限必须失败关闭（上限/预算）；状态、目标、生命与生成顺序必须随快照往返，恢复后不得回退（快照/恢复）。

请交回宠物从跟随进入攻击再被击倒的状态序列、主人召回前后的待命数量，以及快照恢复后的目标与生命值。

## 运行方式

```bash
go test ./...
```
