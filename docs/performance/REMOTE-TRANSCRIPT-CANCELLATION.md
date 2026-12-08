# 远程正文：请求取消与延迟 native 历史发布

## 范围

第 50 轮；改前本地提交 `6e831deaa`，2026-12-08，Windows amd64、Go 1.27.4、NSGo v0.5.0。仅修改正文请求的上下文交接与 native 投影发布边界，不改线协议、依赖、配置、客户端重试或共享文件缓存所有权。

`/api/session/{id}` 现在通过 `remoteTranscriptContext` 将请求上下文传入既有 `withUIContext`：取消后尚未入场的读取不执行业务闭包；已入场回调仍完成后交接，取消结果不继续用于正文。文件读取返回后、正文投影返回及 HTTP 写响应前检查取消。原 `remoteTranscript` 以后台上下文调用新入口，保留直接调用方原行为。

native 历史读取成功后的延迟 UI 发布，在实际发布前检查请求上下文，同时保留会话身份、删除、加载和已有正文的原保护条件。请求已取消时不再把该投影写回会话；已完成响应不能撤回，HTTP handler 返回后请求上下文也可能取消，因此延迟发布可能被跳过，后续轮询仍能重新读取。

## 可复现验证

独立 NSGo 图、受控 Post 队列，图创建、驱动与释放均在测试 goroutine。真实认证、路由、JSON writer 加 `httptest`，无 TCP、真实窗口或网络替身。测试串行隔离并恢复文件缓存指针。

- 已加载／未加载各四场景：正常、投递前取消、排队取消、真实 100ms 父截止。正常均返回同一条正文；取消均不写 JSON，不捕获正文快照、不填充文件缓存。
- native 两场景：实际 Claude 格式临时文件经生产读取与转换，响应完成后再驱动延迟发布。有效上下文正常发布；取消后保持会话未加载且正文为空。
- 一秒／五秒仅为诊断上限，生产三秒排队预算不变；原三秒过期、四秒运行中交接及运行中取消回归保留。

改前：

```powershell
go test ./internal/workbench -run '^TestRemoteTranscript(RequestCancellation|NativePublicationCancellation)$' -count=1 -v -timeout=25s
```

[改前原始记录](remote-transcript-cancel-before.txt)：十场景中七个失败（4.118s），六个取消请求仍排队／等待并写成功正文、捕获或缓存历史；取消后的 native 延迟发布仍写入会话。三个正常场景通过。

改后：

```powershell
go test ./internal/workbench -run '^TestRemote(TranscriptRequestCancellation|TranscriptNativePublicationCancellation|StateRequestCancellation|UIContextCancellation|UIHandoff|HTTPTranscriptMatchesFullHistory|HTTPTranscriptRejectsUnauthorized|SessionActivityLinksAndTaskCompletion|SessionReading|SessionActions|AgentsListFilesAndPlugins|BackendReadsPresetsOffUI|CompactCommand|CompactCommandRefusals|OtherSlashCommandsReachPi|BusyCommandDelivery)$' -count=1 -v -timeout=30s
```

[定向原始记录](remote-transcript-cancel-validation.txt)：16 项顶层测试全部 PASS（17.398s），包含十个新增场景、正文完整输出／分页／live／鉴权、关联任务活动、状态取消、UI 交接及会话动作和命令。仅编译受影响 workbench 目标；格式与差异检查通过。

## 限制与后续

取消检查不是原子撤回：检查之后的投影或 JSON 写入仍可能与取消交错。已经入场的 UI 工作、正在进行的本地／native 文件读取和远程 target 命令本轮不能强制中断；本地共享文件缓存仍可能在读取中取消后填充。检查发生在读取返回边界，未测量读取中取消，也不声称节省相应 I/O、CPU 或内存。

未运行 race detector、同刻压力、真实 UI／跨网、全仓构建或此前未恢复的 TCP／TLS 门禁。下一步应核对图外读取的上下文及共享缓存发布所有权；其他远程入口仍有后台上下文路径。四项总体目标仍未验收。
