# 本地 session 历史读取与共享缓存取消

## 范围

第 52 轮；基于本轮改动前的本地版本，Windows amd64、Go 1.27.4、NSGo v0.5.0。仅把远程正文请求上下文贯穿到本地 JSONL 历史读取、尾部解析、手机轮次投影和共享历史缓存发布；保留既有桌面后台入口，不改协议、依赖、配置、缓存所有权或文件格式。

`/api/session/{id}` 的本地默认历史路径现在调用 `readSessionTurnsContext`。读取、缓存命中、尾部每次读取／扫描／回调、分段合并和手机投影前后均检查请求上下文；发布缓存时在缓存锁内再次检查，取消不会替换原有条目、顺序或字节计数。单次阻塞的文件系统 `Read` 仍可能在下一次检查前完成，本轮没有把同步文件读取改成可强制中断的异步 I/O。

## 可复现验证

新增 `internal/workbench/session_history_cancel_test.go`，使用固定 500 轮 fixture 和隔离缓存指针，覆盖：

- 缓存未命中与命中时的已取消读取，均不返回消息／phone 投影，也不改变共享缓存；
- 已过期上下文和缺失文件的错误优先级；
- 完整读取与追加读取相对全量重放的消息、视图和尾部位置一致；
- 同一缓冲区和跨缓冲区的尾部取消，取消后只执行一次解析回调；
- 已取消或已过期的缓存发布不会替换旧条目、顺序或字节计数。

固定定向命令：

```powershell
go test ./internal/workbench -run '^TestSession(HistoryContextCancellation|TailCancellationStopsParsing|HistoryCanceledPublicationPreservesCache)$' -count=1 -v -timeout=20s
```

[定向原始记录](session-history-cancel-validation.txt)：3 个顶层测试及其全部子场景 PASS（0.155s）。

受影响调用方命令：

```powershell
go test ./internal/workbench -run '^Test(SessionHistoryContextCancellation|SessionTailCancellationStopsParsing|SessionHistoryCanceledPublicationPreservesCache|RemoteTranscript(RequestCancellation|NativePublicationCancellation)|RemoteStateRequestCancellation|TargetHistoryContextCancellation|TargetSessionPathsAcceptNewAndLegacyRoots|TargetSessionGuardKeepsHomeBoundary)$' -count=1 -v -timeout=40s
```

[调用方原始记录](session-history-cancel-combined-validation.txt)：本轮历史／尾部测试及正文／状态取消、target 上下文和路径保护回归均 PASS（见原始记录）。初始 fixture 过小触发既有 hash guard 的记录保留在 [初始记录](session-history-cancel-initial-validation.txt)；随后改用 500 轮固定 fixture，未放宽生产校验。

## 限制与后续

本轮只覆盖本地 JSONL 图外读取和共享缓存发布边界。已经开始的单次文件系统读取不能被上下文强制终止；native 图外读取、其他桌面入口的后台读取、正在进行的共享缓存解析以及真实 UI／跨网／TCP／TLS／race／同刻压力仍未验收。取消检查也不能原子撤回已经写出的 HTTP 响应，不声称节省固定 I/O、CPU 或内存，不把局部回归结果外推为四项总体目标。
