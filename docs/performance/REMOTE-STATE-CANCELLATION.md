# 远程状态轮询：请求取消贯穿 UI 入场与响应交接

## 范围与行为

第 49 轮；改前本地提交 `1a1b18c56`，2026-12-08，Windows amd64、Go 1.27.4、NSGo v0.5.0。仅让 `/api/state` 的请求上下文进入状态快照及共享 UI 入场函数；保留原有 `withUI` 入口供其他调用方使用，不改依赖、配置、线协议或客户端重试。

此前状态请求在取消后仍调用无上下文的 `withUI`：已取消请求仍排队，排队中取消仍等待 UI，随后写出成功状态。现增加 `withUIContext`，在投递前、业务闭包入场时检查取消；等待期间取消可将 queued 原子撤销为 expired。已经 running 的回调仍需完成后交接捕获结果，但取消后返回 false。原 `withUI` 使用后台上下文，沿用三秒排队预算及已入场等待完成的行为。

`remoteSnapshot(ctx)` 保留取消错误原因；`handleState` 在快照交接后检查请求上下文，发现取消便不调用 JSON 响应写入。取消不保证中断已经入场的图操作，也不保证响应写入开始后能撤回已写出的字节。未取消请求仍返回原有 JSON，队列繁忙仍沿用原有错误处理。

## 可复现验证

独立 `core.NewRoot(CheckCommits: true)` 与受控 Post 队列，图创建、泵送和释放均在测试 goroutine。HTTP 测试使用真实认证、路由及 JSON writer 加 `httptest`，无 TCP 监听、真实断网或 UI 窗口。四个 HTTP 场景分别为正常空状态、投递前取消、排队取消、排队父截止；取消场景验证不写 JSON。五个共享函数场景还断言尚未入场业务零次执行，并验证入场时检查取消及运行中取消的完成交接。

排队截止使用真实 100ms 父上下文，运行中取消以 100ms 观察窗口检查不得提前交出捕获结果；一秒／五秒只作为测试诊断上限。原有真实三秒排队过期与四秒已入场回调回归也保留。没有缩短生产预算、全局替身或新增并行调度。

改前：

```powershell
go test ./internal/workbench -run '^TestRemoteStateRequestCancellation$' -count=1 -v -timeout=20s
```

[改前原始记录](remote-state-cancel-before.txt)：四场景中三个取消场景失败（2.087s）；投递前取消仍排队，另两个取消后仍等待 UI，三者随后均写出状态 JSON。正常空状态通过。

改后：

```powershell
go test ./internal/workbench -run '^TestRemote(StateRequestCancellation|UIContextCancellation|UIHandoff|HTTPTranscriptMatchesFullHistory|HTTPTranscriptRejectsUnauthorized|SessionReading|SessionActions|AgentsListFilesAndPlugins|BackendReadsPresetsOffUI|CompactCommand|CompactCommandRefusals|OtherSlashCommandsReachPi|BusyCommandDelivery)$' -count=1 -v -timeout=30s
```

[定向回归原始记录](remote-state-cancel-validation.txt)：13 项顶层测试全部 PASS（16.675s），其中两个新增测试共九场景。涵盖正常状态响应、取消与截止、已入场交接、旧三秒边界、HTTP 正文输出及鉴权拒绝、历史读取、会话动作、列表和命令交付／拒绝。仅编译并运行受影响 workbench 目标；格式与差异检查通过。

## 尚未验收

这是状态读取的取消正确性修复，不是业务失败率、端到端耗时或整体资源的倍率证据。其他入口仍通过后台上下文使用 `withUI`；正文还涉及图外文件读取、缓存与后续投递，本轮尚未贯穿。已经入场的回调若卡住，取消仍需等待完成；没有强行中断 UI、释放仍被使用的捕获结果或推断写操作未执行。

未运行 race detector、真实 UI 负载、同刻取消压力测试、跨网／断网、全仓构建或此前未恢复的 TCP／TLS 扩展门禁。后续优先单独核对正文请求取消与图外读取、缓存发布的所有权。四项总体目标仍未验收。
