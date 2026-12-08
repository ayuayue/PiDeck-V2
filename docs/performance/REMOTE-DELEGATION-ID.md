# B-01：单次任务回执复用 ID 解析结果

实施日期：2026-12-08；基线提交 `b30c322ff`。本轮检查上轮结构化通知对照后，定位到任务分类和通知关联重复解析同一回执 ID 的开销；没有证据据此解释上轮计时上升的全部原因。

## 定位与实现

结构化对照的基线 CPU 采样中，`toolRun.subagentID` 及正则匹配累计占 0.77 s / 2.14 s 样本（35.98%），见[采样摘要](remote-delegation-id-profile.txt)。采样含基准运行、GC 等成本，CPU 样本时间可跨多个核累计，不是请求延迟或通知重放独占耗时。

`delegations` 原先为 subagent / ACP 回执判断后台状态时解析一次 ID，登记通知关联时再次解析。现在使用单次 `add` 调用内的惰性局部变量复用结果，包含空结果；相同调用的后续回执仍独立解析。保持错误、取消、运行和等待状态的优先级，保留元数据校验与输出兜底、文本通知和结构化通知重放顺序、旧 ID 关联及首次来源位置。`acp_delegate` 仍只从输出取 ID，`subagentID` 对该名称本来就委托给相同的 `delegateID`。

没有新增跨回执缓存、会话所有者、协议或依赖；完成态普通 Agent 结果仍不提取 ID。结构化重放循环未改，任务条目及导航分配没有改变。

## 正确性验证

新增 `TestDelegationReceiptIDCorrelation` 五组用例：有效元数据覆盖输出 ID，无效元数据退回输出，ACP 的 runId 优先于 Agent ID，ACP 忽略 subagent 元数据，以及同一调用的重复回执更新 ID 后，两次 ID 的结构化通知都能按原顺序结算最新回执。新测试在修改前后的基准命令中均通过。

31 项顶层定向回归通过（1.279 s），涵盖通知顺序、live/恢复/held/批量结算、真实远程读取、来源导航、失效及旧快照隔离；原稀疏 v1 三种规模和 dense-v1 两组的五个锁定哈希均不变。[完整回归输出](remote-delegation-id-validation.txt)。未执行全仓构建或测试。

```text
go test ./internal/workbench -run '^(TestDelegationReceiptIDCorrelation|TestDelegationStructuredNoticesKeepReplayOrder|TestDelegationDistinctCallsPreserveOrderAndReceipts|TestDenseDelegationFixture|TestDelegationOutputIDsPreserveNonBackgroundState|TestDelegation(NoticeEnvelopeCompatibility|ProjectionUsesTerminalNotice|LiveReceiptKeepsSourceTurn|TaskNotificationsSettleBackground|ProjectionKeepsBackgroundReceiptsActive)|TestPiSubagents(BackgroundNotificationsReplay|ReceiptRemainsActive|BatchAndUnknownNotifications|HeldLaunchAndResumeReplay|ForegroundRetainsOnlySessionReference|ForegroundDoesNotBorrowOtherDelegateIDs|IgnoresUnrelatedNotificationDetails)|TestPi(DelegateNoticeSettlesWithoutStartingIdleRun|TaskNotificationKeepsCurrentPrompt|CancelledRunSettlesPendingDelegations|ToolMessageSettlesDelegation)|TestRemoteSessionActivityLinksAndTaskCompletion|TestRemoteTranscript(SnapshotMatchesFullHistory|SnapshotSparseNavigation|SnapshotOwnsMutableSlices|LoadedPageMatchesFullHistory|RefreshInvalidation)|TestSessionTurns(TargetedUpdate|CoalescesTargetedUpdates|AppendProjection)|TestRemotePerformanceFixture)$' -count=1 -v -timeout=30s
```

## 测量

沿用上轮全部密集和结构化通知基准，fixture 与基准函数本轮均未改。相同工作区完整运行基线后再改生产函数，之后运行同一命令；同期并行提交 `f954c7d92` 未改变这些投影或基准文件。Windows amd64、Go 1.27.4、NSGo v0.5.0、i5-12400、12 个逻辑处理器、默认 GC。每组 3 个 100 ms 顺序短样本，未隔离并行开发、电源、温度或 GPU，不提供 p95、置信区间或端到端结论。以下为每列样本中位数。

```text
go test ./internal/workbench -run '^TestDelegationReceiptIDCorrelation$' -bench '^Benchmark(DenseDelegationProjection|StructuredDelegationProjection)$' -benchmem -benchtime=100ms -count=3 -v -timeout=30s
```

[修改前原始样本](remote-delegation-id-before.txt) · [修改后原始样本](remote-delegation-id-after.txt)。两次完整通过，分别耗时 3.773 s、3.777 s；无筛样或追加有利重测。

| 场景 | turn 数 | 修改前 ns/op | 修改后 ns/op | 修改前 B/op | 修改后 B/op | allocs/op 前→后 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 密集，全部完成 | 500 | 172,274 | 173,740 | 270,880 | 270,880 | 518→518 |
| 密集，全部后台 Agent | 500 | 11,719,950 | 10,187,870 | 341,032 | 342,987 | 1,033→1,034 |
| 密集，全部完成 | 5,000 | 1,975,818 | 1,823,720 | 2,570,704 | 2,570,704 | 5,049→5,049 |
| 密集，全部后台 Agent | 5,000 | 108,818,400 | 102,125,200 | 3,168,912 | 3,167,112 | 10,097→10,095 |
| 每 turn 含结构化通知 | 500 | 474,198 | 309,433 | 325,094 | 325,100 | 533→533 |
| 每 turn 含结构化通知 | 5,000 | 6,608,656 | 3,782,953 | 3,007,356 | 3,007,386 | 5,095→5,095 |

五千结构化通知投影样本中位数减少约 42.8%，基线范围 5.51–6.76 ms，候选 3.75–3.85 ms；本轮消除了该输入中的重复 ID 校验，分配次数不增。普通 Agent 对照原本只解析零次或一次，没有重复解析可消除，不能把它们的计时变化归为本次收益；五百完成组中位数略增约 0.9%，不声称所有场景都有加速。

该微基准只测预热任务快照的任务投影，不含首次捕获、UI 排队、JSON/HTTP 或客户端渲染；不能据此宣布上轮全部计时变化已经解释，也不与历史轮次倍率相乘。首次捕获、任务密集历史更新复制及实际请求测量仍待推进，B-01 与四项目标尚未验收。

CPU 定位命令为 `go test ./internal/workbench -run '^$' -bench '^BenchmarkStructuredDelegationProjection$/^turns=5000$' -benchtime=1s -count=1 -timeout=30s -cpuprofile <临时采样文件> -o <临时测试程序>`，再用 `go tool pprof -top -nodecount=18 -cum <临时测试程序> <临时采样文件>` 导出摘要。该次采样单独执行，未混入上表比较；临时程序及二进制采样清理，只保留文本摘要。
