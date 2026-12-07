# B-01：已加载会话的进程内 HTTP 请求基线

实施日期：2026-12-08；代码基线 `653fbb542`。本轮只补实际服务处理路径的测量与等价校验，未修改生产逻辑，不据此计算相对历史版本的加速倍率。

## 路径与输入

`remoteHTTPFixture` 复用 UI 图测试设施，调用 `remoteHost.handler().ServeHTTP`，经过生产令牌鉴权、路由、`remoteTranscript`、`withUI` 的跨 goroutine 投递、任务/正文投影和 `writeRemoteJSON`。使用 `httptest` 请求及响应记录器，不开启监听器、不访问外部网络。UI 图始终由创建它的测试 goroutine 执行。

稀疏 v1 固定输入取 500 / 5,000 / 50,000 turn，包含页外任务；dense-v1 已完成任务输入取 500 / 5,000 turn，每轮一项任务。沿用既有 fixture 函数和锁定哈希，不改输入内容。每组分别请求最新页，以及 `before=count-20` 的前一页，返回预算仍由生产函数决定。

同一二进制内测三种状态，首个请求在计时前完成并核对：

- `unchanged`：预热后直接请求，复用历史任务输入。
- `tail-write`：每次请求前以 `UpdateTurn` 对尾轮作同值写入，测写入通知、按需尾轮捕获与请求；不含 Pi / ACP 事件解码。
- `full-write`：每次请求前 `Set` 同一历史切片，使历史投影完整失效，再请求；不含磁盘读取，不能当作应用冷启动。

每次请求的构建、响应记录器、工作 goroutine、测试 UI 消息泵及其超时计时器均包含在 ns/op、B/op 和 allocs/op 中。服务只有一个会话、无父子会话、无其他 UI 工作；不模拟排队压力、并发访问、TLS、TCP、手机网络或客户端渲染。各组最终响应字节数另以 `response-B` 记录，不能将 B/op 分配量视为进程驻留内存。

## 正确性验证

`TestRemoteHTTPTranscriptMatchesFullHistory` 用含图片、页外任务、通知和 live 工具的既有 rich fixture，覆盖运行/空闲、最新/较早页、首次/重复请求、尾轮修改与历史任务修改。响应 JSON 与独立全历史正文/任务投影序列化结果逐字节比较，并核对响应状态、内容类型和禁止缓存头。`TestRemoteHTTPTranscriptRejectsUnauthorized` 覆盖缺失及错误令牌，断言不会捕获历史投影或泄漏任务正文，再验证有效令牌能够读取。

11 项顶层定向测试通过（0.655 s），包括既有读取 fixture 的直接调用方、真实处理函数等价校验、缓存失效/追加与五个锁定 fixture 哈希；[原始输出](remote-http-validation.txt)。未执行全仓构建或测试。

```text
go test ./internal/workbench -run '^(TestRemoteHTTPTranscript(MatchesFullHistory|RejectsUnauthorized)|TestRemoteTranscript(LoadedPageMatchesFullHistory|RefreshInvalidation)|TestSessionTurns(TargetedUpdate|CoalescesTargetedUpdates|AppendProjection)|TestRemotePerformanceFixture|TestDenseDelegationFixture|TestRemoteAgentsListFilesAndPlugins|TestRemoteBackendReadsPresetsOffUI)$' -count=1 -v -timeout=30s
```

## 测量

Windows amd64、Go 1.27.4、NSGo v0.5.0、i5-12400、12 个逻辑处理器、默认 GC。执行期间并行提交 `a8931255a` 未修改本轮涉及的路由、投影、会话或基准路径。每组 3 个 100 ms 顺序短样本，未隔离并行开发、电源、温度或 GPU；仅报告样本中位数，不提供请求 p95 或置信区间。各组采用相同工作区实现，没有旧版本 HTTP 基线，不能把状态差异解释为本轮代码优化收益，也不能与历史微基准倍率相乘。

```text
go test ./internal/workbench -run '^$' -bench '^BenchmarkRemoteTranscriptHTTP$' -benchmem -benchtime=100ms -count=3 -timeout=30s
```

[原始样本](remote-http-benchmark.txt)完整通过（21.469 s），30 组各 3 个样本，未筛样或追加重测。下表各三联数依次为 unchanged / tail-write / full-write，各列独立取中位数。

| 输入 | turn 数 | 页 | ms/op（三状态） | B/op（三状态） | allocs/op（三状态） | 响应字节 |
| --- | ---: | --- | --- | --- | --- | ---: |
| sparse-v1 | 500 | latest | 0.109 / 0.113 / 0.145 | 133759 / 135285 / 137096 | 172 / 177 / 179 | 33556 |
| sparse-v1 | 500 | older | 0.128 / 0.114 / 0.136 | 133294 / 137312 / 138391 | 173 / 178 / 180 | 33556 |
| sparse-v1 | 5000 | latest | 0.116 / 0.112 / 0.423 | 130768 / 133089 / 132409 | 171 / 176 / 178 | 33637 |
| sparse-v1 | 5000 | older | 0.122 / 0.124 / 0.445 | 130738 / 132595 / 132271 | 172 / 177 / 179 | 33637 |
| sparse-v1 | 50000 | latest | 0.122 / 0.119 / 4.206 | 127792 / 129215 / 139596 | 171 / 176 / 180 | 33718 |
| sparse-v1 | 50000 | older | 0.121 / 0.111 / 4.187 | 127454 / 129278 / 137681 | 172 / 177 / 180 | 33718 |
| dense-v1 | 500 | latest | 0.483 / 0.555 / 0.769 | 508827 / 734159 / 1275360 | 684 / 692 / 1716 | 68412 |
| dense-v1 | 500 | older | 0.492 / 0.584 / 0.749 | 513181 / 734709 / 1272818 | 686 / 694 / 1717 | 68412 |
| dense-v1 | 5000 | latest | 3.221 / 3.895 / 6.768 | 3553803 / 5837017 / 15970312 | 5221 / 5232 / 15308 | 432433 |
| dense-v1 | 5000 | older | 4.068 / 5.607 / 9.216 | 3456881 / 5806287 / 15598675 | 5221 / 5232 / 15303 | 432433 |

五万轮稀疏输入的最新页，热请求约 0.122 ms，尾轮同值写入后约 0.119 ms，完整失效后约 4.206 ms。短样本不能证明尾轮写入比无写入更快；这组证据说明相同 HTTP 路径的完整失效仍随历史长度增长，不能由此前仅测投影的微基准代替。

五千任务密集输入的最新页，热请求分配约 3.55 MB/op、尾轮写入后约 5.84 MB/op、完整失效后约 15.97 MB/op，响应正文为 432,433 字节。较早页的对应分配约 3.46 / 5.81 / 15.60 MB/op；密集任务仍随每次请求投影及重新捕获产生较大成本，后续应优先定位完整失效捕获与尾轮更新的分配。计时样本波动明显，尤其密集较早页，不用于推出新的端到端加速或阶段耗时之差。

本轮补齐的是进程内服务处理路径基线；真实 UI 负载下的排队、磁盘首次读取、网络传输、客户端渲染及总内存仍未验收。B-01 与四项总目标继续保持未完成状态。
