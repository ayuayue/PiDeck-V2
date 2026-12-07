# P0/B2：已加载远程分页基线

测量日期：2026-12-08。本轮只建立可复现的热点基线，没有修改生产逻辑，不作为四项目标的验收。

## 输入与范围

- 生产基线：`6d156456f4ef2a6eda44e5cc423457cc2e407bcc`，`main`；候选仅新增测试和本文档，基准实现随本报告同一提交保存。
- 环境：Windows amd64，Go 1.27.4，NSGo v0.5.0，Intel Core i5-12400；Go 基准报告 12 个逻辑处理器，未设置额外并发或系统调度参数。
- 输入：`remotePerformanceFixture` v1，500/5000/50000 turn。每个 turn 含一条中英混合 prompt、thinking、read 工具及输出、assistant 和重复 final；第一个 turn 另有一个已完成的 Agent，检验页外摘要不丢失。无图片、无 Diff、无 live，固定 UTC 时间。原始输出保存三档 SHA-256，测试固定这些哈希。
- 页位置：最新 20 turn、其前 20 turn；所有编号宽度一致，页内内容大小不随总历史增长。fixture 建立和正确性校验不计入基准时间。另用 41 turn 验证短首页、逐页遍历及非法游标。
- 单一进程顺序运行；使用默认 GC，不强制回收、不清系统缓存、不停止其他软件。没有固定伴随负载或测量电源/温度、CPU 配额、整机内存和 GPU；本轮不能验收不干扰其他软件或应用整体内存目标。

测量直接调用生产函数：`cloneTranscriptTurns`、`remoteDelegations`、`remoteMessages`。`pipeline` 将这三步与 `json.Marshal(remotewire.Transcript)` 组合，顺序对应当前已加载 `remoteTranscript` 的数据阶段。该组合是测试辅助函数，生产路径变化时必须同步检查，后续仍需真实 handler 的差分回归。

不包含 UI 排队/图回调、磁盘冷读、鉴权、HTTP、客户端合并或绘制。`B/op` 是操作分配字节，不是进程常驻、峰值或 live heap；`ns/op` 是单轮均值，不是单次请求 p95。

## 复现与原始证据

在仓库根目录运行，限定 `internal/workbench`：

```text
go test ./internal/workbench -run '^TestRemotePerformanceFixture$' -bench '^BenchmarkRemoteTranscriptLoaded$' -benchmem -benchtime=50ms -count=3 -v -timeout=40s
```

[原始输出](remote-loaded-baseline.txt)保留所有样本、fixture 哈希和 PASS。该命令同时重复三次正确性校验。后续加入哈希锁定，并定向运行 fixture 及现有页大小/预算测试，结果见[最终验证输出](remote-loaded-validation.txt)。最终验证命令如下（诊断时加 `-x` 观察构建阶段）：

```text
go test ./internal/workbench -run '^(TestRemotePerformanceFixture|TestRemoteMessagesPage|TestRemoteMessagesShrinkPage)$' -count=1 -v -timeout=20s
```

测量前的两次命令曾触及外层 60s 超时，最终验证的一次前台命令触及外层 45s 超时，均没有完成输出，不纳入数据。外层超时覆盖构建/链接，而 Go 的 `-timeout` 只约束测试执行；未查明这些超时的具体归因，不能据此声称测试整体提速。随后将同一个定向验证进程与工具调用的等待分离，观察构建/链接及执行完整结束，测试用时 1.615s 并 PASS；基准完整运行 30.544s。这里保留超时事实，不把它当成成功样本。

## 初步结果

每格时间取三轮 `ns/op` 的中位数，只用于初步定位；短测量噪声很大，不能用来计算正式收益或置信区间。

| turn 数 | clone 时间 / B/op | delegations 时间 | 最新页转换时间 / B/op | 最新页 pipeline 时间 / B/op |
| --- | --- | --- | --- | --- |
| 500 | 2.086ms / 437,306 | 4.027ms | 86.994µs / 57,912 | 3.936ms / 601,059 |
| 5000 | 7.673ms / 4,362,044 | 42.197ms | 47.890µs / 57,912 | 44.639ms / 4,855,148 |
| 50000 | 60.661ms / 43,601,208 | 545.468ms | 59.810µs / 57,912 | 430.357ms / 45,643,696 |

上一页转换的分配同样固定为 57,912 B/op；50000 turn 的上一页组合分配约 45.64 MB/op。分项和组合分别测量、受 GC 与调度影响，不能相加这些中位数推算请求耗时，也不能从其中个别样本反推性能退化或收益。

## 判定与下一步

正确性校验通过：每页 turn 编号和游标连续，prompt/thinking/assistant 完整，read 工具元数据和输出保留，重复 final 没有多发，位于最早 turn 的任务摘要在最新页仍存在。

分配量已明确暴露问题：响应仍只含 20 turn，整历史克隆的分配从约 0.44 MB/op 增至 43.60 MB/op，而页转换固定约 58 KB/op；任务摘要仍遍历全部历史。下一步 B-01 必须同时考虑按页快照和摘要所有权，不能只把 `remoteMessages` 再包一层分页后宣称请求已与总历史无关。

当前未完成：真实请求端到端/UI 临界区、文件冷/热读、live 与预算极限、图片/Diff、大量任务、并发编辑与换代、配对候选采样及全部四目标联合验收。这些在对应实施单元补齐；本轮不扩大到协议、缓存或生产改造。
