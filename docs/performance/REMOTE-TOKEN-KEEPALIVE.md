# 持久 HTTP 连接的令牌撤权回归

日期：2026-12-08。基线：`8a40a8313`；Windows amd64、Go 1.27.4、NSGo v0.5.0。保留工作区已有的编排及文档并行改动。

## 当前边界

计划 §16.2 要求未来事件订阅在权限撤销后关闭旧流、处理已排队事件。本轮核对现有入口：`remoteHost.handler` 注册有限 HTTP 请求，没有 SSE／事件订阅路由；中继 `relayOnce` 在 WebSocket 内建立 TLS，再以相同的 `h.handler()` 服务 HTTP。持久隧道存在，但 API 的令牌授权发生在每个请求入口，不是连接建立时授权一次。

因此本轮先补当前持久连接的逐请求授权回归，未新增事件协议或修改生产实现。已通过入口授权、正在处理或写出中的响应不会因为本测试而被证明可主动撤销；未来长流关闭、排队事件丢弃及权限缩减仍是独立未完成项。

## 测试方法

新增 `internal/workbench/remote_token_keepalive_test.go`，用一个 `net.Pipe` 对和真实 `http.Server.Serve`、生产 `remoteHost.handler()` 连续处理 HTTP/1.1 请求。客户端用标准 `Request.Write`／`ReadResponse` 收发并消费正文，不替换授权函数或响应。每个测试只提供一条连接，核对恰好一次 Accept、响应保持连接、JSON 内容、状态码及替换令牌头。

| 场景 | 同一连接上的五次请求 |
| --- | --- |
| 手动设置令牌 | 原当前令牌 200；原宽限令牌 200 并获得当前令牌头；调用实际 `setToken` 后，两种旧令牌均 401 且没有替换头；新令牌 200 |
| 自动轮换宽限边界 | 旧令牌在窗口内及到期前 1 ms 均 200 并获得当前令牌头；恰好到期时 401 且没有替换头；当前令牌 200；未知令牌 401 |

手动设置复用现有 NSGo 编辑器宿主，在图所属线程调用 `setToken`，使用测试目录保存配置。宽限测试复用无监听器令牌宿主，预置轮换后的令牌状态并推进手动时钟，不等待真实 24 小时，也不在这个新测试中运行自动轮换定时器；既有自动轮换测试在关联批次保留。每次 I/O 有五秒诊断截止，清理关闭自有连接与服务器并等待 Serve 返回，无固定 Sleep 或真实外网。

```powershell
go test ./internal/workbench -run '^TestRemoteToken(ManualRevocationOnKeepAlive|GraceExpiryOnKeepAlive)$' -count=1 -v -timeout=20s
```

[首次记录](remote-token-keepalive-validation.txt) PASS（0.118s），新增两项、十次响应断言全部通过。

```powershell
go test ./internal/workbench -run '^TestRemoteToken' -count=1 -v -timeout=30s
```

[关联记录](remote-token-keepalive-combined-validation.txt) PASS（1.035s），14 项顶层测试：新增两项与既有自动轮换、令牌门禁、配置默认值、手动设置、编辑器及保存／重开回归通过。没有为通过测试修改生产代码；只编译和测试 workbench 目标包，没有全仓构建。

## 验收限制

本轮证明同一内存 HTTP/1.1 连接不会绕过后续请求的令牌检查，不覆盖真实 TCP／TLS／WebSocket 中继传输、切网、已入站请求的取消或业务操作撤回。没有建立事件订阅，也没有证明长流撤权或权限缩减；不能用这里的 401 代替未来流关闭及事件队列清理门禁。此前 TCP 扩展门禁未重跑，四项总体性能／内存／可靠性／测试效率目标仍未验收。

进度同步到性能计划 §16.38。无用户可见行为变化；`docs/ROADMAP.md` 已有并行修改，本轮未混入修改，其对应条目仍待后续同步。
