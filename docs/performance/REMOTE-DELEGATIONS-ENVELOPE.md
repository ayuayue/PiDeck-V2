# B-01：任务摘要通知封套识别优化

测量日期：2026-12-08。本轮只调整任务通知的识别顺序，不改变通知格式或状态语义。

## 改动与范围

`delegations` 在每次投影时对所有 turn 的 prompt 调用 `delegationNotice`。此前即使普通正文没有通知前缀，也会先由 `delegateID` 用两个正则查找任务 ID，最后才判断是否属于 ACP 完成/失败通知。长正文因此反复参与无效扫描。

现在先检查现有 `[acp_delegate completed]` / `[acp_delegate FAILED` 前缀，只有匹配的通知才提取 ID；XML 通知分支保持原样。普通正文、引用任务 ID、派发回执仍不改变任务状态。没有增加缓存或新的状态所有者。

基线使用 `f5152d238` 中的摘要实现；候选为本报告所在提交的 `internal/workbench/delegation.go`。测量时同一工作区存在独立的 Windows 进程容器开发，后来提交为 `1961aa754f520d08a36fee6fdaf838dae37e5783`；该提交未改动本轮涉及的摘要、通知解析及基准源码。未停止其他软件，未隔离伴随负载，因此不将本轮短测当作正式倍率验收。

## 固定输入与命令

沿用 [P0 基线报告](REMOTE-LOADED-BASELINE.md)的环境和 `remotePerformanceFixture` v1：Windows amd64、Go 1.27.4、NSGo v0.5.0、i5-12400，默认 GC / 12 个逻辑处理器。本轮测量 50000 turn，每个 turn 的正文、thinking、工具输出及页外 Agent 与原 fixture 一致。回归再次验证全部三档 fixture 的 SHA-256 不变。

先在修改生产解析器前运行以下命令，再在修改后以相同参数运行；两组各五轮，按先基线后候选的顺序执行，没有随机交错或计算置信区间：

```text
go test ./internal/workbench -run '^$' -bench '^BenchmarkRemoteTranscriptLoaded$/^turns=50000$/^delegations$' -benchmem -benchtime=100ms -count=5 -timeout=30s
```

[基线原始输出](remote-delegations-before.txt)和[候选原始输出](remote-delegations-after.txt)均完整 PASS。fixture 构造与输出正确性校验不计入计时；这里仅计 `remoteDelegations`，不含历史克隆、消息页转换、JSON 编码、UI 排队、文件、HTTP 或客户端。

## 局部结果

| 指标（五轮中位数） | 基线 | 候选 |
| --- | --- | --- |
| ns/op | 376,991,400 | 12,129,823 |
| B/op | 1,786,832 | 1,756,628 |
| allocs/op | 140 | 134 |

本次摘要阶段操作均值的中位数约为原来的 1/31.1，耗时减少约 96.8%。基线单轮范围 362.4–397.4ms，候选 9.79–20.66ms；100ms 的短基准使基线每轮仅执行一次、候选每轮执行 10–14 次，GC 和调度噪声仍明显。上述数值是热点定位证据，不是请求 p95，也不能推导前端、端到端或整体内存收益。

分配仍约 1.76 MB/op，历史仍完整遍历，turn ID 索引仍按总历史规模分配。此步没有消除 `remoteTranscript` 中约 43.60 MB/op 的五万 turn 克隆，不能标记 B-01 完成。

## 正确性验证

新增 16 组通知兼容性用例：长普通正文、引用 ID/通知、派发回执、合法 ACP 完成/失败、Agent ID 回退、空白、缺失/非法 ID、未知状态和 XML 完成/失败/取消。

定向运行以下九个测试，包括事件入口、活动/空闲会话的原 prompt 保留、重复 live 回执的源 turn、后台任务状态，以及真实 `remoteTranscript` 返回的任务完成状态和父子链接：

```text
go test ./internal/workbench -run '^(TestDelegation(NoticeEnvelopeCompatibility|ProjectionUsesTerminalNotice|TaskNotificationsSettleBackground|ProjectionKeepsBackgroundReceiptsActive|LiveReceiptKeepsSourceTurn)|TestPiDelegateNoticeSettlesWithoutStartingIdleRun|TestPiTaskNotificationKeepsCurrentPrompt|TestRemoteSessionActivityLinksAndTaskCompletion|TestRemotePerformanceFixture)$' -count=1 -v -timeout=30s
```

全部通过，执行用时 5.837s，见[回归原始输出](remote-delegations-validation.txt)。测试验证三档固定 fixture 的页内容和页外摘要；没有全仓构建或全量测试。

下一步仍是 B-01 的页级不可变快照与摘要索引：当前 turn/step/tool 有原地更新路径，后台不能直接持有 UI 的可变历史引用。需要先建立明确的变更发布边界，再验证编辑、追加、换代和分页预算；本轮不以浅复制替代所有权保证。
