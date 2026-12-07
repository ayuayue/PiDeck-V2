# 本机回环连接超时诊断

日期：2026-12-08。基线：`6a6bb9800`；Windows amd64、Go 1.27.4，独立探针使用 .NET 10.0.15。工作区有编排与存储并行改动，本轮未修改或提交那些路径。

## 已确定的范围

上一轮扩展门禁先后在写恢复、中继证书和 GET 正文测试连接自有 `127.0.0.1` 服务时失败。本轮核查中继测试的 WebSocket 外层连接与 GET 的 HTTP 连接入口，并使用独立于 Go、HTTP 和应用代码的 `TcpListener` / `TcpClient` 复现本机回环连接延迟。探针只创建并释放自己的套接字，不连接外部地址。

新增[可复用探针](loopback-connect-probe.ps1)：每个地址族最多 64 次连接，每次等待 100–2000 ms；交替测试 IPv4 / IPv6，默认各 32 次、700 ms。首次未在窗口内完成时，读取仅涉及该监听端口的 TCP 状态，再对同一个仍存活的监听器做一次对照连接；首次失败不会被对照成功覆盖。所有连接最终释放，没有等待到通过的循环。

```powershell
& ./docs/performance/loopback-connect-probe.ps1 -SamplesPerFamily 32 -TimeoutMilliseconds 700
```

[完整原始记录](loopback-connect-probe-results.json)保留全部 64 次连接：

| 地址族 | 连接数 | 700 ms 内未完成 | 同监听器对照连接 |
| --- | ---: | ---: | --- |
| IPv4 | 32 | 4 | 四次均成功 |
| IPv6 | 32 | 0 | 未触发 |

失败样本的监听端口为 51684、51714、51774、51803，记录耗时分别为 719、706、708、707 ms。计时从监听器启动前开始，不是精确的纯握手耗时。四次超时窗口结束时监听器均无待接受连接；随后抓取的 TCP 状态中，第一对连接已 Established，另外三对为客户端 SynSent / 服务端 SynReceived。TCP 快照发生在等待窗口之后，且查询自身有延迟，不能当作超时时刻的原子快照，也不能据此断言永久丢包。

这些证据证明延迟可以在没有 Go 或应用逻辑的情况下出现，且上述端口并非一直不可连接；尚未证明此前每个 Go 失败都出于同一个原因。700 ms 未完成不等于生产请求最终失败，IPv6 本批零超时也不代表普遍可靠，不能据此修改产品地址族选择或计算业务失败率。

## 原门禁核查仍失败

保持所有生产代码、测试断言、安全检查和时限不变，在上述诊断后只运行一次原有 17 项门禁：

```powershell
go test ./internal/client -run '^Test(RemoteReadResponse.*|RemoteWrite.*|NewRemoteClientTokenLinkFallback|RemoteClientTakesRotatedToken|RemoteClientKeepsTokenWithoutHeader|DialRelayPinsCertificate|DialRelayRefusesAnotherCertificate|NewRelayClientKeepsTheLink|MobileTailcatRetriesAreBoundedAndCancelable|MobileTailcatAuthFailureDoesNotRetry)$' -count=1 -v -timeout=30s
```

[本轮记录](loopback-connect-client-validation.txt) FAIL（14.311s），15 项顶层测试通过，两项 GET 测试失败：

- `TestRemoteReadResponseMustFinish/client-deadline/decode=false`：`response headers=false requests=0, want true and 1`，未进入预期的响应正文阶段。
- `TestRemoteReadResponseRetryIsBounded/persistent`：`read attempts = 1, want 2`。这里的计数来自服务端处理器，只能证明一次到达处理器，不能当作客户端只尝试拨号一次的证据。

七项写路径测试、中继指纹接受／拒绝、令牌与 Tailcat 测试本次均通过。这不替代失败的 GET 门禁，也不推翻上一轮失败记录。没有改用 IPv6、跳过场景、增加重试或放宽时限来取得通过结果；没有运行全包或全仓测试。

## 尚未确定与后续

只读检查未确定具体网络驱动、代理、防火墙或系统组件责任；发现这些组件正在运行并不是因果证据。`pktmon status` 返回 `无法与 PktMon 驱动程序通信。拒绝访问。`，本轮没有提权、抓包、停服务或改系统配置。

本轮交付独立复现工具和证据，不作推测性产品修复。后续 GET 连接与正文阶段观测见[阶段记录](REMOTE-READ-TRACE.md)，已捕获一次明确的拨号阶段失败，具体系统组件原因仍未确定；需要系统抓包或服务变更时另行说明影响。扩展门禁仍未恢复，请求阶段矩阵、结果确认、长流撤权及四项总体目标仍未验收。
