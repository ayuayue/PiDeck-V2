# B-02：历史缓存首次发布与重复读取基线

测量日期：2026-12-08；生产基线 `1bf8c7f13`。本轮仅增加测试、基准和记录，没有修改生产代码。

## 测量路径

此前 `BenchmarkMessageDecodeFile/read-project` 从文件直接读取消息再派生轮次，绕过 `sessionFileHistory` 的文件状态检查、编辑视图、缓存发布和 phone 的 `sync.OnceValue`。本次使用实际入口补齐四种状态：

- `miss-history`：空解析缓存，调用 `sessionFileHistory`；包含文件状态检查、打开/读取、消息解析、应用编辑、创建 phone 惰性派生和缓存发布，不执行 phone 派生。
- `miss-phone`：空解析缓存，调用 `readSessionTurns`；包含上述历史读取发布和首次 phone 派生。
- `hit-history`：预热历史和 phone 后调用 `sessionFileHistory`；包含每次文件状态检查与缓存查找。
- `hit-phone`：同样预热后调用 `readSessionTurns`；再取得已经派生的 phone 结果。

复用 `decode-file-v1` 与 `history-append-v1` 的 500 / 1,000 轮文件、固定哈希和编辑内容，文件生成及完整结果核对均在计时外。文件详情见[解码基线](MESSAGE-DECODE.md)与[尾追加基线](HISTORY-APPEND.md)。每组都校验完整消息视图或 phone 结果与完整文件重放相等。没有更改生产缓存的容量、文件身份判定、编辑语义或 4,000 条消息窗口。

为了每次稳定触发首次发布，`miss-*` 在计时循环内创建并替换一个空测试缓存；这部分测试驱动的分配与耗时包含在结果中。测试和基准串行独占缓存指针，结束时恢复原指针。`hit-*` 不包含循环内重置。所有文件已预写、预读，OS 文件缓存保持预热；这里的 miss 指应用解析缓存未命中，不代表冷磁盘。没有从不同阶段中位数相减推算独立耗时，也没有将这些状态间的差异作为生产改动收益。

## 正确性验证

`TestSessionHistoryFirstPublicationAndReuse` 对普通和带编辑文件检查完整消息、编辑视图、尾部位置、单版本缓存发布、重复读取复用、首次 phone 与重复 phone 结果、追加后的旧快照隔离和不存在文件不发布缓存。`TestSessionHistoryPhoneMessageWindow` 通过实际入口读取 4,001 条消息，检查结果精确等于末尾 4,000 条消息的派生，丢弃最早提示并保留最新提示。沿用既有历史、尾追加、解码、HTTP 和固定 fixture 测试。[18 项定向测试](history-publication-validation.txt)全部通过（0.762 s），五个既有远程 fixture 哈希不变，文件 fixture 哈希也保持一致。

```text
go test ./internal/workbench -run '^(TestSessionHistory(FirstPublicationAndReuse|PhoneMessageWindow|AppendPreservesEditedProjection|AppendKeepsEmptyEditedView)|TestHistoryCustomMessageProjection|TestHistoryLineMessage(DecodeCompatibility|OwnsReadBuffer)|TestPiMessageBlocksShapeCompatibility|TestMessageDecodeFileProjection|TestSessionFile(MessagesCache|KeepsHowLongACallTook)|TestSessionHistorySettingsSurviveCacheAndAppends|TestParsedTail(ResumesOnAppend|WaitsForTheNewline)|TestRemoteHTTPTranscript(MatchesFullHistory|RejectsUnauthorized)|TestRemotePerformanceFixture|TestDenseDelegationFixture)$' -count=1 -v -timeout=30s
```

基准命令：

```text
go test ./internal/workbench -run '^$' -bench '^BenchmarkSessionHistoryPublication$' -benchmem -benchtime=100ms -count=3 -timeout=30s
```

## 结果与限制

环境：Windows amd64、Go 1.27.4、NSGo 0.5.0、Intel i5-12400（12 个逻辑处理器），默认 GC。[全部原始样本](history-publication-benchmark.txt)完整通过（11.824 s），16 组各三次 100ms 样本均保留；下表按列取中位数。

| 轮数 | 编辑 | 状态 | ns/op | B/op | allocs/op |
| --- | --- | --- | ---: | ---: | ---: |
| 500 | false | miss-history | 5407058 | 4298541 | 5425 |
| 500 | false | miss-phone | 10383958 | 7324872 | 31206 |
| 500 | false | hit-history | 16312 | 376 | 3 |
| 500 | false | hit-phone | 16991 | 376 | 3 |
| 500 | true | miss-history | 7614300 | 5933925 | 8385 |
| 500 | true | miss-phone | 14322050 | 9199159 | 34647 |
| 500 | true | hit-history | 20955 | 376 | 3 |
| 500 | true | hit-phone | 21427 | 376 | 3 |
| 1000 | false | miss-history | 13057833 | 8349613 | 11062 |
| 1000 | false | miss-phone | 22841020 | 14868096 | 63329 |
| 1000 | false | hit-history | 18372 | 376 | 3 |
| 1000 | false | hit-phone | 18434 | 376 | 3 |
| 1000 | true | miss-history | 16510271 | 11619278 | 17082 |
| 1000 | true | miss-phone | 27455550 | 18618754 | 70347 |
| 1000 | true | hit-history | 19728 | 376 | 3 |
| 1000 | true | hit-phone | 18532 | 376 | 3 |

一千轮普通文件的首次历史发布约 13.06 ms / 8.35 MB，包含首次 phone 派生的实际入口约 22.84 ms / 14.87 MB；带编辑文件相应为 16.51 ms / 11.62 MB 与 27.46 ms / 18.62 MB。重复读取历史或 phone 的中位耗时约 16–21 µs，各有 376 B / 3 次分配。结果支持将下一步聚焦于首次 phone 派生和带编辑读取的分配来源，先采样定位，再选择最小优化；不能由这些中位数相减推断某个独立阶段的耗时。

本轮没有生产优化，状态差异体现已有缓存行为。结果是每次操作平均耗时，未测 p95、置信区间或吞吐；未随机交错、未隔离并行开发、电源、温度与 GPU。文件已预读，未包含真实 UI、网络、HTTP 响应或端到端首次打开。B/op 是累计分配字节，不是存活内存或进程树内存，四项目标仍未验收。
