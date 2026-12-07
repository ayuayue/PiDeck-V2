# N-03：避免把 URL 中的 dial 误判为写请求未发送

验证日期：2026-12-08；本轮文件改动基线 `102fe1eec`。环境为 Windows amd64、Go 1.27.4、NSGo 0.5.0。本轮从局部分配优化转向连接可靠性中优先级更高的重复副作用门禁；没有进行性能倍率测量。

## 复现与根因

`remoteClient.postWithin` 只应在请求尚未发送的拨号失败后重试。旧 `undialed` 使用 `transient(err) && strings.Contains(err.Error(), "dial")` 判定，但 `net/http` 的 `url.Error` 文本也包含完整请求 URL。主机名或会话 ID 带有 `dial` 时，收到请求后的 EOF、读写错误会被误判为尚未拨通。

新增真实回环 HTTP 故障输入：从 `client.prompt` 发送固定正文，服务端完整读取并记录已接收命令，再 hijack 并关闭本测试的连接，不返回响应头。普通会话 `session-a` 只收到一次；旧实现的 `dial-session` 收到两次，并向调用方返回 EOF。测试使用自己的 `httptest.Server`，不连接真实宿主、代理或外部网络，不实际调用模型。[旧实现记录](remote-write-retry-before.txt)保留 0.970s 的预期失败：四个错误分类输入失败，真实 HTTP 场景明确报告 `accepted commands = 2, want 1 after losing the response`。

## 最小修正与边界

`undialed` 改为沿错误链匹配 `*net.OpError`，仅 `Op == "dial"` 时允许应用层原有的一次重试。URL、包装文字和 read/write 阶段不再决定请求是否可重放；无法证明拨号阶段的错误保守返回。只有这一个生产判定发生变化，调用方仍为 `postWithin`；GET 的重试策略、请求超时、300ms 重试等待、接口与凭据格式均未修改。

这个修复不是操作幂等协议：已提交但丢失响应仍向调用方返回错误，不能据此断言命令未执行。没有引入操作 ID、持久去重、结果确认或自动恢复；服务端内部执行和标准库传输层的所有重试情形也不由这一条回归穷尽。直连的类型化拨号失败仍有一次安全重试；自定义通道如果丢弃错误类型，只返回字符串，本判定不会凭字符串授予写入重放。既有 relay 拨号器即有此类字符串错误，不能据本轮通过宣称已支持全部通道的透明恢复。

## 验证

新增五个顶层测试：10 组分类输入；两种会话 ID 的丢响应；拨号后恢复与持续失败；401 / 503 拒绝；取消。合计 17 个定向场景，覆盖：

- URL、主机名、read/write 错误中出现 dial 不授权重放；直接与多层包装的类型化拨号失败仍可重试。
- 两种会话 ID 在丢响应后均只接收一次完整命令，调用方仍得到 EOF。
- 第一次拨号失败后可成功，服务端只收到一次且正文和鉴权头保持一致；持续拨号失败只尝试两次、服务端零接收。
- 鉴权失败和服务端拒绝各只提交一次；取消后不启动第二次拨号，已取消的重试等待返回 context canceled。

应用修正后，先前四个顶层测试全部通过（0.666s），保留[初次候选记录](remote-write-retry-after.txt)。随后新增拒绝分支，运行最终五个新测试及八个直接相关既有测试，共 [13 项定向回归](remote-write-retry-validation.txt)全部 PASS（3.099s）。既有范围包括令牌链接优先级、轮换与无轮换、中继证书指纹匹配／拒绝、配对链接保留，以及 Tailcat 有界恢复／取消和鉴权失败不恢复。测试均保留原断言，没有全包或全仓运行。

```text
# 写入回归测试后、修改生产判定前；预期失败，保留原始输出。
go test ./internal/client -run '^TestRemoteWrite' -count=1 -v -timeout=30s
# 应用判定修复后先用相同命令验证，再补拒绝分支并运行最终范围。
go test ./internal/client -run '^Test(RemoteWrite.*|NewRemoteClientTokenLinkFallback|RemoteClientTakesRotatedToken|RemoteClientKeepsTokenWithoutHeader|DialRelayPinsCertificate|DialRelayRefusesAnotherCertificate|NewRelayClientKeepsTheLink|MobileTailcatRetriesAreBoundedAndCancelable|MobileTailcatAuthFailureDoesNotRetry)$' -count=1 -v -timeout=30s
```

本轮为确定性故障门禁，不是独立故障暴露的统计试验；2 → 1 是同一固定输入下的服务端接收次数，不是业务失败率改善倍率。总体可靠性测量的主指标及故障分布仍待在正式测量前冻结，没有 p95、失败率、不可用时长、进程树内存或端到端性能结论，也没有真机跨网、锁屏、系统回收与生产 relay 验收。四项总体目标继续未验收。后续优先补齐请求阶段和取消／截止时间的故障矩阵，再据固定主指标建立可靠性基线；S-02/S-03 长流撤权仍是相应实现前的独立门禁。
