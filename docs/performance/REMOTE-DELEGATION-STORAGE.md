# B-01：按唯一有效调用预分配任务条目

实施日期：2026-12-08；基线提交 `39bae993c`。本轮仅调整共享函数 `delegations` 的任务条目分配方式。

## 实现与边界

每个 `delegation` 内嵌完整 `toolRun`，原先逐项 append 扩容会反复分配并复制这些较大的记录。现在先用同一识别条件收集有效调用 ID，复用原有 `byCall` 表：`-1` 表示尚未投影的调用；按唯一 ID 数一次预留条目容量，然后仍按历史、step、工具与 live 的原有顺序进行状态投影。首个有效回执决定顺序及来源，后续重复回执覆盖内容；完成通知、结构化通知与 live 不能撤销终态的逻辑未改。

容量按唯一有效调用数确定，不按历史长度、所有工具数或重复回执数预留；空调用 ID、普通工具和未启动的 subagent 不占条目。空历史继续忽略 live，零条目保持原来的 nil 切片。没有新增缓存、所有者、协议、格式或依赖，桌面排序与子会话追加逻辑不变。

代价是增加一次只读工具遍历和每个有效回执的索引写入；共享入口仍是线性遍历，密集任务仍必须输出全部条目。首次 UI 捕获、历史更新复制、名称处理及 DTO 构建不在本次优化内。

## 正确性验证

新增六种边界回归：空历史及 live、无有效任务、仅 live 任务、交错重复回执的首次顺序/原始来源、先通知后回执，以及重复 live 不撤销失败结算。逐项对照完整工具记录、状态与来源，不仅检查数量。现有状态优先级、held/恢复、后台回执、结构化批量通知、历史失效、页快照隔离及真实远程入口回归共同验证共享调用方。

29 项顶层定向测试通过（1.911 s）；稀疏 v1 三种规模及 dense-v1 两组已锁定哈希均保持不变。[完整回归输出](remote-delegation-storage-validation.txt)。只测试直接受影响的 `internal/workbench` 包，未执行全仓构建或测试。

```text
go test ./internal/workbench -run '^(TestDelegationDistinctCallsPreserveOrderAndReceipts|TestDenseDelegationFixture|TestDelegationOutputIDsPreserveNonBackgroundState|TestDelegation(NoticeEnvelopeCompatibility|ProjectionUsesTerminalNotice|LiveReceiptKeepsSourceTurn|TaskNotificationsSettleBackground|ProjectionKeepsBackgroundReceiptsActive)|TestPiSubagents(BackgroundNotificationsReplay|ReceiptRemainsActive|BatchAndUnknownNotifications|HeldLaunchAndResumeReplay|ForegroundRetainsOnlySessionReference|ForegroundDoesNotBorrowOtherDelegateIDs|IgnoresUnrelatedNotificationDetails)|TestPi(DelegateNoticeSettlesWithoutStartingIdleRun|TaskNotificationKeepsCurrentPrompt|CancelledRunSettlesPendingDelegations|ToolMessageSettlesDelegation)|TestRemoteSessionActivityLinksAndTaskCompletion|TestRemoteTranscript(SnapshotMatchesFullHistory|SnapshotSparseNavigation|SnapshotOwnsMutableSlices|LoadedPageMatchesFullHistory|RefreshInvalidation)|TestSessionTurns(TargetedUpdate|CoalescesTargetedUpdates|AppendProjection)|TestRemotePerformanceFixture)$' -count=1 -v -timeout=30s
```

## 分配与时间测量

在同一工作区先完整执行两组基线，再修改生产函数，之后分别运行相同命令。沿用上一轮固定 fixture；Windows amd64、Go 1.27.4、NSGo v0.5.0、i5-12400、12 个逻辑处理器、默认 GC。每组 3 个 100 ms 顺序短样本，未隔离并行工作、电源与温度；各行报告 ns/op、B/op、allocs/op 的样本中位数，不是 p95、随机交错实验或置信区间。

密集组排除捕获与正文转换，只测预热快照的任务投影。稀疏组测既有 `remoteDelegations`，还包含原有全历史导航表，检查新增遍历的成本；两组不能互相比倍率。

```text
go test ./internal/workbench -run '^$' -bench '^BenchmarkDenseDelegationProjection$' -benchmem -benchtime=100ms -count=3 -timeout=30s
go test ./internal/workbench -run '^$' -bench '^BenchmarkRemoteTranscriptLoaded$/^turns=(500|50000)$/^delegations$' -benchmem -benchtime=100ms -count=3 -timeout=30s
```

[密集基线](remote-delegation-storage-before.txt) · [密集候选](remote-delegation-storage-after.txt) · [稀疏基线](remote-delegation-storage-sparse-before.txt) · [稀疏候选](remote-delegation-storage-sparse-after.txt)。四次均完整通过，分别耗时 3.152 s、2.928 s、1.077 s、1.002 s；全部样本保留。

| 场景 | turn 数 | 修改前 ns/op | 修改后 ns/op | 修改前 B/op | 修改后 B/op | allocs/op 前→后 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 密集，全部完成 | 500 | 267,450 | 189,151 | 483,265 | 270,880 | 527→518 |
| 密集，全部后台 | 500 | 9,758,842 | 10,243,617 | 555,549 | 341,183 | 1,043→1,033 |
| 密集，全部完成 | 5,000 | 2,860,073 | 1,768,065 | 8,099,698 | 2,570,704 | 5,065→5,049 |
| 密集，全部后台 | 5,000 | 99,502,500 | 100,307,000 | 8,696,104 | 3,190,736 | 10,111→10,112 |
| 稀疏，原导航路径 | 500 | 35,877 | 35,795 | 27,776 | 27,777 | 7→7 |
| 稀疏，原导航路径 | 50,000 | 7,824,639 | 8,428,658 | 1,747,928 | 1,747,929 | 133→133 |

五千已完成任务的分配减少约 68.3%，后台组减少约 63.3%；主要收益是避免大型条目序列的多次扩容。后台组仍进行长输出 ID 解析，不宣称计时收益；五万稀疏历史中位耗时增加约 7.7%，修改前后样本范围重叠，仍需承认额外遍历的成本，不能据此声称所有场景耗时无退化。稀疏组的单字节分配波动和后台组的小幅分配次数变化不作为改善结论。

本轮不证明端到端交互无退化，也不代表整体内存、保留堆、首次读取或四项目标验收；没有将各轮局部倍率相乘。后续仍需测量首次捕获、任务密集历史更新和实际请求路径。
