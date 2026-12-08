# T-01：写重试截止场景限流并行

2026-12-08，Windows amd64、Go 1.27.4、PowerShell 7.6.10、NSGo 0.5.0、i5-12400（12 个逻辑处理器）。改前记录的 HEAD 为 `ddfeab779`，改后为 `6e616c6d4`：期间另一任务提交了六个 workbench／编排文档文件，未改 client 目标。本轮只有 `remote_write_deadline_test.go` 的五行调度改动。当前工作区与远端存在不同提交历史，但相关客户端文件在测量前一致；报告按原始记录保留实际提交信息。系统负载未隔离，使用默认 GC、GOMAXPROCS 和 Go 测试并发配额。

## 改动与覆盖映射

`TestRemoteWriteRetrySharesDeadline` 的五个子测试启用 `t.Parallel()`，私有 channel 提供两个执行名额；取得名额后才创建父上下文，请求截止不会在排队时提前消耗。名额在最先注册的 cleanup 中最后释放，各场景的 `defer cancel()` 先执行。每个场景独占客户端、Transport 回调、请求体、输出和截止时间切片，没有共享可变 fixture、UI 图或进程设置。

| 原场景 | 保留的故障边界与断言 |
| --- | --- |
| budget expires during retry wait | 真实 100ms 请求预算在原 300ms 重试等待期间耗尽，仅一次尝试，输出为空。 |
| budget expires in first attempt | Transport 等待实际请求上下文耗尽，保留截止错误，仅一次尝试。 |
| retry keeps original deadline | 保留实际 300ms 重试等待，两次绝对截止相同，成功输出不变。 |
| parent expires during retry wait | 真实 100ms 父截止耗尽，保留错误、单次尝试及空输出。 |
| shorter parent caps both attempts | 保留实际 300ms 等待，两次截止均等于较短父截止，成功输出不变。 |

原 Transport 替身继续模拟类型化拨号失败并检查请求正文与认证头；它不是 TCP 或真实 HTTP server 集成。只改变独立场景的调度，没有引入虚拟时钟、缩短等待或改变生产代码、测试名称、输入、错误原因及断言。其他测试组调度保持原样。

## 同范围测量

沿用未修改的[分阶段脚本](client-test-timing.ps1)，改前、改后各预定三个串行样本：

```powershell
pwsh -NoProfile -File ./docs/performance/client-test-timing.ps1 -Samples 3 -OutputPath ./docs/performance/client-test-write-deadline-before.json
pwsh -NoProfile -File ./docs/performance/client-test-timing.ps1 -Samples 3 -OutputPath ./docs/performance/client-test-write-deadline-after.json
```

[改前原始记录](client-test-write-deadline-before.json)和[改后原始记录](client-test-write-deadline-after.json)保留全部参数、输出、退出码、二进制哈希和清理结果。六次均九项顶层测试／47 场景 PASS，程序核对 46 个子测试完整名称集合一致，并保留一个独立取消测试；编译与执行退出码均为 0，六个自有临时目录全部清理，未触发探针超限。

| 阶段 | 样本 1 ms | 样本 2 ms | 样本 3 ms | 中位数 ms |
| --- | ---: | ---: | ---: | ---: |
| 改前编译 | 2040.947 | 2123.950 | 2095.516 | 2095.516 |
| 改后编译 | 4575.987 | 2095.098 | 2074.318 | 2095.098 |
| 改前执行 | 8486.325 | 8464.057 | 8471.798 | 8471.798 |
| 改后执行 | 8155.601 | 8030.958 | 8045.430 | 8045.430 |

固定范围执行中位数减少约 0.426 秒，即 5.0%（约 1.05 倍），符合将五段真实等待最多两路重叠的机制。调度顺序会影响本组墙钟时间，两个名额不保证固定批次。首次改后编译较慢；编译没有可主张的提速。准备与清理原始数据保留在 JSON，测试结果缓存禁用，计时边界与此前一致。

改前二进制 SHA256 为 `43134f51ccee3e745120b023bf01f6ee41ed6ea93d8fd114447cee58b1913ea9`，改后为 `2b378ecaa97e6c24b142276122a073b18b1c1409190645a7658f757fecca8d35`，各组三次一致。并行子测试暂停父测试计时，改后顶层 PASS 行 `0.00s` 不代表本组零成本；收益采用整个固定范围的执行进程计时，不能累加子测试时间。

## 串行兼容与边界

```powershell
go test ./internal/client -run '^TestRemoteWriteRetrySharesDeadline$' -parallel=1 -count=1 -v -timeout=10s
```

[串行完整记录](client-test-write-deadline-serial-validation.txt)五个场景全 PASS（0.965s），保留三次真实 100ms 截止与两次真实 300ms 等待，无调度死锁。初次调度改动后也做过一次相同命令并通过；随后只修改注释，最终记录及三次改后固定回归针对当前源码，未发生测试失败或重跑直至通过。

本轮未测 CPU、峰值内存、伴随软件干扰、冷构建、完整套件、其他平台或 CI；先后各三个样本没有随机交错或置信区间，期间存在并行开发，不外推总体 100 倍测试效率目标，也不将不同轮次的倍率相乘。原 TCP／TLS 扩展门禁本轮未重跑，四项目标均未验收。
