# N-03：读响应正文失败不再发布为成功状态

验证日期：2026-12-08；基线 `d5ae5cf1c`，Windows amd64、Go 1.27.4。本轮只修复 GET 正文读取错误的传播，并验证它与现有读请求重试的交互，没有测量性能或可靠性倍率。

## 复现与修正

`remoteClient.get` 原先忽略 `io.ReadAll` 错误。2xx 响应在截断、取消或截止后，只要收到的前缀是合法 JSON，便能返回成功并解码到输出；不需要解码的请求也直接返回成功。`doContext` 因而跳过原有读重试，`stateContext` 可以返回来自失败响应的状态。直接调用方 `refreshState` 已有错误门禁，但 nil 错误会允许发布该状态。

唯一生产行为改动是检查 `get` 中的正文读取错误，并使用现有 `连接失败：%w` 保留原因，在状态解析或成功返回前退出。这样既有 `transient` 分类与 `doContext` 最多一次重试可处理正文截断；401 的优先级、令牌轮换、读取预算、等待、超时和写请求策略均保持原实现。没有新增接口、依赖或持久化格式。

新增 `internal/client/remote_read_response_test.go` 中两个测试：

- `TestRemoteReadResponseMustFinish`：真实回环 HTTP，正常、截断、收到响应头后取消、父上下文截止与 HTTP 客户端截止，分别覆盖有／无解码输出，共 10 个场景。故障响应声明的 Content-Length 比实际合法 JSON 多一字节；令牌轮换回调在响应头之后、ReadAll 之前触发取消或等待截止。检查错误原因、失败时不更新输出、每次直接 get 仅一条请求及令牌轮换。
- `TestRemoteReadResponseRetryIsBounded`：通过实际 `stateContext` 验证首次截断后恢复、持续截断、取消、父上下文截止及 401，共 5 个场景。首个不完整响应包含 `host=discarded`、`version=tainted`，恢复响应只含 `host=desk`，检查第一次失败的字段不污染成功结果；持续截断最多收到两条请求，取消、父截止与鉴权拒绝只收到一条。第二次读取使用已轮换的令牌。

[旧实现记录](remote-read-response-before.txt)保留预期失败（6.403s）：15 个场景中 12 个失败。直接读取的八个故障输入均误报 nil，另四个状态读取场景错误返回或发布截断响应，恢复与持续故障场景都未进入预期的第二次读取；正常两例及鉴权例通过。

## 验证

```text
# 修改生产实现前：预期失败。
go test ./internal/client -run '^TestRemoteReadResponse' -count=1 -v -timeout=30s
# 修正后：新增矩阵与直接相关的既有回归。
go test ./internal/client -run '^Test(RemoteReadResponse.*|RemoteWrite.*|NewRemoteClientTokenLinkFallback|RemoteClientTakesRotatedToken|RemoteClientKeepsTokenWithoutHeader|DialRelayPinsCertificate|DialRelayRefusesAnotherCertificate|NewRelayClientKeepsTheLink|MobileTailcatRetriesAreBoundedAndCancelable|MobileTailcatAuthFailureDoesNotRetry)$' -count=1 -v -timeout=30s
```

[最终记录](remote-read-response-validation.txt)中 16 项顶层测试全部 PASS（11.233s），含新增 15 个场景和上一轮 14 项回归。写请求丢响应不重放、正文故障传播、拨号重试上限、令牌、TLS 指纹及 Tailcat 有界重试／取消继续通过。只运行受影响客户端的定向测试，没有全包或全仓测试；gofmt 和差异检查通过。

测试使用自有 httptest 服务与固定内容，不连接外部系统，不调用模型或修改用户数据。截止时间使用一秒的真实计时，不用固定 sleep；每个父上下文最多五秒，整个命令最多三十秒。客户端与服务器在用例结束后关闭。

## 限制与后续

本轮只证明固定输入下不再因忽略正文读取错误发布状态，并验证当前读重试的恢复与次数上限；没有运行真实 UI 或跨网络端到端场景。HTTP 客户端截止用例把客户端 Timeout 缩短为一秒，未单独等待生产中十二秒的请求超时。合法且完整但业务内容错误的响应、JSON 解码失败时对已有输出的影响及 4 MiB 读取预算的既有截断行为均未改变，不能声称检测所有不完整响应。

响应头之前、上传、重试等待与整个逻辑操作总 deadline 矩阵，以及长流撤权、操作结果确认、真机跨网／锁屏／系统回收仍待验证。没有冻结并测量可靠性主指标，12 个回归故障不能换算成业务失败率或可用性收益；四项总体目标继续未验收。
