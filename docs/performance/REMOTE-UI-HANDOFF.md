# 远程 UI 交接：超时撤销排队闭包，已入场闭包完成后再返回

## 范围与根因

第 48 轮；改前本地提交 `efb287bcc`，2026-12-08，Windows amd64、Go 1.27.4、NSGo v0.5.0。只修改 `internal/workbench/remote_network.go` 的 `withUI`，不改 HTTP 协议、配置、依赖或客户端重试策略。

旧实现将闭包交给 `cx.Post` 后等待三秒；到期直接返回 false，但闭包仍会执行。这会让已向请求方报告「界面正忙」的操作稍后发生，也会让已返回的读取结果继续被修改。若闭包已经开始，旧实现仍可能在其完成前返回 false，破坏捕获结果的交接边界。直接调用方包括远程状态／正文读取、会话操作、命令和私有工具鉴权。

现在同一次调用以原子状态裁决 `queued → running` 与 `queued → expired`：

- 超时成功撤销尚未入场的闭包时返回 false；迟到的 Post 包装仍会被消费，但不执行业务闭包。
- 闭包已经入场时，即使三秒已过，也等待其完成再返回 true；`done` 关闭建立捕获结果的同步边界。
- 正常完成路径仍返回 true，计时器在返回时停止。

三秒是排队入场预算，不是回调执行硬上限。已入场的 UI 回调不可强行中断；它若永久卡住，调用方也会继续等待。UI 上仍只能做短小的图操作，网络、磁盘和长计算继续按现有规则放到图外。HTTP 请求取消尚未传入此交接函数，本轮不承诺取消已入场操作或实现业务级恰好一次执行。

## 可复现验证

新增 `TestRemoteUIHandoff` 用独立 `core.NewRoot` 和可控 Post 队列；图创建、执行与释放均在测试 goroutine。工作 goroutine 只调用真实 `withUI`，不调用测试失败方法，不使用全局替身或缩短生产三秒预算。

| 场景 | 验证 |
| --- | --- |
| completed | 立即泵送队列；恰好执行一次、完成后返回 true |
| queued-timeout | 等真实三秒返回 false 后才泵送；业务闭包不得执行 |
| running-past-timeout | 入场后以真实四秒计时器保持回调运行；返回时必须 true 且已完成 |

最后一项以原子完成标记记录返回瞬间的状态，避免用未同步读制造测试自身的数据竞争；未运行 race detector。四秒是跨越真实三秒边界的故障注入，不是生产等待配置或速度基准。

改前命令：

```powershell
go test ./internal/workbench -run '^TestRemoteUIHandoff$' -count=1 -v -timeout=20s
```

[改前原始记录](remote-ui-handoff-before.txt)：三个场景中两个失败，分别为过期闭包仍执行，以及已入场回调未完成即返回 false；耗时 7.079s。

改后命令：

```powershell
go test ./internal/workbench -run '^TestRemote(UIHandoff|HTTPTranscriptMatchesFullHistory|HTTPTranscriptRejectsUnauthorized|SessionReading|SessionActions|AgentsListFilesAndPlugins|BackendReadsPresetsOffUI|CompactCommand|CompactCommandRefusals|OtherSlashCommandsReachPi|BusyCommandDelivery)$' -count=1 -v -timeout=30s
```

[定向回归原始记录](remote-ui-handoff-validation.txt)：11 项顶层测试全部 PASS，16.714s。包含三个新边界及现有 HTTP 正文输出／拒绝鉴权、状态读取、会话动作、列表读取、命令交付与拒绝；仅编译并运行受影响 workbench 目标，没有全仓构建。

## 尚未验收

这是 UI 交接正确性修复，不是端到端速度、内存、业务失败率或不可用时长的倍率证明。未覆盖真实 UI 长时间负载、入场与超时同刻的压力调度、请求上下文取消贯穿、已入场回调永久卡住、真实跨网或 TCP／TLS 扩展门禁。下一步优先核对只读请求取消如何在入场前停止旧排队工作；写请求不能因连接取消就假定未执行或安全重放。四项总体目标仍未验收。
