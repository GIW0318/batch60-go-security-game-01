# batch60-go-safety-vuln-03

模块路径：`gsb/batch60-go-safety-vuln-03`
包名：`task`
实现文件：`reachability_ledger.go`
用例目录：`tests/`

## 题面

一次漏洞符号可达性计算在存在互递归的调用对时长时间不返回；另一台机器上，动态分派点没有登记具体目标，整张图却被标成全部可达；重新计算后，已经不可达的符号仍保留旧标记。同一条从入口到深层符号的链路，在两次计算中给出不同的可达数量；人工确认过的符号在重算后又被改回未到达，而从未登记的符号却出现在可达列表里。下游的漏洞审计因此无法确认哪些符号真正需要处置。范围是 gsb/batch60-go-safety-vuln-03 的 reachability_ledger.go，包名 task，核心类型 ReachabilityLedger，负责符号登记、调用边维护、入口遍历、可达状态确认与快照恢复。

公开接口：NewReachabilityLedger(cfg LedgerConfig) *ReachabilityLedger；Config() LedgerConfig；AddSymbol(name string) error；AddEdge(from, to string) error；RemoveEdge(from, to string) error；SetEntry(name string) error；Entry() (string, bool)；Recompute() (int, error)；Reachable(name string) (bool, error)；State(name string) (SymbolState, bool)；Confirm(name string) error；Symbols() []SymbolInfo；Stats() ReachabilityStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 符号名非空且唯一；重复返回 ErrSymbolExists，空名返回 ErrInvalidRequest；符号数受 MaxSymbols 限制，达到上限返回 ErrSymbolBudget。
2. AddEdge 两端必须已登记，任一端为空返回 ErrInvalidRequest，未登记返回 ErrSymbolNotFound；重复边视为成功且不重复计数；边数受 MaxEdges 限制，超出返回 ErrEdgeBudget。
3. RemoveEdge 要求边存在，否则返回 ErrEdgeNotFound；删除后图结构立即变化，但符号状态保持上次重算结果，直到再次重算。
4. SetEntry 只接受已登记符号，空名返回 ErrInvalidRequest，未登记返回 ErrSymbolNotFound；Entry 返回当前入口及是否存在。
5. Recompute 从入口按广度优先遍历，只把真正可达的符号标为已到达，并返回可达数量；没有入口返回 ErrNoEntry。
6. 调用环只能让遍历终止，不能重复访问或无限扩展；自环与互环都按已访问集合处理。
7. 未登记的动态分派目标不得参与传播，也不得把未知符号标为可达；只有显式登记的边才影响结果。
8. 重算必须整体重置状态：上次可达但本次不可达的符号回到未到达，已确认标记也随之清除；仍然可达的已确认符号保持已确认。
9. Confirm 只允许把已到达符号提升为已确认；未登记返回 ErrSymbolNotFound，未到达返回 ErrSymbolNotReached；重复确认视为成功。
10. Symbols 按符号名升序返回状态与入出边数量；Reachable 对未登记符号返回 ErrSymbolNotFound，State 返回 false；Stats 统计符号数、边数、已到达数、已确认数、未到达数与重算代数。
11. 快照保留符号、边、入口、各符号状态、确认标记与重算代数；恢复后下一次重算的代数必须继续递增；空载荷或不可识别载荷返回 ErrBadSnapshot 且现有内容不变。

硬约束：顺序/快照，遍历顺序与符号列表必须稳定，重算结果与边登记顺序无关；快照/恢复，图结构、入口、状态、确认标记与代数必须整体往返；并发/原子，并发重算与确认不得丢失状态或把未到达符号提升为已确认；上限/预算，符号数与边数达到上限后必须失败关闭；重算前必须清空上一轮状态，确认只能作用于本轮已到达的符号，快照恢复后再次重算的代数必须保持单调。

请交回一条链路的可达数量、删除一条边并重算后的状态差异，以及恢复快照后继续重算得到的代数。

## 运行方式

```bash
go test ./...
```
