# B-01：一次分配紧凑历史轮次切片

实施日期：2026-12-08；代码基线 `94e752cb6`。本轮针对已加载密集任务 HTTP 请求完整失效后的分配量；不更改协议、分页预算、任务状态、失效规则或缓存所有者。

## 定位与实现

先对既有 `BenchmarkRemoteTranscriptHTTP/dense-v1/turns=5000/latest/full-write` 做独立 alloc_space 采样。[采样摘要](remote-history-storage-profile.txt)显示，`snapshotRemoteHistory` 占整个采样进程累计分配的 71.25%，其中 `snapshot.delegation` 的逐项追加约占 2.49 GB、约为总采样量的 54%。这是包含 setup、校准、预热和校验的聚合采样，不是单次请求或驻留内存。

捕获先按原顺序记录需要保留的 turn 下标，并在该遍历中维护任务来源位置与后续普通重复 ID 的覆盖；随后按保留数量一次分配 `[]turn`，只重新访问这些来源以复制步骤、工具和结构化通知。较小的下标切片随实际保留数量增长，避免为稀疏历史按总 turn 数预分配大记录，也避免紧凑 turn 切片反复扩容复制。末轮仍为 live 工具保留，后续步骤不会因选择阶段找到首项任务而丢失；空历史保留原来的 nil 切片。

旧请求继续拥有独立的投影及正文页，通用写入仍完整失效，尾轮和追加仍按既有规则按需捕获。完整捕获依然遍历历史，密集任务的步骤/工具复制、来源 map、尾轮更新时的紧凑前缀复制和每次请求任务投影仍有开销；这不是 B-01 的全部实现。

## 正确性

扩充全历史等价用例，覆盖同一轮首个任务之后还有工具、文本通知和结构化通知的情况。定向回归同时检查真实 HTTP 响应 JSON、鉴权拒绝、最新/较早页、绝对来源、普通重复 ID、空历史、旧请求修改隔离，以及尾轮/追加/通用失效；沿用 sparse-v1、dense-v1 五个锁定哈希，不更改 fixture 或基准。

```text
go test ./internal/workbench -run '^(TestRemoteHTTPTranscript(MatchesFullHistory|RejectsUnauthorized)|TestRemoteTranscript(PiAppendProjection|PiTargetedUpdates|NestedToolTargetedUpdates|ToolTargetedUpdates|ACPTargetedUpdates|RefreshInvalidation|SnapshotMatchesFullHistory|SnapshotSparseNavigation|SnapshotLocationsBounded|SnapshotOwnsMutableSlices|LoadedPageMatchesFullHistory)|TestSessionTurns(AppendProjection|RepeatedAppendKeepsSparseProjection|TargetedUpdate|CoalescesTargetedUpdates|RemoteSnapshotInvalidation)|TestTranscriptNestedToolsSnapshotIsolation|TestRemotePerformanceFixture|TestDenseDelegationFixture|TestDelegation(StructuredNoticesKeepReplayOrder|ReceiptIDCorrelation|DistinctCallsPreserveOrderAndReceipts)|TestRemoteSessionActivityLinksAndTaskCompletion)$' -count=1 -v -timeout=30s
```

25 项顶层定向回归通过（0.660 s），五个 fixture 哈希保持不变；[原始输出](remote-history-storage-validation.txt)。未运行全仓构建或测试。

## HTTP 对照

使用与上一轮完全相同的生产 HTTP handler、请求/响应记录器和 UI 测试图，计时包含请求设施，不开启监听器。稀疏 500 / 5,000 / 50,000 turn、密集 500 / 5,000 turn，最新/较早页分别覆盖 unchanged / tail-write / full-write；同值尾轮写入与完整失效不包含 Pi / ACP 事件解码或磁盘读取。方法边界见 [HTTP 基线](REMOTE-HTTP.md)。

```text
go test ./internal/workbench -run '^$' -bench '^BenchmarkRemoteTranscriptHTTP$' -benchmem -benchtime=100ms -count=3 -timeout=30s
```

前后分别保留全部 30 组、各三次短样本：[基线](remote-history-storage-before.txt)、[候选](remote-history-storage-after.txt)。基线在生产代码修改前完成。Windows amd64、Go 1.27.4、NSGo v0.5.0、i5-12400、12 个逻辑处理器、默认 GC；未隔离并行开发、电源、温度或 GPU。下表各列独立取中位数；ns/op 不是请求 p95，没有随机交错或置信区间。

基线完整通过（21.903 s），候选完整通过（21.753 s）；两侧全部 30 组均有 3 个样本，所有响应字节数保持一致。下表列出全部完整失效场景及主要热/尾轮对照，其余原始样本一并保留，未筛样或追加择优重测。

| 输入 / turn 数 / 页 / 状态 | ms/op 前 → 后 | B/op 前 → 后 | allocs/op 前 → 后 |
| --- | --- | --- | --- |
| sparse-v1/500/latest/full-write | 0.151 → 0.159 | 137382 → 135417 | 179 → 179 |
| sparse-v1/500/older/full-write | 0.134 → 0.147 | 136888 → 135611 | 180 → 180 |
| sparse-v1/5000/latest/full-write | 0.424 → 0.419 | 132389 → 130907 | 178 → 178 |
| sparse-v1/5000/older/full-write | 0.421 → 0.410 | 133152 → 131682 | 179 → 179 |
| sparse-v1/50000/latest/full-write | 4.332 → 4.650 | 137141 → 138093 | 179 → 179 |
| sparse-v1/50000/older/full-write | 5.002 → 4.124 | 135017 → 132696 | 180 → 179 |
| dense-v1/500/latest/full-write | 0.793 → 0.692 | 1272938 → 1035266 | 1716 → 1713 |
| dense-v1/500/older/full-write | 0.781 → 0.656 | 1268523 → 1030659 | 1716 → 1714 |
| dense-v1/5000/latest/full-write | 9.518 → 6.149 | 16023556 → 8818211 | 15309 → 15292 |
| dense-v1/5000/older/full-write | 8.454 → 5.267 | 15846411 → 8830005 | 15308 → 15293 |
| sparse-v1/50000/latest/unchanged | 0.115 → 0.127 | 127262 → 127562 | 171 → 171 |
| sparse-v1/50000/latest/tail-write | 0.117 → 0.123 | 128931 → 129205 | 176 → 177 |
| dense-v1/5000/latest/unchanged | 3.351 → 3.355 | 3555261 → 3512380 | 5221 → 5221 |
| dense-v1/5000/latest/tail-write | 4.946 → 3.861 | 5880473 → 5795118 | 5232 → 5232 |
| dense-v1/5000/older/unchanged | 4.296 → 3.868 | 3515939 → 3604596 | 5222 → 5223 |
| dense-v1/5000/older/tail-write | 4.511 → 4.624 | 5746645 → 5804172 | 5232 → 5233 |

五千任务密集历史完整失效时，最新页分配约 16.02 → 8.82 MB/op（下降 45.0%），较早页约 15.85 → 8.83 MB/op（下降 44.3%）。响应仍为 432,433 字节。最新页计时范围基线 7.74–9.69 ms、候选 5.38–6.24 ms；这仅是当前短样本 HTTP 处理路径的对照，不是网络或客户端端到端加速。

稀疏五万轮最新页完整失效中位耗时 4.332 → 4.650 ms（约增加 7.3%，范围 3.87–4.78 / 3.86–4.96 ms 重叠）；五百轮较早页完整失效 0.134 → 0.147 ms（约增加 10.1%）。不能声称所有场景延迟无退化。未变化请求复用既有缓存，不执行新的选择遍历；其计时波动不归为实现收益。尾轮捕获的较小下标切片通常增加 1 次分配，较早页样本还受到编码缓冲分配波动影响。

本轮结构性收益为减少密集历史大记录切片扩容。完整捕获仍为 O(N)，密集任务每次投影、尾轮紧凑序列复制及步骤/工具分配仍待优化；真实 UI 压力、磁盘首次读取、网络和总内存未验收，B-01 与四项总目标仍未完成。
