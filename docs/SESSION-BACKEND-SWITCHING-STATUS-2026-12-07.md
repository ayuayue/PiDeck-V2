# 同会话跨后端切换：阶段进度与交付缺口

记录日期：2026-12-07。当前已接通本机同一聊天内 pi → Codex → 新 pi 分段，以及各活动目标的普通续聊。采用“保留源运行时、独立创建目标”的宿主适配，使用官方协议和公开扩展 API；不修改上游 pi、不替换用户 CLI，不依赖原生研究补丁。

本轮工作以 `9dfc018b7f4be8cba90b2ecdff49a9ff596824e4` 为起点。历史内部实现基线为第 204 单元后的 `314a7b6a199719f31389b3fa7a75fe5aecf756b5`。完整设计、历史单元及原始证据见[实现方案](SESSION-BACKEND-SWITCHING.md)。本文分别报告代码接线、局部验证和未完成验收，不把测试夹具等同于真实 CLI 产品验收。

## 1. 当前结论

本轮从只读预检推进到普通选择器和实际发送入口：在已运行的本机普通 pi 会话中选择 Codex，下一条消息仍在同一聊天发送；目标首轮完成后可继续普通 Codex 消息，再选择 pi 创建新原生分段并继续聊天。选择后端本身不创建目标，逻辑会话 ID、标签、项目入口和历史保持连续。

这仍是**本进程存活期间的可运行切片**。重开/重启后的可写恢复、独立 Codex 初始来源、CodeBuddy 普通切换、多原生分段删除和三方真实 CLI 完整验收尚未完成；不能宣布原目标全部交付或 A1–A18 已通过。

## 2. 为何不再要求所有切换先全局冻结 pi

此前将完整后台冻结作为所有切换的前置条件，范围过宽。重新核对 T3 Code 提交 `c67f103eaed4dc6ca56f91cdd7024b1f6a3acec2` 后，采用其关键边界：独立目标不接管旧原生会话；旧会话仍有后台工作时保留其进程及归属。只有需要重启、复用或停止同一原生会话的操作，才必须另行判断相关工作和退出条件。早期 `9f5dc8d7ab9d0bc082cb5c34f5891a9c2093e3c0` 的研究记录保留为历史。

因此，本轮没有把 `BackgroundKnown` 改成 true，也没有声称公开扩展 API 可以冻结任意用户扩展。新的 retained source 证据只在当前活句柄、精确分段和运行代次下有效，不是重启后重新发送的凭据。原有全冻结、静态源文件和显式离线恢复路径的严格检查保留。

pi P1 → Codex C1 → pi P2 在 PiDeck 中是一条逻辑聊天，但有三个原生会话。每次实际切换创建新分段；切回 pi 不重写 P1。目标接收有预算、带来源的历史交接，不共享其他后端的原生内部状态。

## 3. 本轮已经接通的能力

| 能力 | 实现与当前边界 |
| --- | --- |
| 普通选择器 | 本机已运行 pi 或当前活跃 continuation 可记录下一 pi/Codex 选择；显示候选后端，发送前不启动目标。其他 ACP、远程等来源保留关联会话流程。 |
| 实际发送 | 在普通 `submitTurn` 处核验信任、前台工作、权限、队列、worker、目标及特殊运行模式；复制请求和附件后启动独立目标。 |
| 首次逻辑接入 | 使用已提交的应用显示快照建立分段 journal，核对原生文件头 ID/cwd；源原生文件继续追加不会使快照重复或被移动中的原生历史覆盖。 |
| 源运行时保留 | 将源注册为原分段的隐藏所有者，不进入聊天列表；保留源进程，迟到事件、UI、增量与权限仍回到其原客户端。 |
| 一次发送与普通续聊 | 复用原事务、writer、目标绑定和原生确认。pi 只有在持久 completed、精确活动绑定和已验证输入所有权匹配后才解除一次发送围栏。 |
| 分段历史 | 源后台结果只追加原分段，目标普通轮次追加当前段；目标运行时不被旧源历史刷新覆盖，空闲后合并 journal。 |
| 取消与关闭 | 取消目标后保留源和 writer，不自动重发；已确认请求保留 accepted/native turn ID。显式关闭整组等待目标、保留源、在途操作及 journal 排空后释放 writer。 |
| 身份与界面 | 源活动更新逻辑聊天；通知点击回到逻辑聊天，不暴露隐藏原生所有者。已扫描的空闲原生别名按精确绑定归并。 |
| 只读扩展预检 | 保留版本 1 身份/请求/前台状态预检；`backgroundKnown`、`freezeSupported` 固定 false，不充当全冻结许可。 |

主要入口为[普通发送桥接](../internal/workbench/session_continuation_submit.go)、[活运行时与 journal 归属](../internal/workbench/session_continuation_live.go)、[保留源证据](../internal/workbench/session_continuation_retained.go)、[回调路由](../internal/workbench/session_continuation_callbacks.go)、[首次投影接入](../internal/workbench/session_continuation_pi_adopt.go)、[pi 目标转普通输入](../internal/workbench/session_continuation_pi_projection.go)及[选择器](../internal/workbench/ui_composer.go)。底层继续使用既有[事务](../internal/workbench/session_continuation_transaction.go)、[writer](../internal/workbench/session_continuation_writer.go)和 pi/Codex 目标适配。

### pi 原生研究（已停止，不作为依赖）

历史研究分支为 `pideck/session-continuation-work`，记录 tip 为 `86365e5f63864992bbc5671c49f1b06642a5f030`；[0001–0116 补丁](../runtime/pi/patches) 基于官方 pi v1.8.0 提交 `867444aa64f64a5dd69efe74a620530fa5fd37ea`。完整生产覆盖当时也未证明。本轮未新增这些补丁、未安装或替换用户 CLI，未将其作为运行依赖；不重跑历史整树正向/逆向验证。

## 4. 当前操作及限制

1. 在本机普通 pi 会话已经有历史、前台空闲且无待处理权限/队列时，打开 Agent 选择器选择 Codex。
2. 输入并发送下一条请求。当前聊天建立独立 Codex 原生段；第一轮完成后可继续普通消息。
3. 再选择 pi 并发送，创建新的 pi 原生段，保留同一逻辑聊天；后续消息继续当前 pi 原生 ID。
4. 源后台可继续结束及回写原段。选择器不会为了腾出目标而关闭它；显式关闭 Agent 会关闭本组运行时并等待实际收尾。

当前不支持计划、目标自动续接或 persona 等特殊模式通过此入口切换，编排 worker 门禁保留。初始独立 Codex、其他 ACP/CodeBuddy 和远程不是本轮普通同聊天流程。已落盘 continuation 重开/重启后仍只读，不启动旧发送器或偷偷创建替代原生 ID；多分段会话拒绝只删一个原生文件。

## 5. 尚未完成的关键工作

### 5.1 重开、重启与失败恢复

需要将普通加载后的当前分段按保存的 native ID 恢复，并整合 pending 的显式核对、取消和错误恢复。目前取消后保留原生确认与 writer，普通再次发送被拒绝，不将失败自动当成可重试。

无活句柄且已尝试启动、宿主重启后的孤儿进程仍缺可靠退出证据。不能以锁可取得、stdin 已关闭或 Process 为空推断原发送器已退出；也不能据静止文件重发请求。

### 5.2 后端与入口扩展

仍需独立 Codex 初始来源、CodeBuddy 普通发送接线、远程/手机/Web、完整树关系与特殊运行模式的组合验证。保留源流程没有证明未知扩展已停止，也不能用于安全复用或重启同一忙源进程。

### 5.3 原生客户端与容量验收

仍需在明确后端版本、cwd、home/profile 下，逐个验证原生落盘、列表发现、指定 ID 恢复、交接消费及退出 PiDeck 写实例后的原生续聊。只看到 JSONL 或 PiDeck 时间线不算通过。历史交接当前按字节预算选择；它不等于模型 token 或任意附件容量保证。

### 5.4 数据生命周期

需要实现跨所有原生分段的删除/回收规则以及重启后的后台所有者处理。当前保留全部文件并拒绝单文件删除，避免损坏逻辑会话。A1–A18 的大历史、附件、权限、损坏和实际运行组合仍待验收。

## 6. 现有验证证据能说明什么

### 当前保留源流程及直接调用方

以下是首次交付时的隔离验证记录：当时 `internal/workbench/provider_model_capabilities.go` 有语法错误，使用 Go `-overlay` 将它映射到本轮起点 HEAD 的版本。隔离文件及映射保留在 `D:/cache/pideck-continuation-check-20261207/`。这组结果只证明单文件隔离下的定向检查；提交前已修复该语法错误，并在实际工作区补验，见下文。

```sh
go test -overlay=D:/cache/pideck-continuation-check-20261207/overlay.json ./internal/workbench -run '^Test(SessionContinuation(Retained|QueuedPi|PiPromote|Live|Graph|Pi(Extension|Reservation|Inspection|Events|RejectsUnverifiedState|LateOwner|RechecksAtActualWrite|IdleInspection|Prompt|Prepare|InitialPrepare|Projection|Start)|ACP)|AgentHandoff|ACPPermission|ACPLifecycle|SessionLifecycle|SessionStream|StreamedText|StartPrivateTools|PiStreaming|QueueStopDuringSwitch|TurnPromptStop)' -count=1 -timeout=60s
node --test extensions/pi-deck-continuation.test.mjs
go test ./internal/apptext -run '^Test(ResolveLanguage|Locale|T$|LanguageCatalogCoverage|NewLanguageTranslations|VisibleStringsTranslated|ToastTitlesTranslated|ToastDetailsTranslated)' -count=1
```

- 定向 Go 检查 392 项通过，包含 8 项新增保留源/回调/目标转普通输入/普通切换与取消测试。
- 进程夹具通过普通选择器和发送入口执行 pi → 挂起的 Codex → 新 pi；旧源在目标忙时产生结果，检查原分段 journal、同一逻辑 ID、隐藏源不可直接发送、各普通请求在 UI 与 journal 恰好一次、关闭后源/目标退出及 writer 释放。
- 取消夹具在原生确认后中断目标，核对 accepted/native turn ID、源存活、writer 保留、再次普通发送拒绝及仅一次 `turn/start`。
- 其余新增测试覆盖冻结投影与原生追加竞争、代次/绑定变化、转移前已排队回调与增量的正确归属、停止后迟到回调拒绝，以及未完成/伪造完成/未验证/有待处理 RPC/已退役目标不能解除 pi 输入围栏。
- 首次交付时 Node 扩展测试 4 项通过；翻译及可见文案定向检查 14 项通过。当时完整翻译检查因解析上述语法错误失败，未计作通过。

### 提交前实际工作区补验（无 overlay）

合并提交全部工作区改动前，补齐了模型能力回填中的缺失条件，修复生图目录归一化未保存同长度裁剪结果的问题，并使模型能力测试区分跨供应商通用能力与供应商专属名称、思考映射等元数据。

- 扩大后的 workbench 定向检查有 417 项通过、1 项失败；续接、生命周期、权限、模型能力及生图相关检查包含在内。失败为既有 `TestConfigValidIsNotRewritten`：其当前版本配置夹具缺少 `tabOpenMode`，既有归一化会补写 `preview`。未顺手修改这项无关基线测试。
- 另一轮相关范围检查中，`TestSessionContinuationPiPrepareRejectsInvalidOwnership/nil-input` 的夹具目录发布遇到 Windows `renameat ...: Access is denied.`；该测试单独重跑 13 项通过。保留这一文件系统失败记录，不将重跑等同于已消除间歇问题。
- 模型能力、图像目录、迁移和图像请求等专项中有 18 项通过；`TestImageDialog`、`TestImageEditDialog` 两项在公共 `openApp` 入口等待“浏览文件夹添加工作区”失败，尚未进入生图功能。该帮助函数依赖已不挂载的 `rail-palette`；本轮未修改公共入口实现。
- `go test ./internal/apptext -count=1` 全部 15 项通过，包含先前受语法错误阻塞的翻译调用覆盖检查。
- `node --test extensions/pi-deck-continuation.test.mjs` 全部 4 项通过；`go test ./internal/architecture -run '^Test(DesktopBuildConstraints|SourceFileSize)$' -count=1` 两项通过。

未运行全仓构建、全套测试或真实跨供应商 CLI 验收；以上成功项不抵消所列失败项。

最新进程回归使用测试二进制的绝对路径替身，不调用真实供应商。开发期间较早的 Windows PATH 夹具曾误启动本机 Codex：工具环境重建使 PATH 前缀未生效，已通过显式绝对命令修正，清理停止该进程；那次失败不计入成功结果。并发夹具另修正了在原生 turn ID 确认前发送测试完成通知的竞争，以及错误等待仍由目标持有的 writer 的测试顺序。

### 前一切片的扩展验证

真实 pi 1.8.0 的隔离预检 1 项已通过：独立配置、工作目录和原生目录，只显式加载本扩展，离线连续预检两次；身份匹配、`get_messages` 为空、原生文件存在状态和字节内容未改变，未发供应商请求。此前 215 项相关 Go 检查和 4 项 Node 检查亦通过。它们证明只读预检和输入围栏，不证明真实跨后端交接已验收，也不与本轮 392 项简单相加。

### 历史内部实现证据

| 单元与提交 | 当时通过的定向检查 | 范围 |
| --- | --- | --- |
| 201 · `8e05e34e17b82aadc2f7ee0087f65f89bc1485ec` | 分批 75 项 | 三后端终态投影保存失败的持久状态返回 |
| 202 · `9f7ea94d2ca467cd84136d7a6a6468aa6b33f22e` | 98 项 | pi 历史同步、前缀恢复与交接准备 |
| 203 · `1b94ddd962ff25dbd1363568594fe0eab641899f` | 56 项 | 普通历史加载、首末引用与三后端终态投影 |
| 204 · `314a7b6a199719f31389b3fa7a75fe5aecf756b5` | 51 项 | CodeBuddy 发送及 accepted 写入前锁内作用域检查 |

这些是不同交付基线的历史结果，未在本轮重跑整组，也不是当前主线的统一全套验收。第 204 单元的新增边界测试直接调用锁内存储入口；其拒绝写入时保留 sending，而真实 send 外层随后可能记录 delivery_unknown，不能混为一谈。历史超时、权限跳过、TempDir 清理错误和真实 Codex 误启动都不计作通过。

## 7. 最终完成应如何判断

[原方案第 9 节](SESSION-BACKEND-SWITCHING.md#9-最终验收) A1–A18 仍是最终验收标准，当前没有全部通过：

- A1 需要普通 pi → Codex → CodeBuddy → pi 完整轮次，身份、标签和父关系连续，各段各显示一次；本轮仅提供 pi/Codex 的测试进程切片。
- A3/A5 需要关闭重开、多独立 Agent 和树关系恢复；当前重开仍只读。
- A6/A8 需要后台、权限与各中断阶段的真实入口证据；本轮覆盖源保留、取消后确认保留和拒绝重发，未证明所有恢复组合。
- A10 需要三个原生客户端分别发现、指定 ID 恢复和 PiDeck 退出后续聊；尚无全部通过证据。
- 其余容量、附件、损坏、权限和远程场景逐项补验，不以选择器能切换代替。

## 8. 下一阶段

后续优先闭合本机 pi/Codex 的“关闭重开 → 当前原生 ID 恢复 → 普通续聊”和 pending 显式恢复，然后开展真实 CLI 交接、发现及恢复验收；再接 CodeBuddy 与其他入口。保留源路线不再等待全局冻结研究，也不恢复上游源码补丁。每阶段继续区分代码接线、定向验证与最终产品验收。
