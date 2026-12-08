# B-02：按内容形状选择消息块解码器

实施日期：2026-12-08；生产代码基线 `f5a249e96`（同工作区并行提交 `48a23d126` 只调整工作流测试替身，不涉及本次解码路径）。

## 实现与兼容边界

`piMessage.blocks` 原先先尝试把整个 `Content` 解成字符串；数组形式需要经历一次失败的字符串解码，再解块数组。现在只用首个非空白字符选择字符串或数组分支，仍把**原始字节**交给 `encoding/json` 校验。旧字符串、空字符串、null、空数组、未知块字段、非法内容及原始字节不被修改的行为与旧实现一致。工具结果、历史重建、实时事件、附件及延续上下文共用该解码方法。

没有新增解码缓存、改变消息所有权、持久化格式、原始文件或远程协议；不缓存可被后续编辑的消息。每次需要 blocks 仍会解码，JSONL envelope 的重复尝试、上下文编辑、尾追加及文件身份逻辑没有改动，B-02 尚未完成。

## 验证

新增旧解码器差分回归（19 组输入），覆盖字符串/数组、JSON 空白、null、未知字段、错误类型、损坏/尾随内容、非 JSON 空白及 Unicode 容错。真实 JSONL 文件经 `readSessionTurns` 检查每轮 prompt、推理、工具调用/结果和自定义通知。

固定输入为独立 `decode-file-v1`：每轮四条数组内容消息（user、assistant、toolResult、custom），500 / 1,000 轮对应 2,000 / 4,000 条消息；没有超过现有 phone 投影最后 4,000 条消息的范围，也没有改变该限制。

| 轮数 | 文件字节 | SHA-256 |
| --- | --- | --- |
| 500 | 648624 | `9328e5e8caeadff9ad9c110a5ddf700284b99cd8cefe5eda86f79e7dbd8cf691` |
| 1000 | 1297624 | `6034c29ab791e788818da9f6cfb113463c4ff0919c6d3771c13ee78fce3cc533` |

哈希在修改前的原始输出中记录，候选锁定相同值，文件生成与基准计时体保持一致。现有 sparse-v1 / dense-v1 五个锁定哈希也纳入定向验证。

```text
go test ./internal/workbench -run '^(TestPiMessageBlocksShapeCompatibility|TestMessageDecodeFileProjection|TestSessionFile(MessagesCache|KeepsHowLongACallTook)|TestSessionHistorySettingsSurviveCacheAndAppends|TestParsedTail(ResumesOnAppend|WaitsForTheNewline)|TestRemoteSessionReading|TestTranscriptAttachmentFromClosedSession|TestAskToolResult(ShowsQuestionsAndChoices|DetailsLiveAndHistory|IgnoresInvalidDetails)|TestNestedAskSurvivesFollowingAssistantMessage|TestRemoteHTTPTranscript(MatchesFullHistory|RejectsUnauthorized)|TestRemoteTranscript(PiTargetedUpdates|ToolTargetedUpdates)|TestPiSubagentsReplayHistory|TestSessionContinuationPiContext(EditsPreserveIdentityAndMetadata|LatestCompactionAndDiscardedEdits)|TestRemotePerformanceFixture|TestDenseDelegationFixture)$' -count=1 -v -timeout=30s
```

验证结果：[21 项定向测试通过](message-decode-validation.txt)（1.215 s），五个既有 fixture 哈希不变；覆盖文件缓存/尾追加、上下文编辑与压缩、图片附件、工具问答、实时输入及生产远程 HTTP 入口。仅运行改动直接影响的工作台测试，未做全仓构建或测试。

## 文件输入对照

```text
go test ./internal/workbench -run '^(TestPiMessageBlocksShapeCompatibility|TestMessageDecodeFileProjection)$' -bench '^BenchmarkMessageDecodeFile$' -benchmem -benchtime=100ms -count=3 -v -timeout=30s
```

[基线](message-decode-before.txt)在生产改动前完整通过（2.053 s）；[候选](message-decode-after.txt)完整通过（2.205 s），保留全部四组、每组三次样本和前后正确性检查。`project` 对已读取的基础消息反复执行 `turnsFromMessages`，没有复用派生 turns；`read-project` 每次实际调用 `readSessionMessages(path, 0)` 打开并读取完整文件，再重建历史，绕过历史缓存。它不包含 `sessionFileHistory` 的 stat/缓存发布、上下文编辑派生、远程 handler、页面投影、JSON 响应编码或 UI 排队；文件已写入并预读，不能作为操作系统冷缓存磁盘延迟或首次打开端到端指标。

环境：Windows amd64、Go 1.27.4、NSGo v0.5.0、i5-12400、12 个逻辑处理器、默认 GC；未隔离并行开发、电源、温度或 GPU。以下各列独立取中位数。短时顺序样本没有随机交错、置信区间或 p95；B/op 是累计分配，不代表存活堆、进程树内存或整体内存目标。

| 输入 / 阶段 | ms/op 前 → 后 | B/op 前 → 后 | allocs/op 前 → 后 |
| --- | --- | --- | --- |
| 500 / project | 6.385 → 4.402 | 3669290 → 3108603 | 34248 → 26747 |
| 500 / read-project | 12.435 → 9.996 | 8607106 → 8046084 | 43798 → 36294 |
| 1000 / project | 13.039 → 10.665 | 7804763 → 6684392 | 69255 → 54254 |
| 1000 / read-project | 26.603 → 22.757 | 17434792 → 16312276 | 88355 → 73347 |

一千轮读取与重建历史计时中位数约下降 14.5%，分配次数约下降 17.0%；纯派生减少约 15,001 次分配。此输入全部使用数组内容，不能由此推断字符串为主或真实用户历史的收益，也不把局部比率乘上前轮结果。首次文件缓存发布、追加/替换场景性能、真实 UI/网络端到端及四项总目标仍待验收。
