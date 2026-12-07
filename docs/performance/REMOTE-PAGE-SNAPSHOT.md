# B-01：远程正文页快照

测量日期：2026-12-08。此次消除已加载远程正文的全历史深复制，仍保留请求级的全历史扫描和 ID 索引；B-01 尚未完成。

## 所有权与行为

历史 turn、step、tool 存在原地编辑，后台不能直接读取 UI 的可变数组。`remoteTranscript` 现在在同一次 UI 回调中：

1. 沿用原有游标和文本预算选页，只复制至多 20 个 turn 的正文及其 step/tool 数组。
2. 保存所有 turn ID，以及任务摘要需要的工具、通知和结构化任务结果。普通页外正文、普通 step/tool 不进入摘要副本。
3. 与现有代码一样取得 live 文本、工具、状态和父子链接；后台沿用原有任务解析器，再构造消息与 JSON。

消息生成显式保留绝对 turn 偏移，因此图片引用、工具图片引用、任务导航、游标和单行裁剪规则不变。摘要保留原始顺序、重复 ID 的最后位置，以及 live 工具的最后 turn 归属。`cloneTranscriptTurns` 的其他调用者保持原有实现；图片字节和工具的 subagent 元数据仍由现有不可变所有者持有，新增的结构化通知副本不共享可变数组。

快照仅存在于单次请求，没有跨请求缓存、后台索引发布或重试。普通 live 推进、编辑、删除和换代发生在 UI 捕获之后时，当前请求继续交付捕获时的一致旧视图，沿用已有远程读取语义；后续请求重新捕获。图片资源仍使用现有绝对索引和时间戳校验。原生会话磁盘读取的缓存发布保护没有改变，也未新增撤权或删除保证。

## 测量边界

基线为 `c063949dd` 的加载路径，已包含通知封套优化；候选为本报告同一提交的页快照实现。使用同一工作区和 [P0 的 v1 固定 fixture](REMOTE-LOADED-BASELINE.md)，三档 SHA-256 不变。Windows amd64、Go 1.27.4、NSGo v0.5.0、i5-12400 / 12 个逻辑处理器、默认 GC。

同一工作区还有独立的进程容器开发，未改动本轮快照、分页和基准源码。没有隔离其他进程、记录功耗或计算置信区间，样本按基线后候选的顺序执行。不能把这里的短样本或 `B/op` 推导为请求 p95、整体内存、UI 延迟、HTTP、文件读取或客户端收益。

```text
go test ./internal/workbench -run '^$' -bench '^BenchmarkRemoteTranscriptLoaded$/^turns=(500|5000|50000)$/^(latest|older)$/^pipeline$' -benchmem -benchtime=100ms -count=3 -timeout=30s
```

测量组合仍为真实处理器的数据阶段：快照 → 全会话任务摘要 → 单页消息 → JSON；fixture 构造和输出检查不计时。新增 `snapshot` 子基准可以单独测量 UI 捕获算法，不含 UI 排队，也不代表实际输入延迟。

[基线原始样本](remote-page-snapshot-before.txt)和[候选原始样本](remote-page-snapshot-after.txt)均完整 PASS，各三轮。下表为各轮操作均值的中位数，分配使用十进制 MB：

| turn / 页 | 基线 ms/op | 候选 ms/op | 基线 MB/op | 候选 MB/op | 基线 / 候选 allocs/op |
| --- | ---: | ---: | ---: | ---: | ---: |
| 500 / 最新 | 0.925 | 0.128 | 0.581 | 0.160 | 1082 / 125 |
| 500 / 较早 | 1.023 | 0.130 | 0.578 | 0.161 | 1082 / 125 |
| 5000 / 最新 | 5.368 | 0.600 | 4.723 | 0.429 | 10101 / 140 |
| 5000 / 较早 | 4.331 | 0.858 | 4.730 | 0.427 | 10102 / 140 |
| 50000 / 最新 | 33.910 | 7.490 | 45.517 | 2.706 | 100217 / 256 |
| 50000 / 较早 | 42.733 | 8.441 | 45.555 | 2.711 | 100223 / 257 |

五万 turn 最新页的组合分配减少约 94.1%，操作均值中位数约为原来的 1/4.53；较早页约为 1/5.06。此基线已包含上一轮通知识别优化，不能与 P0 的高噪声样本拼接后推导累计倍率。最新页五万 turn 的候选样本仍在 7.07–13.55ms 波动，基线 27.73–59.98ms；100ms 短窗口、三轮顺序样本只足以确认此处消除了大批正文对象复制，不能替代正式性能验收。

## 正确性与剩余范围

定向回归覆盖空历史、最新/较早/非法游标、页预算、单个巨大 turn、页外任务、重复 ID、live 回执、XML/ACP/结构化通知，以及用户/工具图片的绝对引用。另有源历史原地编辑和清空后的快照隔离检查，以及通过 UI 投递执行的真实 `remoteTranscript` 与全历史投影比较；已有父子链接和任务完成测试继续执行。

```text
go test ./internal/workbench -run '^(TestRemoteTranscript(SnapshotMatchesFullHistory|SnapshotOwnsMutableSlices|LoadedPageMatchesFullHistory)|TestRemoteMessages(Page|ShrinkPage)|TestRemotePerformanceFixture|TestRemoteSessionActivityLinksAndTaskCompletion|TestDelegation(LiveReceiptKeepsSourceTurn|TaskNotificationsSettleBackground|ProjectionUsesTerminalNotice))$' -count=1 -v -timeout=30s
```

十个顶层测试全部通过，执行用时 0.654s，见[回归原始输出](remote-page-snapshot-validation.txt)。最初新增的真实请求测试夹具缺少 `organization` Signal，回调在正文捕获前异常；修正夹具后，并行开发一度出现 `failedPiContainment does not implement processContainment (missing method prepareStop)` 编译错误。未修改该并行代码，待其接口实现补齐后重新验证。此前失败不计为通过；没有全仓构建或全量测试。

剩余成本包括 UI 捕获时遍历所有历史、保存全部 ID，以及后台构建 ID map。任务密集历史的摘要副本仍随任务数增长；原生首次导入、磁盘解析、HTTP 和客户端不在此轮优化范围。下一步应建立可验证的摘要/导航索引边界，不能把此次正文页快照标为所有读取都已与总历史长度无关。
