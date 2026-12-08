# B-01：末轮嵌套工具更新复用历史任务输入

实施日期：2026-12-08；基线提交 `626d036ef`。在[嵌套快照隔离修复](REMOTE-NESTED-ISOLATION.md)之后，本步将命中末轮的嵌套工具写入接入已有按需尾轮捕获机制，不新增缓存、协议或持久化格式。

## 匹配与失效边界

`updateNestedTool` 保留 live 优先、turn/step 倒序、顶层工具正序、递归父节点先于子节点和子节点正序的首次匹配规则；匹配父工具后仍只合并首个同 ID 子调用，没有则追加。只读 `findNestedRun` 同时用于历史定位和实际递归更新，后者复用已有 `mergeNestedRun`，不在定位阶段改动数组。

命中末轮通过 `UpdateTurn` 写入，已有投影只标记尾轮待更新，多个事件合并至下一次远程读取才捕获。历史命中保持精确下标和通用完整失效，重复 turn ID 不会改写到末轮；缺失父调用保留原空写入通知与完整失效。nil 会话和空父 ID 仍直接拒绝，live 命中不改历史投影，未预热仍首次完整捕获。复制边界继续递归隔离页内子工具数组。

查找仍可能扫描全部历史/工具树，命中子树会在写入回调中再次定位；本步只消除命中末轮后下一次远程读取的全历史重捕获。任务密集输入、首次读取、追加轮次和其他通用历史失效仍待处理。本轮无新增计时样本，不把已有尾轮算法的局部基准解释为真实嵌套工具连接收益，B-01 与四项目标尚未完成。

## 验证

新增十一种定位和失效边界回归：末轮、递归父节点、重复父/子调用及父节点优先、历史与末轮重复 ID、live 优先、追加子调用、空子 ID、缺失父调用、空历史、空父 ID、未预热。核对精确命中对象、合并保留字段、返回值、历史信号通知、延迟捕获/完整失效、最新页/旧页与全历史投影对照及旧请求隔离。

新增真实 `applyEvent` 回归覆盖两层嵌套调用的启动、部分输出和失败结束，核对子工具输出、状态、开始时间、耗时及不泄漏到 live 列表；真实 `remoteTranscript` 核对最新页、旧页、游标、任务导航和旧页内容。既有嵌套 Ask、嵌套隔离、顶层及 Pi/ACP 写入与历史快照回归同时执行。

```text
go test ./internal/workbench -run '^(TestNestedToolUpdatePreservesSelectionAndProjection|TestRemoteTranscriptNestedToolTargetedUpdates|TestTranscriptNestedToolsSnapshotIsolation|TestToolUpdatePreservesSelectionAndProjection|TestRemoteTranscriptToolTargetedUpdates|TestRemoteTranscriptPiTargetedUpdates|TestPiTargetedUpdateEmptyAndAppend|TestSessionTurns(TargetedUpdate|CoalescesTargetedUpdates|RemoteSnapshotInvalidation)|TestRemoteTranscript(ACPTargetedUpdates|RefreshInvalidation|SnapshotMatchesFullHistory|SnapshotSparseNavigation|SnapshotLocationsBounded|SnapshotOwnsMutableSlices|LoadedPageMatchesFullHistory)|TestRemotePerformanceFixture|TestRemoteSessionActivityLinksAndTaskCompletion|TestDelegation(LiveReceiptKeepsSourceTurn|TaskNotificationsSettleBackground|ProjectionUsesTerminalNotice)|TestPiToolMessageSettlesDelegation|TestToolFilePathsSurviveHistoryAndMerges|TestNestedAskSurvivesFollowingAssistantMessage)$' -count=1 -v -timeout=30s
```

25 项顶层测试通过（0.934 s），500 / 5000 / 50000 turn 的 v1 fixture 哈希保持不变；[完整原始输出](remote-nested-turn-update-validation.txt)随报告保留。仅编译和测试 `internal/workbench` 这一直接影响包，未执行全仓构建或测试。
