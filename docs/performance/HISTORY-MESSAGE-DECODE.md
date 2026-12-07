# B-02：历史消息对象直接解码

实施日期：2026-12-08；基线 `e8a785f19`。同工作区并行提交 `6fcc836a8` 属于 orchestration / orchstore，不涉及历史读取、消息解码或本次基准路径。

## 实现与兼容边界

`historyLineMessage` 原先将整个 `message` 字段复制到中间 `json.RawMessage`，再解析为 `piMessage`。现在在 JSON 字段解码回调中直接填充消息对象，保留 `Content` 等实际需要的原始字段的独立存储，省去外层消息原文的中间副本和独立消息临时对象。没有借用 `readTail` 的短期缓冲；缓冲返回后覆盖不影响消息。

字段包装器每次重置消息及有效性，最后一个同名字段决定消息结果：缺字段无效、显式 null 仍为有效空消息；重复对象不能合并，先坏后好仍接受最后的合法消息，先好后坏仍拒绝。最终有效性在外层解码完成后检查，因此早期重复值的类型错误不会阻断后续合法值。外层 JSON、消息类型、记录 ID、时间兜底及不合法记录的忽略行为保持不变。新增 22 组旧实现差分输入及输入缓冲隔离回归；基线先运行其中 19 组，候选补充三组损坏/合法重复键组合，不改变测量文件和计时循环。

此次仍由 `encoding/json` 验证外层与消息对象，**没有实现 JSONL 全链路只扫描一次**；非消息记录的分类与设置/编辑解析仍沿用现有实现。没有修改文件格式、缓存键/预算、缓存发布、上下文编辑、追加断点、phone 的 4,000 条消息限制、协议或依赖。

## 定向验证

```text
go test ./internal/workbench -run '^(TestHistoryLineMessage(DecodeCompatibility|OwnsReadBuffer)|TestPiMessageBlocksShapeCompatibility|TestMessageDecodeFileProjection|TestSessionFile(MessagesCache|KeepsHowLongACallTook)|TestSessionPaintsFromFile|TestSessionHistorySettingsSurviveCacheAndAppends|TestParsedTail(ResumesOnAppend|WaitsForTheNewline)|TestRemoteSessionReading|TestTranscriptAttachmentFromClosedSession|TestAskToolResult(ShowsQuestionsAndChoices|DetailsLiveAndHistory|IgnoresInvalidDetails)|TestNestedAskSurvivesFollowingAssistantMessage|TestRemoteHTTPTranscript(MatchesFullHistory|RejectsUnauthorized)|TestRemoteTranscript(PiTargetedUpdates|ToolTargetedUpdates)|TestDeleteTurnAppendsContextEdits|TestSessionContinuationPiContext(EditsPreserveIdentityAndMetadata|LatestCompactionAndDiscardedEdits)|TestRemotePerformanceFixture|TestDenseDelegationFixture)$' -count=1 -v -timeout=30s
```

[25 项定向测试通过](history-message-decode-validation.txt)（1.437 s），五个既有 fixture 哈希不变。覆盖文件首次显示、复用与尾追加、设置恢复、上下文编辑、附件和远程 HTTP 等直接调用路径；未做全仓构建或测试。

## 同输入文件对照

复用[上一轮 `decode-file-v1` 文件及哈希](MESSAGE-DECODE.md)：500 / 1,000 轮，648,624 / 1,297,624 字节，每轮四条数组消息；两份文件哈希分别为 `9328e5e8caeadff9ad9c110a5ddf700284b99cd8cefe5eda86f79e7dbd8cf691` 和 `6034c29ab791e788818da9f6cfb113463c4ff0919c6d3771c13ee78fce3cc533`。基准文件、正确性检查与计时循环未改动。

```text
go test ./internal/workbench -run '^TestHistoryLineMessage(DecodeCompatibility|OwnsReadBuffer)$' -bench '^BenchmarkMessageDecodeFile$' -benchmem -benchtime=100ms -count=3 -v -timeout=30s
```

[基线](history-message-decode-before.txt)在生产改动前完整通过（2.115 s），[候选](history-message-decode-after.txt)完整通过（2.102 s），均保留全部四组各三次样本。`read-project` 每次真实打开并读取文件，经 `readSessionMessages(path, 0)` 重建历史，不经文件历史缓存；文件预写入并预读，属于 OS 缓存可能已热的完整文件读取。`project` 已在计时外读入消息，只测历史派生，不执行本次改动，是对照组。

环境：Windows amd64、Go 1.27.4、NSGo v0.5.0、i5-12400、12 个逻辑处理器、默认 GC。未隔离并行开发、电源、温度或 GPU；顺序短样本没有随机交错、置信区间和 p95。各列独立取中位数。

| 输入 / 阶段 | ms/op 前 → 后 | B/op 前 → 后 | allocs/op 前 → 后 |
| --- | --- | --- | --- |
| 500 / project（对照） | 4.637 → 4.521 | 3109287 → 3109258 | 26749 → 26749 |
| 500 / read-project | 10.656 → 9.658 | 8049624 → 7410341 | 36305 → 32224 |
| 1000 / project（对照） | 10.331 → 9.144 | 6686024 → 6685187 | 54259 → 54257 |
| 1000 / read-project | 21.333 → 20.018 | 16315060 → 15035892 | 73357 → 65330 |

一千轮实际读取与派生的分配字节约下降 7.8%，分配次数约下降 10.9%。计时中位数约下降 6.2%，但前后范围（20.40–22.40 ms / 19.08–21.35 ms）重叠，且未执行新代码的纯派生对照也有计时变化，因此不将本轮解读为稳定延迟收益。B/op 不代表存活内存或总内存；此结果不能推导冷磁盘、首次缓存发布、UI/网络端到端性能，不能与前轮比率相乘。B-02 和四项总目标尚未验收。
