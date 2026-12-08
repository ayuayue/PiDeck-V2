# T-01：GET 正文重试场景限流并行

2026-12-08，Windows amd64、Go 1.27.4、PowerShell 7.6.10、NSGo 0.5.0、i5-12400（12 个逻辑处理器）。改前与改后记录的 HEAD 均为 `2ea63d35f`；改后含未提交的测试调度改动。工作区与远端历史不同，保留实际 HEAD。系统负载未隔离，GC、GOMAXPROCS 和测试并发配额使用默认值。

## 改动与覆盖映射

共享 helper `testRemoteReadResponseRetryIsBounded` 增加并行开关，仅内存 HTTP 入口启用，TCP 入口继续串行。五个子测试各自拥有上下文、客户端、Transport、HTTP server、连接、令牌回调、原子计数器和输出；私有 channel 最多允许两个场景同时运行。先取得名额再创建截止上下文，最先注册的 cleanup 最后释放名额，覆盖 HTTP 清理。没有 UI 图或共享可变 fixture。

| 原场景 | 保留的故障边界与断言 |
| --- | --- |
| recover | 第一次真实 HTTP 正文截断，经真实 300ms 等待重试成功；仅两次接收，恢复输出不带失败响应字段。 |
| persistent | 两次真实 HTTP 正文截断，保留真实 300ms 等待、unexpected EOF 原因、两次接收及空输出。 |
| cancel | 收到响应头后主动取消，保留取消原因、一次接收及空输出。 |
| parent-deadline | 响应头后的令牌回调等待真实 1 秒父截止，保留截止原因、一次接收及空输出。 |
| auth | 401 保留认证错误、一次接收及空输出。 |

所有场景仍检查方法、路径、认证头及响应头令牌轮换，重试使用轮换后的令牌。输入、测试名称、断言、等待和生产代码保持原样。

## 同范围测量

使用未修改的[分阶段脚本](client-test-timing.ps1)，改前、改后各预定三个串行样本：

```powershell
pwsh -NoProfile -File ./docs/performance/client-test-timing.ps1 -Samples 3 -OutputPath ./docs/performance/client-test-read-retry-before.json
pwsh -NoProfile -File ./docs/performance/client-test-timing.ps1 -Samples 3 -OutputPath ./docs/performance/client-test-read-retry-after.json
```

[改前原始记录](client-test-read-retry-before.json)和[改后原始记录](client-test-read-retry-after.json)保留完整参数、输出、退出码、二进制哈希和清理结果。六次均九项顶层测试／47 场景 PASS，46 个子测试完整名称集合一致，并保留独立取消测试；所有编译及执行退出码为 0，未触发探针超限，六个自有临时目录全部清理。

| 阶段 | 样本 1 ms | 样本 2 ms | 样本 3 ms | 中位数 ms |
| --- | ---: | ---: | ---: | ---: |
| 改前编译 | 2073.482 | 2096.017 | 2038.252 | 2073.482 |
| 改后编译 | 4582.295 | 2005.668 | 2088.472 | 2088.472 |
| 改前执行 | 6942.730 | 6960.435 | 7157.730 | 6960.435 |
| 改后执行 | 6718.916 | 6532.079 | 6235.248 | 6532.079 |

固定范围执行中位数减少约 0.428 秒，即 6.2%。调度顺序不保证固定批次。首次改后编译为 4.582 秒，不主张编译提速；准备和清理数据保留于 JSON。沿用构建缓存并禁用测试结果缓存。改前 SHA256 为 `0d97d1b418643554c959f9289cabc742b19157c882ff15e5cf5f423d4f59783c`，改后为 `0e7350038f034278c856d3867c13a54c33ed8e320f1e584cf1128b6b18d884e8`，各组三次一致。

## 串行兼容与边界

```powershell
go test ./internal/client -run '^TestRemoteReadPipeResponseRetryIsBounded$' -parallel=1 -count=1 -v -timeout=10s
```

[串行完整记录](client-test-read-retry-serial-validation.txt)五个场景全 PASS（1.661s），真实 1 秒截止和 300ms 重试等待保持原样，无调度死锁。并行父测试的 `0.00s` 不代表零成本；收益按整个固定范围执行进程计时，不能累加子测试时间。

本轮未测 CPU、峰值内存、伴随软件干扰、冷构建、完整套件、其他平台或 CI。各三个样本未随机交错或计算置信区间，不外推总体 100 倍测试效率，不将各轮局部倍率相乘。原 TCP／TLS 扩展门禁未重跑，四项目标仍未验收。
