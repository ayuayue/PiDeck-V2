# B-02：按历史轮次边界一次分配结果切片

测量日期：2026-12-08；生产基线 `9d92492e9`。

## 定位与改动

在实际 `readSessionTurns` 首次读取一千轮带编辑文件的路径上采集 `alloc_space`，保留[采样摘要](history-turn-capacity-profile.txt)。累计分配 985.21 MB 中，`turnsFromMessages` 及其调用占 37.50%，其中输出轮次切片的 append 扩容占 68.83 MB（6.99%）。采样含测试准备、预热和基准校准，不能视为单次请求或存活内存；采样结果与正式比较样本分开。

`turnsFromMessages` 现在先只读消息角色，按原有边界预数输出轮次，再一次分配结果切片。每条 user 开新轮；缺少 user 时，首条 assistant 或 bashExecution 开隐式轮；当前轮尚未建立时，custom、compactionSummary 与 branchSummary 各产生独立轮次，但不建立供后续消息附着的当前轮。孤立工具结果和未知角色不创建轮次；零轮结果继续返回 nil。

实际投影循环和所有内容、ID、时长、状态、工具、图片及笔记处理保持原样。新增一次 O(消息数) 的轻量角色扫描，避免大型 turn 结构的切片反复扩容；仍逐条解码和完整派生，没有引入跨消息缓存。文件缓存、编辑视图、4,000 条 phone 消息窗口、持久化格式及协议未改动。

## 正确性与复现

新增 `TestHistoryTurnBoundariesPreserveProjection` 对 nil、孤立结果/未知角色、连续独立笔记和两类摘要、无 user 的 assistant、附着笔记/摘要、连续及空 user、bash 隐式轮做完整结构比较，并检查输入不被修改。新增用例在改动前已通过；沿用首次发布、重复读取、尾追加、解码、窗口、HTTP、导入、导出、续聊、工具及顺序测试。

正式比较使用与上一轮完全相同的 `BenchmarkSessionHistoryPublication`：500 / 1,000 轮普通和带编辑文件，四种 miss/hit 状态，全部 16 组各三次 100ms 样本；文件内容、固定哈希、基准循环及核对逻辑均未改变。miss 在计时内重建空测试缓存，包含该驱动成本；文件已预读，应用缓存 miss 不代表冷磁盘。原始记录：[之前](history-turn-capacity-before.txt)、[之后](history-turn-capacity-after.txt)。

```text
go test ./internal/workbench -run '^TestHistoryTurnBoundariesPreserveProjection$' -bench '^BenchmarkSessionHistoryPublication$' -benchmem -benchtime=100ms -count=3 -v -timeout=30s
```

初次候选编译被并行修改中的 orchestration 定义缺失阻断，保留[初始编译输出](history-turn-capacity-initial-build.txt)；确认所缺定义已补齐后重试，未修改其他任务的文件或跳过检查。

## 测量结果与限制

环境：Windows amd64、Go 1.27.4、NSGo 0.5.0、Intel i5-12400（12 个逻辑处理器）、默认 GC。改动前后边界测试及 16 组基准分别 PASS（11.231 s / 11.333 s）；下表逐列取三次样本中位数，所有初始样本均保留。

| 轮数 | 编辑 | 状态 | ns/op 前 → 后 | B/op 前 → 后 | allocs/op 前 → 后 |
| --- | --- | --- | ---: | ---: | ---: |
| 500 | false | miss-history | 5156962 → 5372657 | 4299570 → 4298853 | 5426 → 5422 |
| 500 | false | miss-phone | 9403377 → 10645583 | 7325431 → 7080594 | 31212 → 31217 |
| 500 | false | hit-history | 15646 → 15659 | 376 → 376 | 3 → 3 |
| 500 | false | hit-phone | 15403 → 15867 | 376 → 376 | 3 → 3 |
| 500 | true | miss-history | 7018275 → 7169433 | 5933233 → 5932939 | 8392 → 8370 |
| 500 | true | miss-phone | 11459256 → 12745762 | 9198610 → 8954122 | 34623 → 34651 |
| 500 | true | hit-history | 19324 → 18771 | 376 → 376 | 3 → 3 |
| 500 | true | hit-phone | 19155 → 20351 | 376 → 376 | 3 → 3 |
| 1000 | false | miss-history | 12641062 → 13896238 | 8350147 → 8348373 | 11062 → 11050 |
| 1000 | false | miss-phone | 22532660 → 27484975 | 14868057 → 13916129 | 63336 → 63314 |
| 1000 | false | hit-history | 19298 → 23266 | 376 → 376 | 3 → 3 |
| 1000 | false | hit-phone | 20649 → 21906 | 376 → 376 | 3 → 3 |
| 1000 | true | miss-history | 18153500 → 20259871 | 11617842 → 11617917 | 17066 → 17075 |
| 1000 | true | miss-phone | 33795633 → 30253875 | 18613536 → 17666860 | 70341 → 70345 |
| 1000 | true | hit-history | 21361 → 19936 | 376 → 376 | 3 → 3 |
| 1000 | true | hit-phone | 20996 → 19565 | 376 → 376 | 3 → 3 |

初始四种 miss-phone 的分配字节下降约 2.7%–6.4%，五百轮每次少约 0.24 MB，一千轮每次少约 0.95 MB；未稳定证明总分配次数下降。初始耗时有升有降：一千轮普通场景中位耗时变慢约 22.0%，带编辑场景变快约 10.5%；未改派生逻辑的 miss-history/hit 对照也有明显波动，因此继续复测，而非将差异直接归因于代码或环境。

### 保留二进制交替复测

为核查延迟差异，先构建并保留候选测试二进制，再只临时移除本任务新增的预分配代码构建基线二进制，随后原样恢复候选源码；未更改其他任务文件。针对四种 miss-phone 场景，使用 500ms 样本，按 before/after、after/before、before/after 的顺序串行运行，各版本各三次；六次执行全部 PASS。未冻结或隔离并行工作区，因此这仍不是严格隔离实验。原始记录：[复测之前](history-turn-capacity-followup-before.txt)、[复测之后](history-turn-capacity-followup-after.txt)。

```text
# PowerShell; phase 分别取 before / after，构建时对应切换本任务的预分配改动。
go test ./internal/workbench -c -o "$env:TEMP/pinica-history-turn-capacity-<phase>.test.exe"
& "$env:TEMP/pinica-history-turn-capacity-<phase>.test.exe" '-test.run=^$' '-test.bench=^BenchmarkSessionHistoryPublication$/^turns=(500|1000)$/^edited=(false|true)$/^miss-phone$' '-test.benchmem' '-test.benchtime=500ms' '-test.count=1' '-test.v' '-test.timeout=30s'
```

| 轮数 | 编辑 | 状态 | ns/op 前 → 后 | B/op 前 → 后 | allocs/op 前 → 后 |
| --- | --- | --- | ---: | ---: | ---: |
| 500 | false | miss-phone | 9910586 → 10147961 | 7325117 → 7080350 | 31211 → 31202 |
| 500 | true | miss-phone | 11576435 → 11513141 | 9199794 → 8954696 | 34666 → 34663 |
| 1000 | false | miss-phone | 19031738 → 19898073 | 14868104 → 13917168 | 63334 → 63319 |
| 1000 | true | miss-phone | 23033759 → 23852604 | 18615133 → 17665495 | 70346 → 70329 |

复测的分配字节降幅保持约 2.7%–6.4%；四种耗时中位数变化为 +2.4%、−0.5%、+4.6%、+3.6%，前后样本范围均重叠。初始一千轮普通场景 +22.0% 的幅度未在这批复测中重现，但这些短样本既不能证明延迟改善，也不能证明所有场景无退化；本轮仅确认相同输入下累计分配字节减少。

[26 项定向测试](history-turn-capacity-validation.txt)全部 PASS（0.806 s）；包括新增五种边界输入、既有 20 组 custom 投影、首次发布与旧快照隔离、4,001 条消息窗口、尾追加/编辑、解码、工具和正文顺序、导入、导出、仅笔记续聊、HTTP 及固定 fixture；五个远程 fixture 与文件 fixture 哈希不变。源码临时切换后已原样恢复该候选改动。

```text
go test ./internal/workbench -run '^(TestSessionHistory(FirstPublicationAndReuse|PhoneMessageWindow|AppendPreservesEditedProjection|AppendKeepsEmptyEditedView)|TestHistoryCustomMessageProjection|TestHistoryTurnBoundariesPreserveProjection|TestHistoryLineMessage(DecodeCompatibility|OwnsReadBuffer)|TestPiMessageBlocksShapeCompatibility|TestMessageDecodeFileProjection|TestSessionFile(MessagesCache|KeepsHowLongACallTook)|TestSessionHistorySettingsSurviveCacheAndAppends|TestParsedTail(ResumesOnAppend|WaitsForTheNewline)|TestRemoteHTTPTranscript(MatchesFullHistory|RejectsUnauthorized)|TestRemotePerformanceFixture|TestDenseDelegationFixture|TestRebuild|TestShareExportExcludesHistorySummaries|TestImportedSessionReadsBack|TestStepKeepsProseOrder|TestToolInvocationKeepsEveryLine|TestTurnChangesReloadSeparateTurnsFromSessionFile|TestSessionContinuationPiAdoptExistingContextOnlyNotesAndHiddenMessages)$' -count=1 -v -timeout=30s
```

B/op 是累计分配字节，不是存活内存或进程树内存；结果不是 p95、吞吐、冷磁盘或 UI/HTTP/网络端到端指标。没有置信区间、硬件资源隔离或电源/温度/GPU 控制。保留初始编译阻断、初始短样本和复测，不据此验收 B-02 或四个总体倍率。下一步应回到实际首次发布路径的剩余热点测量，不能把局部收益累乘成总体收益。
