# T-01：阻塞上传真实截止场景限流并行

2026-12-08，Windows amd64、Go 1.27.4、PowerShell 7.6.10、NSGo 0.5.0、i5-12400（12 个逻辑处理器）。基线提交 `982d2041d`；改后仅包含本轮上传测试的调度改动，生产代码未变。系统负载未隔离，保留默认 GC、GOMAXPROCS 和 Go 测试并发配额；并行任务的 workbench 文件不属于本轮改动。

## 改动与覆盖映射

`TestRemoteWriteUploadCancellationDoesNotReplay` 的 `cancel` 场景继续串行；`parent-deadline` 与 `request-deadline` 两个子测试启用 `t.Parallel()`，组内容量为 2 的私有 channel 控制名额。进入名额后才创建上下文，排队不消耗原有时限；最先注册的 cleanup 最后释放名额，覆盖处理器、连接、HTTP server、transport 与 trace 的清理。

三个场景均独占客户端、上下文、内存 HTTP server、net.Pipe、计数器及释放通道。未修改名称、输入、实际截止或断言：

| 场景 | 保留的边界 |
| --- | --- |
| cancel | 处理器读入 32 字节、Hijack 后主动取消，检查 `context.Canceled`。 |
| parent-deadline | 真实 1 秒父截止，检查原错误原因与父上下文耗尽。 |
| request-deadline | 真实 1 秒请求截止，检查原错误原因且父上下文仍有效。 |

每个场景继续检查恰好一次拨号与请求、只消费 32 字节、写入量大于零且不足完整 payload、失败输出不变。对端保持打开，直到 `postWithin` 返回并完成断言才释放，避免将对端关闭误当作取消成功。没有 UI 图、共享可变 fixture、进程设置或新增后台任务；TCP 入口与其他测试调度不变。

## 同范围测量

沿用未修改的[分阶段脚本](client-test-timing.ps1)，改前、改后各预定三个串行样本：

```powershell
pwsh -NoProfile -File ./docs/performance/client-test-timing.ps1 -Samples 3 -OutputPath ./docs/performance/client-test-upload-before.json
pwsh -NoProfile -File ./docs/performance/client-test-timing.ps1 -Samples 3 -OutputPath ./docs/performance/client-test-upload-after.json
```

[改前原始记录](client-test-upload-before.json)与[改后原始记录](client-test-upload-after.json)保留各次参数、完整输出、退出码、哈希及清理结果。六次均九项顶层测试／47 场景 PASS；程序核对 46 个子测试的完整名称集合一致，加上一个独立取消测试，编译与执行退出码均为 0，六个自有临时目录全部清理，未触发探针超限。

| 阶段 | 样本 1 ms | 样本 2 ms | 样本 3 ms | 中位数 ms |
| --- | ---: | ---: | ---: | ---: |
| 改前编译 | 2260.585 | 2176.268 | 2099.577 | 2176.268 |
| 改后编译 | 4622.757 | 2143.309 | 2069.234 | 2143.309 |
| 改前执行 | 9486.276 | 9471.563 | 9460.399 | 9471.563 |
| 改后执行 | 8448.796 | 8455.594 | 8460.770 | 8455.594 |

固定范围执行中位数减少 1.016 秒，约 10.7%（约 1.12 倍），符合两个真实 1 秒截止重叠的机制。准备与清理数据保留在 JSON，计时边界与此前一致，无测试结果缓存。首次改后编译更慢，不能把缓存状态变化算作运行收益；三个先后样本未随机交错，也无置信区间。

改前二进制 SHA256 为 `2100711c8c1c4e01225a56dafc640e6f41dcf54ca16e1219282feaa8c8d53cff`，改后为 `43134f51ccee3e745120b023bf01f6ee41ed6ea93d8fd114447cee58b1913ea9`，各组三次一致。并行子测试暂停父测试计时，改后顶层 PASS 行为 `0.00s`，不代表本组零成本；收益按整个固定范围的执行进程计时，不累加子测试时间。

## 串行兼容与边界

```powershell
go test ./internal/client -run '^TestRemoteWriteUploadCancellationDoesNotReplay$' -parallel=1 -count=1 -v -timeout=15s
```

[完整记录](client-test-upload-serial-validation.txt)中三个场景全 PASS（2.064s），两个真实截止依次执行，无调度死锁；每个场景仍只消费 32 字节、写入 4096 字节、恰好一次拨号与请求，失败输出不变。未在本轮重跑或恢复此前失败的 TCP／TLS 扩展门禁。

本轮只证明固定客户端回归在本机的局部运行耗时下降；未测 CPU、峰值内存、伴随软件卡顿、冷构建、完整套件、其他平台或 CI，不外推总体 100 倍测试效率目标，也不将不同范围、不同轮次的倍率相乘。四项目标均未验收。
