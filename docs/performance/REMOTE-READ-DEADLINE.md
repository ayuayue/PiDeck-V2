# 远程 GET 重试共用截止时间

日期：2026-12-08。基线：`704c12d4e`；Windows amd64、Go 1.27.4。工作区有并行编排与文档改动，本轮保留原状。

## 缺口与修正

方案 §8.4 要求可重放读取在总 deadline 内重试，但 `doContext` 原先只把调用方上下文传给两次 `get`，每个 `get` 各自新建 12 秒预算。没有较短父截止时，第一次读取和 300 ms 重试等待消耗的时间不会扣除第二次读取的预算，网络等待可能接近 24.3 秒。

现在在 `doContext` 入口建立一次 12 秒上下文，首次读取、重试等待、第二次读取及正文读取均受同一截止时间约束。较短父截止仍优先，直接调用 `get` 仍有原来的单次保护。没有延长时限、增加重试次数、修改协议、设置或凭据语义；写请求策略保持原状。同步 JSON 解码及令牌回调仍不可中断，不宣称整个函数具有硬实时上限。

## 回归与证据

新增 `TestRemoteReadRetrySharesDeadline`，使用已有 `net.Pipe` 入口上的真实 HTTP Server／Transport 和实际 `stateContext`。第一份响应含完整合法 JSON，但 Content-Length 多一字节，制造真实截断；第二份正常响应或等待取消。观察包装只记录请求上下文的绝对截止时间并原样转发，不伪造响应或网络错误。

| 场景 | 断言 |
| --- | --- |
| 无父截止的默认读取 | 两次请求的绝对截止精确相同，初始预算不超过 12 秒；第二份状态成功且无失败响应残留字段 |
| 两秒父截止 | 两次读取均使用父截止并成功恢复 |
| 100 ms 父截止在重试等待中耗尽 | 只有一次请求，返回 DeadlineExceeded，失败状态不发布 |
| 500 ms 父截止在第二次响应中耗尽 | 两次请求后返回 DeadlineExceeded，失败状态不发布 |

没有固定 Sleep，也没有等待 12 秒生产预算实际耗尽；默认预算通过绝对截止时间相等验证，实际取消使用更短父截止覆盖。测试事件及时序受调度影响，记录的耗时不是性能指标或硬实时承诺。

```powershell
go test ./internal/client -run '^TestRemoteReadRetrySharesDeadline$' -count=1 -v -timeout=15s
```

[旧实现记录](remote-read-deadline-before.txt) FAIL（1.264s）：四个场景中默认预算场景失败，第二次请求截止延后 300.8129 ms，另外三个父截止对照通过。

```powershell
go test ./internal/client -run '^Test(RemoteReadRetrySharesDeadline|RemoteWriteUploadCancellationDoesNotReplay|RemoteWriteSubmissionStagesDoNotReplay|RemoteReadPipeResponse.*|RemoteWriteRetrySharesDeadline|RemoteWriteRetryRequiresDialFailure|RemoteWriteRetryStopsOnCancellation|RemoteReadTracePreservesTransport)$' -count=1 -v -timeout=30s
```

[修正后关联记录](remote-read-deadline-validation.txt) PASS（11.399s），九项顶层测试、47 个场景：新增四个、GET 正文 15 个、写入共用截止五个、错误分类十个、取消一个、提交阶段七个、阻塞上传三个、观测包装两个。格式及差异检查通过；只编译、测试受影响的 client 包，未做全仓构建或测试。

## 限制与后续

本轮落实读取网络总预算，不代表全请求阶段或可靠性目标完成；没有测量业务失败率、可用性、总内存或整体提速。内存 HTTP 不覆盖系统 TCP／TLS、中继和真实切网；此前 17 项扩展门禁本轮未重跑，间歇性连接延迟的具体责任仍未知。长流撤权、写入结果确认、监督代际以及可靠性主指标基线仍待推进，四项总体目标尚未验收。

用户说明已同步到 `docs/REMOTE.md`，实施进度已同步到性能计划 §16.37；`docs/ROADMAP.md` 本轮已有并行修改，未混入本提交，其对应进度条目仍待后续同步。
