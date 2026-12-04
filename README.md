# batch60-go-game-dev-18

模块路径：`gsb/batch60-go-game-dev-18`
包名：`task`
实现文件：`recipe_unlock_graph.go`
用例目录：`tests/`

## 题面

配方解锁后，玩家退回解锁消耗，配方仍显示为可制作，制作入口继续放行；另一些配方因前置关系互相引用，从赛季开始一直停在锁定状态，永远无法解锁；同一份解锁记录被重复提交时，来源数量还会增加。需要在模块 `gsb/batch60-go-game-dev-18` 的文件 `recipe_unlock_graph.go` 中实现包名 `task`、核心类型 `RecipeUnlockGraph` 的配方解锁图，保存前置关系、解锁来源、制作计数与状态，并支持快照恢复。

公开接口：NewRecipeUnlockGraph(cfg RecipeGraphConfig) *RecipeUnlockGraph；Config() RecipeGraphConfig；SetNow(now time.Time)；RegisterRecipe(spec RecipeSpec) error；Unlock(recipeID, sourceID string) (UnlockRecord, error)；Revoke(recipeID, sourceID string) error；State(recipeID string) (RecipeState, error)；Craftable(recipeID string) (bool, error)；Craft(recipeID string) (CraftResult, error)；UnlockedRecipes() []RecipeState；Stats() RecipeGraphStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 配方标识必须非空；前置列表元素必须非空且不得重复，也不得等于配方自身；重复登记同一配方返回 ErrRecipeExists，其余非法输入返回 ErrInvalidRequest。
2. 登记时允许引用尚未登记的配方，但解锁时前置必须都已登记，否则返回 ErrRecipeUnknown；MaxRecipes 为正时是配方总数硬上限，超过返回 ErrLimitExceeded，非正表示不限制。
3. Unlock 要求配方存在且来源标识非空；未知配方返回 ErrRecipeUnknown，空来源返回 ErrInvalidRequest；前置必须处于已解锁或可制作，否则返回 ErrPrerequisiteLocked，本次不改变状态、不记录来源。
4. 同一配方同一来源只记录一次解锁；重复解锁返回同一记录，来源数与状态都不再变化；不同来源可以分别解锁同一配方，只要还有一个来源存在，该配方就保持已解锁。
5. 配方的状态从已锁定开始：前置满足且至少有一个来源时进入已解锁；自身已解锁且全部前置可制作时进入可制作；Craftable 只对可制作配方返回 true。
6. Craft 只接受可制作配方，否则返回 ErrRecipeLocked；每次成功制作让制作计数加一；单配方制作次数受 MaxCraftsPerRecipe 限制，达到上限返回 ErrCraftBudget，计数不再增加。
7. Revoke 只撤销指定来源的那一条解锁；未知配方返回 ErrRecipeUnknown，未知来源返回 ErrSourceUnknown；撤销后若该配方已没有任何来源，则回到已锁定。
8. 前置被撤销而退回已锁定后，依赖它的下游配方必须从可制作退回已解锁，不得退回已锁定；下游自己的来源仍然保留，前置恢复后可以重新进入可制作。
9. 前置关系出现环时，环上的配方组成一个解锁组：组内任一配方解锁时，组内其余配方一并进入已解锁，组内互相引用的前置视为满足，不得因为环而永久锁死。
10. UnlockedRecipes 按登记顺序返回全部非锁定配方的状态副本，修改返回切片不得影响内部记录；State 返回单个配方状态副本，未知配方返回 ErrRecipeUnknown。
11. Stats 返回配方数、已解锁数、可制作数、解锁来源数与累计制作数；同一配方的来源按首次解锁顺序保存，输出顺序稳定。
12. Snapshot 保留配方定义、来源记录、状态、制作计数与模块时钟；Restore 拒绝空载荷或损坏载荷并返回 ErrBadSnapshot，现有内容保持不变；恢复后撤销仍只影响对应来源，制作计数从原值继续。

硬约束：同一配方同一来源的并发解锁只能记录一次，来源数量与状态只推进一次（并发/原子）；配方状态、来源记录与制作计数必须随快照往返，恢复后不得把可制作配方退回锁定，也不得丢失来源（快照/恢复）；状态推进必须按前置关系顺序执行，撤销不得把下游打回锁定（顺序/原子）；配方总数与单配方制作次数都有硬上限，超限失败关闭（上限/预算）。

请交回一次重复解锁前后的来源数与状态、一次撤销前置后下游配方的状态结论，以及快照恢复后制作计数与来源数的核对结果。

## 运行方式

```bash
go test ./...
```
