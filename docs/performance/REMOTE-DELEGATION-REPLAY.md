# B-01：无结构化通知时跳过重放遍历

实施日期：2026-12-08；基线提交 `6dfed41ba`。本轮处理上一轮任务条目预分配之后，仍会无条件执行的结构化通知重放遍历。

## 实现与范围

原投影依次执行有效调用容量统计、工具/文本通知投影、结构化子代理通知重放。第三步即使没有任何结构化通知，也会再次遍历所有 turn 与 step。现在在已有容量统计中记录一个局部布尔值；工具、文本、live 回执和待结算文本通知全部处理后，若没有结构化通知就直接返回。

含结构化通知时仍执行原来的完整重放循环，保持 turn、step、单 step 通知的顺序，以及结构化通知在文本通知和 live 回执之后应用的优先级。没有引入临时通知列表、缓存、共享所有者、格式或协议变更；上一轮按唯一有效调用预留条目容量的逻辑保留。本轮生产代码净增八行。

这是无通知路径的冗余遍历消除，不改变时间复杂度；容量统计与主投影仍遍历历史，有通知时仍需第三次重放。首次捕获、任务密集历史更新复制及实际请求排队仍未优化。

## 正确性验证

新增 `TestDelegationStructuredNoticesKeepReplayOrder`：前置通知先于任务回执，后续追加 0 / 1 / 64 组跨 turn、跨 step 的通知；检查最后有效状态、结果正文和子会话文件引用，未知任务不影响结果，晚到的文本通知和过期 live 回执不能撤销结构化结算。新测试在修改前后均通过，现有空历史、无有效任务、去重顺序、held/恢复、批量通知、真实远程读取、失效与旧请求隔离回归共同覆盖共享调用方。

30 项顶层定向回归通过（1.338 s），原稀疏 v1 三种规模和 dense-v1 两组的锁定 SHA-256 均不变。[完整回归输出](remote-delegation-replay-validation.txt)。未执行全仓构建或测试。

```text
go test ./internal/workbench -run '^(TestDelegationStructuredNoticesKeepReplayOrder|TestDelegationDistinctCallsPreserveOrderAndReceipts|TestDenseDelegationFixture|TestDelegationOutputIDsPreserveNonBackgroundState|TestDelegation(NoticeEnvelopeCompatibility|ProjectionUsesTerminalNotice|LiveReceiptKeepsSourceTurn|TaskNotificationsSettleBackground|ProjectionKeepsBackgroundReceiptsActive)|TestPiSubagents(BackgroundNotificationsReplay|ReceiptRemainsActive|BatchAndUnknownNotifications|HeldLaunchAndResumeReplay|ForegroundRetainsOnlySessionReference|ForegroundDoesNotBorrowOtherDelegateIDs|IgnoresUnrelatedNotificationDetails)|TestPi(DelegateNoticeSettlesWithoutStartingIdleRun|TaskNotificationKeepsCurrentPrompt|CancelledRunSettlesPendingDelegations|ToolMessageSettlesDelegation)|TestRemoteSessionActivityLinksAndTaskCompletion|TestRemoteTranscript(SnapshotMatchesFullHistory|SnapshotSparseNavigation|SnapshotOwnsMutableSlices|LoadedPageMatchesFullHistory|RefreshInvalidation)|TestSessionTurns(TargetedUpdate|CoalescesTargetedUpdates|AppendProjection)|TestRemotePerformanceFixture)$' -count=1 -v -timeout=30s
```

## 微基准

同一工作区先完整执行基线，再修改生产函数，之后运行相同命令。Windows amd64、Go 1.27.4、NSGo v0.5.0、i5-12400、12 个逻辑处理器、默认 GC；每组 3 个 100 ms 顺序短样本，未隔离并行开发、电源、温度或 GPU 状态。每行报告 Go ns/op、B/op、allocs/op 的样本中位数，不是 p95、随机交错实验或置信区间。

沿用已锁定的 dense-v1 完成/后台组及稀疏 v1。新增结构化通知对照在相同 dense-v1 数据上，逐 turn 将工具改为具有固定 AsyncID 的 subagent，并追加相应完成通知；构造与预热均在计时外，逐项验证最终任务 ID、状态和来源。此对照的 fixture 构造函数在两次测量间未改变，仅注释调整。

密集及结构化组只测预热快照的任务投影；稀疏组测既有 `remoteDelegations`，含原有全历史导航表成本，不能跨组比较倍率。无 HTTP、JSON 编码、UI 排队或客户端渲染计时。

```text
go test ./internal/workbench -run '^TestDelegationStructuredNoticesKeepReplayOrder$' -bench '^Benchmark(DenseDelegationProjection|StructuredDelegationProjection)$' -benchmem -benchtime=100ms -count=3 -v -timeout=30s
go test ./internal/workbench -run '^$' -bench '^BenchmarkRemoteTranscriptLoaded$/^turns=(500|50000)$/^delegations$' -benchmem -benchtime=100ms -count=3 -timeout=30s
```

[密集及结构化基线](remote-delegation-replay-before.txt) · [密集及结构化候选](remote-delegation-replay-after.txt) · [稀疏基线](remote-delegation-replay-sparse-before.txt) · [稀疏候选](remote-delegation-replay-sparse-after.txt)。四次均完整通过，分别耗时 4.307 s、4.002 s、1.189 s、1.109 s；保留全部原始输出。

| 场景 | turn 数 | 修改前 ns/op | 修改后 ns/op | 修改前 B/op | 修改后 B/op | allocs/op 前→后 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 密集，全部完成 | 500 | 166,225 | 146,495 | 270,880 | 270,880 | 518→518 |
| 密集，全部后台 | 500 | 9,074,733 | 9,203,654 | 341,172 | 341,032 | 1,033→1,033 |
| 密集，全部完成 | 5,000 | 1,606,122 | 1,541,297 | 2,570,704 | 2,570,704 | 5,049→5,049 |
| 密集，全部后台 | 5,000 | 93,518,800 | 102,090,100 | 3,168,012 | 3,167,112 | 10,096→10,095 |
| 每 turn 含结构化通知 | 500 | 574,463 | 570,646 | 325,096 | 325,096 | 533→533 |
| 每 turn 含结构化通知 | 5,000 | 5,988,640 | 7,082,673 | 3,007,373 | 3,007,312 | 5,095→5,095 |
| 稀疏，原导航路径 | 500 | 34,300 | 33,591 | 27,776 | 27,776 | 7→7 |
| 稀疏，原导航路径 | 50,000 | 7,939,220 | 7,271,206 | 1,747,928 | 1,747,928 | 133→133 |

五万稀疏历史样本中位数减少约 8.4%，分配不变；已完成任务仍维持上一轮约 2.57 MB / 次的条目分配。不能据本轮样本断言已消除上一轮全部计时退化，更不能将不同轮次倍率相乘。

结构化五千 turn 对照仍走原重放路径，样本中位耗时增加约 18.3%（5.99→7.08 ms）；基线范围 5.86–7.35 ms，候选范围 6.38–7.50 ms，存在重叠。后台对照中位耗时也上升，本轮没有证据将这些变化归因于某一环境因素，也不宣称所有场景延迟无退化。结构上确认的是无通知时减少一次全历史重放，没有新增通知列表分配；仍需受控实验、实际请求测量和首次捕获验证，B-01 及四项目标尚未验收。
