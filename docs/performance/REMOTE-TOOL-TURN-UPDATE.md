# B-01：已提交顶层工具更新复用历史任务输入

实施日期：2026-12-08；基线提交 `5e38f593c`。本步只调整 `updateTool` 的历史写入路径，复用已有尾轮定向更新机制，不修改工具结果合并、远程协议或持久化格式。

## 定位与失效边界

查找顺序保留为 live 列表优先、turn 从后向前、step 从后向前、step 内工具从前向后；只更新首个匹配的 CallID。live 命中不写历史。历史查找在 UI 线程完成，命中末轮后通过 `UpdateTurn` 修改该工具，已有历史投影只标记尾轮待更新，下一次远程读取才捕获它。连续工具事件可以合并这一标记。

历史轮次命中继续通过通用 `Update` 按原下标写回并完整失效，避免相同 turn ID 在后续轮次重复时更新错位置。未找到调用时仍执行原有空写入，保留通知和完整失效语义；未预热历史仍首次完整捕获。嵌套工具更新、追加新调用和其他历史写入没有接入此优化。

本步没有新增算法或计时样本，[已有算法对照](REMOTE-TURN-UPDATE.md)不能当作真实工具连接收益。末轮工具匹配仍取决于尾轮 step/tool 数量，未找到调用时仍遍历历史；任务密集序列复制、嵌套写入、追加轮次、首次与文件读取仍待优化，B-01 及四项目标尚未完成。

## 验证

新增八种定位/合并回归：末轮、历史轮次与末轮重复 ID、多个 step/工具重复 CallID、live 优先、缺失调用、空历史、空 CallID、未预热。检查精确命中对象、返回值、信号通知、缓存失效边界和旧请求隔离，再将最新页/旧页及任务摘要对照全历史投影。

新增真实事件回归覆盖 `tool_execution_start`、部分输出、失败结束和权威 `message_end` 工具结果；核对输出、失败状态、本地开始时间和耗时，连续事件不会提前重建历史，随后通过真实 `remoteTranscript` 检查最新页、旧页、游标及任务导航。现有 Pi/ACP 入口、嵌套 Ask、文件引用合并和快照失效回归一起执行。

```text
go test ./internal/workbench -run '^(TestToolUpdatePreservesSelectionAndProjection|TestRemoteTranscriptToolTargetedUpdates|TestRemoteTranscriptPiTargetedUpdates|TestPiTargetedUpdateEmptyAndAppend|TestSessionTurns(TargetedUpdate|CoalescesTargetedUpdates|RemoteSnapshotInvalidation)|TestRemoteTranscript(ACPTargetedUpdates|RefreshInvalidation|SnapshotMatchesFullHistory|SnapshotSparseNavigation|SnapshotLocationsBounded|SnapshotOwnsMutableSlices|LoadedPageMatchesFullHistory)|TestRemotePerformanceFixture|TestRemoteSessionActivityLinksAndTaskCompletion|TestDelegation(LiveReceiptKeepsSourceTurn|TaskNotificationsSettleBackground|ProjectionUsesTerminalNotice)|TestPiToolMessageSettlesDelegation|TestToolFilePathsSurviveHistoryAndMerges|TestNestedAskSurvivesFollowingAssistantMessage)$' -count=1 -v -timeout=30s
```

[原始验证输出](remote-tool-turn-update-validation.txt)记录 22 项顶层测试全部通过（1.013 s），500/5000/50000 turn 的 P0 v1 fixture 哈希未变。只编译和测试 `internal/workbench`，没有全仓构建或全量测试。
