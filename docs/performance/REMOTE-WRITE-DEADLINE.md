# 远程写请求共用截止时间验证

日期：2026-12-08。基线：`d89bbe0ea`；Windows amd64、Go 1.27.4。工作区另有编排与存储并行改动，本轮未修改或提交那些路径。

## 缺口与修正

`postWithin` 原先在每次发送时建立新的 `limit` 上下文，而拨号失败后的 300 ms 等待只服从连接生命周期。第一次拨号未提交命令也会消耗时间；重新计时允许操作在原预算耗尽后继续等待并发送。

现在在发送前只建立一个上下文，两次尝试、重试等待和响应正文读取共用它；较短的父截止时间仍优先。仍仅对类型化的未连接拨号失败最多重试一次，普通写请求及工具／生图／提示词原有时限不变。JSON 编码在创建该上下文之前，未纳入网络预算；同步 JSON 解码和回调也未变成可中断操作。删除仅服务此调用点的旧 `waitRetry` 包装。

## 可复现的回归

新增 `TestRemoteWriteRetrySharesDeadline`，通过实际 `http.Client` 加同步 `RoundTripper` 替身观察请求上下文，使用固定命令和令牌，不发出网络连接：

- 100 ms 预算在 300 ms 重试等待中耗尽：只尝试一次，返回 deadline exceeded，不解码成功输出。
- 第一次拨号自身耗尽预算：不进行第二次尝试。
- 两秒预算内的安全重试：第二次请求截止时间必须与第一次精确相同，正文及凭据保持不变。
- 较短父上下文在等待中到期：停止重试。
- 父截止时间短于请求预算但允许重试：两次尝试均使用父截止时间。

测试不靠固定 sleep；等待上下文完成并比较绝对截止时间。100 ms／两秒／三秒为隔离用例预算，不修改生产时限。

```powershell
go test ./internal/client -run '^TestRemoteWriteRetrySharesDeadline$' -count=1 -v -timeout=15s
go test ./internal/client -run '^TestRemoteWrite' -count=1 -v -timeout=15s
```

[旧实现记录](remote-write-deadline-before.txt)五个场景中两个失败：原预算耗尽后仍第二次发送并返回 applied，另一场景把截止时间延长了 300.7405 ms。[写路径最终记录](remote-write-deadline-write-validation.txt)七项顶层测试 PASS（5.603s），包含新增五场景及既有拨号恢复、丢响应不重放、401／503、取消和有／无解码的完整／截断／截止正文场景。

## 扩展回归失败，未宣称全部通过

还运行了上一轮 16 项加新增测试的 17 项回归：

```powershell
go test ./internal/client -run '^Test(RemoteReadResponse.*|RemoteWrite.*|NewRemoteClientTokenLinkFallback|RemoteClientTakesRotatedToken|RemoteClientKeepsTokenWithoutHeader|DialRelayPinsCertificate|DialRelayRefusesAnotherCertificate|NewRelayClientKeepsTheLink|MobileTailcatRetriesAreBoundedAndCancelable|MobileTailcatAuthFailureDoesNotRetry)$' -count=1 -v -timeout=30s
```

[首次候选记录](remote-write-deadline-validation.txt) FAIL（15.747s）：原有 `TestRemoteWriteDialRetryIsBounded/recover=true` 的回环拨号出现 Windows `connectex` 连接超时。保留原断言与代码，[单项检查](remote-write-deadline-dial-check.txt) PASS（0.662s）。为确认是否仍有扩展回归缺口，未改代码再次运行相同 17 项；[第二次扩展记录](remote-write-deadline-final-validation.txt)仍 FAIL（16.205s），这次该写恢复用例通过，但两个中继证书测试在建立回环连接时失败，GET 正文矩阵也有两个场景未收到请求。错误为 `A connection attempt failed because the connected party did not properly respond after a period of time, or established connection failed because connected host has failed to respond.`

这些失败发生在不同回环连接入口；中继测试及 GET 不调用修改的 `postWithin`，但本轮没有证明连接超时根因，不能断言环境问题或忽略失败。没有修改安全检查、放宽超时、跳过测试或继续反复执行同一扩展检查。随后仅按直接影响范围运行上述七项写路径回归，全部通过；所有失败记录保留，17 项扩展门禁仍未通过。

## 边界与后续

本轮证明写路径不会通过重试重新获得网络时间预算，不证明完整逻辑操作的硬实时上限、所有上传／握手／响应头阶段、GET 总预算或真实跨网恢复。下一步先定位回环连接超时，恢复扩展回归门禁，再补未覆盖阶段；操作身份、结果确认和长流撤权仍待实施。未测量业务失败率／可用性，没有性能倍率或总内存结论，四项总体目标仍未验收。未运行全包或全仓测试。
