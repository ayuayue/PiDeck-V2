# B-01：嵌套工具快照隔离

实施日期：2026-12-08；基线提交 `e3b73f817`。检查嵌套工具定向更新边界时发现，共享快照函数只复制了 turn、step 和顶层工具数组，仍与 UI 共享可变的 `NestedRuns` 子数组。先修复这个隔离前提，本步不调整嵌套工具写入或缓存失效算法。

## 复现与修复

`updateNestedTool` 递归修改子工具，顶层 `updateTool` 的结果合并也会修改已有子工具数组；`remoteMessages` 通过 `toolBodyText` 从直接子工具的名称/动作/详情生成正文。因此，已捕获的页在后台生成响应时可能读到后续更新的子工具内容。通用历史副本还可能携带被后续修改的更深层工具。

新回归通过上述正常写入口更新直接子工具、孙级工具或合并顶层结果，分别检查通用副本、远程冷捕获和缓存路径捕获的旧页。修复前九种组合全部失败，错误为 `nested tool update changed a captured transcript`，见[原始失败输出](remote-nested-isolation-before.txt)。

`cloneTranscriptTurns` 现在递归复制每一层非空 `NestedRuns` 数组，使被复制工具树中的可变子数组独立。图像及既有不可变元数据的所有权、字段值、nil/空切片形态、协议和持久化格式不变。已核对它的直接使用者：远程页及原生历史发布、导出、ACP 归档、续接所有者/初始历史/完成轮次捕获；各入口继续使用同一个复制边界。

复制成本随实际捕获的工具树节点数增长；远程已加载正文仍只复制预算选中的页面，没有恢复整段历史复制。本步没有计时或整机内存结论，也不声称嵌套写入已增量化。任务密集输入、通用历史失效、首次读取等 B-01 剩余成本仍待处理。

## 验证

回归验证旧副本的完整工具结构及远程消息不被正常写入改变，新页能反映当前内容；还检查修改副本的孙级字段不会反向修改 UI 源数据。既有工具选择、Pi/ACP 定向写入、快照失效、嵌套 Ask、导出内容、ACP 归档和续接投影回归同时执行。

```text
go test ./internal/workbench -run '^(TestTranscriptNestedToolsSnapshotIsolation|TestToolUpdatePreservesSelectionAndProjection|TestRemoteTranscriptToolTargetedUpdates|TestRemoteTranscriptPiTargetedUpdates|TestPiTargetedUpdateEmptyAndAppend|TestSessionTurns(TargetedUpdate|CoalescesTargetedUpdates|RemoteSnapshotInvalidation)|TestRemoteTranscript(ACPTargetedUpdates|RefreshInvalidation|SnapshotMatchesFullHistory|SnapshotSparseNavigation|SnapshotLocationsBounded|SnapshotOwnsMutableSlices|LoadedPageMatchesFullHistory)|TestRemotePerformanceFixture|TestRemoteSessionActivityLinksAndTaskCompletion|TestDelegation(LiveReceiptKeepsSourceTurn|TaskNotificationsSettleBackground|ProjectionUsesTerminalNotice)|TestPiToolMessageSettlesDelegation|TestToolFilePathsSurviveHistoryAndMerges|TestNestedAskSurvivesFollowingAssistantMessage|TestShareExportExcludes(SystemNotes|HistorySummaries)|TestRenderSessionExportsDoNotDuplicateFinal|TestACPArchiveTurns|TestACPFileDiffSurvivesArchive|TestSessionContinuationProjectionRoundTripAndPages)$' -count=1 -v -timeout=30s
```

[修复后原始输出](remote-nested-isolation-validation.txt)记录 29 项顶层测试全部通过（1.095 s），包括此前失败的九种组合；500/5000/50000 turn 的 P0 v1 fixture 哈希未变。只编译和测试 `internal/workbench`，没有全仓构建或全量测试。
