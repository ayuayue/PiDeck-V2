# T-06：固定客户端回归的 CPU 与峰值工作集基线

2026-12-08，Windows amd64、Go 1.27.4、PowerShell 7.6.10、NSGo 0.5.0，i5-12400（12 个逻辑处理器），默认 GOMAXPROCS／GC。测量起点 `20014fa55`，仅修改测量脚本；没有改变生产代码、测试调度、真实截止、断言、依赖或 CI。第 45 轮完成采集，第 46 轮核对并交付记录。

## 范围与采集边界

沿用[分阶段计时脚本](client-test-timing.ps1)固定九项／47 场景，编译只针对 `./internal/client`，保留现有 Go 构建缓存，直接运行测试二进制并传入 `-test.count=1`，不使用测试结果缓存。四阶段计时定义仍见[首次基线](CLIENT-TEST-TIMING.md)。

新增显式 `-CollectResources` 开关，目前仅支持 Windows，默认关闭。对探针自己启动的进程立即保留 `SafeProcessHandle`，在进程退出且输出收集结束后读取累计总／用户／内核 CPU 时间，并用 Windows `GetProcessMemoryInfo` 读取进程整个生命周期的峰值工作集。句柄随 `Process.Dispose()` 释放；不按 PID 重开进程，不轮询，也不根据短时间采样估计峰值。实际诊断中，退出后托管 `PeakWorkingSet64` 未返回有效值，而保留句柄的原生查询成功，因而选用原生生命周期计数器。

| 字段／阶段 | 覆盖范围与限制 |
| --- | --- |
| `cpuMs`／`userCpuMs`／`kernelCpuMs` | 启动进程本身累计 CPU 时间，所有线程之和；不是墙钟时间、CPU 占用率或整个进程树成本。 |
| `peakWorkingSetBytes` | 启动进程的峰值驻留工作集；不是私有提交内存、Go 堆分配量或应用总内存。 |
| 编译资源 | 仅 `go test ... -c` 的 **go 主进程**，不含编译器／链接器等子进程，不能用来评估总编译资源成本。 |
| 执行资源 | 直接运行的测试二进制，包括其 TestMain、fixture、实际等待与内部清理；仍不含后代进程。 |
| 探针开销 | 保留句柄计入对应进程墙钟阶段；资源查询、Add-Type、元数据采集、哈希、解析和 JSON 写盘不计入四阶段时间。PowerShell 自身资源未采集。 |

新增 JSON 的 `resourcePolicy` 说明上述口径；每个编译／执行记录的 `resources` 保存计数器，关闭开关时为 `null`。原有输出覆盖保护、失败即停止、探针上限和自有临时目录清理未改变。

## 复跑与验证

输出路径必须尚不存在：

```powershell
pwsh -NoProfile -File ./docs/performance/client-test-timing.ps1 -Samples 3 -CollectResources -OutputPath ./docs/performance/client-test-resources-next.json
pwsh -NoProfile -File ./docs/performance/client-test-timing.ps1 -Samples 1 -OutputPath ./docs/performance/client-test-resources-disabled-next.json
```

[开启采集原始记录](client-test-resources-results.json)保存三个预定串行样本，[默认关闭原始记录](client-test-resources-disabled.json)保存一个兼容性样本。四次编译／执行退出码均为 0、未超限，每次固定九项／47 场景 PASS；46 个子测试完整名称集合与第 44 轮记录一致，另一个独立取消测试保留。四个自有临时目录均核对不存在。

四次二进制 SHA256 相同：`0e7350038f034278c856d3867c13a54c33ed8e320f1e584cf1128b6b18d884e8`。开启时全部 CPU／峰值字段有效，总 CPU 等于用户与内核之和；关闭时 `resourcePolicy=Disabled` 且编译／执行 `resources=null`。PowerShell AST 解析无错误。重复指定已有开启采集的结果路径时，在构建前以 `Output already exists:` 拒绝，结果 SHA256 不变。没有重新运行失败用例直至通过。

## 当前基线

| 开启样本 | 准备 ms | 编译 ms | 执行 ms | 清理 ms | go 主进程 CPU ms | go 主进程峰值 MiB |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 1 | 1.829 | 2078.424 | 6630.437 | 18.664 | 62.500 | 11.680 |
| 2 | 0.571 | 2085.894 | 6251.670 | 17.100 | 31.250 | 11.578 |
| 3 | 0.535 | 2132.063 | 6443.343 | 11.981 | 46.875 | 11.594 |

| 开启样本 | 测试进程总 CPU ms | 用户 CPU ms | 内核 CPU ms | 峰值工作集 bytes | 峰值工作集 MiB |
| --- | ---: | ---: | ---: | ---: | ---: |
| 1 | 156.250 | 93.750 | 62.500 | 39714816 | 37.875 |
| 2 | 109.375 | 46.875 | 62.500 | 39276544 | 37.457 |
| 3 | 218.750 | 62.500 | 156.250 | 39546880 | 37.715 |

默认关闭的单个样本：准备 1.748ms、编译 2127.285ms、执行 6439.815ms、清理 16.099ms；该样本仅验证兼容性，不能与开启样本相减来证明采集开销。开启样本执行中位数 6.443s、测试进程累计 CPU 中位数 156.250ms、峰值工作集中位数 37.715MiB；各列独立取中位数，不相加拼成一个实际样本。

## 结论与未验证项

本轮建立当前版本的进程资源基线，不声称 CPU／内存降低或新的提速收益。三次顺序样本未随机化，系统负载未隔离，无置信区间；CPU 计数分辨率与短进程开销会影响读数。先前限流并行的版本没有同口径资源样本，因此尚不能判断并行是否增加资源成本。

没有测量编译子进程、探针、伴随软件卡顿、完整套件、CI、应用总内存或真实网络；没有验证非 Windows 开关拒绝、资源查询失败与超限进程回收路径。峰值不可跨进程／测试相加当成同时驻留总量。已有 TCP／TLS 扩展门禁未重跑，内存 HTTP PASS 不能恢复其验收。四项总体目标仍未验收；后续需同口径对照及伴随软件干扰测量后再决定并发限额，不扩大本轮采集范围。当前二进制默认与串行调度的后续配对测量见[调度资源对照](CLIENT-TEST-PARALLEL-RESOURCES.md)，不回填为历史实现的资源数据。
