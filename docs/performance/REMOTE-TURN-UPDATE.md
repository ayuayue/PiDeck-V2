# B-01：ACP 尾轮更新复用历史任务输入

测量日期：2026-12-08。本步只处理 ACP 文本/思考刷新和工具追加/更新这两个写入入口；历史容器的其他写入继续完整失效。

## 更新边界与所有权

`sessionTurns.UpdateTurn` 按 ID 从后向前定位，与原 ACP 写法一致；修改前清除缓存可用状态，保留原信号每次写入通知的语义。已有紧凑投影且仅修改最后一轮、ID 不变时，标记尾轮待更新，连续写入只合并该标记。下一次远程读取复制紧凑序列并替换最后一项，复用只读来源位置；正文页仍独立复制。不会在没有远程读取时反复复制任务历史。

最后一轮原本始终保留并索引，ID 不变就不会改变历史来源位置；重复 ID 仍定位最后一次出现，空 ID 也保留原语义。历史轮次修改、ID 更换、首次无缓存和普通 `Set` / `Update` 走完整重建；找不到 ID 不执行回调，保留原有投影及待更新标记，但仍发布信号通知。旧请求所持紧凑数组、来源表和正文页均不被后续写入修改。会话身份和生命周期边界沿用前一步，不引入新的缓存所有者、协议或配置。

普通 ACP 尾轮写入只需定位末项及标记；下一次捕获成本按页大小、尾轮内容和紧凑任务/通知数量增长，约为 `O(P + T + K)`，仍须复制紧凑序列。任务密集历史的该项成本仍可能线性增长，首次读取、历史编辑、其他后端写入和未加载文件读取也未解决；B-01 尚未全部完成。

## 测量方法

基线实现为 `b355eaa61`，随后并行提交 `b021dcbb3` 未修改本轮涉及的 ACP、历史容器、远程投影或基准路径。本轮在同一个测试二进制中比较两条写入后读取路径：`full` 用原有通用 `Update` 修改最后一轮后完整重建；`targeted` 用 `UpdateTurn` 修改相同字段后增量捕获。这是算法对照微基准，并非独立旧二进制或真实 ACP 连接的端到端比较。

使用相同 P0 v1 稀疏任务 fixture（500/5000/50000 turn）；构造、建根和预热在计时外，每次写入及后续读取均计时。snapshot 含写入及 UI 捕获的数据处理；pipeline 再含任务解析、正文转换和相同 Transcript DTO 的 JSON 编码。Windows amd64、Go 1.27.4、NSGo v0.5.0、i5-12400 / 12 逻辑处理器、默认 GC；三个原始 fixture 哈希由回归锁定。

```text
go test ./internal/workbench -run '^$' -bench '^BenchmarkRemoteTranscriptTurnUpdate$' -benchmem -benchtime=100ms -count=3 -timeout=30s
```

短样本未隔离伴随进程、未随机交错或计算置信区间；操作均值中位数不是 p95，`B/op` 不是进程内存。未测 HTTP、UI 排队、真实流连接、首次冷读、任务密集历史或多次写入合并的性能，不能推广为整体后端、内存或可靠性目标已达标。

## 结果

[原始输出](remote-turn-update-benchmark.txt)全部通过（9.685 s）。下表是各三个操作均值样本的中位数，列内依次为 `full → targeted`；阶段独立测量，不能相加。

| turns / 阶段 | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| 500 / snapshot | 28,918 → 9,094 | 20,640 → 20,192 | 49 → 47 |
| 500 / pipeline | 110,457 → 85,427 | 123,978 → 123,233 | 124 → 122 |
| 5000 / snapshot | 233,401 → 5,324 | 20,640 → 20,192 | 49 → 47 |
| 5000 / pipeline | 456,238 → 105,593 | 123,794 → 121,185 | 124 → 122 |
| 50000 / snapshot | 4,056,576 → 5,048 | 20,640 → 20,192 | 49 → 47 |
| 50000 / pipeline | 4,674,587 → 92,073 | 140,852 → 120,196 | 127 → 122 |

本稀疏任务场景中，尾轮写入后的 UI 数据捕获不再随普通历史条数增长；五万 turn snapshot 中位数约 4.057 ms → 0.005 ms，组合 pipeline 约 4.675 ms → 0.092 ms（同二进制局部对照约 50.8 倍）。来源位置表和历史任务输入得以复用，分配量只小幅降低；pipeline 的 JSON 分配会受缓冲复用/GC 影响，不能推算常驻内存改善。该结果未完成 B-01 的全部写入边界或四项总目标，也不能与前轮倍率相乘。

## 正确性验证

新增回归覆盖尾轮文本、新增/移除任务、完成通知、结构化通知、重复/空 ID、历史编辑、改名、缺失目标、空历史和未预热状态；对照全历史投影并检查通知依赖和旧请求隔离。多次写入及缺失目标合并后按需捕获，普通写入丢弃待更新状态。真实 `remoteTranscript` 回归经过 ACP 文本/思考刷新、工具追加和完成、旧轮次更新，继续核对正文、任务和游标；现有 ACP 文本工具顺序、工具本地耗时及历史复用回归一并执行。

```text
go test ./internal/workbench -run '^(TestSessionTurns(TargetedUpdate|CoalescesTargetedUpdates|RemoteSnapshotInvalidation)|TestRemoteTranscript(ACPTargetedUpdates|RefreshInvalidation|SnapshotMatchesFullHistory|SnapshotSparseNavigation|SnapshotLocationsBounded|SnapshotOwnsMutableSlices|LoadedPageMatchesFullHistory)|TestRemotePerformanceFixture|TestRemoteSessionActivityLinksAndTaskCompletion|TestDelegation(LiveReceiptKeepsSourceTurn|TaskNotificationsSettleBackground|ProjectionUsesTerminalNotice)|TestACPUpdatesPreserveTextAndToolOrder|TestACPToolRecordsLocalDuration)$' -count=1 -v -timeout=30s
```

[回归原始输出](remote-turn-update-validation.txt)记录 17 项顶层测试全部通过（1.314 s），三个 fixture 哈希与 P0 一致。一次中间验证被并行改动阻塞：`vet.exe: internal\workbench\process_containment_windows.go:47:9: cannot use process (variable of type *containedProcess) as processContainment value in return statement: *containedProcess does not implement processContainment (missing method completed)`。未修改该任务文件、未关闭 vet；确认 Windows 实现已有 `completed` 方法后重新运行上述完整定向回归并通过。未执行全仓构建或全量测试。
