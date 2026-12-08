# T-01：写提交场景限流并行

2026-12-08，Windows amd64、Go 1.27.4、PowerShell 7.6.10、NSGo 0.5.0、i5-12400（12 个逻辑处理器）。两组测量记录的 HEAD 均为 `922e61fb7`；改后包含尚未提交的五行测试调度改动。当前工作区与远端历史不同，测量按原始记录保留实际 HEAD。系统负载未隔离，GC、GOMAXPROCS 和 Go 测试并发配额均使用默认值。

## 改动与覆盖映射

仅让 `TestRemoteWriteSubmissionStagesDoNotReplay` 的七个子测试启用 `t.Parallel()`，私有 channel 提供两个名额。取得名额后才创建上下文；最先注册的 cleanup 最后释放名额，覆盖各场景 HTTP server、连接及日志清理。客户端、Transport、真实内存 HTTP server、连接、原子计数器及输入输出均属于各自场景，没有 UI 图、进程设置或共享可变 fixture。

| 原场景 | 保留的故障边界与断言 |
| --- | --- |
| complete | 真实 HTTP POST 完整接收并返回模拟成功，单次拨号与请求，输出为 applied。 |
| dial-recover | 第一次类型化拨号失败，保留真实 300ms 等待；第二次接收完整正文并成功。 |
| dial-persistent | 两次类型化拨号失败，保留真实 300ms 等待，处理器零接收，失败输出不变。 |
| upload-close | 处理器读入 32 字节后断开；实际写入仅正文的一部分，单次拨号／请求，不重放。 |
| accepted-close | 处理器完整接收后断开，未返回响应头，单次拨号／请求，失败输出不变。 |
| accepted-cancel | 完整接收后主动取消，保留取消原因，单次拨号／请求，失败输出不变。 |
| accepted-deadline | 完整接收后等待真实 1 秒请求截止，保留截止原因，单次拨号／请求，失败输出不变。 |

请求方法、路径、认证头、Content-Type、正文完整性及计数断言均未改变。accepted 仅表示测试处理器完整接收，不能证明实际业务执行结果；成功响应也是模拟业务结果。生产代码、其他测试组、测试名称、等待和错误断言均保持原样。

## 同范围测量

沿用未修改的[分阶段脚本](client-test-timing.ps1)，改前、改后各预定三个串行样本：

```powershell
pwsh -NoProfile -File ./docs/performance/client-test-timing.ps1 -Samples 3 -OutputPath ./docs/performance/client-test-submission-before.json
pwsh -NoProfile -File ./docs/performance/client-test-timing.ps1 -Samples 3 -OutputPath ./docs/performance/client-test-submission-after.json
```

[改前原始记录](client-test-submission-before.json)和[改后原始记录](client-test-submission-after.json)保留完整参数、输出、退出码、二进制哈希和清理结果。六次均九项顶层测试／47 场景 PASS；逐行解析 PASS 记录，确认 46 个子测试完整名称集合相同，并保留独立取消测试。编译和执行退出码均为 0，未触发探针超限，六个自有临时目录全部清理。首次辅助解析器的正则未匹配到 PASS 行，修正为逐行解析后完成核对，未因此重跑测试。

| 阶段 | 样本 1 ms | 样本 2 ms | 样本 3 ms | 中位数 ms |
| --- | ---: | ---: | ---: | ---: |
| 改前编译 | 2077.383 | 2069.238 | 2038.332 | 2069.238 |
| 改后编译 | 4543.117 | 2264.548 | 2153.663 | 2264.548 |
| 改前执行 | 8153.022 | 8039.692 | 8142.427 | 8142.427 |
| 改后执行 | 7465.896 | 7443.289 | 7535.868 | 7465.896 |

固定范围执行中位数减少约 0.677 秒，即 8.3%。真实等待最多两路重叠，调度顺序不保证固定批次。编译没有提速；首次改后编译为 4.543 秒。准备与清理数据保留在 JSON，沿用现有构建缓存并禁用测试结果缓存。改前 SHA256 为 `2b378ecaa97e6c24b142276122a073b18b1c1409190645a7658f757fecca8d35`，改后为 `007c7ea201a387b5648bba40313380291480f4a1f58c3b32817bd920718b8273`，各组三次一致。

## 串行兼容与边界

```powershell
go test ./internal/client -run '^TestRemoteWriteSubmissionStagesDoNotReplay$' -parallel=1 -count=1 -v -timeout=10s
```

[串行完整记录](client-test-submission-serial-validation.txt)七个场景全 PASS（1.665s），保留两次真实 300ms 等待和一次真实 1 秒截止，无调度死锁。并行父测试的 `0.00s` 不代表本组零成本；收益采用整个固定范围执行进程计时，不能累加子测试时间。

本轮未测 CPU、峰值内存、伴随软件干扰、冷构建、完整套件、其他平台或 CI。先后各三个样本没有随机交错或置信区间，不外推总体 100 倍测试效率目标，不将各轮局部倍率相乘。原 TCP／TLS 扩展门禁未重跑，四项目标仍未验收。
