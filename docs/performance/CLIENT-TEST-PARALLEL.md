# T-01：隔离的内存 HTTP 正文回归限流并行

2026-12-08，Windows amd64、Go 1.27.4、PowerShell 7.6.10、NSGo 0.5.0、i5-12400（12 个逻辑处理器）。测量提交为 `92850661a`，改后包含本轮两个测试文件的调度改动。并行任务在测量前提交了编排功能；本轮未改其文件。系统负载未隔离，保留默认 GC、GOMAXPROCS 和 Go 测试并发配额。

## 改动与覆盖映射

仅 `TestRemoteReadPipeResponseMustFinish` 启用子测试 `t.Parallel()`，共享辅助函数通过布尔参数区分，原 TCP 入口传 `false` 继续串行。组内容量为 2 的私有 channel 限制同时执行的场景；先经过 Go 并行调度及名额等待，再创建场景上下文，排队不会消耗原有时限。名额在最先注册的 cleanup 中释放，按后进先出顺序晚于该场景的 HTTP server、transport 和 trace 清理。

| 原场景 | 本轮对应场景与断言 |
| --- | --- |
| complete × decode=false/true | 名称、输入、正常返回与输出检查保持原样。 |
| truncated × decode=false/true | 真实 HTTP Content-Length 截断及 `io.ErrUnexpectedEOF` 检查保持原样。 |
| cancel × decode=false/true | 响应头回调后取消、原错误原因与失败输出不变检查保持原样。 |
| parent-deadline × decode=false/true | 两个真实 1 秒父截止保持原样。 |
| client-deadline × decode=false/true | 两个真实 1 秒客户端超时保持原样。 |

十个场景仍逐个检查实际处理器只收到一次请求、响应头已到达、令牌轮换及输出隔离。每个场景独占客户端、token 回调、HTTP server、net.Pipe、transport、上下文、计数器及 trace 缓冲。没有 UI 图、共享可变 fixture 或进程设置；包级 TestMain 的 locale 设置在运行测试前完成。未并行整个 client 包、TCP 用例、NSGo 图或构建命令，未改生产代码、重试策略、实际时限、断言或用例清单。Go `-parallel=1` 仍可将本组串行执行。

## 同范围测量

沿用 [分阶段脚本](client-test-timing.ps1)，改前与改后各预定三个串行样本：

```powershell
pwsh -NoProfile -File ./docs/performance/client-test-timing.ps1 -Samples 3 -OutputPath ./docs/performance/client-test-parallel-before.json
pwsh -NoProfile -File ./docs/performance/client-test-timing.ps1 -Samples 3 -OutputPath ./docs/performance/client-test-parallel-after.json
```

[改前原始记录](client-test-parallel-before.json)及[改后原始记录](client-test-parallel-after.json)包含每次参数、输出、退出码、哈希与清理结果。六次均九项顶层测试／47 场景 PASS：46 个子测试和一个独立取消测试，程序核对六次通过的子测试完整名称集合一致；编译及执行退出码均为 0，未触发探针超限，六个自有目录均已清理。

| 阶段 | 样本 1 ms | 样本 2 ms | 样本 3 ms | 中位数 ms |
| --- | ---: | ---: | ---: | ---: |
| 改前编译 | 2091.537 | 2151.725 | 2072.681 | 2091.537 |
| 改后编译 | 4559.182 | 2152.652 | 2132.042 | 2152.652 |
| 改前执行 | 11458.543 | 11444.542 | 11462.038 | 11458.543 |
| 改后执行 | 9432.707 | 9450.039 | 9433.384 | 9433.384 |

执行中位数减少 2.025 秒，约 17.7%（约 1.21 倍），符合将四个真实 1 秒截止重叠为最多两个执行的机制。编译未提速；首次改后编译较慢，不能将编译缓存状态变化算作运行收益。准备／清理原始数据仍保留在 JSON，计时边界与上一轮一致；没有测试结果缓存。

改前二进制 SHA256 为 `5d3933d3499e6549ada81eb72114a8547bc46109772d9a39f70f7617775127ed`，改后为 `2100711c8c1c4e01225a56dafc640e6f41dcf54ca16e1219282feaa8c8d53cff`，各组三个一致。并行子测试会暂停父测试计时，改后该顶层 PASS 行为 `0.00s`，不代表本组零成本；不能与原先串行顶层 `4.00s` 直接相比，也不能累加子测试时间作为墙钟时间。本轮收益使用整个固定范围的执行进程时间。

## 串行兼容与保留的失败

额外执行一次：

```powershell
go test ./internal/client -run '^TestRemoteRead(Pipe)?ResponseMustFinish$' -parallel=1 -count=1 -v -timeout=20s
```

[完整记录](client-test-parallel-serial-validation.txt)中，内存 HTTP 十个场景全部 PASS，无调度死锁；原 TCP 十个场景中两个 FAIL，整个命令 FAIL（9.116s），没有重跑直至通过。`complete/decode=true` 的 trace 为 ConnectStart 后约 1.014 秒拨号失败，未获连接且处理器计数为 0；`client-deadline/decode=true` 在等待响应头时超时，处理器计数同为 0。失败断言均为 `response headers=false requests=0, want true and 1`，属于尚未解决的本机建连门禁，不能被内存 HTTP 成功覆盖或宣称恢复验收。

## 边界

仅两个并发场景使真实等待重叠，不缩短任何真实截止；未测 CPU、峰值内存、伴随软件卡顿、冷构建、完整套件、其他平台或 CI。三个先后样本没有随机交错与置信区间，不将局部约 17.7% 降幅外推到全套测试或总体 100 倍目标。原 TCP／TLS 扩展门禁仍未恢复，四项目标均未验收。
