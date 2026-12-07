# B-02：复用历史自定义消息正文

实施日期：2026-12-08；基线 `c3f071582`。

## 实现边界

`turnsFromMessages` 的 custom 分支原先先用 `m.text()` 识别任务完成通知，再调用同一方法保存笔记正文，每条自定义消息会解码两次内容。本次只在该分支内保存一次正文结果，供通知识别与笔记构造共同使用。没有新增跨消息缓存，也没有修改消息、编辑、文件缓存、phone 上限或持久化格式。

## 验证方法

`TestHistoryCustomMessageProjection` 覆盖独立和附着于用户轮次的笔记：旧字符串、多内容块连接、非正文块、空内容、null、损坏数组、未知形状、完成/失败通知和结构化子代理通知；检查完整轮次结构、时间、标签及来源输入不变。最终 [28 项定向测试](history-custom-message-validation.txt)通过（1.120 s），五个既有 fixture 哈希不变。

```text
go test ./internal/workbench -run '^(TestHistoryCustomMessageProjection|TestSessionHistoryAppend(PreservesEditedProjection|KeepsEmptyEditedView)|TestHistoryLineMessage(DecodeCompatibility|OwnsReadBuffer)|TestPiMessageBlocksShapeCompatibility|TestMessageDecodeFileProjection|TestSessionFile(MessagesCache|KeepsHowLongACallTook)|TestSessionPaintsFromFile|TestSessionHistorySettingsSurviveCacheAndAppends|TestParsedTail(ResumesOnAppend|WaitsForTheNewline)|TestRemoteSessionReading|TestTranscriptAttachmentFromClosedSession|TestAskToolResult(ShowsQuestionsAndChoices|DetailsLiveAndHistory|IgnoresInvalidDetails)|TestNestedAskSurvivesFollowingAssistantMessage|TestRemoteHTTPTranscript(MatchesFullHistory|RejectsUnauthorized)|TestRemoteTranscript(PiTargetedUpdates|ToolTargetedUpdates)|TestDeleteTurnAppendsContextEdits|TestSessionContinuationPiContext(EditsPreserveIdentityAndMetadata|LatestCompactionAndDiscardedEdits)|TestRemotePerformanceFixture|TestDenseDelegationFixture)$' -count=1 -v -timeout=30s
```

前后基准使用同一命令：

```text
go test ./internal/workbench -run '^TestHistoryCustomMessageProjection$' -bench '^BenchmarkMessageDecodeFile$' -benchmem -benchtime=100ms -count=3 -v -timeout=30s
```

首次基线的新增测试失败见[记录](history-custom-message-initial-validation.txt)：测试中的 ACP 通知没有使用现有解析器要求的独立 `Agent ID:` 行。先修正测试输入，再取得完整通过的基线；生产解析规则及结构断言不变。

复用未修改的 `decode-file-v1` 文件和基准循环，500 / 1,000 轮各有同等数量的 custom 笔记。`project` 只从已有消息派生轮次；`read-project` 包含文件读取和消息解析。文件大小、固定哈希和范围见 [消息解码基线](MESSAGE-DECODE.md)。不包含文件历史缓存发布、真实 UI、HTTP 或网络。

## 测量结果

环境为 Windows amd64、Go 1.27.4、NSGo 0.5.0、Intel i5-12400（12 个逻辑处理器），默认 GC。基线在生产改动前完整通过；[基线原始样本](history-custom-message-before.txt) PASS 1.833 s，[改动后原始样本](history-custom-message-after.txt) PASS 2.162 s。两侧各四组 `100ms × 3`，以下为逐列中位数，未筛选样本。

| 轮数 | 阶段 | ns/op 前 → 后 | B/op 前 → 后 | allocs/op 前 → 后 |
| --- | --- | ---: | ---: | ---: |
| 500 | project | 4,481,139 → 4,545,085 | 3,109,550 → 3,025,311 | 26,749 → 25,748 |
| 500 | read-project | 9,622,477 → 11,157,858 | 7,408,697 → 7,325,736 | 32,210 → 31,214 |
| 1,000 | project | 9,069,515 → 8,800,592 | 6,685,132 → 6,517,520 | 54,257 → 52,258 |
| 1,000 | read-project | 18,890,033 → 19,088,283 | 15,036,884 → 14,868,096 | 65,332 → 63,330 |

一千轮实际文件读取与重建减少约 2,000 次分配（3.1%），累计分配字节下降约 1.1%；纯派生分配次数下降约 3.7%。一千轮读取计时范围重叠，中位耗时变慢约 1.0%；五百轮读取中位耗时变慢约 16.0%，范围 9.602–9.832 → 10.313–12.268 ms，本次短测量没有显示延迟改善，也不能宣称所有场景无退化。分配下降符合每条 custom 消息省去一次解码的机制；没有足够证据归因计时变化。

文件已预写、预读，顺序短样本未隔离并行开发、电源、温度或 GPU；没有随机交错、置信区间或 p95。B/op 不是存活内存或进程树内存，不能外推为首次打开、UI/网络端到端或四项总目标收益。首次缓存发布与 phone 全量派生仍待后续验证。
