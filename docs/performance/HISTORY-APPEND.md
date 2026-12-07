# B-02：尾追加复用已编辑历史的前缀视图

实施日期：2026-12-08；基线 `460e8da27`。

## 实现边界

文件通过现有尾部指纹校验、只追加记录且没有新增有效上下文编辑时，旧消息的编辑结果已确定。此次复用已发布的前缀视图，只向新增消息应用旧编辑，再组成独立的新视图；旧编辑也会作用于追加的同 ID 消息。新增上下文编辑仍对全部原始消息重算，因此删除、恢复及替换历史内容保持原有语义。

保留原始消息拼接、编辑表合并、设置恢复、文件识别、缓存预算、phone 投影上限与延迟生成方式。旧视图及旧 phone 结果不变；文件重写仍从头读取。没有修改持久化格式、配置、协议、依赖或缓存所有者。拼接原始消息及新视图仍需复制前缀，未实现 O(新增记录) 的整条追加路径。

## 验证方法

新增定向回归对实际 `sessionFileHistory` 与完整文件重放做差分：普通追加、旧编辑命中新追加 ID、重复 ID 的排除、损坏替换、设置独立追加、新编辑恢复或替换旧消息、编辑后的继续追加、空编辑视图、文件重写和旧结果隔离。最终 [27 项定向测试](history-append-validation.txt)通过（1.282 s），五个既有 fixture 哈希不变。

```text
go test ./internal/workbench -run '^(TestSessionHistoryAppend(PreservesEditedProjection|KeepsEmptyEditedView)|TestHistoryLineMessage(DecodeCompatibility|OwnsReadBuffer)|TestPiMessageBlocksShapeCompatibility|TestMessageDecodeFileProjection|TestSessionFile(MessagesCache|KeepsHowLongACallTook)|TestSessionPaintsFromFile|TestSessionHistorySettingsSurviveCacheAndAppends|TestParsedTail(ResumesOnAppend|WaitsForTheNewline)|TestRemoteSessionReading|TestTranscriptAttachmentFromClosedSession|TestAskToolResult(ShowsQuestionsAndChoices|DetailsLiveAndHistory|IgnoresInvalidDetails)|TestNestedAskSurvivesFollowingAssistantMessage|TestRemoteHTTPTranscript(MatchesFullHistory|RejectsUnauthorized)|TestRemoteTranscript(PiTargetedUpdates|ToolTargetedUpdates)|TestDeleteTurnAppendsContextEdits|TestSessionContinuationPiContext(EditsPreserveIdentityAndMetadata|LatestCompactionAndDiscardedEdits)|TestRemotePerformanceFixture|TestDenseDelegationFixture)$' -count=1 -v -timeout=30s
```

首次新基准的校验失败见[原始记录](history-append-initial-validation.txt)：新增消息没有时间戳，两次独立 phone 投影分别使用当前时间，导致结构比较失败。生产代码未改动，先补上固定输入时间戳，再重新取得完整通过的基线；没有删除或放宽结构比较。

## 测量范围

`history-append-v1` 复用 `decode-file-v1` 的 500 / 1,000 轮文件。无编辑输入作为对照；编辑输入追加每轮 user 内容的长文本替换。编辑前缀分别为 936,514 / 1,873,514 字节，SHA-256 为 `4cf2e3ec6daae00b3c2dde6cc4067ecfd751bb2678c9981378a2745ad2ce76da` / `1997aac681da3e97365c26f25c67711b4da8262417f0dbe6c42250639e5c815f`；无编辑前缀沿用[上轮固定文件及哈希](HISTORY-MESSAGE-DECODE.md)。

```text
go test ./internal/workbench -run '^TestSessionHistoryAppend(PreservesEditedProjection|KeepsEmptyEditedView)$' -bench '^BenchmarkSessionHistoryAppend$' -benchmem -benchtime=100ms -count=3 -v -timeout=30s
```

每个计时循环恢复同一已解析且 phone 已生成的不可变前缀缓存，再调用实际文件历史入口读取固定的一条尾追加消息。恢复缓存的锁、缓存顺序维护、文件 stat/open/指纹验证、尾解析、原始消息拼接、视图和发布均计时；写文件、前缀预读及完整重放校验在计时外。`history` 阶段不调用 phone；`phone` 阶段额外重新生成最多 4,000 条消息的轮次投影。

## 测量结果

环境：Windows amd64、Go 1.27.4、NSGo 0.5.0、Intel i5-12400（12 个逻辑处理器），默认 GC。基线在生产改动前完整通过；每组 `100ms × 3`，以下为逐列中位数。保留[基线原始样本](history-append-before.txt)（PASS 4.813 s）和[改动后原始样本](history-append-after.txt)（PASS 5.508 s），两侧各八组，未筛选样本。

| 轮数 | 有历史编辑 | 阶段 | ns/op 前 → 后 | B/op 前 → 后 | allocs/op 前 → 后 |
| --- | --- | --- | ---: | ---: | ---: |
| 500 | 否 | history | 339,973 → 385,873 | 970,550 → 970,533 | 22 → 22 |
| 500 | 否 | phone | 4,899,596 → 4,836,788 | 4,080,091 → 4,080,526 | 26,777 → 26,779 |
| 500 | 是 | history | 907,425 → 456,635 | 2,008,925 → 1,741,297 | 1,026 → 27 |
| 500 | 是 | phone | 5,443,846 → 4,880,077 | 5,358,222 → 5,090,836 | 28,280 → 27,283 |
| 1,000 | 否 | history | 407,463 → 428,313 | 1,674,991 → 1,675,008 | 22 → 22 |
| 1,000 | 否 | phone | 12,356,567 → 11,827,580 | 8,358,290 → 8,359,368 | 54,278 → 54,282 |
| 1,000 | 是 | history | 2,289,578 → 806,078 | 3,751,640 → 3,215,801 | 2,029 → 29 |
| 1,000 | 是 | phone | 15,448,522 → 12,653,450 | 10,915,073 → 10,380,068 | 57,284 → 55,288 |

一千轮带编辑输入的历史读取分配次数下降 98.6%，累计分配字节下降 14.3%，中位耗时下降 64.8%；此组计时范围为 2.189–2.301 → 0.743–0.818 ms。包含 phone 派生时仍有全量派生工作，分配次数只下降约 3.5%，中位耗时下降约 18.1%。无编辑输入不进入新增复用分支，500 / 1,000 轮 history 中位耗时分别变慢约 13.5% / 5.1%，前后计时范围均重叠，分配基本不变；不能宣称所有输入无退化，也没有证据把计时波动归因于环境或此次改动。

同一固定前缀反复重放不代表持续增长会话；文件已预写并预读，不代表冷磁盘或真实 UI/网络端到端。顺序短样本未隔离并行开发、电源、温度或 GPU，没有随机交错、置信区间和 p95；B/op 是累计分配字节，不能替代存活内存或总内存。首次缓存发布、频繁新增编辑和 phone 全量派生仍待测量优化，B-02 和四项总目标尚未验收。
