# GET 连接与正文阶段观测

日期：2026-12-08。基线：`58b9533ee`；Windows amd64、Go 1.27.4。并行编排／存储改动保持原状。本轮只修改测试与证据，没有生产代码、时限或重试策略变化。

## 观测方式

在原有两个 GET 正文回归测试中接入测试专用的 `remoteReadTraceTransport`：委托原 Transport（默认仍是 `http.DefaultTransport`），使用标准库 `httptrace` 记录连接开始／结束、取得连接、请求写出、首响应字节及响应头；正文包装只转发 `Read` / `Close` 并记录首次读取与终止错误。同步日志记录最终错误、父上下文、响应头和服务端接收次数，原断言与故障注入保持不变。

每个 RoundTrip 分配独立序号，包括重试；异步连接回调使用锁，按回调发生时间记录，最多保留 128 条事件，超出时显式报告丢弃数。仅在测试清理时输出当前记录，不启动等待线程，不改变默认连接清理。Transport 内部尝试和 TCP 连接并非一一对应：复用连接可能没有新的 connect 事件；超时后底层拨号也可能晚于请求结束，清理输出之后的事件不保证收录。没有事件只能证明当前记录未见它，不能证明未来永不发生。

原有测试只连接自有回环地址，日志不记录凭据、请求或响应正文。该包装不安装到产品，也不用于用户连接诊断。

## 实际失败已区分到拨号阶段

```powershell
go test ./internal/client -run '^TestRemoteReadResponse' -count=1 -v -timeout=30s
```

[完整阶段记录](remote-read-trace-validation.txt) FAIL（6.701s），原 15 个场景中 14 个通过。`TestRemoteReadResponseMustFinish/truncated/decode=true` 本次失败：

- 第一次传输立即开始连接 `127.0.0.1:52152`，约 1.004123s 后 ConnectDone 返回 Windows `connectex` 超时，RoundTrip 返回 `*net.OpError`。
- 没有取得连接、写出请求或响应头的记录，服务端接收为 0，父上下文仍未结束。因此该次没有进入预定的截断正文阶段；它与其他已读到正文后返回 `unexpected EOF` 的场景可明确区分。
- 错误原文为 `A connection attempt failed because the connected party did not properly respond after a period of time, or established connection failed because connected host has failed to respond.`

同批 `recover` 和 `persistent` 均记录两次独立传输、各自的连接／写出／响应头及正文结果：第一次正文 `unexpected EOF` 后，第二次约在 303 ms 开始；恢复场景第二次正常 EOF，持续失败场景第二次仍为 `unexpected EOF`。两次均到达处理器，证明本次这两个场景的预定正文重试确实执行。取消、父／客户端截止与鉴权场景也保留原有结果。

这次证据定位的是本次失败阶段，不足以确定 Windows 具体组件原因，也不能回溯证明上一轮两次 GET 失败一定同源。上一轮 17 项扩展门禁仍未恢复；本轮只运行直接受影响的 GET 场景，没有重复执行到通过。

## 观测包装自身验证

```powershell
go test ./internal/client -run '^TestRemoteReadTracePreservesTransport$' -count=1 -v -timeout=10s
```

[隔离验证](remote-read-trace-preservation.txt) PASS（0.052s），两个无需网络的场景检查请求方法／URL／凭据及取消仍传递给原 Transport，传输错误原对象保留，正文的字节数与错误、Close 错误和底层关闭均原样传递，`remoteClient.close()` 仍转发空闲连接清理。这是观测包装的定向行为验证，不保证观测对微小调度和耗时完全无影响。

后续已增加与原 TCP 场景共用断言的[内存 HTTP 正文回归](REMOTE-READ-PIPE.md)，保留真实回环失败覆盖；若需修复系统层问题，先取得能识别责任组件的证据。没有证明可靠性倍率、端到端延迟或总内存收益，请求阶段矩阵、结果确认、长流撤权和四项目标仍未验收。
