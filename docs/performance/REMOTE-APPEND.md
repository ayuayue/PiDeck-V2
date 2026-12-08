# B-01：Pi 追加轮次按需捕获新增后缀

实施日期：2026-12-08；基线提交 `184529a13`。本步只把 Pi 的 `ensureTurn` 追加接入历史容器，不改系统卡插入、历史重排、外部协议或持久化格式。

## 所有权与失效

`Append` 保留原信号通知，在同步通知前发布追加后的历史和原不可变投影。下一次远程读取根据缓存的 `turnCount` 捕获新增后缀；若原末轮有待捕获写入，一并重捕获该末轮。连续追加、追加后末轮编辑均可合并到下一次读取，未预热仍首次完整捕获。

合并时复制紧凑前缀序列和实际任务来源索引，不修改旧请求使用的数组或 map。旧末轮若只是 live 来源占位便移除；不再需要的 live-only 索引也被清理，普通轮次连续追加不会让紧凑输入和导航索引按总历史数增长。新后缀中的普通重复 ID 仍覆盖旧任务来源位置，新任务及新 live 末轮按绝对位置建立索引。保留通知/结构化结果供既有任务解析器处理，正文页继续独立复制。

一般历史编辑、`Set`、截断及系统卡插入仍完整失效。追加时若底层 turn 切片扩容，仍可能复制完整切片；合并仍遍历/复制紧凑任务输入，任务密集场景成本按该输入规模增长。没有新增异步缓存或所有者，未改变请求捕获后的既有读语义，B-01 与四项目标未完成。

## 验证与微基准

新增十一种容器边界：普通追加、原尾轮待更新、重复旧来源 ID、新任务重复普通 ID、空 ID、空缓存、未预热、连续追加、追加后末轮编辑、追加后历史编辑、追加后完整替换。对照完整捕获的导航索引、正文页/游标及实际任务投影，核对信号通知、旧请求隔离和历史失效。另用连续 100 次普通追加证明不会遗留 live-only 输入与索引，并通过真实 `ensureTurn` / `remoteTranscript` 检查运行中不重复追加、最新页/旧页和 live 任务来源。更新既有 Pi 输入追加回归的失效预期，系统卡仍要求完整失效。

27 项顶层测试通过（1.066 s），v1 fixture 的 500 / 5000 / 50000 turn 哈希不变；[原始输出](remote-append-validation.txt)保留完整子用例结果。执行命令：

```text
go test ./internal/workbench -run '^(TestSessionTurns(AppendProjection|RepeatedAppendKeepsSparseProjection|TargetedUpdate|CoalescesTargetedUpdates|RemoteSnapshotInvalidation)|TestRemoteTranscript(PiAppendProjection|PiTargetedUpdates|NestedToolTargetedUpdates|ToolTargetedUpdates|ACPTargetedUpdates|RefreshInvalidation|SnapshotMatchesFullHistory|SnapshotSparseNavigation|SnapshotLocationsBounded|SnapshotOwnsMutableSlices|LoadedPageMatchesFullHistory)|TestPiTargetedUpdateEmptyAndAppend|TestNestedToolUpdatePreservesSelectionAndProjection|TestTranscriptNestedToolsSnapshotIsolation|TestToolUpdatePreservesSelectionAndProjection|TestRemotePerformanceFixture|TestRemoteSessionActivityLinksAndTaskCompletion|TestDelegation(LiveReceiptKeepsSourceTurn|TaskNotificationsSettleBackground|ProjectionUsesTerminalNotice)|TestPiDelegateNoticeSettlesWithoutStartingIdleRun|TestPiTaskNotificationKeepsCurrentPrompt)$' -count=1 -v -timeout=30s
```

只编译/测试直接受影响的 `internal/workbench` 包，未执行全仓构建或测试。

微基准在同一二进制内对照通用 `Update` 追加后完整重建与 `Append` 后缀捕获，分别测捕获阶段和捕获→任务投影→正文页→JSON 组合。使用 v1 固定 fixture 的 500 / 5000 / 50000 turn 加一个普通新轮；预留一个 turn 容量，避免混入扩容。两组每次都执行相同的 `Set` 并恢复同一个预热投影，复原成本计时；这是测试内部准备固定前缀的方式，不是生产绕过失效的入口。测量单次追加读取成本，既不代表持续增长历史，也不包含 UI 队列、HTTP、文件读取、切片扩容或整机内存。

```text
go test ./internal/workbench -run '^$' -bench '^BenchmarkRemoteTranscriptAppend$' -benchmem -benchtime=100ms -count=3 -timeout=30s
```

测量通过（9.414 s），[原始三轮样本](remote-append-benchmark.txt)完整保留。环境为 Windows amd64、Go 1.27.4、NSGo v0.5.0、i5-12400、12 个逻辑处理器与默认 GC；未隔离并行工作、温度、电源或 GPU 状态。下表为三个短时顺序样本各指标的中位数，不是 p95、配对随机实验或置信区间。

| turn 数 | 阶段 | 完整重建 ns/op | 后缀捕获 ns/op | 完整重建 B/op | 后缀捕获 B/op | allocs/op 完整→后缀 |
| ---: | --- | ---: | ---: | ---: | ---: | ---: |
| 500 | snapshot | 36,154 | 10,480 | 20,192 | 20,448 | 47→48 |
| 500 | pipeline | 106,842 | 81,068 | 112,807 | 113,174 | 119→120 |
| 5,000 | snapshot | 239,082 | 5,615 | 20,192 | 20,448 | 47→48 |
| 5,000 | pipeline | 376,999 | 86,960 | 112,032 | 111,871 | 119→120 |
| 50,000 | snapshot | 4,200,171 | 5,257 | 20,192 | 20,448 | 47→48 |
| 50,000 | pipeline | 4,445,710 | 96,761 | 133,677 | 110,447 | 122→120 |

五万 turn 普通追加的组合微基准中位数约 4.446 ms→0.097 ms（局部对照约 45.9 倍）；捕获额外分配 256 B / 1 次，反映合并新旧投影的成本，不宣称所有分配指标均下降。该结果不能与其他轮倍率相乘，也不能替代真实连接端到端延迟、首次读取、任务密集、扩容或整机内存验收。
