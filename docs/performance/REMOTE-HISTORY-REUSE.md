# B-01：未变化历史复用紧凑任务输入

测量日期：2026-12-08。本步为已加载会话复用未变化历史的紧凑任务输入及来源位置；每次正文页仍独立复制。B-01 的历史更新增量索引尚未完成。

## 实现与失效边界

`sessionTurns` 包装现有 `core.Signal[[]turn]`，保留 `Get` 的依赖跟踪及每次 `Set` / `Update` 的通知语义。底层信号为私有字段；所有写入统一在执行修改函数、发布及同步通知读者前清除派生快照。原地编辑、同切片和同长度写入、追加、截断及清空都重新构造摘要输入，不按长度猜测是否变化。

紧凑输入和来源位置仅在首次远程读取时构造，所有权属于该会话的历史容器，不新增响应式订阅、根计算或全局索引。删除会话后没有新增的全局缓存引用；同 ID 的新会话使用新容器。缓存不保留正文页，普通翻页、未变化刷新和仅 live 更新可复用它。当前状态、标题、live 文本和工具仍由每次 UI 捕获提供；每次请求只复制目标页的 turn/step/tool。已捕获请求可持有旧的只读紧凑输入，后续写入不会修改它，沿用既有一致快照语义，不新增删除或撤权保证。

未变化请求的 UI 数据处理约为 `O(P)`，后台摘要解析仍按紧凑任务/通知数增长。首次读取和每次历史写入后的下一次读取仍须 `O(N)` 扫描，任务密集历史的缓存也随任务数增长；没有完成 B-01 的写入增量读模型，未覆盖未加载会话的文件读取优化。

## 测量方法

前一实现为 `386edf5b9`；其后并行提交 `67874c8af` 及本轮并行工作未改动本次分页、任务投影、基准或历史容器路径。本轮用同一测试二进制、相同 P0 v1 fixture 比较三条路径：`rebuild` 每次调用原有的完整紧凑输入捕获函数，`unchanged` 预热后重复读，`invalidated` 每次先用相同切片调用 `Set` 再读取。`rebuild` 是同二进制中的旧算法对照，不是独立旧提交的端到端结果。各路径使用同样的预热及固定输出，首次未预热成本不能用热读数字替代。

Windows amd64、Go 1.27.4、NSGo v0.5.0、i5-12400 / 12 个逻辑处理器、默认 GC；500/5000/50000 turn 的三个 v1 fixture SHA-256 保持不变。

```text
go test ./internal/workbench -run '^$' -bench '^BenchmarkRemoteTranscriptRefresh$' -benchmem -benchtime=100ms -count=3 -timeout=30s
```

snapshot 测 UI 捕获的数据处理，pipeline 另含任务解析/导航、正文转换和相同 DTO 的 JSON 编码。构造 fixture、预热和建根不计时，`invalidated` 的写入失效计时。没有测 UI 排队、HTTP、客户端、冷文件读取、进程树内存或任务密集历史。短样本未隔离伴随进程、未交错配对或计算置信区间，操作均值中位数不是 p95，`B/op` 不是常驻内存。

## 结果

三规模[初测原始输出](remote-history-reuse-benchmark.txt)全部通过（9.517 s）。下表为各三个操作均值样本的中位数，列内依次为 `rebuild → unchanged → invalidated`；各阶段分别测量，不能相加。

| turns / 阶段 | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| 500 / snapshot | 32,626 → 11,813 → 36,323 | 20,560 → 18,512 → 20,640 | 48 → 42 → 49 |
| 500 / pipeline | 121,959 → 91,413 → 116,174 | 123,060 → 121,628 → 123,778 | 123 → 117 → 124 |
| 5000 / snapshot | 281,910 → 5,740 → 275,821 | 20,560 → 18,512 → 20,640 | 48 → 42 → 49 |
| 5000 / pipeline | 401,868 → 91,820 → 395,447 | 121,994 → 119,699 → 121,888 | 123 → 117 → 124 |
| 50000 / snapshot | 3,949,356 → 4,011 → 4,664,334 | 20,560 → 18,512 → 20,640 | 48 → 42 → 49 |
| 50000 / pipeline | 5,422,310 → 98,694 → 4,266,842 | 139,452 → 118,516 → 148,722 | 126 → 117 → 128 |

初测中五万 turn 写入后 snapshot 的中位数比 rebuild 高约 18.1%，但 pipeline 反而低约 21.3%，因此不能据此认定写入无退化。没有修改实现，针对该不确定性补充以下较长样本；保留初测，未筛除不利结果。

```text
go test ./internal/workbench -run '^$' -bench '^BenchmarkRemoteTranscriptRefresh$/^turns=50000$' -benchmem -benchtime=300ms -count=5 -timeout=30s
```

[补充原始输出](remote-history-reuse-followup.txt)全部通过（13.728 s），五次样本中位数如下，列顺序同上：

| 50000 turn 阶段 | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| snapshot | 4,479,257 → 4,873 → 4,291,952 | 20,560 → 18,512 → 20,640 | 48 → 42 → 49 |
| pipeline | 4,488,011 → 95,269 → 4,483,662 | 126,822 → 118,385 → 130,312 | 124 → 117 → 125 |

补充样本中 snapshot 的 rebuild 范围为 3.851–4.853 ms，invalidated 为 4.132–4.433 ms；pipeline 分别为 4.383–4.690 ms 和 4.158–4.920 ms，区间重叠。写入后读取仍线性重建，多保留一个快照结构，snapshot 每次多 80 B 和一次分配；没有从短样本证明所有写入场景或 UI p95 均不退化。

确定的结构性变化是未变化读取跳过历史扫描。本稀疏任务 fixture 的五万 turn 热读组合微基准中位数约 0.095 ms，对照约 4.488 ms（约 47.1 倍）；这只适用于该同二进制的数据处理热路径。首次/写入后成本、任务密集缓存空间、真实请求延迟和整体内存仍待验收，不能据此完成四项目标。

## 正确性验证

新增历史容器回归覆盖依赖跟踪、失效发生在修改前、原地工具状态/来源 ID/完成通知/结构化通知更新、同切片 `Set`、追加、截断、空历史、翻页复用和旧请求隔离。真实 `remoteTranscript` 回归覆盖分页、仅 live 更新、历史修改和同 ID 会话替换；继续运行既有全历史等价、绝对游标、稀疏来源、隔离及任务状态测试。

```text
go test ./internal/workbench -run '^(TestSessionTurnsRemoteSnapshotInvalidation|TestRemoteTranscript(RefreshInvalidation|SnapshotMatchesFullHistory|SnapshotSparseNavigation|SnapshotLocationsBounded|SnapshotOwnsMutableSlices|LoadedPageMatchesFullHistory)|TestRemotePerformanceFixture|TestRemoteSessionActivityLinksAndTaskCompletion|TestDelegation(LiveReceiptKeepsSourceTurn|TaskNotificationsSettleBackground|ProjectionUsesTerminalNotice))$' -count=1 -v -timeout=30s
```

[回归原始输出](remote-history-reuse-validation.txt)记录 12 项顶层测试全部通过（0.680 s），三个 fixture SHA-256 与 P0 一致。原有十处测试文件中的十一处直接信号初始化改用历史容器；其余断言保持原样。首次编译暴露这些初始化的类型不匹配，适配后又被并行任务的 `captureDelegationCandidate` 签名与调用方暂时不一致阻塞；未修改并行任务文件，待其调用方适配后才重新运行。未执行全仓构建或全量测试。
