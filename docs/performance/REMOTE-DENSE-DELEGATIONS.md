# B-01：非后台任务跳过无用的输出 ID 扫描

实施日期：2026-12-08；基线提交 `76d69e6b4`。`delegations` 是桌面任务面板与远程任务摘要的共享投影入口，本轮只调整后台任务 ID 提取的求值条件。

## 行为与范围

投影先根据工具状态与回执判断任务状态，随后才用 `byRun` 关联后续通知。旧代码先执行 `subagentID()` 扫描输出，再判断状态是否为“已转入后台”；对于已完成、失败、停止、运行中或等待中的任务，提取结果最终不会使用。改为先判断该状态，仅后台任务提取用于关联的 ID。状态判定、后台回执识别、完成通知和结构化子代理通知的顺序、重复 live 回执处理及原始来源导航保持原逻辑。

没有新增缓存、版本、所有者或协议。ACP / subagent 判断回执所需的 ID 提取仍执行；后台任务仍进行关联提取。本轮减少无效的输出文本扫描，不消除任务列表构建、编码及紧凑历史遍历的线性下界，也不解决首次 UI 捕获或密集历史更新复制。

## 固定 fixture 与验证

新增独立 `dense-v1` fixture：500 / 5000 个 turn，每个 turn 一个 Agent 任务；每个结果为重复 64 次的 `completed task result\n` 加有效 Agent ID。前台完成组直接返回结果；后台对照组只增加原有 `Agent started in background.` 前缀。所有字符串来自合成数据，原有稀疏 v1 fixture 不变。测量前构造不可变页快照，计时只覆盖 `snapshot.delegations(nil)`，排除捕获、正文转换、UI 排队、HTTP、JSON 编码和客户端渲染。

新增回归逐项检查 500 个任务的 ID、名称、来源与状态，完成结果中的引用 ID 不被失败通知误结算，后台对照组仍正确结算；另覆盖运行、等待、失败、取消及错误标志的状态优先级。现有通知、live、结构化子代理、真实远程读取与历史快照回归直接覆盖共享入口。

500 turn 的 SHA-256 已锁定：全部完成 `c0b8148b3d38f409eec1b1520bdcd57b8282baedfddd821373f1eca927e49a18`，全部后台 `b17cb01f12d99bdb3593c96e9934b30bc13dd6bcd595c801922eb501de433448`；修改前后内容一致。28 项顶层定向测试通过（1.441 s），原有稀疏 v1 的三个规模哈希均不变。命令如下，只编译/测试直接受影响的 `internal/workbench` 包，未执行全仓构建或测试。

```text
go test ./internal/workbench -run '^(TestDenseDelegationFixture|TestDelegationOutputIDsPreserveNonBackgroundState|TestDelegation(NoticeEnvelopeCompatibility|ProjectionUsesTerminalNotice|LiveReceiptKeepsSourceTurn|TaskNotificationsSettleBackground|ProjectionKeepsBackgroundReceiptsActive)|TestPiSubagents(BackgroundNotificationsReplay|ReceiptRemainsActive|BatchAndUnknownNotifications|HeldLaunchAndResumeReplay|ForegroundRetainsOnlySessionReference|ForegroundDoesNotBorrowOtherDelegateIDs|IgnoresUnrelatedNotificationDetails)|TestPi(DelegateNoticeSettlesWithoutStartingIdleRun|TaskNotificationKeepsCurrentPrompt|CancelledRunSettlesPendingDelegations|ToolMessageSettlesDelegation)|TestRemoteSessionActivityLinksAndTaskCompletion|TestRemoteTranscript(SnapshotMatchesFullHistory|SnapshotSparseNavigation|SnapshotOwnsMutableSlices|LoadedPageMatchesFullHistory|RefreshInvalidation)|TestSessionTurns(TargetedUpdate|CoalescesTargetedUpdates|AppendProjection)|TestRemotePerformanceFixture)$' -count=1 -v -timeout=30s
```

## 微基准

同一工作区先完整执行基线，再修改生产函数并运行相同命令；每组 3 个 100 ms 短时顺序样本，保留全部原始输出。环境为 Windows amd64、Go 1.27.4、NSGo v0.5.0、i5-12400、12 个逻辑处理器与默认 GC；未隔离并行工作、温度、电源和 GPU 状态。每项 ns/op 为 Go 每次操作的均值，表中归纳样本中位数；不是请求 p95、随机交错实验或置信区间。

```text
go test ./internal/workbench -run '^(TestDenseDelegationFixture|TestDelegationOutputIDsPreserveNonBackgroundState)$' -bench '^BenchmarkDenseDelegationProjection$' -benchmem -benchtime=100ms -count=3 -v -timeout=30s
```

[基线原始输出](remote-dense-delegations-before.txt) · [候选原始输出](remote-dense-delegations-after.txt) · [回归原始输出](remote-dense-delegations-validation.txt)

| turn 数 | 状态组 | 修改前 ns/op | 修改后 ns/op | 修改前 B/op | 修改后 B/op | allocs/op 前→后 |
| ---: | --- | ---: | ---: | ---: | ---: | ---: |
| 500 | 全部完成 | 11,365,533 | 248,427 | 501,382 | 483,264 | 1,028→527 |
| 500 | 全部后台 | 12,333,190 | 10,035,130 | 553,416 | 555,534 | 1,042→1,043 |
| 5,000 | 全部完成 | 109,041,700 | 2,737,690 | 8,259,696 | 8,099,696 | 10,065→5,065 |
| 5,000 | 全部后台 | 111,134,100 | 95,488,300 | 8,721,528 | 8,708,816 | 10,130→10,120 |

基线通过（3.105 s），候选通过（3.451 s）。五千已完成任务的投影中位数约 109.04 ms→2.74 ms，局部约 39.8 倍；减少约一次 ID 解析分配/任务。后台组仍执行同一 ID 解析路径，短时样本的范围重叠，不能把其中的计时变化归因于此优化；500 后台组的中位分配还略增，不宣称全面改善。

列表构建仍约 8.10 MB / 次，说明返回所有任务的结构成本未解决；测量不包含编码，也未评估保留堆或进程树内存。局部倍率不与前轮倍率相乘，不代表端到端、整体内存或四项总体目标验收。
