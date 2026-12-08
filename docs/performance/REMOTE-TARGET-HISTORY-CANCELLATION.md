# 远程 target 历史：请求取消贯穿子进程读取

## 范围

第 51 轮；改前本地提交 `03db5cc97`，2026-12-08，Windows amd64、Go 1.27.4、NSGo v0.5.0。只处理 `/api/session/{id}` 图外 target 历史读取的上下文，不改协议、配置、依赖、路径保护、32MiB 文件上限或共享文件缓存。

原路径调用 `targetHistoryMessages`，其内部从后台上下文创建 12 秒预算，丢弃了 HTTP 请求取消。现在正文调用 `targetSessionHistoryContext`，命令的 12 秒上限受调用方更早截止约束，`workspaceCommand` 的 `exec.CommandContext` 接收该上下文。启动、读取与等待失败时保留 `context.Canceled`／`context.DeadlineExceeded`；解析行及交出结果前也检查取消，失败不交出部分历史。原 `targetSessionHistory` 保留后台上下文包装，桌面加载、刷新与删除后的重载调用方沿用原行为。

## 可复现验证

测试复制本次测试二进制到自有临时 PATH，作为固定 `history-fixture` 主机的 SSH 替身；核对 `exec.LookPath`，子进程严格识别夹具环境和参数，不发起外部连接。子进程输出一条真实 JSONL 后创建 ready 标记并保持 stdout 打开；父进程见标记后取消或等待真实两秒父截止。测试只在失败诊断时创建 release 标记，不能用先关闭对端掩盖取消失效；八秒为子进程兜底诊断上限。

HTTP 场景使用真实认证、路由、target 命令构造、`exec.Cmd`、文件解析与正文投影，复用独立 NSGo 图和受控 Post 队列；图操作及释放在创建它的测试 goroutine。直接读取场景验证标准上下文错误与空输出。

| 场景 | 检查 |
| --- | --- |
| HTTP 正常 | 一条完整正文，无错误 |
| HTTP 缺失／失败 | 41 缺失保持空历史，43 失败保持读取错误 |
| HTTP 取消／父截止 | 子进程阻塞输出时取消，handler 在释放夹具前返回；不写响应或加载会话 |
| 直接读取已取消 | 不启动命令，返回 `context.Canceled`，无消息或视图 |
| 直接读取取消／父截止 | `errors.Is` 匹配调用方错误，返回空历史；无需对端主动关闭 |

改前：

```powershell
go test ./internal/workbench -run '^TestRemoteTargetHistoryRequestCancellation$' -count=1 -v -timeout=25s
```

[改前原始记录](remote-target-history-cancel-before.txt)：五个 HTTP 场景中正常、缺失和失败通过，取消与父截止失败（5.665s），均报 `canceled request left target history command running`，必须创建 release 标记才能收尾。

改后：

```powershell
go test ./internal/workbench -run '^Test(Remote(TargetHistoryRequestCancellation|TranscriptRequestCancellation|TranscriptNativePublicationCancellation|StateRequestCancellation|UIContextCancellation|UIHandoff|HTTPTranscriptMatchesFullHistory|HTTPTranscriptRejectsUnauthorized|SessionActivityLinksAndTaskCompletion|SessionReading|SessionActions|AgentsListFilesAndPlugins|BackendReadsPresetsOffUI|CompactCommand|CompactCommandRefusals|OtherSlashCommandsReachPi|BusyCommandDelivery)|TargetHistoryContextCancellation|TargetSessionPathsAcceptNewAndLegacyRoots|TargetSessionGuardKeepsHomeBoundary)$' -count=1 -v -timeout=40s
```

[定向原始记录](remote-target-history-cancel-validation.txt)：20 项顶层测试 PASS（23.434s），包含新增八场景、target 新旧路径与 HOME 边界、前轮正文／状态／UI 取消交接及分页、live、鉴权、会话动作与命令。只编译受影响 workbench 目标。

## 限制

这是本机真实子进程回归，未连接 SSH 主机或 WSL，不能证明远端后代进程已终止，也没有覆盖后代继承 stdout 的场景。命令工厂的 SSH／WSL 分支共用上下文，但 WSL 生命周期与实际网络仍需单独验收。两秒是真实测试父截止，生产 12 秒上限不变；未实际等待完整 12 秒上限。

本地／native 文件读取和共享缓存填充仍不能在执行中随请求中断。行解析只在行间检查取消，单行解析、已经入场的 UI 回调与检查后的 JSON 写入不能原子撤回。未运行 race detector、同刻压力、真实窗口／跨网或此前未恢复的 TCP／TLS 门禁，不声称新的 I/O、CPU、内存或总体可靠性倍率收益；四项总体目标仍未验收。
