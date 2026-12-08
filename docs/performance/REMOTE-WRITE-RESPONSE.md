# N-03：写请求响应读取失败不能报告成功

验证日期：2026-12-08；调查基线 `471119d3d`，最终验证期间并行提交 `b2f61fd01` 已进入工作区，其改动不涉及本轮客户端路径。环境为 Windows amd64、Go 1.27.4。本轮只处理写请求收到响应头后的正文读取错误，未进行性能或可靠性倍率测量。

## 复现与修正

`remoteClient.postWithin` 原先使用 `body, _ := io.ReadAll(...)`。收到 2xx 响应头后，即使正文读取被取消、超过截止时间或提前截断，无返回对象的操作仍返回 nil；即便需要解码，只要已收到的前缀恰好是合法完整 JSON，也可能错误返回成功并发布该对象。

新增真实回环 HTTP 测试 `TestRemoteWriteResponseMustFinish`：服务端完整读取并记录一次固定命令，写入合法 JSON，故障输入的 Content-Length 比实际正文多一字节。分别正常结束、提前结束、收到响应头后主动取消、父上下文截止、单次请求截止；每种同时覆盖无需解码与需要解码，共 10 个场景。令牌轮换回调发生在响应头到达后、正文读取前，用于精确触发取消或等待截止，避免把拨号失败混作正文失败。测试还核对失败时不发布输出对象、保留响应头令牌轮换、命令与鉴权头不变、服务端接收次数始终为 1。

[旧实现记录](remote-write-response-before.txt)保留预期失败（4.078s）：两个正常场景通过，其余八个均报告 `response read error = <nil>`，分别应为 `unexpected EOF`、`context canceled` 或 `context deadline exceeded`。

唯一生产改动是检查写响应的 `io.ReadAll` 错误，并用现有的 `连接失败：%w` 保留原因，在解析或返回成功前立即返回。读取失败发生在原有拨号重试分支之后，不会补发已提交命令；401 仍优先返回鉴权错误，正常响应解析、令牌轮换、4 MiB 读取预算与原有超时配置不变。没有修改接口、配置或持久化格式，也未新增依赖。

## 验证

```text
# 修改生产实现前：预期失败，保留原始输出。
go test ./internal/client -run '^TestRemoteWriteResponseMustFinish$' -count=1 -v -timeout=30s
# 修正后：新矩阵与既有直接相关回归。
go test ./internal/client -run '^Test(RemoteWrite.*|NewRemoteClientTokenLinkFallback|RemoteClientTakesRotatedToken|RemoteClientKeepsTokenWithoutHeader|DialRelayPinsCertificate|DialRelayRefusesAnotherCertificate|NewRelayClientKeepsTheLink|MobileTailcatRetriesAreBoundedAndCancelable|MobileTailcatAuthFailureDoesNotRetry)$' -count=1 -v -timeout=30s
```

[最终记录](remote-write-response-validation.txt)中 14 项顶层测试全部 PASS（5.587s），包含新增 10 场景及上一轮 13 项回归：写请求丢响应不重放、类型化拨号重试上限、401 / 503 拒绝、取消、令牌与中继指纹，以及 Tailcat 有界重试／取消。只运行直接相关的客户端测试，没有全包或全仓测试。

测试只使用自有 httptest 服务和固定内容，不连接外部系统、不调用模型、不修改用户数据。取消由阶段回调同步触发；截止时间使用真实的一秒计时，不用固定 sleep。父上下文最多五秒，整个测试命令最多三十秒；服务器、响应正文和空闲连接按原有关闭路径收尾。

## 限制与后续

本轮证明固定故障下客户端不再把写响应读取失败算作成功，不能证明业务操作未执行。服务端已经完整接收命令，客户端返回错误时仍需核对实际状态；没有操作身份、持久去重或结果确认，不能宣称 exactly-once，也不能将 8 个回归输入的修复换算成业务失败率收益。

响应头之前、上传过程中、重试等待及整个逻辑操作的总 deadline 矩阵仍待完善；GET 正文读取也仍需单独验证错误传播。本轮没有改变 4 MiB 读取预算的既有行为，不能据此宣称所有超大或不完整响应均已被检测。长流撤权、真机跨网、锁屏、系统回收及可靠性主指标基线仍未验收，四项总体目标继续未完成。
