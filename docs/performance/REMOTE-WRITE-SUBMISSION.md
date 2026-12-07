# 写请求提交阶段的有界重试回归

日期：2026-12-08。基线：`0478aef72`；Windows amd64、Go 1.27.4。并行编排／存储改动保持原状。本轮只增加测试和证据，没有更改生产重试、时限、协议、依赖或系统设置。

## 补足的阶段边界

新增 `internal/client/remote_write_submission_test.go`，沿用上一轮的 `net.Pipe` 入口及阶段观测。客户端仍经过真实 `http.Client`／`http.Transport`，服务端仍为标准 `http.Server`；没有 TCP、DNS、代理或外部请求。固定测试域名只用作 HTTP 地址。

调用实际 `postWithin`，发送含 64 KiB 文本的 JSON（65,547 字节），使用带 `dial` 的会话路径。处理器校验方法、路径、Authorization、Content-Type 及收到的正文；分别记录拨号次数、到达处理器次数、完整接收次数与实际消费字节。测试连接的 Write 包装原样转发字节和错误，只额外累计成功写出的连接字节（包含 HTTP 请求头）。

部分上传场景只消费 32 字节并关闭自有连接，不发送响应头；断开时连接只成功写出 4,096 字节，小于整个 JSON，证明请求并未完整写出，而非仅仅处理器少读了正文。完整接收后的断开、取消和截止发生在响应头之前；其错误由 HTTP 传输产生，不伪造 Response 或写入阶段错误。拨号对照单独注入类型化 `net.OpError{Op: "dial"}`，恢复与持续失败均沿用生产 300 ms 等待及最多一次重试。

父上下文五秒、请求预算三秒；完整接收后截止的场景使用一秒请求预算。没有固定 Sleep、真实宿主业务操作或系统网络故障注入。连接及服务器由既有 helper 清理，Hijack 的连接立即关闭。

| 场景 | 拨号 / 到达 / 完整接收 | 消费正文 / 写出连接字节 | 结果 |
| --- | --- | --- | --- |
| 正常 | 1 / 1 / 1 | 65,547 / 65,766 | 返回完整结果。 |
| 首次拨号失败后恢复 | 2 / 1 / 1 | 65,547 / 65,766 | 返回完整结果，正文与请求头不变。 |
| 持续拨号失败 | 2 / 0 / 0 | 0 / 0 | 保留连接拒绝原因，输出不变。 |
| 部分上传后断开 | 1 / 1 / 0 | 32 / 4,096 | 返回写连接错误，不重放，输出不变。 |
| 完整接收后断开 | 1 / 1 / 1 | 65,547 / 65,766 | 返回 EOF，不重放，输出不变。 |
| 完整接收后取消 | 1 / 1 / 1 | 65,547 / 65,766 | 保留 context.Canceled，不重放，输出不变。 |
| 完整接收后截止 | 1 / 1 / 1 | 65,547 / 65,766 | 保留 context.DeadlineExceeded，不重放，输出不变。 |

这些数值是本批日志，不是缓冲区大小或 HTTP 编码长度的长期契约；部分上传断言只要求写出字节大于零且小于整个 JSON。日志中的 `accepted` 只表示测试处理器完整收到并校验正文，`applied` 只是固定模拟返回值，均不表示实际业务执行或结果已经落盘。

## 验证

```powershell
go test ./internal/client -run '^TestRemoteWriteSubmissionStagesDoNotReplay$' -count=1 -v -timeout=15s
```

[首次阶段记录](remote-write-submission-validation.txt) PASS（1.663s），七个场景全部通过。

```powershell
go test ./internal/client -run '^Test(RemoteWriteSubmissionStagesDoNotReplay|RemoteReadPipeResponse.*|RemoteWriteRetrySharesDeadline|RemoteWriteRetryRequiresDialFailure|RemoteWriteRetryStopsOnCancellation|RemoteReadTracePreservesTransport)$' -count=1 -v -timeout=20s
```

[关联回归记录](remote-write-submission-combined-validation.txt) PASS（8.174s）：七个顶层测试、40 个场景，包含本轮七场景、GET 内存 HTTP 15 场景、共用截止五场景、错误分类十场景、取消一个及观测包装两个。只编译／测试受影响的 client 包，没有运行全仓构建或测试；格式与差异检查通过。

## 结论与限制

既有策略在本批部分上传和已完整接收但未收到响应头的故障中均没有盲目重放；只有可证明的拨号失败才尝试第二次。本轮没有新增生产修复，也不是失败率、可用性或测试提速倍率测量。

完整接收不能证明业务完成；没有操作 ID、持久化操作记录、结果查询或 exactly-once 保证，不覆盖 admitted／dispatching／实际副作用／applied 落盘崩溃点。仍不能把错误解释为操作没有执行。内存 HTTP 不替代已有 TCP／TLS／中继测试；此前 17 项扩展门禁本轮未重跑，间歇性系统连接延迟的具体责任仍未确定。

本轮只补一个提交阶段缺口，不代表完整故障矩阵完成。上传中的取消／截止后续验证见 [阻塞上传回归](REMOTE-WRITE-UPLOAD.md)；长流撤权、GET 总预算、真实跨网络恢复和可靠性主指标基线仍待推进，四项目标尚未验收。
