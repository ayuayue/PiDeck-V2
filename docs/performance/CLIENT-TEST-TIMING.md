# T-00：固定客户端回归的分阶段耗时基线

2026-12-08，Windows amd64、Go 1.27.4、PowerShell 7.6.10，NSGo 0.5.0，i5-12400（12 个逻辑处理器）。起点 `f416d009e`，成功样本含本轮 `remote_read_deadline_test.go` 计时断言修正；工作区另有并行开发，未隔离系统负载。未改生产代码、重试策略、实际时限、依赖或 CI。

## 范围与方法

固定运行此前 GET 总截止回归的九项／47 场景：46 个子测试及一个无子测试的取消测试。选择表达式固定为脚本中的九个完整顶层名称，不包含已有偶发建连失败的 TCP／TLS 扩展门禁。这是同一局部范围的基线，不能代表完整套件或可靠性主指标。

[测量脚本](client-test-timing.ps1)每个样本串行完成以下阶段，默认三个样本；任一编译、运行或用例清单检查失败即停止后续样本，保存错误和原始输出，执行自有临时目录清理：

| 阶段 | 计时边界 |
| --- | --- |
| 外层准备 | 创建本样本独占临时目录、生成二进制输出路径。 |
| 编译命令 | `go test ./internal/client -p=1 -c -o <独占临时二进制>` 的进程启动至输出收集结束，含 Go 缓存检查、编译／链接及输出写盘。只编译 client 测试目标，不运行其他包的测试。 |
| 执行命令 | 直接启动该二进制，传入固定 `-test.run`、`-test.count=1 -test.v -test.timeout=30s`，至进程退出及输出收集结束。包含 TestMain、fixture、真实计时等待、测试内部清理及进程开销。 |
| 外层清理 | 删除该样本独占临时目录与二进制。每项测试自身的连接／处理器清理仍计入执行阶段。 |

四阶段之和不包含采集工具链／提交信息、计算二进制哈希、解析测试输出及写 JSON 的探针开销，不是完整 shell 命令的端到端耗时。没有拆分每项测试内部的 fixture 成本。编译缓存保留，未清缓存、强制重建或证明所有依赖命中；直接运行二进制不使用 Go 测试结果缓存。编译 `-p=1`，没有增加测试并发或缩短任何截止时间。包级 `TestMain` 仍设置 locale 并调用 `nsgotest.Main`，不能因所选测试无 UI 操作便宣称整个包可安全并行。

复跑时使用尚不存在的输出路径：

```powershell
pwsh -NoProfile -File ./docs/performance/client-test-timing.ps1 -Samples 3 -OutputPath ./docs/performance/client-test-timing-next.json
```

脚本拒绝覆盖已有证据；实际保护检查重复指定已有结果文件时在启动构建前终止，结果文件 SHA256 不变。编译／运行分别设 60／40 秒探针上限，测试自身为 30 秒；超限只终止本次探针启动的进程树。本次未触发这些终止路径，不据此宣称已验证异常进程回收。

## 首次失败与计时断言修正

[首次原始记录](client-test-timing-initial-results.json)中，编译成功（2.183s），执行 11.478s 后失败，探针按设计停止在第一个样本并清理目录。唯一失败为 `TestRemoteReadRetrySharesDeadline/retry_keeps_original_twelve-second_deadline`：

```text
initial read budget=12.000512s, want positive and at most 12s
```

原断言用 `stateContext` 调用之前的 `started` 去减调用内部创建的截止时间，把创建上下文前的约 0.512 ms 开销算成预算延长。修正为在首次 RoundTrip 记录 `firstAttemptAt`，检查首截止落在 `[started+12s, firstAttemptAt+12s]`；这给上下文创建时间提供前后界限，不引入任意误差容忍。两次绝对截止相同、短父截止一致、实际等待／响应耗尽退出及失败状态不发布等原断言全部保留。没有修改生产实现后重复尝试直至通过。

## 成功样本

[完整原始记录](client-test-timing-results.json)保留三个样本的参数、工具链、二进制 SHA256、退出码、stdout／stderr、逐顶层测试时间与清理结果。三个二进制哈希相同：`5d3933d3499e6549ada81eb72114a8547bc46109772d9a39f70f7617775127ed`；每次九项／47 场景通过，编译／运行退出码均为 0，未触发探针超限。失败及成功样本的四个临时目录均已核对不存在。

| 样本 | 准备 ms | 编译 ms | 执行 ms | 清理 ms | 四阶段之和 ms |
| --- | ---: | ---: | ---: | ---: | ---: |
| 1 | 2.160 | 4636.890 | 11424.880 | 18.916 | 16082.846 |
| 2 | 0.484 | 2120.397 | 11483.580 | 12.735 | 13617.196 |
| 3 | 0.373 | 2089.053 | 11460.441 | 11.607 | 13561.475 |
| 各列中位数 | 0.484 | 2120.397 | 11460.441 | 12.735 | 13617.196 |

各列中位数来自各自样本排序，不能相加当成一个实际样本。首次成功编译包含本轮测试源码改动，其余样本未再改代码；没有冷缓存对照，不能把编译时间变化直接归因于某一个缓存阶段或宣称优化收益。

顶层耗时来自 Go `-test.v` 的两位小数输出，包含子测试及各自 cleanup，不与子测试时间重复求和；`0.00` 是输出精度下的读数，不是零成本：

| 顶层测试 | 样本 1 s | 样本 2 s | 样本 3 s |
| --- | ---: | ---: | ---: |
| TestRemoteReadRetrySharesDeadline | 1.20 | 1.20 | 1.20 |
| TestRemoteReadPipeResponseMustFinish | 4.01 | 4.00 | 4.00 |
| TestRemoteReadPipeResponseRetryIsBounded | 1.60 | 1.61 | 1.61 |
| TestRemoteReadTracePreservesTransport | 0.00 | 0.00 | 0.00 |
| TestRemoteWriteRetrySharesDeadline | 0.90 | 0.90 | 0.90 |
| TestRemoteWriteRetryRequiresDialFailure | 0.00 | 0.00 | 0.00 |
| TestRemoteWriteRetryStopsOnCancellation | 0.00 | 0.00 | 0.00 |
| TestRemoteWriteSubmissionStagesDoNotReplay | 1.61 | 1.62 | 1.62 |
| TestRemoteWriteUploadCancellationDoesNotReplay | 2.00 | 2.00 | 2.00 |

## 结论与边界

本范围执行阶段中位数 11.460s，编译命令中位数 2.120s，外层准备与清理是毫秒量级。主要运行耗时集中在包含真实截止和 300 ms 重试等待的六项测试。下一步应先区分必须保留的真实时钟集成验证与可用局部可控时间推进的逻辑验证，提供原用例／断言映射后再实施提速；本轮没有减少等待或改变覆盖范围，也未测 UI fixture 启动热点。

这里只建立三个顺序样本，无置信区间、冷构建、完整套件、CI、CPU／峰值内存或伴随软件卡顿数据。原 TCP／TLS 扩展门禁未重跑，内存 HTTP 通过不能恢复其验收；同范围测试 100 倍及其他三项总体目标均未验收。后续脚本新增的可选 Windows CPU／峰值工作集采集及当前版本基线见[资源记录](CLIENT-TEST-RESOURCES.md)，不回填为本轮历史样本的资源数据。
