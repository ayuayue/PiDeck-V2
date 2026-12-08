# T-01：GET 重试截止场景限流并行

2026-12-08，Windows amd64、Go 1.27.4、PowerShell 7.6.10、NSGo 0.5.0、i5-12400（12 个逻辑处理器）。两组测量记录的 HEAD 均为 `91944578e`；改后包含尚未提交的五行测试调度改动。工作区与远端历史不同，按原始记录保留实际 HEAD。系统负载未隔离，GC、GOMAXPROCS 和 Go 测试并发配额均为默认值。

## 改动与覆盖映射

仅让 `TestRemoteReadRetrySharesDeadline` 的四个子测试启用 `t.Parallel()`，私有 channel 提供两个名额。取得名额后才创建父上下文；最先注册的 cleanup 最后释放名额，覆盖各场景 HTTP server 和连接清理。每个场景独占客户端、Transport 包装、真实内存 HTTP server、连接、原子计数器、截止时间切片及输入输出，没有 UI 图、进程设置或共享可变 fixture。

| 原场景 | 保留的故障边界与断言 |
| --- | --- |
| retry keeps original twelve-second deadline | 首次真实 HTTP 响应截断，保留真实 300ms 重试等待；两次尝试绝对截止相同，默认截止创建时刻仍落在调用开始与首个 Transport 入口之间。 |
| shorter parent caps both attempts | 真实 300ms 等待，两次截止均等于 2 秒父截止；恢复输出不带首次失败响应字段。 |
| parent expires during retry wait | 真实 100ms 父截止在重试等待期间耗尽，仅一次尝试，保留截止原因和空输出。 |
| parent expires in second response | 第二次真实 HTTP 响应阻塞，真实 500ms 父截止终止读取，两次尝试，保留截止原因和空输出。 |

方法、路径、认证头、处理器接收次数、响应截断和全部输出断言未改变。默认 12 秒仍通过绝对截止检查，不实际等待 12 秒；真实到期由较短父截止覆盖。生产代码、其他测试组、测试名称、输入和等待保持原样。

## 同范围测量

沿用未修改的[分阶段脚本](client-test-timing.ps1)，改前、改后各预定三个串行样本：

```powershell
pwsh -NoProfile -File ./docs/performance/client-test-timing.ps1 -Samples 3 -OutputPath ./docs/performance/client-test-read-deadline-before.json
pwsh -NoProfile -File ./docs/performance/client-test-timing.ps1 -Samples 3 -OutputPath ./docs/performance/client-test-read-deadline-after.json
```

[改前原始记录](client-test-read-deadline-before.json)和[改后原始记录](client-test-read-deadline-after.json)保留完整参数、输出、退出码、二进制哈希和清理结果。六次均九项顶层测试／47 场景 PASS，核对 46 个子测试完整名称集合相同，并保留独立取消测试；编译与执行退出码均为 0，未触发探针超限，六个自有临时目录全部清理。

| 阶段 | 样本 1 ms | 样本 2 ms | 样本 3 ms | 中位数 ms |
| --- | ---: | ---: | ---: | ---: |
| 改前编译 | 2330.674 | 2420.585 | 2056.298 | 2330.674 |
| 改后编译 | 4624.473 | 2165.757 | 2104.402 | 2165.757 |
| 改前执行 | 7457.402 | 7434.592 | 7438.195 | 7438.195 |
| 改后执行 | 7038.487 | 6820.254 | 7018.964 | 7018.964 |

固定范围执行中位数减少约 0.419 秒，即 5.6%。真实等待最多两路重叠，调度顺序不保证固定批次。首次改后编译为 4.624 秒，不主张编译提速。准备与清理原始数据保留在 JSON，沿用现有构建缓存并禁用测试结果缓存。改前 SHA256 为 `007c7ea201a387b5648bba40313380291480f4a1f58c3b32817bd920718b8273`，改后为 `0d97d1b418643554c959f9289cabc742b19157c882ff15e5cf5f423d4f59783c`，各组三次一致。

## 串行兼容与边界

```powershell
go test ./internal/client -run '^TestRemoteReadRetrySharesDeadline$' -parallel=1 -count=1 -v -timeout=10s
```

[串行完整记录](client-test-read-deadline-serial-validation.txt)四个场景全 PASS（1.256s），真实 100ms／500ms 截止及 300ms 重试等待保持原样，无调度死锁。并行父测试的 `0.00s` 不代表本组零成本；收益按整个固定范围执行进程计时，不能累加子测试时间。

本轮未测 CPU、峰值内存、伴随软件干扰、冷构建、完整套件、其他平台或 CI。先后各三个样本没有随机交错或置信区间，不外推总体 100 倍测试效率目标，不将各轮局部倍率相乘。原 TCP／TLS 扩展门禁未重跑，四项目标仍未验收。
