# B-01：仅索引远程任务摘要的导航来源

测量日期：2026-12-08。此步缩减页快照后台的导航 map，不改变 UI 捕获、任务解析、协议或跨请求状态；B-01 仍未完成。

## 实现与边界

`remoteTranscriptSnapshot.delegations` 先用现有解析器生成最终任务列表，仅为这些任务的来源 turn ID 建立导航表，再遍历请求自有的 ID 副本更新位置。导航表从覆盖全部历史 ID，缩到只覆盖任务实际引用的唯一 ID；没有任务时跳过这次 ID 扫描。

保留全 ID 副本和从头到尾的扫描，是为了维持重复 ID 的既有规则：即使最后一次出现位于普通正文轮次、没有任务，也必须导航到最后位置。空 ID、重复 live 回执的原始来源和新增 live 工具的最后轮次归属保持不变。没有把建表或任务解析移到 UI 线程，没有新增失效机制或重试。

此步仍在 UI 线程扫描历史并复制所有 ID，有任务时后台也遍历这些 ID。不能据此宣称读取成本已与历史长度无关；任务密集历史的摘要和索引仍会增长。后续增量索引需要覆盖既有历史原地修改、删除和重建入口，不能只根据切片长度判断缓存有效。

## 测量方法

基线提交为 `052aa99f9`，候选为本报告同提交的稀疏导航实现。沿用 [P0 v1 fixture](REMOTE-LOADED-BASELINE.md)，输入规模、内容及三个 SHA-256 不变。Windows amd64、Go 1.27.4、NSGo v0.5.0、i5-12400 / 12 个逻辑处理器、默认 GC。

```text
go test ./internal/workbench -run '^$' -bench '^BenchmarkRemoteTranscriptLoaded$/^turns=(500|5000|50000)$/^(snapshot|latest|older)$/^pipeline$' -benchmem -benchtime=100ms -count=3 -timeout=30s
```

[基线输出](remote-sparse-navigation-before.txt)和[候选输出](remote-sparse-navigation-after.txt)保留相同命令下 latest/older/pipeline 的全部样本。组合成本为捕获页与摘要输入、任务解析及导航、消息转换和 JSON 编码；fixture 构造及输出检查不计时。未测 UI 排队、文件读取、HTTP 或客户端。

同工作区存在独立的进程容器开发，未修改本轮导航与基准源码。三轮 100ms 短样本按先基线后候选执行，未隔离伴随进程、测量功耗或计算统计区间；操作均值中位数不是请求 p95，`B/op` 不是常驻内存，不推导整体倍率。

## 结果

基线和候选均完整 PASS，各三轮。下表为各轮操作均值及分配量的中位数，使用十进制 MB：

| turn / 页 | 基线 ms/op | 候选 ms/op | 基线 MB/op | 候选 MB/op | 基线 / 候选 allocs/op |
| --- | ---: | ---: | ---: | ---: | ---: |
| 500 / 最新 | 0.131 | 0.137 | 0.160 | 0.132 | 125 / 122 |
| 500 / 较早 | 0.130 | 0.125 | 0.160 | 0.132 | 125 / 122 |
| 5000 / 最新 | 0.470 | 0.424 | 0.428 | 0.205 | 140 / 122 |
| 5000 / 较早 | 0.474 | 0.447 | 0.427 | 0.206 | 140 / 122 |
| 50000 / 最新 | 5.751 | 5.156 | 2.692 | 0.950 | 254 / 126 |
| 50000 / 较早 | 5.745 | 4.615 | 2.701 | 0.947 | 255 / 125 |

五万 turn 最新页组合分配减少约 64.7%，较早页减少约 64.9%；全量导航 map 的对象分配已经消除，但完整 ID 副本仍占约 0.8MB。最新页耗时中位数仅有约 1.12 倍差异；500 turn 最新页中位数反而从 0.131ms 升至 0.137ms，原始样本区间重叠。因此只将分配缩减作为此步的明确收益，不将短样本的耗时波动认定为稳定加速或端到端变化。

## 正确性验证

新增六组导航回归，直接断言位置与状态并比较全历史投影，覆盖较早/较晚普通轮次的重复 ID、空 ID、live 与历史来源同 ID、仅 live 任务、无任务。继续执行页快照与全历史等价、源数据修改隔离、真实处理器 active/idle 请求比较、固定 fixture、远程任务链接和完成通知回归。

```text
go test ./internal/workbench -run '^(TestRemoteTranscript(SnapshotMatchesFullHistory|SnapshotSparseNavigation|SnapshotOwnsMutableSlices|LoadedPageMatchesFullHistory)|TestRemotePerformanceFixture|TestRemoteSessionActivityLinksAndTaskCompletion|TestDelegation(LiveReceiptKeepsSourceTurn|TaskNotificationsSettleBackground|ProjectionUsesTerminalNotice))$' -count=1 -v -timeout=30s
```

九个顶层测试全部通过，执行用时 0.747s，三个固定 fixture 哈希不变。[回归原始输出](remote-sparse-navigation-validation.txt)保留各用例结果；未执行全仓构建或全量测试。
