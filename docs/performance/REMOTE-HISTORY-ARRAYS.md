# B-01：集中分配紧凑历史的步骤与工具数组

实施日期：2026-12-08；代码基线 `e170f80bd`。本轮只调整紧凑历史捕获中的数组分配方式，沿用分页、任务状态、缓存所有者和失效规则。

## 定位与实现

独立采样既有 `BenchmarkRemoteTranscriptHTTP/dense-v1/turns=5000/latest/full-write`。[alloc_space 摘要](remote-history-arrays-profile.txt)中，步骤和工具逐项追加共约 802.19 MB，占整个采样进程累计分配的 24.55%。该采样包含 setup、校准、预热和校验，不代表单次请求或驻留内存，也不混入前后计时样本。

选择来源时同时统计实际保留的历史步骤和工具，随后为历史前缀分别分配连续数组，按原顺序填入。不会按全部历史长度预分配普通工具；通知、工具筛选及重复 ID 来源语义不变。每个子切片用完整切片表达式限制容量，追加不能覆盖相邻步骤或轮次；结构化通知仍独立克隆。

末轮继续使用独立数组：尾轮替换或追加后，未变化的前缀不会因共用数组而继续持有旧末轮工具输出。前缀捕获本身的生命周期与会话缓存/在途请求一致，不引入池、全局缓存或新状态所有者。选择阶段需要统计所有符合条件的工具，不再在发现首项任务后提前退出；多步骤、多工具的任务轮次会增加选择扫描工作。完整捕获仍为 O(N)，密集任务每次投影和尾轮紧凑 turn 序列复制仍待处理。

## 正确性

新增相邻切片隔离回归，覆盖多轮多步骤、普通工具过滤、同一步多个任务及混合通知、末轮独立捕获、空步骤的 nil 形式、子切片容量、追加不污染相邻内容和来源修改隔离。沿用真实 HTTP JSON/鉴权检查及尾轮、追加、历史编辑失效回归；sparse-v1 / dense-v1 五个锁定哈希不变，未修改 fixture 或基准。

```text
go test ./internal/workbench -run '^(TestRemoteHistorySiblingSlicesStayIsolated|TestRemoteHTTPTranscript(MatchesFullHistory|RejectsUnauthorized)|TestRemoteTranscript(PiAppendProjection|PiTargetedUpdates|NestedToolTargetedUpdates|ToolTargetedUpdates|ACPTargetedUpdates|RefreshInvalidation|SnapshotMatchesFullHistory|SnapshotSparseNavigation|SnapshotLocationsBounded|SnapshotOwnsMutableSlices|LoadedPageMatchesFullHistory)|TestSessionTurns(AppendProjection|RepeatedAppendKeepsSparseProjection|TargetedUpdate|CoalescesTargetedUpdates|RemoteSnapshotInvalidation)|TestTranscriptNestedToolsSnapshotIsolation|TestRemotePerformanceFixture|TestDenseDelegationFixture|TestDelegation(StructuredNoticesKeepReplayOrder|ReceiptIDCorrelation|DistinctCallsPreserveOrderAndReceipts)|TestRemoteSessionActivityLinksAndTaskCompletion)$' -count=1 -v -timeout=30s
```

26 项顶层定向回归通过（0.689 s），五个 fixture 哈希保持不变；[原始输出](remote-history-arrays-validation.txt)。未运行全仓构建或测试。中间一次编译遇到并行文件的临时错误 `internal\workbench\ui_workflows_test.go:133:69: expected ';', found runs`；未修改该文件，观察到对应语句已恢复后重跑通过。

## HTTP 对照

```text
go test ./internal/workbench -run '^$' -bench '^BenchmarkRemoteTranscriptHTTP$' -benchmem -benchtime=100ms -count=3 -timeout=30s
```

方法沿用[进程内 HTTP 基准](REMOTE-HTTP.md)：稀疏 500 / 5,000 / 50,000 turn、密集 500 / 5,000 turn，最新/较早页，各测 unchanged / tail-write / full-write。计时包括请求/响应记录器、生产 handler、鉴权、UI 图投递、投影和 JSON 编码；不包含 TCP/TLS、客户端、磁盘读取或真实 UI 负载。同值写入不包含 Pi / ACP 事件解码。

[基线](remote-history-arrays-before.txt)在生产代码修改前完整通过；[候选](remote-history-arrays-after.txt)保留相同全部 30 组、各三次样本。Windows amd64、Go 1.27.4、NSGo v0.5.0、i5-12400、12 个逻辑处理器、默认 GC；未隔离并行开发、电源、温度或 GPU。各列独立取中位数；短样本无随机交错或置信区间，ns/op 不是请求 p95。总内存、真实 UI 和网络端到端效果尚未验收。

基线完整通过（22.158 s），候选完整通过（21.724 s），两侧全部 30 组各有三次样本，全部响应字节数相同。下表列出全部完整失效及主要热/尾轮对照；其余原始样本一并保留。

| 输入 / turn 数 / 页 / 状态 | ms/op 前 → 后 | B/op 前 → 后 | allocs/op 前 → 后 |
| --- | --- | --- | --- |
| sparse-v1 / turns=500 / latest / full-write | 0.131 → 0.134 | 137635 → 137441 | 179 → 179 |
| sparse-v1 / turns=500 / older / full-write | 0.133 → 0.138 | 137749 → 136376 | 180 → 180 |
| sparse-v1 / turns=5000 / latest / full-write | 0.427 → 0.435 | 132392 → 132676 | 178 → 178 |
| sparse-v1 / turns=5000 / older / full-write | 0.409 → 0.433 | 132309 → 131660 | 179 → 179 |
| sparse-v1 / turns=50000 / latest / unchanged | 0.126 → 0.140 | 127414 → 127445 | 171 → 171 |
| sparse-v1 / turns=50000 / latest / tail-write | 0.113 → 0.132 | 128955 → 128934 | 177 → 177 |
| sparse-v1 / turns=50000 / latest / full-write | 5.024 → 4.082 | 134283 → 133842 | 179 → 179 |
| sparse-v1 / turns=50000 / older / full-write | 3.800 → 4.105 | 133676 → 139622 | 180 → 181 |
| dense-v1 / turns=500 / latest / full-write | 0.718 → 1.064 | 1031177 → 1023261 | 1713 → 715 |
| dense-v1 / turns=500 / older / full-write | 0.742 → 0.677 | 1030562 → 1034492 | 1714 → 718 |
| dense-v1 / turns=5000 / latest / unchanged | 3.740 → 3.571 | 3518887 → 3555277 | 5221 → 5221 |
| dense-v1 / turns=5000 / latest / tail-write | 4.732 → 3.938 | 5687790 → 5704133 | 5230 → 5230 |
| dense-v1 / turns=5000 / latest / full-write | 6.559 → 4.853 | 8837475 → 8553236 | 15292 → 5293 |
| dense-v1 / turns=5000 / older / unchanged | 4.318 → 3.468 | 3514203 → 3522300 | 5222 → 5222 |
| dense-v1 / turns=5000 / older / tail-write | 5.184 → 3.719 | 5695341 → 5752695 | 5232 → 5232 |
| dense-v1 / turns=5000 / older / full-write | 7.245 → 5.100 | 8735744 → 8753404 | 15292 → 5298 |

五千任务完整失效请求的最新页分配次数约 15,292 → 5,293（下降 65.4%），较早页约 15,292 → 5,298；最新页计时中位数约下降 26.0%。B/op 最新页约 8.84 → 8.55 MB，较早页约 8.74 → 8.75 MB，因此主要收益是减少小数组分配次数，不据此声称总内存显著下降。最新页计时范围基线 6.26–7.07 ms、候选 4.80–5.12 ms；仅适用于这组进程内处理路径。

短样本的五百任务最新页完整失效中位数约增加 48.3%（范围 0.69–0.76 / 0.98–1.59 ms），因此在不修改代码后追加较长定向对照。基线直接运行修改前采样保留的测试程序，候选仍由 `go test` 运行；两侧使用相同计时函数，不启用 profile。保留全部初始及后续样本，未用后续结果替换上表。

```text
<TEMP>/pinica-history-arrays.test.exe -test.run='^$' -test.bench='^BenchmarkRemoteTranscriptHTTP$/^dense-v1$/^turns=500$/^latest$/^full-write$' -test.benchmem -test.benchtime=300ms -test.count=5 -test.timeout=30s
go test ./internal/workbench -run '^$' -bench '^BenchmarkRemoteTranscriptHTTP$/^dense-v1$/^turns=500$/^latest$/^full-write$' -benchmem -benchtime=300ms -count=5 -timeout=30s
```

[较长基线](remote-history-arrays-small-before.txt)与[较长候选](remote-history-arrays-small-after.txt)均通过。两侧各五个样本，中位数 0.668 → 0.634 ms，范围 0.575–0.940 / 0.581–0.641 ms 重叠；B/op 为 1,027,738 → 1,038,367，allocs/op 为 1,713 → 717。该结果未重现初始幅度的变慢，但没有交错采样和环境隔离，不能证明所有场景无退化，也不能把短样本差异归因于特定环境因素。

五万稀疏较早页完整失效中位数约增加 8.0%，热/尾轮计时也有波动；热请求不执行新的捕获计数，变化不能计为本轮收益。多步骤、多工具输入增加的选择扫描工作尚未单独量化。首次磁盘读取、真实 UI 压力、网络和进程树总内存未验收，B-01 与四项总目标仍未完成。
