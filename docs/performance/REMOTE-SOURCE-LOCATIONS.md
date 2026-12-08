# B-01：请求快照只保留任务来源位置

测量日期：2026-12-08。此步移除每次请求的全历史 ID 副本，仍不引入跨请求缓存；B-01 的增量读模型尚未完成。

## 实现与边界

UI 捕获正文页及紧凑任务输入时，发现任务工具即记录来源 ID 的当前位置；后续普通 turn 若重复已记录的 ID，直接更新位置。最后一个 turn 也记录下来供 live 工具使用。同一次遍历即可保持最后位置语义，后台复用既有任务解析器和位置表，不再扫描完整 ID 副本。候选来源可以包括随后被解析器排除的 held 工具，不改变任务语义。

重复 ID 的最后位置仍可位于普通正文轮次；空 ID、重复 live 回执的原始来源、最后 turn 归属、绝对图片引用和分页预算保持原有规则。UI 内只读取原对象，按需复制被保留的 turn/step/tool，避免在遍历普通工具时先复制整个结构。后台收到的页、工具/通知切片及位置表仍由本次请求独立拥有。

位置表空间为 `O(K+1)`，`K` 为可能产生任务的唯一来源 ID 数，普通历史 ID 不再全部保留。UI 仍须全历史扫描任务输入及更新来源位置；任务密集历史仍会增长。本步不等于实现了 B-01 的 `O(log N + P + B)`。未变化刷新复用摘要需要先处理会话移除、历史替换和原地更新的生命周期，不能只按长度缓存；本步没有新增这类失效机制。

## 测量方法

基线提交 `552902e909fc7c964e6ae1f260443310ceebd80a`，候选为本报告同提交的实现。其间并行提交 `3582df9f5` 未改动本次快照、分页、任务投影或基准源码。沿用 [P0 v1 fixture](REMOTE-LOADED-BASELINE.md)，500/5000/50000 turn 的输入及三个 SHA-256 不变。Windows amd64、Go 1.27.4、NSGo v0.5.0、i5-12400 / 12 个逻辑处理器、默认 GC。

```text
go test ./internal/workbench -run '^$' -bench '^BenchmarkRemoteTranscriptLoaded$/^turns=(500|5000|50000)$/^(snapshot|latest|older)$' -benchmem -benchtime=100ms -count=3 -timeout=30s
```

[基线输出](remote-source-locations-before.txt)和[候选输出](remote-source-locations-after.txt)保留同命令全部样本：snapshot 对应 UI 捕获的数据处理，pipeline 包含捕获、任务解析和导航、正文转换及 JSON 编码，page 为未改动的单页转换对照。fixture 构造和正确性检查不计时；没有测 UI 排队、HTTP、文件读取、客户端、进程树或常驻内存。

同工作区有独立进程容器开发，未改动本次快照及基准源码。样本按先基线后候选执行，未交错配对或隔离伴随进程，未计算置信区间。操作均值的中位数不代表请求 p95；`B/op` 是分配量，不能推导整体内存倍率。

## 结果

初版把来源定位做成第二次反向遍历，[初版原始输出](remote-source-locations-initial.txt)中 50000 turn 的 snapshot 中位耗时为 5.303 ms，基线为 4.194 ms；没有接受这个约 26% 的退化。随后将位置更新合并进原有遍历，再运行同命令，最终样本见候选输出。

下表为三个样本各项指标的中位数；snapshot 与 pipeline 分别测量，不能把它们相加。

| turns / 阶段 | ns/op：基线 → 最终 | B/op：基线 → 最终 | allocs/op：基线 → 最终 |
| --- | ---: | ---: | ---: |
| 500 / snapshot | 39,915 → 30,630 | 28,496 → 20,560 | 47 → 48 |
| 500 / latest pipeline | 131,009 → 114,947 | 131,699 → 123,555 | 122 → 123 |
| 500 / older pipeline | 119,423 → 119,836 | 131,822 → 123,528 | 122 → 123 |
| 5000 / snapshot | 334,291 → 258,468 | 102,224 → 20,560 | 47 → 48 |
| 5000 / latest pipeline | 503,486 → 385,357 | 206,006 → 123,468 | 122 → 123 |
| 5000 / older pipeline | 478,739 → 402,417 | 205,441 → 122,521 | 122 → 123 |
| 50000 / snapshot | 4,194,130 → 3,919,923 | 823,120 → 20,560 | 47 → 48 |
| 50000 / latest pipeline | 5,470,670 → 4,993,900 | 948,346 → 155,132 | 126 → 128 |
| 50000 / older pipeline | 5,095,995 → 5,393,180 | 951,604 → 143,253 | 126 → 126 |

此稀疏任务 fixture 的 snapshot 分配在三个规模均约 20.6 KB，50000 turn 较基线下降 97.5%；latest / older pipeline 分配分别下降 83.6% / 84.9%。新的位置表多一次小 map 分配，pipeline 还受 JSON 缓冲池/GC 样本影响，未减少分配次数。页正文的未改动对照仍约 57,912 B/op。

最终 snapshot 的 50000 turn 耗时样本为 3.903–3.953 ms，基线为 3.995–4.757 ms；这些短样本不足以证明稳定 UI 延迟收益。older pipeline 中位数反而上升约 5.8%，其耗时区间也与基线重叠；本轮仅确认移除全 ID 副本的分配收益，不宣称端到端加速、UI p95 不退化或整体内存目标达成。下一步仍须处理未变化刷新复用及历史更新的增量边界。

## 正确性验证

新增来源位置空间边界测试：1/500/50000 turn 中仅首轮含任务，最后轮可承载 live，仅保留这两个候选位置。继续运行重复/空 ID、live 来源、全历史等价、源切片原地修改与替换隔离、真实 `remoteTranscript` active/idle 请求、固定 fixture 及任务完成状态回归。

```text
go test ./internal/workbench -run '^(TestRemoteTranscript(SnapshotMatchesFullHistory|SnapshotSparseNavigation|SnapshotLocationsBounded|SnapshotOwnsMutableSlices|LoadedPageMatchesFullHistory)|TestRemotePerformanceFixture|TestRemoteSessionActivityLinksAndTaskCompletion|TestDelegation(LiveReceiptKeepsSourceTurn|TaskNotificationsSettleBackground|ProjectionUsesTerminalNotice))$' -count=1 -v -timeout=30s
```

[回归原始输出](remote-source-locations-validation.txt)记录十项顶层测试全部通过（0.674 s），三个 fixture SHA-256 与 P0 一致；未执行全仓构建或全量测试。
