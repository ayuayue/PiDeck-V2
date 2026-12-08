# 上传阻塞中的取消与截止回归

日期：2026-12-08。基线：`306cc57e0`；Windows amd64、Go 1.27.4。并行编排／存储改动保持原状。本轮只有测试和证据变更，没有更改生产策略、时限、协议、依赖或系统设置。

## 与上传断开的区别

上一轮验证了部分上传后由服务端断开连接。本轮新增 `internal/client/remote_write_upload_test.go`，复用内存 HTTP 入口、连接写出字节计数与阶段观测，调用实际 `postWithin`，保护服务端保持连接、不再消费正文时的主动取消与截止行为。

请求仍为含 64 KiB 文本的 JSON（65,547 字节），使用带 `dial` 的会话路径。测试处理器校验方法、路径、Authorization、Content-Type 及前 32 字节，然后 Hijack 自有连接，既不继续读正文，也不发送响应头。显式取消在读取前缀并取得连接后触发；父截止与请求截止各用一秒。其他父时限五秒、请求预算三秒，不修改生产默认值。

处理器等待 release 事件，只有 `postWithin` 已返回且断言结束后，清理才释放事件并关闭服务端连接。测试检查返回时 handlerDone 尚未关闭，排除服务端主动断连造成错误；清理等待处理器返回，最长五秒，再由既有 helper 关闭服务器及空闲连接。没有固定 Sleep、外部 TCP、DNS、代理或模型请求。

| 场景 | 返回原因 | 父上下文 | 拨号 / 到达 / 消费正文 / 成功写出连接字节 |
| --- | --- | --- | --- |
| 上传中显式取消 | context.Canceled | context.Canceled | 1 / 1 / 32 / 4,096 |
| 上传中父截止 | context.DeadlineExceeded | context.DeadlineExceeded | 1 / 1 / 32 / 4,096 |
| 上传中请求截止 | context.DeadlineExceeded | 未取消 | 1 / 1 / 32 / 4,096 |

三种场景都只写出部分请求、保留错误原因、没有第二次拨号，输出保持原值。日志的连接字节含请求头，4,096 是本批观察值，不是缓冲区契约；断言要求大于零且小于整个 JSON。Write 包装原样转发字节与错误，没有伪造上传错误。

## 验证

```powershell
go test ./internal/client -run '^TestRemoteWriteUploadCancellationDoesNotReplay$' -count=1 -v -timeout=15s
```

[首次上传回归](remote-write-upload-validation.txt) PASS（2.053s），三个场景全部通过，日志包含部分写出及 HTTP 写请求终止事件。

```powershell
go test ./internal/client -run '^Test(RemoteWriteUploadCancellationDoesNotReplay|RemoteWriteSubmissionStagesDoNotReplay|RemoteReadPipeResponse.*|RemoteWriteRetrySharesDeadline|RemoteWriteRetryRequiresDialFailure|RemoteWriteRetryStopsOnCancellation|RemoteReadTracePreservesTransport)$' -count=1 -v -timeout=25s
```

[关联回归](remote-write-upload-combined-validation.txt) PASS（10.174s），八个顶层测试、43 个场景：本轮三个、提交阶段七个、GET 内存 HTTP 15 个、共用截止五个、错误分类十个、取消一个及观测包装两个。只编译并测试受影响的 client 包，没有全仓构建或测试；格式与差异检查通过。

## 结论与限制

既有生产逻辑在本批阻塞上传中不依赖服务端先断开就能因取消／截止退出，且不会重放部分请求。本轮未发现需要修改生产实现的缺陷，也不是延迟、失败率、可用性或测试提速基准。

请求截止同时约束请求上下文和 `http.Client.Timeout`，本批不区分哪条机制先触发；未给出硬实时、goroutine 总量或进程内存验收。Hijack 只用于测试自己的连接，不能代表真实宿主业务接收或执行。内存 HTTP 不替代 TCP、TLS、中继、切网或后台回收覆盖；此前 17 项扩展门禁本轮未重跑，间歇性系统连接延迟的具体责任仍未知。

完整请求矩阵、GET 总预算、结果确认、长流撤权和可靠性主指标基线仍待推进，四项目标尚未验收。
