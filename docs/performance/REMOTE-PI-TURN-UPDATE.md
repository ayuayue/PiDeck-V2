# B-01：Pi 尾轮写入复用历史任务输入

实施日期：2026-12-08；基线提交 `906146e40`。本步将 Pi 输入回写 `recordPiInput` 和助手消息提交 `commitAssistant` 接入上一轮已实现的 `sessionTurns.UpdateTurn`，不修改增量捕获算法、远程协议或持久化格式。

## 更新边界

两个入口都在 UI 线程读取当前末轮 ID，再定向修改最后一个匹配项；重复和空 ID 沿用历史容器既有语义。已有缓存时，同 ID 尾轮写入只标记待更新，连续输入、通知和助手消息可合并到下一次远程读取，复用未变化的历史任务输入与来源位置。正文页及旧请求的紧凑投影仍独立持有。

`ensureTurn` 新增轮次、空闲完成通知追加系统记录、普通历史写入仍完整失效。空历史上的助手消息仍不创建轮次，保留信号通知及消息级用量/状态处理。工具结果可能按 CallID 修改历史轮次，本步没有改变这些入口。

本次只扩大已验证算法的接入范围，没有新增计时样本；算法对照和限制见 [ACP 尾轮增量报告](REMOTE-TURN-UPDATE.md)，其中倍率不能作为真实 Pi 连接或本轮端到端收益。任务密集序列复制、首次读取、历史修改、追加轮次和未加载文件读取的成本仍待解决，B-01 与四项整体目标未完成。

## 验证

新增两个入口回归：

- 经 `applyEvent(message_end)` 回写输入文本/图片、保留本地 prompt、记录运行中完成通知；提交助手思考、工具前后文本、既有工具结果及新调用，核对顺序、模型、用量、耗时、流式回退和失败状态。连续写入不提前重建历史；真实 `remoteTranscript` 最新页和旧页均对照当前全历史投影，检查绝对游标、任务导航及旧请求隔离。
- 空历史助手消息保持通知且不创建轮次；空历史输入、已完成轮次后的新输入及空闲失败通知继续追加并完整失效，再对照正文和任务投影。

同时执行原有容器失效、ACP 入口、历史快照、任务通知和固定 fixture 回归：

```text
go test ./internal/workbench -run '^(TestRemoteTranscriptPiTargetedUpdates|TestPiTargetedUpdateEmptyAndAppend|TestSessionTurns(TargetedUpdate|CoalescesTargetedUpdates|RemoteSnapshotInvalidation)|TestRemoteTranscript(ACPTargetedUpdates|RefreshInvalidation|SnapshotMatchesFullHistory|SnapshotSparseNavigation|SnapshotLocationsBounded|SnapshotOwnsMutableSlices|LoadedPageMatchesFullHistory)|TestRemotePerformanceFixture|TestRemoteSessionActivityLinksAndTaskCompletion|TestDelegation(LiveReceiptKeepsSourceTurn|TaskNotificationsSettleBackground|ProjectionUsesTerminalNotice)|TestPiDelegateNoticeSettlesWithoutStartingIdleRun|TestPiTaskNotificationKeepsCurrentPrompt)$' -count=1 -v -timeout=30s
```

[原始验证输出](remote-pi-turn-update-validation.txt)记录 19 项顶层测试全部通过（0.909 s），三个 P0 v1 fixture 哈希未变。验证只编译与执行 `internal/workbench`，没有全仓构建或全量测试。
