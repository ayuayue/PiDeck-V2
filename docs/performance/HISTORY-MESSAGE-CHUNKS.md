# B-02：历史文件消息分段收集后一次合并

测量日期：2026-12-08；本轮文件改动基线 `6e47d36d7`。

## 定位与改动

对实际 `readSessionTurns` 首次读取一千轮带编辑文件重新采集 alloc_space，[采样摘要](history-message-chunks-profile.txt)保留完整命令输出和行归因。一次带采样的基准为 50 次迭代、22,389,208 ns/op、17,667,563 B/op、70,339 allocs/op；累计采样 980.36 MB 中，消息数组 append 扩容占 279.78 MB，约 28.5%。累计样本包括 fixture 构造、预热、校准，既不是单次请求分配，也不是存活内存；正式比较另行运行，不带 profile。

`readSessionMessages` 保留小规模消息的原有增长方式；消息数组已满且至少有 256 条时，暂存该数组，后续按 256 条收集。读取结束后按实际总条数分配一个连续数组，再按顺序合并各段，避免大型消息结构随全历史反复扩容复制。第一段容量沿用 Go 的原有增长结果，不保证恰为 256；原有逐行解码器、消息内容所有权、文件读取次数及尾部指纹逻辑未改动。

只有读取期间暂存分段，返回的 historyEntry 仍只持有连续 msgs，没有新增常驻缓存或池。零消息继续为 nil；错误时仍返回已读取部分与原错误。设置、编辑、坏行兼容、CRLF、未完成的末行及追加位置沿用原入口。没有改动读取目标端文件时直接调用 readLine 的独立路径；没有更改缓存 64 MiB / 8 文件预算、phone 最近 4,000 条消息窗口、持久化格式或远程协议。

## 正确性与复现

新增 `TestHistoryMessageCollectionPreservesReplay`，覆盖 0、1、255、256、257、511、512、513、1,025、4,097 条消息，穿插设置、编辑、坏行、未知类型和空行。逐字段比较完整 historyEntry 与原有逐行回放，另外核对每条 ID、中文正文、顺序、编辑后视图和最终设置；先留下无换行的半条中文消息，补齐后分别验证从已消费位置续读和完整重读。新增用例在旧实现上已通过：[旧实现验证](history-message-chunks-before-validation.txt)。

[27 项候选定向回归](history-message-chunks-validation.txt)全部 PASS，含上述 10 组输入、历史首次发布与重复读取、4,001 条窗口、旧 phone 快照隔离、尾追加/编辑、解码缓冲所有权、工具及正文顺序、导入、导出、续聊和实际 HTTP handler；五个既有远程 fixture 与文件 fixture 哈希不变。先运行候选二进制；并行提交落地至 `cd35b36b0` 后，再用相同正则通过 `go test ./internal/workbench -run '<相同正则>' -count=1 -v -timeout=30s` 验证当前工作区，27 项再次 PASS（1.029 s），两份结果均保留在日志中。

```text
go test ./internal/workbench -run '^TestHistoryMessageCollectionPreservesReplay$' -count=1 -v -timeout=30s
go test ./internal/workbench -c -o "$env:TEMP/pinica-history-message-chunks-before.test.exe"
# 应用本轮 readSessionMessages 改动，再构建候选；没有反复切换源码。
go test ./internal/workbench -c -o "$env:TEMP/pinica-history-message-chunks-after.test.exe"
& "$env:TEMP/pinica-history-message-chunks-after.test.exe" '-test.run=^(TestHistoryMessageCollectionPreservesReplay|TestSessionHistory(FirstPublicationAndReuse|PhoneMessageWindow|AppendPreservesEditedProjection|AppendKeepsEmptyEditedView)|TestHistoryCustomMessageProjection|TestHistoryTurnBoundariesPreserveProjection|TestHistoryLineMessage(DecodeCompatibility|OwnsReadBuffer)|TestPiMessageBlocksShapeCompatibility|TestMessageDecodeFileProjection|TestSessionFile(MessagesCache|KeepsHowLongACallTook)|TestSessionHistorySettingsSurviveCacheAndAppends|TestParsedTail(ResumesOnAppend|WaitsForTheNewline)|TestRemoteHTTPTranscript(MatchesFullHistory|RejectsUnauthorized)|TestRemotePerformanceFixture|TestDenseDelegationFixture|TestRebuild|TestShareExportExcludesHistorySummaries|TestImportedSessionReadsBack|TestStepKeepsProseOrder|TestToolInvocationKeepsEveryLine|TestTurnChangesReloadSeparateTurnsFromSessionFile|TestSessionContinuationPiAdoptExistingContextOnlyNotesAndHiddenMessages)$' '-test.count=1' '-test.v' '-test.timeout=30s'
```

采样复现：

```text
& "$env:TEMP/pinica-history-message-chunks-before.test.exe" '-test.run=^$' '-test.bench=^BenchmarkSessionHistoryPublication$/^turns=1000$/^edited=true$/^miss-phone$' '-test.benchmem' '-test.benchtime=1s' '-test.count=1' '-test.timeout=30s' "-test.memprofile=$env:TEMP/pinica-history-message-chunks.mem"
go tool pprof -top -nodecount=18 -alloc_space "$env:TEMP/pinica-history-message-chunks-before.test.exe" "$env:TEMP/pinica-history-message-chunks.mem"
go tool pprof -list 'historyEntry.*readLine' -alloc_space "$env:TEMP/pinica-history-message-chunks-before.test.exe" "$env:TEMP/pinica-history-message-chunks.mem"
```

## 配对测量

环境：Windows amd64、Go 1.27.4、NSGo 0.5.0、Intel i5-12400（12 个逻辑处理器）、默认 GC。保留改动前后测试二进制，按 before、after、after、before、before、after 串行执行，16 组各三次 300ms 样本，六次执行全部 PASS。工作区有其他任务并行变更，未冻结依赖或隔离硬件资源，不能把这个安排等同于严格隔离实验。

使用未修改的 `BenchmarkSessionHistoryPublication`、基准循环和 decode-file-v1 / history-append-v1 固定输入：500 / 1,000 轮、普通 / 带编辑、miss-history / miss-phone / hit-history / hit-phone。文件生成、校验和预热在计时外；miss 在计时内重建空测试缓存，包含该驱动成本。应用缓存 miss 不代表冷磁盘。原始记录：[之前](history-message-chunks-before.txt)、[之后](history-message-chunks-after.txt)。

```text
# PowerShell；phase 按上述六次顺序分别取 before / after。
& "$env:TEMP/pinica-history-message-chunks-<phase>.test.exe" '-test.run=^$' '-test.bench=^BenchmarkSessionHistoryPublication$' '-test.benchmem' '-test.benchtime=300ms' '-test.count=1' '-test.v' '-test.timeout=45s'
```

下表逐列取三次样本中位数，B 为十进制字节：

| 轮数 | 编辑 | 状态 | ns/op 前 → 后 | B/op 前 → 后 | allocs/op 前 → 后 |
| --- | --- | --- | ---: | ---: | ---: |
| 500 | false | miss-history | 5213755 → 5257781 | 4298657 → 3102506 | 5415 → 5423 |
| 500 | false | miss-phone | 9489468 → 9685370 | 7080887 → 5883277 | 31202 → 31192 |
| 500 | false | hit-history | 16103 → 16803 | 376 → 376 | 3 → 3 |
| 500 | false | hit-phone | 16203 → 16932 | 376 → 376 | 3 → 3 |
| 500 | true | miss-history | 7397049 → 7497971 | 5934000 → 4736840 | 8390 → 8374 |
| 500 | true | miss-phone | 12823355 → 12814584 | 8954286 → 7757778 | 34646 → 34645 |
| 500 | true | hit-history | 20915 → 19827 | 376 → 376 | 3 → 3 |
| 500 | true | hit-phone | 19962 → 19615 | 376 → 376 | 3 → 3 |
| 1000 | false | miss-history | 12232800 → 12668635 | 8348793 → 5833541 | 11053 → 11060 |
| 1000 | false | miss-phone | 22977843 → 22604713 | 13917062 → 11401041 | 63314 → 63324 |
| 1000 | false | hit-history | 19021 → 18740 | 376 → 376 | 3 → 3 |
| 1000 | false | hit-phone | 19267 → 19140 | 376 → 376 | 3 → 3 |
| 1000 | true | miss-history | 17887867 → 16190690 | 11618047 → 9102331 | 17068 → 17076 |
| 1000 | true | miss-phone | 30206690 → 26640342 | 17667928 → 15150638 | 70335 → 70342 |
| 1000 | true | hit-history | 20265 → 18851 | 376 → 376 | 3 → 3 |
| 1000 | true | hit-phone | 19487 → 19919 | 376 → 376 | 3 → 3 |

首次历史发布的累计分配字节下降约 20.2%–30.1%，含 phone 派生的首次请求下降约 13.4%–18.1%；一千轮普通首次历史约 8.35 → 5.83 MB，一千轮带编辑的首次 phone 约 17.67 → 15.15 MB。首次读取分配次数没有稳定下降；缓存命中维持 376 B / 3 次分配。

计时中位数变化为快约 11.8% 至慢约 4.5%，各组前后样本范围重叠。一千轮普通首次历史慢约 3.6%，五百轮普通首次 phone 慢约 2.1%；未改读取逻辑的命中对照也有波动。没有证明稳定延迟收益或所有场景无退化，不将计时波动归因于环境，也不以平均值抵消变慢的场景。

合并期间会同时持有分段与最终数组，B/op 下降不能证明峰值、GC 后存活内存或进程树内存同比下降。没有 p95、置信区间、冷磁盘、真实 UI/网络端到端或全平台证据；未做全仓编译。原始文本记录与采样摘要随仓库保留，临时测试二进制与原始 profile 在提取证据后清理。B-02 与四个总体倍率仍未验收；后续应验证首次发布剩余重复解码、实际端到端延迟与内存，而非累乘各轮局部收益。
