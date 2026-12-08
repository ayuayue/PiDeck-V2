# GET 正文故障的内存 HTTP 回归

日期：2026-12-08。基线：`661dd318b`；Windows amd64、Go 1.27.4。并行编排／存储改动保持原状。本轮只有测试和证据改动，没有生产策略、协议、依赖或系统设置变化。

## 同一组场景保留两条入口

`remote_read_response_test.go` 将原有两个测试的场景主体提取成共享函数，原测试名继续使用 `httptest.NewServer` 的 TCP 入口和默认 Transport；原故障注入、断言、令牌、300 ms 重试等待及上下文／客户端时限保持不变。服务器关闭由每个子测试的 `t.Cleanup` 执行，客户端和父上下文仍在子测试返回时关闭／取消。

新增 `remote_read_pipe_test.go` 使用标准库 `net.Pipe`，把连接交给真正的 `http.Server`，客户端仍使用 `http.Client` 和 `http.Transport`。它省去系统 TCP 握手，不直接伪造 Response 或正文读取错误：声明的 Content-Length 多一个字节，服务端提前结束时由 HTTP 读取产生 `unexpected EOF`；取消和截止时间仍关闭连接、传到服务端请求上下文。没有端口、代理、DNS 或外部网络请求，固定测试域名只作为 HTTP 地址。

每次 DialContext 创建的一对连接，交接失败时关闭两端；成功交接后分别由 Transport 和 Server 管理。清理关闭空闲连接和服务器，并等待 Serve 返回 `http.ErrServerClosed`；没有新增后台常驻服务。阶段观测沿用上一轮包装，内存 DialContext 不产生系统 TCP connect 事件。

共用 15 个场景：

- 正常、截断、取消、父截止、客户端截止，分别有／无解码输出，共 10 个。检查错误类型、失败输出保持原值、响应头令牌轮换和一次到达处理器。
- `stateContext` 的恢复、持续截断、取消、父截止、401，共 5 个。恢复及持续截断恰好两次到达处理器，取消／父截止／鉴权只有一次；失败响应字段不混入最终状态，第二次请求使用轮换后的令牌。

## 验证

```powershell
go test ./internal/client -run '^TestRemoteReadPipeResponse' -count=1 -v -timeout=30s
```

[首次内存 HTTP 记录](remote-read-pipe-validation.txt) PASS（5.659s），两个顶层测试、15 个场景全部通过；日志包含实际响应头、正文 EOF／截断／取消／截止及两次重试传输。

```powershell
go test ./internal/client -run '^Test(RemoteRead(Pipe)?Response.*|RemoteReadTracePreservesTransport)$' -count=1 -v -timeout=30s
```

[共享场景合跑记录](remote-read-pipe-combined-validation.txt) PASS（11.308s），五个顶层测试、32 个场景：内存 HTTP 15 个、原 TCP 15 个、观测包装转发验证两个。只编译并测试受影响的 client 包，没有全仓测试或构建；格式和差异检查通过。

## 结论与边界

GET 正文与既有有界重试现在有可独立执行的内存 HTTP 回归，真实 TCP 路径继续保留。两个入口共用同一套故障和断言，避免随后只修其中一套测试；本轮没有修改生产正文错误传播或重试实现。

本次 TCP 全部通过不代表此前间歇性连接延迟已解决，上一轮失败和独立探针仍是有效证据。没有重跑此前 17 项写入／TLS／Tailcat 扩展门禁，不能宣称该门禁恢复。内存连接也不能验证 TCP、TLS、中继、网络切换或系统后台回收；真实系统原因仍未定位。截止场景保留了一秒等待，这不是测试提速基准或可靠性倍率证据。

写请求部分上传及完整接收后未收到响应头的后续回归见 [提交阶段验证](REMOTE-WRITE-SUBMISSION.md)。请求阶段矩阵尚未补齐，结果确认、长流撤权、可靠性主指标基线及四项目标仍未验收。
