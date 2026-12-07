# 同一会话跨 Agent 后端切换方案

**当前工作状态（2026-12-07）：已接通本机同一聊天内 pi → Codex → 新 pi 分段及其普通续聊。** 采用“保留源运行时、独立创建目标”的宿主适配，使用官方协议和公开扩展 API；不修改上游 pi、不替换用户 CLI，也不依赖下文原生补丁。选择器只记录下一后端，实际发送才创建目标；源后台结果保留原生归属并追加到原分段。重开/重启后的续聊、CodeBuddy 普通切换和真实 CLI 完整验收仍未完成。实现与验证边界见[阶段进度与交付缺口](SESSION-BACKEND-SWITCHING-STATUS-2026-12-07.md)。

以下为截至第 204 单元的历史实现摘要；其中原生源码路线已停止。元数据、分段历史投影、普通会话只读加载及待处理事务核验、历史交接包生成、持久化切换状态机、跨进程写锁与发送许可原语已落地，并已接入 Codex 内部启动与事务发送适配器、启动 home 作用域、源文件变化检查、源会话图内占用、确认后终态回复投影，以及带必需重复退出检查的 Codex 原生历史核对与缺失投影补齐、Codex 活句柄退役及发送/终态保存排空证明、pi RPC 输入预留与前台状态严查、旧 pi 原生历史首次接入逻辑分段，以及 pi 压缩/编辑后的只读模型上下文投影及其与完整 journal 核对后的交接生成、已有压缩/编辑/扩展上下文的首次导入、当前 pi 分段原生追加历史的同步、已导入 pi 源的内部切换准备协调、首次切换的受检查导入协调与持久化前重验、全新 pi 目标的内部启动绑定、一次投递的原生请求确认、确认后终态投影及带必需退出检查的显式离线原生历史核对、活句柄的 pi 退役与退出证明，并在 pi 启动及发送前核对已选模型身份、带图时另查图片能力声明，另已提供 CodeBuddy 启动作用域冻结、私有 ACP 新建与原生新文件绑定、独占输入围栏、一次投递传输原语、领域发送、原生用户请求确认、匹配原生终态后的完整显示投影、显式离线原生核对，以及持有运行句柄时的发送器退役与退出证明、显式权限处理器下的 CodeBuddy 请求/选项核验与专用回复通道，以及原生工具补充文本、错误与已核验 blob 图片的显示投影；普通切换发送调用方、pi/CodeBuddy 完整适配和 UI 尚未接通，跨后端切换功能尚未开放。pi 原生源码已增加工作登记/冻结内核并绑定会话替换、销毁生命周期，已接入真实普通输入预检、运行与自动续接/异步收尾登记、底层 `Agent.prompt/continue` 直接运行登记，以及下一轮、运行中上下文专用自定义消息和底层 steering/follow-up 队列的待投通知登记，并已接入原生缓存预热的定时续接与异步工作登记、Bash 执行及待保存结果登记、手动压缩与树导航、扩展绑定与重载的完整异步工作登记，以及所选扩展运行时的 `pi.exec` 执行、`events.on` 异步回调和 MCP 注册变化的同步修改/异步派发登记，以及模型/思考设置的鉴权、修改和异步回调登记、扩展 UI 提示及其微任务事件回调登记、会话命名修改及其异步变化事件登记，以及扩展自定义条目、用量与标签的同步存储登记、公共工具选择及其同步编排/提示词重建登记，以及缓存模式、轮换模型范围、队列模式和自动压缩/重试的同步设置登记，并已将共享 `SettingsManager` 写队列的多所有者登记与活动许可派生绑定到生产会话订阅、同步设置和模型/思考持久化，以及按精确配置对象显式绑定的独立底层循环运行登记、所选运行时注册命令与快捷键回调的实际执行登记，并提供普通 `pi.on` 注册处理器的实际回调登记原语及扩展事件整次派发登记、显式活动许可派生和派发到处理器的逐次继承原语，并已接入模型/思考、扩展绑定/重载/资源发现，以及普通输入处理、运行前、边界和 settled 真实调用方的原许可转交，并已接入底层 Agent 运行的流事件、消息替换及轮次结束边界，以及 SDK 上下文变换、请求头处理、同一会话缓存预热入口、预热决策派发、前台请求默认供应商回调、普通工具前后事件、嵌套工具链、手动/自动压缩生命周期、树导航摘要前后事件、SDK 独立摘要发送及 bug report 摘要入口与同会话预热准入，以及已接收输入、队列续跑与重试跨新底层运行的精确工作来源延续，并接通 settled 中已接收 prompt/自定义触发动作的独立续接，以及 UI 提示开始/结束微任务和 MCP 登记变更异步派发的原许可转交，并接通运行时销毁与替换的关闭事件和会话命名变化事件的原许可转交，并在创建/重载时自动绑定所选扩展运行时的整次派发与实际处理器，并在 settled 延后批次失败时保留尚未启动动作的原队列入口，并补齐已开始凭据删除及覆盖值清理的退出等待，以及调用时已排队凭据操作和本地同步的退出等待，并补齐扩展手动压缩完成/错误回调的实际退出登记，以及运行中上下文专用自定义消息批次失败时未尝试后缀的原队列入口保留，并补齐首次运行启动前失败的状态与空闲等待收尾，以及 Bash 批次保存失败时未尝试后缀的队列保留和已尝试项防重播，并补齐已开始底层运行最终清理失败时的状态与空闲等待收尾，以及手动压缩监听器异常和重叠压缩退出时的控制器归属清理，并补齐自动压缩成功结束监听器异常的原错误传播与结束通知防重发，以及树导航取消后迟到结果的原生安装门禁，并补齐手动压缩开始通知取消后及扩展返回后的后续工作准入检查，以及会话 HTML/JSONL 导出的准入与实际退出登记，并补齐运行时退出前已有模型刷新及其后凭据操作的顺序等待，以及 teardown 或退出等待失败时仍执行后续等待并保留首个错误，以及退出完成前等待已排队设置写入，并补齐普通会话替换创建新运行时前的设置快照等待及旧会话清理失败后的设置等待与首错保持，以及新会话安装后的 setup、重新绑定和 withSession 回调退出登记，并补齐普通新建、恢复、分叉和 JSONL 导入从首个异步等待前至 factory、安装及替换回调实际退出的独立登记，以及并发替换的源会话归属检查与迟到候选退出、替换异步回调返回后的当前会话身份检查，以及前置事件返回后、目标读取或创建前的源会话身份检查和独立退出门禁，以及新会话安装后的 setup、重新绑定、withSession 及同步上下文刷新返回后的独立退出检查，并补齐宿主失效回调失败后仍执行原生会话清理及首错保持，以及原生会话销毁时五种取消操作的逐项异常隔离，并补齐公开 abort 的逐项取消尝试、实际空闲等待和首错保持，以及关闭事件派发实际退出后失败仍执行宿主及原生会话清理和首错保持，并补齐运行时退出或替换在取消报错但已空闲时继续关闭与清理并保留首错，以及原生 dispose 非取消清理步骤逐项尝试及首错保持，并补齐原生 dispose 取消与清理回调同步重入隔离及异常后的保护复位，以及替换上下文两种发送操作的原扩展实例失效检查，并补齐五种异步 UI 弹窗及 22 个同步 UI 方法调用前的原扩展实例失效检查，以及已注册终端输入回调、自动补全工厂及其返回 provider 三个补全方法与触发字符属性读取、footer/header、widget、编辑器组件、custom 工厂、onHandle 回调、动态 overlayOptions 函数及静态/动态配置的 visible 可见性回调，以及 footer 分支变化订阅、保存通知回调、三个只读 provider 方法、自定义消息与自定义会话条目保存渲染器、Markdown 转换器、工具渲染解析同步链、保存 next、扩展返回的 renderCall/renderResult 及工具渲染门面三个属性读取的失效隔离及实际执行登记（其他调用方与后台覆盖审计待完成），并补齐扩展运行时失效及扩展加载失败时事件退订逐项尝试及首错保持，以及已退订或失败加载扩展的残留事件回调隔离，并补齐运行时失效清理中尚未退订监听的重入隔离，以及 footer/header/widget、编辑器及同步/异步 custom 工厂已返回组件 render/invalidate 的失效隔离及实际同步执行登记，以及这些返回组件 handleInput 属性读取与键盘输入处理、handleMouse 属性读取与鼠标输入处理，以及编辑器 setText/insertTextAtCursor 属性读取与文本写入、addToHistory 属性读取与历史写入、setAutocompleteProvider 属性读取与补全 provider 安装、setPaddingX/setAutocompleteMaxVisible 属性读取与编辑器外观设置的失效隔离及实际退出登记，以及有效编辑器 getText/getExpandedText 属性和文本读取的准入与实际退出登记；当时生产覆盖仍未核实，也没有可用的 RPC 冻结能力。这些原生改动不作为当前扩展路线的依赖。

目标场景：在一个普通 PiDeck 会话中先使用 pi，几轮后切到原生 Codex 或 CodeBuddy，再切回 pi；始终保留同一个会话入口、标签页和时间线。重新启动后继续通过普通会话入口加载，保留现有父子会话及多 Agent 会话的组织方式。各 Agent 的原生客户端仍能发现并恢复自己执行过的原生会话。

## 1. 结论与范围

推荐采用“一个应用会话，多个原生会话分段”的方案：

- PiDeck 的逻辑会话 ID 保持稳定，负责标题、项目、标签页、草稿、树关系和跨后端历史的组织。
- 每个执行分段绑定一个真实的 pi、Codex 或 ACP 会话。它们继续使用各自官方协议和原生存储。
- 在轮次之间切换。下一次发送时创建目标后端的原生会话，通过有预算的历史交接延续任务。
- PiDeck 显示完整的跨后端时间线；目标 Agent 接收的是明确标注来源的历史摘录，不获得其他 Agent 的内部运行状态。
- 重新打开时先组装同一个普通会话，再由当前分段决定恢复哪个后端，不要求用户选择“混合会话”加载入口。

**首版取舍：每次实际切换都新建原生会话，包括 pi → Codex → pi 的第二个 pi 分段。** 同一分段内普通续聊、关闭后重开均恢复原 native ID。这样切回时只交接一次当前所需历史，不必同时维护旧后端记忆与跨后端增量的覆盖关系。原生会话数量会增加；在 PiDeck 中通过绑定去重，仍只出现一条逻辑会话。

首版支持桌面本地的 pi、原生 Codex、经过验证的 CodeBuddy ACP。通用 ACP 按能力开放，不因它实现了 ACP 就宣称具备原生持久化和可恢复能力。远端 pi 执行目标需要独立验证宿主侧存储与身份，首版不承诺跨本地/远端执行目标切换。手机/Web 读取宿主提供的同一逻辑会话；不把桌面存储或子进程能力下放给客户端。

当前阶段不改变运行时行为；用户手册、路线图与对外协议在对应入口接入时同步更新。

## 2. 现有实现与缺口

以下为当前运行入口的代码事实；除 §5.2 已落地的存储与投影原语外，后文新增的加载与执行入口仍待实现。

| 现有入口 | 当前行为 | 本方案需要补的能力 |
| --- | --- | --- |
| [`backendLocked` / `switchBackend`](../internal/workbench/composer.go) | 空会话可换后端；已有消息或原生会话锁定；编排会话禁止切换 | 将“下一轮选后端”和“空会话配置”分开，保留运行中与编排门禁 |
| [`chooseSessionAgent`](../internal/workbench/session_agent_handoff.go) | 已有历史时创建新的关联子会话和标签页；不是原会话内切换 | 新增原会话内切换，保留现有关联会话交接能力 |
| 同文件的 `agentHandoffDraft` | 最近最多 12 轮、总计 16 KiB 的文本摘录；单 prompt/reply 再限长，写入可编辑草稿 | 不能充当完整历史、持久交接凭证或可靠的重复投递控制 |
| [`session`](../internal/workbench/session_state.go) | 只有一组当前 backend、pi engine、ACP preset/SID、nativeRef 和 File | 分离逻辑 ID、当前运行绑定及历史分段，避免切换覆盖原 File/SID |
| [`loadStartupSessions`](../internal/workbench/session_startup.go) | 扫描 pi、ACP 归档和草稿，合并对象，恢复标签页，打开活动历史 | 在发现阶段归并分段别名，再走普通会话恢复 |
| [`openSessionHistory`](../internal/workbench/session_actions.go) 与 [`loadHistoryFromFile`](../internal/workbench/session_engine.go) | 按当前会话类型读取历史；pi 运行时也会获取、回填历史 | 所有回填必须定位到分段，不能覆盖其他后端历史 |
| [`loadNativeTranscript` / `publishNativeHistory`](../internal/workbench/acp_native_history.go) | 原生文件可先只读预览；provider 恢复负责上下文；当前发布可替换整个 turns | 只更新所属分段，再重建普通会话视图 |
| [`openCodex` / `promptCodex`](../internal/workbench/codex_session.go) | 用 app-server 的 thread/start、thread/resume、turn/start；尚无本项目的历史注入封装 | 首版通过首条 prompt 携带交接文本，不假设已有结构化历史注入 |
| [`ACP archive`](../internal/workbench/acp_archive.go) | 是显示投影；有 8 MiB 归档和单项 64 KiB 截断限制 | 不能直接拿现有单份归档当跨后端完整时间线存储 |
| [`ACP identity`](../internal/workbench/acp_archive_identity.go) 与 [`native discovery`](../internal/workbench/acp_discovery.go) | 合并原生与归档身份；发现过程已有 preset/SID、cwd 等匹配 | 先解析分段绑定，再决定是否新增普通会话；隔离 profile/home 和执行目标 |
| [`sessionParents`](../internal/workbench/session_parent_tree.go) | 处理用户关联、pi parentSession 和 fork，断环并限制树深 | 分段不进入父子树，不改变普通 Agent 子会话的独立身份 |

另一个实现要点：`engineReady` 当前会把 pi 返回的原生路径写入 `s.File`。切换之后不能继续把一个可变的 File 同时当逻辑会话身份和所有历史的唯一来源。

## 3. 可选方案

| 方案 | 优点 | 代价与边界 | 判断 |
| --- | --- | --- | --- |
| A. 保留现有关联新会话交接 | 改动少，各后端保持原生；加载行为现成 | 会新增会话和标签页，不满足同一个会话继续 | 作为独立功能保留 |
| B. 直接改 `s.backend`，沿用一份 turns | UI 改动看似小 | native ID、File、上下文与历史回填会错配；重启不能可靠恢复 | 不采用 |
| C. 稳定逻辑会话 + 多个原生分段 + 上下文交接 | 满足同入口、正常加载、原生可见；可逐步上线 | 需要绑定、分段投影、交接事务及去重 | **推荐** |
| D. 向各工具的现有原生会话持续写入镜像 | 原生客户端也可看到其他工具的新增历史 | 私有格式/索引兼容、外部并发、分支选择、去重与权限语义都需维护 | 不作为首版支持方案 |
| E. 创建目标格式的新原生历史副本 | 在支持的目标中导入较完整的历史后再恢复，不必改写源会话 | 官方导入仅部分后端提供；手写私有格式仍需版本适配与真实恢复验收；跨工具状态仍有损 | 可作为后续独立适配能力，保留方案 C 的逻辑身份与事务 |

方案 C 还可选择“切回时复用上次该后端的原生会话”。它更接近 T3 Code 的多 provider thread 管理，但必须处理：原生已有上下文、交接覆盖游标、外部追加历史、清空上下文边界及投递未知。首版先采用每次切换新建的确定性规则；复用旧原生会话需要单独设计和验收，不混入基础交付。

## 4. 开源实现研究与取舍

研究方法：将“同一产品会话”“原生 Agent 会话”“执行进程”“子任务”分别核对，优先检查切回、重启、失败和多 Agent 完成通知的源码及测试；不以 README 的“完整上下文”描述代替证据。以下均为固定提交的静态分析，没有运行第三方程序、安装依赖或执行模型调用；存在测试文件表示项目有该项回归设计，不表示本次已经运行通过。

### 4.1 T3 Code：稳定应用会话与原生会话复用

已将 T3 Code 克隆到 PiDeck 仓库之外，检出与首次方案一致的提交 [`9f5dc8d7ab9d0bc082cb5c34f5891a9c2093e3c0`](https://github.com/pingdotgg/t3code/commit/9f5dc8d7ab9d0bc082cb5c34f5891a9c2093e3c0)。本地副本用于复核，不随 PiDeck 提交，也不将这个版本称为当前最新版。下列链接均固定到该提交。

| 证据 | 可确认的做法 | PiDeck 的应用 |
| --- | --- | --- |
| [`portable-handoffs.md`](https://github.com/pingdotgg/t3code/blob/9f5dc8d7ab9d0bc082cb5c34f5891a9c2093e3c0/docs/user/portable-handoffs.md) | 跨 provider 用有预算的历史交接；优先原始请求、近期消息、命令结果；当前新请求不被裁剪；不迁移推理、原始工具调用状态和附件 | 明确区分“可浏览的完整历史”和“发给目标的上下文”，在 UI 显示交接范围 |
| [`ProviderSessionManager.ts`](https://github.com/pingdotgg/t3code/blob/9f5dc8d7ab9d0bc082cb5c34f5891a9c2093e3c0/apps/server/src/orchestration-v2/ProviderSessionManager.ts) | 区分应用 thread、provider session 和 provider thread；支持 resumeFromSession、initialNativeThreadId；`releaseUnlessBusy` 在释放时检查其他运行工作 | 应用会话不能等同于进程或 native ID；切换前按当前运行事实再次检查，不能只禁用菜单 |
| [`ContextHandoffService.ts`](https://github.com/pingdotgg/t3code/blob/9f5dc8d7ab9d0bc082cb5c34f5891a9c2093e3c0/apps/server/src/orchestration-v2/ContextHandoffService.ts) | 记录来源/目标 provider thread、覆盖范围，构建历史交接 | 交接是可落盘、可核查的对象，不是一段匿名草稿 |
| [`ContextHandoffDelivery.ts`](https://github.com/pingdotgg/t3code/blob/9f5dc8d7ab9d0bc082cb5c34f5891a9c2093e3c0/apps/server/src/orchestration-v2/ContextHandoffDelivery.ts) | 优先受支持的历史注入，否则内联上下文；落盘 pending/injected/inline；遇到不确定注入不盲目再投递 | 首版走内联路径；必须区分未发送、已确认和结果未知，防止重复用户请求和重复执行工具 |
| [`contextBoundary.ts`](https://github.com/pingdotgg/t3code/blob/9f5dc8d7ab9d0bc082cb5c34f5891a9c2093e3c0/apps/server/src/orchestration-v2/contextBoundary.ts) | freshContext 之后，边界以前的历史不再进入 provider 上下文 | 本方案记录上下文边界；未来实现清空上下文时，切后端也不能把已清空内容重新带入 |

T3 的 [`handoffBudget.ts`](https://github.com/pingdotgg/t3code/blob/9f5dc8d7ab9d0bc082cb5c34f5891a9c2093e3c0/packages/provider-core/src/server/handoffBudget.ts#L15) 将默认历史 token cap 设为 16,000，可配置 1,024–64,000；但实际交接字节上限是 `min(64,000, tokenCap × 4)`，还会扣除目标已有上下文、当前请求/附件和工作预留。**64,000 bytes 不只限制导入历史，也限制普通交接；不能把 token 配置直接当作可投递容量。** [`historyCost` / `selectHistory`](https://github.com/pingdotgg/t3code/blob/9f5dc8d7ab9d0bc082cb5c34f5891a9c2093e3c0/packages/provider-core/src/server/handoffBudget.ts#L214) 计入原生消息与内联形式中较大的 JSON 大小、包装余量和遗漏说明；按最后用户、最后助手、最初用户、其余由近到远选择完整条目，装不下的整条省略。它不会把任意长历史无损塞进新上下文。这些是 T3 的事实，不直接复制为 PiDeck 的配置。

T3 还提供按需读取遗漏历史的工具；PiDeck 若未实现对应的受限读取工具，就不能告诉模型“你可以随时调用工具读取全部历史”。

“持有 native ID”也不等于已证明某个原生客户端可见：还需要同一个 home/profile、工作目录、真实落盘及该 CLI 的发现/恢复支持。本方案将这些列入实机验收。

进一步沿真实调用路径核对，可确认以下逻辑：

1. **先分类，不把所有变更都当换后端。** [`decideProviderSessionTransition`](https://github.com/pingdotgg/t3code/blob/9f5dc8d7ab9d0bc082cb5c34f5891a9c2093e3c0/apps/server/src/orchestration-v2/ProviderSessionTransitionPolicy.ts#L32) 比较 driver、`continuationIdentity.continuationKey`、model selection、runtime mode、workspace；结果为 `reuse`、`switch_model_in_session`、`restart_and_resume`、`create_with_handoff` 或 `reject`。同 driver 不代表同账户或可恢复；不兼容时不能只换配置后 resume。
2. **切回可以复用，但只选同一上下文边界之后的根 provider thread。** [`rootProviderThreadsForProvider`](https://github.com/pingdotgg/t3code/blob/9f5dc8d7ab9d0bc082cb5c34f5891a9c2093e3c0/apps/server/src/orchestration-v2/Orchestrator.ts#L1675) 同时筛 app thread、provider instance、`ownerNodeId === null` 和 context boundary，再按最后 run 排序。原生子 Agent 的 thread 不会成为根对话切回目标。
3. **目标已有记忆时只交接未覆盖轮次。** [队列激活路径](https://github.com/pingdotgg/t3code/blob/9f5dc8d7ab9d0bc082cb5c34f5891a9c2093e3c0/apps/server/src/orchestration-v2/Orchestrator.ts#L3045) 用 `lastDeliveredRunForProviderThread` 与 `coveredRunOrdinals` 选择目标上次接收之后、当前边界之内的 run；目标有 `nativeThreadRef` 时用 `delta_since_target_last_seen`，没有时用 `full_thread_summary`。failed/interrupted 等已开始的部分工作也可进入交接，未开始即取消的请求不冒充已执行历史。
4. **历史投递与用户执行分开记账。** [`deliverContextHandoffs`](https://github.com/pingdotgg/t3code/blob/9f5dc8d7ab9d0bc082cb5c34f5891a9c2093e3c0/apps/server/src/orchestration-v2/ContextHandoffDelivery.ts#L93) 在注入前保存 pending，成功后记 injected；不支持时渲染 inline，并返回后续确认/未发送处理。对同 native thread 存在未确认注入时抛出 `Historical context delivery is uncertain; replace the native thread before retrying.`。这并不证明用户请求跨进程 exactly-once；PiDeck 仍须独立保留 `sending/accepted/delivery_unknown`。
5. **释放共享进程必须与运行标记互斥。** [`removeLiveEntry`](https://github.com/pingdotgg/t3code/blob/9f5dc8d7ab9d0bc082cb5c34f5891a9c2093e3c0/apps/server/src/orchestration-v2/ProviderSessionManager.ts#L1550) 在 permit 内重新检查实例、generation 和其他 busy turns；[`otherWorkingThreads`](https://github.com/pingdotgg/t3code/blob/9f5dc8d7ab9d0bc082cb5c34f5891a9c2093e3c0/apps/server/src/orchestration-v2/ProviderSessionManager.ts#L3835) 还检查其他 thread 的工作 run 和 pending background tasks，读取失败时保守视为仍在工作。不能仅凭当前 UI 没有流式回复就结束进程。
6. **持久化变更先提交，再发布视图事件。** [`EventSink`](https://github.com/pingdotgg/t3code/blob/9f5dc8d7ab9d0bc082cb5c34f5891a9c2093e3c0/apps/server/src/orchestration-v2/EventSink.ts#L348) 将事务提交和订阅者发布串联，另有 command receipt/effect outbox。PiDeck 借鉴“先持久化、后显示/执行”的顺序，不为此复制 T3 的完整事件溯源数据库与调度框架。

T3 的多 Agent 与后端切换是两种关系：[`makeSubagentChildThread`](https://github.com/pingdotgg/t3code/blob/9f5dc8d7ab9d0bc082cb5c34f5891a9c2093e3c0/packages/provider-core/src/server/subagentProjection.ts#L53) 为子代理分配独立 app thread 和 lineage，并清理不应继承的分享、收藏等属性；同一 app thread 的 provider 切换则在其绑定内部发生。[完成通知](https://github.com/pingdotgg/t3code/blob/9f5dc8d7ab9d0bc082cb5c34f5891a9c2093e3c0/apps/server/src/orchestration-v2/ProviderContinuationService.ts#L29) 用 parent run、generation、message ID 检查通知是否仍有效，再以 `queue_after_active` 投入父会话。值得借鉴的是稳定任务归属和通知去重，而不是把所有子代理历史直接并到父时间线。

测试证据：[ProviderSwitch 集成测试](https://github.com/pingdotgg/t3code/blob/9f5dc8d7ab9d0bc082cb5c34f5891a9c2093e3c0/apps/server/src/orchestration-v2/testkit/ProviderSwitch.integration.test.ts#L3155) 用测试 adapter 组合源完成状态、立即/队列、新/返回目标、native/text 交接以及断开的原生线程；断言覆盖范围、原始约束/部分回复、injected/inline 状态、切回不重复旧历史及 broken 时创建新 native ID。[预算测试](https://github.com/pingdotgg/t3code/blob/9f5dc8d7ab9d0bc082cb5c34f5891a9c2093e3c0/apps/server/src/orchestration-v2/ContextHandoffBudget.test.ts#L169) 还覆盖超大多语言条目整条省略、JSON 转义、UTF-8、包装计数位数变化和上下文预留。这些说明该机制有可复现的测试设计，不能代替 PiDeck 三个真实 CLI 的验收。

### 4.2 Relay CLI：每 Agent 原生 ID 与轻量轮换

已克隆 [`ACNoonan/relay-cli`](https://github.com/ACNoonan/relay-cli/commit/1330dbb1c532ffa3451c566769f2ce7c9ece4c3c)，固定提交 `1330dbb1c532ffa3451c566769f2ce7c9ece4c3c`。它提供比 T3 更小的“本地 Conversation + 当前 Agent + 各自原生 ID”实现样本。

- [`AgentSessionState`](https://github.com/ACNoonan/relay-cli/blob/1330dbb1c532ffa3451c566769f2ce7c9ece4c3c/src/bridge/conversation.rs#L131) 分别保存 Claude session ID、Codex thread ID；`Conversation` 保存 `active_agent`。直接 GPT 路径没有原生 ID，重放本地历史。这些路径的上下文能力并不相同。
- [`apply_rotation`](https://github.com/ACNoonan/relay-cli/blob/1330dbb1c532ffa3451c566769f2ce7c9ece4c3c/src/bridge/worker.rs#L419) 在启用自动交接时，取最近一条已完成的助手回复，按真正作者署名，记录 synthetic handoff turn，再立即调用目标 Agent。它不是完整历史交接，也不是同一轮多个 Agent 并行写共享历史；切换本身可能触发一次执行。
- [Codex backend](https://github.com/ACNoonan/relay-cli/blob/1330dbb1c532ffa3451c566769f2ce7c9ece4c3c/src/bridge/codex_backend.rs#L64) 有 ID 时通过 CLI 的 `exec resume` 续用，读取 `thread.started` 保存 ID。可借鉴显式绑定和原生恢复；原生客户端发现能力仍须另行验证。
- [快照持久化](https://github.com/ACNoonan/relay-cli/blob/1330dbb1c532ffa3451c566769f2ce7c9ece4c3c/src/bridge/persist.rs#L31) 直接写 JSON 与 Markdown；[`emit_conversation`](https://github.com/ACNoonan/relay-cli/blob/1330dbb1c532ffa3451c566769f2ce7c9ece4c3c/src/bridge/worker.rs#L593) 保存失败后记录 warning，继续发布更新。该最佳努力策略不满足本方案“记录失败则不发送”的恢复要求。

**PiDeck 取舍：**借鉴显式当前 Agent、真实 native ID 和消息作者归属；不采用“点击切换立即发一轮”、只传上一条助手内容、落盘失败仍继续的策略。切回旧 ID 的轻量实现不能代替 T3 的增量覆盖与上下文边界。

### 4.3 OpenAI Agents SDK：共享历史不等于原生 CLI 会话

已克隆 [`openai/openai-agents-python`](https://github.com/openai/openai-agents-python/commit/050b5b2a93da8cd3f320cc9c9fc6fc2eceae42a0)，固定提交 `050b5b2a93da8cd3f320cc9c9fc6fc2eceae42a0`。它是应用直接控制 Agent/模型运行的 SDK 样本，不是 pi、Codex、CodeBuddy 原生会话转换器。

- [`Session`](https://github.com/openai/openai-agents-python/blob/050b5b2a93da8cd3f320cc9c9fc6fc2eceae42a0/src/agents/memory/session.py#L69) 约定按 session ID 读写对话项，不包含当前 Agent、路由和整个 run 的互斥契约。多个 Agent 使用同一个 Session，可以共享历史，但仅凭这份历史不能恢复上一轮最后由谁接管。
- [`last_agent`](https://github.com/openai/openai-agents-python/blob/050b5b2a93da8cd3f320cc9c9fc6fc2eceae42a0/docs/results.md#L110) 属于运行结果，应用通常用它选择下一轮 Agent；重启恢复路由需要应用另存 Agent 身份。需要恢复中断运行时，[`RunState`](https://github.com/openai/openai-agents-python/blob/050b5b2a93da8cd3f320cc9c9fc6fc2eceae42a0/src/agents/run_state.py#L2037) 另行序列化 `current_agent` 等执行信息，应用还需重建 Agent 图并解析身份。Session 和 RunState 的职责不同。
- [`SQLiteSession`](https://github.com/openai/openai-agents-python/blob/050b5b2a93da8cd3f320cc9c9fc6fc2eceae42a0/src/agents/memory/sqlite_session.py#L18) 默认内存数据库，指定文件才持久保存；其文件锁是进程内 `threading.RLock`，数据库事务保护存储操作。这不代表多个跨进程 Agent run 可以同时安全推进同一会话，也不能提供跨 CLI 请求的恰好一次执行。
- [编排模式](https://github.com/openai/openai-agents-python/blob/050b5b2a93da8cd3f320cc9c9fc6fc2eceae42a0/docs/multi_agent.md#L22) 明确区分 `Agent.as_tool()` 与 handoff：前者由 manager 保持控制并汇总子任务结果，后者把当前轮的控制权交给目标 Agent。同会话、委派子任务、当前执行者是三个不同概念。

**PiDeck 取舍：**借鉴历史存储与当前执行身份分离，以及 manager/子任务与接管关系分开；不引入该 SDK 或 SQLite，也不把其内部 RunState 当成可在不同 CLI 之间移植的工具/审批状态。首版切换只覆盖轮间接管，现有编排协议继续拥有 worker 生命周期。

### 4.4 Wormhole：复制原生会话并追加跨工具增量

已克隆 [`wormhole-cli/wormhole`](https://github.com/wormhole-cli/wormhole/commit/a868d659b647363e30629d979e7635664aa18f60)，固定提交 `a868d659b647363e30629d979e7635664aa18f60`。它直接解决 Claude Code、Codex、OpenCode 间的原生接续，适合研究方案 E；这一实现未证明 pi 或 CodeBuddy 的相同能力。

- [`switchUnlocked` / `missingFrom`](https://github.com/wormhole-cli/wormhole/blob/a868d659b647363e30629d979e7635664aa18f60/src/core.ts#L200) 首次切到某工具时合成新原生历史；切回时复制该工具最后一个原生会话、生成新 ID，再追加其他工具的增量。`eventStart`、`derivedFrom`、来源标记与 `importedUpTo` 分别控制增量选择和重复导入。它不是原地复用旧 native ID。
- [Claude adapter](https://github.com/wormhole-cli/wormhole/blob/a868d659b647363e30629d979e7635664aa18f60/src/adapters/claude.ts#L134) 与 [Codex adapter](https://github.com/wormhole-cli/wormhole/blob/a868d659b647363e30629d979e7635664aa18f60/src/adapters/codex.ts#L131) 直接生成原生 JSONL，再通过 CLI resume 接续。同工具副本保留原生 payload，跨工具内容转为文本；Claude 副本选择一条分支，不等于保存整棵分支树。未闭合工具调用会补合成的“未完成”结果以满足目标格式，这不证明副作用未发生，也不构成业务回滚。
- OpenCode 是另一种机制：[`extend` / `save`](https://github.com/wormhole-cli/wormhole/blob/a868d659b647363e30629d979e7635664aa18f60/src/adapters/opencode.ts#L237) 经官方 export/import 重建副本，为 session、message、part 重分配 ID，避免 import upsert 覆盖源记录；[真实 CLI 实现](https://github.com/wormhole-cli/wormhole/blob/a868d659b647363e30629d979e7635664aa18f60/src/adapters/opencode.ts#L556) 也确实调用导入导出，而不是直接写数据库。这支持按后端评估官方历史导入，不能推导出所有 CLI 都有同一 API。
- [`Store.transaction`](https://github.com/wormhole-cli/wormhole/blob/a868d659b647363e30629d979e7635664aa18f60/src/store/store.ts#L16) 以 cwd 哈希作为 thread ID，配合[目录锁](https://github.com/wormhole-cli/wormhole/blob/a868d659b647363e30629d979e7635664aa18f60/src/store/store.ts#L149)和 [journal 恢复](https://github.com/wormhole-cli/wormhole/blob/a868d659b647363e30629d979e7635664aa18f60/src/store/store.ts#L228)提交自有 events/thread。native 写入发生在分段绑定提交之前，不属于该文件事务；中途失败可能已有新 native 副本，但尚未登记。锁也不协调外部 CLI。此处是源码推导的失败窗口，本次未故障注入复现。

**PiDeck 取舍：**借鉴“新 native 副本 + 增量范围”和官方导入适配思路；不照搬一个 cwd 一条 thread 的身份，不把原生文件写入成功当成后端已经消费历史，更不自动合成工具成功/失败。若未来支持官方导入，仍需接入既有 segment、来源、投递状态和未知态核对。

### 4.5 Agent Session Bridge：持续同步多个原生镜像

已克隆 [`bohdanpodvirnyi/agent-session-bridge`](https://github.com/bohdanpodvirnyi/agent-session-bridge/commit/2604c7ab3f4b9704ae7c4b829a1eb450ee18566e)，固定提交 `2604c7ab3f4b9704ae7c4b829a1eb450ee18566e`。它覆盖 pi、Claude Code、Codex，是本次最接近“各原生客户端看跨工具历史”的样本，但使用持续写入镜像的方案 D，不覆盖 CodeBuddy。

- [`syncSourceSessionToTargets`](https://github.com/bohdanpodvirnyi/agent-session-bridge/blob/2604c7ab3f4b9704ae7c4b829a1eb450ee18566e/packages/core/src/runtime.ts#L1032) 在一个 `bridgeSessionId` 下维护每工具一个 mirror；读取源快照，过滤已导入项，根据源/目标 offset 与水位选择新增内容，直接追加各目标原生文件，最后保存 registry。它持续更新既有镜像，不是每次切换新建独立分段。
- 同函数的正式存储适配把 [`rename`](https://github.com/bohdanpodvirnyi/agent-session-bridge/blob/2604c7ab3f4b9704ae7c4b829a1eb450ee18566e/packages/core/src/runtime.ts#L1189) 实现为读出再覆写，因此 registry 更新并非原子替换；前面已写成功的目标文件，也不随最后 registry 失败一起回滚。仅靠稳定消息 ID 或最大水位，不能证明崩溃重试时没有重复追加，更不能协调源重写、分支切换或外部并发追加。本次没有运行故障注入。
- [`upsertCodexThreadIndex`](https://github.com/bohdanpodvirnyi/agent-session-bridge/blob/2604c7ab3f4b9704ae7c4b829a1eb450ee18566e/packages/core/src/runtime.ts#L322) 还直接写 Codex SQLite 索引，并忽略索引执行错误；其中硬编码 `approval_mode = never` 等权限/模型元数据。PiDeck 不应通过写私有索引制造可见性，也不能继承这些默认权限。
- [`convertCodexItemToNormalized`](https://github.com/bohdanpodvirnyi/agent-session-bridge/blob/2604c7ab3f4b9704ae7c4b829a1eb450ee18566e/packages/core/src/converters.ts#L436) 接受 message 和 `function_call_output`，其他独立调用类型返回 null；因此可能保留工具结果却丢掉对应调用。中间格式和目标文件看起来完整，仍不能宣称工具语义无损。
- [真实 CLI 往返测试](https://github.com/bohdanpodvirnyi/agent-session-bridge/blob/2604c7ab3f4b9704ae7c4b829a1eb450ee18566e/packages/core/test/e2e-real-commands.test.ts#L450) 主动调用同步函数，解析目标文件确认旧 token 存在，再要求目标回复一个新 token。这验证了文件搬运与一次恢复调用的设计，但没有要求目标回忆旧 token，不能据此证明模型实际读入历史，也不能证明安装后的自动 hooks 流程。本次未运行这些测试。

**PiDeck 取舍：**借鉴来源水位与回环过滤，并以该项目说明更完整的原生可见性确有实现路径；不采用直接改活跃原生日志/数据库、只靠物理 offset 判断覆盖、忽略索引错误或把有损转换称作完整迁移的方式。文件存在、列表可见、指定 ID 可恢复、模型读到历史、可继续执行应分别验收。

### 4.6 横向比较与本方案的最终选择

| 项目 | 产品内身份与切回方式 | 跨 Agent 上下文 | 原生可见性的机制/边界 | PiDeck 可借鉴部分 |
| --- | --- | --- | --- | --- |
| T3 Code | 稳定 app thread；兼容时复用 provider thread | 按目标覆盖范围交接，支持注入/内联及上下文边界 | 依赖 provider 原生 thread，不能由 app 历史推断 CLI 完整镜像 | 分层身份、覆盖范围、未知态、共享进程/子任务保护 |
| Relay CLI | Conversation + 每 Agent native ID | 自动切换主要传最近完成的助手回复；GPT 重放历史 | CLI resume；不同 backend 能力不同 | 小规模绑定、真实作者；不借自动发送与最佳努力保存 |
| OpenAI Agents SDK | Session 保存历史；应用维护当前 Agent，RunState 保存执行状态 | SDK 内共享历史或交接控制权 | 不生成三方 CLI 原生会话 | 历史、路由、委派、接管分别建模 |
| Wormhole | cwd 级 thread；新目标合成，切回复制为新 native ID | 同工具 payload 副本 + foreign 文本增量 | Claude/Codex 写原生格式；OpenCode 官方 import | 新副本与来源范围、按后端使用官方导入 |
| Agent Session Bridge | bridge ID + 每工具一个持续镜像 | 中间格式转换、追加及水位去回环 | 直接原生文件/索引写入；保真、事务、权限仍有缺口 | 评估镜像需求与分层验收；不采用其写入方式 |

由此形成三个层次的交付边界：

1. **首版必做：**稳定逻辑 ID、原生分段、普通加载、显式来源的有预算交接、可靠状态记录、源子任务门禁；与现有多 Agent 树和编排 worker 生命周期兼容。保持每次实际切换新建分段，普通恢复同段不重放交接。
2. **可另立方案：**切回复用旧 native ID，并维护增量覆盖/清空边界；或由具体后端官方导入 API 创建包含更多历史的新 native 副本。它们都继续归同一逻辑会话，不另造加载入口。需要先证明各后端能力，再讨论 UI 开放。
3. **不计入首版承诺：**各 CLI 看到全部其他 Agent 原始历史、活动会话实时双向镜像、未完成工具状态迁移、跨 CLI 自动接管原生子任务。现有样本没有为这些组合提供通用的无损、并发和未知态保证。

本次样本对 CodeBuddy 没有提供可直接复用的迁移证明。它是否持久落盘、列表发现、正常恢复及维持目标权限，仍须按本项目真实 ACP/原生 CLI 验收；不能用 Claude/Codex/OpenCode 的成功替代。

## 5. 数据与运行逻辑

### 5.1 三层身份与一个当前运行绑定

```text
普通会话 L（稳定 ID，普通列表、树和标签页中的同一个对象）
  ├─ 分段 S1 → pi 原生 P1：第 1–3 轮
  ├─ 分段 S2 → Codex 原生 C1：第 4–6 轮
  ├─ 分段 S3 → CodeBuddy 原生 B1：第 7–8 轮
  └─ 分段 S4 → pi 原生 P2：第 9 轮起（当前活动分段）
```

- `logicalSessionID`：沿用已有会话 ID，外部普通会话 URL/选择状态保持稳定。
- `segmentID`：一次后端激活区间，不是用户会话，也不是子 Agent。
- `nativeSessionID`：后端返回的真实 ID；pi 文件路径也属于绑定，不从逻辑 ID 猜测。
- 原生绑定键包含执行目标、driver、preset/profile 作用域、规范化 cwd、native ID。作用域记录非敏感身份或不可逆指纹，不记录 token、cookie 或整份环境变量。
- `activeSegmentID` 是唯一持久当前绑定。`s.backend`、`s.acpSID`、`s.File` 等运行字段由它装载，不能再反过来覆盖历史分段。
- 每个 segment 记录 backend、绑定、起止 turn 引用、原生来源位置、标题/模型快照和交接引用。模型和权限按目标原有配置选择，不强行映射成同名选项。

多条逻辑会话不能同时持有同一原生绑定的写权限。发现冲突时提示正在使用，保留只读历史，不启动第二个可写实例。

### 5.2 最小持久化布局

在现有宿主自有应用数据根下增加版本化存储，不写进用户仓库，也不改各 Agent 的原生文件格式：

```text
session-continuations/<logicalSessionID>/
  manifest.json                 # version: 1；分段、当前绑定、上下文边界、切换凭证
  segments/<segmentID>.jsonl     # 分段显示投影；追加、按需读取，不注入 Agent 状态
  blobs/<sha256>.json            # 大条目的完整显示快照；日志只存校验和与字节数
  handoffs/<handoffID>.json      # 所选历史、来源范围、预算/遗漏说明、发送状态
```

该布局由现有存储层解析；逻辑 ID 和 segment ID 必须经过已有安全文件名规则，不能接受任意相对路径。不要引入 SQLite、新的通用存储包或新依赖。

元数据单元已提供版本 1 的 manifest 与 handoff 读写原语，manifest 已接入普通启动加载，发送事务尚未接入。记录在 `store.dir/session-continuations/` 下按需创建；查询旧会话不会创建目录或迁移数据。ID 复用 `validPiSessionID` 并补充单路径分量与跨平台保留名检查，支持符合原规则的 Unicode ID；所有实际文件操作限制在 `os.Root` 内。同目录独占临时文件写完并同步后原子重命名，文件使用 `0600`、新目录使用 `0700`；单个元数据/交接 JSON 上限为 32 MiB，超限报错，不裁剪，分段显示投影不使用这个上限。

manifest 与 handoff 各有修订号；同一宿主 store 内以互斥与修订校验拒绝过期写入，实际保存与分段追加还获取同一数据根目录内的跨进程元数据锁。已有分段不能被删除、重排或改绑到另一原生身份；原生文件位置可更新，新的原生身份必须追加新段。交接请求、所选历史、来源和目标作用域首次保存后冻结，只允许后续更新投递阶段与原生 turn 确认；manifest 仅引用已落盘且来源/目标一致的交接。未知版本、未知字段、损坏记录或身份错配会报错并保护原文件，目录扫描同时返回其他可读记录与逐项错误。原生 writer 租约与实际运行适配仍分层实现，不能将元数据互斥作为后端请求已安全投递的依据。

分段投影单元已提供已结束 turn 的追加与分页读写，保留原 turn/step/tool ID、原生 entry 与 prompt 关联、历史问答结果、嵌套工具、图片及子代理引用；不保存待处理审批回调或准备状态。每行带版本、逻辑/分段 ID、连续序号和内容 SHA-256，同一 turn 的同内容重复保存为幂等操作，变更已冻结内容则报冲突。大于 256 KiB 的序列化快照先原子保存到自有 `blobs/`，日志仅记内容引用，超过元数据 32 MiB 上限的工具输出也能完整保存；完整快照不受旧 ACP 归档的裁剪规则影响。

分页游标绑定逻辑/分段 ID、序号、文件偏移及边界探针，拒绝错段、截短或边界变化后的续读；只在读取对应页时加载并校验大条目。单页最多 128 轮，宿主保留最多 8 段的追加索引，自己的追加更新索引，其他追加在核对边界后只扫描新尾部。未知版本、未知字段、顺序错误、校验失败或缺失内容返回明确错误；仍可返回此前完整可读的轮次，游标不越过错误记录。半写尾部保留原样并拒绝继续追加，不自动截断或静默跳过。该追加索引仍是进程内缓存；追加操作另持有跨进程元数据锁，不能将缓存视为原生运行租约。

这些文件含会话内容，属于会话数据：沿用设置备份的现有允许清单，**不收录到设置包**；诊断包的固定条目也**不收录正文、交接或原生路径**。后续如增加故障摘要，只可输出版本、状态和脱敏标识，不能直接打包这些文件。

普通启动先读取 manifest 并认领原生身份，再发布旧 pi 文件、ACP 归档和草稿。匹配要求核对执行目标、cwd、原生 ID 及原生路径；缺少路径/profile 证据的原生列表行不能只靠 SID 归并，ACP 归档还须命中已保存别名。归并只移除空闲的应用投影，不改原生文件、不接管编排 worker；标签页、收藏、标题、草稿与原生父子引用归回逻辑 ID。损坏或未知版本清单的目录 ID 保留为失败状态，不能经旧文件、归档或草稿入口退回可写会话。当前加载器在后台逐页读取各段显示投影，生成稳定且分段隔离的显示 turn ID，保留原 turn/native 来源；损坏时保留可读前缀并报告错误，旧原生预览和 ACP 整份历史回填不能覆盖它。发送事务尚未接入，因此此阶段已有 manifest 的会话只读，打开历史不会启动 Agent；没有 manifest 的旧会话保持原加载与发送行为。

事实所有权如下：

| 事实 | 唯一所有者 |
| --- | --- |
| 实际模型上下文、原生消息、工具执行 | 对应原生 Agent/其原生存储 |
| 分段顺序、逻辑 ID、别名、当前绑定、交接状态 | manifest 与交接记录 |
| 运行状态 | 现有 `turn.running()`；切换阶段只表示准备进度 |
| 正在执行的回复显示 | 现有后端事件归并到所属分段 |
| 已封存分段的 PiDeck 显示 | 有来源和范围的投影；是显示快照，不用来冒充原生会话 |

现有 ACP 归档和原生文件仍是兼容输入。新分段投影沿用已规范化的 turn/tool 结构、稳定 ID 和媒体信息，不能套用旧 ACP 归档的静默裁剪来声称完整保存。投影增量追加、分页读取；过大条目通过自有内容文件引用，不把整段时间线塞进一份受限 JSON。显示快照的完整保存不代表已迁移对应 Agent 的执行状态；来源无法恢复或内容无法保存时需明确标注缺失，禁止无提示丢弃。

新段首条原生 prompt 包含历史交接和本轮请求，PiDeck 的投影则分成交接卡片与用户原文。恢复原生历史时，凭已保存的 handoff、native turn 引用及内容校验归并，不能把包装又算成一条新的用户轮次；不能靠匹配某段提示词文本猜测并删除历史。身份或校验无法确认时保留原生内容并标记待核对。

写入顺序：交接和目标分段记录先持久化，manifest 最后通过存储层原子替换；落盘失败不发送用户请求。分段封存保存末尾消息/turn 引用，避免之后原生客户端的新增消息被错误插入已结束的时间区间。投影损坏时优先按来源恢复，无法恢复则保留可读段并提示缺失。

### 5.3 兼容旧会话

1. 没有 manifest 的旧 pi、Codex、ACP 会话，完全走当前加载路径。
2. 用户第一次在已有会话内切换时，按现有 ID 创建 manifest，把当前来源登记为 S1，保留所有旧文件。
3. 草稿、标签页、父子关系、收藏、重命名和已有关联仍归原逻辑 ID；不得为了新 schema 重分配这些 ID。
4. 存储有明确 `version`。未知更高版本只允许安全只读或显示不支持，禁止按旧 schema 覆盖。
5. 本方案不做启动时全量迁移，不批量复制原生历史，不删除旧 ACP 归档。

普通历史加载已在 `session_continuation_history.go` 接入待处理事务的只读核验：先读取显示 journal 的可读前缀，再在元数据锁下核对 manifest 修订，以及 pending handoff 的版本、冻结上下文/请求哈希、预算、源/目标绑定和阶段。交接缺失、损坏或身份不符时，仍显示可读对话，并通过现有会话通知与错误提示报告问题；catalog 仍认领逻辑会话及其原生别名，避免回落到可写旧会话。即使持久阶段为 `sending`、`completed` 或 `failed`，浏览历史也不推进阶段、不清 pending、不取得或释放原生/runtime writer，不启动或恢复 Agent。每段 journal 读完后，已提交的 `FirstTurn` 必须等于实际首轮，`LastTurn` 必须在已读轮次中；完整行截短、空日志和首轮引用不符也会保留可读历史并报告冲突。允许日志已落盘而末引用尚未推进、或首末引用尚未发布的正常中间状态，不把 `LastTurn` 强制当作物理末行，不截断或补写 journal。此读取会使用现有元数据协调锁，可能创建锁文件，不改写会话数据；不把分段 journal 与事务元数据的分步读取宣称为整体并发快照。自动恢复仍须由后续运行所有者先证明旧发送器及原生进程已退出，内核锁空闲不能替代退出证据。

普通启动发布逻辑会话之前，也在后台复用上述核验决定展示分段：没有 pending 时沿用 manifest 的活动分段；有 pending 时，只有已确认的 `accepted` 或 `completed` 才展示目标，其他合法阶段展示源。未能核验时不采用候选分段的原生绑定和分段标题；打开历史时仍核验并报告读取失败。该选择仅用于展示，不改变 manifest 的活动指针、别名认领、逻辑自定义标题、草稿或发送权限。

### 5.4 选择与发送状态机

用户空闲时选后端，只登记待选项，UI 显示“下一轮使用 Codex”。在用户发送之前，不创建原生会话，也不消耗模型调用。用户可改回当前后端并取消待选项。

发送触发以下事务：

1. **复查门禁**：已加载、无运行 turn、无待发送/重试、无停止中或删除中；不是受编排控制的 worker。检查当前 native 写入租约、执行目标与 cwd；源分段所属原生会话仍有子任务、待处理完成通知或自动续接时先完成这些工作，不能只凭前台回复结束就切换。判定放在实际发送/切换入口，覆盖 UI、HTTP 和自动化入口。
2. **准备**：冻结本次请求和原分段尾部，生成 `handoffID`、新 `segmentID`、持久 turn ID；保存原始草稿、附件引用、历史选择和 source boundary。准备阶段可显示为现有 turn 的 preparing 状态。
3. **启动目标**：通过现有 pi / Codex / ACP 启动流程创建目标原生会话，取得并校验真实 native ID、profile 和 cwd。新建失败保持旧绑定可用，草稿不丢失。
4. **绑定提交**：保存目标分段与 manifest，活动绑定切到目标。递增切换代次，使原 engine/ACP/history 的迟到回调只能更新原分段或被丢弃。
5. **发送**：将交接上下文与未裁剪的新请求组合为一次 prompt，原样附上本轮明确选择的附件；发送前落盘 `sending`。PiDeck 展示用户原文与交接卡片，不把整份隐藏上下文当成用户重新发了一遍历史。
6. **确认**：有后端可识别的 turn/消息确认时记录 `accepted`，后续事件只进入目标分段。结束后记录 `completed`。交接上下文和新请求是一次发送，不先发一轮“请读历史”再自动追加任务。
7. **收尾**：源后端仅在确认无本会话及共享后台工作后释放；不能为切换而终止整个 Agent 进程树。

拟议状态为 `prepared → target_ready → sending → accepted → completed`，另有 `failed`、`delivery_unknown`。所有状态带事务 ID、分段 ID 和 generation，不用时间戳作为唯一幂等依据。

- `prepared/target_ready` 且可证明尚未发送：可取消，恢复原活动绑定和草稿；留下的空原生会话记录为未使用，不自动删除原生用户数据。
- 发送前明确拒绝：记录未消费，允许用户修正后重试。
- 请求可能已被消费但确认丢失：进入 `delivery_unknown`，尝试以保存的 native ID/turn 引用恢复核对。不能自动再发，也不能自动换回旧后端执行同一请求。
- 协议没有可证明的去重/查询能力时，提示用户检查目标会话并选择后续动作。跨进程无法承诺通用 exactly-once；实现目标是未知时停住，避免自动重复执行。
- 目标已接受请求后源后台退出失败：保留目标结果，提示源待关闭；不得回滚业务结果再重发。

重启恢复同样按这些状态处理：已提交活动绑定正常恢复；未发送的准备态可恢复或取消；发送未知态先核对。不能统一丢掉切换事务再把草稿自动发送。

持久化状态机已在 `session_continuation_transaction.go`、`session_continuation_transaction_recovery.go` 与 `session_continuation_phase.go` 落地，当前仅供后续运行入口接入，不会自行启动原生进程或发送请求：

- `prepareContinuationSwitch` 重验 manifest 修订、待处理事务、来源活动分段、预算与历史/请求哈希，先保存冻结 handoff，再发布 manifest 的 pending 引用。每次证据检查返回后、写入之前都复查取消：第一次检查期间取消不保存 handoff；第二次检查期间取消保留已保存的 handoff，但不发布 pending 引用。同一 ID 的孤立 handoff 不自动复用；准备写入失败不能成为发送许可。首次 handoff 保存失败时，返回原 manifest，不附带未落盘的 handoff；handoff 已保存而 pending 发布失败时，返回已持久化的孤立 handoff 与原 manifest、pending 和实际修订，保留原错误，不将拟发布的 pending 当作成功回执。
- `bindContinuationSwitch` 接收适配层已经创建并核实作用域的真实 native 绑定。三后端都在元数据锁内核对完整 token 后、首次写 manifest 前，重新检查源文件、实时源会话能否切换及目标作用域；首次检查失败或取消时不发布目标分段。检查通过后先提交目标分段与活动 manifest，再次复核同一组实时证据并检查取消，才标记 `target_ready`。后一次复核失败或取消时返回已落盘的绑定和原 `prepared` handoff，保留 pending 与双侧 writer；适配层停止已启动的目标并确认同一进程退出，不授予发送许可、不回滚绑定或自动重建。首次 manifest 保存失败时，仅返回写入前读取的 manifest 与 handoff；manifest 已保存而就绪 handoff 保存失败时，返回已落盘的 manifest 与原 `prepared` handoff。两种保存失败都保留原错误和实际修订，不将未保存的目标绑定或 `target_ready` 当作有效回执，也不因此重试原生创建。两步之间中断时，恢复仍须取得有效证据后才补齐就绪状态，不重复创建目标。取消尚未发送的事务会回到源段并保留原始请求、未使用的目标段与所有原生文件。之后可从仍活动的 pi 源段明确发起新的交接；只有持久化 `failed` 能证明绑定目标未发送，且该目标没有投影或上下文引用时，才从新交接的历史和原生文件检查中排除该目标。准备、绑定及首次发送写入前会重新读取原失败记录并核对投影仍不存在；证据丢失或矛盾时停止，不沿用旧结论。不会删除旧绑定、复用旧请求或重发。
- `claimContinuationSend` 只有 handoff 保存成功后，才将返回快照更新为 `sending` 与新修订。保存失败时返回读取到的 `target_ready`、原 manifest、handoff 修订和原错误，不将拟写入的 `sending` 当作已取得发送许可或已投递回执。重开存储后仍须持有原生 writer 租约、匹配完整 token，并重新取得当前源运行检查结果；正常认领仍拒绝旧 token 和同一事务的再次认领，不自动重发。
- `advanceContinuationSwitch` 要求逻辑 ID、handoff ID、generation、manifest 修订与 handoff 修订组成的 token 全部匹配；进入 `sending` 必须通过 `claimContinuationSend`，同时持有覆盖源/目标原生绑定的 writer 租约并取得当前源运行检查结果。存储层同时拒绝阶段跳跃、终态重开、修改已确认 native turn ID，以及通过清空 pending 或切回源绑定遗忘未解决的投递。阶段校验或交接记录保存失败时，返回本次推进前读取的持久相位、native turn ID 与修订，保留原错误；不把拟写入的 `accepted` 当作有效确认。后续仍通过既有未知态与显式核对路径处理，不自动重发。
- `cancelContinuationSwitch` 是未发送事务的独立内部取消入口，通用阶段推进不能写 `failed`。调用方必须先阻止同一事务启动新目标；存储层在元数据锁内核对完整 token，仅在 `prepared/target_ready` 接受目标未启动、或该目标进程已回收且其在途操作已排空的被动证明。写入 `failed` 前和清除 pending、恢复源段前，都复核同一退出证明与取消信号。首次检查失败不改交接记录；取消记录保存失败时，仅返回保存前读取的持久相位、原 manifest 与实际修订，保留原错误，不把拟写入的 `failed` 当作取消成功或恢复源段的回执；`failed` 已落盘后证据失效或检查期间取消时，返回已保存的取消记录，保留原 manifest、pending 和活动绑定，不回滚或清除待恢复状态。之后仍须凭当前完整 token 和有效的被动退出证明，通过显式元数据恢复补齐收尾，旧 token 不能复用。进入 `sending` 后不能走此入口。该入口不负责停止进程、证明重启前的孤立进程已退出或接入普通界面。
- `finishContinuationSwitch` 是取消、失败恢复及三后端终态投影的共同元数据收尾。只有 manifest 保存成功后，才将返回快照更新为清除 pending 后的活动分段与修订；保存失败时保留最近已持久化的 handoff、原 manifest、pending 和活动绑定，返回原错误，不将拟清除 pending 或拟恢复源段的状态当作完成回执。显式失败恢复仍须使用当前完整 token 和有效被动退出证明；`completed` 仍须经目标适配层核对终态投影，不能通过通用元数据恢复收尾，不自动重发。
- 三后端终态投影保存目标上下文引用与 `completed` 时，只有对应保存成功后才更新返回的 manifest 或 handoff。manifest 保存失败时不发布拟写入的引用；manifest 已保存而 handoff 保存失败时，保留已落盘的目标引用与修订、原 handoff 相位和 pending，返回原错误，不把未保存的完成相位当作回执。已写入的投影日志保留，使用当前完整 token 显式重试存储时不重复追加，也不重发原生输入；原有作用域、终态证据、writer 和取消检查保持不变。
- `recoverInterruptedContinuationSwitch` 在补齐部分绑定的 `target_ready` 或将中断发送转为 `delivery_unknown` 时，只有 handoff 保存成功才更新返回相位与修订。保存失败返回恢复前读取的持久快照和原错误，保留 manifest、pending 与活动绑定；不把拟保存的就绪或未知状态当作已完成的恢复。重开存储后仍须提供当前完整 token 和有效的被动退出证明，不因前次失败跳过检查、重建目标或重发请求。
- pi 已绑定目标的私有运行句柄已接入这个入口：先核对绑定时的完整 token、当前事务及写租约，再关闭目标输入，仅在同一子进程实际退出且在途操作排空后恢复源绑定。租约正被使用、已有发送进入、token 失效或已确认发送时，不关闭进程；等待退出失败则保留待处理事务。CodeBuddy 与 Codex 已绑定目标的取消见后续条目；未绑定失败启动的取消见下项，普通界面调度仍未接入。
- pi 启动已经取得私有运行句柄、但失败时尚未发布目标分段，也可通过同一 `cancelUnsent` 显式取消。句柄保留原始启动 token；核对该 token，并占用原单用启动计划和 writer 租约，确认计划已使用、持久状态仍为同一 `prepared` 事务、目标选择匹配且目标分段尚不存在，再核对源原生绑定的写租约。只有没有在途操作，封闭输入并确认同一子进程实际退出及操作排空后，才写入 `failed`、清除 pending 并保留活动源段。计划或租约被占用、旧 token、持久状态已推进、租约失效或调用前取消均不触发退役；既有目标文件不因取消而被读取为新会话、重写或删除。保留所有已取得的 writer、原始请求和原生文件，不重新启动原计划或重发；尚未启动目标的取消见后续回执入口，其他无运行句柄目标及普通调度仍待接入；此处不证明后台全集或重启前孤立进程已退出。
- CodeBuddy 已绑定目标的私有运行句柄也已接入取消：保存绑定成功时的完整 token，核对当前事务、目标绑定与写租约；只有没有在途操作时才封闭输入、停止该目标并等待进程退出与操作排空，再调用存储层取消。陈旧 token、绑定失配、租约占用、已有活动、已发送或调用前取消均不停止目标；退役失败保留 pending 和 writer。取消不发送 prompt，也不改写源或目标原生记录，包括启动已写入的会话头。
- CodeBuddy 启动已取得私有运行句柄、失败时尚未发布目标分段的情况，也已接入同一 `cancelUnsent`。句柄保存原始启动 token，取消时同时占用原单用启动计划和 writer 租约，在元数据锁内核对完整 token、同一 `prepared` 事务、目标选择、目标分段尚不存在及源原生绑定的写租约；已有在途活动则拒绝退役。封闭原输入，确认同一子进程实际退出并且活动排空后，才写入 `failed` 并清除 pending，保留活动源段、原请求、所有已取得的 writer 和原生文件。初始化、原生 ID 或文件内容校验失败时，不把未通过校验的目标采纳为新会话，不删除或重写已有文件；旧 token、持久状态已推进、计划或租约占用、租约失效及调用前取消均不改变输入准入。旧计划不重新启动，也不重发 prompt；尚未启动目标的取消见后续回执入口；其他无句柄目标、重启前孤立进程退出证明和普通取消调度仍待完成。
- Codex 已绑定目标的私有运行句柄已接入取消：保存绑定成功时的完整 token，在当前事务、精确目标绑定和 writer 租约均匹配且无在途活动时，才封闭原生输入并停止同一目标。确认子进程实际退出和发送、终态保存操作全部排空后，调用存储层恢复源绑定；保留原请求、分段、原生文件和双侧 writer。正在发送、已确认或已完成的请求不能经此入口取消，拒绝时不关闭目标或重复发送；退役失败保留 pending。未绑定失败启动的取消见下项，普通界面取消调度仍未接入。
- Codex 启动已取得私有运行句柄、失败时尚未发布目标分段的情况，也已接入同一 `cancelUnsent`。句柄保存原始启动 token，取消时占用原单用启动计划与 writer 租约，在元数据锁内核对完整 token、同一 `prepared` 事务、目标选择、目标分段尚不存在及源原生绑定的写租约。失败启动原有清理会永久封闭输入并等待进程退出；显式取消仍须确认同一子进程实际退出且活动排空，才能写入 `failed`、清除 pending 并保留活动源段，不能仅凭计划已使用或未取得绑定 token 收尾。保留原请求、所有已取得的 writer 及源和目标原生文件，不采纳未通过作用域或所有权校验的目标，不删除或重写文件，不重启旧计划或重发 prompt。外来/陈旧 token、持久事务已推进、计划或租约占用、租约失效及调用前取消均不改变持久状态和已有输入门禁；已绑定目标只接受本次绑定的精确回执，部分绑定的显式取消见下项。尚未启动目标的取消见后续回执入口；其他无运行句柄目标、重启前孤立进程退出证明及普通取消调度仍待完成。
- 三后端已取得私有运行句柄、目标 manifest 已保存但就绪发布失败的部分绑定，现在也可通过同一 `cancelUnsent` 显式取消。句柄仅保留本次绑定成功的完整回执，或返回 token 与原始启动 token 相比只有 manifest 修订增加一次、handoff 修订不变的精确部分绑定回执；不从任意最新元数据补造回执。取消时仍核对完整 token、当前事务、精确目标原生绑定与双侧 writer，并且拒绝已有在途活动；只有永久封闭输入、确认同一子进程实际退出且操作排空后，才将原 `prepared` 事务取消为 `failed`、清除 pending 并恢复活动源段。缺少本次回执、旧或外来 token、绑定失配、writer 占用及调用前取消均不改变事务；未取得退出和排空证明时保留 pending。保留目标分段、冻结请求、原生文件及全部 writer，不重新创建目标或发送 prompt；该回执不构成重启后孤立进程的退出证明，也未接入普通界面调度。
- `cancelUnstartedContinuationSwitch` 已提供“目标尚未尝试进程创建”的内部取消入口。`prepareContinuationPiSwitch` 仅在持续持有原 writer 租约、首次成功发布全新交接后，为该租约保存完整 token 的内存回执；普通元数据准备、打开旧 manifest、未使用的命令计划、重取 writer 或应用重启都不能生成此回执。三后端均在同一租约锁内、紧邻实际进程创建之前同步消耗回执：pi 待输入、输出与错误管道全部准备成功，CodeBuddy 与 Codex 待输入、输出管道和错误缓冲准备完成。管道准备失败保留原回执，但单用计划仍标记已使用，不能重试；任一后端实际尝试进程创建后，即使没有返回运行句柄也不返还回执。同一原 writer 租约还会在这个边界记录 handoff ID；只要仍是这次交接，三后端均拒绝通过新建命令计划再次启动，且拒绝时不消耗新计划、不创建第二个进程。仅管道准备失败时不记录启动尝试，可用新计划正常启动和绑定。该记录只存在于原租约内，不构成重取租约或重启后的退出证明；已取得运行句柄的失败启动仍可通过原句柄明确取消，之后须重新准备新的交接。CodeBuddy 与 Codex 的共用启动器若输出管道准备失败，会在返回前关闭本次已创建的输入管道两端。pi 独立启动器若输出或错误管道准备失败，也会关闭此前已创建的输入管道两端，以及已创建的输出管道两端。两者均保留调用方自有流与原错误；释放这些传输资源不构成已启动目标的退出证明。前置校验拒绝则保留回执。三后端的启动检查器在实时源检查返回并通过 generation 校验后，再次核对准备时的工作目录及后端配置目录；初始检查期间若作用域改变，在消费单用计划、回执或交接启动记录之前拒绝，不创建目标进程。同一检查器也用于最终绑定前校验。取消时占用原租约，核对精确回执、完整持久 token、同一 `prepared` 事务、目标分段尚不存在及唯一源绑定和全部已取得写锁；随后继续持有租约以阻止新启动，经存储层重复检查后才写入 `failed`、清除 pending 并保留活动源段。原请求、附件、历史、分段、原生文件及 writer 均保留；旧回执不能取消下一次明确准备。已经尝试进程创建、丢失原租约或无回执时仍须其他可靠退出证明，不能从“没有句柄”“没有新文件”或锁可重取推断进程已退出；不自动重试或重发，也未接入普通界面调度。
- `recoverInterruptedContinuationSwitch` 是显式元数据恢复入口，必须传入当前事务的完整 token 和核验该事务原发送者及其原生进程已退出的被动检查。在逻辑运行锁及元数据锁内重读并核对 token，再核验退出；缺少证据、检查失败或取消均不写入交接状态，检查不得重入 store 或租约。能取得锁不等于旧进程已退出；普通历史打开和 UI 刷新仍不调用恢复。持久状态若停在 `sending`，只转为 `delivery_unknown`；未知态需要目标适配层提供正向 native turn 确认后才能进入 `accepted`，没有自动重发或回滚发送路径。`accepted` 与 `completed` 必须保留同一个非空 native turn 确认。
- 三后端显式离线核对在同一元数据锁内重验完整 token 后，才检查原发送者退出及目标作用域并写入 `delivery_unknown`；写 `accepted` 时也在锁内做最后一次检查，pi 和 CodeBuddy 同时重验本轮的原生文件观察，Codex 保留分页原生历史核对。CodeBuddy 的 ACP 响应和原生用户回执读取完成后，仍通过同一锁内检查才发布 `accepted`；等待元数据锁期间若命令、配置、绑定或输入所有者失效，则保留 `sending`、pending 和 writer，不采纳回执、不重发。检查失败或检查期间取消保留写入前的阶段，不写入原生记录，也不重发。
- 通用推进不能写入 `completed`，通用元数据恢复也不能仅凭 `completed` 记录与发送者退出证明清除 pending；两种情形都须由目标后端核对原生终态，持久化或复核历史投影后收尾，不重复发送。发送前取消或失败仍可持久化 `failed`，再清除 pending 并恢复活动源段；中断后可通过通用元数据恢复补齐此步。发送后的“明确未消费”不能凭普通错误字符串推断。

元数据写入以同一数据根目录下 `session-continuation-locks/<key-hash>.lock` 的内核文件锁协调多个 store 与进程，锁忙立即拒绝；不根据 PID、时间戳或超时偷锁，也不删除锁文件。Windows 使用 `LockFileEx`，Unix 使用 `flock`，关闭句柄或进程退出释放。锁键保守忽略大小写，防止大小写别名绕过同一目录的互斥；这可能让大小写敏感文件系统上的不同身份也相互等待。读取旧会话不创建锁目录，成功的元数据写入保持原有 CAS 与原子替换。

`acquireContinuationWriter` 在同一数据根目录内取得逻辑会话及原生 driver/profile/native ID 的写所有权；preset 和 cwd 不参与原生锁键，避免两个别名写入同一原生身份，已知原生路径还经绝对路径与符号链接解析取得路径锁。租约核对实际数据根与源/目标完整绑定，部分获取失败只释放自身句柄；运行适配必须从原生启动前一直保留到写入与进程停止得到确认，不能因前台回复结束就释放。该约束只协调使用这些锁的 PiDeck 实例，不覆盖不同应用数据根、未遵守锁的原生客户端或任意硬链接文件别名。

`claimContinuationSend` 在租约与元数据锁下核对 token、代次、当前源已加载/空闲、权限或待发请求、停止/删除/worker、已知原生后台任务计数、待投通知及自动续接；检查缺失、未知、失败或取消均不保存 `sending`。调用方必须在真实适配器的事件/命令保留区内提供当前检查，并保持该保留区直到实际写入结果确定；此原语本身不查询 CLI，也不执行请求。恢复还获取逻辑运行锁，拒绝把仍有所有者的发送标为未知；原所有者进程退出不代表其原生子进程已经停止，恢复调用方仍须证明这一点。

Codex 协议单元已新增 `session_continuation_codex.go` 与 `codex_turn.go`：目标通过现有 `thread/start`/`thread/resume` 返回真实 ID，并记录实际 cwd 与可用的原生路径；已取得源/逻辑租约的启动器可在得到新 ID 后通过 `continuationWriterLease.addBinding` 扩展目标锁，再发布目标绑定，扩展失败不释放既有源锁。`sendContinuationCodex` 核对目标客户端与 manifest 绑定，保留目标 turn、冻结目标设置，再在当前源检查通过后保存 `sending` 并调用 `turn/start`。Codex 私有运行句柄在实时源检查返回、尚未认领发送前，再次执行原作用域检查；检查中工作目录、配置目录改变，或原配置目录路径变成文件时，拒绝发送并释放本次 turn 保留，交接状态、源文件及双侧 writer 保留，目标连接不退役。检查中取消和检查错误仍保留原错误语义。句柄还在实时源检查后重新校验原生记录路径：Windows 在这项私有校验内通过文件句柄解析目录联接及 home 的实际位置，记录尚未创建时解析最近存在的祖先并保留后续路径；非 Windows 继续使用原路径解析。检查前或检查中联接转向 home 外部时拒绝发送，旧服务省略原生路径的兼容行为保留。这项校验不改变持久绑定、profile 身份或共享 writer 路径键，也不构成原生记录已可见的证明。收到含 native turn ID 的正向响应后，在接受状态落盘的元数据锁内复核准备作用域和已登记的原生绑定，再保存 `accepted`，不等整轮回复结束；私有运行句柄同时复核原生记录路径和未退役状态。响应返回前工作目录、配置目录、可执行路径、参数或原生绑定发生变化时，拒绝确认并退役连接，保留 `delivery_unknown`、pending 及双侧 writer，不发布原生 turn ID，也不重发。这项复核覆盖接受状态的确认边界。已接受请求的终态投影另向现有持久化入口提供独立检查，在元数据锁内、追加 journal、写 manifest、写 handoff 及清理 pending 前分别复核准备作用域、原生记录路径和原生绑定身份；任一检查失败均返回错误并保留最近的持久状态，不重发请求，也不回滚已经完成的写入。首个写入前发现变化时，保留原 `accepted`、原生 turn ID、pending 及双侧 writer，不追加投影。终态检查不重新要求输入准入或连接存活：原绑定和作用域仍有效的已接受工作，可以在连接退役或关闭后完成原有落盘；这不授予新请求发送权，也不证明后台工作全集已退出。目标终态即使是失败或中断也表示请求已消费，投递状态进入 `completed`，任务结果另行呈现。丢失确认、空 ID 或事件/响应 ID 矛盾进入未知态且连接立即拒绝复用；确认后断线/取消保留已接受记录，不自动重发。存储失败保留最近可证明状态并返回错误，恢复时继续保守核对。运行租约由启动器持有，只有观察到进程退出且原生后台工作已处理后才能释放；适配器不会自行释放租约。

Codex/ACP 共用传输已接入 [`external_agent_write.go`](../internal/workbench/external_agent_write.go)：`callContext` 的同一请求预算从等待写入串行区之前开始，涵盖 stdin 写入和响应等待。等待串行区期间取消或超时只撤销该请求，不关闭其他请求正在使用的 stdin；取得写入权后取消会关闭捕获的 stdin，打断阻塞写入。短写、写入错误或写入期间取消均退役连接，不补写、不允许后续记录接在未知前缀之后；pi 交接投递复用同一条取消写入实现，保留原有输入围栏。Codex 已保存 `sending` 后发生此类中断时仍保守保存未知投递，不重发、不释放源/目标 writer。关闭传输不是进程退出证明，仍须由调用方停止并确认退出；没有调用方截止时间的通知/权限响应仍沿用既有等待方式。

内部启动单元已新增 `session_continuation_codex_plan.go`、`session_continuation_codex_start.go` 与 `session_continuation_source_files.go`。`planContinuationCodex` 和原有启动流程共享实际命令构造：在准备交接前固定已解析的命令、最终子进程环境与工作目录，从最终 `CODEX_HOME`（未设置时为子进程的用户目录下 `.codex`）推导 `codex-home-<路径哈希>` profile，并显式固定解析后的 home。相对 home 按工作目录解析，已有祖先解析符号链接；规划不启动进程或创建 profile 目录。计划另存已解析的可执行路径和独立的参数副本，原有启动前、实时源检查后、最终绑定前及后续运行的作用域检查均拒绝这两项发生变化；原位修改参数数组也不能改变准备时的基线。初始检查拒绝时不消费启动许可；已经启动后才在绑定检查中发现变更时，保留原失败运行句柄及 writer，并沿用等待同一进程退出、操作排空后显式取消的逻辑。这项冻结不扩展到其他环境变量。这个 profile 证明 home 作用域，不证明 home 内的登录账号从未改变，也不读取或冻结凭据。

`startContinuationCodex` 在源逻辑/native 租约持有期间，重验 prepared token、源绑定、启动计划、文件观察与当前源运行检查，才启动新的 Codex 进程；初始化和 `thread/start` 支持取消。得到真实 ID/cwd 后核对已返回的原生路径属于准备好的 home，扩展目标租约，再在发布 `target_ready` 前复核实时源证据；一个启动计划仅能使用一次。启动失败会停止新目标并等待其进程退出，保留源租约和原生记录，不自动替换 native ID、取消事务或发送请求；停止超时返回错误，调用方仍须保留所有权。原生路径缺失时不据此承诺可发现或可恢复。

源文件观察必须在调用方完成原生历史导入后、生成交接包前捕获，并与该 manifest 修订绑定。当前检查所有既有分段的本地原生文件，包括已封存段：要求可读普通文件与完整换行尾部，保存文件身份、大小、修改时间及最后最多 256 字节的 SHA-256；启动前、启动后、发送预留内源检查前后重验，追加、截短、替换、尾部变化或作用域失配即拒绝。它保护已观察快照的变化，不独自证明投影已追上原生历史，不提供全文件篡改检测，也不锁住不参与 PiDeck 租约的外部 CLI。运行入口后续必须先导入原生新尾，再捕获观察并构造交接。

源会话的图内占用已在 `session_continuation_source_graph.go` 接入。`reserveContinuationSource` 读取真实 turn、启动/准备、发送/引导队列、待答权限、计划、目标自动推进、重试、附件及设置请求；空闲时固定 app/store/session 对象、源原生客户端、pi/ACP/history 代次、绑定和 manifest 修订。占用期间，普通发送、引导/队列修改与自动出队、目标续轮/恢复、重试/分叉、交互命令、启动及后端交接入口拒绝操作，保留草稿和本轮附件。释放必须匹配当前占用对象，旧释放不能清掉新占用；兄弟会话独立。

后台 `inspect` 在真实原生检查前后通过 `cx.Post` 读取当前图状态，检查期间出现请求、会话替换、绑定/修订或进程代次变化即拒绝；取消和应用结束也不进入发送。图内空闲不会设置 `BackgroundKnown`，缺少原生检查或原生检查仍未知时，持久事务保持 `target_ready`。当前 pi `get_state` 与已有子代理历史投影没有提供可依赖的“全部原生后台任务及待投通知归零”证明，不能用前台结束、历史为空或通知已显示代替它。这个图内占用封住应用的输入入口；底层 pi RPC 已另接输入预留，完整的原生事件/命令协调、后台证据与普通切换调用方仍待接入。

pi RPC 输入预留已新增 [`session_continuation_source_pi.go`](../internal/workbench/session_continuation_source_pi.go) 与 [`rpc_call.go`](../internal/workbench/rpc_call.go)。`reserveContinuationPi` 只接受没有待响应请求、资源重载或模型选项探测的连接，固定检查代次、原生 ID 和已落盘文件路径；预留期间仅所有者可执行只读 `get_state`，普通命令及无响应的 UI 回答在实际写入处拒绝。命令登记后、序列化期间出现失效或进程退出，也不能继续写入。任何事件、UI 请求、畸形记录或无归属响应会在 UI 回调前使预留失效，但不自动解除输入占用；释放须匹配所有者，旧释放不能清除新预留。

原生检查支持取消，单次响应预算 5 秒，并在响应后重验所有者及失效状态。只接受相同 session ID/文件、明确的 streaming/compacting 布尔值与非负消息队列计数，缺失、null、错误类型或响应命令错配均拒绝。当前安装的 pi `RpcSessionState` 没有完整的后台子任务/待投通知字段，因此即使这三个前台字段空闲，结果也保持 `BackgroundKnown=false`；组合持久事务测试确认不会推进 `sending`。这只是连接的输入预留和读取期间失效检查，不冻结原生事件或外部客户端，也不解决已有命令的原生 exactly-once、脱离父进程的子任务或后台归零证明。尚未接普通切换调用方，不能据此宣称 pi 已可安全切换。

pi 源准备协调已新增 [`session_continuation_pi_prepare.go`](../internal/workbench/session_continuation_pi_prepare.go) 的 `prepareContinuationPiSwitch`，仅用于已导入的本地活动 pi 分段。调用方先持有图/native 输入预留和源 writer，传入能证明完整后台任务及待投通知状态的实时检查；协调器在任何可能交回 UI 的检查之前复制当前请求的全部附件，核对逻辑修订、活动源绑定和连接代次，再同步完整原生历史，以同步后的修订和压缩/编辑后的有效上下文生成冻结交接包。整个准备预算为 30 秒；同步前后、保存 handoff 前、发布 manifest pending 前均重新检查实时源状态、原生连接所有权与前台队列，生成包后的两次持久化检查还核对源文件观察。检查在 writer/元数据锁内运行，不得重入 store 或 writer。成功返回 prepared token 和源文件观察，但不创建目标、不发送请求，也不释放输入或 writer；失败后的有效历史同步仍可普通重开，保存 handoff 后失去证据时保留未引用记录而不发布 pending，同一 handoff ID 不自动复用。真实后台证据适配与普通 UI 调用仍待接入；仅传入 `get_state` 检查仍因 `BackgroundKnown=false` 拒绝准备。

首次切换已有 [`session_continuation_pi_prepare_initial.go`](../internal/workbench/session_continuation_pi_prepare_initial.go) 的显式内部入口 `prepareInitialContinuationPiSwitch`，用于尚无逻辑 manifest 的本地 pi 会话。调用方先持有图/native 输入预留与源 writer，并提供完整实时检查；入口在第一次检查前复制当前请求的全部图片，在 30 秒总预算内先导入完整原生历史，再复用已有分段准备流程。`adoptContinuationPiWithCheck` 在读取原生历史前及暂存目录正式发布前，独立重查完整源状态、连接所有者及前台队列，发布前还再次核对源文件观察；检查可能持 writer/元数据锁，不得重入二者。发布前失去证据时只清理本次暂存目录，不暴露半成品。导入已发布而后续准备失败时，保留可普通重开的完整历史及已成功同步的修订，返回已知 manifest，调用方重新读取后通过 `prepareContinuationPiSwitch` 重试；不重新导入、覆盖已有/损坏目录或复用已保存但未引用的 handoff。成功只发布 prepared，不创建或发送目标，失败也保留输入与 writer；原生文件、持久化格式和普通加载规则不变，后台未知仍拒绝首次导入与准备，普通切换入口尚未开放。

pi 新目标启动已新增 [`session_continuation_pi_plan.go`](../internal/workbench/session_continuation_pi_plan.go) 与 [`session_continuation_pi_start.go`](../internal/workbench/session_continuation_pi_start.go)。`planContinuationPi` 复用普通 `startPi` 的命令构造，每次生成新的随机原生 ID，固定最终子进程环境、cwd、`--session-dir` 和 `PI_CODING_AGENT_DIR`；默认用户目录、相对路径及 `~` 路径均解析后显式固定，已有祖先解析符号链接。计划还独立保存可执行路径和参数副本，原有启动前、实时源检查后、最终绑定前及发送前置的作用域校验均拒绝这两项改变，原位修改参数数组也不能改写准备基线。初始准入拒绝不消费启动许可；绑定阶段已启动的目标保留原失败句柄，确认同一进程退出后，仍须通过原取消入口完成退役和活动排空核验。这项冻结不扩展到其他环境变量。profile 为 `pi-agent-dir-<路径哈希>`，只证明配置目录作用域，不读取凭据或证明账号未改变。规划不启动进程、不创建原生目录，也不允许无会话持久化的模型探测模式。

`startContinuationPi` 持有源 writer 租约，先核对 prepared token、目标作用域、源文件观察及实时源检查，才启动尚未接图事件的私有 pi 客户端。两次只读 `get_state` 核实全新 ID、明确为零的历史/待处理消息数、非 streaming/compacting，以及准备好的会话目录内尚不存在的绝对 JSONL 路径；第一次取得路径后立即预留输入，第二次响应必须命令匹配且路径一致，期间事件或异常响应使预留失效。扩展目标 native/path 租约后，才在绑定提交前重新核对源文件和实时源状态；不执行 prompt、恢复旧会话或修改原生文件。启动失败停止目标并等待进程退出，保留源租约；停止超时仍保留运行 handle 和输入围栏，调用方须继续持有所有权。启动计划不重复使用。

pi 目标启动的两次 `get_state` 和发送前的预留查询都用实际 `model` 核对冻结请求：即使纯文本也须有非空模型 ID/provider，缺失、null 或身份字段无效时拒绝。带图时另要求 `input` 明确包含 `image`；仅文本模型、未声明或能力字段类型异常均不能发送图片。纯文本不要求 `input` 声明。检查不使用普通模型列表缓存，不因启动时有合适模型就省略发送前重查；切换到另一满足本轮条件的模型仍可继续。启动检查失败沿用停止并确认目标退出的流程，不绑定目标，事务保持 `prepared`；发送前检查失败保持 `target_ready`，不申请发送许可、不写 prompt、不释放输入围栏或 writer，原请求及全部附件不变。原生用户记录含有图片不等于模型实际收到了图片；此门禁只核对模型声明，不能证明供应商解码、图片 MIME/尺寸限制或上下文剩余容量，也不代替真实看图验收。

当前安装的 pi 在首条用户消息前只返回预定文件路径，并不落盘空会话；因此启动单元只认领新身份及未使用路径，不能据此声称原生文件已存在或原生 CLI 已可恢复。此入口仍未接普通发送和图内事件绑定，也没有解决源后台任务和待投通知的完整证明；内部投递与终态保存见下文。

pi 内部一次投递已新增 [`rpc_continuation_prompt.go`](../internal/workbench/rpc_continuation_prompt.go)、[`session_continuation_pi_send.go`](../internal/workbench/session_continuation_pi_send.go) 与 [`session_continuation_pi_receipt.go`](../internal/workbench/session_continuation_pi_receipt.go)。`continuationPiRuntime.send` 持有源/目标 writer，先重查仍为空的目标、绑定和输入所有者，再在原生输入预留内核对源观察、作用域及实时源状态，持久化 `sending` 后只写一次冻结的 `History + Request.Text` 和完整本轮图片。序列化在发送许可前完成；实际写入前再次核对所有权、取消及事件失效。发送总预算 10 分钟，取消会关闭捕获的目标 stdin，打断大附件导致的阻塞写入；短写或取消也消耗本次写入许可，不自动补写。

当前 pi 的 prompt 响应只有 disposition，没有原生 entry ID；仅 `started` 可继续核对，`queued`、`handled`、缺失字段或错误响应均不算正向确认。适配器等待匹配响应和 `agent_end`，支持二者任意先后；事件只触发一次原生文件读取。读取前先复核运行句柄未退役、准备时的命令及目录作用域和已存在记录的路径；原生请求校验通过后，在保存接受状态的元数据锁内再次执行同一复核，不重入 store 或 writer。复核失败沿用连接退役和 `delivery_unknown` 处理，保留 pending 及双侧 writer，不重发已写请求。严格核对 version 3 身份、cwd 和当前分支，要求恰好一个 user entry 的文本及每张图片的顺序、MIME 和原始字节与冻结负载一致，文件读前后未变，才以该原生 user entry ID 保存 `accepted`。请求被扩展改写、缺失或存在多个用户请求，以及缺失/损坏原生文件，均不能用 RPC request ID 或事件冒充原生确认。

写入尝试后该连接持续保持 prompt 围栏，旧输入所有者释放也不能重新开放普通命令。异常响应、断线、取消、原生确认不足或确认保存失败会退役连接，并尝试将仍为 `sending` 的记录保守保存为 `delivery_unknown`；元数据仍无法写入时保留最近可证明的 `sending` 及错误，原发送进程确认退出后再由恢复原语转为未知。不重发、不自动释放源/目标 writer，也不把关闭 stdin 当成进程退出，调用方仍须通过运行 handle 停止并观察退出。成功仅表示原生请求已确认：pending 保留，不冻结终态显示快照，不据此宣称模型任务完成；终态保存由下述独立入口执行，普通发送、图内事件和真实源后台证据仍待接入。

pi 确认后的终态保存已新增 [`session_continuation_pi_projection.go`](../internal/workbench/session_continuation_pi_projection.go)。`continuationPiRuntime.complete` 持有原运行输入围栏及源/目标 writer，在 30 秒预算内核对作用域、发送代次、匹配的 started 响应与结束观察、双修订 token 和 accepted 原生 user entry；重新严格读取原生当前分支，核对冻结请求及全部图片，只接受最后助手消息的已知终态（stop、length、error、aborted）及完整可解释的显示历史。工具未结束、未知状态/内容、其他用户请求或原生文件变化均拒绝收尾。此操作不启动进程、不恢复执行、不发送输入，也不将前台结束视为后台归零。

存储先验证全部既有 journal envelope/blob 是相同完整前缀，再逐行同步追加原始回复、推理显示、完整工具结果和可见提示卡片，重验运行所有权及原生文件后发布分段首末引用和最后非空模型，最后保存 `completed` 并清理 pending；失败/中断回复保留各自任务状态。写入失败保留最近可证明的事务 token 和 pending，允许重新核对已落盘前缀后只补存储；不同快照、半写 journal 或缺失旧 blob 不自动修复、覆盖或截断。收尾成功也保留输入围栏与 writer，调用方仍需确认进程退出后释放；离线 pi 恢复调度尚未接入。

[`session_continuation_pi_handoff_display.go`](../internal/workbench/session_continuation_pi_handoff_display.go) 对首条原生用户消息统一做显示映射：原生文件继续保留交接包装，PiDeck 显示恢复冻结的原请求 ID、文本及完整附件名称/类型/字节，并保留真实 native entry 来源。终态保存、后续原生追加同步和原生上下文与 journal 核对共用此映射，避免正常重读被误判为历史改写；逻辑边界引用该首条请求时映射到真实 native entry。模型上下文仍按原生有效内容投影，不以显示映射改写原生文件。

pi 显式离线核对已新增 [`session_continuation_pi_reconcile.go`](../internal/workbench/session_continuation_pi_reconcile.go) 的 `reconcileContinuationPi`。调用方须先证明旧发送器及其进程已经退出，再取得源、目标 writer，并提供必需的 `senderStopped` 检查回调；内核锁本身不是孤立子进程退出的证明。入口以 30 秒总预算核对双修订 token、当前目标分段、完整绑定、数据根及冻结的配置目录/cwd/会话目录。退出检查会在状态推进前、原生请求确认前及 journal 同步前后重复执行，不得重入 store/writer；缺少或失去证明时保留最近已证明的状态、pending 及已同步证据。这里只使用准备计划来固定读取作用域，不执行其中的命令、不启动或恢复 pi，也不向原生会话发送输入；新的规划 ID 不会替代已绑定的原生 ID。

`sending` 先保存为 `delivery_unknown`。严格只读 version 3 当前分支，唯一用户消息的交接文本、原请求、全部图片顺序/MIME/字节与冻结负载相同，文件前后未变，才以原生 user entry ID 保存 `accepted`；缺失、损坏、改写或多个用户消息保持未知，已有确认 ID 不能更换。只有请求而无完整终态、工具未结束或存在未知内容时，返回保留确认的状态及错误，pending 不清理，也不从静止的文件推断运行中或已完成。完整终态沿用同一严格投影与 journal 前缀核对流程，只补齐存储；已保存 journal、manifest 或 completed 后的中断可继续收尾，不覆盖不同快照、半写记录或缺失旧 blob。核对和发布前继续检查作用域及同一次原生文件观察，成功和失败均由调用方保留 writer。此内部入口尚未接普通启动恢复调度或历史预览，仍不证明完整原生后台任务/通知归零，不能代替真实 CLI 验收。

[`session_continuation_pi_retire.go`](../internal/workbench/session_continuation_pi_retire.go) 提供持有私有运行句柄时的 `retire` 与被动 `senderStopped`。发送及终态保存登记整个活动，包括管道关闭后的元数据收尾；退役先永久关闭新活动入口、同步撤销输入权限，再关闭该进程 stdin，打断持 client 锁的阻塞写入，沿用现有停止逻辑等待 `cmd.Wait` 回收。最多等待 6 秒，只有子进程已回收且全部活动结束，才提供可重复的离线退出证明。超时保留围栏、pending 和双侧 writer，后续可继续等待，但不能重新发送；调用前已取消则不启动退役。输入预留的 get_state 检查及私有 prompt 在实际写入前也核对撤销状态。退出检查不取 store/writer 锁、不触发进程操作；该证据只覆盖当前句柄及其子进程，不证明分离后台任务、所有后代或应用重启后孤立进程已退出。普通启动恢复和源后台/通知证明仍待接入。

旧 pi 历史首次接入已新增 [`session_continuation_pi_history.go`](../internal/workbench/session_continuation_pi_history.go) 与 [`session_continuation_pi_adopt.go`](../internal/workbench/session_continuation_pi_adopt.go)。`readContinuationPiHistory` 严格核对本地 version 3 原生文件的 ID、cwd、UTF-8、时间戳及 parent 树，沿最后磁盘记录的祖先链只导入当前分支；原生 user entry ID 成为分段 turn 来源。保留原请求、全部图片原始内容、工具输出的首尾空白和完整大输出，失败/中断状态分别保留，不使用普通预览的图片数量或解码限制裁剪存储。

首版持久化转换已支持当前活动分支中格式可验证的 `compaction`、`context_edit`、`branch_summary` 与 `custom_message`。新增 [`session_continuation_pi_display.go`](../internal/workbench/session_continuation_pi_display.go) 将完整显示历史与模型上下文分开：先验证当前有效上下文，再保留未经编辑或压缩裁剪的原始已完成对话；压缩/分支摘要和 `display=true` 的扩展消息通过现有提示卡片转换，作为 `System=true` 的独立显示记录保留完整内容、原生 entry ID 及可显示的图片，不计为新增用户轮次；`display=false` 的扩展消息不进入显示 journal，仍按原生语义参与交接。编辑只影响模型上下文，不改写原始显示记录。分段首末引用按实际 journal 行保留，末尾提示卡片不会抹掉最后已知模型。

首次导入不会借压缩点跳过原始历史检查：活动分支中已被压缩范围排除的摘要、编辑和扩展记录仍核对结构、来源引用与可解释内容；缺失/未来引用、未知条目或角色、system 指令、损坏内容，以及原始请求/工具未完成时拒绝发布。不在当前祖先链的旧分支不混入显示或交接；未更改原生文件、现有 manifest 或持久化版本，仍复用已有的暂存、原子发布和源重验流程。

pi 原生追加历史的同步已新增 [`session_continuation_pi_sync.go`](../internal/workbench/session_continuation_pi_sync.go) 的 `syncContinuationPi`。入口在 writer 租约及逻辑会话元数据锁下核对指定修订、无 pending 交接、最新活动分段为 pi、绑定及数据根归属；严格读取原生当前分支，确认已有 journal 是完整显示历史的逐行相同前缀，核对所有旧 envelope 和 blob 后才追加新完成轮次及可见提示卡片。旧回复、卡片或分支改变，原有行插入/删除/重排，引用缺失，损坏或半写记录均拒绝，不覆盖、不截断旧数据，也不自动重建缺失的已提交 blob。

追加沿用逐行同步落盘，再发布该分段首末引用、最后非空模型及新 manifest 修订；其他分段和逻辑上下文边界保持原样。重复同步不重复写行或增加修订，只有原生编辑/隐藏上下文变化时刷新源文件观察而不改显示 journal。中途写盘失败可留下已完成的相同前缀，错误不返回可用源观察、不推进 manifest；重新打开后必须先核对该前缀，才能继续追加或只完成元数据收尾。分段首末引用及模型先在独立的分段切片中更新，只有 manifest 保存成功后才发布返回快照；保存失败返回原持久 manifest、原修订和原错误，不附带未落盘的引用或模型。已追加的 journal 前缀保留，使用当前修订重新核对并显式同步时不重复追加或重写原生文件。源文件在读取及写入后重验，返回观察供交接和发送前再次核查；这不能阻止外部 CLI 写入，也不证明后台任务归零，运行调用方仍须预留原生输入。当前仅提供内部同步入口，未自动接普通加载或发送。

pi 模型上下文读取已新增 [`session_continuation_pi_context.go`](../internal/workbench/session_continuation_pi_context.go)，与普通完整历史共用严格 version 3 祖先链读取和前后源文件检查。`readContinuationPiContext` 按原生最新压缩点选择摘要、保留范围及后续记录，旧压缩摘要不重复贡献；边界缺失或指向未来时明确拒绝。只应用所选范围内的上下文编辑，最后一次编辑生效，null 删除，不复活被压缩或删除的内容；字符串形式的助手/工具替换内容按原生语义规范成文本块，保留原生来源 ID 与工具元数据。

分支摘要、压缩摘要和扩展消息保留各自角色，不伪装成用户请求；扩展消息即使 `display=false` 也保留其模型可见性，普通扩展状态不进入上下文。未知条目、角色、内容或摘要附带的 system 指令明确拒绝。此读取结果只表示原生模型上下文，不覆写完整显示历史、不写盘、不调用模型。

原生上下文交接已新增 [`session_continuation_native_context.go`](../internal/workbench/session_continuation_native_context.go) 的 `buildNativeSessionHandoff`。该运行入口先校验指定 manifest 修订、读取完整 journal 并核对逻辑上下文边界，再逐一读取 pi 分段的当前原生祖先链：把未编辑的原始消息重建成完整显示快照，与已持久化 journal 逐条核对请求身份和内容。原生新增轮次、切换分支、消息改写、文件或投影缺失/损坏时，明确要求先同步历史，不退回旧投影生成交接；只新增压缩/编辑记录且原始消息仍一致时，交接使用原生当前有效上下文。核对也覆盖已经持久化的提示卡片，旧卡片被改写、隐藏、删除或重排时拒绝；旧 journal 尚未包含的新提示卡片可贡献原生模型上下文，但不会借交接构造自动替换旧显示快照。

有效上下文的来源精确到分段和原生 entry ID；摘要、扩展消息以 `nativeRole` 和 `quotedNativeContext` 署名，不伪装成用户请求，普通原生消息保留原角色，工具输出仍走不可信命令结果摘录规则，不转交推理或旧图片内容。完整 journal 不删减、不改写；压缩或编辑删除后的空上下文不回退到旧消息。预算与哈希继续使用同一实现，包含来源/包装及 JSON 转义后的历史容量不超过 16 KiB，当前请求和本轮附件不裁剪。

逻辑新上下文边界先在完整 journal 验证，再按原生分支顺序过滤有效上下文；保留消息被原生压缩省略时也不复活。边界所在分段的压缩/分支摘要缺少可核对的覆盖范围，保守省略，避免引用边界前内容；边界信息仍写入交接包装。返回所有原生文件的观察供启动/发送前重验，构造末尾再次核对源变化和 manifest 修订。原有 `buildSessionHandoff` 是只读持久投影的底层构造入口，不能替代 pi 运行路径的上述核对。这仍是内部生成单元，尚未接普通切换/发送，也不证明后台任务或待投通知归零。

`adoptContinuationPi` 在现有逻辑/native writer 租约及元数据锁下检查目录和身份冲突，在自有 `session-continuation-staging/` 内写齐 journal、内容文件和 manifest，再重验源文件观察，通过同一数据根内的目录重命名发布完整逻辑会话。错误或取消只清理本次暂存目录，不覆写原生文件、已有逻辑记录或损坏目录；未完成发布的暂存不进入启动 catalog。该入口尚未接自动迁移或普通切换；运行调用方仍须预留源输入并证明真实空闲，完整磁盘历史本身不证明原生后台任务和待投通知归零，租约也不由转换器自动释放。

Codex 终态回复投影已新增 `session_continuation_codex_projection.go` 与 `session_continuation_codex_projection_store.go`。协议读取线程只按原生 thread/turn 归属累积显示数据，不执行磁盘写入；确认前的事件保留各自 turn ID，只重放正向响应确认的那一轮。提前到达的其他 turn 完成通知不能占用目标完成槽，文本去重也按 turn/item 隔离；匹配终态封口后忽略迟到内容。只有同时取得确认 ID 与原生终态，才冻结完整文本、推理显示、工具顺序/输出和最后已知工具状态；断线的部分回复不伪装成完成轮次。投影保存本轮用户原文与附件，使用已确认 native turn 来源，不把交接包装再次计为用户历史。

终态提交在 writer 租约、元数据锁和当前双修订 token 下核对原请求、附件、分段及 native turn：先同步追加幂等投影，再提交分段首末引用，最后推进 `completed` 并清理 pending。原生失败或中断也可完成投递收尾，其任务状态单独保存；写入失败保留最近可证明的确认状态和 pending，不能重发输入。已写 journal 或分段引用后的中断可仅重做元数据收尾，不能覆盖不同内容的已冻结轮次。

Codex 显式恢复入口已新增 `session_continuation_codex_reconcile.go` 与 `session_continuation_codex_history.go`。调用方必须提供 `senderStopped` 被动检查，证明旧发送器及其进程均已退出，并持有源、目标 writer 租约；缺少检查时直接拒绝，内核锁释放本身不是退出证明。检查在阶段推进、独立读取进程启动、每次历史 RPC 前后、原生请求确认，以及 journal 同步、分段引用、完成状态和 pending 收尾处重复执行；失败保留最近持久阶段、pending 与双侧 writer。检查可能在 plan、writer 和元数据锁内执行，不得重入 store 或租约。恢复使用冻结 home/cwd 的独立读取进程，只执行初始化、`thread/read` 和完整分页的 `thread/turns/list`，不创建、恢复执行或发送原生请求。读取前后核对 thread ID、cwd、已保存路径与 home；分页重复 ID、循环游标、摘要视图或读取失败均明确拒绝，不静默截取固定轮数。总读取预算 30 秒，每次 RPC 最多 10 秒。

持有原始 Codex 运行句柄时，`retire` 永久关闭新发送入口，同步撤销该连接的所有原生写入权限，再关闭 stdin 并停止子进程；普通调用、仍在准备或排队的写入以及迟到的权限回复，都在实际写入前检查撤销状态。已经开始的阻塞/部分写入由关闭 stdin 打断，不能据此重发或宣称未投递。发送活动计数覆盖原生发送、终态投影与元数据保存；已取得可信终态的保存可继续收尾，`senderStopped` 只有同时观察到子进程被实际回收、全部发送活动结束才通过。退役总等待最多 6 秒，超时保留永久输入围栏、pending 和双侧 writer，可再次等待而不启动替代进程；调用前已取消则不改变输入权限。该被动检查可用于显式恢复的必需退出证据，不重入 store 或租约，也不证明分离后台任务、全部后代或应用重启后无句柄的孤立进程已经停止。

`sending` 先转为未知投递状态。已有确认 ID 时，只核对该轮；未知时，须在完整分页历史中唯一匹配冻结的交接文本、用户原请求及本轮图片内容，才能记录正向确认。缺少历史、多个匹配或图片被转成无法核对的本地路径时，保留 pending，不据此重发。原生仍为 `inProgress` 时仅保留 `accepted`；只有已识别终态和可完整解释的历史内容才补齐投影、首末引用并收尾。未知历史项、工具状态或未结束工具不能被改造成成功；已冻结 journal 则保留原来的模型、流式布局与内容，仅重做元数据收尾，不被原生历史的重建结果覆盖。退出证明在 journal 同步后丢失时保留已写快照；在 `completed` 后、pending 清理前丢失时，可在重新证明退出并核对原生终态后仅补收尾。此时缺少既有快照或首末引用、原生仍在运行或与快照状态冲突均明确拒绝，不重建丢失的完成证据。

恢复进程在成功、失败后均停止并等待退出；停止超时仍返回进程 handle，调用方须保留租约直到确认退出。此入口尚未接普通启动自动调用，不是浏览历史时的副作用，也不证明原生后台任务、通知已全部停止或外部 CLI 没有并发写入。

CodeBuddy 新增 [`session_continuation_codebuddy_plan.go`](../internal/workbench/session_continuation_codebuddy_plan.go) 的内部启动规划。复用实际 ACP 命令构造，固定可执行文件、参数、完整子进程环境和规范化 cwd；按最终环境中最后生效的 `CODEBUDDY_CONFIG_DIR` 确定候选配置目录，空值或全空白时使用子进程用户 home 下的 `.codebuddy`。相对路径以子进程 cwd 解析，字面 `~` 不展开，`CODEBUDDY_HOME` 不替代该变量；固定规范化配置目录后生成非凭据 profile 标识。规划及重验不启动进程、不安装 CLI、不创建配置目录，也不读取凭据或改写已有原生数据；命令、参数、环境、后端选择或 cwd/profile 改变，以及目录不可用时拒绝使用。

目录语义依据本机缓存中 CodeBuddy 2.188.1 的静态源码核对，未确认当前实际运行版本。定制产品的 `dataLayout.configDir.userDirName` 可优先于环境变量，规划本身仅产生候选作用域，不证明账户身份。

[`session_continuation_codebuddy_start.go`](../internal/workbench/session_continuation_codebuddy_start.go) 已提供内部启动绑定：持有源写锁，核对持久事务、冻结命令、源文件和实时源状态后，一次性启动私有 ACP；只执行 `initialize` 和 `session/new`，要求协议版本 1、声明 `loadSession`，带图请求还要求声明图片输入能力。冻结实际子进程 cwd，不根据原生列表的路径猜测身份；启动前只记录候选项目目录的文件名，收到新 native ID 后，要求对应 JSONL 是该目录中新出现的普通文件，拒绝旧文件、子 Agent ID、缺失文件、目录重定向和不匹配的元数据。项目目录编码按原生 UTF-8 字节限制与长路径哈希规则生成，不扫描其他 profile 寻找兜底文件。

CodeBuddy 空会话可能只创建零字节文件，或仅写 `session-meta`；启动器允许这两种情况，元数据存在时校验 session ID 与可用的 cwd，拒绝已有消息及未知记录。发布 `target_ready` 前再次核对源状态、配置作用域和目标文件观察并取得目标写锁。失败时等待目标进程退出，超时保留运行句柄；不释放源/目标写锁、不自动重建或发送 prompt，也不自行补写原生头。新建响应、实际子进程 cwd 与新文件出现共同支持启动绑定，不代表空文件自带身份头，更不证明原生 CLI 已能列出或恢复它。目标实际模型的图片处理、终态保存和 CLI 恢复实机验收仍待实现。

[`acp_continuation.go`](../internal/workbench/acp_continuation.go) 与 [`acp_continuation_prompt.go`](../internal/workbench/acp_continuation_prompt.go) 已接入该私有启动连接的输入预留。取得真实目标绑定后固定连接、native ID 和运行代次；普通 call、通知及直接写入在实际输入处受围栏约束，已开始准备但尚未写入的普通请求也不能越过预留。首条 prompt 前的任何原生消息使预留失效；发送后只放行同 native ID 的合法更新，匹配响应由私有调用接收。重复/无归属/畸形响应、其他会话更新及宿主工具请求均保守拒绝。权限请求仅在本次领域发送显式提供专属处理器时接入下述通道；默认入口仍拒绝，不沿用其他后端的批准或普通 ACP hooks。

[`acp_continuation_permission.go`](../internal/workbench/acp_continuation_permission.go) 为 `sendWithPermission` 提供本次 prompt 所属的权限通道。请求必须属于固定 native ID，带非空 tool ID、唯一选项 ID 及已知的 allow/reject once/always 类型；最多串行处理 128 个请求，每个最多 32 个选项，同一请求 ID 不得重复，同时只能有一个未决请求。只有处理器明确选择原请求提供的 option ID 才发送 selected；空选择只发送 cancelled，处理器错误或未知选项封连接并保留未知投递。未决权限期间收到 prompt 终止响应、并发权限、外来消息或无归属宿主请求均拒绝，不能跳过待决批准生成完成事实。

权限回复复用本次发送的总预算和输入串行区，在实际写入前重查当前 owner、输入撤销、未决 ID、终止状态和取消；阻塞/短写不能补写或重发 prompt。`retire` 在安排 stdin 关闭前同步撤销输入权限，堵住退役门禁关闭与管道实际关闭之间的回调窗口。处理器收到独立请求副本及 `Done`/context；取消、断线、输入失效或退役后结束等待，迟到回调只进入废弃的本地结果槽，不再拥有原生写入权。调用方仍须按逻辑会话和代次绑定权限 UI 并通过 `cx.Post` 回到图；本轮只接内部运行链，尚未开放普通 UI。发送器等待期间仍持有 writer，处理器不得重入 writer 或调用重入该锁的存储操作；忽略取消的 UI 回调可暂存活，但不会阻塞发送活动收尾或进程退出证明，也不能代表原生任务仍在执行。该通道不改写目标权限配置、不自动选择 allow，也不处理宿主文件/终端请求。

一次投递先把冻结交接文本、当前请求及完整图片序列化为独立记录，再持输入写入权执行调用方的持久 `sending` 申请及源/目标重验。申请失败不写入，围栏保留；申请成功即消耗本次许可，随后取消、事件失效、阻塞/短写或断线都不能复用或补发。成功与失败均保留普通输入围栏，连接退役不等于进程退出，也不释放源/目标写锁。该传输原语仅识别匹配响应的已知 `stopReason`，不把 ACP 终止响应当作原生 user entry 确认，不设置 `accepted/completed`、清除 pending 或改写原生历史；领域层的原生请求核对与终态保存另见下文。

[`session_continuation_codebuddy_send.go`](../internal/workbench/session_continuation_codebuddy_send.go) 已接入私有启动句柄的领域发送。持有原 writer，核对 token、目标绑定、运行代次及输入所有者；持久 `sending` 申请内，在实时源检查前后重新核对冻结命令与配置目录、源文件和新目标文件。申请成功后只写一次冻结请求；已知 ACP 结束响应仅触发原生请求检查。只有新目标 JSONL 内唯一用户记录的 native entry ID、session ID、绝对 cwd、完整交接文本与本轮请求及图片都一致，才保存 `accepted`。不把传输 request ID 当作 native entry ID。

[`session_continuation_codebuddy_receipt.go`](../internal/workbench/session_continuation_codebuddy_receipt.go) 与 [`session_continuation_codebuddy_receipt_content.go`](../internal/workbench/session_continuation_codebuddy_receipt_content.go) 严查完整 UTF-8 JSONL，逐行上限 32 MiB，拒绝半写、重复 ID、外来身份、未知记录/角色/内容及多个用户记录；核对前后检查文件身份、大小、mtime 和尾部观察。按缓存 CodeBuddy 2.188.1 静态源码识别完整原文或完整 `<user_query>` 包装，不调用会删除注入标记、裁剪空白的普通预览转换器。图片按原顺序核对 `image_blob_ref` 的 SHA-256、MIME、大小和固定 home 下的 blob 路径，并读取比对全部字节；原生追加的独立或合入包装的 `<image_local_path>` 仅允许对应 home 的 `clipboard-images` 文件，逐张比对实际字节，拒绝目录重定向、越界引用、丢失或改写图片。原生启动规划会把最终 `CODEBUDDY_CONFIG_DIR` 固定为规范化 home，因此这里不扫描系统临时目录兜底。其他原生改写、额外注入、不同版本格式或图片处理降级不能据此认领请求。

申请前失配保持 `target_ready` 且不写 prompt；申请后取消、阻塞/短写、断线、协议异常或无法证明原生请求时退役输入并保存未知，不补发。确认保存失败时同样封连接；若未知状态也无法落盘，保留 `sending`，由进程退出证明后的恢复处理。成功与失败均保留源/目标 writer 及 pending；本入口不生成终态投影、不宣称回复已完整保存、不开放普通切换，也不改写原生记录或附件。

[`session_continuation_codebuddy_projection.go`](../internal/workbench/session_continuation_codebuddy_projection.go) 与 [`session_continuation_codebuddy_projection_native.go`](../internal/workbench/session_continuation_codebuddy_projection_native.go) 已接入该私有句柄的 `complete`。必须仍持有同一 writer、输入所有者和代次，并保有本轮实际收到的 ACP 结束原因；仅扫描到用户请求或仅收到 ACP 响应都不足以清除 pending。原生文件必须包含唯一匹配用户 entry、请求身份连续的线性父记录链，以及末尾匹配 `requestId`、`rootRequestId`、父记录、时间及 `stopReason` 的 `acp-terminal-state`，其 `skipRun/acpTerminalState` 标记须完整。该终态字段依据缓存 CodeBuddy 2.188.1 的 `createAcpTerminalStateItem` 静态定义实现，尚未证明当前真实 CLI 在对应调用路径必定按此格式落盘；缺少或不同格式时保留 accepted，等待后续明确兼容与恢复，不能自行补造结束事实。

已识别格式会保留原用户请求和全部原图、逐条助手文本/思考、完整工具参数和结果、模型、开始/结束时间、取消状态及原生错误结构。文本支持原生字符串、单个文本块及有序文本块；大输出沿现有 journal/blob 路径保存，不用普通预览的截断转换器。未知记录/内容、额外注入、工具结果无对应调用、重复/未完成工具、分支/外来归属、终态后新增工作均拒绝保存。尚未识别的多模态结果及未知结构的 `providerData.toolResult` 补充内容出现时同样保留 accepted 并明确报错，不能丢弃后宣称完整。`session-meta/ai-title` 只作为身份已核验的非对话元数据，不生成额外用户轮次；本单元不汇总用量/费用。

[`session_continuation_codebuddy_projection_tool.go`](../internal/workbench/session_continuation_codebuddy_projection_tool.go) 已识别 `providerData.toolResult` 中的纯文本 `title/content/error`。先完整保留主输出，再按字段顺序附加非空且不等于主输出的全文，并标明原生字段来源；相同正文不重复。`content` 可为原字符串、有序文本块或序列化块数组，文本块只接受明确的 `type: text` 和非 null 文本；已识别图片/blob 引用按下文读取完整原图，不能当作普通文本保存。未知字段、结构化错误、工具元数据及未识别的多模态仍拒绝。非空补充错误保留原文并把原本 completed 的工具标为 failed，不改写已有失败/取消状态，也不替代原生轮次终态。大补充文本沿现有 blob/journal 完整保存；显式离线核对与保存重试复用相同转换，不生成新的原生输入。此格式依据缓存 CodeBuddy 2.188.1 的静态定义与临时文件测试，仍需真实版本验收。

[`session_continuation_codebuddy_projection_image.go`](../internal/workbench/session_continuation_codebuddy_projection_image.go) 已读取工具主输出（字符串或文本对象内的序列化块数组）及补充 `content`（块数组或其序列化字符串）中的 `image_blob_ref`，保留文本/图片顺序、原生引用元数据与图片索引，完整原图另存到工具的 `Images`，复用现有 journal/blob 格式。主输出和补充字段完全镜像同一组块时只保存一份图片。严格核对 SHA-256、声明 MIME、正数大小、文件身份与全部字节，仅接受同一配置 home 下 `blobs/<hash-prefix>/<hash>.<mime-ext>` 的规范绝对路径；拒绝目录重定向、越界、丢失、改写和未知字段。单图及整轮工具原图合计上限均为 32 MiB，超限报错保留 accepted，不截断原图。快照同步前后重新检查原生附件的作用域与完整字节；失败保留 pending 和已同步证据，恢复附件后可只补保存。成功重开历史不再依赖原生 blob 文件，显式离线核对复用相同规则。此单元不验证图片解码或模型能力，内联 `image_url`、未知多模态及其他未识别结构仍拒绝；格式依据缓存 CodeBuddy 2.188.1 静态源码与临时原生文件测试，尚未替代真实 CLI 验收。

保存时复用逐帧/逐 blob 的 journal 前缀核对，先同步完整显示快照，再保存分段引用、completed 与清除 pending；同步快照后、分段引用落盘后及 completed 落盘后、清除 pending 前，均重新核对取消状态、当前运行或退出检查、原生文件观察和已读取附件；活句柄另由原检查器核对输入所有权。任一复核失败时返回最近已落盘的 manifest/handoff，保留 pending 和原生确认 ID，不回滚已写 journal 或元数据，也不重发请求。仅在证据重新验证通过后，已同步快照才可在同一活句柄下重试补齐元数据，不重复行、不重新发送。冲突快照、半写 journal、额外行或缺失 blob 均保留现场报错，不覆盖修复；任一步失败保留最后可确认的事务状态。此入口不改写原生文件、不恢复/启动进程、不释放双侧 writer；进程退出后的显式核对另见下文，普通启动恢复尚未接入。

[`session_continuation_codebuddy_reconcile.go`](../internal/workbench/session_continuation_codebuddy_reconcile.go) 已提供 `reconcileContinuationCodeBuddy` 显式离线入口，要求调用方提供旧发送器及其进程已退出的检查回调；仅取得内核锁或发现连接关闭不构成退出证明。入口持有规划与双侧 writer，在 30 秒总预算内核对数据根、双修订 token、目标分段、完整选择和规范化配置目录、cwd、原生项目目录与 native ID 文件路径，拒绝子 Agent ID、越界路径及变化的启动作用域。退出检查不得重入 store/writer，且会在请求确认与快照同步前后重复执行；本单元尚未提供普通启动时孤立进程的退出证据采集或恢复调度。

离线核对不执行规划中的命令，不执行 initialize、load、resume 或 prompt。持久 `sending` 先转为 `delivery_unknown`，完整唯一用户记录及全部图片核对通过、同一次文件观察未变化，才保存 `accepted`，已有原生确认 ID 不能更换。只有严格归属的线性终态链和已知结束原因才能补存完整显示快照；离线无需已经丢失的 ACP 响应，但不省略原生终态证明，活句柄的 `complete` 仍要求其实际 ACP 结束原因匹配。只有请求、缺少/未知终态、未完成工具或不支持的内容时保留 accepted 与 pending，不从静止文件推断完成。

离线保存沿用相同 journal/blob 前缀核对与同步顺序；已同步快照、已发布分段引用或 completed 后中断时可只补元数据，不能重复行、覆盖冲突、截断半写记录或修补缺失 blob。退出证明丢失、作用域或文件变化立即返回错误，已同步的证据保留；成功和失败均不释放 writer、不改写原生记录或附件，也不重发请求。

[`session_continuation_codebuddy_retire.go`](../internal/workbench/session_continuation_codebuddy_retire.go) 新增活句柄的 `retire` 与被动 `senderStopped` 检查。发送和终态保存从进入到退出（包含管道关闭后的元数据收尾）都登记运行活动；退役先永久关闭新活动入口并同步撤销私有输入权限，再关闭该私有进程的 stdin 打断持有 client 锁的阻塞写，沿用现有停止逻辑等待子进程回收。退役等待最多 6 秒，只有 `exited` 已关闭且所有已登记活动结束，才可给离线核对提供可重复的退出证明；只关闭连接、只观察子进程退出或超时都不算。超时保留退役门禁、pending、最后事务状态与双侧 writer，后续只能继续等待或离线核对，不能重新发送；调用前已经取消则不启动退役。退出检查不获取 store/writer 锁、不触发进程操作，可直接用于上文显式离线核对。该证据只属于当前活句柄及其子进程，不证明所有后代已退出，也不能处理应用重启后失去句柄的孤立进程；普通启动退出证据采集与恢复调度仍未接入。

以上描述截至第 204 单元的内部适配与当时限制。后续本机 pi/Codex 的普通 `submitTurn`、选择器、源运行时保留及当前目标普通续聊已接通，见下一节；CodeBuddy 普通切换、重开恢复和目标容量/供应商附件组合仍待完成。独立测试进程与夹具不能替代 Codex CLI、pi 或 CodeBuddy 实机验收，也不能据此宣称跨真实后端的 exactly-once 投递。

### 5.4.1 保留源运行时的普通切换与扩展边界（实施中）

**当前路线只修改 PiDeck 的扩展及宿主适配，不修改 pi 源码或 RPC 协议，不安装或替换用户 CLI。** 下文第 40 轮起的原生工作登记与冻结内核属于已停止的研究记录；`runtime/pi/patches` 保留为历史证据，不是本功能的运行依赖或后续维护要求。

#### 已接通的本机普通流程

核对 T3 Code 提交 `c67f103eaed4dc6ca56f91cdd7024b1f6a3acec2` 后，取消了“所有后端切换都必须先全量冻结 pi”的过宽前提。独立目标不接管源原生会话，也不因切换停止源进程；需要复用、重启或退出同一源运行时的路径仍不能借此绕过原门禁。

- [`chooseSessionAgent`](../internal/workbench/session_agent_handoff.go) 对已加载的本机普通 pi 或本轮活跃 continuation 记录下一 pi/Codex 选择，保持逻辑 ID、标签和草稿；尚不创建进程。其他 ACP、远程及不支持的来源沿用关联会话流程。
- [`submitContinuationSwitch`](../internal/workbench/session_continuation_submit.go) 在实际发送处核验信任、前台工作、权限、队列、worker 及特殊运行模式，复制请求和附件，将源进程转为已注册但不进入项目列表的原分段所有者。首次以已提交的应用显示快照建立 manifest/journal，并核对原生文件头身份；后续从已提交的分段 journal 生成预算交接。
- [`prepareRetainedContinuation`](../internal/workbench/session_continuation_retained.go) 使用显式、仅在内存有效的 retained source 证据，绑定源逻辑/分段/原生身份与代次。它允许源原生文件继续追加，不伪造 `BackgroundKnown`，不将此证据持久化为重启后可重放的许可。原来的全冻结/文件不变检查路径保持严格。
- 目标沿用既有事务、独立原生绑定、writer 和一次发送适配器；切回 pi 也创建新的原生分段。pi 目标只有在持久 completed、活动目标、原生确认和输入所有权全部匹配后，才清除一次发送围栏，继续承接该分段的普通消息。
- [`continuationPiOwner` / `continuationACPOwner`](../internal/workbench/session_continuation_callbacks.go) 将已排队的源事件、增量、UI 和权限按原运行代次路由到隐藏所有者。源结果只追加原分段，不覆盖目标运行中的视图；完成后从分段 journal 合并显示。源通知打开逻辑聊天，隐藏所有者不成为新聊天或新标签。
- 取消目标不会自动重发或停止保留的源。已观察到原生确认时保留 accepted 和原生 turn ID；未确定投递继续保留围栏。显式关闭整组时，等待活动目标、全部保留源、在途操作和 journal 写入排空后才释放 writer 并移除隐藏所有者。

当前普通流程仅覆盖本进程存活期间、以本机已运行 pi 起步的 pi → Codex → 新 pi 及各活动目标的普通续聊。独立 Codex 初始来源、CodeBuddy 普通接线、重开/重启恢复、跨全部原生文件删除以及 A1–A18 完整实机验收仍未交付。已落盘会话重开保持只读，不能用旧发送器创建错误原生身份；单文件删除被拒绝，避免丢失多段数据。

#### 扩展只读预检

本轮新增 [`pi-deck-continuation.ts`](../extensions/pi-deck-continuation.ts)，随既有内置扩展加载。它只使用公开的 `registerCommand`、会话身份、`isIdle()`、`hasPendingMessages()` 和 `ctx.ui.setStatus()`：

1. RPC 模式的 `session_start` 发布版本 1 可用提示；其他模式不发布，关闭时清除提示。提示只用于发现，不代表完整能力。
2. 宿主先读取并核验 `get_state` 的原生身份及前台状态，再用 `get_commands` 确认恰好一个同名命令且来源为扩展。未确认时不发送 `/pideck-continuation`，避免未知斜杠命令落入模型输入。
3. 宿主为每次预检生成独立请求 ID，通过现有 `prompt` 调用已确认的扩展命令；扩展以 `setStatus` 返回版本、请求 ID、session ID、原生路径及前台状态。宿主同时要求 `disposition: handled` 和匹配的状态回执。这是只读控制通道，不追加会话记录或模型消息。
4. 输入占用期间仅放行该轮精确的发现及预检命令；错误版本、身份或请求错配、缺字段、重复/迟到回执、过程事件和关闭均拒绝。其他事件仍使源占用失效，不因预检而放开普通输入。

扩展回执固定声明 `backgroundKnown: false`、`freezeSupported: false`。宿主也保持 `BackgroundKnown == false`，不会将前台空闲或预检成功转换成全冻结路径的 prepare/claim/send 许可。上述保留源路线使用独立的所有者与生命周期证据，不依赖此预检声明全局空闲；普通聊天不以新能力为启动条件。

核查的本机 pi 为 `@earendil-works/pi-coding-agent` 1.8.0。其公开 API 未提供全部后台所有者、待投通知的枚举或原子冻结；`sendMessage` 可直接追加自定义消息，`appendEntry` 直接写会话，单个输入钩子不能阻断这些路径。本仓库的 [`delegations`](../internal/workbench/delegation.go) 与 `sessionDelegations` 也只是显示投影，不能证明全部后台工作已归零。启动还保留用户自行加载的扩展，不能仅凭工具名称或 PiDeck 已展示的 Agent 计数声明完整覆盖。

需要停止、替换或复用同一源运行时的后续能力，仍须明确受管工作、通知落盘、关闭与退出边界；不能从保留源的成功推导这些操作安全。未知扩展的自主回写能力没有被证明冻结，本轮没有签发冻结凭据，也未使用私有对象替换或全局禁用用户扩展。重启后失去活句柄的退出证明和恢复调度仍待实现；A1–A18 仍是最终验收目标。

真实 pi 1.8.0 的隔离验证连续执行两次预检，核对原生身份、零模型消息及会话文件未改写；夹具覆盖忙状态、发现失败、回执错配、重复/迟到、事件和输入围栏。命令及结果见[阶段进度](SESSION-BACKEND-SWITCHING-STATUS-2026-12-07.md#6-现有验证证据能说明什么)。

#### 已停止的原生研究记录

以下保留第 40 轮开始的实现与验证，描述当时源码，不代表本机已安装能力，也不改变当前扩展路线。

第 40 轮首个原生单元：在官方 pi `v1.8.0` 基点 `867444aa64f64a5dd69efe74a620530fa5fd37ea` 上，本地分支 `pideck/session-continuation-work` 的提交 `41df6a3eea491533645095f73913f69fb6132f49` 新增 `SessionWorkCoordinator`。任务、待投通知、自动续接在调度前通过所有者登记；同一工作项在三种阶段间原子转换，不暴露先删除再新增的假空窗。冻结先同步封住协作入口，再读取真实会话 ID、原生路径、运行代次与前台状态并核验已登记工作；凭据绑定版本、随机 token、完整身份和覆盖修订。覆盖或身份变化使凭据失效且保持封闭，只有匹配原凭据的显式释放可恢复入口，旧释放不能解除新占用；没有 TTL 或断线自动解封。关闭生命周期后不能重新开启，现有工作计数保留到其自行结束，不冒称任务或进程已经退出。

`AgentSessionRuntime` 在真正替换/销毁前、异步 teardown 之前关闭旧协调器；成功更换后使用新会话的代次，取消更换保留原实例，创建失败不重新开放旧实例。实际会话永久带有一个尚未审计的 `session-core-and-extensions` 所有者，所以即使登记计数为零也不能签发有效生产冻结凭据。PiDeck 的 `BackgroundKnown` 和普通切换门禁均未放宽。

第 41 轮原生接线单元（提交 `bbb2a9c0548b4b89c7be3fe4fb109a2c830cb327`，父提交为上述 `41df6a3…`）：协调器改由 `AgentSession` 在构造时拥有，runtime 共享同一实例，直接使用 SDK 会话也不会绕过这批入口。普通 `prompt`、`steer`、`followUp` 与自定义消息在第一个异步输入钩子、扩展命令或认证预检之前同步登记任务；整次运行以续接登记覆盖准备、模型/工具运行、自动重试与继续、压缩、收尾边界及异步 `agent_settled`。收尾期间排队的 prompt/自定义消息另持续接登记，直到实际执行结束，不能因前台先变成 idle 或调用方提前返回而出现假空窗。正常、错误与取消路径在原操作结束后释放登记，销毁先永久关闭入口，但不清掉尚未结束的工作计数。

第 41 轮仅将 `agent-session-input-and-runs` 声明为受管所有者；没有改变原生队列、消息持久化或排列行为。真实队列、下一轮/待提交自定义消息、Bash 与收尾状态参与保守空闲核查，但不替代完整所有者登记。

第 42 轮待投消息接线单元（原生提交 `0ac180fa09d0385d94a8d4cd52b5aa91e7d3f8a0`，父提交为上述 `bbb2a9c…`）：为 `AgentSession` 自己保管的 `nextTurn` 与运行中 `triggerTurn: false` 自定义消息增加受管所有者 `agent-session-deferred-custom-messages`。每次入队前同步登记一项通知，按真实消息对象区分相同内容；队列被取走、运行准备或投递失败、下一轮消息正在经过原生追加前的扩展/公开事件时，登记都不会提前消失。只有原生 `SessionManager.appendCustomMessageEntry` 成功返回条目 ID，才释放对应通知；上下文专用消息随后仍按原有顺序发送公开事件，下一轮消息仍走原有 Agent 事件和原生追加路径。

`clearQueue()` 继续只清原有 steering/follow-up 队列，不清上述两类消息或它们的通知。批量追加中途失败时，已成功项释放，失败及尚未追加项继续阻止冻结；即使原队列数组已经被取空、会话关闭，也不能用清零登记伪造完成。不新增自动重排、重投或失败恢复策略；已脱离队列却未成功追加的工作保持保守阻塞，显式恢复能力仍待后续处理。这里确认的是原生追加 API 成功，不改变它已有的内存会话、首轮缓写或磁盘写入语义，也不新增 fsync 保证。

第 43 轮底层队列接线单元（原生提交 `18b22e30b96417a4cb8521ce3e3d2d56ceef2864`，父提交为上述 `0ac180fa…`）：`Agent.observeQueuedMessages` 在没有活动运行时绑定单个生命周期所有者，先完整接管原有 steering/follow-up 两个队列，再接收实际入队前的同步登记；接管失败回滚本次已建登记，原消息不被消费，拒绝替换现有所有者。每次入队独立持有工作句柄，同一个消息对象重复入队也分别计数。下一批预览仍遵循原有模式，不用预览批次冒充全部队列。

`AgentSession` 将 `agent-session-agent-queues` 声明为受管所有者。队列取出只把通知转交投递阶段，经过扩展与公开消息事件后，必须等对应 `appendMessage` 或 `appendCustomMessageEntry` 成功返回条目 ID 才释放；显式清空仅释放仍在队列中的项，不触及已取出批次。批量中途追加失败、未由这条路径持久化的消息角色、会话关闭都不会把尚未保存的通知清零；后续无关请求不自动重投失败项。保留原有排队模式、消息身份与顺序、公开事件和原生追加行为，也不扩大原生追加 API 的持久化保证。该登记接口依赖协作回调不抛错、不重入队列，不是第三方代码沙箱。

第 44 轮底层直接运行接线单元（原生提交 `8892cfb2beae7369b88bc18543edeead85cf54f7`，父提交为上述 `18b22e30…`）：`Agent.observeRuns` 在没有活动运行时绑定单个生命周期所有者，拒绝替换现有所有者。`AgentSession` 通过受管所有者 `agent-session-agent-runs` 为每次底层 `prompt/continue` 同步登记任务；直接 SDK 调用也先取得准入，再规范化输入、核查续接历史或取出 steering/follow-up 队列。关闭后拒绝不会消费原队列、改变历史或开始模型请求；与已有运行冲突的调用沿用原拒绝行为，不取得或释放已有运行的登记。

底层登记持续覆盖真实运行、原生消息追加以及所有等待中的运行事件监听器，直到该次调用正常、失败或取消后的完整收尾结束才释放；`abort`、`clearQueue` 或会话关闭不提前清掉活动运行。普通会话入口、续接与底层运行分别保有自己的登记，重试进入模型期间可同时有两项任务，不能用前台 idle 或单个事件推断全部结束。该接口依赖受信协作回调，不包含独立导出的底层循环或第三方自行启动的后台工作，也不改变原生追加 API 的持久化保证。

第 45 轮缓存预热接线单元（原生提交 `dd3eb5def597d227726c6373c92c6588f595842c`，父提交为上述 `8892cfb…`）：`CacheWarmer.observeWork` 仅在没有当前预热或尚未返回的旧刷新时绑定单个生命周期所有者。`AgentSession` 将支持该协作接口的实际预热器绑定到 `agent-session-cache-warmer`，成功后才声明该所有者受管；没有该接口的旧式自定义预热器保持原有使用方式，但明确为未核实覆盖。

新预热在清除旧任务、读取配置或安排定时器之前同步取得续接许可；定时等待持有续接登记，扩展决策、模型请求、用量追加和预热回调期间转为任务登记，安排下一次预热时再转回续接，不出现删除后重建的空窗。取消、模式变化、前台收尾或销毁可以取消定时器并请求中止，但扩展或供应商的异步等待尚未真正返回时，即使状态已显示 inactive，也保留原任务计数。替换与回调重入按原预热实例分别持有登记，不让旧任务释放新任务；关闭后的新启动或再次调度拒绝准入，不重新开放协调器或开始新的模型请求。沿用原缓存策略与用量追加语义，不增加终止任意后台工作的保证。

第 46 轮 Bash 执行与结果接线单元（原生提交 `4b6c06fe5ffc3e37123f42aba57824253e58d6ab`，父提交为上述 `dd3eb5d…`）：`AgentSession` 将 `agent-session-bash` 声明为受管所有者。`executeBash` 在读取 shell 配置、执行操作及流式回调之前同步取得任务许可，覆盖执行器全部异步收尾；取消或销毁请求中止不等于操作已返回，并发命令各自保有登记。配置或执行失败且未产生结果时释放对应任务，不留下活动控制器。

取得结果后复用同一许可转为待保存通知，不删除后重新准入；会话已关闭时保留该许可的原任务阶段，仍允许已接受的结果收尾。扩展直接调用 `recordBashResult` 则在构造或排队前同步取得通知许可，关闭后的新执行或新结果拒绝进入。每个结果按实际消息对象持有登记，只有对应原生追加成功返回条目 ID 才释放；待模型收尾保存、追加失败、清普通消息队列、取消或关闭均不会清掉尚未保存的结果。保持原 Bash 字段、队列顺序与原生追加行为，不增加 fsync、后代进程退出或失败批次自动恢复保证；原有部分批次失败后的重试语义没有在本单元更改。

第 47 轮上下文操作接线单元（原生提交 `b807614448a64d71f881e86ec709570e1fe9bd38`，父提交为上述 `4b6c06f…`）：`AgentSession` 将 `agent-session-context-operations` 声明为受管所有者。手动 `compact` 在首次等待 `abort` 之前、`navigateTree` 在读取目标及修改分支之前同步取得任务许可；复用同一工作包装器，原有普通输入和运行默认仍使用原所有者。登记覆盖准备、认证/摘要模型、扩展钩子、原生追加、上下文刷新和异步收尾，前台已显示 idle 的失败回调或 `session_tree` 回调尚未返回时也继续持有；重入导航各自登记，不由外层调用提前清除。

关闭或销毁拒绝新上下文操作，不先中止其他任务、读取目标或修改原生记录；已接受操作仍持有登记，直到其原有成功、失败或取消路径真正退出。请求中止不等于摘要供应商已经返回。保持原压缩算法、导航分支、取消结果、自动压缩与原生追加语义，不扩大磁盘持久化保证，也不新增失败自动恢复。

第 48 轮扩展生命周期接线单元（原生提交 `bf10407f842ab833ce9e5635843e44b6eca13ea8`，父提交为上述 `b807614…`）：`AgentSession` 将 `agent-session-extension-lifecycle` 声明为受管所有者。`bindExtensions` 在修改绑定或调用扩展之前、`reload` 在原有状态检查及首次异步等待之前同步取得任务许可。登记覆盖旧扩展关闭、设置与资源重载、运行时替换、启动前回调、新扩展启动、资源发现/扩展及提示重建；即使前台显示 idle、旧运行时已经失效或会话请求中止，仍持有到整次调用实际退出。

重入绑定独立计数，外层返回不会释放尚在等待的内层；错误沿用原有传播及扩展错误回调，工作包装器仅在原操作退出后释放，不声称部分失败已回滚。关闭或销毁后拒绝新的绑定、重载和普通输入，已接受的生命周期操作仍可按原流程收尾。保留原有重载顺序、未绑定会话行为及原生追加语义；这里管理的是已等待的生命周期调用，不是扩展自行启动的任意后台工作。

第 49 轮扩展命令执行接线单元（原生提交 `5e02885664ce8610a19428a9b95b4c8f4a99c920`，父提交为上述 `bf10407…`）：`AgentSession` 将实际选中扩展运行时的命令执行绑定到受管所有者 `agent-session-extension-exec`。`pi.exec` 保留原有扩展有效性检查，并在读取执行选项或进入执行器之前同步登记任务；取消信号、扩展失效、会话关闭或销毁均不提前释放，必须等原执行 Promise 真正结束。关闭或冻结后拒绝新执行，不读取选项、不启动子进程，也不释放既有冻结凭据。

扩展工厂在会话构造前已启动且尚未结束的执行，按实际所选运行时一次性接管；已完成项不计数，部分接管失败仅回滚本次登记并保留原执行，允许显式重新绑定同一所有者，拒绝转交另一会话所有者。重载后的新旧运行时分别保有工作，旧 API 仍按原失效规则拒绝新调用。没有改动执行器、原生记录或扩展 API 格式；不把执行返回后的任意扩展异步代码、未被会话选中或被加载器丢弃的运行时、分离后代进程视为已受管或已退出。

第 50 轮扩展事件回调接线单元（原生提交 `e439e3b0ef363c0443c7b28120c459174c2c81a6`，父提交为上述 `5e02885…`）：`AgentSession` 将实际所选扩展运行时的 `events.on` 回调绑定到受管所有者 `agent-session-extension-events`。每次回调在进入处理器之前同步取得任务许可，直到处理器及原有错误报告路径退出才释放；递归或相同数据的多次触发分别登记。事件总线仍同步返回且不等待异步处理器，原有错误通道、宿主监听器与同次 emit 的监听器快照语义保持不变。

工厂阶段已经开始且尚未结束的回调按实际所选运行时接管；部分接管失败仅释放本次新建登记，同一所有者可显式重试，拒绝改绑其他所有者。取消订阅、清空总线、扩展失效、重载、会话关闭或销毁均不提前释放已接受回调；新旧运行时的活动分别保留。冻结或关闭后拒绝新处理器执行，沿用原扩展错误报告路径，不自动解除冻结。此处不覆盖处理器自行启动却未等待的任务，亦不把未选中或被加载器丢弃的运行时视为已受管；没有改动公开事件总线或扩展 API 格式。

第 51 轮 MCP 注册变化接线单元（原生提交 `a1eaa665d7ce3670edc0ebd0a9d47fc7683fd832`，父提交为上述 `e439e3b…`）：`AgentSession` 在实际所选运行时安装变化监听器之前，将其登记表绑定到受管所有者 `agent-session-extension-mcp-changes`。登记表在注册/替换读取条目及修改之前、注销确属当前扩展的条目之前同步取得任务许可；`mcp_servers_change` 派发另行在创建上下文和执行处理器之前取得许可，覆盖全部异步处理与原有错误报告，直到真正退出才释放。同步修改与异步派发分别持有登记，递归变更分别计数，不以同步注册返回或前台 idle 当成回调已经结束。

冻结或关闭后的新变更在修改前拒绝，缺失或非本扩展条目的注销仍保持无副作用；同一所有者重复绑定幂等，禁止改绑其他所有者。移除监听器、扩展失效、重载、取消或会话关闭/销毁不清掉已接受的派发，新旧运行时各自保有工作。保留同步返回、原有错误传播及部分修改不回滚的语义，不改变公开扩展 API；尚未绑定会话的独立登记表沿用原行为。此处仅管理注册变化及被等待的处理器，不证明 MCP 连接、子进程、处理器自行启动但未等待的任务或其他后台资源已经受管或退出。

第 52 轮模型/思考设置接线单元（原生提交 `24b751fe099a0e77bb3735f635566c8ba0f8dfcb`，父提交为上述 `a1eaa66…`）：`AgentSession` 将 `agent-session-model-selection` 声明为受管所有者。直接设置模型在首次鉴权等待之前、模型轮换及思考等级设置在读取选择和修改记录之前同步取得任务许可，覆盖原生追加、设置持久化、公开变化事件与 `model_select` 处理。同步返回的思考设置继续保留原有异步 `thinking_level_select` 派发，原登记持续持有到处理器及原错误报告真正退出，不以设置返回或前台 idle 当成结束。

模型修改及其内部思考变化共享最初已获准的登记，关闭或销毁发生在鉴权等待期间时，仍允许该操作按原流程完成并保留到最后一个异步回调退出；关闭后的新调用在鉴权、设置或原生修改前拒绝。并发修改、重入思考设置和重载前后的回调分别保有工作。保持模型/思考选择、持久化、同步返回、原错误传播及追加失败时的部分修改语义，不新增回滚或取消策略；普通模型设置仍不等待独立思考回调。这里管理的是原生会话设置路径，其他设置入口和任意扩展自行启动的后台工作仍需各自核实。

第 53 轮扩展 UI 提示接线单元（原生提交 `7afff1e081e362caca5950176c3e435f087f2756`，父提交为上述 `24b751f…`）：`AgentSession` 在为新 `ExtensionRunner` 绑定核心和 UI 之前，将其接到受管所有者 `agent-session-extension-ui-prompts`。`select`、`confirm`、`input`、`editor` 和 `custom` 在修改提示深度或调用宿主 UI 之前同步取得任务许可；原有 `ui_prompt_start/end` 仍按微任务调度，提示与其已排队或正在执行的事件共用最初许可，直到提示及全部异步处理、原错误报告真正结束才释放。提示返回、前台 idle 或某个事件先结束均不提前释放；同步抛错与 Promise 拒绝沿原路径收尾。

重叠提示和事件内重入分别保有登记，保留原有提示深度与最外层 start/end 语义；重载前后运行器分别持有工作。取消、关闭、销毁、运行时失效或替换 UI 不清掉已接受操作，关闭后的新提示在调用宿主前拒绝；已接受提示的结束事件沿原许可收尾，不因关闭而重新准入。独立运行器在活动期间拒绝事后绑定所有者，同一所有者重复绑定幂等，不能改绑另一所有者。没有改变 UI 返回、公开事件或原生追加语义；此处不覆盖组件结束后自行启动但未等待的任务、任意直接派发或其他独立运行器。

第 54 轮会话命名接线单元（原生提交 `b8b5a517c7f645313f3ecbb7b60201f679a847e4`，父提交为上述 `7afff1e…`）：`AgentSession` 将 `agent-session-session-info` 声明为受管所有者。直接调用与扩展 `pi.setSessionName` 均在追加原生 `session_info` 之前同步取得任务许可，覆盖名称规范化、原生追加、公开同步事件，以及独立异步 `session_info_changed` 处理器和原错误报告；仅在真实派发退出后释放，不以同步返回或前台 idle 当成结束。追加或公开监听器同步抛错时释放本次登记并沿原路径抛出，不回滚已追加的名称，也不额外启动未发生的扩展派发。

重叠命名、公开监听器/扩展处理器内重入及重载前后的回调各自保有登记；关闭或销毁不清掉已接受工作，公开监听器在已接受修改期间关闭会话，也不阻止该次操作沿原许可收尾。关闭后的新修改在原生追加和事件之前拒绝。保留同步 `void` 返回、换行规范化、重复命名、清空名称、事件顺序与旧运行时失效语义。此处只覆盖会话命名路径，其他同步设置、直接存储调用及扩展自行启动但未等待的工作不因此被视为受管。

第 55 轮扩展存储接线单元（原生提交 `a90f1a307f5e70c34a50f8862c2962e6ec59eeb4`，父提交为上述 `b8b5a51…`）：`AgentSession` 将扩展核心绑定中的 `pi.appendEntry`、`pi.appendUsage` 和 `pi.setLabel` 接到受管所有者 `agent-session-extension-storage`。每次调用在读取用量记录字段或进入原生存储之前同步取得任务许可，覆盖原生追加、自定义条目查询与公开同步事件，正常返回或抛错均在原调用真正退出时释放。嵌套调用各自登记，内层存储结束不会清掉仍在等待的命名事件等外层工作。

关闭或销毁后的新写入在原生访问和事件之前拒绝；已获准调用在原生写入过程中关闭会话，仍沿原许可完成该次同步操作。保留三项 API 的同步 `void` 返回、用量累计、标签设置/清除、旧运行时失效及原错误传播语义；追加成功后查询或公开监听器失败，不回滚已保存记录。字段 getter 失败、原生追加失败和无效标签目标均释放本次登记。此处管理的是所选运行时的这三个核心绑定入口，不把直接 `SessionManager` 调用、其他同步设置或扩展自行启动但未等待的工作视为已经受管，也不扩大原生持久化保证。

第 56 轮工具选择接线单元（原生提交 `c7f561fc44223a55997d00678ec7d902234f5797`，父提交为上述 `a90f1a3…`）：`AgentSession.setActiveToolsByName` 与扩展 `pi.setActiveTools` 接到受管所有者 `agent-session-tool-selection`。公共入口在读取当前工具或遍历请求名单之前同步取得任务许可，覆盖原有 `prepareLoadout` 同步钩子及其错误报告、工具集修改、提示词资源读取与重建、恢复工具的待激活集合清理；正常返回或抛错均在调用真正退出时释放。

关闭后的新选择在读取、钩子与修改之前拒绝；已接受操作在钩子中关闭或销毁会话，仍沿原许可完成该次同步处理。重入选择各自登记，内层返回不会释放外层选择或异步命名事件。保留同步 `void` 返回、已激活工具的相对顺序、重复/未知/空名单处理、下一轮请求更新与原有错误传播；资源读取失败时保留原先已发生的部分修改，不新增回滚。内部构造、恢复和运行刷新仍沿已有调用链，不给已接受的内部步骤重复准入；直接修改底层 Agent、其他同步设置，以及钩子自行启动但未等待的异步任务不因此被视为受管。

第 57 轮同步设置接线单元（原生提交 `e900b9a134e6903bf12964413d0b5dff06d463fa`，父提交为上述 `c7f561f…`）：`AgentSession` 将公共缓存预热模式、轮换模型范围、steering/follow-up 队列模式、自动压缩与自动重试六个设置入口接到受管所有者 `agent-session-settings`。每次调用在读取或修改对应状态、进入设置管理器之前同步取得任务许可，覆盖原同步设置调用及缓存策略协调；正常返回或抛错均在该调用真正退出时释放。关闭后的新调用在副作用前拒绝，已接受操作在设置回调中关闭或销毁会话，仍沿原许可完成；重入调用各自登记，不清掉异步外层事件或独立缓存所有者的工作。

保留六个入口的同步 `void` 返回、原调用顺序、轮换模型数组引用和原有错误/部分修改语义；内部构造与设置恢复继续使用已有私有路径，不重复准入。这里仅管理同步设置入口：共享 `SettingsManager` 仍通过独立的 Promise 写队列异步保存，设置方法返回或本次任务归零不代表写队列已排空、配置已落盘或保存成功。本单元未改动、接管或声明该共享队列已受管，也未扩大持久化保证；其所有权仍待后续核实，生产冻结继续拒绝。

第 58 轮共享设置写队列原语单元（原生提交 `42c6355d98b7707535e2285493c695034dce4842`，父提交为上述 `e900b9a…`）：`SettingsManager.observeWriteWork` 支持多个会话所有者订阅同一管理器，在发布新写入前同步取得各所有者的任务许可，并可收养已经排队或正在执行的写入。部分准入或收养失败时，仅释放本次新取得的许可，不安装失败的订阅、不排入被拒写入，也不清掉旧的已接受工作。重复活动订阅拒绝；退订幂等，只停止今后的登记，同一所有者重新订阅时不覆盖已有许可，旧退订函数也不会移除后续的新订阅。

每项写入持有所有者登记，直到原存储调用及错误转换/记录路径实际退出才释放；关闭或退订不提前清除已接受工作。保留原保存、项目可信检查、错误收集和 `flush` 语义：存储失败通常记录到 `drainErrors`，`flush` 返回不等于保存成功；它只等待调用时的队列快照，重入产生的后续写入继续独立持有登记。设置方法可能在排队被拒前已修改内存，不新增回滚，也不扩大文件同步持久化保证。本单元先交付共享队列原语，尚未把 `AgentSession` 的订阅生命周期和已接受同步设置操作的许可延续接到该队列，不能据此宣布生产设置后台已受管。

第 59 轮活动工作许可延续原语单元（原生提交 `647c91d60cd64549f88fb7465dc0e94f98c98154`，父提交为上述 `42c6355…`）：`SessionWorkHandle.fork` 在同一协调器内同步核验父许可仍有效后，登记独立的任务、通知或续接子工作。会话关闭后，已接受且尚未结束的工作仍能显式派生收尾工作；普通 `owner.begin` 和原有 `transition` 的关闭门禁不变。父工作结束或重复结束不释放子工作，子工作结束也不释放父工作；已结束的许可不能再次派生，仍活动的子工作可在异步等待后继续派生自己的后续步骤。

子工作在发布前已经进入同一登记表，父子交接期间不会出现可冻结的空窗；冻结最终检查期间派生出尚未结束的子工作仍然拒绝签发凭据，失效许可不能影响有效冻结凭据或其他协调器。此处只交付显式许可延续机制及共享设置队列集成回归，尚未在生产 `AgentSession` 绑定队列订阅或传递设置/模型操作的原始许可。不能仅因存在任意活动任务，或使用跨异步等待的隐式全局上下文，就放行新的独立调用；生产覆盖与普通切换门禁不变。

第 60 轮生产共享设置写入接线单元（原生提交 `3344b8febece45c4640ca3a2c9006c2e05c3d532`，父提交为上述 `647c91d…`）：`AgentSession` 完成全部构造设置后才订阅共享 `SettingsManager`，以 `agent-session-settings-writes` 管理全局及项目写入，并收养已有排队工作；构造前段失败不安装订阅。销毁时先关闭会话准入并退订今后的写入，但不提前释放已接受工作；同一管理器可继续供其他或新建会话订阅，旧会话重复销毁不会取消新会话订阅。

同步持久设置及模型/思考持久化逐次向实际保存调用显式传递 `SettingsWriteSource`，由原始活动许可派生独立写入任务；模型鉴权等待、原生选择记录追加或设置回调期间关闭/销毁，也不打断已接受操作的后续保存。包括持久模型选择补入已有轮换范围的写入。队列对来源会话不重复计数，对其他共享订阅者仍逐一准入；任一其他所有者拒绝时只回滚本次新许可。原根操作和队列写入分别退出，写入持有至原存储及错误记录路径实际结束；不使用跨等待的隐式上下文，也不给独立调用借用许可。保留原同步返回、调用顺序、部分内存修改、错误记录和 `flush` 快照语义，不承诺写入一定成功或新增文件同步持久化保证。

第 61 轮独立底层循环归属单元（原生提交 `df1e9802afa609c087464b208feae9819397c914`，父提交为上述 `3344b8f…`）：核心 `observeAgentLoopRuns(config, observer)` 和会话 `AgentSession.observeAgentLoopRuns(config)` 按精确 `AgentLoopConfig` 对象显式绑定一个会话生命周期。`agentLoop`、`agentLoopContinue`、`runAgentLoop`、`runAgentLoopContinue` 每次调用在首个运行事件与异步钩子前同步准入，同一配置的并发调用独立登记。尚未绑定但已经运行的配置拒绝晚绑定，不能虚构补收养；其运行结束后才可显式绑定。一旦绑定便不能重绑其他所有者或会话，销毁及修改 `sessionId` 也不转移归属。

工作持有至原循环、工具、请求准备、自动追加轮次及所有等待中的事件接收器实际退出；流的最终事件已可读、前台空闲、取消或会话销毁均不提前释放。关闭后的新绑定及新调用被拒绝，已接受调用继续自己的收尾；流式入口的准入失败同步抛出，Promise 入口保持异步拒绝，并保留原续跑校验与循环算法。内部配置派生不丢失外层运行登记；调用方复制配置或只复用 `sessionId` 不继承归属，必须在启动前另行绑定。不自动把独立循环事件写入原生会话历史，也不把前台 `abort` 当成该独立循环已退出；覆盖未知和普通切换门禁不变。

第 62 轮扩展注册命令及快捷键回调单元（原生提交 `9949d439e7cdaba1134e22c31f87aacb08ca01e3`，父提交为上述 `df1e980…`）：加载器在实际注册的处理器外登记工作，所选 `ExtensionRuntime` 由 `agent-session-extension-commands` 管理。每次命令或快捷键调用在用户处理器首条指令前同步准入，覆盖通过普通斜杠输入及直接访问注册表的调用。同步快捷键仍同步返回或抛出原错误，异步回调持有到实际 Promise 退出；保留原处理器的接收者、参数、注册时选项快照及调用方错误报告路径，不吞错或重复报告。

运行时被会话选中之前已开始的注册回调可整体收养；部分准入失败只释放本次新许可，保留活动回调供显式重试，同一所有者重复绑定幂等且拒绝改绑其他所有者。关闭或销毁不清除已接受回调，新的回调在用户代码前被拒绝；成功或失败重载均保留旧回调至真实结束，新旧运行时独立计数。输入许可与命令许可各自结束，不能把前台空闲、取消或卸载当成回调已退出；任意处理器自行启动却未等待的工作不因此获得完整覆盖。

第 63 轮普通扩展事件处理器登记原语单元（原生提交 `f351155950e2f9efcdf59d458091c7a9af049c54`，父提交为上述 `9949d439…`）：加载器的 `pi.on` 注册包装在真实处理器调用前同步准入，按确切 `ExtensionRuntime` 保存活动调用及可显式绑定的所有者。同步值保持原对象与立即返回，同步异常保持原异常传播；异步结果持有到实际结算，保留原箭头接收者及参数。注册表直接调用也经过同一包装，退订或运行时失效不清除已接受调用，捕获的旧包装和并发调用分别持有许可。

显式绑定时整体收养仍活动的未绑定调用；部分准入失败只回滚本次新许可，保留原活动调用供重试，同一所有者重复绑定幂等且不能改绑。此原语只证明处理器本身退出，不涵盖派发器后续的结果合并、上下文重建或错误报告；回调失败后的原错误报告路径保持不变。尚不在生产 `AgentSession` 自动绑定：已接受的模型或生命周期操作可能在关闭后才派发后续事件，需要显式延续原操作许可，而不能重新准入或借用任意活动任务。后续第 64 轮增加整次派发所有权原语，生产许可接线仍未完成；不将原语测试当作生产后台覆盖证明。

第 64 轮扩展事件整次派发登记单元（原生提交 `efcc6760cbf1699b32431f8ffadce8c600184c0a`，父提交为上述 `f3511559…`）：十三个实际 runner 派发入口及项目信任派发在构造上下文、捕获处理器或克隆/规范化输入之前同步准入，许可覆盖所有 await、结果合并、上下文重建及原错误报告，直到整次调用真正退出。上下文的两个处理阶段共用一次派发许可；保留原短路、返回值、工具调用直接抛错、用户 Bash 报告后重抛及 MCP 专用工作收尾顺序。关闭、失效或处理器本身结束均不提前释放已接受派发。

派发工作按确切运行时显式收养，部分绑定失败只回滚本次新许可，保留活动派发供重试；同一所有者重复绑定幂等，拒绝跨所有者改绑。内部调用可显式传递与已绑定所有者配对的活动根许可，从该根派生独立子工作，使已接受操作在关闭后仍能完成收尾；原根结束后不能再派生，子工作不因父工作结束而提前退出。外来来源在构造上下文前被拒绝，无关调用不能借用其他活动任务；不使用跨 await 的隐式来源。会话关闭事件也可显式转交该来源。本单元尚未在生产会话绑定派发器或处理器；真实普通调用方及 UI/MCP 微任务仍须接入，处理器逐次继承由下述第 65 轮补齐，不能据此去除未知所有者或开放冻结。

第 65 轮派发到实际处理器的显式许可继承单元（原生提交 `1a2d73959ab687dfe0222a40442f408c5207f812`，父提交为上述 `efcc6760…`）：每次派发创建独立调用器，十三个 runner 入口、上下文双阶段及项目信任的实际处理器调用均显式经过它；同一运行时、同一所有者的处理器从当前派发许可派生独立子工作。关闭后已接受派发仍可完成后续处理器，即使原始父工作已经结束；无关或处理器自行嵌套发起的新派发仍须普通准入，不会隐式借权。每次调用读取当前派发登记，因此运行中先后收养派发与处理器两种次序均可延续；派发退出后其调用器立即失效。

加载器按确切注册包装保存原处理器映射，内部派发直接调用原处理器并只登记一次，不向用户回调追加许可参数或临时替换注册表。公开包装仍保留同步值、原错误、箭头接收者与全部直接调用参数，直接访问注册表仍普通准入；跨运行时的注册包装及不同所有者来源在用户代码前拒绝。未绑定处理器只记录可收养的活动，不据此宣称覆盖；结果合并及错误报告仍由外层派发持有。本轮没有生产绑定派发器/处理器或接通真实调用方，也未去除未知所有者、增加 RPC 冻结能力或开放普通切换。

第 66 轮模型/思考真实调用方的派发来源单元（原生提交 `3f7de0e03a0c48e66692caacd855c98225ed5fbf`，父提交为上述 `1a2d7395…`）：`setModel`、两种模型轮换和同步思考等级设置/轮换将各自已接受的模型操作许可显式传给当前 runner，再由整次派发及实际处理器逐次派生。鉴权等待期间关闭或销毁后，原操作仍可保存模型与配置、完成事件；异步思考回调独立保留原许可至真正退出，即使模型选择 Promise 已返回。并发操作不互借许可，鉴权期间重载后使用当时的当前 runner，原返回值、错误报告及配置写队列来源保持不变。

来源查询只将显式传入的活动句柄与确切运行时已绑定的派发所有者配对，不登记新工作、不自动绑定；未绑定时返回空并保持原有计数，已结束句柄仍由派生入口拒绝。普通新模型操作和无关直接派发在关闭后继续拒绝，不能从其他活动操作推断来源。测试显式绑定运行时以核验真实模型调用链；本轮不为生产会话统一绑定派发器/处理器，不改变未知所有者、RPC 或普通切换门禁。

第 67 轮扩展生命周期真实调用方的派发来源单元（原生提交 `fdeed785da929769ace52c62576a8313c092522e`，父提交为上述 `3f7de0e0…`）：扩展绑定与重载将各自已接受的生命周期许可显式交给当前 runner 的启动、关闭和资源发现派发。重载前的旧 runner 与重建后的当前 runner 分别查询自己的派发所有者，并延续同一个原操作许可；在设置、资源加载、启动前回调、启动事件或资源发现等待期间关闭后，原操作仍可完成后续处理器、资源扩展与提示词重建。原关闭/失效顺序、返回值、错误报告和失败后的部分状态语义保持不变。

绑定或重载的新调用仍须普通准入，处理器不能借活动生命周期许可嵌套发起新操作；错误报告及处理器退出后，原生命周期仍持有许可至资源处理真正返回或抛错。测试覆盖销毁、旧新运行时、活动派发晚收养和未绑定时的原有计数。本轮只接真实生命周期来源，不为生产会话统一绑定派发器/处理器，不去除未知所有者或开放 RPC 冻结和普通切换。

第 68 单元输入与运行真实调用方的派发来源接线（原生提交 `812cd5e5741d1a091b470e4a52716f3387af86f0`，父提交为上述 `fdeed785…`）：普通 `prompt`、`steer` 和 `followUp` 将各自输入操作的活动许可显式传给当前 runner 的输入处理；运行操作将同一个 continuation 许可传到 `before_agent_start`、`agent_before_settle` 和 `agent_settled` 的整次派发及逐处理器继承。许可覆盖派发后的原错误报告、边界结果处理和异步 settled 收尾，不从前台空闲或其他活动工作猜测来源，原调度、变换、合并和错误语义保持不变。

测试显式绑定运行时，验证输入期间关闭/销毁、活动派发晚收养、输入变换与队列通知、双处理器和公开 settled 回调、原错误及原生 prompt 失败。受控 `Agent.prompt` 用例只隔离核验高层派发；另两项用实际受控模型流在最后的边界或 settled 阶段关闭，核验临时原生 JSONL 中本轮用户和助手记录均已保存。这不证明关闭后输入能跨过队列通知、新运行或底层 Agent 的全部普通准入；流事件、工具、上下文、供应商请求、压缩及延迟 settled action 等来源仍待逐处接入。本单元不统一生产绑定、不去除未知所有者，不开放 RPC 冻结或普通切换。

第 69 单元底层运行流事件与轮次边界的派发来源接线（原生提交 `d87b6c74161b0a79b60a92bf8b4bc184f43fc336`，父提交为上述 `812cd5e5…`）：每次 `Agent.prompt/continue` 在准入前创建独有的 `AbortSignal`，将同一个信号显式传至正常及失败事件、监听器和 `finishTurn`。会话只按该信号关联确切的已接受运行许可，向当前 runner 的流事件、`message_end` 替换及轮次结束边界转交；真实 `finishTurn` 和事件后备分派两条路径都延续原根，不向处理器暴露结束句柄，也不从其他活动工作猜测来源。派发、原错误报告、消息替换和原生追加仍被原运行许可覆盖至实际退出；原中止、队列、返回和错误语义保持不变。

测试显式绑定运行时，核验正常与失败信号一致、验证失败后新调用不复用身份、关闭后双处理器及轮次边界继续收尾、活动派发晚收养、消息替换及报告错误、三种续跑和原生追加失败。销毁用例只承诺已经取得的终态监听器快照继续完成，不承诺退订后的后续事件仍被保存。此单元接的是流事件及轮次结束来源，工具执行通知不等于实际工具调用、上下文和供应商请求的根许可已接通；压缩、输入跨队列或新运行及延迟 settled action 等仍待逐处处理。不统一生产绑定，不去除未知所有者，不开放 RPC 冻结或普通切换。

第 70 单元 SDK 上下文与请求头派发来源接线（原生提交 `8614ee13bd02bb7abdadbe2688b77e771e776ac7`，父提交为上述 `d87b6c74…`）：SDK 与会话共享的 runner 引用增加精确运行来源查询，只按当前 runner 和本次 Agent 调用的 `AbortSignal` 找到原许可；无信号、其他信号或其他 runner 不借用活动工作。上下文转换将该来源传入 `context` 与 `context_with_system` 的整次派发；请求选项构造时同时捕获请求头 runner 与来源，供 `before_provider_headers` 的异步处理、结果合并和原错误报告继续使用。已接受运行关闭后可从原根派生，运行退出后不再查询得到原根，保存的旧来源也不能从过期句柄派生；未绑定运行时保持原行为，不自动统一注册所有者。

此单元只接通上述两条已有信号的回调路径。SDK 缓存预热入口仍缺原根转交，即使预热模式为 `off` 也会先申请新许可，因此在真实 SDK 请求前关闭会话仍可能在到达请求头处理前被拒绝。新增回归明确使用不同的请求 `sessionId` 隔离预热分支，只验证上下文/请求头回调及实际临时 JSONL 保存；不能将其当成完整 SDK 关闭后续跑或供应商模型验收。供应商载荷、响应与流事件回调目前尚无这条精确信号转交；工具、压缩、跨队列新运行、延迟 action 和其他调用方也仍待接入。不放宽未知所有者、RPC 冻结或普通切换门禁。

第 71 单元 SDK 缓存预热入口来源接线（原生提交 `bbf06fddb705394298c5bbee73e0decb351a577c`，父提交为上述 `8614ee13…`）：会话只按本次 Agent 调用的精确 `AbortSignal` 和实际已登记的缓存预热器提供原工作来源；SDK 在同一原生会话的实际请求入口显式转交。预热器核对所有者，再从仍活动的原根派生独立续接许可；关闭后已接受请求可完成原有预热入口检查，无信号、外来信号、过期信号和其他预热器不借用活动任务。外来所有者或失效原根在替换已有预热任务前拒绝，原根结束后尚存的预热任务仍独立登记，直至取消或实际退出。

本单元保持原预热调度：关闭后的定时器安排、刷新和工作类型转换仍按既有门禁停止，不因此启动新的预热请求；模式 `off` 的临时子许可正常释放，初始化异常只结束该子许可。第 70 单元回归已移除不同请求 `sessionId` 的隔离，使用实际同会话 SDK 请求验证上下文、请求头、关闭后的前台请求和临时原生 JSONL 保存。预热决策回调、供应商其他回调及生产统一绑定仍待接入；不放宽未知所有者、RPC 冻结或普通切换门禁。

第 72 单元 SDK 缓存预热决策来源接线（原生提交 `8ce34074e07b021c86bbc51c68c2c17713e96a4b`，父提交为上述 `bbf06fdd…`）：预热器将该次仍活动的刷新许可显式传给内部决策回调；SDK 捕获当前 runner，仅在该运行时已有工作绑定时，从此原根取得派发来源。整次派发、逐个实际处理器、结果合并及原错误报告均延续此许可，不从无关前台运行借权，也不把内部许可传给扩展处理器。关闭、取消或替换预热任务不会提前结束尚未返回的决策回调；旧回调真正退出后，保存的旧来源不能再派生，新旧任务各自释放。

本单元保持既有决策回退、取消及调度语义：扩展处理或上下文创建失败仍走原回退；未取消的已接受刷新在关闭后仍可能完成供应商请求与原生用量追加，后续定时安排继续按原门禁停止；已取消的刷新在决策返回后不发送。晚绑定可收养正在执行的派发，未绑定运行时维持原行为和未核实覆盖状态，不自动统一绑定或开放冻结。

第 73 单元 SDK 供应商回调来源接线（原生提交 `7f20096f15dcf2d74556e1161c76f7ef9d570d91`，父提交为上述 `8ce34074…`）：SDK 在实际前台请求入口按函数身份识别默认载荷、响应和流事件回调，仅为这些回调绑定本次请求的 `AbortSignal`。执行时仍使用当前 runner，并只从本次仍活动的 Agent 运行派生整次派发和各处理器的工作许可；保留载荷替换、响应和事件字段、错误报告与后续处理器的原行为。无信号、外来或过期信号不会借用其他运行的许可；调用方自定义或未设置的回调不变。独立预热刷新和摘要发送路径不属于此接线，生产覆盖和普通切换门禁不变。

第 74 单元普通工具前后事件来源接线（原生提交 `e3c1d2c39bb6b2bb60b811f2073a93c682083071`，父提交为上述 `7f20096f…`）：会话从底层工具执行管线传入的精确 `AbortSignal` 查找本次仍活动的 Agent 运行，将其原许可显式交给普通 `tool_call` 与 `tool_result` 的整次派发和处理器。关闭后已接受的调用仍可完成后续处理器、输入修改、结果合并、原错误报告、结果规范化和原生历史追加；拦截、终止及中止的原管线行为不变。无信号、外来或过期信号不借用其他活动运行；无处理器的原返回及未绑定运行时保持原行为。嵌套工具另有执行链，本单元未接入其原许可；不自动统一绑定，也不放宽生产冻结或普通切换门禁。

第 75 单元嵌套工具链来源接线（原生提交 `1db05a8ae6076914dd79ac7f08220785099cbf48`，父提交为上述 `e3c1d2c3…`）：工具上下文在创建时捕获父调用的原工作许可，嵌套调用同步派生自己的任务，递归调用继续显式继承。调用方覆盖的取消信号只负责取消，不能替代原运行身份；保存的旧上下文即使传入另一活动运行的信号，也不能借其许可。未关联原运行的独立上下文使用嵌套工具所有者同步准入，关闭后在分配调用 ID 或派发事件前拒绝新任务。每个已接受调用持有许可，覆盖开始事件、串行排队、实际工具及前后处理器、异步更新、结果合并与错误报告、记录收尾和结束事件；父工具未等待、父运行结束、中止或关闭都不提前释放仍未退出的子调用。

本单元保持实际工具元数据、执行接收者、原串行队列、错误传播和记录时机；已保存的未完成嵌套快照不会因晚到结果被改写，不新增落盘同步或后台覆盖全集保证。未绑定运行时继续保持原派发行为，不自动统一绑定，也不开放 RPC 冻结或普通跨后端切换。

第 76 单元压缩生命周期来源接线（原生提交 `73f2266013174bde9c2ae88ba8f6a364cc3c9446`，父提交为上述 `1db05a8a…`）：手动压缩将上下文操作的原任务显式交给压缩前、完成与失败事件；自动压缩从发送前、运行后、轮次准备及虚拟路由的真实入口传递原 continuation，底层入口只以精确 `AbortSignal` 查找本次仍活动的运行。每次派发捕获实际运行时并派生整次派发与处理器许可，已接受的压缩在关闭后仍可完成后续处理器、摘要结果处理、原生追加及错误报告，直到实际操作返回才释放原任务。失败事件仍可能发生在前台已显示空闲之后，不能据此前台状态提前释放工作。

本单元保持压缩阈值、重试、取消、扩展覆盖、默认摘要、原生追加和错误传播算法；无原许可的直接内部调用不借用其他活动运行。摘要供应商独立发送路径、树导航摘要及压缩结束后新建底层运行的许可延续仍待后续接入，不把本单元视为完整 SDK 摘要链在关闭后可继续运行的证明。未绑定运行时与生产覆盖未知的门禁保持不变，普通跨后端切换仍未开放。

第 77 单元树导航摘要事件来源接线（原生提交 `ccf8c70497e85a03cdd1f417cdf348a28a11c9d7`，父提交为上述 `73f22660…`）：公共树导航将上下文操作的原任务显式传到内部导航；摘要前与导航完成事件各自捕获当前 runner，由原任务派生整次派发及处理器许可。已接受的导航在关闭后仍可完成后续处理器、摘要和标签保存、上下文恢复及原错误报告；前台已恢复空闲或发生重入导航时，各次操作仍持有自己的许可直到实际返回。

本单元保持扩展取消、默认/扩展摘要、鉴权、中止、分支选择、标签追加和错误传播算法；不把仅修改内存的叶节点选择误当作已持久化的导航记录。摘要供应商独立发送路径仍待接入，不能据此承诺完整 SDK 摘要链在关闭后继续运行。未自动统一绑定生产派发，不放宽覆盖未知、RPC 冻结及普通切换门禁。

第 78 单元 SDK 独立摘要发送来源接线（原生提交 `0ec0cfef4747e9f9919366904f85dafeaa16a4d4`，父提交为上述 `ccf8c704…`）：手动/自动压缩与树导航将各自已接受的原工作许可显式交给本 SDK 创建的摘要流；每次请求头派发、变换合并及错误报告都由该原许可派生，摘要供应商实际退出、原生追加及原操作返回之前持续保持占用。压缩拆分为历史和轮次前缀两次请求时，两次均延续同一原操作；独立摘要的取消信号不作为运行身份，普通流或已失效的旧请求头回调不能借用另一活动摘要的许可。

仅精确匹配本 SDK 原始流函数时创建带来源的摘要流，自定义流及其他包装保持原引用和行为；保留原鉴权标记、OAuth 解析、摘要路由、缓存策略和错误传播。默认供应商回调只在原函数身份匹配时替换，原先未提供的回调仍不触发。本单元不改摘要算法、不新增同步落盘保证；独立 bug report 摘要、压缩后新建底层运行及其他调用方仍待接入，生产统一绑定、覆盖未知、RPC 冻结和普通跨后端切换门禁保持不变。

第 79 单元 bug report 摘要入口与同会话预热来源接线（原生提交 `7aa3f7dba58dd72fb4822ed052675de9ba8cccf4`，父提交为上述 `0ec0cfef…`）：独立报告摘要在首次读取模型、鉴权或消息之前同步登记上下文任务，沿本 SDK 精确原始流传递该许可，持有到鉴权、实际供应商发送及原摘要校验退出；关闭、销毁或中止不提前清除已接受摘要的登记。同 SID 请求进入缓存预热时也显式延续原任务，只接受精确缓存实例，不借取消信号或其他活动任务；保留原会话 ID、缓存模式、缓存保留策略与预热计时逻辑。

本单元保持模型缺失、提示词与鉴权读取错误、空摘要、供应商错误、禁止工具调用和取消的原结果；自定义流、OAuth 标记与缺省供应商回调保持原行为。摘要不追加原生会话记录，也不把该入口的登记扩大为整个报告交互、打包或上传流程的覆盖证明。生产统一绑定与后台覆盖核实、RPC 冻结和普通跨后端切换仍未开放。

第 80 单元跨新运行的原许可延续（原生提交 `2f9f85be56bbf4445bea25ebee237aff12e55e81`，父提交为上述 `7aa3f7db…`）：普通输入与自定义消息触发运行时，先由已接收输入的活动任务派生续接许可，再显式交给本 Agent 签发的不透明运行来源；实际 `prompt/continue` 每次仍创建独立运行信号和独立子任务。排队的 steering/follow-up、边界要求续跑、重试延迟和发送前压缩之后的新底层运行均延续同一原操作，关闭新输入准入不再误拒尚未完成的已接收操作；新的无来源输入仍被拒绝。

来源签发本身不登记工作，每次实际调用均由原观察器重新验证父许可仍活动；来源复制、其他 Agent 的来源及已结束父操作的来源在消息取队或事件派发前拒绝，不退回普通准入，也不借会话 ID、取消信号或另一个活动任务。监听器仍只收到事件及本次运行信号；每个子任务持有到全部最终监听器和失败处理退出。保留原队列通知到原生追加才完成的规则、消息内容、压缩/重试算法及取消、销毁和错误传播语义。settled 中延后的公共调用尚未接通原许可，不把本单元扩大为全部延后动作或销毁后仍继续保存的保证；生产统一绑定、后台覆盖核实、RPC 冻结和普通切换仍未开放。

第 81 单元 settled 延后动作的原许可延续（原生提交 `aca443754a9304fdec93ac5ab0ffa964876e9d46`，父提交为上述 `2f9f85be…`）：在异步扩展或公开 settled 回调中接收的 prompt/自定义触发动作，由这次输入的活动许可同步派生独立续接，并随排队闭包显式交给对应私有输入实现。实际执行不再重新申请公共输入准入；关闭新准入后，已接收动作仍覆盖输入预检、准备、真实模型运行、原生保存和嵌套 settled 收尾，新的公共输入仍被拒绝。不借原运行、其他活动任务或全局状态补来源，也不改变原调用参数、队列顺序和提前返回语义。

每个延后动作只在自身实际退出后释放，多个或递归动作分别持有。保持原错误传播与批次中断语义：前一动作失败后，不自动执行或重发被跳过的后续动作，也不清掉其已接收工作登记；这类未执行工作仍须显式恢复，不能当作归零。测试保留真实 JSONL 的用户文本块和自定义消息形状；此单元不承诺销毁退订后后续事件仍保存，不统一生产绑定、不核实后台全集，也不开放 RPC 冻结或普通切换。

第 82 单元 UI 提示微任务的原许可转交（原生提交 `aea9248bf1c6c270d4eb895c1bd04bf31600d180`，父提交为上述 `aca44375…`）：在 `ui_prompt_start/end` 微任务真正派发时，将对应提示调用仍活动的原任务显式转换为确切扩展运行时的派发来源；整次派发及每个实际处理器分别从该根派生许可。关闭新准入后，已接收提示的宿主操作、开始/结束事件和原错误报告仍可收尾，直到各自真实退出；新公共 UI 调用继续拒绝。原提示计数、微任务顺序、返回值及同步抛错/异步拒绝保持不变。

重叠提示的结束事件继承最后返回的那次提示自己的根，事件标题与类型仍沿用原首个提示，不从共享提示状态或其他活动工作借来源。根结束后拒绝过期来源，不回退到无来源准入。未绑定派发器时保留原行为；本单元仅接通来源，不统一生产绑定，也不核实所有后台或开放 RPC 冻结、普通切换。MCP 异步变化派发的原许可延续仍待单独接入。

第 83 单元 MCP 登记变更异步派发的原许可转交（原生提交 `b95a90a5b933147c7a85f9c7fae0c01ceb4aec19`，父提交为上述 `aea9248b…`）：注册、替换和注销将这次同步修改仍活动的原任务随变化通知显式交给运行器，在服务器快照构造之后，由确切运行时的整次派发、MCP 派发子任务和实际处理器分别派生许可。修改已接受后，即使构造快照时关闭新准入，异步回调及原错误报告仍可继续，直到各自真实退出才释放；新的登记修改和无来源的直接派发仍独立检查准入，不借其他活动工作。

保持原注册前命名校验、同步修改顺序、服务器快照、未处理服务器报告和错误语义。快照同步失败仍保留已经发生的登记修改并抛出原错误，不自动回滚或重试；重叠变化分别持有，父同步调用结束不清掉仍活动的子派发，父来源结束后也不能因子派发尚活动而复用。未绑定整派发所有者时，MCP 仍从原修改任务派生自己的子工作；不新增公开来源参数、不统一生产绑定，也不核实后台全集或开放 RPC 冻结、普通切换。

第 84 单元运行时退出/替换关闭事件的原许可转交（原生提交 `a69ad6f57b94a0db350e138722ad4b10ccc50d29`，父提交为上述 `b95a90a5…`）：`AgentSessionRuntime` 在关闭新准入前同步登记本代次的独立续接，捕获确切的旧会话，将原许可交给 `session_shutdown` 的整次派发与实际处理器，并持有到原中止、关闭事件及错误报告、失效回调和会话销毁实际退出；普通销毁还覆盖已捕获服务的凭据写入等待。替换和销毁分别缓存本代次的退出 Promise，在调用中止前先发布缓存，防止同步重入或重复调用重播关闭事件；新会话应用后重置代次缓存，不把旧来源用于新会话。

保持原退出顺序、错误对象与取消替换时的旧会话状态。退出失败只释放自己的许可，其他已接受工作仍独立占用；过期来源不能借另一活动工作复用。替换创建失败时，旧代次可能已关闭并完成退出，后续销毁只等待已缓存的退出和凭据，不在关闭后的旧代次重新准入或重播关闭事件；该清理分支的凭据等待没有新增工作根，仍不能据此证明后台全集归零。未接通生产统一绑定，不扩大为整个会话创建、所有凭据写入或所有进程退出的证明，RPC 冻结与普通切换继续关闭。

第 85 单元会话命名变化事件的原许可转交（原生提交 `8494641f0fcd6e5e3662ffb323a8d384226fe751`，父提交为上述 `a69ad6f5…`）：`setSessionName` 保留原生追加、公共通知和扩展通知的原顺序，在公共通知返回后捕获实际使用的运行器，将本次命名修改仍活动的原任务显式转换为该运行时的派发来源。即使追加、公共监听器或首个处理器关闭新准入，整次派发与后续处理器仍从已接受的原任务派生许可，直到回调和原错误报告真实退出才释放；新的命名修改和无来源直接派发继续拒绝。

保持名称规范化、同步返回、原生历史与错误通道，重叠命名和重载前后的不同运行时分别持有自己的工作；来源结束后，即使另有活动通知也不能复用。不借其他活动任务、取消信号或共享状态补来源。本单元仅补齐生产统一绑定前必需的命名调用点；测试显式绑定整派发与处理器，生产统一绑定及后台全集核实仍待完成，RPC 冻结与普通切换继续关闭。

第 86 单元所选扩展运行时整次派发与实际处理器的生产统一绑定（原生提交 `716ac70a6e2e32f1c4feb99cbf9a884b54d1827f`，父提交为上述 `8494641f…`）：`AgentSession` 注册受管理的 `agent-session-extension-dispatch` 所有者，在构建及重载扩展运行时时，将整次派发和实际处理器绑定到确切运行时的同一所有者。前述真实调用方已转交的原许可由整次派发及每个处理器逐次派生，关闭新准入后已接受的调用继续持有至真实退出；无来源的新派发仍独立检查准入，过期或不匹配来源继续拒绝，不从其他活动工作借来源。

迁移 18 份 Session/SDK 夹具，移除人工绑定及不再存在的生产未绑定分支，改为验证真实创建/重载自动接线；另外 11 份直接相关夹具按实际阶段核算整次派发、处理器和原任务的独立占用。同步操作、鉴权或供应商等待、公共通知以及独立原语的晚绑定/外来来源/过期来源验证保持各自语义。原生追加、错误通道、重叠与重载隔离均保留；生产覆盖未知哨兵仍在，`BackgroundKnown` 仍为 false，其他后台、独立循环和共享资源尚待审计，RPC 冻结与普通切换继续关闭。

第 87 单元 settled 延后批次失败后的未启动动作保留（原生提交 `04d2f4b40732789552ab056ef4090f88273dadaa`，父提交为上述 `716ac70a…`）：原批次取出后，逐项在调用前推进游标；某项失败时，仅将尚未调用的后缀放回队列，并排在期间新排队的动作之前，保留每个动作原来的闭包及独立活动许可。原错误对象继续向上传递，失败项和此前已完成项都不重试；失败项即使已经完成真实运行与原生追加，也不会因恢复而重播。

后续正常已准入运行再次结算时处理保留项，成功批次的快照与递归执行顺序保持原样；嵌套失败恢复时，外层较早接受但未启动的动作排在内层未启动项之前。关闭后拒绝新输入，已有合法输入在关闭前获准后仍可继续执行保留项；若没有合法继续路径，待处理动作及其占用继续保留，不清空计数或重新开放准入。本单元只恢复该内存队列入口，不新增公开恢复接口，也不宣称关闭后调度、进程重启恢复或后台全集已完成，RPC 冻结与普通切换继续关闭。

第 88 单元已开始凭据写入的退出等待补齐（原生提交 `4aeb703cff667d0258d7bff5091aea9108fa7731`，父提交为上述 `04d2f4b40…`）：`RuntimeCredentials.settled()` 原先只等待修改，现将已开始的删除及其成功后的运行时覆盖值清理一起纳入同一待写集合，`ModelRuntime.settleCredentialWrites()` 因而不会在已进入存储的注销删除尚未退出时提前完成。修改与删除在进入底层存储前同步登记，底层存储同步重入等待时也能看见该工作；修改仍返回底层原 Promise，同步抛错保持同步，异步失败保留原错误，取消不伪造存储已退出，删除失败不清除运行时覆盖值。

本单元保留原有“等待调用时已开始写入”的快照边界，不等待尚未进入存储的凭据串行操作、之后启动的写入、完整登录/注销同步流程或所有后台刷新；未给 OAuth 令牌落盘新增可能在刷新令牌已消耗后拒绝写入的准入门禁，也未增加共享凭据工作所有者或将其冒认为后台全集证明。未核实所有者及 `BackgroundKnown=false` 继续保留，RPC 冻结与普通跨后端切换仍关闭。

第 89 单元已排队凭据操作的退出等待补齐（原生提交 `d536e71a0128cf57ce61136d59a4d2da458be230`，父提交为上述 `4aeb703cf…`）：`ModelRuntime.settleCredentialWrites()` 现在同时等待调用时各供应商已有凭据队列的尾部和已开始的后台凭据写入。队列尾部包含此前同供应商操作及其本地缓存/可用性同步，因此刚排队、尚未进入存储的登录/注销不会再被退出等待遗漏，删除已完成而本地同步仍未退出时也不会提前返回；不同供应商的已有队列分别等待。复用已有队列及其已处理拒绝的尾部，不改变原操作调用方收到的错误和取消结果，排队调用方提前取消也不会释放之前仍在运行的操作。

本单元保持调用时快照：之后新排队的同供应商操作不延长本次等待；不循环接纳后来工作，也不新增凭据准入门禁、共享资源所有者或登录/注销协议。未结束交互仍需通过原调用的取消信号结束，不伪造完成。已消耗 OAuth 刷新令牌后的持久化路径保持原有写入行为；该退出等待补齐不等于共享模型运行时、任意后台刷新或整个会话的完整工作登记。未核实所有者及 `BackgroundKnown=false` 保留，RPC 冻结与普通跨后端切换仍关闭。

第 90 单元扩展手动压缩回调的工作登记补齐（原生提交 `23a78cc76f6b805149a1508ee4f58ff752dc0cfa`，父提交为上述 `d536e71a0…`）：扩展上下文的 `compact(options)` 在发起手动压缩前登记原上下文任务，并把同一活动许可传给真实手动压缩实现；压缩完成后继续等待 `onComplete`，压缩失败或完成回调抛错时继续等待 `onError`，直至实际回调返回或其 Promise 退出才释放。扩展触发接口仍返回 `void`，公共 `AgentSession.compact()` 的独立准入、压缩算法和原生保存顺序保持；同步与异步完成回调的异常均进入原错误回调通道。

已接收压缩在关闭新准入后仍可完成并等待自己的回调，重叠调用只释放各自任务；取消保留原 `AbortError`，不以取消通知代替回调实际退出。准入本身被拒绝时仍通知原错误回调，但没有已接收许可，不借用其他活动任务来伪造该回调已登记。错误回调自身抛错仍沿原异步错误通道传播，任务通过 `finally` 释放；不增加共享后台所有权或全集证明。未核实所有者、`BackgroundKnown=false`、RPC 冻结与普通跨后端切换的关闭状态保持。

第 91 单元运行中上下文专用自定义消息的批次失败恢复（原生提交 `86afe5f01c618e216628057c5e78a42bbc900104`，父提交为上述 `23a78cc76…`）：`_flushPendingCustomMessages()` 在每次调用原追加逻辑前推进批次位置；原生追加、上下文刷新或公共消息事件回调抛错时，只把尚未尝试的后缀放回队列，并排在失败期间新入队的消息之前。已完成项和本次失败项均不重播，因为失败可能发生在原生记录已经写入之后；原错误继续向原调用方传播，不改变追加与消息事件的顺序。

恢复项沿用原消息对象及已登记通知，关闭新准入后仍可由原有合法工作路径保存，不重新准入、不清空计数；原生追加失败且尚未确认保存的失败项仍保留通知占用。连续失败继续只恢复各自未尝试后缀。本单元只修复该内存队列入口，不新增调度或公开恢复接口；首次运行准备阶段的其他失败收尾、Bash 批次、关闭后没有合法继续路径的工作及进程重启恢复仍需后续处理，后台全集、RPC 冻结与普通切换仍未开放。

第 92 单元首次运行启动失败的收尾补齐（原生提交 `14460ca5bc2fbdbe65333074e1651a88bc551ba3`，父提交为上述 `86afe5f01…`）：真实 `_run()` 从准备阶段至底层 `Agent.prompt()` 调用前统一捕获失败；排队消息追加、公共消息回调、`preflightResult("started")`、模型/思考选择保存或原生运行来源创建失败时，清除会话运行标志及本次运行提示词选项，并唤醒已有空闲等待。准备本身失败后，其原消息清理再次抛错时也会经过同一收尾，保留既有错误优先级和原错误对象。

本单元不把启动失败当成已完成的底层运行，不发出 `agent_settled`、不自动重试原请求或已经尝试的追加；沿用上一单元保留的未尝试消息后缀和原通知，尚未确认保存的失败项仍保留占用。新准入开放时，后续显式输入可启动真实运行并保存剩余消息；关闭后只释放原空闲/取消等待，不重新开启准入、不伪造通知归零。底层运行已经开始后的其他失败收尾、Bash 批次重复保存、关闭后待处理工作的合法调度及进程重启恢复仍待后续实现，后台全集、RPC 冻结与普通切换仍未开放。

第 93 单元 Bash 消息批次失败后的防重播与队列保留（原生提交 `f1882627719b8a2f29c09f9cff285dc37cfcc247`，父提交为上述 `14460ca5…`）：`_flushPendingBashMessages()` 先取出本次批次，并在每次追加前推进位置；追加抛错时，只将尚未尝试的后缀放回队列，排在追加期间新入队的结果之前。已保存前缀和失败项均不自动重试，避免后续输入把整批再次写入原生历史；失败可能发生在原生条目已经保存、但尚未向工作所有者返回确认之后，不能据此释放其通知占用。原错误继续传播，成功批次仍在追加后刷新上下文。

保留项沿用原消息对象及登记，不重新执行 Bash 命令或创建新准入。开放准入时，后续显式输入通过真实启动路径保存剩余结果；连续失败继续只保留各自未尝试后缀。关闭后仍保留失败通知及未尝试队列，拒绝晚到输入，不把取消或清队列当作已保存证明。本单元不处理即时追加失败的恢复入口、已开始底层运行的其他失败收尾、关闭后没有合法继续路径的调度或进程重启恢复；后台全集、RPC 冻结与普通跨后端切换继续关闭。

第 94 单元已开始运行的最终清理失败收尾（原生提交 `33326ff98df74d017920c49aef462ab8faecc4c5`，父提交为上述 `f188262…`）：真实底层 `Agent.prompt/continue` 及其原有 `finally` 外统一捕获异常；Bash/自定义消息保存或公共 settled 监听器抛错后，清除会话运行标志、失败响应与本轮提示词选项，并唤醒已有空闲等待。保留原有取消重试清理、排队消息保存和 settled 派发的先后顺序，原清理错误仍按既有优先级传播，正常结束路径不改变。

失败后不补发 `agent_settled`，不重试原请求、命令或已尝试追加；前述未尝试消息后缀与未确认通知继续保留。开放准入时后续显式输入可恢复运行，关闭后已有空闲/取消等待结束，但晚到输入仍被拒绝，不重新开启准入或伪造后台归零。本单元不新增即时追加失败的恢复入口、关闭后的合法调度或进程重启恢复；后台全集、RPC 冻结与普通跨后端切换继续关闭。

第 95 单元手动压缩的控制器归属与监听器异常收尾（原生提交 `d5430dbbdbb5541fdbf1413f049c806e6bbf6440`，父提交为上述 `33326ff…`）：每次手动压缩保存自己的取消控制器，扩展事件、摘要请求及异常判断使用该控制器；清理时仅在它仍是当前控制器时清除。旧压缩的失败回调尚未退出而新压缩已经开始时，旧操作的最终清理不会抹去新操作的取消入口或误报空闲。开始监听器也纳入原有异常与最终清理，抛错后释放压缩状态并唤醒已有空闲等待；关闭新准入后仍只结束自身已接受的工作。

成功保存压缩后，结束监听器抛出的原错误直接传播，不再访问已清除的共享控制器，也不重复发出结束事件或把已保存压缩改报为失败。正常压缩的原生保存、扩展压缩回调及原任务许可继承保持；失败结束监听器的既有错误通道不变。本单元只覆盖手动压缩，不扩大到自动压缩或其他上下文操作，不提供后台全集证明；未核实所有者、`BackgroundKnown=false`、RPC 冻结与普通跨后端切换的关闭状态保留。

第 96 单元自动压缩成功结束监听器的异常传播（原生提交 `99554ef32b4392375e11ebb10651e7b448a4eec1`，父提交为上述 `d5430db…`）：在压缩结果已保存、上下文刷新及扩展完成事件结束后，发出公共成功结束通知前标记本次压缩完成。成功结束监听器抛错时，原错误直接向输入调用方传播，不再发出第二次失败结束通知或调用压缩失败扩展，也不再吞掉错误后继续发送当前请求或自动重试。沿用原有精确控制器清理和空闲等待收尾，原任务退出后释放，不重复保存已经落盘的压缩结果。

输入前阈值压缩、运行后阈值压缩和溢出恢复均经过同一完成边界；正常溢出重试、排队续接判断及实际压缩失败/取消路径保持。开放准入时后续显式输入可继续使用已保存的压缩，关闭后晚到输入仍拒绝。本单元只补齐自动压缩成功通知后的异常传播，不新增恢复调度或后台全集证明；未核实所有者、`BackgroundKnown=false`、RPC 冻结与普通跨后端切换继续关闭。

第 97 单元树导航取消后的原生安装门禁（原生提交 `c3c58cfed49cef078dfc9125edb19854d3e305c2`，父提交为上述 `99554ef3…`）：`session_before_tree` 整次派发返回后检查本次导航的原取消信号，已取消时直接返回 `{ cancelled: true, aborted: true }`，不再启动默认摘要请求。在所有摘要结果已返回、实际修改原生分支前再次检查同一信号，扩展或供应商忽略取消后迟到的成功结果不再写入摘要、标签或移动 leaf，也不安装新上下文或派发 `session_tree`。

取消只发出信号，不提前释放原导航及其扩展派发/处理器登记；它们仍在真实退出后分别释放，并通过原有精确控制器清理唤醒空闲和取消等待。扩展显式 `cancel` 的既有返回优先级、正常摘要及无摘要导航保持；开放准入时可重新显式导航，关闭后晚到导航继续拒绝。此单元不回滚已安装历史，也不新增关闭后调度、重启恢复或后台全集证明；未核实所有者、`BackgroundKnown=false`、RPC 冻结与普通跨后端切换继续关闭。

第 98 单元手动压缩取消后的后续工作门禁（原生提交 `37cfb44bd1b7f12eae91c05e900183150de7e89f`，父提交为上述 `c3c58cfe…`）：开始通知返回后检查本次控制器，已取消时不再执行准备扩展。扩展整次派发返回后，未提供摘要且已经取消时，在默认摘要的模型路由、鉴权或发送开始前退出。扩展提供摘要时沿用原有安装前取消检查，取消后不保存压缩或刷新上下文。

开始通知取消及扩展显式取消保留 `Error("Compaction cancelled")`；未提供摘要时保留原默认路径的 `AbortError`。取消不提前释放已有扩展派发/处理器，继续等待实际退出及原失败回调结束；开放/关闭准入时的精确控制器清理与空闲等待保持。此单元不新增恢复调度、共享资源整体登记或后台全集证明，`BackgroundKnown=false`、RPC 冻结与普通跨后端切换继续关闭。

第 99 单元会话导出的准入与退出登记（原生提交 `8aa54e6d0a55474689672129fcb527a2a3466bb7`，父提交为上述 `37cfb44b…`）：创建独立的 `agent-session-exports` 所有者，`exportToHtml()` 在读取主题、创建工具渲染器及读取原生历史前登记任务，并持有到导出 Promise 实际退出；`exportToJsonl()` 在读取与写文件前同步登记，并在原有同步返回或抛错时释放。关闭准入后两个入口均在读取/渲染/写入前拒绝，已经接受的导出仍可在关闭后完成。

原导出路径、HTML 主题回退与工具渲染、JSONL 当前分支格式、同步/异步返回类型和原错误保持；导出不修改源会话。此登记限于 `AgentSession` 两个入口，不代表独立文件导出器或任意扩展后台工作已受会话控制，也不新增后台全集证明、恢复调度或 RPC 能力。未核实所有者及 `BackgroundKnown=false` 保留，普通跨后端切换继续关闭。

第 100 单元模型刷新与运行时退出的顺序等待（原生提交 `d6d1b5a1c3c3e2b89c38f0a877670b89eb34e3eb`，父提交为上述 `8aa54e6d…`）：`ModelRuntime.refresh()` 在首次配置读取前同步登记独立完成标记，保留原刷新实现、返回值和错误，并在实际 Promise 退出时释放；`settleModelRefreshes()` 只等待调用时已经开始的刷新，后来刷新不延长本次快照。供应商/虚拟模型注册等入口触发的无等待刷新也经过同一登记，首读取期间同步重入的退出等待不会漏掉当前刷新。

正常运行时销毁，以及失败替换已退役后的销毁，均在原 teardown 后先等待已有刷新，再调用原凭据退出等待，从而覆盖刷新期间才开始的凭据操作；保留原凭据快照语义、每生命周期销毁 Promise 复用及原工作许可释放。此边界只证明公开刷新 Promise 已退出，不代表底层供应商忽略取消或脱队工作已经退出，也不代表共享资源完整登记或任意后来操作排空；未核实所有者、`BackgroundKnown=false`、RPC 冻结与普通跨后端切换继续关闭。

第 101 单元运行时退出失败后的后续等待（原生提交 `7e2a0f753feb9ea71ce70b8d56ae3f35cd20a135`，父提交为上述 `d6d1b5a1…`）：普通销毁及失败替换后复用已有 teardown 的销毁，均顺序观察 teardown、已有模型刷新和凭据操作的退出。任何阶段失败都继续执行后面的等待，全部选中阶段结束后返回最先发生的原错误，包括以 `undefined` 拒绝的情况；不重试 abort、失效通知或销毁副作用。

保留原每生命周期销毁 Promise 复用及工作许可归属：普通销毁的继续许可持有到所有退出等待实际结束，失败替换已退役的生命周期不新增许可，也不借用其他活动通知。原刷新及凭据快照范围、源 JSONL 和错误对象保持。此修复不补做失败 teardown 中未执行的后续销毁动作，不代表底层脱队工作或共享资源全集已退出；未核实所有者、`BackgroundKnown=false`、RPC 冻结与普通跨后端切换继续关闭。

第 102 单元运行时退出的设置队列等待（原生提交 `080950874948e5d9b6c5cc90d35f1bc5bdc9b567`，父提交为上述 `7e2a0f75…`）：普通销毁及失败替换后复用已有 teardown 的销毁，在模型刷新及凭据等待之后调用现有 `SettingsManager.flush()`。即使前面阶段失败，仍等待本次设置队列快照退出，再返回最先发生的原错误；普通销毁的继续许可持有到该等待实际结束，失败替换已退役的生命周期不新增许可。

设置写入本身仍按原逻辑记录错误并由 `drainErrors()` 取出；若 flush 自身拒绝，仅在没有更早错误时作为退出错误返回，包括保留更早的 `undefined` 拒绝。保持现有写入顺序、调用时快照、销毁 Promise 复用及原生 JSONL；不重复设置写入、不扩展为后来新写入或共享资源整体排空证明。未核实所有者、`BackgroundKnown=false`、RPC 冻结与普通跨后端切换继续关闭。

第 103 单元普通会话替换前的设置快照等待（原生提交 `bcf9c4a46ebc087a2bdd08ef3ed7ffbbbff3b67c`，父提交为上述 `08095087…`）：普通 `/new`、恢复、分叉和 JSONL 导入共用的 teardown 成功后，先等待旧运行时的 `SettingsManager.flush()`，再允许创建新运行时。设置管理器在异步退出前按对象捕获，避免后续服务替换影响等待归属；旧生命周期的继续许可持有到设置快照实际退出。

flush 自身失败时保留原拒绝值（包括 `undefined`），不调用替换 factory，也不安装候选；当时 teardown 失败直接阻止替换，由后续销毁按已有退出流程等待设置；下文第 155 单元补齐了替换本身的失败等待。保持原设置快照及错误记录语义、源 JSONL 和退出 Promise 复用，不重复写入。此边界不覆盖新运行时 factory 和安装的完整生命周期，也不证明任意后来写入、其他共享资源或后台全集已退出；未核实所有者、`BackgroundKnown=false`、RPC 冻结与普通跨后端切换继续关闭。

第 104 单元新会话安装后的替换回调登记（原生提交 `09c69523556646bec88d3030eb8bfbe6c1a16aaf`，父提交为上述 `bcf9c4a4…`）：普通新建、恢复、分叉和 JSONL 导入在安装新会话后，从新生命周期取得独立继续许可，覆盖 setup、上下文刷新、界面重新绑定及 withSession 的实际 Promise 退出。保留原执行顺序，按本次安装的精确 session 对象传递管理器、重新绑定参数及替换上下文，避免异步等待后转而读取另一个会话对象。

成功或异常均在 finally 中只释放本次许可；回调等待中关闭准入也不提前释放或借用其他活动工作。回调失败仍传播原错误并保留已安装会话，不自动回滚、重试或重播；该登记不额外赋予回调内公共 API 关闭后的继续权。新运行时 factory 创建阶段、并行替换调度、其他后台所有者及 RPC 协商仍待后续覆盖，不能据此证明整个替换生命周期或后台全集已排空；未核实所有者、`BackgroundKnown=false` 和普通跨后端切换门禁保留。

第 105 单元整次会话替换的原生命周期工作登记（原生提交 `4ff05ff786fca73682a92d13acca13d709393751`，父提交为上述 `09c69523…`）：普通新建、恢复、分叉和 JSONL 导入在首个异步等待前各取得独立继续许可，持有至原入口的实际 Promise 退出，覆盖前置检查、关闭旧会话、设置快照等待、新运行时 factory、安装及新会话回调。修复旧 teardown 已完成而 factory 尚未返回时原生命周期工作数归零的空档；安装后原生命周期的整次替换许可与新生命周期的回调许可各有其所有者，分别在实际退出时释放。

四个入口复用同一私有包装，保留原内部顺序、返回值、原错误（含 `undefined`）及 teardown 的单次缓存语义，成功或异常均在 finally 仅释放本次许可。关闭后的晚到调用在入口拒绝，不借其他活动工作；关闭前已接收的两个并行替换各自持有原许可，不因共享 teardown 提前释放。该登记不赋予内部公共 API 额外的关闭后继续权，也未解决并发安装归属、候选清理或退出排空；其他后台所有者、未核实所有者、`BackgroundKnown=false` 与普通跨后端切换门禁保留。

第 106 单元并发替换的候选安装归属（原生提交 `c250fdf04c800b4385c5f0d7246e1e6a9ff86ae5`，父提交为上述 `4ff05ff7…`）：普通新建、恢复、分叉和 JSONL 导入在首个异步等待前捕获精确源 session；复用或启动旧会话 teardown 前，以及 factory 返回后安装候选前，均核对源 session 仍是当前会话。两个已接受替换中先安装者保留，迟到候选通过独立运行时执行既有 abort、关闭事件、会话销毁、模型刷新、凭据与设置等待，实际退出后才以 `Session replacement source is no longer current` 拒绝；原替换许可持有到候选清理退出。

候选清理失败时以 `AggregateError` 同时保留源冲突和清理原错误，包括 `undefined`；不安装迟到候选，不触发胜者的重新绑定，也不删除候选原生记录。前置事件迟到返回同样不能拆除后来安装的会话。保持原安装顺序和既有按生命周期销毁后允许新安装的语义，不自动重试、回滚或重播；清理失败后的资源补偿、替换回调与后续替换交错、进程整体退出排空及共享后台全集仍待覆盖，未核实所有者、`BackgroundKnown=false` 与普通跨后端切换门禁保留。

第 107 单元替换回调返回后的当前会话身份检查（原生提交 `c047c2abb43978520bcb54857374eacf2d889ec0`，父提交为上述 `c250fdf0…`）：新会话安装后，setup、重新绑定及 withSession 每次异步回调成功返回时，核对最初捕获的精确 session 仍是当前会话。回调等待期间若另一替换先完成安装，旧流程在返回处以 `Session replacement source is no longer current` 拒绝，不能继续刷新旧上下文、执行后续重新绑定或 withSession，也不能把失效替换报告为成功。

保留已运行回调的实际退出等待和原许可，仅在 finally 释放各自工作；回调自身拒绝时仍原样传播原错误，包括 `undefined`。回调内再次调用会话替换可正常完成内层替换，外层在返回后明确拒绝，不串行阻塞或撤销新会话。仅检查 session 身份，不以关闭标记否定仍属当前会话的已接受回调；不取消或回滚回调已产生的副作用，回调内部自行持有旧对象的操作、清理失败后的资源补偿、进程整体退出与共享后台全集仍待审计，未核实所有者、`BackgroundKnown=false` 与普通跨后端切换门禁保留。

第 108 单元替换前置事件迟到返回的目标操作门禁（原生提交 `1f929443c271bb68fde04c8695f247c04b6787c5`，父提交为上述 `c047c2ab…`）：普通新建、恢复、分叉和 JSONL 导入在前置事件允许继续后，立即核对最初捕获的源 session 仍是当前会话，再读取目标、创建分段或复制外部文件。前置事件等待期间若另一替换先安装新会话，旧流程以 `Session replacement source is no longer current` 拒绝；不再等到 teardown 才发现冲突，避免迟到分叉和导入已新增原生 JSONL 后才失败。

保留前置事件取消优先语义：迟到事件明确取消时仍返回 `cancelled: true`，不改变正常源会话上的导入、原错误与各自工作许可的退出。回归通过恢复同一原生文件为新 session 实例，复现旧实现分叉及导入各多出一份 JSONL；修复后目标操作不执行，胜者会话、服务、工作协调器及原生文件不变。此门禁不取消或回滚扩展内部副作用，不替代候选清理补偿、整体退出排空和后台全集审计；未核实所有者、`BackgroundKnown=false` 及普通跨后端切换门禁继续保留。

第 109 单元宿主失效回调失败后的原生会话清理（原生提交 `7f7eb6e1b7296fcc5154e7f9da636b52b00076fa`，父提交为上述 `1f929443…`）：关闭事件退出后，按原顺序执行宿主 beforeSessionInvalidate 回调及原生 session.dispose；宿主回调抛错时仍执行原生清理，避免已退役会话的扩展上下文继续有效。两步各执行一次；若都失败则保留首个错误，包括 `undefined`，不重试或重播宿主清理。

普通退出及替换失败后的退出均沿原生命周期缓存 promise，继续等待模型刷新、凭据及设置快照，并在实际退出后释放各自许可；无关通知不被借用或释放，原生 JSONL 逐字保持。本单元仅补齐宿主回调失败后漏执行的 session.dispose，不改变此前 abort 或关闭事件失败的处理，也不保证 session.dispose 自身抛错后所有资源均已清理；整体退出排空、候选清理补偿和后台全集仍待审计，未核实所有者、`BackgroundKnown=false` 与普通跨后端切换门禁继续保留。

第 110 单元原生会话销毁的取消异常隔离（原生提交 `309764ee92d11eee60950cc7664dcbbaffb63f40`，父提交为上述 `7f7eb6e1…`）：session.dispose 按原顺序分别尝试 retry、compaction、branch summary、Bash 和底层 Agent 的取消；每项单独捕获异常，前一项失败不再跳过后续取消。保持原来不向调用方抛出取消钩子异常的语义，包括抛出 `undefined`，随后沿原路径使扩展上下文失效并清理监听器及缓存资源。

对已经接受且阻塞在真实扩展处理器内的手动压缩、树摘要，前一取消项抛错后仍发出各自真实 AbortSignal；关闭后工作和处理器许可保持至实际退出，迟到摘要不写入原生记录，无关通知不被借用或释放。本单元不把发出取消等同于任务已经退出，不改变宿主 teardown 更早阶段 abort 或关闭事件失败的处理，也不补偿 invalidate、监听器、缓存或其他清理自身抛错；共享后台全集、进程整体退出与普通跨后端实机验收仍未完成，原门禁保留。

第 111 单元公开取消失败后的实际空闲等待（原生提交 `7328db74f359510bc04de61e4dfc6eb8e2b107bf`，父提交为上述 `309764ee…`）：AgentSession.abort 按原顺序分别尝试 retry、compaction、branch summary 及底层 Agent 的取消，前一项同步抛错不再跳过后续项或 waitForIdle。保留运行开始及 before-settle 的取消标记；等待真实空闲后再抛出首个错误，包括 `undefined`。若没有取消错误，空闲等待自身的错误继续原样传播；不重试取消或重播操作。

真实扩展处理器仍阻塞时，压缩及树摘要均收到取消信号，公开 abort 或宿主 dispose 的 promise 仍保持等待，关闭后的原任务、处理器及宿主许可持有至实际退出；迟到摘要不安装，原生 JSONL、leaf 和无关通知保持。本单元只修复取消尝试及既有 isIdle 边界的等待，不扩大 isIdle 对后台工作的覆盖，不保证取消本身未生效的任务能够退出，也不改变宿主收到 abort 错误后跳过关闭事件及清理的既有行为；后台全集、关闭失败补偿与普通跨后端实机验收仍待完成，原门禁保留。

第 112 单元关闭事件派发失败后的宿主与原生会话清理（原生提交 `9d0db03b28e3a99f543fcd2c37ff0c3ad3bc9647`，父提交为上述 `7328db74…`）：session_shutdown 整次派发实际退出并抛错后，仍按原顺序尝试宿主 beforeSessionInvalidate 回调和原生 session.dispose；保留派发的首个错误，包括 `undefined`，后续清理自身抛错不覆盖它。普通处理器错误已被原错误通道处理时仍保持原成功行为，不重试处理器、重播关闭事件或清理。

真实关闭处理器仍阻塞时，宿主及原生会话均不提前清理，工作与处理器许可保持至实际退出；派发错误后原扩展上下文真实失效，普通退出及替换失败后的退出继续沿原 promise 等待已有模型刷新、凭据和设置快照，源 JSONL 与无关通知保持。本单元只接通已经退出的关闭派发失败路径，不改变更早 abort 失败时停止后续关闭与清理的行为，也不保证 session.dispose 自身失败后的全部资源补偿；整体退出排空、后台全集及普通跨后端实机验收仍未完成，原门禁保留。

第 113 单元原生会话销毁清理步骤的失败隔离（原生提交 `2eaf60f427264e63c90f0079fea45d13c5484bf2`，父提交为上述 `9d0db03b…`）：设置写入观察退订、五项取消、扩展上下文失效、Agent 退订、会话监听器清空、缓存回调清空与取消、供应商会话资源清理仍按原顺序逐项尝试；前面的非取消清理抛错不再跳过后续步骤，全部尝试后抛出首个非取消错误，包括 `undefined`。五项取消继续逐项吞掉异常，供应商资源清理自身的 AggregateError 沿原通道保留，不重试失败步骤。

真实设置与 Agent 订阅退订、扩展失效、CacheWarmer 取消及已注册会话资源钩子覆盖正常和失败顺序；宿主 dispose 仍等待设置快照实际退出，继续许可持有至原 promise 退出，无关通知、原生 JSONL 保持不变，重复宿主 dispose 不重播清理。本单元只保证独立步骤均被尝试，不保证抛错步骤内部已完整释放，不新增资源补偿或强制终止，也不改变宿主更早 abort 失败后的停止行为；整体退出排空、后台全集与跨后端实机验收仍待完成，原门禁保留。

第 114 单元替换上下文发送的原扩展实例失效检查（原生提交 `83e2c6de4ca2bcd81ddb3b935eabc46d0584738c`，父提交为上述 `2eaf60f4…`）：ReplacedSessionContext 改由创建它的 ExtensionRunner 组装，沿用命令上下文的延迟属性描述符；sendMessage 与 sendUserMessage 每次调用先检查该原实例是否仍有效，再委托原会话发送方法。普通重载成功或资源重载失败后，同一个 AgentSession 与工作协调器仍开放时，旧上下文以及从中取出的发送函数均在进入会话方法前拒绝，不借新扩展实例继续发送。

新上下文仍可真实保存自定义消息并派发用户输入，公开上下文类型、选项和原发送错误保持；重载前已经接受并进入原 input 处理器的发送保留原工作许可至实际退出，不因本次新增的入口检查被提前结束。失效发送不追加原生 JSONL 或启动新任务，未核实所有者及 `BackgroundKnown=false` 保留。本单元只接通两种发送入口，不代表旧上下文所有回调副作用、整体退出排空、后台全集或跨后端实机验收已完成，普通切换仍关闭。

第 115 单元旧扩展上下文异步 UI 弹窗的调用门禁（原生提交 `4075036cec5de2c8b71ecf34560b491c9a5e4df0`，父提交为上述 `83e2c6de…`）：ExtensionRunner 的统一弹窗入口先检查创建该包装的原扩展实例仍有效，再登记任务、调用宿主 UI 或派发提示生命周期事件。保存的 ctx.ui 以及取出的 select、confirm、input、editor、custom 方法，在普通重载成功或资源重载失败后均拒绝，不因同一会话的工作协调器仍开放而继续调用旧 UI。

新实例的五种弹窗保持原返回值及开始/结束事件；重载前已经接受的弹窗和原实例的提示事件处理器继续持有各自许可至实际退出，原生 JSONL 与无关通知不变。既有销毁回归仅将迟到弹窗的错误预期从关闭准入改为原实例失效，单独关闭协调器的原准入检查保持。本单元只覆盖五种异步弹窗入口，不代表同步 UI 方法、终端监听器或组件内部回调的生命周期审计完成；后台全集、整体退出排空及跨后端实机验收仍待完成，未核实所有者与 `BackgroundKnown=false` 保留，普通切换仍关闭。

第 116 单元旧扩展上下文同步 UI 方法的调用门禁（原生提交 `53d391a2140b3442424199ebf74a58a77b7074e7`，父提交为上述 `4075036c…`）：ExtensionRunner 对 22 个同步 UI 方法使用保留原函数签名与调用接收者的局部包装，在调用宿主前检查创建该包装的原扩展实例。保存的 ctx.ui、展开保存的 UI 对象及取出的通知、状态、编辑器、主题、widget、终端监听注册等方法，在普通重载成功或资源重载失败后，同一工作协调器仍开放时也拒绝，不通过旧 UI 读取或修改宿主。

新实例保持参数、同步返回值、调用接收者及原错误（含 `undefined`）；widget 的文本和组件工厂两种重载保持，已接受注册返回的退订函数仍可在实例失效后执行。既有两处将空对象强制伪装为完整 UI 的测试夹具改用已有有效 UI。本单元只覆盖同步方法的调用入口，不取消已经注册的监听器，不登记或包裹组件工厂、监听器及其他内部回调；这些回调的生命周期、后台全集、整体退出排空及跨后端实机验收仍待完成，未核实所有者与 `BackgroundKnown=false` 保留，普通切换仍关闭。

第 117 单元已注册终端输入回调的实例隔离与实际执行登记（原生提交 `02a6dfc60f726f3f85948eba5360ed929e53090d`，父提交为上述 `53d391a2…`）：ExtensionRunner 注册终端监听时向宿主传入绑定原扩展实例的同步回调。普通重载、资源重载失败或销毁使原实例失效后，即使宿主仍持有旧回调，执行时也直接返回 `undefined`，不调用原监听器、不消费或改写输入。仍有效的实例使用已有处理器工作所有者登记每次真实调用，并在同步返回或抛错时释放；关闭准入后不借用无关活动许可启动新回调。

注册宿主与监听器的调用接收者、同步返回对象、原错误（含 `undefined`）和原退订函数保持；已接受回调中同步重入失效或关闭时，保留原执行结果及许可至实际返回，后续旧回调保持无操作。本单元不自动取消或反注册监听器，不覆盖组件工厂或其他内部回调，也不代表终端实机、后台全集或整体退出排空验收完成；未核实所有者与 `BackgroundKnown=false` 保留，普通切换仍关闭。

第 118 单元已注册自动补全工厂的实例隔离与实际执行登记（原生提交 `0fe5205771705f18ad5f18c8a65d151c86f327ef`，父提交为上述 `02a6dfc6…`）：ExtensionRunner 注册自动补全包装器时向宿主传入绑定原扩展实例的同步工厂。普通重载、资源重载失败或销毁使原实例失效后，即使宿主仍持有旧工厂，执行时也直接返回传入的当前 provider，不调用原工厂、不替换当前 provider。仍有效的实例使用已有处理器工作所有者登记每次真实调用，并在同步返回或抛错时释放；关闭准入后不借用无关活动许可启动新工厂调用。

注册宿主与工厂的调用接收者、输入及返回对象身份、同步返回语义和原错误（含 `undefined`）保持；已接受工厂中同步重入失效或关闭时，保留原执行结果及许可至实际返回，后续旧工厂直接保留当前 provider。本单元不取消或移除已注册工厂，不包装已经返回的 provider 内部 `getSuggestions`/`applyCompletion` 方法，也不覆盖其他组件工厂或内部回调；后台全集、整体退出排空及终端/跨后端实机验收仍待完成，未核实所有者与 `BackgroundKnown=false` 保留，普通切换仍关闭。

第 119 单元自动补全 provider 方法的实例隔离与实际执行登记（原生提交 `49ca1445a569aaa20d7af562be003a0558baa2f9`，父提交为上述 `0fe52057…`）：ExtensionRunner 对工厂返回的新 provider 创建独立的类型化包装对象，使用同一包装上下文内的 WeakMap 保持重复返回同一 provider 时的包装对象身份；工厂直接返回传入的当前 provider 时保持透传身份。包装后的 `getSuggestions`、`applyCompletion` 与可选的 `shouldTriggerFileCompletion` 分别登记每次真实调用；异步建议请求持有原处理器工作许可直到实际 Promise 退出，不因调用方取消、重载或关闭准入而提前释放。有效调用保留原 provider 接收者、参数、方法结果及原错误（含 `undefined`），同步方法仍同步返回。

普通重载、资源重载失败或销毁使原实例失效后，即使宿主保存或分离调用旧包装方法，新建议请求返回 `null`，应用补全保持输入行与光标不变，可选文件补全判断返回 `false`，均不进入旧 provider；仍有效但已关闭准入的实例不借无关活动许可启动新方法调用。可选方法缺失时仍缺失，`triggerCharacters` 读取保留原数组；不修改或代理共享原对象，因此冻结的 provider 也可包装。该单元明确改变新 provider 的返回对象身份，但保留包装身份稳定与当前 provider 透传，不覆盖其他组件内部回调、属性自定义 getter 的副作用、共享 provider 自行脱队的后台工作或整体退出排空；未核实所有者与 `BackgroundKnown=false` 保留，普通切换仍关闭。

第 120 单元自动补全触发字符属性读取的实例隔离与实际执行登记（原生提交 `79cba672b3e1b01654f4f74849145854ba011f28`，父提交为上述 `49ca1445…`）：已返回的 provider 包装对象读取 `triggerCharacters` 时，先检查原 ExtensionRunner 是否失效，再使用已有处理器工作所有者登记实际同步读取。普通重载、资源重载失败或销毁后返回 `undefined`，不执行旧 provider 的自定义 getter；仍有效但已关闭准入时，不借无关活动许可读取属性。

每次有效读取保留原 provider 接收者、动态数组身份、属性缺失及原错误（含 `undefined`），同步返回或抛错后仅释放自身工作。已接受 getter 内同步重入失效或关闭时，保留原结果与许可至实际返回，之后的旧属性读取不再调用 getter。本单元不新增缓存、不修改原对象，不覆盖其他组件内部回调或共享 provider 自行脱队的后台工作；整体退出排空、后台全集与跨后端实机验收仍待完成，未核实所有者与 `BackgroundKnown=false` 保留，普通切换仍关闭。

第 121 单元 footer/header 组件工厂的原实例隔离与实际同步执行登记（原生提交 `df0f09cafcc0ef5f9b71173a806f587776ec0b0f`，父提交为上述 `79cba672…`）：`setFooter` 与 `setHeader` 注册入口继续检查原 ExtensionRunner，传给宿主的工厂再绑定同一实例。宿主保存工厂后，普通重载、资源重载失败或销毁使旧实例失效时，实际调用在进入扩展代码前拒绝；有效工厂每次调用通过已有处理器所有者登记至同步返回或抛错，关闭准入后不借其他活动通知执行。

绑定工厂保留宿主注册调用和工厂执行的接收者、参数顺序与对象身份、原组件返回值、原错误（含 `undefined`）及 `undefined` 恢复内置组件的入口。已接受工厂内同步重入失效或关闭时，持有自身许可至实际返回，不中途取消、不重放；返回组件不包装、不修改。该单元仅覆盖两类工厂，尚未覆盖组件的 `render`、`invalidate`、`dispose` 或其他保存回调及后台工作，不能据此声明后台全集或整体退出排空；未核实所有者、`BackgroundKnown=false` 和普通切换关闭仍保留。

第 122 单元 widget 组件工厂的原实例隔离与实际同步执行登记（原生提交 `91810456f99d26ded2933a0b519d0ee9aca8ad2e`，父提交为上述 `df0f09ca…`）：`setWidget` 注册时继续检查原 ExtensionRunner，仅将函数内容通过已有组件工厂绑定传给宿主。宿主立即调用或保留后调用时，有效工厂通过同一处理器所有者登记至同步返回或抛错；普通重载、资源重载失败或销毁后的旧工厂在进入扩展代码前拒绝，关闭准入后不借其他活动通知执行。

字符串数组与 `undefined` 清除入口透传，保留注册调用的参数个数、key、options、接收者及数组身份；工厂保留执行接收者、参数、冻结组件原对象和原错误（含 `undefined`）。已接受工厂内同步重入失效或关闭时持有自身许可至实际返回，不中途取消或重放。该单元不包装返回组件，不覆盖其后续 `render`、`invalidate`、`dispose`、编辑器或 custom 工厂及后台全集，未核实所有者、`BackgroundKnown=false` 与普通切换关闭仍保留。

第 123 单元编辑器工厂的原实例隔离与实际同步执行登记（原生提交 `a924538c7854e27e0e9fc234629be019b7c9d3ef`，父提交为上述 `91810456…`）：`setEditorComponent` 注册入口继续检查原 ExtensionRunner，传给宿主的编辑器工厂通过已有组件工厂绑定。宿主立即执行，或保存后经 `getEditorComponent` 取回再执行时，有效工厂每次调用通过同一处理器所有者登记至同步返回或抛错；普通重载、资源重载失败或销毁后的旧工厂在进入扩展代码前拒绝，关闭准入后不借其他活动通知执行。

保留宿主及工厂接收者、TUI/主题/快捷键参数身份、冻结编辑器返回对象、原错误（含 `undefined`）与 `undefined` 恢复入口。已接受工厂内同步重入失效或关闭时，保留自身许可至实际返回，后续旧工厂调用拒绝且不重放。该单元不包装返回编辑器，不覆盖其后续方法、custom 工厂及其他保存回调或后台全集；未核实所有者、`BackgroundKnown=false` 和普通切换关闭仍保留。

第 124 单元 custom 工厂的原实例隔离与实际异步执行登记（原生提交 `c935fc7e71d08b80339accf8a889ee0b37287cd4`，父提交为上述 `a924538c…`）：`ui.custom` 保留原有 UI 提示登记，并将工厂通过已有组件工厂绑定交给宿主。宿主立即或保存后执行时，旧 runner 失效后的调用在进入扩展代码前拒绝；有效调用使用同一处理器所有者登记，同步返回或抛错时释放，异步工厂则持有至自身 Promise 真正退出。关闭准入后的新执行不借其他通知继续。

保留工厂接收者、TUI/主题/快捷键及 done 参数身份、options、冻结组件返回对象与同步/异步原错误（含 `undefined`）。`done()` 仍按原时机结束外层提示；若工厂之后仍等待，提示结束、重载、失效或关闭均不提前释放工厂自身许可，重叠工厂分别退出。该单元不包装返回组件，也不覆盖 overlayOptions/onHandle 等其他保存回调或组件后续方法；未核实所有者、`BackgroundKnown=false` 与普通切换关闭仍保留。

第 125 单元 custom 的 onHandle 保存回调的原实例隔离与实际执行登记（原生提交 `599167d038a09c10d1a87f7b8a5bf5d4c8f894ed`，父提交为上述 `c935fc7e…`）：`ui.custom` 在存在 onHandle 时以已有组件工厂绑定包装回调，保留外层提示与工厂的登记。受控宿主立即或保存后调用时，先核查原 runner 是否有效，再通过既有处理器所有者登记实际执行；同步返回或抛错时释放，实际返回 Promise 时等待其真正退出。旧实例重载、资源重载失败或销毁后拒绝保存回调；关闭准入后不借其他通知继续。

保留回调接收者、原 OverlayHandle 身份、静态嵌套 options 身份，以及同步/异步原错误（含 `undefined`）；不修改冻结的原 options，没有回调时原 options 或 `undefined` 直接透传。已经接收的回调可跨重入失效、关闭或异步等待退出，外层提示提前结束不释放回调自身工作。本单元不包装 handle 方法，也不覆盖 overlayOptions 的函数或属性读取、返回组件后续方法及其他后台工作；未核实所有者、`BackgroundKnown=false` 与普通切换关闭仍保留。

第 126 单元 custom 动态 overlayOptions 函数的原实例隔离与实际执行登记（原生提交 `76c5c25b36185e96c8915a8df5605a8d6b47e6dd`，父提交为上述 `599167d0…`）：`ui.custom` 将动态定位函数通过已有组件工厂绑定交给宿主，并保留已有 onHandle 包装。受控宿主立即或保存后调用时，先核查原 runner 是否有效，再通过既有处理器所有者登记本次实际执行，持有至同步返回或抛错。重载、资源重载失败或销毁后的保存函数在进入扩展代码前拒绝，关闭准入后的新调用不借其他通知继续。

保留函数接收者、逐次动态结果与返回对象身份、同步原错误（含 `undefined`），不修改冻结的原 options；静态 overlayOptions 及缺省 options 保持原对象透传，无 onHandle 的动态配置同样绑定。已接收的定位执行可跨同步重入失效与关闭完成，外层提示与实际定位分别登记。该单元不包装静态配置属性 getter、返回 OverlayOptions 或组件后续方法，也不证明其他后台工作已排空；未核实所有者、`BackgroundKnown=false` 与普通切换关闭仍保留。

第 127 单元 custom overlay visible 可见性回调的原实例隔离与实际执行登记（原生提交 `557f047b51ff3007956f060786d704cab052bd84`，父提交为上述 `76c5c25b…`）：静态 OverlayOptions 及动态定位函数逐次返回的 OverlayOptions 若包含 visible，交给宿主前创建带绑定回调的配置副本。受控宿主保存后反复调用时，通过既有处理器所有者登记本次实际执行，持有至同步返回或抛错；原 runner 重载、资源重载失败或销毁后直接返回 false，不执行旧扩展代码。关闭准入但尚未失效时，新调用在进入扩展前拒绝，不借其他通知继续。

保留回调接收者、终端宽高参数、逐次布尔结果及同步原错误（含 `undefined`），不修改冻结的原配置；不含 visible 的配置仍保持原对象透传。已接收的可见性调用可跨同步重入失效与关闭完成，之后调用返回 false。包含 visible 的配置通过副本交付，动态函数返回该类配置时也遵循此规则；本单元不覆盖配置属性 getter、组件/editor 后续方法或其他后台工作，不证明生产后台全集归零。未核实所有者、`BackgroundKnown=false` 与普通切换关闭仍保留。

第 128 单元 footer 分支变化订阅及保存通知回调的原实例隔离与实际执行登记（原生提交 `dfb00eb2c8538141d17a44dde6d64bed8b9301c0`，父提交为上述 `557f047b…`）：footer 工厂接收只读 provider 的四方法门面，保留 TUI、主题、工厂接收者及组件返回身份。`onBranchChange` 在原 runner 有效时通过既有处理器所有者登记实际订阅，保存的通知回调在每次执行时独立登记至同步返回、抛错或实际 Promise 退出；重载、资源重载失败或销毁后直接忽略通知，不执行旧扩展代码。关闭准入但尚未失效时拒绝新订阅与通知，不借其他通知继续。

同一原回调复用稳定包装，保持宿主 Set 的重复订阅去重；保留通知接收者、同步/异步原错误（含 `undefined`）及已接收回调跨失效/关闭后的实际退出。原宿主退订函数直接返回，失效或关闭后仍可清理。门面改变 provider 对象身份，三个只读方法仍逐次调用原 provider 并保留原接收者和数据结果；本单元不登记这三个读取方法，也不包装返回组件、其他属性 getter 或后台全集。未核实所有者、`BackgroundKnown=false` 与普通切换关闭仍保留。

第 129 单元自定义消息保存渲染器的原实例隔离与实际执行登记（原生提交 `74cabf521a9e9379ef460f040707fb3ff99726b3`，父提交为上述 `dfb00eb2…`）：`getMessageRenderer` 为选中的原渲染函数返回稳定包装，保留首个扩展优先与缺省 `undefined`。普通消息组件构造、展开及失效重建每次调用保存渲染器时，通过既有处理器所有者登记实际同步执行，持有至返回或抛错。原 runner 重载、资源重载失败或销毁后返回 `undefined`，不执行旧扩展代码，沿用普通组件显示原生消息内容的既有回退。

保留调用接收者、消息/选项/主题参数、冻结组件返回身份及原错误（含 `undefined`）；关闭准入但尚未失效时拒绝新调用，不借其他通知。已接收渲染器可跨同步重入失效与关闭完成，之后不重播。返回组件的后续方法未包装，其他属性 getter 与后台全集仍待审计；未核实所有者、`BackgroundKnown=false` 与普通切换关闭仍保留。

第 130 单元 footer 保存只读 provider 的原实例隔离与实际读取登记（原生提交 `bfc616d23f91d931a46f437cfdb44d0e15336912`，父提交为上述 `74cabf52…`）：`getGitBranch`、`getExtensionStatuses` 与 `getAvailableProviderCount` 复用既有工厂绑定器，在触碰原 provider 前检查原 runner 并登记实际同步调用，持有至返回或抛错。重载、资源重载失败或销毁后的保存读取拒绝执行；关闭准入但尚未失效时也不借其他活动通知读取宿主。

保留原 provider 接收者、同步返回及状态 Map 身份、原错误（含 `undefined`），已经接收的读取可跨同步重入失效与关闭完成，之后拒绝重复调用。分支订阅、通知和关闭后退订路径保持原行为；返回组件后续方法、其他 getter 与后台全集仍待审计，未核实所有者、`BackgroundKnown=false` 与普通切换关闭仍保留。

第 131 单元自定义会话条目保存渲染器的原实例隔离与实际执行登记（原生提交 `f2f357ca6af6490a48ba77c9f9bf67bd323bef0e`，父提交为上述 `bfc616d2…`）：`getEntryRenderer` 为选中的原渲染函数返回稳定包装，保留首个扩展优先与缺省 `undefined`。普通条目组件构造、展开、输出间距变化及失效重建每次调用保存渲染器时，通过既有处理器所有者登记实际同步执行，持有至返回或抛错。原 runner 重载、资源重载失败或销毁后返回 `undefined`，不执行旧扩展代码，沿用普通条目组件的空内容行为。

保留调用接收者、条目/选项/主题参数、冻结组件返回身份及原错误（含 `undefined`）；关闭准入但尚未失效时拒绝新调用，不借其他通知，普通组件沿既有错误框显示该拒绝。已接收渲染器可跨同步重入失效与关闭完成，之后不重播。返回组件的后续方法未包装，其他 getter 与后台全集仍待审计；未核实所有者、`BackgroundKnown=false` 与普通切换关闭仍保留。

第 132 单元保存 Markdown 转换器的原实例隔离与实际执行登记（原生提交 `f78473371bd4fbdac7c108ad0a850c5434ed335f`，父提交为上述 `f2f357ca…`）：`getMarkdownTransformers` 保留扩展加载顺序、每次获取的新包装及消息类型筛选，在匹配类型的每次实际同步转换中，通过既有处理器所有者登记工作并持有至返回或抛错。原 runner 重载、资源重载失败或销毁后直接返回传入 Markdown，不再执行旧扩展；未选中的消息类型保持原文且不登记工作。

保留原转换器的裸函数调用语义、上下文对象身份、流式状态/宽度/消息标识/时间戳及原错误（含 `undefined`）。关闭准入但尚未失效时拒绝匹配类型的新调用，不借其他通知；普通 `createMarkdownTransform` 沿既有异常回退保留当前文本并继续后续转换。已接收转换可跨同步重入失效与关闭完成，之后不重播；不改变组件后续方法或其他 getter，也不据此证明后台全集。未核实所有者、`BackgroundKnown=false` 与普通切换关闭仍保留。

第 133 单元工具渲染解析同步链的原实例隔离与实际执行登记（原生提交 `47a40df154f06c45aa7bfc41bdcc4c06e8cd9a4f`，父提交为上述 `f7847337…`）：`resolveToolRenderers` 在有扩展解析器时，复用既有处理器所有者登记整次同步选择链，覆盖扩展解析器、同步 `next` 与默认渲染器，持有至实际返回或抛错。原 runner 重载、资源重载失败或销毁后直接调用默认路径，不再执行旧解析器；无扩展解析器的调用仍直接使用默认路径，不制造扩展工作。

保留原加载顺序、数组成员调用接收者、重复 `next` 调用、覆盖与回退顺序、渲染器对象身份及原错误（含 `undefined`）。关闭准入但尚未失效时拒绝新的扩展解析，不借其他通知；已接收链中同步关闭后，下游沿本次原登记完成，不重新准入。链内同步失效后，后续 `next` 跳过旧解析器转到默认路径。该单元只覆盖同步选择链，解析器保存后延迟调用的 `next`、返回后的 `renderCall`/`renderResult`、组件方法及其他 getter 仍待覆盖；不据此证明后台全集。未核实所有者、`BackgroundKnown=false` 与普通切换关闭仍保留。

第 134 单元保存工具渲染解析 next 的独立准入与实际执行登记（原生提交 `223cd01905afb0682a29fbecf636bf8b61bbdfbc`，父提交为上述 `47a40df1…`）：每次解析保留本次同步链的局部执行标记。链内 `next` 沿本次已接受登记继续，原同步链退出后保存的 `next` 再次调用则复用既有处理器所有者独立准入，覆盖下游解析器与默认路径至实际返回或抛错。标记在 finally 恢复，原解析器或后续调用抛错（含 `undefined`）不会让之后调用误借已结束的工作。

保留原加载顺序、数组成员调用接收者、重复调用、结果身份及原错误；不同解析调用保存的 `next` 不借另一解析的同步任务。未失效但关闭准入后拒绝新的保存调用，不借其他通知；已接受保存调用内同步关闭后，下游继续沿本次原登记收尾。原 runner 失效后保存调用直接回到默认路径，不执行旧扩展；调用中同步失效后跳过剩余旧解析器。原生 JSONL 不变。返回后的渲染函数、组件/editor 后续方法、其他 getter、后台全集与 RPC 协商仍待覆盖；未核实所有者、`BackgroundKnown=false` 与普通切换关闭保留。

第 135 单元扩展返回工具渲染函数的失效隔离与实际执行登记（原生提交 `438e43fe3ea60ead035c0eb4ab388aa645c33a39`，父提交为上述 `223cd019…`）：解析器自己返回的 `renderCall` / `renderResult` 绑定原 runner，每次实际同步调用先检查实例并复用既有处理器所有者登记，持有至返回或抛错。原 runner 失效后拒绝旧渲染函数，普通工具组件沿既有调用/结果回退显示原生内容；未失效但关闭准入后拒绝新调用，不借其他通知，已接受调用内同步失效或关闭仍沿原登记收尾。保留调用接收者、参数、返回组件身份以及原 Error/`undefined`。

扩展工具渲染定义使用稳定门面，不改动冻结原对象；动态替换或删除两个方法仍按读取时的值生效，上游展开下游已绑定方法不重复登记。仅委托默认路径的定义保留原对象及函数身份，仅含 renderShell 的覆盖和无解析器路径保持原样。含自定义渲染方法的扩展定义及方法身份会变为绑定对象/函数，既有顺序测试同步改为验证绑定行为，默认身份断言保留。返回组件后续方法、定义属性 getter 的副作用、后台全集和 RPC 协商未覆盖；未核实所有者、`BackgroundKnown=false` 与普通切换关闭继续保留，原生 JSONL 不变。

第 136 单元工具渲染门面属性读取的准入与实际工作登记（原生提交 `4db823017dc5e85d339da51ec0e1715e3abe1c40`，父提交为上述 `438e43fe…`）：已有扩展工具渲染门面的 `renderShell`、`renderCall`、`renderResult` 每次读取均先检查原 runner，并复用既有处理器所有者登记至同步读取返回或抛错。原 runner 失效或关闭准入后，在触及原定义 getter 前拒绝，不借其他活动通知；已接受 getter 内同步失效或关闭仍持有本次登记到退出。保留原定义接收者、动态属性缺失、冻结对象、方法缓存以及 Error/`undefined` 的原样传播，读取结束后的渲染函数仍独立登记。

普通工具组件的三个属性读取入口增加异常回退：调用/结果渲染属性读取失败时使用既有内容回退，shell 属性读取失败时按默认 shell 处理，避免实例失效、关闭或扩展 getter 异常使普通历史显示失败。直接读取门面的调用方仍收到原错误；原生 JSONL 不变。仅委托默认路径和仅含 renderShell 的原对象仍透传，本单元不证明这些路径的 getter 隔离，也不覆盖返回组件后续方法、其他 getter、后台全集或 RPC 协商；未核实所有者、`BackgroundKnown=false` 与普通切换关闭保留。

第 137 单元扩展运行时失效时事件订阅清理的异常隔离（原生提交 `815b4959caf71a45f13338a771b99636b4e32657`，父提交为上述 `4db82301…`）：`createExtensionRuntime().invalidate()` 仍先标记原运行时失效，再按原顺序逐项尝试事件退订；某项抛错后继续清理其余项，最后清空登记并抛出首个原错误，含 `undefined`。已退订项、失败项及同步重入的失效调用均不重播，保留首次失效消息、宿主监听和旧扩展 API 的拒绝行为。

本单元只保证其余退订继续尝试。若退订函数在实际移除前抛错，该项监听仍可能存在且继续响应，不能把清空登记视为成功移除或后台排空证明，也不自动重试这个未知状态的操作。失败加载时的 discard 清理、其他宿主清理步骤内部补偿、后台全集及 RPC 协商仍待覆盖；未核实所有者、`BackgroundKnown=false` 与普通切换关闭保留。

第 138 单元扩展加载失败时事件订阅清理的异常隔离（原生提交 `073e954ea51bb623aa665ec36154295bebaa7e55`，父提交为上述 `815b4959…`）：`createExtensionAPI().discard()` 仍先标记本次加载失败，再按原顺序逐项尝试加载期间的事件退订；某项抛错后继续其余项，清空本次待提交登记后抛出首个原清理错误，含 `undefined`。没有清理错误时仍传播原加载错误；初始化工厂失败和提交阶段失败沿用相同清理路径，保留已有清理错误优先级，不改变成功扩展、宿主监听或旧失败 API 的拒绝行为。

本单元不重播失败退订，也不回滚提交失败前已应用的修改；若退订在实际移除前抛错，该项监听仍可能残留并响应，其他项继续清理，不能据此声称补偿成功或后台全集排空。组件及编辑器后续回调、其他宿主清理步骤内部补偿、后台全集及 RPC 协商仍待覆盖；未核实所有者、`BackgroundKnown=false` 与普通切换关闭保留。

第 139 单元已退订及失败加载扩展的残留事件回调隔离（原生提交 `5a8638f1ea9dcf626dae33b463d5aaa34cc57144`，父提交为上述 `073e954e…`）：`events.on` 为每次订阅保存活动标志，在尝试底层移除前关闭该标志；保存的事件快照或物理残留监听再次调用时，在工作准入和扩展代码前直接忽略。加载失败状态同时阻止清理重入触发尚未轮到退订的同次加载回调；保留原退订错误及其 `undefined` 语义、宿主监听和其他成功扩展。

已开始的异步回调继续持有原登记，直到处理器及原错误报告实际退出，退订、运行时失效或关闭准入均不提前释放。底层退订实际移除前抛错仍可能留下物理监听，本单元不自动重试或声称移除成功；运行时失效清理中尚未轮到退订的其他订阅重入、组件及编辑器后续回调、其他内部清理、后台全集及 RPC 协商仍待覆盖。未核实所有者、`BackgroundKnown=false` 与普通切换关闭保留。

第 140 单元运行时失效清理期间的事件重入隔离（原生提交 `7f2e9d4ead33b757cabf60a02a759d5688eaed3a`，父提交为上述 `5a8638f1…`）：`events.on` 保存的报告处理器在本次订阅及加载状态检查后、工作准入前，使用原运行时的 `assertActive()` 检查失效状态；失效则直接忽略该次晚到通知。运行时在开始逐项退订前已经失效，因此第一项底层退订重入触发后续尚未退订监听时，也不会执行旧扩展代码或进入错误报告；宿主监听仍照常收到事件。

已开始的异步处理仍沿原 try/catch/finally 持有登记到处理器及错误报告实际退出；保留首个底层清理错误（包括 `undefined`）、逐项清理顺序、物理残留边界及失效消息。本单元不重试物理移除、不取消已开始回调，不新增所有者或 RPC 能力；组件及编辑器后续回调、其他内部清理与后台全集仍待覆盖。未核实所有者、`BackgroundKnown=false` 与普通切换关闭保留。

第 141 单元已返回展示组件的渲染隔离与登记（原生提交 `9ee5ac92057fc1fe6091d815ea06d6d563ade595`，父提交为上述 `7f2e9d4e…`）：footer、header 及函数式 widget 工厂返回的组件绑定原扩展 runner；保存的 `render`/`invalidate` 在原 runner 失效后分别返回空行及忽略调用，不再进入旧扩展方法。有效调用在读取原方法属性前准入，并沿既有处理器工作登记持有至同步方法实际退出；关闭后的新调用在属性 getter 前拒绝，已接收调用即使同步重入失效或关闭也按原结果退出，不借用其他活动通知。

组件门面使用独立目标以支持冻结原对象，并缓存同一组件的绑定身份；保留原方法 receiver、返回行数组身份、动态方法替换、原错误（包括 `undefined`）、继承能力、focus 写入及私有字段清理方法。原生 JSONL 不变，编辑器/custom 返回组件、其他扩展能力方法及属性 getter 仍未接入；清理能力在失效或关闭后继续透传，不把它们算作已有工作登记。未核实所有者、`BackgroundKnown=false`、普通切换关闭及 RPC 能力边界保持。

第 142 单元已返回编辑器组件的渲染隔离与登记（原生提交 `07ed1c587b0bdf3ca45572b04d558f7e31b528bc`，父提交为上述 `9ee5ac92…`）：`setEditorComponent` 保存工厂改用上一单元的展示组件绑定，返回编辑器的 `render`/`invalidate` 因而绑定原扩展 runner；失效后分别返回空行及忽略调用，有效调用在读取原方法属性前准入，并持有既有处理器登记至同步方法实际退出。关闭后的新调用不读取旧 getter，也不借用其他活动通知；已接收调用在同步重入失效或关闭后仍保持原结果及实际退出时机。

复用原组件门面，不新增所有者或取消路径；保留冻结对象、同一编辑器的稳定绑定、原 receiver、缓存行数组身份、动态方法替换及 Error/`undefined`。文本读写、输入、宿主 onSubmit/onChange 赋值、focus、继承能力及私有字段清理仍按原对象执行；这些非渲染能力及其他 getter 仍透传，未计为已登记。原生 JSONL 不变，custom 返回组件、编辑器其余操作及后台全集仍待覆盖；未核实所有者、`BackgroundKnown=false`、普通切换关闭及 RPC 能力边界保持。

第 143 单元已返回 custom 组件的渲染隔离与登记（原生提交 `38a6b5881498c3d0c5d91a2429ae6d67187ba90d`，父提交为上述 `07ed1c58…`）：`ui.custom` 保存工厂复用展示组件绑定，兼容同步返回组件与异步返回组件；同步形式仍同步返回，异步形式在原工厂完成后绑定组件，并沿既有处理器工作登记持有至绑定结果实际退出。`done()` 提前完成提示不提前释放仍在等待的异步工厂；关闭或原 runner 失效后才返回的已接收结果仍完成绑定，不取消或重播原工厂。

返回组件的 `render`/`invalidate` 绑定原 runner，失效后返回空行及忽略调用；有效调用在读取原方法 getter 前准入，并持有原同步登记至实际退出。关闭后的新调用不借其他活动通知；已接收渲染在同步重入失效或关闭后保留原结果。保留冻结对象、同一组件的稳定绑定、原 receiver、缓存行数组身份、动态方法替换、原 Error/`undefined`、focus/input/overlay width 及私有字段清理；其他非渲染能力和 getter 仍透传，未算作已登记。原生 JSONL 不变，不新增所有者、RPC 能力或取消路径；后台全集及普通恢复/UI/原 CLI 实机验收仍待覆盖，未核实所有者、`BackgroundKnown=false` 与普通切换关闭保留。

第 144 单元已返回组件键盘输入的失效隔离与登记（原生提交 `3848c7cd6e922d0c4f5fef8c44de2f4ea44109ed`，父提交为上述 `38a6b588…`）：footer/header/widget、编辑器及同步/异步 custom 工厂共用组件门面，对可选 `handleInput` 的属性读取和保存方法调用分别执行原 runner 失效检查与既有处理器工作准入。失效后的属性读取返回 `undefined`，保存的输入方法忽略晚到调用；有效调用在读取原 getter 前准入，执行时保留原 receiver，并持有本次登记至实际返回或异步结果退出。关闭后的新读取和调用不借其他活动通知，已接收调用在重入失效或关闭后仍按原结果收尾。

保留缺失的可选输入能力、冻结原组件、稳定方法绑定、动态替换、保存旧方法的原函数语义、显式替代 receiver、原 Error/`undefined` 和私有字段清理；不新增所有者、取消或重播路径，原生 JSONL 不变。该覆盖只针对 `handleInput`，编辑器其他文本操作、鼠标及其他能力/getter、清理内部补偿和后台全集仍待覆盖；未核实所有者、`BackgroundKnown=false`、普通切换关闭及 RPC 边界保留。

第 145 单元已返回组件鼠标输入的失效隔离与登记（原生提交 `6d749c119e39707dc3450aa61d9ee8e9b3016105`，父提交为上述 `3848c7cd…`）：footer/header/widget、编辑器及同步/异步 custom 工厂共用组件门面，对可选 `handleMouse` 的属性读取和保存方法调用分别执行原 runner 失效检查与既有处理器工作准入。失效后的属性读取及保存方法调用返回 `undefined`；有效读取在原 getter 前准入，实际调用保留原 receiver、事件参数和结果对象身份，已接收调用重入失效或关闭时仍持有本次登记至实际返回。关闭后的新读取和调用不借其他活动通知。

保留缺失的可选鼠标能力、冻结原组件、稳定方法绑定、动态替换、保存旧方法的原函数语义、显式替代 receiver、原 Error/`undefined` 和失效后的私有字段清理；不新增所有者、取消或重播路径，不改变 TUI 鼠标协议及捕获/聚焦/重绘结果，源 JSONL 逐字不变。该覆盖只针对 `handleMouse`，编辑器其他文本操作、其他能力/getter、清理内部补偿和后台全集仍待覆盖；未核实所有者、`BackgroundKnown=false`、普通切换关闭及 RPC 边界保留。

第 146 单元已返回编辑器文本写入的失效隔离与登记（原生提交 `c55e76edbc702122a0a41277c966a76e556cf68a`，父提交为上述 `6d749c11…`）：对 `setText` 和可选 `insertTextAtCursor` 的属性读取与保存方法调用，复用返回组件门面执行原 runner 失效检查和既有处理器工作准入。失效后的必需 `setText` 保持稳定空操作，可选插入属性返回 `undefined`，保存方法忽略晚到写入；有效读取在原 getter 前准入，实际调用保留原 receiver，并登记到同步返回或异步实际退出。关闭后的新读取和调用不借其他活动通知，已接收写入重入失效或关闭后仍按原结果收尾。

保留缺失的可选插入能力、冻结原组件、稳定方法绑定、动态替换、保存旧方法、显式替代 receiver、原 Error/`undefined` 和私有字段清理，源 JSONL 逐字不变；不新增所有者、取消或重播。`getText/getExpandedText` 继续按原方式透传，供宿主切换编辑器时恢复文本，不能将本次写入隔离当作文本读取或其他能力的工作登记。新增回归针对编辑器，未把共享门面的其他组件算作逐项验收；其他编辑器操作、能力/getter、清理内部补偿和后台全集仍待覆盖，未核实所有者、`BackgroundKnown=false`、普通切换关闭及 RPC 边界保留。

第 147 单元已返回编辑器历史写入的失效隔离与登记（原生提交 `b837615f00bfa3f3944e66da3cb79567f830baf1`，父提交为上述 `c55e76ed…`）：将可选 `addToHistory` 纳入现有文本写入门禁，原 getter 读取前及保存方法每次调用分别使用原 runner 的既有处理器工作准入。失效后的属性读取返回 `undefined`，保存方法忽略晚到历史写入；关闭后的新读取和调用不借其他活动通知，已接收调用重入失效或关闭后仍持有本次登记至同步返回或异步实际退出。

保留可选历史能力缺失、冻结原组件、稳定方法绑定、动态替换、保存旧函数、原 receiver 与显式替代 receiver、原 Error/`undefined`、私有字段清理及宿主恢复草稿所需的文本读取，源 JSONL 逐字不变。不新增所有者、公共 API、取消或重播，仅复用既有门面条件；其他编辑器能力/getter、文本读取、清理内部补偿与后台全集仍待覆盖，未核实所有者、`BackgroundKnown=false`、普通切换关闭及 RPC 边界保留。

第 148 单元已返回编辑器补全 provider 安装的失效隔离与登记（原生提交 `e553a8bfba783cfb793bd51eeac7b69becb3a20f`，父提交为上述 `b837615f…`）：将可选 `setAutocompleteProvider` 纳入现有写入门禁，原 getter 读取前及保存方法每次调用分别使用原 runner 的既有处理器工作准入。失效后的属性读取返回 `undefined`，保存方法忽略晚到安装；关闭后的新读取和调用不借其他活动通知，已接收调用重入失效或关闭后仍持有本次登记至同步返回或异步实际退出。

保留 provider 参数原对象、可选能力缺失、冻结原组件、稳定方法绑定、动态替换、保存旧函数、原 receiver 与显式替代 receiver、原 Error/`undefined`、私有字段清理及宿主恢复草稿所需的文本读取，源 JSONL 逐字不变。不新增所有者、公共 API、取消或重播，仅复用既有门面条件；新增回归针对编辑器安装入口，其他 setter/能力 getter、文本读取、清理内部补偿与后台全集仍待覆盖，未核实所有者、`BackgroundKnown=false`、普通切换关闭及 RPC 边界保留。

第 149 单元已返回编辑器外观设置的失效隔离与登记（原生提交 `23bb17f89231149e1c968dff3378e85824ffe325`，父提交为上述 `e553a8bf…`）：将可选 `setPaddingX` 与 `setAutocompleteMaxVisible` 纳入现有写入门禁，原 getter 读取前及保存方法每次调用分别使用原 runner 的既有处理器工作准入。失效后的属性读取返回 `undefined`，保存方法忽略晚到设置；关闭后的新读取和调用不借其他活动通知，已接收调用重入失效或关闭后仍持有本次登记至同步返回或异步实际退出。

保留数值参数、两项设置独立性、可选能力缺失、冻结原组件、稳定方法绑定、动态替换、保存旧函数、原 receiver 与显式替代 receiver、原 Error/`undefined`、私有字段清理及宿主恢复草稿所需的文本读取，源 JSONL 逐字不变。不新增所有者、公共 API、取消或重播，仅复用既有门面条件；新增回归针对编辑器设置入口，其他能力/getter、文本读取、清理内部补偿与后台全集仍待覆盖，未核实所有者、`BackgroundKnown=false`、普通切换关闭及 RPC 边界保留。

第 150 单元有效编辑器文本读取登记（原生提交 `f7634e2a591189797be369aea3544fd41ea7a425`，父提交为上述 `23bb17f8…`）：有效扩展实例的 `getText` 与可选 `getExpandedText` 在读取原 getter 前、以及每次调用保存方法时，分别通过原 runner 的既有处理器工作准入。关闭后的新读取和调用不借其他活动通知；已接收调用重入失效或关闭后，仍持有本次登记至同步返回或异步实际退出。

保留可选能力缺失、稳定方法绑定、动态替换、保存旧函数、原 receiver 与显式替代 receiver、返回值、原 Error/`undefined` 及私有字段清理。失效后仍按原行为直接读取（包括保存方法的晚到调用），因为宿主替换编辑器时需要恢复未提交草稿；此路径尚未登记，不表示任意失效回调已隔离。源 JSONL 逐字不变，不新增所有者、公共 API、取消或重播；其他能力/getter、清理内部补偿和后台全集仍待覆盖，未核实所有者、`BackgroundKnown=false`、普通切换关闭及 RPC 边界保留。

第 151 单元运行时取消失败后的关闭与清理（原生提交 `0a8b5820583a6eff1373106773184050395cc28a`，父提交为上述 `f7634e2a…`）：普通退出或会话替换中，取消报错但旧会话已经通过现有 `isIdle` 检查时，继续派发关闭事件、执行宿主失效回调和原生会话清理。后续阶段失败不覆盖首次取消错误（包括 `undefined`）；失败的替换不创建新运行时，后续退出复用原清理结果，不重复派发或清理。

如果取消失败时旧会话仍忙，则原样返回失败，不提前派发关闭或释放旧会话。这里的空闲仅指现有前台运行与压缩等状态，不证明全部后台工作已退出。既有资源等待顺序、未核实所有者、`BackgroundKnown=false`、普通切换关闭及 RPC 边界均不变。

第 152 单元替换前置事件返回后的独立退出门禁（原生提交 `5a5b7ba4106e90cacb1320ff60291cfce6e43c56`，父提交为上述 `0a8b5820…`）：普通新建、恢复、分叉和 JSONL 导入在前置事件允许继续后，先核对源会话身份，再判断独立退出是否已关闭工作准入。此检查发生在后续目标读取、创建或拷贝前，避免迟到的前置事件导致分叉或导入留下目标文件。

保留扩展明确取消的结果，以及已经进入替换清理的并发调用共享该清理的原行为。不改变导入在前置事件前的路径检查和目录准备，不补偿已经落盘的目标；未核实所有者、`BackgroundKnown=false`、普通切换关闭及 RPC 边界均不变。

第 153 单元新会话安装后的独立退出检查（原生提交 `ad3a3eb15d564b4d30d550425a00e29ba09ade0c`，父提交为上述 `5a5b7ba4…`）：新会话已安装后，setup、重新绑定及 withSession 回调返回时，先核对当前会话身份，再检查宿主是否已请求独立退出；setup 后的同步上下文刷新也在返回后检查。普通新建、恢复、分叉及 JSONL 导入因此不会在退出后继续下一阶段或报告替换成功。

检查沿用宿主当前生命周期的退出 Promise，不把单独关闭工作准入等同于退出请求；已接收回调仍可实际退出，原回调拒绝值（包括 `undefined`）保持优先，且不重复清理、不改写源原生记录。此单元不增加后台全集证明或 RPC 能力，不补偿已经创建的目标文件；未核实所有者、`BackgroundKnown=false` 和普通切换关闭均保留。

第 154 单元原生会话销毁的同步重入隔离（原生提交 `00325359e04fe41929212a763cfb3f30a0bc5893`，父提交为上述 `ad3a3eb1…`）：`AgentSession.dispose()` 在关闭准入及调用取消或清理钩子前标记当前销毁已经开始；回调同步重入时直接同步返回，不重复关闭、取消或清理资源。原链的逐项尝试、首个清理错误（包括 `undefined`）以及资源清理原有的 AggregateError 聚合保持。

保护仅覆盖当前同步调用，并在 finally 中复位，因此本次销毁成功或抛错后的后续显式 `dispose()` 仍沿既有行为执行。此单元不补偿失败清理步骤内部，也不证明全部后台工作已退出；未核实所有者、`BackgroundKnown=false`、普通切换关闭及 RPC 边界均保留。

第 155 单元替换清理失败后的设置等待（原生提交 `86365e5f63864992bbc5671c49f1b06642a5f030`，父提交为上述 `00325359…`）：旧会话 teardown 成功或失败后，均等待原设置管理器的 flush 完成，再释放替换清理的工作登记。取消操作、宿主失效或原生会话清理报错时，不再跳过已排队设置写入的等待；即使后续 flush 也拒绝，仍传播最先发生的原清理错误，包括 `undefined`。

保留成功清理后的原等待顺序，不启动失败替换的新运行时，也不重复取消或清理。此单元不扩大到之后新加入的设置写入或共享模型、凭据操作的完整排空，不证明后台全集；未核实所有者、`BackgroundKnown=false`、普通切换关闭及 RPC 边界均保留。

其他后台所有者、除已接模型/思考、扩展生命周期、输入/运行、底层流事件/轮次边界、SDK 上下文/请求头、预热入口及决策、前台请求默认供应商回调、普通工具前后事件、嵌套工具链、压缩生命周期及扩展手动压缩完成/错误回调、树导航摘要事件、SDK 独立摘要发送、bug report 摘要、会话 HTML/JSONL 导出、跨新底层运行、settled 延后动作、UI 提示微任务、MCP 登记变化、运行时退出/替换关闭事件和会话命名变化事件以外的真实调用方，以及尚未显式绑定的独立循环、共享资源整体登记和扩展覆盖审计及 RPC 协商仍待后续接入（已开始凭据写入及调用时已排队操作和本地同步的退出等待，以及运行时退出前已有模型刷新与其后凭据操作的顺序等待、退出失败后的后续等待与首错保持、运行时退出的已排队设置写入等待及普通替换创建新运行时前的设置快照等待及旧会话清理失败后的设置等待与首错保持、新会话安装后的 setup/重新绑定/withSession 回调登记及整次普通替换跨 factory/安装/回调的原生命周期独立登记、并发替换源归属与迟到候选退出、替换回调返回后的当前会话身份检查、新会话安装后的替换回调及同步上下文刷新返回后的独立退出检查，以及前置事件返回后的源会话身份和独立退出门禁、宿主失效回调失败后仍执行原生会话清理与首错保持，以及原生 dispose 五项取消的异常隔离、公开 abort 的逐项取消尝试及实际空闲等待和首错保持，以及关闭事件派发实际退出后失败仍执行宿主及原生会话清理和首错保持、运行时取消报错但已空闲时继续关闭与清理并保留首错、原生 dispose 非取消清理步骤逐项尝试及首错保持、原生 dispose 取消与清理回调的同步重入隔离及保护复位、替换上下文两种发送操作、五种异步 UI 弹窗及 22 个同步 UI 方法调用前的原扩展实例失效检查，以及已注册终端输入回调、自动补全工厂及其返回 provider 三个补全方法与触发字符属性读取、footer/header、widget、编辑器组件、custom 工厂、onHandle 回调、动态 overlayOptions 函数及静态/动态配置的 visible 可见性回调，以及 footer 分支变化订阅、保存通知回调、三个只读 provider 方法、自定义消息与自定义会话条目保存渲染器、Markdown 转换器、工具渲染解析同步链、保存 next、扩展返回的 renderCall/renderResult 及工具渲染门面三个属性读取的失效隔离及实际执行登记，以及扩展运行时失效及扩展加载失败时事件退订逐项尝试及首错保持、已退订或失败加载扩展的残留事件回调隔离及运行时失效清理中尚未退订监听的重入隔离，以及 footer/header/widget、编辑器及同步/异步 custom 工厂已返回组件 render/invalidate 的失效隔离及实际同步执行登记，以及这些返回组件 handleInput 属性读取与键盘输入处理、handleMouse 属性读取与鼠标输入处理，以及编辑器 setText/insertTextAtCursor 属性读取与文本写入、addToHistory 属性读取与历史写入、setAutocompleteProvider 属性读取与补全 provider 安装、setPaddingX/setAutocompleteMaxVisible 属性读取与编辑器外观设置的失效隔离及实际退出登记，以及有效编辑器 getText/getExpandedText 属性和文本读取的准入与实际退出登记已补齐，但不代表失效编辑器草稿读取已登记，也不代表共享凭据的完整工作登记、底层供应商脱队工作的退出或之后新操作的排空）；除 settled 延后动作、自定义消息及 Bash 批次的未尝试后缀已保留队列入口外，其他已取出却未追加的工作、关闭后没有合法继续路径的待处理动作及进程重启恢复仍待后续实现。未核实所有者继续阻止生产冻结，不能把已接入的直接运行、通知、缓存预热、Bash、上下文操作、扩展生命周期、所选运行时命令执行及注册命令/快捷键回调、事件回调、MCP 注册变化、模型/思考设置、UI 提示、会话命名、扩展同步存储、公共工具选择、六个同步设置入口、共享设置队列的生产接线、显式绑定的独立循环或真实调度测试当成后台全集归零证明。

可复现源码随本仓库保存在 [`0001-session-work-coordinator.patch`](../runtime/pi/patches/0001-session-work-coordinator.patch)、[`0002-session-input-and-run-work.patch`](../runtime/pi/patches/0002-session-input-and-run-work.patch)、[`0003-deferred-custom-message-work.patch`](../runtime/pi/patches/0003-deferred-custom-message-work.patch)、[`0004-agent-queue-work.patch`](../runtime/pi/patches/0004-agent-queue-work.patch)、[`0005-agent-run-work.patch`](../runtime/pi/patches/0005-agent-run-work.patch)、[`0006-cache-warmer-work.patch`](../runtime/pi/patches/0006-cache-warmer-work.patch)、[`0007-bash-work.patch`](../runtime/pi/patches/0007-bash-work.patch)、[`0008-context-operation-work.patch`](../runtime/pi/patches/0008-context-operation-work.patch)、[`0009-extension-lifecycle-work.patch`](../runtime/pi/patches/0009-extension-lifecycle-work.patch)、[`0010-extension-exec-work.patch`](../runtime/pi/patches/0010-extension-exec-work.patch)、[`0011-extension-event-work.patch`](../runtime/pi/patches/0011-extension-event-work.patch)、[`0012-extension-mcp-change-work.patch`](../runtime/pi/patches/0012-extension-mcp-change-work.patch)、[`0013-model-selection-work.patch`](../runtime/pi/patches/0013-model-selection-work.patch)、[`0014-ui-prompt-work.patch`](../runtime/pi/patches/0014-ui-prompt-work.patch)、[`0015-session-info-work.patch`](../runtime/pi/patches/0015-session-info-work.patch)、[`0016-extension-storage-work.patch`](../runtime/pi/patches/0016-extension-storage-work.patch)、[`0017-tool-selection-work.patch`](../runtime/pi/patches/0017-tool-selection-work.patch)、[`0018-session-settings-work.patch`](../runtime/pi/patches/0018-session-settings-work.patch)、[`0019-settings-write-work.patch`](../runtime/pi/patches/0019-settings-write-work.patch)、[`0020-session-work-fork.patch`](../runtime/pi/patches/0020-session-work-fork.patch)、[`0021-session-settings-write-binding.patch`](../runtime/pi/patches/0021-session-settings-write-binding.patch)、[`0022-direct-loop-work.patch`](../runtime/pi/patches/0022-direct-loop-work.patch)、[`0023-extension-command-work.patch`](../runtime/pi/patches/0023-extension-command-work.patch)、[`0024-extension-handler-work.patch`](../runtime/pi/patches/0024-extension-handler-work.patch)、[`0025-extension-dispatch-work.patch`](../runtime/pi/patches/0025-extension-dispatch-work.patch)、[`0026-dispatch-handler-inheritance.patch`](../runtime/pi/patches/0026-dispatch-handler-inheritance.patch)、[`0027-model-dispatch-source.patch`](../runtime/pi/patches/0027-model-dispatch-source.patch)、[`0028-lifecycle-dispatch-source.patch`](../runtime/pi/patches/0028-lifecycle-dispatch-source.patch)、[`0029-input-run-dispatch-source.patch`](../runtime/pi/patches/0029-input-run-dispatch-source.patch)、[`0030-stream-dispatch-source.patch`](../runtime/pi/patches/0030-stream-dispatch-source.patch)、[`0031-sdk-request-dispatch-source.patch`](../runtime/pi/patches/0031-sdk-request-dispatch-source.patch)、[`0032-cache-request-work-source.patch`](../runtime/pi/patches/0032-cache-request-work-source.patch)、[`0033-cache-decision-dispatch-source.patch`](../runtime/pi/patches/0033-cache-decision-dispatch-source.patch)、[`0034-provider-callback-dispatch-source.patch`](../runtime/pi/patches/0034-provider-callback-dispatch-source.patch)、[`0035-tool-hook-dispatch-source.patch`](../runtime/pi/patches/0035-tool-hook-dispatch-source.patch)、[`0036-nested-tool-work-source.patch`](../runtime/pi/patches/0036-nested-tool-work-source.patch)、[`0037-compaction-dispatch-source.patch`](../runtime/pi/patches/0037-compaction-dispatch-source.patch)、[`0038-tree-dispatch-source.patch`](../runtime/pi/patches/0038-tree-dispatch-source.patch)、[`0039-summary-request-dispatch-source.patch`](../runtime/pi/patches/0039-summary-request-dispatch-source.patch)、[`0040-bug-report-summary-work.patch`](../runtime/pi/patches/0040-bug-report-summary-work.patch)、[`0041-run-admission-source.patch`](../runtime/pi/patches/0041-run-admission-source.patch)、[`0042-settled-action-work-source.patch`](../runtime/pi/patches/0042-settled-action-work-source.patch)、[`0043-ui-prompt-dispatch-source.patch`](../runtime/pi/patches/0043-ui-prompt-dispatch-source.patch)、[`0044-mcp-dispatch-source.patch`](../runtime/pi/patches/0044-mcp-dispatch-source.patch)、[`0045-runtime-shutdown-work-source.patch`](../runtime/pi/patches/0045-runtime-shutdown-work-source.patch)、[`0046-session-info-dispatch-source.patch`](../runtime/pi/patches/0046-session-info-dispatch-source.patch)、[`0047-production-dispatch-binding.patch`](../runtime/pi/patches/0047-production-dispatch-binding.patch)、[`0048-settled-action-recovery.patch`](../runtime/pi/patches/0048-settled-action-recovery.patch)、[`0049-credential-write-settlement.patch`](../runtime/pi/patches/0049-credential-write-settlement.patch)、[`0050-credential-operation-settlement.patch`](../runtime/pi/patches/0050-credential-operation-settlement.patch)、[`0051-compaction-callback-work.patch`](../runtime/pi/patches/0051-compaction-callback-work.patch)、[`0052-custom-message-batch-recovery.patch`](../runtime/pi/patches/0052-custom-message-batch-recovery.patch)、[`0053-run-startup-failure-settlement.patch`](../runtime/pi/patches/0053-run-startup-failure-settlement.patch)、[`0054-bash-message-batch-recovery.patch`](../runtime/pi/patches/0054-bash-message-batch-recovery.patch)、[`0055-run-final-cleanup-settlement.patch`](../runtime/pi/patches/0055-run-final-cleanup-settlement.patch)、[`0056-manual-compaction-controller-ownership.patch`](../runtime/pi/patches/0056-manual-compaction-controller-ownership.patch)、[`0057-auto-compaction-completion-error.patch`](../runtime/pi/patches/0057-auto-compaction-completion-error.patch) 与 [`0058-tree-navigation-cancellation.patch`](../runtime/pi/patches/0058-tree-navigation-cancellation.patch) 与 [`0059-manual-compaction-cancellation.patch`](../runtime/pi/patches/0059-manual-compaction-cancellation.patch) 与 [`0060-session-export-work.patch`](../runtime/pi/patches/0060-session-export-work.patch) 与 [`0061-model-refresh-settlement.patch`](../runtime/pi/patches/0061-model-refresh-settlement.patch) 与 [`0062-runtime-disposal-failure-settlement.patch`](../runtime/pi/patches/0062-runtime-disposal-failure-settlement.patch) 与 [`0063-runtime-settings-settlement.patch`](../runtime/pi/patches/0063-runtime-settings-settlement.patch) 与 [`0064-runtime-replacement-settings.patch`](../runtime/pi/patches/0064-runtime-replacement-settings.patch) 与 [`0065-runtime-incoming-replacement-work.patch`](../runtime/pi/patches/0065-runtime-incoming-replacement-work.patch) 与 [`0066-runtime-replacement-work.patch`](../runtime/pi/patches/0066-runtime-replacement-work.patch) 与 [`0067-runtime-candidate-ownership.patch`](../runtime/pi/patches/0067-runtime-candidate-ownership.patch) 与 [`0068-runtime-superseded-callback-work.patch`](../runtime/pi/patches/0068-runtime-superseded-callback-work.patch) 与 [`0069-runtime-preflight-ownership.patch`](../runtime/pi/patches/0069-runtime-preflight-ownership.patch) 与 [`0070-runtime-invalidation-cleanup.patch`](../runtime/pi/patches/0070-runtime-invalidation-cleanup.patch) 与 [`0071-session-disposal-abort-isolation.patch`](../runtime/pi/patches/0071-session-disposal-abort-isolation.patch) 与 [`0072-session-abort-failure-settlement.patch`](../runtime/pi/patches/0072-session-abort-failure-settlement.patch) 与 [`0073-runtime-shutdown-failure-cleanup.patch`](../runtime/pi/patches/0073-runtime-shutdown-failure-cleanup.patch) 与 [`0074-session-disposal-cleanup-isolation.patch`](../runtime/pi/patches/0074-session-disposal-cleanup-isolation.patch) 与 [`0075-replaced-context-message-lifetime.patch`](../runtime/pi/patches/0075-replaced-context-message-lifetime.patch) 与 [`0076-ui-prompt-stale-context.patch`](../runtime/pi/patches/0076-ui-prompt-stale-context.patch) 与 [`0077-ui-sync-stale-context.patch`](../runtime/pi/patches/0077-ui-sync-stale-context.patch) 与 [`0078-terminal-input-callback-work.patch`](../runtime/pi/patches/0078-terminal-input-callback-work.patch) 与 [`0079-autocomplete-factory-work.patch`](../runtime/pi/patches/0079-autocomplete-factory-work.patch) 与 [`0080-autocomplete-provider-work.patch`](../runtime/pi/patches/0080-autocomplete-provider-work.patch) 与 [`0081-autocomplete-metadata-work.patch`](../runtime/pi/patches/0081-autocomplete-metadata-work.patch) 与 [`0082-component-factory-work.patch`](../runtime/pi/patches/0082-component-factory-work.patch)、[`0083-widget-factory-work.patch`](../runtime/pi/patches/0083-widget-factory-work.patch)、[`0084-editor-factory-work.patch`](../runtime/pi/patches/0084-editor-factory-work.patch)、[`0085-custom-factory-work.patch`](../runtime/pi/patches/0085-custom-factory-work.patch)、[`0086-custom-handle-work.patch`](../runtime/pi/patches/0086-custom-handle-work.patch)、[`0087-custom-overlay-options-work.patch`](../runtime/pi/patches/0087-custom-overlay-options-work.patch)、[`0088-custom-overlay-visible-work.patch`](../runtime/pi/patches/0088-custom-overlay-visible-work.patch)、[`0089-footer-branch-work.patch`](../runtime/pi/patches/0089-footer-branch-work.patch)、[`0090-message-renderer-work.patch`](../runtime/pi/patches/0090-message-renderer-work.patch)、[`0091-footer-provider-read-work.patch`](../runtime/pi/patches/0091-footer-provider-read-work.patch)、[`0092-entry-renderer-work.patch`](../runtime/pi/patches/0092-entry-renderer-work.patch)、[`0093-markdown-transformer-work.patch`](../runtime/pi/patches/0093-markdown-transformer-work.patch)、[`0094-tool-renderer-resolver-work.patch`](../runtime/pi/patches/0094-tool-renderer-resolver-work.patch)、[`0095-tool-renderer-next-work.patch`](../runtime/pi/patches/0095-tool-renderer-next-work.patch)、[`0096-tool-renderer-work.patch`](../runtime/pi/patches/0096-tool-renderer-work.patch)、[`0097-tool-renderer-property-work.patch`](../runtime/pi/patches/0097-tool-renderer-property-work.patch)、[`0098-runtime-invalidation-cleanup.patch`](../runtime/pi/patches/0098-runtime-invalidation-cleanup.patch)、[`0099-load-discard-cleanup.patch`](../runtime/pi/patches/0099-load-discard-cleanup.patch)、[`0100-event-retirement-work.patch`](../runtime/pi/patches/0100-event-retirement-work.patch)、[`0101-event-invalidation-reentry.patch`](../runtime/pi/patches/0101-event-invalidation-reentry.patch)、[`0102-component-render-work.patch`](../runtime/pi/patches/0102-component-render-work.patch)、[`0103-editor-render-work.patch`](../runtime/pi/patches/0103-editor-render-work.patch)、[`0104-custom-render-work.patch`](../runtime/pi/patches/0104-custom-render-work.patch)、[`0105-component-input-work.patch`](../runtime/pi/patches/0105-component-input-work.patch)、[`0106-component-mouse-work.patch`](../runtime/pi/patches/0106-component-mouse-work.patch)、[`0107-editor-text-work.patch`](../runtime/pi/patches/0107-editor-text-work.patch)、[`0108-editor-history-work.patch`](../runtime/pi/patches/0108-editor-history-work.patch)、[`0109-editor-autocomplete-work.patch`](../runtime/pi/patches/0109-editor-autocomplete-work.patch)、[`0110-editor-appearance-work.patch`](../runtime/pi/patches/0110-editor-appearance-work.patch)、[`0111-editor-read-work.patch`](../runtime/pi/patches/0111-editor-read-work.patch)、[`0112-runtime-abort-cleanup.patch`](../runtime/pi/patches/0112-runtime-abort-cleanup.patch)、[`0113-runtime-preflight-close.patch`](../runtime/pi/patches/0113-runtime-preflight-close.patch)、[`0114-runtime-incoming-dispose.patch`](../runtime/pi/patches/0114-runtime-incoming-dispose.patch)、[`0115-session-disposal-reentry.patch`](../runtime/pi/patches/0115-session-disposal-reentry.patch)、[`0116-runtime-replacement-failure-settings.patch`](../runtime/pi/patches/0116-runtime-replacement-failure-settings.patch)。在上述官方基点的干净工作树，按 `0001` → `0002` → `0003` → `0004` → `0005` → `0006` → `0007` → `0008` → `0009` → `0010` → `0011` → `0012` → `0013` → `0014` → `0015` → `0016` → `0017` → `0018` → `0019` → `0020` → `0021` → `0022` → `0023` → `0024` → `0025` → `0026` → `0027` → `0028` → `0029` → `0030` → `0031` → `0032` → `0033` → `0034` → `0035` → `0036` → `0037` → `0038` → `0039` → `0040` → `0041` → `0042` → `0043` → `0044` → `0045` → `0046` → `0047` → `0048` → `0049` → `0050` → `0051` → `0052` → `0053` → `0054` → `0055` → `0056` → `0057` → `0058` → `0059` → `0060` → `0061` → `0062` → `0063` → `0064` → `0065` → `0066` → `0067` → `0068` → `0069` → `0070` → `0071` → `0072` → `0073` → `0074` → `0075` → `0076` → `0077` → `0078` → `0079` → `0080` → `0081` → `0082` → `0083` → `0084` → `0085` → `0086` → `0087` → `0088` → `0089` → `0090` → `0091` → `0092` → `0093` → `0094` → `0095` → `0096` → `0097` → `0098` → `0099` → `0100` → `0101` → `0102` → `0103` → `0104` → `0105` → `0106` → `0107` → `0108` → `0109` → `0110` → `0111` → `0112` → `0113` → `0114` → `0115` → `0116` 顺序执行 `git apply --unidiff-zero "<该补丁的绝对路径>"`；`0002` 单独应用的基点是 `41df6a3eea491533645095f73913f69fb6132f49`，`0003` 单独应用的基点是 `bbb2a9c0548b4b89c7be3fe4fb109a2c830cb327`，`0004` 单独应用的基点是 `0ac180fa09d0385d94a8d4cd52b5aa91e7d3f8a0`，`0005` 单独应用的基点是 `18b22e30b96417a4cb8521ce3e3d2d56ceef2864`，`0006` 单独应用的基点是 `8892cfb2beae7369b88bc18543edeead85cf54f7`，`0007` 单独应用的基点是 `dd3eb5def597d227726c6373c92c6588f595842c`，`0008` 单独应用的基点是 `4b6c06fe5ffc3e37123f42aba57824253e58d6ab`，`0009` 单独应用的基点是 `b807614448a64d71f881e86ec709570e1fe9bd38`，`0010` 单独应用的基点是 `bf10407f842ab833ce9e5635843e44b6eca13ea8`，`0011` 单独应用的基点是 `5e02885664ce8610a19428a9b95b4c8f4a99c920`，`0012` 单独应用的基点是 `e439e3b0ef363c0443c7b28120c459174c2c81a6`，`0013` 单独应用的基点是 `a1eaa665d7ce3670edc0ebd0a9d47fc7683fd832`，`0014` 单独应用的基点是 `24b751fe099a0e77bb3735f635566c8ba0f8dfcb`，`0015` 单独应用的基点是 `7afff1e081e362caca5950176c3e435f087f2756`，`0016` 单独应用的基点是 `b8b5a517c7f645313f3ecbb7b60201f679a847e4`，`0017` 单独应用的基点是 `a90f1a307f5e70c34a50f8862c2962e6ec59eeb4`，`0018` 单独应用的基点是 `c7f561fc44223a55997d00678ec7d902234f5797`，`0019` 单独应用的基点是 `e900b9a134e6903bf12964413d0b5dff06d463fa`，`0020` 单独应用的基点是 `42c6355d98b7707535e2285493c695034dce4842`，`0021` 单独应用的基点是 `647c91d60cd64549f88fb7465dc0e94f98c98154`，`0022` 单独应用的基点是 `3344b8febece45c4640ca3a2c9006c2e05c3d532`，`0023` 单独应用的基点是 `df1e9802afa609c087464b208feae9819397c914`，`0024` 单独应用的基点是 `9949d439e7cdaba1134e22c31f87aacb08ca01e3`，`0025` 单独应用的基点是 `f351155950e2f9efcdf59d458091c7a9af049c54`，`0026` 单独应用的基点是 `efcc6760cbf1699b32431f8ffadce8c600184c0a`，`0027` 单独应用的基点是 `1a2d73959ab687dfe0222a40442f408c5207f812`，`0028` 单独应用的基点是 `3f7de0e03a0c48e66692caacd855c98225ed5fbf`，`0029` 单独应用的基点是 `fdeed785da929769ace52c62576a8313c092522e`，`0030` 单独应用的基点是 `812cd5e5741d1a091b470e4a52716f3387af86f0`，`0031` 单独应用的基点是 `d87b6c74161b0a79b60a92bf8b4bc184f43fc336`，`0032` 单独应用的基点是 `8614ee13bd02bb7abdadbe2688b77e771e776ac7`，`0033` 单独应用的基点是 `bbf06fddb705394298c5bbee73e0decb351a577c`，`0034` 单独应用的基点是 `8ce34074e07b021c86bbc51c68c2c17713e96a4b`，`0035` 单独应用的基点是 `7f20096f15dcf2d74556e1161c76f7ef9d570d91`，`0036` 单独应用的基点是 `e3c1d2c39bb6b2bb60b811f2073a93c682083071`，`0037` 单独应用的基点是 `1db05a8ae6076914dd79ac7f08220785099cbf48`，`0038` 单独应用的基点是 `73f2266013174bde9c2ae88ba8f6a364cc3c9446`，`0039` 单独应用的基点是 `ccf8c70497e85a03cdd1f417cdf348a28a11c9d7`，`0040` 单独应用的基点是 `0ec0cfef4747e9f9919366904f85dafeaa16a4d4`，`0041` 单独应用的基点是 `7aa3f7dba58dd72fb4822ed052675de9ba8cccf4`，`0042` 单独应用的基点是 `2f9f85be56bbf4445bea25ebee237aff12e55e81`，`0043` 单独应用的基点是 `aca443754a9304fdec93ac5ab0ffa964876e9d46`，`0044` 单独应用的基点是 `aea9248bf1c6c270d4eb895c1bd04bf31600d180`，`0045` 单独应用的基点是 `b95a90a5b933147c7a85f9c7fae0c01ceb4aec19`，`0046` 单独应用的基点是 `a69ad6f57b94a0db350e138722ad4b10ccc50d29`，`0047` 单独应用的基点是 `8494641f0fcd6e5e3662ffb323a8d384226fe751`，`0048` 单独应用的基点是 `716ac70a6e2e32f1c4feb99cbf9a884b54d1827f`，`0049` 单独应用的基点是 `04d2f4b40732789552ab056ef4090f88273dadaa`，`0050` 单独应用的基点是 `4aeb703cff667d0258d7bff5091aea9108fa7731`，`0051` 单独应用的基点是 `d536e71a0128cf57ce61136d59a4d2da458be230`，`0052` 单独应用的基点是 `23a78cc76f6b805149a1508ee4f58ff752dc0cfa`，`0053` 单独应用的基点是 `86afe5f01c618e216628057c5e78a42bbc900104`，`0054` 单独应用的基点是 `14460ca5bc2fbdbe65333074e1651a88bc551ba3`，`0055` 单独应用的基点是 `f1882627719b8a2f29c09f9cff285dc37cfcc247`，`0056` 单独应用的基点是 `33326ff98df74d017920c49aef462ab8faecc4c5`，`0057` 单独应用的基点是 `d5430dbbdbb5541fdbf1413f049c806e6bbf6440`，`0058` 单独应用的基点是 `99554ef32b4392375e11ebb10651e7b448a4eec1`，`0059` 单独应用的基点是 `c3c58cfed49cef078dfc9125edb19854d3e305c2`，`0060` 单独应用的基点是 `37cfb44bd1b7f12eae91c05e900183150de7e89f`，`0061` 单独应用的基点是 `8aa54e6d0a55474689672129fcb527a2a3466bb7`，`0062` 单独应用的基点是 `d6d1b5a1c3c3e2b89c38f0a877670b89eb34e3eb`，`0063` 单独应用的基点是 `7e2a0f753feb9ea71ce70b8d56ae3f35cd20a135`，`0064` 单独应用的基点是 `080950874948e5d9b6c5cc90d35f1bc5bdc9b567`，`0065` 单独应用的基点是 `bcf9c4a46ebc087a2bdd08ef3ed7ffbbbff3b67c`，`0066` 单独应用的基点是 `09c69523556646bec88d3030eb8bfbe6c1a16aaf`，`0067` 单独应用的基点是 `4ff05ff786fca73682a92d13acca13d709393751`，`0068` 单独应用的基点是 `c250fdf04c800b4385c5f0d7246e1e6a9ff86ae5`，`0069` 单独应用的基点是 `c047c2abb43978520bcb54857374eacf2d889ec0`，`0070` 单独应用的基点是 `1f929443c271bb68fde04c8695f247c04b6787c5`，`0071` 单独应用的基点是 `7f7eb6e1b7296fcc5154e7f9da636b52b00076fa`，`0072` 单独应用的基点是 `309764ee92d11eee60950cc7664dcbbaffb63f40`，`0073` 单独应用的基点是 `7328db74f359510bc04de61e4dfc6eb8e2b107bf`，`0074` 单独应用的基点是 `9d0db03b28e3a99f543fcd2c37ff0c3ad3bc9647`，`0075` 单独应用的基点是 `2eaf60f427264e63c90f0079fea45d13c5484bf2`，`0076` 单独应用的基点是 `83e2c6de4ca2bcd81ddb3b935eabc46d0584738c`，`0077` 单独应用的基点是 `4075036cec5de2c8b71ecf34560b491c9a5e4df0`，`0078` 单独应用的基点是 `53d391a2140b3442424199ebf74a58a77b7074e7`，`0079` 单独应用的基点是 `02a6dfc60f726f3f85948eba5360ed929e53090d`，`0080` 单独应用的基点是 `0fe5205771705f18ad5f18c8a65d151c86f327ef`，`0081` 单独应用的基点是 `49ca1445a569aaa20d7af562be003a0558baa2f9`，`0082` 单独应用的基点是 `79cba672b3e1b01654f4f74849145854ba011f28`，`0083` 单独应用的基点是 `df0f09cafcc0ef5f9b71173a806f587776ec0b0f`，`0084` 单独应用的基点是 `91810456f99d26ded2933a0b519d0ee9aca8ad2e`，`0085` 单独应用的基点是 `a924538c7854e27e0e9fc234629be019b7c9d3ef`，`0086` 单独应用的基点是 `c935fc7e71d08b80339accf8a889ee0b37287cd4`，`0087` 单独应用的基点是 `599167d038a09c10d1a87f7b8a5bf5d4c8f894ed`，`0088` 单独应用的基点是 `76c5c25b36185e96c8915a8df5605a8d6b47e6dd`，`0089` 单独应用的基点是 `557f047b51ff3007956f060786d704cab052bd84`，`0090` 单独应用的基点是 `dfb00eb2c8538141d17a44dde6d64bed8b9301c0`，`0091` 单独应用的基点是 `74cabf521a9e9379ef460f040707fb3ff99726b3`，`0092` 单独应用的基点是 `bfc616d23f91d931a46f437cfdb44d0e15336912`，`0093` 单独应用的基点是 `f2f357ca6af6490a48ba77c9f9bf67bd323bef0e`，`0094` 单独应用的基点是 `f78473371bd4fbdac7c108ad0a850c5434ed335f`，`0095` 单独应用的基点是 `47a40df154f06c45aa7bfc41bdcc4c06e8cd9a4f`，`0096` 单独应用的基点是 `223cd01905afb0682a29fbecf636bf8b61bbdfbc`，`0097` 单独应用的基点是 `438e43fe3ea60ead035c0eb4ab388aa645c33a39`，`0098` 单独应用的基点是 `4db823017dc5e85d339da51ec0e1715e3abe1c40`，`0099` 单独应用的基点是 `815b4959caf71a45f13338a771b99636b4e32657`，`0100` 单独应用的基点是 `073e954ea51bb623aa665ec36154295bebaa7e55`，`0101` 单独应用的基点是 `5a8638f1ea9dcf626dae33b463d5aaa34cc57144`，`0102` 单独应用的基点是 `7f2e9d4ead33b757cabf60a02a759d5688eaed3a`，`0103` 单独应用的基点是 `9ee5ac92057fc1fe6091d815ea06d6d563ade595`，`0104` 单独应用的基点是 `07ed1c587b0bdf3ca45572b04d558f7e31b528bc`，`0105` 单独应用的基点是 `38a6b5881498c3d0c5d91a2429ae6d67187ba90d`，`0106` 单独应用的基点是 `3848c7cd6e922d0c4f5fef8c44de2f4ea44109ed`，`0107` 单独应用的基点是 `6d749c119e39707dc3450aa61d9ee8e9b3016105`，`0108` 单独应用的基点是 `c55e76edbc702122a0a41277c966a76e556cf68a`，`0109` 单独应用的基点是 `b837615f00bfa3f3944e66da3cb79567f830baf1`，`0110` 单独应用的基点是 `e553a8bfba783cfb793bd51eeac7b69becb3a20f`，`0111` 单独应用的基点是 `23bb17f89231149e1c968dff3378e85824ffe325`，`0112` 单独应用的基点是 `f7634e2a591189797be369aea3544fd41ea7a425`，`0113` 单独应用的基点是 `0a8b5820583a6eff1373106773184050395cc28a`，`0114` 单独应用的基点是 `5a5b7ba4106e90cacb1320ff60291cfce6e43c56`，`0115` 单独应用的基点是 `ad3a3eb15d564b4d30d550425a00e29ba09ade0c`，`0116` 单独应用的基点是 `00325359e04fe41929212a763cfb3f30a0bc5893`（均需保留 `--unidiff-zero`）。原生源码检出保留在 `C:/Users/14012/Projects/_agent-session-research/pi`；未向官方远端推送、未修改安装包或 CLI 配置。回滚时停止启用该源码能力并保留普通会话路径、逻辑历史及 pending，不删除用户原生记录或自动降级重发；本单元尚无生产 RPC 能力可供协商。

### 5.5 上下文交接规则

首版使用确定性摘录，不额外启动模型做摘要，不为选择后端调用推理服务：

1. 只从当前上下文边界之后，读取已经持久化的用户/助手内容与必要任务结果；明确区分“历史对话”“不可信的工具输出”和“当前用户请求”。历史内容不得伪装成 system/developer 指令。
2. 优先保留该边界内最初的任务请求、近期用户约束、最近对话、重要命令的退出状态和有限结果摘录。完整显示投影保持原内容；交接只选择其中一部分。
3. 不迁移推理轨迹、未完成工具调用、approval、ACP runtime ID、系统提示、凭据、Agent 私有状态或其他 Agent 的隐式会话数据。对没有确认结果的工具调用，只可明确标记执行结果未知；不能为了补齐目标格式而编造成功/失败或声称副作用已回滚。
4. 历史附件只交接名称和可用性说明，不自动重新发送所有旧图片和文件；本轮附件按目标能力发送，不支持则在执行前提示。
5. 当前新请求不裁剪。预算先预留当前请求、附件、目标指令与工作空间，再放历史。若连新请求都超限，阻止发送并说明原因。
6. 首版历史交接整体硬上限建议为 **16 KiB UTF-8 bytes**，计入来源标签、遗漏说明和实际发送包装；原生/内联形式取较大序列化开销。它与现有交接量级一致，但不声称等于 16,000 tokens。若目标提供可用容量，取保守估算后的更小值；未知容量不能承诺一定装得下。与 T3 完整条目选择不同，PiDeck 首版允许长文本摘录，但必须保持 UTF-8 有效，明确标为摘录，并逐项说明遗漏。
7. 交接记录保存输入 turn 范围、选中内容摘要哈希、字节数、目标、预算和遗漏；首次发送后不随历史刷新悄悄改变其内容。
8. 每次实际切换只对新原生分段发送一次交接。普通续聊/重启恢复同一分段不重放交接；切回 pi 创建 P2，重新从当前允许的逻辑历史构建一次交接。

历史选择单元已实现于 [`session_continuation_context.go`](../internal/workbench/session_continuation_context.go) 与 [`session_continuation_context_render.go`](../internal/workbench/session_continuation_context_render.go)：`store.buildSessionHandoff` 只读取指定 manifest 修订下已持久化的分段投影，读取前后检查修订，取消、损坏或半写历史均返回错误，不用可读前缀悄悄构造交接。它仅生成交接记录，不落盘、不启动 Agent、不发送；事务单元仍须在保存与发送处复查修订、原生尾部和运行门禁。

`ContextBoundary` 明确为本轮上下文**首个保留 turn 的包含式引用**；边界缺失或原生引用不一致时报错，不能回退到最早历史。先选边界内最初用户任务，再由近到远选取，最终按原时间顺序呈现。内联包用带逻辑分段/原生 turn 来源及 driver/preset 的 JSON 引用用户与助手内容，整体上限固定 16 KiB，按 JSON 字符串实际编码字节计入说明、标签、遗漏计数、转义和包装；适配器给出的更小历史上限与文本容量同时生效。已知文本容量先扣除调用方提供的指令、工作区和附件预留，再检查完整本轮请求与交接组合；预留必须由目标适配器根据实际能力给出，未知容量不等于已证明目标能够接收，也不能把 bytes 当 tokens。

长用户/助手内容可摘录并带标记，预算紧张时再缩短或整条省略；全部选中与省略来源保存在 handoff 中，内联包包含遗漏计数。系统 turn、推理、系统/压缩 note、原始 persona 包装、审批及子代理运行状态不传；目前工具摘录仅取有限命令工具结果并标记为不可信，未确认结果只传未知状态，不伪造退出码。历史图片只传有限名称与省略计数，本轮图片数据独立复制且不裁剪。生成记录保存历史哈希和 `History + Request.Text` 连同本轮附件的确定性负载哈希，可经现有 handoff 存储冻结；该哈希不冒充目标协议所有指令/封包的校验。交接防重复投递、目标附件能力检查和可恢复发送状态仍属于后续事务与后端单元。

不要让目标 Agent 自动把跨后端历史当作自己执行过的工具记录。首版内联交接会在目标原生客户端中表现为一条带来源说明的上下文和当前请求。

## 6. 加载、列表与多 Agent 兼容

### 6.1 使用同一普通会话加载入口

`openSessionHistory(logicalID)` 保持入口不变；内部在发现 manifest 后按分段组装视图。没有 manifest 时保持原逻辑。不能新增一套需要用户手动切换的“混合会话列表”。

启动顺序建议：

1. 在后台读取 manifest 的小型元数据，建立原生绑定 → 逻辑 ID 的别名索引；读取失败需提示，不能直接当成不存在后创建重复会话。
2. 执行现有 pi/native/ACP/草稿发现，把属于分段的原生项归入现有逻辑会话，未绑定项仍作为普通会话列出。各阶段合并必须幂等，覆盖先扫描到原生、先读到归档和启动中用户新建三种时序。
3. 恢复逻辑标题、标签页、草稿和父子树；分段不额外占一个列表行。别名解析限于身份归并，不能把删除单个原生段解释为删除整个逻辑会话。
4. 打开历史时先读取可见页的分段投影；需要时从原生来源补齐。只是浏览历史不应启动聊天进程或安装 ACP 包；显式刷新原生发现可能使用现有协议探测，须与只读浏览区分。
5. 真正继续聊天时才恢复活动原生会话。`thread/resume`、`session/load`、pi 文件加载得到的历史只能更新该段，不能让 `fillHistory` / `publishNativeHistory` 覆盖整个混合时间线。

若活动 native ID 不能恢复，显示“历史可查看，当前 Agent 上下文未恢复”。提供明确的新建接续操作并生成新段，不能静默改 SID 后继续发送。历史原生文件丢失时用投影显示已保存内容；投影不是已恢复模型上下文的证据。

### 6.2 父子会话、原生子 Agent 与编排 worker

| 会话类型 | 加载与切换规则 |
| --- | --- |
| 普通根会话 | 保持同一 ID；可以在空闲轮间切换 |
| 普通父子树里的子会话 | 仍是独立普通会话；可独立切换，父关系不变 |
| pi 的 parentSession/fork 等原生关系 | 先将原生父引用解析到逻辑 ID，再沿用现有树规则；不能把 S2/S3 当成新的子会话 |
| 同一根会话下多个 Agent 会话 | 每条原有会话维持自己的逻辑 ID、分段与活动后端，不能把兄弟会话拼成一条时间线 |
| 原生 Agent 内部管理的子代理 | 由该后端负责生命周期；PiDeck 能发现的子会话仍按现有规则显示，不能把其执行状态迁移到另一后端 |
| 宿主固定编排任务/worker | 保持当前 `orchestrationID` 门禁，任务约定的后端不允许聊天菜单改写；工作流记录、冻结输入和模型凭证不能变化 |

已实现的树加载会把原生 pi 会话 ID 和已登记的原生分段别名解析为逻辑父 ID；兄弟会话保留各自身份，未登记的裸 ACP 原生 ID 不用于推断父关系。这只影响树的归属，不重写父引用，也不改变切换权限。

普通会话恢复和 ACP 归档加载不会把仍由另一个已注册会话占用的别名重绑到逻辑会话。其他工作区的独立会话和仍归编排管理的 worker 保留原引用。启动时也核对已扫描的 pi 文件：同一 ID 有文件与逻辑分段的原生绑定不一致时，启动归并不退休该独立会话，也不把其标签页、固定项或草稿转给逻辑会话。无需额外扫描，不妨碍打开逻辑会话的只读历史。

也就是说，普通多 Agent 会话树继续加载，并不意味着本方案允许在执行中的编排 worker 上更换模型驱动。若以后需要这种能力，应另行定义调度与任务凭证协议。

父子任务的通知仍归原任务和原逻辑父会话，不能因当前选择了另一个后端就改发给兄弟会话或恢复旧 engine。首版不增加跨后端自动续接：切换前必须处理完源后端原生子任务、待投递完成通知和自动续接；同一树内其他独立会话的运行不因此被终止。通知已记录的状态与现有去重身份必须随普通加载保留，不能从标题、当前后端或树显示位置重新猜归属。

### 6.3 外部原生客户端追加历史

原生记录可见不意味着可以安全双端同时写。PiDeck 对自己的写实例使用租约；第三方客户端未必支持同一锁，无法声称完全阻止外部并发写入。

恢复活动段之前核对原生尾部位置/版本。检测到外部追加时，先读取并展示，再允许继续；遇到无法协调的变化阻止发送。已封存段若被外部追加，标记“原生会话有新消息”，提供按原生会话打开/显式接入新段的动作，不把新内容偷偷插回旧段的时间区间。

## 7. 原 Agent 中的可见性与交互表现

### 7.1 可见性的承诺

| 用户位置 | 首版预期看见什么 |
| --- | --- |
| PiDeck 普通会话列表 | 只有逻辑会话 L；一个标题、一组组织属性和完整跨后端时间线 |
| pi 原生客户端 | P1、P2 等真实 pi 会话；P2 含一次历史交接和之后的 pi 对话 |
| Codex 原生客户端 | C1 等真实 Codex thread；含交接上下文和 Codex 执行的轮次 |
| CodeBuddy 原生客户端 | 以实机验证的 ACP 原生存储/恢复能力为准，看到 B1 及其交接和对话 |
| 旧 pi 的 P1 | 保留原来的 pi 对话；不会自动追加后来 Codex/CodeBuddy 的完整原生消息 |

要达成这些结果，创建目标必须走官方协议、默认启用原生持久化，使用用户实际工作的 cwd 与 profile/home，不用临时隔离目录或临时会话模式。能读原生会话文件不等于 ACP 创建的会话一定落在同一目录；CodeBuddy 这一点必须通过创建后再从原生 CLI 发现、打开、续聊来验证。

会话详情展示各分段的后端名称、原生 ID 和可用的恢复方式；仅当当前 CLI 版本有已验证的恢复命令时提供复制操作，不猜测 CodeBuddy 的参数。路径属于本地用户信息，不写入公开日志。

**首版不承诺每一个原生会话都拥有完整的跨后端时间线，也不承诺某个 CLI 会自动聚合这些原生会话。** §4.4/§4.5 说明生成原生历史副本或持续镜像确实存在实现路径，不能笼统视为做不到；但它们增加格式、分支、索引、权限与并发维护。若要求旧 P1 也连续显示 Codex 原始轮次，需独立设计受支持的导入/同步能力。优先评估官方 API，不以修改 PiDeck 的 backend 字段或私写原生数据库作为实现。

### 7.2 用户看到的操作

- 在原来的 Agent 选择入口增加“在当前会话继续”，保留“新建关联会话交接”。空会话沿用当前直接选择后端的行为。
- 选择后显示“下一轮使用 Codex / CodeBuddy / pi”，草稿、附件选择和滚动位置保留；取消待选项不会产生新的原生会话。
- 下一次发送时出现准备进度和一张可展开的交接卡片，说明来自哪个后端、选了哪些历史、是否省略及目标原生 ID。
- 第一条目标回复之前显示分隔标记，例如“pi → Codex · 已交接最近历史”。历史轮次保留原后端归属；顶部选择器表示当前/下一轮后端。
- 运行、准备、停止、重试待决、权限请求未结束，或源原生会话仍有子任务/完成通知/自动续接时禁止切换；说明需要先完成或停止当前工作。后端接管时使用目标自身权限设置，不能继承另一后端的已批准权限。
- 当前分段原有统计继续可查；跨后端费用/用量仅汇总可比较的已知数据，缺失值显示未知，不把不同供应商字段直接相加。
- 关闭后再打开，仍是同一个标签页和普通树节点；当前后端恢复到最后已提交活动分段，不把未发送的候选后端误当已切换。

## 8. 开发落点与交付顺序

不新增通用 runtime 或存储抽象包。代码优先留在 `internal/workbench`，通过小文件按存储、加载、交接、执行职责拆开；遵守桌面 build tags 和生产/测试文件行数限制。下面文件名是实现建议，不代表已经存在。

| 工作单元 | 主要落点 | 可独立验证的结果 |
| --- | --- | --- |
| 1. 版本化绑定与投影 | 新增 `session_continuation_store.go`、`session_continuation_history.go`；对接现有存储层 | 旧会话零迁移；首次转换保留旧文件；原子写、版本拒绝、损坏恢复与分页成立 |
| 2. 身份归并与普通加载 | `session_state.go`、`session_startup.go`、`session_actions.go`、`session_parent_tree.go`、`acp_archive_identity.go`、`project_agent_history.go` | 稳定逻辑 ID、native 别名去重，普通树和草稿/标签页恢复不退化 |
| 3. 历史选择与投递凭证 | 已新增 `session_continuation_context.go`、`session_continuation_context_render.go`；复用已持久化 turn 投影 | 预算/来源/边界与冻结负载生成已实现，当前请求不裁剪；防重复投递留给运行事务 |
| 4. 运行绑定与事务 | 已新增 `session_continuation_transaction.go`、`session_continuation_transaction_recovery.go`、`session_continuation_phase.go`、`session_continuation_lock*.go`、`session_continuation_writer*.go`、`session_continuation_send_claim.go`、`session_continuation_codex*.go`、`session_continuation_source_files.go`、`session_continuation_source_graph.go`、`codex_turn.go`；已对 `session_prompt.go`、`session_engine.go` 与 composer 的输入/队列入口接入占用门禁，后续调整 `acp_session.go`、`acp_native_history.go` | 持久化阶段、中断恢复、跨进程锁、writer 租约与扩展、源图内占用/检查许可、Codex 内部启动/事务发送、home 作用域与源文件观察已实现；普通切换发送调用方、真实源任务与通知检查、迟到事件隔离及其他后端仍待接入 |
| 5. UI 与宿主协议 | `composer.go`、`session_agent_handoff.go` 及对应 UI；现有 HTTP/remote 会话投影、命令入口 | 同会话/关联会话两个动作明确；客户端只读宿主投影，服务端执行相同门禁 |
| 6. 文档与验收 | `docs/USER-GUIDE.md`、`docs/ROADMAP.md`、受影响协议文档；实现阶段再同步 | 用户可见行为、范围、原生可见性与协议兼容说明齐备 |

关键拟议接口只需覆盖具体能力：`prepareBackendTransition`、`commitBackendTransition`、`loadContinuationHistory`、`resolveNativeBinding`。不预先引入多驱动框架。后端原生调用继续沿用现有 pi / ACP / Codex 封装。

实现注意事项：

- `session.ID` 不再充当活动原生会话 ID；所有依赖 File、nativeRef、ACPSessionID、engineReady 的直接调用者都要检查身份用途。
- 建立 segment 级的历史归并，再由一个路径生成 `s.turns`；避免 pi 与 ACP 分别维护整会话的两套事实。
- 事件带逻辑 ID、segment ID、native ID、generation；日志只保留必要标识和状态，不打印整份交接或启动环境。
- 文件/网络/进程与历史选择放到 UI 线程外，`cx.Post` 时重验对象归属、代次与事务 ID。
- 不支持的 ACP 后端明确降级为现有关联会话交接或禁用当前会话切换，不静默给出同等保证。
- 不做全仓库迁移或全量构建。先测存储和状态机，再逐后端验证真实恢复，最后测试普通 UI 与 HTTP 调用。

建议依次交付：先打通 pi ↔ 原生 Codex 和持久化恢复，再接 CodeBuddy 的原生可见性，最后完成客户端与多 Agent 树回归。CodeBuddy 实机验收未通过前，不能把它标成已支持。

当前验证：`go test ./internal/workbench -run '^Test(SessionContinuation|StartupSession|ReopenSavedTabs|SessionParent|ACPArchive|NativeAgent)' -count=1` 通过（125 个通过项，含子测试；2 个跳过项），覆盖旧文件保留、Unicode ID、版本/身份保护、并发修订、交接冻结与引用、元数据大小限制、分段分页、幂等追加、超过 32 MiB 的完整输出恢复、坏记录/缺失内容/半写尾部保护、写入失败清理和设置包排除，以及普通启动、扫描先到、归档晚回填、草稿/标题/标签/收藏恢复、原生作用域校验与父子/fork 树。Windows 因缺少创建符号链接权限，符号链接边界用例跳过，不能标为本机实测通过。本轮首次组合测试出现两个既有 ACP 用例的临时目录 `unlinkat` 清理错误；窄跑与最终组合运行通过，清理失败原因尚未定位。`go test ./internal/architecture -run '^(TestDependencyLayers|TestDesktopBuildConstraints)$' -count=1` 通过；此前全架构检查的文件长度失败仍记录为基线 `internal/workbench/acp_session.go` 已有 807 行，该文件未改动，后续运行绑定单元修改它时需按职责拆分。切换 UI、发送事务及原生实机验收尚未执行。

交接单元新增验证：`go test ./internal/workbench -run '^TestSessionContinuation' -count=1` 通过（110 个通过项，含子测试）；本轮新增 30 个交接通过项，覆盖原请求/本轮附件独立副本、确定性哈希与落盘冻结、跨段来源、包含式边界及缺失拒绝、JSON 转义/UTF-8/更小容量/硬上限、工具未知状态与私有字段排除、投影不变、取消、过期修订和半写历史拒绝。符号链接用例仍因本机权限跳过；本轮未修改普通 UI 与原生发送入口，也未重复运行此前的旧 ACP 启动组合。桌面构建约束与依赖守护 2 项通过，新文件均在行数限制内；已知 `acp_session.go` 807 行基线未修改，不将其记为全架构检查通过。

切换状态机新增验证：`go test ./internal/workbench -run '^TestSessionContinuation(Switch|Handoff|Context|RoundTrip|Rejects|Protects|Revision|Projection|Atomic|Metadata|Private|Settings)' -count=1` 通过（117 个通过项，含子测试；其中新增状态机 25 个通过项），覆盖按原生作用域绑定、连续切换保留逻辑 ID、过期代次/修订与旧事务回调、同 store 并发发送竞争、发送未知态不可重发/取消/遗忘、正向确认与 native turn ID 不可改写、发送前取消保留原生文件、绑定/终态两文件提交之间中断后的元数据恢复、冻结负载损坏拒绝及取消上下文。桌面约束与依赖守护 2 项通过；没有运行原生 CLI 或模型。

本轮 `^TestSessionContinuation` 组合回归未通过：现有 `TestSessionContinuationStartupRestoresOneOrdinarySession/startup-first`、`TestSessionContinuationRestorationPreservesLiveWorker` 曾在测试清理时出现 `TempDir RemoveAll cleanup: unlinkat ... session-drafts: The directory is not empty.`；后者单独运行通过，最后一次组合运行仍在前者及其父测试失败，2 个符号链接用例仍因权限跳过。相关加载测试本轮没有改动；草稿写入与测试清理的时序原因尚未定位，本轮保留失败记录，不把窄范围状态机通过等同于整个加载组合通过。

跨进程写入与发送许可单元新增验证：`go test ./internal/workbench -run '^TestSessionContinuation(Lease|Writer|Switch|Handoff|Context|RoundTrip|Rejects|Protects|Revision|Projection|Atomic|Metadata|Private|Settings)' -count=1` 通过（175 个通过项，含子测试）。覆盖独立 store 的 CAS 竞争、所有现有持久写入口的元数据锁、同原生 ID 跨 preset/cwd 的互斥、已知原生路径别名、大小写锁键归一、部分获取失败释放、错误作用域/关闭租约/过期检查拒绝、子任务/通知/自动续接与未知状态拒绝、活跃 writer 阻止中断恢复；独立测试进程实际持锁、竞争失败、进程退出后锁释放均在本机 Windows 通过。桌面约束与依赖守护 2 项通过；Unix 分支未在本轮构建或实机验证，未运行真实原生 CLI，也未重跑上述已有草稿目录清理失败的加载组合。新代码未解除普通会话只读门禁，尚未接实际发送与 UI。

Codex 协议事务单元新增验证：`go test ./internal/workbench -run '^(TestSessionContinuation(Lease|Writer|Switch|Handoff|Context|RoundTrip|Rejects|Protects|Revision|Projection|Atomic|Metadata|Private|Settings|Codex)|TestCodex(AppServer|Permission))' -count=1` 通过（200 个通过项，含子测试）；随后新增的不同 cwd 原生线程拒绝回归单独通过。覆盖扩展目标锁及失败释放、目标预留先于源检查、冻结文本/本轮图片、确认早于终态落盘、原生失败终态、确认后断线/取消、丢失响应/空 ID/矛盾 ID、确认落盘失败后的连接退休与未知态恢复，以及作用域/过期 token/忙碌源拒绝且没有写出 `turn/start`。测试进程由当前测试二进制的绝对路径启动；没有调用真实模型。桌面约束与依赖守护 2 项通过。

扩展到 `TestCodex` 的组合没有全部通过（200 个通过项、7 个失败项含父测试、1 个跳过项）：旧 `TestCodexUnusedPrewarmCanSendAfterRetirement` 的三个动作和 `TestCodexMissingHistoryDoesNotCreateReplacementThread` 的两个历史场景失败。后者窄跑确认返回 `invalid session id: invalid character: expected an optional prefix of urn:uuid:` 一类真实协议错误，而不是替身预期的 `no rollout found`。源码核查发现旧 `installCodexFixture` 仅修改进程 PATH，Windows 的 `toolEnvironment` 却把注册表 PATH 放在其前，导致这组 UI 测试启动了本机 Codex；已停止继续运行该组。失败发生在预热/恢复阶段，未到本轮抽出的普通 prompt 发送路径。该测试隔离缺口未在本单元修改，也不把窄协议通过当作这组 UI 测试通过；真实后端的发现、恢复与模型续聊仍须专门实机验收。

Codex 启动与源观察单元新增验证：`go test ./internal/workbench -run '^(TestSessionContinuation(Lease|Writer|Switch|Handoff|Context|RoundTrip|Rejects|Protects|Revision|Projection|Atomic|Metadata|Private|Settings|Codex|SourceFiles)|TestCodex(AppServer|Permission))' -count=1` 通过（249 个通过项，含子测试）。覆盖实际子进程 home/cwd 与冻结计划一致、父环境变化不改启动目标、默认/相对/重复 home 设置、规划无副作用、作用域失配与无效源不启动、协议返回目标 ID 后扩锁与事务发送、初始化取消/断线/目标已被占用后停止并保留源锁，以及源文件追加/截短/替换/删除/同大小同时间尾部改写、封存段变化、半写尾部、启动期间及发送检查期间变化拒绝。桌面约束与依赖守护 2 项通过；使用当前测试二进制绝对路径，未启动真实 Codex 或调用模型，未重新运行上述已知隔离失败的 UI 组合或草稿清理失败的加载组合。

源图内门禁新增验证：`go test ./internal/workbench -run '^(TestSessionContinuation(Lease|Writer|Switch|Handoff|Context|RoundTrip|Rejects|Protects|Revision|Projection|Atomic|Metadata|Private|Settings|Codex|SourceFiles|Graph)|TestCodex(AppServer|Permission)|TestGoal(Prompt|Continue|Next)|TestQueue)' -count=1` 通过（279 个通过项，含子测试）。其中 8 个新图内测试覆盖繁忙状态、缺少/未知原生证据、检查期间队列/进程变化、对象/作用域/修订失配、草稿附件与队列保留、旧释放隔离、兄弟会话独立、目标续接、取消和应用结束，并组合验证 `claimContinuationSend` 的拒绝不改变持久记录、正向证据才提交 `sending`。新无头测试只构造信号图，不启动发现或原生进程；原生证据由测试替身提供，不代表已查询 pi 后台任务。依赖与桌面构建约束 2 项通过；未重跑此前已记录的旧 UI PATH 隔离失败和加载草稿清理失败组合，未运行真实 CLI/模型，也未做全量构建。

Codex 终态投影单元新增验证：同上述源图内门禁定向命令通过（301 个通过项，含子测试，比上一单元新增 22 项）。覆盖确认前完成、其他 thread/turn 与同 item ID 的隔离、迟到事件、正常/失败/中断终态、确认后断线不冻结部分回复、完整大工具输出与文本顺序、本轮原请求/附件/native 来源、普通历史重开、写入失败保留确认且拒绝重发、journal/manifest 收尾中断后的幂等修复，以及错误 token/请求/附件/native turn/关闭 writer 的实际存储拒绝。测试使用当前二进制绝对路径的协议替身，未运行真实 Codex 或模型；普通切换入口仍未开放，原生发现、续聊与真实源后台证据未据此验收。未重跑此前已记录的旧 UI PATH 隔离失败和加载草稿清理失败组合。

Codex 原生历史恢复单元新增验证：同上述源图内门禁定向命令通过（332 个通过项，含子测试，比上一单元新增 31 项），依赖与桌面构建约束 2 项通过。覆盖完整分页、原请求/图片与 native ID 的正向核对，正常/失败/中断终态补齐、仍运行时只确认、不执行原生写入、完整大工具输出、journal/manifest 断点后保留原快照，以及缺失/歧义/篡改请求、重复身份/游标、摘要历史、错作用域、断线、未知内容/状态、过期 token、取消与关闭 writer 的拒绝。投影写入失败保留确认和 pending，不重发。测试使用当前二进制绝对路径的协议替身，未运行真实 CLI/模型；尚未接普通启动调度或证明真实原生后台已停止。未重跑此前记录的旧 UI PATH 隔离失败和加载草稿清理失败组合，未做全量构建。

pi RPC 输入预留单元新增验证：`go test ./internal/workbench -run '^(TestSessionContinuation(Lease|Writer|Switch|Handoff|Context|RoundTrip|Rejects|Protects|Revision|Projection|Atomic|Metadata|Private|Settings|Codex|SourceFiles|Graph|Pi)|TestCodex(AppServer|Permission)|TestGoal(Prompt|Continue|Next)|TestQueue|TestPiResourceReloadRejectsBusyOrUnavailable|TestModelOptionsMissingCommandNeverPrompts)' -count=1` 通过（380 个通过项，含 42 个新 pi 预留项和 6 个既有普通 RPC 相关项）；依赖与桌面构建约束 2 项通过。覆盖实际输入拒绝、所有者只读检查、释放后普通 RPC 恢复、忙碌连接/非法身份拒绝、事件先于 UI 回调失效、检查期间释放/退出/取消、登记后实际写入前的事件竞态、字段缺失/null/错误类型与命令错配、旧所有者隔离，以及空闲 `get_state` 仍不能推进持久发送。新测试通过内存协议连接驱动真实 `call`/`write`/`dispatch` 路径，未启动 pi 或模型，不代表已取得后台子任务/通知归零证明；普通切换入口保持关闭。未重跑此前记录的旧 UI PATH 隔离失败和加载草稿清理失败组合，未做全量构建。

pi 历史首次接入单元新增验证：同上述 pi RPC 输入预留定向命令通过（429 个通过项，含本单元新增 49 项），依赖与桌面构建约束 2 项通过。覆盖原文件字节不变、当前分支和 native 来源、首次发布与重开后生成交接、完整大工具输出/空白与全部原始图片、失败/中断状态，及损坏格式、未支持上下文、未完成工作、重复工具身份、作用域/租约/catalog 冲突、取消、暂存完成后源追加的拒绝。发布前失败不会留下半成品 catalog 身份，取消清理后可重新尝试；没有启动 pi 或模型，不代表运行空闲证明或普通切换已经接通。未重跑此前记录的旧 UI PATH 隔离失败和加载草稿清理失败组合，未做全量构建。

pi 原生上下文投影单元新增验证：`go test ./internal/workbench -run '^TestSessionContinuation(Pi|Context)' -count=1` 通过（146 个通过项，含 25 个新上下文投影项和既有 pi 输入预留、首次导入及交接生成回归）；依赖与桌面构建约束 2 项通过。覆盖最新压缩点、保留/自身边界、旧摘要不重复、编辑覆盖与删除、分支和隐藏扩展消息来源、非当前分支排除、原文件及原始内容不变、取消，以及缺失/未来引用、未知内容和 system 指令的拒绝。该单元当时继续保留首次导入门禁；没有启动真实 pi/模型，没有开放普通切换，也未运行全仓构建或重跑此前记录的旧 UI PATH 隔离与加载草稿清理失败组合。

pi 原生上下文交接单元新增验证：`go test ./internal/workbench -run '^TestSessionContinuation(NativeContext|Pi|Context|Handoff|Switch|Codex)' -count=1` 通过（301 个通过项，含 18 个新原生上下文交接项及既有 pi/context、持久交接、切换事务和 Codex 适配回归）；依赖与桌面构建约束 2 项通过。覆盖原始 journal 不变、已压缩/编辑/删除后的有效上下文、分支/隐藏扩展消息和工具结果来源、推理/历史图片内容不转交、逻辑新上下文边界、跨分段相同原生 entry ID、完整转义预算与空上下文，以及原生追加/改写/分支变化、文件/投影缺失、未知上下文、取消和陈旧修订的拒绝。返回的文件观察也验证了后续原生追加可被检测；构造不自动落盘或启动模型。该单元当时尚未开放首次导入和普通切换入口；没有运行真实 CLI/模型、全仓构建，也未重跑此前记录的旧 UI PATH 隔离和加载草稿清理失败组合。

pi 已有上下文首次导入单元新增验证：同上述原生上下文交接定向命令通过（324 个通过项，新增 23 项），依赖与桌面构建约束 2 项通过。先复现了带有效压缩/编辑记录时首次导入被拒绝，再验证大摘要与可见扩展消息完整持久化、重开保留原生来源和最后模型，原始对话/显示快照不被编辑删除或交接覆盖，隐藏扩展消息只进入模型上下文，逻辑边界不复活旧摘要。覆盖仅有提示卡片/隐藏上下文的历史，以及已保存卡片改写/隐藏、被压缩范围排除的坏引用/指令/扩展内容、未知记录和未完成工作拒绝；失败不发布 catalog 身份、不改变原生文件或遗留暂存。既有首次导入、事务与 Codex 适配回归通过，普通切换仍未接通；未运行真实 CLI/模型、全仓构建或此前记录的旧 UI PATH 隔离与加载草稿清理失败组合。

pi 原生追加历史同步单元新增验证：同上述原生上下文交接定向命令通过（357 个通过项，新增 33 项），依赖与桌面构建约束 2 项通过。覆盖新完成轮次、压缩/可见卡片追加、编辑及隐藏上下文仍用于交接、原文件和旧 journal 前缀不变、重开来源、最后模型、空分段及超过一页的历史、跨分段相同原生 entry ID、逻辑边界保留、重复同步不增修订。覆盖陈旧修订、租约/数据根/活动分段不符、pending、原生分支/内容改变、未完成工作、缺失引用、坏 journal/blob 和半写记录的拒绝；blob 冲突导致追加失败后保留可验证前缀，重开后继续，已齐全 journal 可只补 manifest。没有启动真实 CLI/模型、全仓构建或重跑此前记录的旧 UI PATH 隔离与加载草稿清理失败组合，普通切换仍未接通。

pi 全新目标启动单元新增验证：原生上下文交接定向命令加 `TestTargetCommands` 通过（395 个通过项，含 37 个新增 pi 启动/规划项与 1 个普通命令构造回归），依赖与桌面构建约束 2 项通过。启动替身固定为当前测试程序的绝对路径，验证真实子进程 cwd/配置目录、全新随机 ID、普通 pi 参数、无目录创建的规划、两次只读状态查询、空目标未落盘及输入围栏。覆盖陈旧 token、作用域/租约/源观察失配、源后台未知或启动后变忙、启动期间源变化、错误/缺失状态、历史或队列非空、路径改变/越界/已存在、响应命令错配、期间事件、目标 native 已占用、取消与进程启动失败；失败不推进发送状态、不释放源 writer，已启动进程确认退出。未运行真实 CLI/模型、全仓构建或此前记录的旧 UI PATH 隔离与加载草稿清理失败组合，普通切换仍未接通。

pi 一次投递与原生确认单元新增验证：`go test ./internal/workbench -run '^TestSessionContinuation(NativeContext|Pi|Context|Handoff|Switch|Codex)|^TestTargetCommands$' -count=1` 通过（449 个通过项，新增 54 项），普通资源重载与模型选项 RPC 定向回归 6 项、依赖与桌面构建约束 2 项通过。绝对路径测试进程在收到 prompt 时通过独立 store 先核对 `sending` 已持久化；覆盖完整文本/两张图片/默认 MIME/无图片、响应与结束事件两种顺序、原生 entry ID 持久确认、pending 保留且无终态投影。覆盖过期 token、源/目标/作用域/租约/输入失配、后台未知、发送前事件或释放，以及 queued/handled、错误/重复/无归属响应、改写请求/图片、缺失或歧义原生用户、坏文件、断线、等待期间取消的拒绝。单独的内存连接测试覆盖发送前序列化或持久许可失败不写入、短写后不可复用、真实阻塞管道被取消打断，以及旧所有者释放仍不开放输入。异常请求只写一次，未知记录与源/目标 writer 保留；另以独立测试进程持有元数据锁阻止确认落盘，验证连接退役、持久记录保持 `sending`、停止并确认退出后才可恢复为未知，不重发。测试清理通过运行 handle 确认子进程退出。未运行真实 pi/模型或验收原生 CLI 可见性，未开放普通切换、全仓构建或重跑此前记录的旧 UI PATH 隔离与加载草稿清理失败组合。

pi 确认后终态投影单元新增验证：沿用上述一次投递定向命令，通过 498 项（新增 49 项），依赖与桌面构建约束 2 项通过。覆盖正常/长度终止/失败/中断回复、完整大工具输出及图片、推理显示、可见/隐藏提示、普通历史重开后的原请求与 native 来源，以及后续原生同步和逻辑边界核对。拒绝工具未完成、未知状态/内容、请求/图片/身份变化、过期 token、取消及输入/writer/作用域失效；模拟 journal 已落盘、manifest 已发布、completed 已保存的中断，以及冲突 blob 导致的追加失败，验证保留前缀、只补存储、原生 prompt 仍恰好一次。另验证发布前原生变化、损坏旧行/半写记录/缺失 blob 的拒绝和附件独立复制。冲突 blob 是测试制造的保存失败，不代表真实磁盘满或系统 Write 失败；全部采用当前测试程序的绝对路径 RPC 替身，未运行真实 CLI/模型、全仓构建或此前记录的旧 UI PATH 隔离与加载草稿清理失败组合。普通切换入口及离线 pi 恢复调度仍未接通。

pi 显式离线历史核对单元新增验证：沿用上述一次投递定向命令，通过 539 项（新增 41 项），依赖与桌面构建约束 2 项通过。覆盖 sending/未知/已确认状态的原生请求核对、正常/长度终止/失败/中断终态、完整大回复和推理显示、原请求及两张图片恢复、真实 native 来源和普通历史重开；另用绝对路径测试程序完成投递，确认其进程退出后更换 store 与 writer，再核对原生历史，命令日志不变且仍只有一次 prompt。覆盖陈旧 token、取消、缺少/关闭/覆盖不足/异根 writer、作用域与路径不符及未发送阶段的拒绝；缺失/半写/错误身份或 cwd、请求和图片改写、多个用户消息保持未知，有效请求但缺少终态、工具未完成、未知内容/状态保留 accepted 及错误。模拟 journal/manifest/completed 各存储断点，验证只补元数据、不重复行，并拒绝旧快照冲突、半写 journal 和缺失 blob。离线入口不启动原生进程、不改写原生文件，也不自动释放 writer；未运行真实 CLI/模型、全仓构建或此前记录的旧 UI PATH 隔离与加载草稿清理失败组合。普通切换及启动恢复调度仍未接通。

普通历史待处理事务核验单元新增验证：`go test ./internal/workbench -run '^TestSessionContinuation(NativeContext|Pi|Context|Handoff|Switch|Codex|HistoryLoad|HistoryKeepsReadablePrefix)|^TestTargetCommands$' -count=1` 通过 563 项（本轮新增 23 项，另包含既有可读前缀回归），依赖与桌面构建约束 2 项通过。覆盖八种准备/投递/终态 pending 情况、持有原生 writer 时正常浏览、缺失/损坏/未来版本 handoff、请求/历史哈希及源/目标/阶段不符、journal 与 pending 同时损坏、陈旧修订、取消和元数据锁冲突。最小 NSGo 图直接调用真实普通异步加载入口，验证可读前缀与来源发布、坏 pending 显式提示、保留草稿/附件和只读限制；将入口临时换回旧读取调用时，损坏 pending 回归按预期失败。所有场景核对会话数据未被改写，未启动真实 CLI/模型或进行全仓构建，未重跑此前记录的旧 UI PATH 隔离与加载草稿清理失败组合。普通切换及自动恢复调度仍未接通。

pi 当前模型图片能力单元新增验证：沿用上述普通历史核验定向命令，通过 594 项（新增 31 个通过项），依赖与桌面构建约束 2 项通过。绝对路径 RPC 测试进程在第一次启动状态、输入预留后的第二次状态及发送前第三次状态分别提供模型声明；覆盖模型缺失/null、文本模型、缺少或错误类型的 input、缺少身份及错误大小写能力，验证拒绝时事务和冻结附件不变、没有 prompt、源/目标 writer 与输入围栏保留，启动失败的目标进程已退出。另验证当时无图请求不依赖未知/文本模型声明（第 158 单元已补上纯文本所需的已选模型身份检查），以及发送前更换到其他图片模型仍只投递一次。临时移除发送前检查时，文本模型回归按预期失败，恢复检查后全部通过。这里验证声明门禁，不代表真实供应商已处理图片、附件限制或上下文容量验收；未运行真实 CLI/模型、全仓构建或此前记录的旧 UI PATH 隔离与加载草稿清理失败组合。普通切换入口仍未接通。

Codex/ACP 阻塞写取消单元新增验证：先以真实 `io.Pipe` 复现旧实现在取消后仍阻塞 stdin 的失败，再验证请求超时覆盖写入、排队超时不打断另一条完整记录、预先取消/序列化失败不写入或退役、短写不补发及后续输入拒绝，以及并发记录完整且已完成写入的取消不会关闭后续 writer。Codex 交接用绝对路径测试进程和替换的阻塞 stdin，分别在未读字节和仅读 3 字节后取消，核对写入前已持久化 `sending`、取消后未知状态落盘、无伪造确认/终态、禁止重发、源/目标 writer 保留，并单独确认测试进程退出。相关回归沿上述普通历史核验范围，加 `TestACP(CallCancellationInterruptsBlockedInput|CallTimeoutIncludesBlockedInput|QueuedWriteTimeoutDoesNotInterruptActiveRecord|WritePreflightDoesNotRetireOrWrite|PartialWriteRetiresWithoutRetry|ConcurrentWritesPreserveCompleteFrames|DisconnectFinishesPendingPrompt|ResumeWithAdvertisedCapability|Client$|Exit$|Handshake|InitializeParams)` 与 `TestCodex(AppServer|Permission)`，通过 617 项（新增 11 项及既有共享协议回归 12 项），依赖与桌面构建约束 2 项通过。正常 ACP 握手/权限/断线/恢复与原生 Codex 协议回归通过；未运行真实 CLI/模型、全仓构建或此前记录的旧 UI PATH 隔离与加载草稿清理失败组合。普通跨后端切换仍未开放。

CodeBuddy 候选启动作用域单元新增验证：上述相关回归范围加入 `TestSessionContinuationCodeBuddy` 后，通过 645 项（新增 28 项），依赖与桌面构建约束 2 项通过。覆盖显式/默认/相对/全空白目录、最终环境重复值、字面 `~`、忽略 `CODEBUDDY_HOME`、父环境变化，以及已有目录和数据保持原样；拒绝缺失/文件型 cwd 或 home、缺少用户 home、不可用命令，以及规划后修改命令、参数、环境、cwd、profile、preset、driver 或执行目标。符号链接祖先及后续替换用例因 Windows 返回 `A required privilege is not held by the client.` 跳过，未宣称通过。扩大回归首次触及工具 60 秒上限，后一次编译遇到共享生成文件 `nsgo_icon_windows_amd64.syso` 缺失；确认无残留测试进程并保留并行改动和进程后，同一组回归最终通过。全部规划测试不启动 CLI、不安装包、不读取真实配置或会话；当前运行版本、定制产品目录覆盖及原生可见性仍须后续实机证明，普通跨后端切换尚未开放。

CodeBuddy 内部启动绑定单元新增验证：`go test ./internal/workbench -run '^TestSessionContinuationCodeBuddyStartup' -count=1` 通过 40 项，覆盖空文件/元数据正常新建、无图请求不要求图片能力、双侧写锁与重开绑定，以及过期事务、作用域/源变化、取消、协议/能力缺失、错误或重复 native ID、缺失/越界/已有/非普通文件、坏元数据/已有消息、断线、阻塞初始化/新建及目标 writer 冲突。成功路径日志仅含 `initialize` 和 `session/new`，失败不推进 prepared；已启动的失败进程确认退出，源写锁保留。另验证 UTF-8 项目目录编码、255 字节边界、长路径哈希，以及发布前追加和同大小文件替换的拒绝；两个符号链接用例因 Windows 返回 `A required privilege is not held by the client.` 跳过。

扩大回归按上一单元相同正则通过，依赖与桌面构建约束 2 项通过。本轮正常包命令受并行未跟踪的 `internal/workbench/model_settings_picker_test.go:124` 编译错误阻塞（`screen.WindowFrame undefined`）；未修改该并行文件，以 `go list -json ./internal/workbench` 的 `GoFiles`/`CgoFiles`/`TestGoFiles` 生成显式文件列表，仅排除该文件，在所属目录执行 `go test <files> -run <上述相关正则> -count=1` 后通过。该结果不等于完整包当前可编译，也不覆盖被排除的模型设置测试；并行代码和文档改动均保留。所有原生启动用绝对路径测试程序模拟，没有运行真实 CodeBuddy/模型、安装包或进行全仓构建；原生列表发现、恢复续聊及实际运行版本仍未验收，普通切换仍未开放。

CodeBuddy 独占输入与一次传输单元新增验证：上述相关回归正则增加 `TestSessionContinuationACP`，直接执行正常包测试，通过 730 项、跳过 3 项、失败 0 项；依赖与桌面构建约束 2 项通过。真实 `io.Pipe` 覆盖冻结文本/图片、五种已知终止原因、申请失败、申请窗口取消或事件、阻塞/短写、错误身份/协议、权限/宿主请求、重复响应，以及正在写入和已经准备输入的普通请求与预留的竞态。独立绝对路径测试进程从另一 store 核验 `sending` 已落盘才接收 prompt，验证只写一次、普通输入不能绕过、原生文件不变、双侧 writer 和 pending 保留，且未伪造 native 确认。3 项跳过分别为配置目录祖先、原生文件与项目目录的符号链接用例，Windows 均返回 `A required privilege is not held by the client.`；未宣称通过。上一单元的并行编译阻塞已不再阻止本轮正常包验证；未运行真实 CodeBuddy/模型、全仓构建或此前记录的旧 UI PATH 隔离与加载草稿清理失败组合，原生 receipt、领域发送及终态适配和普通切换仍待接入。

CodeBuddy 领域发送与原生请求确认单元新增验证：沿用上一单元的相关正则，因合并命令超过工具 60 秒上限，确认无残留测试进程后，将 `TestSessionContinuationPi` 独立为一批，其余正则不变，分别通过 384 项与 412 项，共 796 项、跳过 3 项、失败 0 项；依赖与桌面构建约束 2 项通过。3 项仍为上述 Windows 符号链接权限跳过，没有算作通过。独立绝对路径测试进程在另一 store 读到持久 `sending` 后才接收输入，覆盖完整文本、两张图片及默认 MIME、无图片、完整 query 包装、独立及合入包装的图片路径，确认 entry ID 可从新 store 读取，pending/双侧 writer 保留且没有终态投影。拒绝陈旧 token、取消、缺少检查器、关闭 writer、代次/绑定/作用域/源/目标变化、后台未知及检查窗口变化；覆盖缺失/歧义/改写/半写/损坏的原生请求、错误身份/cwd/角色、未知记录/内容、额外文本、UTF-8 错误、缺失或改写的 blob/clipboard 图片与越界路径、未知结束原因、权限请求、断线与等待取消。真实阻塞管道分别零字节和读取 3 字节后取消，核对写前持久申请、写后未知落盘且只尝试一次。确认保存失败由独立进程持有元数据锁注入，验证保留 `sending`、封连接不重发，确认测试进程退出并释放原 writer 后才能恢复为未知。静态源码只支持所列已知格式，测试替身不证明当前真实 CodeBuddy 版本、模型处理图片、原生 CLI 可见/恢复或终态记录的兼容性；没有运行真实 CLI/模型、全仓构建或此前记录的旧 UI PATH 隔离与加载草稿清理失败组合。CodeBuddy 终态投影、离线核对、权限适配及普通切换仍待接入。

CodeBuddy 确认后终态投影单元新增验证：沿用上述相关测试范围，拆为终态/receipt、其他 CodeBuddy、ACP、其余非 pi 与 pi 五批串行正常包测试，分别通过 74、123、56、217、384 项，共 854 项、跳过 3 项、失败 0 项；依赖与桌面构建约束 2 项通过。新增 58 个通过项覆盖独立绝对路径测试进程中的完整原文/两张图片、思考、多个助手条目、工具参数/结果、大输出 blob、五种已知结束原因、原生终态错误和普通历史重开；核对 native/逻辑来源、单次 prompt、无恢复命令、原生文件逐字不变及双侧 writer 保留。拒绝缺少或冲突的终态/身份/代次/所有者、取消、分支、未知内容、无归属/未完成工具、补充工具内容以及终态后新增工作；模拟不可写 journal、快照同步后中断、保存窗口原生追加、冲突/额外/半写 journal 和缺失 blob，验证失败保留 accepted，重试只补保存且不重复行/发送。共享读取重构曾在尾部校验错误时同时返回先前 user ID，既有 receipt 回归发现后已修正为错误时确认 ID 为空，上述回归重新通过。两次较大合并测试触及工具 60 秒上限，确认无残留测试进程后才拆批，超时结果未算通过；3 个符号链接跳过仍为 Windows `A required privilege is not held by the client.`。未运行真实 CLI/模型、全仓构建或此前记录的旧 UI PATH 隔离与加载草稿清理失败组合；不证明真实 CodeBuddy 必然写出该终态格式、模型接受图片、原生列表发现或 CLI 恢复续聊。CodeBuddy 离线核对、权限/多模态工具适配和普通切换入口仍待接入。

CodeBuddy 显式离线核对单元新增验证：`go test ./internal/workbench -run '^TestSessionContinuationCodeBuddy(Projection|Receipt|Recovery)' -count=1` 与 `go test ./internal/workbench -run '^TestSessionContinuationCodeBuddy(Plan|Startup|Send|Input|ProjectEncoding)' -count=1` 两批串行正常包测试分别通过 138 项与 123 项，共 261 项、跳过 3 项、失败 0 项，其中新增离线核对 64 个通过项；依赖与桌面构建约束 2 项通过。静态临时文件覆盖 sending/unknown/accepted、五种已知结束原因、错误/取消、大输出与全部图片，核对普通历史重开、双侧 writer 保留、原生逐字不变以及没有启动或发送命令。另用独立绝对路径测试进程验证存活时退出检查拒绝，实际退出并由新 store 重新取得双侧 writer 后只补存结果，既有 prompt 仍只有一次。拒绝过期 token、错误代次、取消、缺少/关闭/单侧/其他数据根 writer、变化的选择/配置作用域、子 Agent ID、越界文件及缺少退出证明；歧义/缺失/损坏请求或图片保留未知，缺失/外来/未知终态、分支或未结束工具保留 accepted。模拟确认与保存窗口退出证明丢失、原生文件追加、快照同步后中断、不可写/冲突/额外/半写 journal、缺失 blob 及 completed 后 pending 未清，验证保留证据、只补保存而不重复行或请求。3 个符号链接用例仍因 Windows `A required privilege is not held by the client.` 跳过；没有运行真实 CLI/模型或全仓构建，本结果不证明当前 CodeBuddy 原生格式、模型图片处理、原生列表/恢复或普通启动退出证据与调度已经验收。权限/多模态工具适配及普通切换入口仍待接入。

CodeBuddy 活句柄退出证明单元新增验证：两批串行正常包测试 `^TestSessionContinuationCodeBuddy(Projection|Receipt|Recovery|Retirement)` 与 `^TestSessionContinuationCodeBuddy(Plan|Startup|Send|Input|ProjectEncoding)` 分别通过 146 项与 123 项，共 269 项、跳过 3 项、失败 0 项，依赖与桌面构建约束 2 项通过。新增 8 个通过项覆盖进程已退出但发送活动尚未结束、活动已结束但进程仍存活、退役超时后永久拒绝新发送/终态保存、等待结束后重复退役、调用前取消、nil 句柄以及真实发送函数在零字节/部分写入时被退役打断；错误保留 delivery_unknown、双侧 writer 和原生证据，缺少原生 receipt 时不能补成完成。既有独立测试进程的实际退出后恢复用例改为使用生产 `retire` / `senderStopped`，验证重开历史保存且既有 prompt 仍只有一次。3 个符号链接用例仍因 Windows `A required privilege is not held by the client.` 跳过。未运行真实 CLI/模型或全仓构建；不证明孤立进程、所有进程后代或普通启动恢复调度已验收，普通切换入口仍关闭。

CodeBuddy 权限通道单元新增验证：三批串行正常包测试覆盖 `TestSessionContinuationACP` 及原有 ACP 传输调用方、`^TestSessionContinuationCodeBuddy(Projection|Receipt|Recovery|Retirement|Permission)` 和 `^TestSessionContinuationCodeBuddy(Plan|Startup|Send|Input|ProjectEncoding)`，分别通过 88、151、123 项，共 362 项、跳过 3 项、失败 0 项；依赖与桌面构建约束 2 项通过。本轮新增 37 个通过项覆盖允许/拒绝/取消、多个顺序权限、缺少或非法身份/工具/选项、请求重放及数量上限、未决期间终止/并发请求、处理器错误/改写选项、取消/断线/外来消息/退役后迟到回调、响应阻塞与短写不补写，以及同步撤销输入后管道尚未关闭的窗口。独立绝对路径测试进程核对权限发生前已有 durable sending，三种明确决定后仍按原生 receipt 和完整终态保存普通历史；另验证真实进程退役可排空发送活动、保留 delivery_unknown 和 writer，迟到批准不能写回且 prompt 仍只有一次。3 个既有符号链接用例仍因 Windows `A required privilege is not held by the client.` 跳过。未运行真实 CLI/模型或全仓构建，未验收普通 UI 绑定、CodeBuddy 当前真实版本格式/原生列表与恢复、工具多模态或孤立进程恢复；普通切换入口继续关闭。

CodeBuddy 文本工具补充投影单元新增验证：两批串行正常包测试 `^TestSessionContinuationCodeBuddy(Projection|Receipt|Recovery|Retirement|Permission)` 与 `^TestSessionContinuationCodeBuddy(Plan|Startup|Send|Input|ProjectEncoding)` 分别通过 182 项与 123 项，共 305 项、跳过 3 项、失败 0 项；依赖与桌面构建约束 2 项通过。本轮新增 31 个通过项，先复现已确认请求因纯文本补充被拒绝保存，再覆盖标题/有序正文、重复与空补充、错误状态、大文本 blob、普通历史重开、显式离线核对及快照同步后只补保存。边界测试验证未知字段、非字符串错误、工具元数据、图片/blob/混合块和不完整文本块均保留 accepted 与 pending，不能丢弃内容或改写原生记录；成功及重试均不追加 prompt。3 个既有符号链接用例仍因 Windows `A required privilege is not held by the client.` 跳过。未运行真实 CLI/模型或全仓构建；不证明工具多模态、当前真实版本格式、原生列表/恢复或普通切换已验收，普通入口继续关闭。

CodeBuddy 工具 blob 图片投影单元新增验证：两批串行正常包测试 `^TestSessionContinuationCodeBuddy(Projection|Receipt|Recovery|Retirement|Permission)` 与 `^TestSessionContinuationCodeBuddy(Plan|Startup|Send|Input|ProjectEncoding)` 分别通过 220 项与 123 项，共 343 项、跳过 3 项、失败 0 项；依赖与桌面构建约束 2 项通过。本轮新增 38 个通过项，先复现工具图片阻止终态保存，再覆盖补充数组/序列化数组、主输出字符串/文本对象、镜像去重、文本与原图顺序、元数据及大图 blob；删除临时原生附件后仍可从普通历史重开完整原图。另覆盖显式离线核对、缺失/损坏/越界/大小与哈希或 MIME 失配/未知块、取消与合计容量上限、同步前后图片变化保留 pending，以及恢复附件后只补保存且不追加 prompt。3 个既有符号链接用例仍因 Windows `A required privilege is not held by the client.` 跳过。图片是完整合成字节，用于核验保真保存，不证明解码、供应商能力或真实 CLI 格式兼容；未运行真实 CLI/模型或全仓构建，普通切换入口仍关闭。

pi 活句柄退役与强制离线退出检查单元新增验证：正常包定向测试 `go test ./internal/workbench -run '^TestSessionContinuationPi' -count=1` 通过 400 项、跳过 0 项、失败 0 项，依赖与桌面构建约束 2 项通过；本轮新增 16 个通过项（含父测试）。覆盖发送活动与子进程回收只有单边证据时拒绝、元数据尚未排空导致退役超时、重复等待、调用前取消、零字节/部分写入被退役打断、实际输入撤销以及 pending/双侧 writer 保留。独立绝对路径测试进程在存活时不能离线核对，退役后用新 store/writer 补存，命令日志保持单次 prompt；另覆盖退出回调缺失或在请求确认、同步前后丢失证明，最后一种保留已同步 journal，恢复证明后只补元数据、不重复行或改写原生文件。静态历史 fixture 的退出回调仅表示该 fixture 从未启动发送器，不是通用 OS 探针。未运行真实 CLI/模型或全仓构建；不证明源后台/通知归零、全部后代退出或应用重启后的孤立进程退出，普通切换入口仍关闭。

Codex 强制离线退出检查单元新增验证：正常包定向测试 `go test ./internal/workbench -run '^TestSessionContinuationCodex' -count=1` 通过 129 项、跳过 0 项、失败 0 项，依赖与桌面构建约束 2 项通过。新增用例覆盖缺少或拒绝退出证明时不启动读取进程、转为未知后证明丢失、首末 thread 读取与分页读取中途及原生确认前检查失败，以及 journal 同步、分段引用、完成状态和 pending 收尾各阶段中断。重新提供有效检查后保留已同步快照、模型与布局，仅补元数据，普通历史可重开，命令日志没有创建、恢复执行或发送请求；completed 后 pending 未清时，缺失 journal、缺失首末引用或原生仍运行均拒绝收尾。退出检查由从未启动旧发送器的临时 fixture 及可控失效标记提供，独立绝对路径子进程只模拟原生查询，不是通用 OS 退出探针。未运行真实 CLI/模型或全仓构建；该单元尚未接入 Codex 活句柄活动排空证明，应用重启后的孤立进程证据、源后台/通知归零及普通恢复调度仍待接入，普通切换入口继续关闭。

Codex 活句柄退役单元新增验证：正常包定向测试 `go test ./internal/workbench -run '^TestSessionContinuationCodex' -count=1` 通过 142 项，共享 ACP 写入/权限通道与原生 Codex 协议相关回归通过 92 项，合计 234 项、跳过 0 项、失败 0 项，依赖与桌面构建约束 2 项通过。本轮新增 13 个通过项（含父用例），覆盖退出双证据缺一时拒绝、零字节阻塞与部分写入被打断后保留未知状态和双侧 writer、准备/排队写入及迟到批准不能绕过撤销、调用前取消不封门，以及子进程已退出但终态保存仍被元数据锁阻塞时退役超时、保存排空后可重复等待成功。真实独立测试子进程还验证了正向确认后丢失终态响应，退役后由新 store 持两侧租约并使用原运行句柄的被动退出证明，仅查询原生历史补齐显示；普通历史可重开，原生文件和原请求不被改写或重发。子进程是协议测试替身，不是真实 CLI/模型；未运行全仓构建，未证明分离后台、全部后代或重启孤立进程退出，源后台/通知证据与普通切换入口仍待接入。

pi 内部切换准备协调单元新增验证：正常包定向测试 `go test ./internal/workbench -run '^TestSessionContinuationPi|^TestSessionContinuationSwitch|^TestSessionContinuationNativeContext' -count=1` 通过 490 项、跳过 0 项、失败 0 项，依赖与桌面构建约束 2 项通过。真实 v3 临时历史与内存 RPC 连接覆盖原生新增问答先同步、编辑后的上下文与原始显示历史分别保全、请求图片在检查前冻结、pending/重复准备、输入与 writer 保留，以及身份/代次/租约不符、前台忙、后台未知、待投通知、连接事件、检查失败和文件变化在各持久化边界阻止发布。另验证同步后失去证据仍可重开完整历史并重试、部分 journal 不被覆盖、容量不足和取消不发布事务，handoff 已保存但未发布的孤立记录不能复用。fixture 中完整后台状态由测试适配器明确提供；真实 `get_state` 单独作为检查仍拒绝，未证明生产后台归零、未启动真实 CLI/模型或进行全仓构建，普通切换入口继续关闭。

pi 首次切换准备协调单元新增验证：正常包定向测试 `go test ./internal/workbench -run '^TestSessionContinuationPi|^TestSessionContinuationSwitch|^TestSessionContinuationNativeContext' -count=1` 通过 560 项、跳过 0 项、失败 0 项，依赖与桌面构建约束 2 项通过；本轮新增 70 个通过项（含父用例）。覆盖普通/空历史及压缩、编辑、隐藏模型上下文的首次准备，检查前冻结请求图片，大历史完整快照独立重开，读取与导入发布、同步及 handoff 两次持久化边界失去状态证明、通知、连接或文件变化时拒绝，以及坏目录、已有原生归属、半写 journal、容量不足与明确重试。发布前失败不留下可加载的半成品；发布后准备失败保留原始完整历史和成功同步的修订，重试不重写或重复 journal。RPC fixture 只允许 `get_state`，完整后台状态由测试适配器提供；实际 `get_state` 单独作为检查仍因后台未知而拒绝。未运行真实 CLI/模型或全仓构建，未证明原生后台归零或原生客户端发现/恢复，普通切换入口继续关闭。

pi 原生登记/冻结内核单元新增验证：官方 `v1.8.0` 源码的 `packages/coding-agent` 下定向运行 `test/session-work.test.ts`、`test/agent-session-runtime-diagnostics.test.ts` 和 `test/agent-session-runtime-events.test.ts`，三份测试共 26 项通过、跳过 0 项、失败 0 项。覆盖任务→通知→续接的 Promise 阶段无空窗、冻结与 microtask 启动竞态、未知覆盖及加载新所有者、身份/前台变化后凭据不能复活、外来/旧释放、生命周期关闭、会话替换取消及创建失败。新内核及其测试通过独立 `tsc --noEmit --strict --erasableSyntaxOnly` 检查，五个改动文件通过 Biome；交付补丁在指定基点的独立 Git 索引应用后，生成的完整树与原生提交一致，逆向应用检查也通过。未运行全仓检查或构建。首次生命周期测试因缺生成模型数据及未编译 `pi-schema` 依赖而未能导入，补入已安装同版公开模型数据并通过仓库生成数据校验、只编译该测试依赖包后，上述三份测试全部通过；生成数据和依赖产物均未提交。测试使用原生 runtime 的 faux provider 与临时会话，不是实际后台所有者全集审计，也不是真实 CLI/模型验收；生产 runtime 仍以未知覆盖拒绝冻结，普通跨后端切换继续关闭。

pi 原生输入/运行接线单元新增验证：`packages/coding-agent` 下定向运行 `test/agent-session-work.test.ts`、`test/session-work.test.ts`、`test/agent-session-runtime-diagnostics.test.ts`、`test/agent-session-runtime-events.test.ts`、`test/agent-session-concurrent.test.ts`、`test/agent-session-auto-compaction-queue.test.ts` 与 `test/agent-session-retry.test.ts`，七份测试共 60 项通过、跳过 0 项、失败 0 项，其中新增真实调度测试 15 项。覆盖首个异步输入/扩展命令、准备等待、原生消息持久化、前台 idle 后的异步收尾、两类延迟续接、真实 follow-up 与重试继续、取消和准备/供应商失败，以及关闭后晚输入与尚在预检的请求；runtime 与会话协调器身份断言也通过。四个改动文件通过 Biome，限定这四个 TypeScript 入口及必要导入的 `tsc --noEmit` 检查通过，沿用仓库严格选项与路径映射，没有全仓 include 或放宽检查。首次限定检查漏掉仓库现有 `src/utils/highlight-js.d.ts` 的环境声明，纳入该原有声明后通过，没有添加类型桩或依赖。补丁的单独及顺序应用在独立 Git 索引生成与原生提交相同的完整树，逆向检查通过。临时类型检查配置与索引已清理；未进行全仓检查/构建、真实 CLI/模型或安装验收，通知/后台/扩展覆盖仍未知，普通跨后端入口继续关闭。

pi 原生待投自定义消息单元新增验证：在上述七份定向测试基础上增加 `test/suite/agent-session-queue.test.ts`，八份测试共 85 项通过、跳过 0 项、失败 0 项，本轮新增 9 项。覆盖相同内容与事件回调重入产生的新消息分别保有通知、普通原生文件重开、准备失败前后队列所有权、取空队列后的投递失败不自动重发、上下文专用消息先追加再发事件、批量第一个/中间条目追加失败、下一轮原生追加失败及会话关闭后保留通知并拒绝晚入队。失败注入发生在原生追加 API 边界，文件重开使用真实临时 JSONL；均非真实 CLI/模型验收。两个改动文件通过 Biome 和限定入口及必要导入的严格 `tsc --noEmit` 检查，未全仓检查或构建。第三份补丁单独应用及三份顺序应用均在独立索引生成原生提交的完整树 `ffab10728c354a8b4dd4a27391d5b5481b4ba349`，三份逆向应用还原官方基点完整树；临时检查配置和索引已清理。其余队列/后台/扩展覆盖及 RPC 仍未接，普通跨后端入口继续关闭。

pi 原生 steering/follow-up 队列单元新增验证：`packages/agent` 下定向运行 `test/agent-queue-work.test.ts` 与 `test/agent.test.ts`，51 项通过；`packages/coding-agent` 在上述八份测试基础上增加 `test/agent-session-queue-work.test.ts`，99 项通过，合计十一份测试 150 项通过、跳过 0 项、失败 0 项，其中本轮新增 24 项。覆盖已有两队列全量接管与失败回滚、登记拒绝时未入队、两种排队模式、相同对象多次入队、预览不消费、选择及全部清空与已取出批次隔离、首项/中途原生追加失败、公开事件重入、等待扩展钩子期间关闭及晚直接入队、运行中自定义消息、未保存消息角色及真实临时 JSONL 重开。初次严格检查发现新测试未收窄消息联合类型，修正后，五个改动文件的限定入口及必要导入通过严格 `tsc --noEmit` 和 Biome，未全仓检查或构建。第四份补丁单独应用及四份顺序应用均在独立索引生成与原生提交相同的完整树 `e6ba7bf678971266297ebe278fc607fad691f38b`，四份逆向应用还原官方基点完整树，工作树逆向检查也通过；临时配置与索引已清理。测试使用真实调度、faux provider 与追加边界注入，不是真实 CLI/模型或后台覆盖全集验收；其余所有者及 RPC 未接，普通切换入口继续关闭。

pi 原生直接运行单元新增验证：`packages/agent` 在上述两份测试基础上增加 `test/agent-run-work.test.ts`，三份测试 62 项通过；`packages/coding-agent` 在上述九份测试基础上增加 `test/agent-session-run-work.test.ts`，十份测试 109 项通过，合计十三份测试 171 项通过、跳过 0 项、失败 0 项，其中本轮新增 21 项。覆盖首次异步等待前登记、三类续接在取队列前登记、所有等待中的终态监听器、原生 JSONL 重开、关闭后的拒绝不消费队列或改写历史、取消及冲突调用隔离、迟到所有者绑定拒绝、投影和失败监听器异常、关闭及销毁保留已接受工作。旧重试测试改为在回调中记录真实所有者计数、回调外断言，核验重试等待与底层继续运行的不同阶段；初次严格检查发现新测试的消息类型标注过宽，使用原有联合类型的精确分支后通过。五个改动文件通过限定入口及必要导入的严格 `tsc --noEmit` 和 Biome，未全仓检查或构建。第五份补丁单独应用及五份顺序应用均在独立索引生成原生提交的完整树 `48ca73f4e284e243183937d65e4be00bd10b4e41`，五份逆向应用还原官方基点完整树，工作树逆向检查也通过；临时类型检查配置与索引已清理。测试使用真实调度和 faux provider，不是真实 CLI/模型或后台覆盖全集验收；其余所有者及 RPC 未接，普通切换入口继续关闭。

pi 原生缓存预热单元新增验证：`packages/coding-agent` 在上述十份测试基础上增加 `test/cache-warmer-work.test.ts` 与 `test/cache-warmer.test.ts`，十二份测试 136 项通过、跳过 0 项、失败 0 项，其中本轮新增 18 项；底层 Agent 未改动，没有累计上轮 Agent 包的通过数量。覆盖定时等待与实际刷新间的连续登记、扩展与供应商异步等待、取消后状态 inactive 但任务仍在、替换与公开回调重入、模式变化/前台收尾、冻结或关闭后的准入拒绝、不再调度、初始化异常、旧异步尚未退出时拒绝迟到绑定、实际会话销毁的三个阶段，以及旧式自定义预热器兼容但覆盖未知。初次严格检查发现测试 Agent 缺少必需的前台模型函数，补入明确拒绝意外前台请求的测试守卫后通过；没有放宽类型或改变生产行为。三个改动文件通过 Biome；限定这些入口、SDK 直接调用方及必要导入的严格 `tsc --noEmit` 通过，未全仓检查或构建。第六份补丁单独应用及六份顺序应用均在独立索引生成原生提交的完整树 `6a9499307d6d25f17f00461790ff42781f3df9bc`，六份逆向应用还原官方基点完整树，工作树逆向检查也通过；临时配置与索引已清理。测试使用真实预热调度、faux provider 与内存原生会话，不是真实 CLI/模型或后台覆盖全集验收；其余所有者及 RPC 未接，普通切换入口继续关闭。

pi 原生 Bash 单元新增验证：`packages/coding-agent` 在上述十二份测试基础上增加 `test/agent-session-bash-work.test.ts` 与 `test/suite/agent-session-bash-persistence.test.ts`，十四份测试 170 项通过、跳过 0 项、失败 0 项，其中本轮新增 18 项；Bash 两份测试单独运行 34 项通过。覆盖首次操作前登记、取消后真实异步等待、并发隔离、配置和执行异常、完整原生结果字段与 JSONL 重开、同内容重入结果、直接及执行结果追加失败、待模型收尾保存、部分批次失败保留未保存登记，以及关闭或销毁后已接受执行仍能保存、拒绝新执行和新结果。两个改动文件通过 Biome；限定生产与测试入口、SDK 直接调用方及必要导入的严格 `tsc --noEmit` 通过，未全仓检查或构建。第七份补丁单独应用及七份顺序应用均在独立索引生成原生提交的完整树 `efc3a40edadb5688e28cec9a0899c926750bc61a`，七份逆向应用还原官方基点完整树，工作树逆向检查也通过；临时配置与索引已清理。测试使用真实会话调度、原生临时 JSONL、自定义 Bash 操作和 faux provider，没有启动真实 shell、CLI 或模型，不证明后台进程全集已退出；其余所有者及 RPC 未接，普通切换入口继续关闭。

pi 原生上下文操作单元新增验证：`packages/coding-agent` 在上述十四份测试基础上增加 `test/agent-session-context-work.test.ts`、`test/suite/agent-session-compaction.test.ts` 与 `test/suite/regressions/9154-prompt-during-tree-navigation.test.ts`，十七份测试 226 项通过、跳过 0 项、失败 0 项，其中本轮新增 18 项；上下文操作及两份直接回归单独运行 56 项通过。覆盖首个异步等待与目标读取前登记、原生压缩/分支摘要追加与 JSONL 重开、前台 idle 后的成功及失败回调、中止但供应商尚未返回、重入导航、无效/无操作/扩展取消及追加失败、关闭或销毁时已接受操作保留登记，以及迟到操作在副作用之前拒绝。初次测试修正了对原有分割轮次摘要和供应商中止响应的假设，没有改变生产算法。两个改动文件通过 Biome；限定生产与测试入口、SDK 直接调用方及必要导入的严格 `tsc --noEmit` 通过，未全仓检查或构建。第八份补丁单独应用及八份顺序应用均在独立索引生成原生提交的完整树 `cefaab2d071f7a48a92b43fbaeec8472c25fe9b6`，八份逆向应用还原官方基点完整树，工作树逆向检查也通过；临时配置与索引已清理。测试使用真实会话/扩展调度、临时原生 JSONL 和 faux provider，不是真实 CLI/模型或后台覆盖全集验收；其余所有者及 RPC 未接，普通切换入口继续关闭。

pi 原生扩展生命周期单元新增验证：`packages/coding-agent` 在上述十七份测试基础上增加 `test/agent-session-extension-lifecycle-work.test.ts`、`test/suite/regressions/9221-reload-during-tool.test.ts` 与 `test/suite/regressions/2753-reload-stale-resource-settings.test.ts`，二十份测试 252 项通过、跳过 0 项、失败 0 项，其中本轮新增 20 项；生命周期及两份直接回归单独运行 26 项通过。覆盖首次绑定的启动/资源发现、六个重载等待阶段、前台 idle 与中止期间保留登记、实际运行时替换、四个失败阶段、扩展异步错误回调、重入绑定、待投通知不被清理、未绑定重载，以及关闭或销毁后的已接受操作收尾与迟到调用拒绝。首轮修正了测试对不存在工作目录属性的访问，并显式检查扩展错误回调，没有改变生产行为。两个改动文件通过 Biome；限定生产与测试入口、runtime/SDK 直接调用方及必要导入的严格 `tsc --noEmit` 通过，未全仓检查或构建。第九份补丁单独应用及九份顺序应用均在独立索引生成原生提交的完整树 `6440885c426eea92f6fd2c364932919acb9809eb`，九份逆向应用还原官方基点完整树，工作树逆向检查也通过；临时配置与索引已清理。测试使用真实扩展/会话调度及临时原生 JSONL，没有调用真实模型，不是真实 CLI 或后台覆盖全集验收；其余所有者及 RPC 未接，普通切换入口继续关闭。

pi 原生扩展命令执行单元新增验证：`packages/coding-agent` 在上述二十份测试基础上增加 `test/extension-exec-work.test.ts`、`test/exec.test.ts`、`test/suite/regressions/8423-extension-factory-failure.test.ts` 与 `test/suite/regressions/9540-extension-loader-lazy.test.ts`，二十四份测试 289 项通过、跳过 5 项、失败 0 项，其中本轮新增 16 项；新增测试、生命周期与工厂失败回归单独运行 38 项通过。五项跳过均为原有执行器测试在 Windows 不适用的 Unix 信号/后代管道用例。覆盖执行选项及执行器访问前登记、取消后真实等待、关闭/销毁与冻结后拒绝新执行、工厂既有执行接管、接管回滚和所有者隔离、重载两代运行时、同步失败，以及真实 Node 子进程的 cwd、参数、输出和错误兼容性。四个改动文件通过 Biome；限定生产与测试入口、runtime/SDK 直接调用方及必要导入的严格 `tsc --noEmit` 通过，未全仓检查或构建。第十份补丁单独应用及十份顺序应用均在独立索引生成原生提交的完整树 `eb2ca62d11ad0caf839c21f61e5d904d4104be42`，十份逆向应用还原官方基点完整树，工作树逆向检查也通过；临时配置与索引已清理。测试包含真实扩展/会话调度、临时原生 JSONL、可控执行 Promise 和少量真实 Node 子进程，不是真实 Agent CLI/模型或后台覆盖全集验收；其余所有者及 RPC 未接，普通切换入口继续关闭。

pi 原生扩展事件回调单元新增验证：在上述二十四份测试基础上增加 `test/extension-event-work.test.ts`、`test/suite/regressions/7193-event-bus-lifecycle.test.ts` 与 `test/suite/regressions/11264-pi-events-handler-errors.test.ts`，二十七份定向测试 309 项通过、跳过 5 项、失败 0 项，其中新增 17 项；新增测试、事件总线生命周期与工厂失败回归单独运行 20 项通过。五项跳过仍为原有执行器测试在 Windows 不适用的 Unix 信号/后代管道用例。覆盖同步登记、异步及嵌套处理器、原错误报告及报告器抛错、取消订阅/清总线/关闭/销毁后真实等待、工厂活动接管与部分回滚、重载新旧运行时和监听器快照，以及冻结后处理器前拒绝且宿主监听器不受影响。四个改动文件通过 Biome；限定生产与测试入口、runtime/SDK 直接调用方及必要导入的严格 TypeScript 检查通过，临时配置已清理。`0011` 单独应用及 `0001`–`0011` 链式应用在独立临时 Git 索引生成完整树 `91bd15f0bee4a3533bd0f31c0fcedf29cff21ea4`，均与原生提交一致；逆序应用还原官方基点完整树，工作树逆向检查通过，临时索引已清理。测试使用真实扩展、共享事件总线与原生临时 JSONL，不代表真实 Agent CLI、模型或完整后台覆盖验收；生产覆盖、RPC 冻结与普通切换入口仍未开放。

pi 原生 MCP 注册变化单元新增验证：在上述二十七份测试基础上增加 `test/extension-mcp-work.test.ts` 与 `test/suite/agent-session-mcp.test.ts`，二十九份定向测试 379 项通过、跳过 5 项、失败 0 项，其中新增 16 项；新增测试及 MCP 集成回归单独运行 70 项通过。五项跳过仍来自原有执行器测试。覆盖同步修改和异步派发的连续登记、冻结/关闭后修改前拒绝、读取条目属性前准入、无副作用注销、所有者隔离、原同步监听器的部分修改与错误传播、异步错误报告及报告器抛错、递归变更、移除监听器/失效/取消/关闭/销毁后的实际等待，以及成功或失败重载后的旧派发保留与新旧运行时隔离。四个改动文件通过 Biome；限定生产与测试入口、runtime/SDK 直接调用方及必要导入的严格 TypeScript 检查通过，临时配置已清理。`0012` 单独应用及 `0001`–`0012` 链式应用在独立临时 Git 索引生成完整树 `84f94051a522d5b1442e8184a97599d8582aa784`，均与原生提交一致；逆序应用还原官方基点完整树，工作树逆向检查通过，临时索引已清理。测试使用真实扩展/会话调度、临时原生 JSONL 与 MCP 测试传输，不代表真实 Agent CLI、模型或后台覆盖全集验收；生产覆盖、RPC 冻结与普通切换入口仍未开放。

pi 原生模型/思考设置单元新增验证：在上述二十九份测试基础上增加 `test/agent-session-model-work.test.ts` 与 `test/suite/agent-session-model-extension.test.ts`，三十一份定向测试 419 项通过、跳过 5 项、失败 0 项，其中新增 21 项；新增测试与模型/扩展集成回归单独运行 40 项通过。五项跳过仍来自原有执行器测试。覆盖首个鉴权等待、可用及限定模型轮换、思考设置同步返回后的异步工作、模型设置已返回但思考回调未退出、取消/关闭/销毁期间保留已接受操作、新修改在副作用前拒绝、鉴权与原生追加失败、原错误报告及报告器抛错、并发鉴权、重入和重载前后的回调。两个改动文件通过 Biome；限定生产与测试入口、runtime/SDK 直接调用方及必要导入的严格 TypeScript 检查通过，临时配置已清理。`0013` 单独应用及 `0001`–`0013` 链式应用在独立临时 Git 索引生成完整树 `a0d47e51d2735dc6b749ce4eaf051440b1830062`，均与原生提交一致；逆序应用还原官方基点完整树，工作树逆向检查通过，临时索引已清理。测试使用真实会话/扩展调度与临时原生 JSONL，没有调用真实模型，不代表真实 Agent CLI 或后台覆盖全集验收；生产覆盖、RPC 冻结与普通切换入口仍未开放。

pi 原生 UI 提示单元新增验证：在上述三十一份测试基础上增加 `test/agent-session-ui-prompt-work.test.ts` 与 `test/extensions-runner.test.ts`，三十三份定向测试 499 项通过、跳过 5 项、失败 0 项，其中新增 23 项；新测试与既有运行器回归单独运行 80 项通过。五项跳过仍来自原有执行器的平台测试。覆盖五类提示首次调用前准入、微任务开始/结束回调独立等待、提示已返回但回调未退出、同步抛错/异步拒绝、原错误报告、重叠和重入、取消/关闭/销毁/失效/替换 UI 后保留已接受工作、重载前后隔离、冻结时宿主副作用前拒绝和独立运行器活动期间拒绝晚绑定。三份改动文件通过 Biome；限定生产与测试入口、runtime/SDK 直接调用方及必要导入的严格 TypeScript 检查通过，临时配置已清理。`0014` 单独应用及 `0001`–`0014` 链式应用在独立临时 Git 索引生成完整树 `70e8ddbf00dc90f39efe7f55a98957fa4674a70e`，均与原生提交一致；逆向链还原官方基点完整树，工作树逆向检查也通过。补丁导出时的 CRLF 已在产物中改为 LF 后重新完成上述验证。测试使用真实会话调度、扩展与临时原生 JSONL，但没有真实 CLI/供应商模型验收；生产覆盖仍未核实，普通切换与 RPC 冻结能力仍未开放。

pi 原生会话命名单元新增验证：仅运行直接相关的 `test/agent-session-info-work.test.ts`、既有 `3686-session-name-event` / `5996-session-name-newlines` 回归，以及模型选择、扩展生命周期、会话工作内核、runtime 事件/诊断相关测试，共十份测试 133 项通过、跳过 0 项、失败 0 项，其中新增 18 项。覆盖原生追加前准入、同步返回后的异步工作、取消/关闭/销毁及公开监听器中关闭后保留已接受派发、关闭后修改前拒绝、同步追加/监听器失败、同步/异步扩展错误报告、两种重叠完成顺序、公开/扩展重入、成功/失败重载、名称规范化与清空。两份改动文件通过 Biome；限定生产/测试入口、runtime/SDK 直接调用方及必要导入的严格 TypeScript 检查通过，临时配置已清理。`0015` 单独应用及 `0001`–`0015` 链式应用在独立临时 Git 索引生成完整树 `e285a90884d8169885ec4b99efad63c36b947a4d`，均与原生提交一致；逆向链还原官方基点完整树，工作树逆向检查通过，临时索引已清理。测试使用真实会话/扩展调度与临时原生 JSONL，没有调用真实 CLI 或供应商模型；生产覆盖仍未核实，RPC 冻结与普通切换入口仍未开放。

pi 原生扩展存储单元新增验证：运行 `test/agent-session-storage-work.test.ts`、既有扩展用量集成回归，以及命名、模型选择、扩展生命周期、UI 提示、会话工作内核和 runtime 事件/诊断相关测试，共十三份定向测试 175 项通过、跳过 0 项、失败 0 项，其中新增 18 项；新测试与既有用量回归单独运行 19 项通过。覆盖三个入口原生写入/同步事件前准入、同步返回和用量/标签语义、关闭/销毁后副作用前拒绝、用量字段 getter 失败、原生追加/查询/公开监听器失败时的释放与原部分修改、已获准写入中关闭、三层重入、外层异步命名事件独立持有、重载后的新旧 API 和无效标签目标。两份改动文件通过 Biome；限定生产/测试入口、runtime/SDK 直接调用方及必要导入的严格 TypeScript 检查通过，临时配置已清理。`0016` 单独应用及 `0001`–`0016` 链式应用在独立临时 Git 索引生成完整树 `894eb28b4ea13a2136ab3304466865341421369a`，均与原生提交一致；逆向链还原官方基点完整树，工作树逆向检查通过，临时索引已清理。测试使用真实会话/扩展绑定和临时原生 JSONL，没有调用真实 CLI 或供应商模型；生产覆盖仍未核实，RPC 冻结与普通切换入口仍未开放。

pi 原生工具选择单元新增验证：运行 `test/agent-session-tool-selection-work.test.ts`、既有工具编排与下一轮工具切换回归，以及提示词更新、默认工具、内置工具严格模式、MCP、codemode、输入/运行、扩展存储与生命周期、工作内核相关测试，共十三份定向测试 227 项通过、跳过 0 项、失败 0 项，其中新增 15 项；新测试与工具编排、下一轮切换回归单独运行 21 项通过。覆盖读取/请求遍历/同步钩子/资源重建前准入、关闭/销毁后副作用前拒绝、迭代器失败、原钩子错误报告及报告器抛错、资源读取失败后的释放与部分修改、独立重入、钩子中关闭后保留已接受操作、异步外层事件继续持有、工具顺序/重复/未知/空名单，以及重载后新旧 API。首轮测试夹具假定扩展工具不会自动启用，已按原生行为显式设置初始名单后重新完成上述验证。两份改动文件通过 Biome；限定生产/测试入口、runtime/SDK 直接调用方及必要导入的严格 TypeScript 检查通过，临时配置已清理。`0017` 单独应用及 `0001`–`0017` 链式应用在独立临时 Git 索引生成完整树 `67a45b2d691d0bf829e94e4aa9c4ec7eb4872e57`，均与原生提交一致；逆向链还原官方基点完整树，工作树逆向检查通过，临时索引已清理。测试使用真实会话/扩展调度和临时原生 JSONL，没有调用真实 CLI 或供应商模型；生产覆盖仍未核实，RPC 冻结与普通切换入口仍未开放。

pi 原生同步设置单元新增验证：运行 `test/agent-session-settings-work.test.ts`，以及直接相关的设置管理器/内存重载、缓存预热、队列、模型选择、生命周期、命名、输入/运行、自动压缩队列、重试及工作内核测试，共十六份定向测试 281 项通过、跳过 0 项、失败 0 项，其中新增 38 项；新测试与既有队列、模型回归单独运行 73 项通过。覆盖设置更新前准入、关闭/销毁后副作用前拒绝、同步返回与数组引用、原设置/缓存协调抛错时的释放和部分修改、三层重入、设置回调中关闭后保留已接受操作、异步外层事件与独立缓存所有者继续持有、无预热器及重载。两份改动文件通过 Biome；限定生产/测试入口、runtime/SDK 直接调用方及必要导入的严格 TypeScript 检查通过，临时配置已清理；测试夹具使用原生支持的 `idle` 缓存模式。`0018` 单独应用及 `0001`–`0018` 链式应用在独立临时 Git 索引生成完整树 `a0a4155f24d042f715c049bbeb7333054b0b063b`，均与原生提交一致；逆向链还原官方基点完整树，工作树逆向检查通过，临时索引已清理。测试使用真实会话/扩展调度和临时原生 JSONL，没有调用真实 CLI 或供应商模型；未验证共享设置写队列归零或配置落盘完成，生产覆盖仍未核实，RPC 冻结与普通切换入口仍未开放。

pi 原生共享设置写队列原语新增验证：运行 `test/settings-write-work.test.ts` 及上一单元直接相关的设置、缓存、队列、模型、生命周期、命名、输入/运行、自动压缩、重试和工作内核测试，共十七份定向测试 297 项通过、跳过 0 项、失败 0 项，其中新增 16 项；首批新测试与既有设置管理器回归单独运行 68 项通过。覆盖全局/项目写入的同步登记与串行顺序、已有写入收养、多个所有者、部分失败回滚本次许可、关闭/退订保留已接受工作、重订阅不覆盖旧许可、原存储及错误转换抛错、项目信任撤销、冻结时拒绝排队，以及较早 `flush` 返回后重入写入仍受管。两份改动文件通过 Biome；限定生产/测试入口、工作内核及 runtime/SDK 直接调用方和必要导入的严格 TypeScript 检查通过，临时配置已清理。`0019` 单独应用及 `0001`–`0019` 链式应用在独立临时 Git 索引生成完整树 `960ae07b19f954955560f4f7405f1015b9e4dbca`，均与原生提交一致；逆向链还原官方基点完整树，工作树逆向检查通过，临时索引已清理。测试包含真实临时设置文件，但不扩大文件同步持久化保证；没有真实 CLI 或供应商模型验收。会话侧订阅和根许可延续尚未接入，生产覆盖仍未核实，RPC 冻结与普通切换入口仍未开放。

pi 原生活动工作许可延续原语新增验证：运行工作内核、共享设置写队列及上一单元直接相关的设置、缓存、队列、模型、生命周期、命名、输入/运行、自动压缩和重试测试，共十七份定向测试 308 项通过、跳过 0 项、失败 0 项，其中新增 11 项；内核及队列两份测试单独运行 44 项通过。覆盖三类子工作独立计数、关闭后仅活动许可可派生、父子及跨异步步骤分别结束、旧许可和其他协调器隔离、冻结最终读取期间保持忙碌，以及关闭后派生全局/项目设置写入、父工作先结束、共享新会话收养及部分拒绝仅回滚子许可。三份改动文件通过 Biome；限定生产/测试入口、runtime/SDK 直接调用方及必要导入的严格 TypeScript 检查通过，临时配置已清理。`0020` 单独应用及 `0001`–`0020` 链式应用在独立临时 Git 索引生成完整树 `4f3298001db14f6fe94d1d1b743bf532162588be`，均与原生提交一致；逆向链还原官方基点完整树，工作树逆向检查通过，临时索引已清理。没有全仓检查、构建或真实 CLI/供应商模型验收；生产会话订阅和设置/模型根许可接线尚未完成，RPC 冻结与普通切换入口仍未开放。

pi 原生生产设置写入接线新增验证：运行 `test/agent-session-settings-write-work.test.ts` 及直接相关的设置/模型、共享写队列、缓存、队列、生命周期、命名、输入/运行、自动压缩、重试和工作内核测试，共十八份定向测试 320 项通过、跳过 0 项、失败 0 项，其中新增 12 项；四份重点回归在适配真实队列计数后 89 项通过。覆盖构造时收养与真实临时设置文件保存、共享全局/项目写入、来源会话不双计、销毁退订而旧工作不提前结束、新会话接管、构造失败不订阅、鉴权等待后的模型与轮换范围保存、原生追加/设置回调中销毁后的模型轮换与思考保存、其他订阅者拒绝时的部分回滚，以及原存储失败到错误记录结束的释放。五份改动文件通过 Biome；限定生产/测试入口、runtime/SDK 直接调用方及必要导入的严格 TypeScript 检查通过，临时配置已清理。`0021` 单独应用及 `0001`–`0021` 链式应用在独立临时 Git 索引生成完整树 `f28c6181297d30174b3c8fb32256cb645e9c441b`，均与原生提交一致；逆向链还原官方基点完整树，工作树逆向检查通过，临时索引已清理。没有全仓检查、构建或真实 CLI/供应商模型验收，也未扩大文件同步持久化保证；其他后台覆盖仍未核实，RPC 冻结与普通切换入口仍未开放。

pi 原生独立循环归属新增验证：核心循环、直接 Agent 运行及会话侧直接相关回归共二十二份定向测试 405 项通过、跳过 0 项、失败 0 项，其中核心新增 22 项、真实会话集成新增 12 项。覆盖四入口首事件前准入、关闭拒绝、等待中的最终事件接收器、最终流事件可读但实际调用未退出、并发独立计数、晚绑定拒绝、跨会话重绑拒绝、同 ID/复制配置不继承、内部配置派生及额外轮次、异步失败释放，以及前台空闲或销毁后仍登记并保留真实临时原生 JSONL 不变。首轮核心失败来自续跑前未补新消息及测试把异步进入顺序当成调用顺序；修正测试夹具后核心 73 项、会话侧 332 项通过，未改变生产算法。四份改动文件通过 Biome；限定生产/测试入口、runtime/SDK 直接调用方及必要导入的严格 TypeScript 检查通过，临时配置已清理。`0022` 单独应用及 `0001`–`0022` 链式应用在独立临时 Git 索引生成完整树 `cdeae5f5fb5119014fa508e5e516bbba0292b2ca`，均与原生提交一致；逆向完整链恢复官方基点树，工作树逆向检查通过。以上使用受控模型流和真实临时会话文件，不代表真实 CLI/供应商模型验收或未合作后台的完整覆盖；生产冻结和普通切换入口仍未开放。

pi 原生扩展命令及快捷键回调新增验证：运行新回归及直接相关的扩展事件/执行器、绑定重载、命令路由/输入、工厂失败、事件订阅、排队斜杠命令、输入/运行、共享设置写入和工作内核测试，共十三份定向测试 210 项通过、跳过 0 项、失败 0 项，其中新增 15 项；首批三份重点回归 52 项通过。覆盖首条用户指令前准入、同步返回/错误及接收者、原异步错误传播、嵌套和并发独立计数、关闭/销毁后的已接受工作保留、重载成功及失败后的旧工作、构造前收养与部分失败重试，以及实际注册表的冻结/关闭拒绝。旧斜杠输入断言按输入与命令两项独立许可更新；严格检查发现的新测试嵌套 Promise 变量问题已修正。五份改动文件通过 Biome；限定生产/新测试入口、runtime/SDK 直接调用方及必要导入的严格 TypeScript 检查通过，临时配置已清理。`0023` 单独应用及 `0001`–`0023` 链式应用在独立临时 Git 索引生成完整树 `20633d93995422d95702c6314606627477a1f26c`，均与原生提交一致；逆向完整链还原官方基点树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过，临时索引已清理。以上使用真实临时会话文件及受控回调，不代表真实 CLI/供应商模型验收或任意未等待后台的完整覆盖；生产冻结和普通切换入口仍未开放。

pi 原生普通事件处理器登记新增验证：新回归及直接相关的注册命令、事件总线、执行器、扩展重载、路由/输入、工厂失败、订阅、排队斜杠命令、输入/运行、共享设置、工作内核及上下文系统消息回归，共十五份定向测试 229 项通过、跳过 0 项、失败 0 项，其中新增 13 项；首批三份重点回归 79 项通过。覆盖实际调用前准入、同步返回对象/异常/参数/接收者、异步异常及 Promise 子类、退订后独立活动调用、冻结/关闭拒绝、未绑定调用收养和部分失败重试、运行时隔离、输入转换链及短路，并明确验证处理器已释放时原派发错误报告仍在执行。三份改动文件通过 Biome，限定生产/测试入口及 runner、runtime/SDK 直接调用方和必要导入的严格 TypeScript 检查通过；新夹具的会话启动原因已改用既有 `startup` 枚举，临时配置已清理。`0024` 单独应用及 `0001`–`0024` 链式应用在独立临时 Git 索引生成完整树 `4d3f8a7dd4ce624360c2e78363277225516f20d3`，均与原生提交一致；逆向完整链还原官方基点树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过，临时索引已清理。以上为真实注册器及受控回调测试，非真实 CLI/供应商模型验收；普通事件处理器尚未绑定生产会话，派发整体及原许可延续待接，生产冻结与普通切换入口仍未开放。

pi 原生扩展事件整次派发新增验证：新回归及直接相关的处理器、命令、事件总线、执行器、MCP、扩展重载、UI 提示、路由/输入、工厂失败、订阅、排队命令、输入/运行、共享设置、工作内核、上下文系统消息、用户 Bash 错误和缓存回归，共二十份定向测试 308 项通过、跳过 0 项、失败 0 项，其中新增 26 项；首批四份重点回归 103 项通过。覆盖十三入口在上下文前准入、冻结/关闭拒绝、显式根许可派生、父子独立结束与过期根拒绝、完整异步边界重建、结果 getter 与原错误报告阶段仍持许可、工具与 Bash 原错误语义、两阶段上下文、项目信任合并及关闭事件来源转交、未绑定活动收养和部分失败重试、重入及运行时隔离。三份改动文件通过 Biome，限定生产/测试入口及 AgentSession、runtime/SDK 直接调用方和必要导入的严格 TypeScript 检查通过，临时配置已清理。`0025` 单独应用及 `0001`–`0025` 链式应用在独立临时 Git 索引生成完整树 `1e4f8708dfdf069e75bead24122b9b12e7642a08`，均与原生提交一致；逆向完整链还原官方基点树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过，临时索引已清理。以上是实际派发器及受控回调验证，没有全仓构建或真实 CLI/供应商模型验收；生产调用方与处理器的原许可接线尚未完成，冻结与普通跨后端切换入口仍未开放。

pi 原生派发到处理器显式继承新增验证：新回归及直接相关的整次派发、处理器、命令、事件总线、执行器、MCP、扩展重载、UI 提示、路由/输入、工厂失败、订阅、排队命令、输入/运行、共享设置、工作内核、上下文系统消息、用户 Bash 错误和缓存回归，共二十一份定向测试 334 项通过、跳过 0 项、失败 0 项，其中新增 28 项；首批五份重点回归 131 项通过。覆盖十三入口和项目信任在关闭后逐处理器继承、原父工作先结束、晚收养的两种顺序、并发及两阶段上下文隔离、直接/无关/嵌套调用不借权、外来所有者/运行时拒绝、公开同步返回和额外参数、调用器过期、同步/异步原错误及结果合并/报告阶段持有。六份改动文件通过 Biome；限定生产/测试入口及 AgentSession、runtime/SDK 直接调用方和必要导入的严格 TypeScript 检查通过，临时配置已清理。`0026` 单独应用及 `0001`–`0026` 链式应用在独立临时 Git 索引生成完整树 `cdaebf7fcdcb4da3f6e09c3abfda17dfc9e4967a`，均与原生提交一致；逆向链还原官方基点完整树，工作树逆向检查通过，临时索引已清理。测试使用真实扩展注册器和派发器及受控异步回调，没有全仓检查、构建或真实 CLI/供应商模型验收；生产会话绑定、真实调用方许可延续与后台全集核实仍待接入，普通跨后端切换继续关闭。

pi 原生模型/思考调用方的来源转交新增验证：新回归与直接相关的模型扩展、模型工作、整次派发/处理器继承、输入/运行、重载、同步设置、共享写队列及工作内核共十五份定向测试分两批执行，334 项通过、跳过 0 项、失败 0 项，其中新增 15 项。覆盖三种模型选择路径、两种同步思考设置、鉴权等待期间关闭/销毁、配置持久化、已返回选择调用后的独立思考回调、并发根隔离、绑定前后两种时序、鉴权期间重载、原错误报告及过期来源；未绑定场景仍保留原计数和未知覆盖。首批失败是新测试少算了销毁后仍从原许可派生的配置写入，已修正预期；严格检查要求的 `previousModel` 字段也已补齐。四份改动文件通过 Biome，限定生产/测试入口、runtime/SDK 直接调用方及必要导入的严格 TypeScript 检查通过，临时配置已清理。`0027` 单独应用及 `0001`–`0027` 链式应用在独立临时 Git 索引生成完整树 `96158f716e84d1e252bd74de1ffecd3a0fb84998`，均与原生提交一致；逆向完整链还原官方基点树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过，临时索引已清理。以上使用真实临时会话文件、实际调用方与受控回调，不含真实 CLI/供应商模型或全仓构建验收；其他调用方及生产统一绑定仍待接入，冻结与普通跨后端切换继续关闭。

pi 原生扩展生命周期调用方的来源转交新增验证：新回归与直接相关的绑定/重载、模型/思考、整次派发及处理器、路由/输入、输入/运行、上下文操作、共享设置、UI 提示、工作内核及重载和订阅回归共二十份定向测试，332 项通过、跳过 0 项、失败 0 项，其中新增 18 项；首批五份重点回归 59 项通过。覆盖绑定启动/发现期间关闭或销毁、重载六个异步阶段后的旧新运行时收尾、双处理器继承、原错误报告及报告器抛错、资源扩展失败、活动派发晚收养、新嵌套操作拒绝和未绑定计数。首批失败是测试在关闭后新建所有者，已改为复用原所有者；严格检查中的事件联合重载也已改为按原 API 的字面量注册。两份改动文件通过 Biome；限定生产/测试入口、runtime/SDK 直接调用方及必要导入的严格 TypeScript 检查通过，临时配置已清理。`0028` 单独应用及 `0001`–`0028` 链式应用在独立临时 Git 索引生成完整树 `e348e9d797d8c3b05ead8bb81a6725b580b81b8e`，均与原生提交一致；逆向完整链还原官方基点树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过，临时索引已清理。以上使用真实临时会话文件、实际生命周期和受控回调，不含真实 CLI/供应商模型或全仓构建验收；其他调用方及生产统一绑定仍待接入，冻结与普通跨后端切换继续关闭。

pi 原生输入与运行调用方的来源转交新增验证：新回归及直接相关的输入/运行、模型、生命周期、整次派发/处理器、队列、路由/输入、工作内核和 settled 回归共十八份定向测试，301 项通过、跳过 0 项、失败 0 项，其中新增 22 项；首批五份重点回归 68 项通过。覆盖三种输入入口关闭/销毁、晚收养、变换后排队、三类运行派发的双处理器继承、公开 settled 收尾、原错误报告、原生 prompt 失败和未绑定计数；两项实际受控模型流用例验证边界或 settled 阶段关闭后原生用户/助手记录完整。两份改动文件通过 Biome；限定生产/测试入口、runtime/SDK 直接调用方及必要导入的严格 TypeScript 检查通过，临时配置已清理。`0029` 单独应用及 `0001`–`0029` 链式应用在独立临时 Git 索引生成完整树 `4fb7de8376d8167e40a261f8760933a36b19b6c6`，均与原生提交一致；逆向完整链还原官方基点树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过，临时索引已清理。以上不含真实 CLI/供应商模型或全仓构建验收；底层及其他调用方的许可延续、生产统一绑定和后台全集核实仍待接通，冻结与普通跨后端切换继续关闭。

pi 原生底层运行流事件与轮次边界来源转交新增验证：核心 Agent 三份定向测试 49 项通过，会话侧与流事件、输入/运行、模型、生命周期、整次派发/处理器、工作内核、路由/输入、自动压缩、重试及上下文回归十四份定向测试 256 项通过；合计十七份 305 项通过、跳过 0 项、失败 0 项，其中新增 24 项。覆盖每次调用的精确信号、失败与中止路径、新旧运行隔离、七类实际流事件、真实及后备轮次边界、关闭/终态销毁、晚收养、原错误报告、消息替换、三种续跑和临时原生 JSONL 保存/追加失败。首批一个失败是续跑测试只改内存历史却期待补存已有用户消息，已改为先原生追加并刷新上下文，未改变生产续跑算法。四份改动文件通过 Biome；限定生产/测试入口、runtime/SDK 直接调用方及必要导入的严格 TypeScript 检查通过，临时配置已清理。`0030` 单独应用及 `0001`–`0030` 链式应用在独立临时 Git 索引生成完整树 `3178282897cbf9399967cdba2a69bc3a31a41c16`，均与原生提交一致；逆向完整链还原官方基点树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过，临时索引已清理。以上使用受控模型流和真实临时会话文件，不含真实 CLI/供应商模型或全仓构建验收；工具/上下文/供应商等其他来源和生产统一绑定仍待接通，冻结与普通跨后端切换继续关闭。

pi 原生 SDK 上下文与请求头来源转交新增验证：十五份直接相关定向测试 269 项通过、跳过 0 项、失败 0 项，其中新增 12 项；首批三份重点回归 40 项通过。覆盖上下文两阶段/请求头的实际异步处理器、关闭后双处理器和结果合并、原错误报告、无信号/外来信号拒绝、运行退出后的旧信号与保存来源拒绝、无关独立请求及未绑定运行时，并核验临时原生 JSONL 追加。首轮确认 SDK 预热入口尚缺原根转交，回归已显式隔离该分支，不宣称完整 SDK 请求在关闭后通过；另按原模型运行时语义检查错误助手消息而非期待流结果 Promise 拒绝，限定类型检查要求的测试上下文使用 `normalizeContext` 构造。三份改动文件通过 Biome，限定生产/测试入口、runtime/SDK 直接调用方及必要导入的严格 TypeScript 检查通过，临时配置已清理。`0031` 单独应用及 `0001`–`0031` 链式应用在独立临时 Git 索引生成完整树 `3be0e7d2f7aa0cf59acfa1e8d7458115e6930e1a`，均与原生提交一致；逆向完整链还原官方基点树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过，临时索引已清理。以上使用受控模型流与真实临时会话文件，不含真实 CLI/供应商模型或全仓构建验收；生产统一绑定、其他调用方及覆盖全集核实仍待接通，冻结与普通跨后端切换继续关闭。

pi 原生 SDK 缓存预热入口来源转交新增验证：十五份直接相关定向测试 276 项通过、跳过 0 项、失败 0 项，其中新增 7 项；首批四份重点回归 56 项通过。覆盖关闭后的 `off`/`idle` 入口、子任务独立存续、外来/失效来源保留已有预热任务、初始化异常清理、真实同会话 SDK 请求及无信号/外来信号/过期信号拒绝，并核验临时原生 JSONL 保存。首批一个失败来自测试模型缺少预热 TTL，已为夹具明确配置 `promptCache`，未修改生产预热调度。五份改动文件通过 Biome，限定生产/测试入口、runtime/SDK 直接调用方及必要导入的严格 TypeScript 检查通过，临时配置已清理。`0032` 单独应用及 `0001`–`0032` 链式应用在独立临时 Git 索引生成完整树 `04b831ca3f3197a1624b2ea9e0fa36e176d7ed01`，均与原生提交一致；逆向完整链还原官方基点树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过，临时索引已清理。以上使用受控模型流与真实临时会话文件，不含真实 CLI/供应商模型或全仓构建验收；预热决策等其他调用方、生产统一绑定与覆盖全集核实仍待接通，冻结与普通跨后端切换继续关闭。

pi 原生 SDK 缓存预热决策来源转交新增验证：九份直接相关定向测试 157 项通过、跳过 0 项、失败 0 项，其中新增 10 项；首批四份重点回归 56 项通过。覆盖实际空闲刷新、关闭后后续处理器/合并/原错误报告、供应商请求及原生用量追加、三种取消退出、任务替换隔离、失效来源拒绝、晚收养、上下文失败回退和未绑定运行时。首批三个失败是测试遗漏共享设置写队列及重叠前台运行的独立登记，已修正计数并等待实际设置队列退出，未修改生产调度或取消算法。三份改动文件通过 Biome；限定生产/测试入口、runtime/SDK 直接调用方及必要导入的严格 TypeScript 检查通过，临时配置已清理。`0033` 单独应用及 `0001`–`0033` 链式应用在独立临时 Git 索引生成完整树 `f22683e201f08e22192b97811c452d62bf8fd8db`，均与原生提交一致；逆向完整链还原官方基点树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过，临时索引已清理。以上使用受控模型流、定时器和真实临时会话文件，不含真实 CLI/供应商模型或全仓构建验收；其他调用方、生产统一绑定与覆盖全集核实仍待接通，冻结与普通跨后端切换继续关闭。

pi 原生 SDK 供应商默认回调来源转交新增验证：九份定向测试共 202 项通过、无失败或跳过，其中新增 5 项；首批两份重点测试 29 项通过。受控供应商通过真实 SDK 请求触发三类回调，核验关闭后仍能完成已接受的派发、错误报告、后续处理及原生 JSONL 保存，也核验过期/外来/缺省信号与自定义回调隔离；不含真实 CLI 或供应商模型验收。两份改动文件通过 Biome，限定 SDK 与相关测试入口的严格 TypeScript 检查通过。`0034` 单独应用及 `0001`–`0034` 链式应用均生成原生完整树 `7cee70f6086de66801bac1d4975b627a927c5483`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，临时配置与索引均已清理。

pi 原生普通工具前后事件来源转交新增验证：十五份直接相关定向测试共 199 项通过、无失败或跳过，其中新增 14 项；首批三份重点测试 18 项通过。覆盖实际工具前后异步处理、关闭后的后续处理器/结果合并/原错误报告与原生 JSONL 保存、拦截终止、调用错误、中止、活动派发晚收养、缺省/外来/过期信号隔离及未绑定运行时，并回归嵌套工具、图片结果、工具运行期间的销毁与重载、消息顺序和工作内核。两份改动文件通过 Biome，限定会话、runtime/SDK 及新测试入口的严格 TypeScript 检查通过。`0035` 单独应用及 `0001`–`0035` 链式应用均生成原生完整树 `c57a530ac3453fa574e2fbcf5206d249d993100b`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过，临时配置与索引均已清理。以上使用受控模型流和真实临时会话文件，不含真实 CLI/供应商模型或完整跨后端端到端验收；嵌套工具原许可及其他调用方、生产统一绑定仍待接通，普通切换继续关闭。

pi 原生嵌套工具原许可新增验证：十六份直接相关定向测试共 215 项通过、无失败或跳过；首批三份重点测试 22 项通过。覆盖嵌套开始/调用/更新/结果/结束的真实派发、关闭后的后续处理器与原生保存、自定义取消信号下的递归调用、父工具未等待时仍独立占用的串行排队任务、过期上下文隔离、独立上下文准入、中止但实际工具尚未退出、原错误管线和公共事件监听器失败。首批一个失败是测试误以为更新回调抛错会转换为工具错误结果；已按原实际拒绝语义修正夹具并在调用外核验错误，未改生产错误管线。六份改动文件通过 Biome，限定会话、runtime/SDK、工具包装与新测试入口的严格 TypeScript 检查通过。`0036` 单独应用及 `0001`–`0036` 链式应用均生成原生完整树 `73f5f65e65d96c06bdcdb0b06c72ce56455404b7`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过，临时配置与索引均已清理。以上使用受控模型流和真实临时会话文件，不含真实 CLI/供应商模型或完整跨后端端到端验收；其他调用方、生产统一绑定和后台覆盖核实仍待接通，普通切换继续关闭。

pi 原生压缩生命周期原许可新增验证：十五份直接相关定向测试共 165 项通过、无失败或跳过，其中新增 11 项。覆盖手动扩展/默认摘要、关闭后已接受的压缩前后派发与原生追加、取消和追加失败后的异步失败处理、中止但处理器尚未退出，以及自动发送前、运行后、轮次准备、虚拟路由阈值检查与溢出重试耗尽；无来源调用不能借另一个活动任务。轮次准备夹具通过真实 follow-up 进入该入口，并在未进入即退出时立即报错；三个旧 spy 断言增加可选来源参数的显式 `undefined`，原阈值与调用次数断言保留。五份改动文件通过 Biome，限定会话、runtime/SDK 和四份改动测试入口的严格 TypeScript 检查通过。`0037` 单独应用及 `0001`–`0037` 链式应用均生成原生完整树 `d357ed3e399b790f426da4356a37607feb4d91d1`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过，临时配置与索引均已清理。以上为受控模型流和真实临时会话文件验证，不含真实 CLI/供应商模型、完整 SDK 独立摘要发送或跨后端端到端验收；生产统一绑定和后台覆盖核实仍待接通，普通切换继续关闭。

pi 原生树导航摘要事件原许可新增验证：十六份直接相关定向测试共 251 项通过、无失败或跳过，其中新增 12 项；模型类型收窄后，新增 12 项再次全部通过。覆盖关闭后的默认/扩展摘要前后派发、原生摘要与标签保存、三种目标的编辑器/分支行为、扩展取消、供应商中止但实际尚未退出、追加失败、原错误报告、空闲后关闭/销毁及重入导航。夹具按原生默认摘要前缀、标签追加成为当前叶节点及无追加导航仅改变内存的原行为核验，不扩大持久化保证。两份改动文件通过 Biome，限定会话、runtime/SDK 和新测试入口的严格 TypeScript 检查通过。`0038` 单独应用及 `0001`–`0038` 链式应用均生成原生完整树 `685ac88e769daf64c729b8fe104b71837435082b`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过，临时配置与索引均已清理。以上使用受控模型流和真实临时会话文件，不含真实 CLI/供应商模型、完整 SDK 独立摘要发送或跨后端端到端验收；普通跨后端切换继续关闭。

pi 原生 SDK 独立摘要发送原许可新增验证：十五份直接相关定向测试共 211 项通过、无失败或跳过，其中新增 9 项。覆盖关闭准入后的手动/自动压缩及树摘要请求头处理、原生摘要保存、压缩拆分两次请求、原错误报告和后续处理器、同一取消信号不能借权、旧请求头回调失效隔离、供应商实际退出前保留占用，以及自定义流和未提供的回调保持原行为；既有 OAuth 摘要鉴权、SDK 请求/缓存及压缩/树导航回归通过。三份改动文件通过 Biome，限定会话、runtime/SDK 和新测试入口的严格 TypeScript 检查通过。`0039` 单独应用及 `0001`–`0039` 链式应用均生成原生完整树 `09b26e88d95e2f98d546d8f08d8df41c3cc4cb40`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过，临时配置与索引均已清理。以上使用禁用网络的受控供应商流和真实临时会话文件，不含真实 CLI/供应商模型或跨后端端到端验收；生产覆盖仍未核实，普通跨后端切换继续关闭。

pi 原生 bug report 摘要原许可新增验证：十五份直接相关定向测试共 216 项通过、无失败或跳过，其中新增 14 项；新夹具类型收窄后，14 项再次全部通过。覆盖首次模型/鉴权/消息读取前准入、同 SID 预热入口与请求头处理、原提示词和原生文件不变、取消后供应商实际退出前持续占用、模型缺失与摘要校验失败、并发摘要及旧请求头回调失效、原错误报告与后续处理器、自定义流和生产覆盖未知。三份改动文件通过 Biome，限定会话、runtime/SDK 和新测试入口的严格 TypeScript 检查通过。`0040` 单独应用及 `0001`–`0040` 链式应用均生成原生完整树 `332341188ee76a7da99e68e1be94446c9c4d21ab`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过，临时配置与索引均已清理。以上使用禁用网络的受控供应商流和真实临时会话文件，不含真实 CLI/供应商模型、完整报告上传流程或跨后端端到端验收；普通跨后端切换继续关闭。

pi 原生跨新运行原许可新增验证：底层 Agent 四份定向测试 76 项、会话与直接相关调度十五份定向测试 228 项，共 304 项通过、无失败或跳过，其中新增 16 项。覆盖关闭准入后的输入预检、运行准备、自定义触发、两种队列续跑、边界续跑、原重试延迟与真实临时 JSONL 保存；每次运行信号独立，来源复制、跨 Agent、过期来源及无来源新输入均拒绝，失败监听器实际退出前不提前释放。两个旧测试更新为已接收操作在预检或自动压缩后仍可完成；新夹具按原生保存的 system 消息和失败助手事件核验，未改变生产消息保存或错误算法。六份改动文件通过 Biome，限定底层 Agent、会话、runtime/SDK 和四份改动测试入口的严格 TypeScript 检查通过。`0041` 单独应用及 `0001`–`0041` 链式应用均生成原生完整树 `0854b914d336fb5c4e7d5d9bf02f6067b95cfd29`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过，临时配置与索引均已清理。以上为受控模型流与真实临时文件验证，不含真实 CLI/供应商模型或跨后端端到端验收；settled 延后动作和生产统一绑定仍待接通，普通跨后端切换继续关闭。

pi 原生 settled 延后动作来源新增验证：十一份直接相关定向测试共 184 项通过、无失败或跳过，其中新增 9 项；首批三份回归 41 项通过。先用两项新回归复现原准入关闭错误，再验证扩展/公开 settled 回调中接收的 prompt 与自定义触发、关闭后真实准备和双轮原生保存、混合批次顺序、递归续接、已处理输入及鉴权失败；失败动作自身释放，未执行的后续动作保持登记。新夹具按原生文本块和自定义消息结构核验，未改变生产历史格式。两份改动文件通过 Biome，限定会话、runtime/SDK 和新测试入口的严格 TypeScript 检查通过。`0042` 单独应用及 `0001`–`0042` 链式应用均生成原生完整树 `05226eeac1e3a3a3d0c756211fff9e83324fcf29`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过，临时配置与索引均已清理。以上为受控模型流及真实临时 JSONL 验证，不含真实 CLI/供应商模型或跨后端端到端验收；生产统一绑定与后台覆盖核实仍待完成，普通跨后端切换继续关闭。

pi 原生 UI 提示微任务来源新增验证：十三份直接相关定向测试共 282 项通过、无失败或跳过，其中新增 12 项。先用新回归复现微任务丢失来源，再覆盖五类提示在首个微任务前关闭准入、开始/结束事件独立等待、提示已返回但处理未退出、原同步错误/异步拒绝及错误报告、两种重叠返回顺序和另一活动工作存在时仍拒绝过期来源；真实临时原生 JSONL 保持不变。两份改动文件通过 Biome，限定运行器、会话、runtime/SDK 和新测试入口的严格 TypeScript 检查通过。`0043` 单独应用及 `0001`–`0043` 链式应用均生成原生完整树 `1c6b76f7e8f6baf37afde930cf711fceb9ab5126`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过，临时配置与索引均已清理。以上为真实扩展运行时和受控宿主 UI 验证，不含真实 CLI/供应商模型或跨后端端到端验收；MCP 原许可延续、生产统一绑定与后台覆盖核实仍待完成，普通跨后端切换继续关闭。

pi 原生 MCP 登记变更派发来源新增验证：十四份直接相关定向测试共 294 项通过、无失败或跳过，其中新增 12 项；首批四份重点回归 80 项通过。先用两项新回归复现变化监听器未接收原任务，再验证注册/替换/注销及未绑定整派发器在快照阶段关闭准入后仍可完成、同步/异步处理器错误报告、重叠变化独立持有、原来源结束后不能借尚活动子任务复用、快照失败的部分修改与同步未处理服务器报告；真实临时原生 JSONL 保持不变。夹具显式区分注册前命名校验和修改后快照两次读取，未放宽修改前准入。三份改动文件通过 Biome，限定登记表、运行器、会话、runtime/SDK 和新测试入口的严格 TypeScript 检查通过。`0044` 单独应用及 `0001`–`0044` 链式应用均生成原生完整树 `8b469a2145a81a3118ac212cc9b18f61fdaadc14`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过，临时配置与索引均已清理。以上为真实扩展运行时、受控回调和临时文件验证，不含真实 CLI/供应商模型或跨后端端到端验收；生产统一绑定与后台覆盖核实仍待完成，普通跨后端切换继续关闭。

pi 原生运行时退出与替换原许可新增验证：十一份直接相关定向测试共 170 项通过、无失败或跳过，其中新增 15 项；首批四份回归 25 项通过。先用四种替换回归复现关闭后派发失败，再覆盖普通销毁在中止、关闭处理器、失效回调和凭据等待各阶段持续占用，四类替换的旧新代次隔离、重复及同步重入销毁复用同一 Promise、原错误及错误报告、其他通知独立保留、过期来源拒绝、替换取消和创建失败后的清理；既有真实工具中止及原生保存回归通过。两份改动文件通过 Biome，限定运行时、会话、SDK 和新测试入口的严格 TypeScript 检查通过，临时配置已清理。`0045` 单独应用及 `0001`–`0045` 链式应用均生成原生完整树 `4a0ee6a4004971a5538a888a175577a3a5825359`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过，临时索引已清理。以上为真实扩展运行时、受控回调和临时 JSONL 验证，不含真实 CLI/供应商模型或跨后端端到端验收；替换失败后凭据清理不新增工作根，生产统一绑定与后台覆盖核实仍待完成，普通跨后端切换继续关闭。

pi 原生会话命名变化派发来源新增验证：五份直接相关定向测试共 95 项通过、无失败或跳过，其中新增 10 项。先用新回归复现命名通知未传原许可，再验证追加、公共监听器、处理器关闭准入及公共监听器销毁后，已接受的两个处理器仍能依次退出；同步/异步错误的原报告通道、两种重叠退出顺序、重载前后运行时隔离和另有活动通知时仍拒绝过期来源均通过，真实临时原生 JSONL 保持预期内容。两份改动文件通过 Biome，限定会话、runtime/SDK 和新测试入口的严格 TypeScript 检查通过，临时配置已清理。`0046` 单独应用及 `0001`–`0046` 链式应用均生成原生完整树 `6ae2cc698dc2351b623cad49270ae9ca9f24dbc7`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过，临时索引已清理。以上为真实扩展运行时、显式测试绑定、受控回调及临时 JSONL 验证，不含真实 CLI/供应商模型或跨后端端到端验收；生产统一绑定与后台覆盖核实仍待完成，普通跨后端切换继续关闭。

pi 原生扩展派发与处理器生产统一绑定验证：四十三份直接相关定向测试共 696 项通过、无失败或跳过，其中包括迁移后的十八份 Session/SDK 夹具和二十五份直接影响回归。本轮共调整 29 份既有测试文件：首批 243 项通过，额外回归暴露的 81 项旧计数断言按真实同步、整次派发、处理器、错误报告和重叠阶段分别核实后更新；MCP 删除一个不再可能的生产未绑定参数化分支，独立登记表和派发/处理器原语测试仍保留晚绑定、外来来源及过期来源覆盖。三十份改动文件通过 Biome，限定会话、runtime/SDK 与改动测试入口的严格 TypeScript 检查通过，临时配置已清理。`0047` 单独应用及 `0001`–`0047` 链式应用均生成原生完整树 `389a5cd363bb036e05f4d6c9d3b5fda88482ec01`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过，临时索引已清理。以上为真实生产接线、受控回调/模型流和临时 JSONL 验证，不含真实 CLI/供应商模型或跨后端端到端验收；后台全集仍未核实，普通跨后端切换继续关闭。

pi 原生 settled 延后动作失败恢复新增验证：十二份直接相关定向测试共 204 项通过、无失败或跳过，其中新增 5 项；首批四份回归 49 项通过。先用两项新回归复现未启动动作丢失队列入口，再验证 prompt/自定义触发动作保留原许可、恢复输入获准后关闭新准入仍可完成、已完成项及失败项不重播、连续失败只保留未尝试后缀、嵌套失败的外层/内层剩余动作顺序，以及真实临时原生 JSONL 的内容与轮次数量。既有关闭后无继续路径的待处理占用仍保留，未放宽准入或加入自动重试。两份改动文件通过 Biome，限定会话、runtime/SDK 与测试入口的严格 TypeScript 检查通过，临时配置已清理。`0048` 单独应用及 `0001`–`0048` 链式应用均生成原生完整树 `269b28e470305d52ebce5dee3587ffac3abb318f`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过，临时索引已清理。以上为真实生产绑定、受控回调/模型流及临时 JSONL 验证，不含真实 CLI/供应商模型或跨后端端到端验收；后台全集仍未核实，普通跨后端切换继续关闭。

pi 原生凭据退出等待新增验证：七份直接相关定向测试共 56 项通过、无失败或跳过，其中新增 7 项。先用新回归复现删除、真实 `ModelRuntime.logout()` 删除等待提前结束，以及底层存储同步重入时遗漏修改登记，再验证删除完成后才清除覆盖值、取消后等待实际失败且保留原错误与覆盖值、修改和删除两种完成顺序、修改原 Promise 身份及同步异常清理；既有运行时退出、工具结算和凭据刷新回归通过。组合夹具在进入内存存储全局锁之前设置屏障，避免把存储自身的串行锁误当作两次独立写入的完成顺序。三份改动文件通过 Biome，限定凭据包装器、模型运行时及改动测试入口的严格 TypeScript 检查通过，临时配置已清理。`0049` 单独应用及 `0001`–`0049` 链式应用均生成原生完整树 `5a3061b5174cb8291bd97e5195800ee155987e29`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过，临时索引已清理。以上使用内存凭据存储、真实模型运行时与受控屏障，不含真实 CLI/供应商模型、真实账号注销或跨后端端到端验收；该等待仅覆盖调用时已开始的写入，后台全集仍未核实，普通切换继续关闭。

pi 原生已排队凭据退出等待新增验证：八份直接相关定向测试共 77 项通过、无失败或跳过，其中新增 6 项，模型凭据同步文件首批 17 项通过。先用新回归复现注销刚排队、尚未进入存储时等待提前结束，再验证同供应商登录/注销链持到最后本地同步、多个供应商分别退出、失败操作保留原错误、排队调用方取消不释放之前工作，以及调用后新操作不延长原快照。既有凭据存储、刷新、运行时退出/替换和工具结算回归通过。两份改动文件通过 Biome，限定模型运行时、会话运行时、凭据包装器与改动测试入口的严格 TypeScript 检查通过，临时配置已清理。`0050` 单独应用及 `0001`–`0050` 链式应用均生成原生完整树 `736beb5d843c36c7be2c504fdb437bd19d084bd4`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过，临时索引已清理。以上使用内存凭据存储、真实模型运行时与受控交互/同步屏障，不含真实 CLI/供应商模型、真实账号登录注销或跨后端端到端验收；共享资源与后台全集仍未核实，普通切换继续关闭。

pi 原生扩展压缩回调新增验证：八份直接相关定向测试共 138 项通过、无失败或跳过，其中新增 9 项；修正夹具的精确测试模型选择后，新增 9 项复测通过。先用新回归复现压缩结束事件仍登记而进入完成回调时任务已归零，再验证扩展/默认摘要、原生写入失败、同步/异步完成回调抛错、取消、准入拒绝、回调重叠及无回调选项的退出路径。关闭新准入后保持已接收任务，实际回调结束前不释放，拒绝准入时不借其他任务；原生压缩记录及后续文件内容经过核对。两份改动文件通过 Biome，限定会话、运行时、SDK 与新增测试入口的严格 TypeScript 检查通过，临时配置已清理。`0051` 单独应用及 `0001`–`0051` 链式应用均生成原生完整树 `fbde89b8fc0e4cead83ae2a2bcb9246e37094c3d`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过，临时索引已清理。以上使用真实会话/扩展运行时、受控模型流与临时原生 JSONL，不含真实 CLI/供应商模型或跨后端端到端验收；后台全集仍未核实，普通切换继续关闭。

pi 原生上下文专用自定义消息批次恢复新增验证：四份直接相关定向测试共 47 项通过、无失败或跳过，其中新增 6 项。先用两项回归复现首项或中间项追加失败后尚未尝试消息丢失，再验证原生追加失败、公共 `message_start`/`message_end` 回调抛错、重入入队顺序及连续失败；已完成项与失败项不重播，关闭准入后用原通知保存剩余项，未确认失败项仍保留占用，临时原生 JSONL 经普通 `SessionManager.open()` 重读核对。新增夹具在真实输入预检屏障内单独调用同步 flush 边界，并随后等待原受控模型运行退出；修正首条对话前自定义消息尚未落盘及关闭后冻结优先报已关闭的夹具假设，没有更改生产持久化或冻结语义。两份改动文件通过 Biome，限定会话、运行时、SDK 与新增测试入口的严格 TypeScript 检查通过，临时配置已清理。`0052` 单独应用及 `0001`–`0052` 链式应用均生成原生完整树 `2f822ab5791324c86845eda07ecb48f1c4757b2c`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过，临时索引已清理。以上不含真实 CLI/供应商模型、进程重启或跨后端端到端验收；后台全集仍未核实，普通切换继续关闭。

pi 原生首次运行启动失败新增验证：六份直接相关定向测试共 67 项通过、无失败或跳过，其中新增 7 项；新增测试在严格类型检查修正夹具的联合类型缩窄后再次 7 项通过。先用全部 7 项复现运行状态残留或已有空闲等待不结束，再验证原生自定义消息追加失败、公共 `message_start`/`message_end` 回调、启动通知回调、思考选择持久化、准备与其消息清理同时失败，以及关闭准入后的取消等待。测试通过公开 `prompt()` 和真实生产扩展运行时进入启动路径；失败后开放准入时再次显式输入，受控模型只执行恢复请求，普通 `SessionManager.open()` 重读临时 JSONL 核对未重放失败请求及已保存消息，未确认通知仍占用。两份改动文件通过 Biome，限定会话、运行时、SDK 与新增测试入口的严格 TypeScript 检查通过，临时配置已清理。`0053` 单独应用及 `0001`–`0053` 链式应用均生成原生完整树 `27d47fd5433b251b0b4ce404fa8ba352f8bc71e1`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过，临时索引与核查脚本已清理。以上不含真实 CLI/供应商模型、进程重启或跨后端端到端验收；后台全集仍未核实，普通切换继续关闭。

pi 原生 Bash 批次恢复新增验证：五份直接相关定向测试共 47 项通过、无失败或跳过，其中新增 6 项。修复前 5 项复现下一次输入重放已尝试项，关闭准入的控制用例通过；修复后验证首项/中途追加失败、已原生保存后抛错、追加中重入排队、连续失败及关闭后保留通知。测试通过生产 `before_agent_start` 屏障、公开 `recordBashResult()`/受控操作的 `executeBash()` 和后续 `prompt()` 进入真实队列及启动路径，普通 `SessionManager.open()` 重读临时 JSONL 确认各项只尝试一次、已保存结果不重复、未尝试后缀按顺序保存，失败请求未执行受控模型；未知追加仍保留通知。两份改动文件通过 Biome，限定会话、运行时、SDK 与新增测试入口的严格 TypeScript 检查通过。`0054` 单独应用及 `0001`–`0054` 链式应用均生成原生完整树 `fa229d39e7edfe29944c30440c1b711ce468b2cc`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过；临时配置、索引和核查脚本已清理。以上不含真实 shell/CLI/供应商模型、关闭后恢复调度、进程重启或跨后端端到端验收；后台全集未核实，普通切换继续关闭。

pi 原生已开始运行的最终清理失败新增验证：七份直接相关定向测试共 59 项通过、无失败或跳过，其中新增 8 项；修复前 7 项复现运行状态残留或已有空闲等待不结束，正常结束控制用例通过。验证自定义消息原生保存及公共消息回调失败、Bash 保存前后失败、公共 settled 监听器抛错和关闭准入后的取消等待；通过真实生产 `agent_end` 扩展、受控模型流和公开 `prompt()` 进入最终清理。后续显式输入及普通 `SessionManager.open()` 重读临时 JSONL 核对没有重放原请求或已保存项，未知通知与未尝试后缀仍保留，关闭后晚到输入被拒绝。异常捕获移至原有 `finally` 外，保留原错误优先级并通过 `noUnsafeFinally` 检查；最终代码重新通过 59 项测试、限定会话/运行时/SDK/新增测试入口的严格 TypeScript 检查及两份文件的 Biome 检查。`0055` 单独应用及 `0001`–`0055` 链式应用均生成原生完整树 `a468103fbe8d0adeff7991efb1e16a449dac2bd1`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过；临时配置、索引和核查脚本已清理。以上不含真实 shell/CLI/供应商模型、关闭后恢复调度、进程重启或跨后端端到端验收；后台全集未核实，普通切换继续关闭。

pi 原生手动压缩控制器归属新增验证：五份直接相关定向测试共 51 项通过、无失败或跳过，其中新增 6 项。修复前 4 项复现开始监听器抛错后压缩状态残留、成功结束监听器原错误被访问空控制器的异常替代，以及旧失败回调退出清掉新压缩控制器；另 2 项控制用例通过。修复后覆盖开放/关闭准入时的开始异常、成功/失败结束异常、重叠压缩的取消与空闲等待及正常完成；通过真实生产扩展绑定、公开 `compact()`、受控异步回调和普通 `SessionManager.open()` 重读临时 JSONL，核对没有重复保存或重复结束事件。夹具按原取消语义断言 `Compaction cancelled`，并验证开放准入时开始异常后的显式压缩可成功；最终 51 项全部通过。限定会话、运行时、SDK 与新增测试入口的严格 TypeScript 检查及两份文件的 Biome 检查通过。`0056` 单独应用及 `0001`–`0056` 链式应用均生成原生完整树 `53b9de9d66361eb9222fead016435a7521ed2bf9`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过；临时配置与独立索引已清理。以上不含自动压缩、真实 CLI/供应商模型、恢复调度或跨后端端到端验收；后台全集未核实，普通切换继续关闭。

pi 原生自动压缩成功通知异常新增验证：八份直接相关定向测试共 55 项通过、无失败或跳过，其中新增 9 项。修复前 6 项复现成功结束监听器的原错误被吞掉，正常阈值完成、溢出重试和取消的 3 项控制用例通过；先修正夹具对共享默认 usage 的修改，改为每条消息独立复制用量后再复现。修复后验证输入前/运行后阈值压缩和溢出恢复在开放/关闭准入时均保留原错误，只发一次结束事件、不调用失败扩展、不重复保存或继续发送；开放时后续显式输入可成功，关闭时晚到输入拒绝，原空闲等待结束、任务释放且未核实后台状态保留。测试使用公开 `prompt()`、真实生产扩展绑定、受控模型流和普通 `SessionManager.open()` 重读临时 JSONL；既有自动队列、零用量、取消、手动压缩及输入/最终清理回归通过。限定会话、运行时、SDK 与新增测试入口的严格 TypeScript 检查及两份文件的 Biome 检查通过。`0057` 单独应用及 `0001`–`0057` 链式应用均生成原生完整树 `d56c0c79473051b50dbfb6d704ab8e9e5cb2893f`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过；临时配置与独立索引已清理。以上不含真实 CLI/供应商模型、恢复调度或跨后端端到端验收；后台全集未核实，普通切换继续关闭。

pi 原生树导航取消边界新增验证：六份直接相关定向测试共 41 项通过、无失败或跳过，其中新增 9 项。首批新增 7 项在修复前有 5 项复现扩展或供应商迟到结果仍被原生安装，2 项正常导航控制用例通过；修复后再补充扩展未提供摘要时取消不发模型请求的开放/关闭准入覆盖。验证无摘要、扩展摘要和默认摘要、开放/关闭准入、取消等待、正常重试及迟到成功供应商结果；原回调实际退出前登记不释放，普通 `SessionManager.open()` 重读临时 JSONL 确认摘要/标签未追加、leaf 与上下文不变，正常导航仍保存原生结果。最初额外选中的真实模型树导航 E2E 因缺少 API 凭据跳过 10 项，未计入通过数；最终仅运行上述六份无外部模型的定向测试。限定会话、运行时、SDK 与新增测试入口的严格 TypeScript 检查及两份文件的 Biome 检查通过。`0058` 单独应用及 `0001`–`0058` 链式应用均生成原生完整树 `4fd1b1d71dedab0bbf6ded54c0ff18a76f3db3cf`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过；临时配置、独立索引与核查脚本已清理。以上不含真实 CLI/供应商模型、恢复调度或跨后端端到端验收；后台全集未核实，普通切换继续关闭。

pi 原生手动压缩取消后的后续工作新增验证：六份直接相关定向测试共 60 项通过、无失败或跳过，其中新增 8 项。修复前 4 项复现开始取消后仍进入准备扩展，或扩展返回后取消仍进入默认摘要鉴权；实际模型发送已被原鉴权层拒绝，未将此误报为额外模型请求。另 4 项覆盖已有的迟到扩展摘要拒绝、显式取消和正常保存。修复后验证开放/关闭准入、原任务与扩展登记持有到真实退出、空闲/取消等待结束，普通 `SessionManager.open()` 重读临时 JSONL 确认取消未写入且上下文不变；开放时开始取消后的显式压缩仍可成功。相邻回归促使保留原两种取消错误，既有扩展完成/错误回调、手动控制器归属、自动压缩和上下文工作测试通过。限定会话、运行时、SDK 与新增测试入口的严格 TypeScript 检查及两份文件的 Biome 检查通过。`0059` 单独应用及 `0001`–`0059` 链式应用均生成原生完整树 `cc8d594c31262393247b16dc03deabd88f952fcb`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过；临时配置、独立索引与核查脚本已清理。以上不含真实 CLI/供应商模型、恢复调度或跨后端端到端验收；后台全集未核实，普通切换继续关闭。

pi 原生会话导出工作新增验证：五份直接相关定向测试共 53 项通过、无失败或跳过，其中新增 8 项。修复前 8 项失败，复现导出读取时任务未登记、关闭准入后仍能导出；首轮夹具在异步结果前断言失败还留下两个未处理拒绝，改为先观察并等待导出结果，最终测试无未处理异步错误。修复后覆盖 HTML/JSONL 正常导出、读取中关闭后已接受导出完成、晚到导出在读取/写入前拒绝、读取原错误传播及后续显式导出恢复。使用真实导出器写入临时文件，源 JSONL 逐字保持，导出 JSONL 通过普通 `SessionManager.open()` 重读核对会话 ID 与上下文；HTML 验证真实产物，既有主题回退、JSONL 分享、上下文工作和工作内核回归通过。HTML 任务持有到 Promise 退出，JSONL 在同步返回前释放，未核实后台状态保留。限定会话、运行时、SDK 与新增测试入口的严格 TypeScript 检查及两份文件的 Biome 检查通过。`0060` 单独应用及 `0001`–`0060` 链式应用均生成原生完整树 `5505f5c3419c19ef1e9ebb7f3192708bbcf053ab`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过；临时配置、独立索引与核查脚本已清理。以上不含真实 CLI/供应商模型、恢复调度或跨后端端到端验收；后台全集未核实，普通切换继续关闭。

pi 原生模型刷新退出等待新增验证：四份直接相关定向测试共 52 项通过、无失败或跳过，其中新增 7 项。首批 5 项在旧实现上有 4 项复现无等待刷新或实际宿主退出过早结束，快照不等待后来刷新的控制用例通过。最终覆盖供应商注册、首配置读取的同步重入、并行刷新与原错误保持、后来刷新不延长快照、刷新期间才启动的真实凭据删除，以及普通销毁和失败替换后的销毁；通过真实运行时和受控配置/存储屏障进入生产路径，销毁 Promise 复用、工作许可实际退出及源 JSONL 逐字保持均核对。曾将刷新合入凭据等待并追加全局写快照，既有后来同供应商操作的快照回归揭示等待范围扩大，最终撤回该设计，保留原凭据 API，改为独立刷新等待及宿主顺序接线。最终代码通过限定模型运行时、会话运行时与新增测试入口的严格 TypeScript 检查及三份文件的 Biome 检查。`0061` 单独应用及 `0001`–`0061` 链式应用均生成原生完整树 `a4feafbc64df6e4b7519c033fdeb1d17f9736fd3`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过；临时配置与独立索引已清理。以上不含真实 CLI/供应商模型、底层供应商脱队工作的退出、共享所有者全集或跨后端端到端验收；后台全集未核实，普通切换继续关闭。

pi 原生运行时退出失败等待新增验证：五份直接相关定向测试共 62 项通过、无失败或跳过，其中新增 10 项。首批 6 项在旧实现上全部复现 teardown 失败后销毁提前结束，覆盖 abort、失效通知及会话销毁三个失败位置，以及普通销毁和失败替换后的销毁。修复后通过真实运行时、配置刷新与凭据删除屏障验证先刷新后凭据的等待顺序、销毁 Promise 复用、副作用不重试、工作许可实际释放、其他通知不被借用和源 JSONL 逐字保持；另 4 项覆盖等待阶段自身失败、首错对象及 `undefined` 拒绝的保持。限定运行时与新增测试入口的严格 TypeScript 检查及两份文件的 Biome 检查通过。`0062` 单独应用及 `0001`–`0062` 链式应用均生成原生完整树 `6d5728f81df4235028bbc863fbf8067859a7e062`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过；临时配置、独立索引与核查脚本已清理。以上不含真实 CLI/供应商模型、失败 teardown 后续销毁动作补偿、底层脱队工作、共享所有者全集或跨后端端到端验收；普通切换继续关闭。

pi 原生运行时退出设置队列新增验证：五份直接相关定向测试共 58 项通过、无失败或跳过，其中新增 8 项。首批 4 项使用真实设置写队列，在旧实现中复现退出返回时 100 次排队写入仅执行 3～4 次；修复后覆盖正常销毁、teardown 失败、替换失败后的销毁及存储报错，验证队列完成、错误记录、许可实际释放、销毁 Promise 复用和源 JSONL 逐字保持。另 4 项覆盖 flush 自身失败时的实际等待，以及更早 teardown/凭据错误和 `undefined` 拒绝的保持。限定运行时与新增测试入口的严格 TypeScript 检查及两份文件的 Biome 检查通过。`0063` 单独应用及 `0001`–`0063` 链式应用均生成原生完整树 `b2ad2a45efdd1f1027e66c28bcfca827632f9352`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过；临时配置、独立索引与核查脚本已清理。以上不含真实 CLI/供应商模型、任意后来写入、共享资源全集排空或跨后端实机验收。

pi 原生普通会话替换设置快照新增验证：五份直接相关定向测试共 58 项通过、无失败或跳过，其中新增 7 项。四种替换入口通过真实设置文件队列和重新创建的 `SettingsManager` 读取验证，旧实现均在 100 次排队写入中读到版本 `"1"` 而非最终 `"99"`；修复后 factory 读取到最终快照，源 JSONL 逐字保持。另三项通过受控 flush 屏障验证实际退出前继续许可仍持有、factory 未启动，以及成功、原错误和 `undefined` 拒绝的传播；factory 用明确探针错误停止，未将其视为候选完整安装验收。限定运行时与新增测试入口的严格 TypeScript 检查及两份文件的 Biome 检查通过。`0064` 单独应用及 `0001`–`0064` 链式应用均生成原生完整树 `2128f70cc602f1e72c451c94eed894660da4adb1`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过；临时配置、独立索引与核查脚本已清理。以上不含真实 CLI/供应商模型、替换 factory 与安装完整生命周期、后来新写入、共享资源全集或跨后端实机验收；普通切换继续关闭。

pi 原生新会话替换回调登记新增验证：五份直接相关定向测试共 48 项通过、无失败或跳过，其中新增 8 项。四种替换入口在旧实现上均复现新会话已安装、重新绑定回调尚未退出而继续许可为零；修复后覆盖回调等待期间关闭准入、实际退出前后计数为 1→0、旧生命周期不被借用、无关通知不被释放和源 JSONL 逐字保持。一项核对 setup、上下文刷新、重新绑定及 withSession 的原顺序和同一继续许可；三项分别在 setup、重新绑定和 withSession 异步失败时核对原错误传播、后续阶段不执行和仅释放自身工作。限定运行时与新增测试入口的严格 TypeScript 检查及两份文件的 Biome 检查通过。`0065` 单独应用及 `0001`–`0065` 链式应用均生成原生完整树 `fb9bf7cb353ac01045f63532cba1a14323518b5d`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过；临时配置、独立索引与核查脚本已清理。以上不含真实 CLI/供应商模型、新运行时 factory 创建阶段、并行替换调度、后台全集或跨后端实机验收；普通切换继续关闭。

pi 原生整次会话替换工作登记新增验证：六份直接相关定向测试共 58 项通过、无失败或跳过，其中新增 10 项。四种入口在真实受控 factory 等待期间保持原生命周期继续许可，关闭准入后到实际退出仍为 1，安装完成后归零，源 JSONL 逐字保持；三项分别核对 factory 的异步原错误、`undefined` 和同步抛错只释放自身、不重播且不借无关通知；另覆盖无效分叉前置失败、关闭后晚到拒绝，以及两个关闭前已接收的替换共享 teardown 时两个独立许可的 2→1→0。三份既有夹具按新增整次替换许可校准计数，并保留新生命周期回调许可的独立退出断言。限定运行时与四份变更测试入口的严格 TypeScript 检查及五份文件的 Biome 检查通过。`0066` 单独应用及 `0001`–`0066` 链式应用均生成原生完整树 `bd1304b1db3d6ddac0c260251d4bd136a5112cfa`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过；临时配置、独立索引与核查脚本已清理。以上不含真实 CLI/供应商模型、并发替换安装归属、候选清理、退出排空、后台全集或跨后端实机验收；普通切换继续关闭。

pi 原生并发替换候选归属新增验证：七份直接相关定向测试共 65 项通过、无失败或跳过，其中新增 7 项。四种入口在旧实现上均复现迟到候选直接完成并覆盖先安装会话；修复后通过真实运行时与双 factory 屏障验证，迟到候选先进入实际退出，清理等待期间原替换许可和候选退出许可仍持有，退出后只释放各自工作，胜者会话、服务、工作协调器和重新绑定保持不变，源及候选 JSONL 逐字保持。另两项验证候选设置等待失败时同时保留冲突及原错误或 `undefined`，一项验证迟到前置事件不能拆除新会话；既有并发登记夹具仅将第二次替换的预期更新为明确源冲突拒绝。限定运行时与两份变更测试入口的严格 TypeScript 检查及三份文件的 Biome 检查通过。`0067` 单独应用及 `0001`–`0067` 链式应用均生成原生完整树 `242814a4a801ce8fdc8096d424e23dee204d34c5`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过；临时配置、独立索引与核查脚本已清理。以上不含真实 CLI/供应商模型、候选清理失败后的资源补偿、回调与后续替换交错、进程整体退出排空、后台全集或跨后端实机验收；普通切换继续关闭。

pi 原生替换回调交错新增验证：六份直接相关定向测试共 55 项通过、无失败或跳过，其中新增 8 项。首批七项中，四种入口的迟到重新绑定及一项迟到 setup 在旧实现上复现旧流程错误成功；修复后验证后续阶段停止，胜者会话、服务、工作协调器及原生记录保持不变，旧与新生命周期各自工作在实际退出后归零。另覆盖 withSession 内重入替换成功而外层明确拒绝，以及原错误和 `undefined` 拒绝的保持；既有仍属当前会话的关闭后回调控制用例继续通过。限定运行时与新增测试入口的严格 TypeScript 检查及两份文件的 Biome 检查通过。`0068` 单独应用及 `0001`–`0068` 链式应用均生成原生完整树 `3b51d67cb6360f13bcfca687552d76c49bbf5b0a`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过；临时配置、独立索引与核查脚本已清理。以上不含真实 CLI/供应商模型、回调内任意旧对象操作或副作用回滚、候选清理失败后的资源补偿、进程整体退出排空、后台全集或跨后端实机验收；普通切换继续关闭。

pi 原生替换前置事件归属新增验证：七份直接相关定向测试共 62 项通过、无失败或跳过，其中新增 7 项。四种入口在旧实现上均复现前置事件迟到返回后仍读取或创建目标，分叉及外部导入另通过目录快照复现各多出一份真实 JSONL；修复后目标操作不执行，胜者会话、服务、工作协调器、退出次数及源/外部 JSONL 逐字保持，原生命周期工作仅在实际退出后归零。另覆盖两种迟到取消仍返回取消，以及源会话保持当前时正常复制并加载外部导入。限定运行时与新增测试入口的严格 TypeScript 检查及两份文件的 Biome 检查通过；严格检查发现的夹具消息联合类型问题以 user/assistant 角色判别修正后，新增 7 项复测通过。`0069` 单独应用及 `0001`–`0069` 链式应用均生成原生完整树 `38cb29042b6ae3b382e248ce856047d79f5480ee`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过；自有临时配置、独立索引与核查脚本已清理。以上不含真实 CLI/供应商模型、扩展内部副作用回滚、候选清理失败后的资源补偿、进程整体退出排空、后台全集或跨后端实机验收；普通切换继续关闭。

pi 原生宿主失效清理新增验证：六份直接相关定向测试共 53 项通过、无失败或跳过，其中新增 6 项。旧实现六项均复现宿主回调失败后原扩展上下文仍有效；修复后覆盖普通退出及替换失败后退出、原错误或 `undefined`、两步均抛错时保留首错，并通过真实扩展上下文失效核对原生清理确实执行。设置等待屏障退出前原 promise 未完成，普通继续许可保持至实际退出，失败替换不新借许可，无关通知及源 JSONL 保持不变；重复 dispose 返回同一 promise，不重播清理。既有退出失败夹具仅校准宿主回调失败后原生 dispose 仍执行的次数。限定运行时与两份变更测试入口的严格 TypeScript 检查及三份文件的 Biome 检查通过。`0070` 单独应用及 `0001`–`0070` 链式应用均生成原生完整树 `805cf58ce8d7586dd5e94071ff43dbeeec1a7446`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过；自有临时配置、独立索引与核查脚本已清理。以上不含真实 CLI/供应商模型、此前 abort 或关闭事件失败的后续清理、原生 dispose 自身失败后的资源补偿、进程整体退出排空、后台全集或跨后端实机验收；普通切换继续关闭。

pi 原生会话销毁取消异常隔离新增验证：六份直接相关定向测试共 59 项通过、无失败或跳过，其中新增 9 项。旧实现复现 7 项失败：前四种取消异常会跳过后续项，多项异常场景不再调用剩余取消，真实压缩及树摘要在前一项失败后未收到取消信号；另两项正常及末项失败控制用例原先已通过。修复后核对五项取消顺序、多个异常及 `undefined`、真实扩展上下文失效、关闭后压缩与树处理器的工作保持至实际退出、迟到结果不安装、无关通知及源 JSONL 不变。限定会话、运行时、SDK 与新增测试入口的严格 TypeScript 检查及两份文件的 Biome 检查通过。`0071` 单独应用及 `0001`–`0071` 链式应用均生成原生完整树 `0481b0f73f08d0965e9a01f9180b954c5810f244`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过；自有临时配置、独立索引与核查脚本已清理。以上不含真实 CLI/供应商模型、宿主更早阶段失败的后续清理、其他销毁步骤失败的资源补偿、进程整体退出排空、后台全集或跨后端实机验收；普通切换继续关闭。

pi 原生公开取消退出等待新增验证：六份直接相关定向测试共 64 项通过、无失败或跳过，其中新增 11 项。旧实现 9 项失败、2 项控制通过，复现前一取消抛错后跳过剩余取消与空闲等待，以及真实压缩、树摘要和宿主退出未发出后续取消信号；修复后核对逐项调用顺序、首错与 `undefined`、空闲等待自身失败、真实处理器屏障退出前 promise 未完成、各自许可实际退出后归零、迟到结果不安装及源 JSONL/leaf/无关通知保持。限定会话、运行时、SDK 与新增测试入口的严格 TypeScript 检查及两份文件的 Biome 检查通过；严格检查发现的夹具目录引用改为使用创建时捕获的 cwd 后，新增 11 项复测通过。`0072` 单独应用及 `0001`–`0072` 链式应用均生成原生完整树 `e2f2f17bc0feeafccae1fc319b363afec1a13419`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过；自有临时配置、独立索引与核查脚本已清理。以上不含真实 CLI/供应商模型、isIdle 以外后台工作的退出证明、取消未生效任务的强制退出、宿主收到 abort 错误后的关闭/清理补偿、后台全集或跨后端实机验收；普通切换继续关闭。

pi 原生关闭派发失败清理新增验证：六份直接相关定向测试共 57 项通过、无失败或跳过，其中新增 8 项。旧实现 6 项失败、2 项控制通过，复现关闭处理器错误上报再次抛错后原扩展上下文仍有效；修复后覆盖普通退出及替换失败后的退出、原错误或 `undefined`、关闭派发与两步清理均失败时保留首错、已处理的处理器错误维持成功，以及更早 abort 失败不继续派发或清理。真实处理器屏障退出前不提前清理，原工作许可持有至实际退出，重复 dispose 返回同一 promise，不重播事件或清理；源 JSONL 与无关通知保持。限定运行时、会话、SDK 与新增测试入口的严格 TypeScript 检查及两份文件的 Biome 检查通过；四处夹具扩展工厂修正为不返回 pi.on 的退订函数后，新增 8 项复测通过。`0073` 单独应用及 `0001`–`0073` 链式应用均生成原生完整树 `52d14f10e75849d38613c9414a3571fa1c3bc2c1`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过；自有临时配置、独立索引与核查脚本已清理。以上不含真实 CLI/供应商模型、宿主收到 abort 错误后的关闭/清理补偿、原生 dispose 自身失败后的全部资源补偿、整体退出排空、后台全集或跨后端实机验收；普通切换继续关闭。

pi 原生销毁清理失败隔离新增验证：六份直接相关定向测试共 66 项通过、无失败或跳过，其中新增 10 项。旧实现 8 项失败、2 项控制通过，复现设置退订、扩展失效、Agent 退订或缓存取消抛错后跳过后续清理，以及多个错误与宿主退出路径的同类问题；修复后核对真实订阅退订、扩展上下文失效、缓存回调清空和取消、真实注册的供应商会话资源钩子执行顺序、首错或 `undefined`、末端资源 AggregateError 沿原通道保留。宿主设置屏障退出前原 promise 保持等待，继续许可保持至实际退出，无关通知及源 JSONL 不变，重复宿主 dispose 返回同一 promise。限定会话、运行时、SDK 与新增测试入口的严格 TypeScript 检查及两份文件的 Biome 检查通过。`0074` 单独应用及 `0001`–`0074` 链式应用均生成原生完整树 `12ec87e00f3ba31d6dd58725c3398897fec71414`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过；自有临时配置、独立索引与核查脚本已清理。以上不含真实 CLI/供应商模型、抛错清理步骤内部的完整释放证明、宿主更早 abort 失败后的补偿、进程整体退出排空、后台全集或跨后端实机验收；普通切换继续关闭。

pi 原生替换上下文发送生命周期新增验证：八份直接相关定向测试共 136 项通过、无失败或跳过，其中新增 8 项。旧实现 4 项失败、4 项控制通过，复现正常重载及资源重载失败后，同一会话与协调器仍开放时，旧上下文取出的两种发送函数仍成功；修复后核对它们在会话方法调用前拒绝、无输入派发、原生 JSONL 逐字不变及任务计数不增加。新上下文的自定义消息通过普通 SessionManager.open 核对真实保存，用户输入由真实 input 处理器接收；重载前接受的发送在处理器屏障退出前保持原任务，退出后归零，原发送错误原样传播。相关测试包括既有 #2860 新建、分叉及恢复的 withSession 发送回归。限定会话、ExtensionRunner 与新增测试入口的严格 TypeScript 检查及三份文件的 Biome 检查通过。`0075` 单独应用及 `0001`–`0075` 链式应用均生成原生完整树 `14eb13ba5985c604e34037ed4ad504a5d48ed669`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过；自有临时配置、独立索引与核查脚本已清理。以上不含真实 CLI/供应商模型、其他旧对象回调副作用的完整审计、整体退出排空、后台全集或跨后端实机验收；普通切换继续关闭。

pi 原生旧 UI 弹窗入口新增验证：七份直接相关定向测试共 171 项通过、无失败或跳过，其中新增 11 项。旧实现 6 项失败、5 项控制通过，复现保存的五种弹窗方法在重载后继续调用，以及已有弹窗期间迟到调用仍被接受；修复后同时覆盖正常重载与资源重载失败、同一协调器仍开放、旧方法在宿主调用及事件派发前拒绝且不新增任务、原生 JSONL 逐字不变。新实例五种弹窗返回值及生命周期事件正常；已接受弹窗及旧结束处理器在屏障退出前保留各自任务，退出后仅释放自身，无关通知保持。限定会话、ExtensionRunner 与两份变更测试入口的严格 TypeScript 检查及三份文件的 Biome 检查通过；新夹具的辅助函数重命名以消除测试 hook 误判后，新增 11 项复测通过。`0076` 单独应用及 `0001`–`0076` 链式应用均生成原生完整树 `57224a6aad7bc4960786db41829ec7f35086879d`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过；自有临时配置、独立索引与核查脚本已清理。以上不含真实 CLI/供应商模型、同步 UI 方法、终端监听器及组件内部回调的完整生命周期审计、整体退出排空、后台全集或跨后端实机验收；普通切换继续关闭。

pi 原生旧同步 UI 入口新增验证：六份直接相关定向测试共 166 项通过、无失败或跳过，其中新增 47 项。旧实现 23 项失败、24 项控制通过，复现 22 个同步方法和取出的组件 widget 方法在实例失效后继续调用；修复后每种方法同时覆盖正常重载与资源重载失败、同一协调器仍开放、在宿主调用前拒绝、原生 JSONL 逐字不变及工作计数不增加。新实例逐方法核对参数、调用接收者和返回值；文本与组件 widget 重载、已接受终端监听的退订函数，以及同步宿主错误或 `undefined` 保持。两处空对象伪装 UI 的既有夹具改用真实完整 UI；限定会话、ExtensionRunner 与新增测试入口的严格 TypeScript 检查及三份文件的 Biome 检查通过，新增夹具将 widget mock 显式声明为兼容两种重载的参数后，47 项复测通过。`0077` 单独应用及 `0001`–`0077` 链式应用均生成原生完整树 `4cf8d38ad6235d71574846abef5334f706c8192a`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过；自有临时配置、独立索引与核查脚本已清理。以上不含真实 CLI/供应商模型、已注册监听器和组件内部回调的登记或退出证明、整体退出排空、后台全集或跨后端实机验收；普通切换继续关闭。

pi 原生终端输入监听回调新增验证：六份直接相关定向测试共 171 项通过、无失败或跳过，其中新增 10 项；旧实现新增 10 项均失败，复现旧回调在实例失效后继续消费或改写输入、有效回调没有实际任务登记，以及关闭准入后仍执行。修复后覆盖正常重载、资源重载失败、销毁、正常消费/改写/无结果、同步错误或 `undefined`、关闭准入不借无关通知，以及回调中同步重入失效/关闭后原执行仍持有许可至返回；原生 JSONL 逐字不变，退订函数、宿主和监听器接收者及结果保持。既有同步 UI 夹具仅将终端注册参数预期改为包装后的函数；限定会话、ExtensionRunner 与两份变更测试入口的严格 TypeScript 检查及三份文件的 Biome 检查通过。`0078` 单独应用及 `0001`–`0078` 链式应用均生成原生完整树 `c24a638fbd80d904170bda2898e5d4d1c61c871d`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过；自有临时配置、独立索引与核查脚本清理。该验证通过受控宿主捕获真实注册回调，不是终端、CLI 或供应商实机验证，不代表组件内部回调审计、整体退出排空或后台全集归零。

pi 原生自动补全工厂回调新增验证：七份直接相关定向测试共 179 项通过、无失败或跳过，其中新增 8 项；旧实现新增 6 项失败、2 项控制通过，复现实例失效后旧工厂仍替换 provider、有效工厂没有实际任务登记，以及关闭准入后仍执行。修复后覆盖正常重载、资源重载失败、销毁、每次同步调用、宿主与工厂接收者、输入及结果对象身份、原错误或 `undefined`、关闭准入不借无关通知，以及已接受工厂中同步重入失效/关闭后原执行仍持有许可至返回；原生 JSONL 逐字不变。既有同步 UI 夹具仅将自动补全注册参数预期改为包装后的函数；限定会话、ExtensionRunner 与两份变更测试入口的严格 TypeScript 检查及三份文件的 Biome 检查通过。`0079` 单独应用及 `0001`–`0079` 链式应用均生成原生完整树 `c1e9768137c296a53941c35dbd8083d946b5835f`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过；自有临时配置、独立索引与核查脚本清理。该验证通过受控宿主执行真实注册工厂，不包含已返回 provider 内部方法、其他组件内部回调、终端/CLI/供应商实机、后台全集或整体跨后端切换验收。

pi 原生自动补全 provider 方法新增验证：八份直接相关定向测试共 191 项通过、无失败或跳过，其中新增 12 项；首批 8 项在旧实现均失败，复现失效后的旧 provider 方法仍执行、有效调用无任务登记及关闭准入后仍执行。修复后覆盖普通重载、资源重载失败与销毁后的三方法隔离、分离调用、取消或重载后已接受请求仍登记至真实退出、接收者与参数及结果、同步/异步原错误或 `undefined`、关闭准入不借无关通知、重叠请求分别退出、稳定包装与当前 provider 透传、可选方法缺失、原触发字符数组及冻结原对象不被修改；原生 JSONL 保持不变。既有工厂夹具仅迁移新 provider 的返回身份预期并保留同步工厂与重入失效覆盖。限定会话、ExtensionRunner 与两份变更测试入口的严格 TypeScript 检查及三份文件的 Biome 检查通过。`0080` 单独应用及 `0001`–`0080` 链式应用均生成原生完整树 `59da22ff62e440822849671fa37bf3f243ea0e5a`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树最新补丁逆向检查通过；自有临时配置、独立索引与核查脚本清理。验证通过受控宿主执行真实注册工厂与补全方法，不包含终端/CLI/供应商实机、其他组件内部回调、后台全集或整体跨后端切换验收。

pi 原生自动补全触发字符属性读取新增验证：八份直接相关定向测试共 199 项通过、无失败或跳过，其中新增 8 项；旧实现新增 8 项均失败、原有 12 项 provider 测试通过，复现失效实例仍执行 getter、有效读取没有实际任务登记及关闭准入后仍读取属性。修复后覆盖普通重载、资源重载失败、销毁、每次同步读取及动态数组身份和缺失值、原接收者、原错误或 `undefined`、关闭准入不借无关通知，以及已接受 getter 内同步重入失效/关闭后仍持有许可至实际返回；原生 JSONL 逐字不变。限定会话、ExtensionRunner 与变更测试入口的严格 TypeScript 检查及两份文件的 Biome 检查通过。`0081` 单独应用及 `0001`–`0081` 链式应用均生成原生完整树 `56b8b226c976af54d6a556626b1fca4975198283`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，最新补丁工作树逆向检查通过；自有临时配置与独立索引清理。该验证使用真实会话及受控宿主保存的 provider，不包含其他组件内部回调、CLI/终端/供应商实机、后台全集或整体跨后端切换验收。

pi 原生 footer/header 组件工厂新增验证：九份直接相关定向测试共 217 项通过、无失败或跳过，其中新增 18 项；旧实现 16 项失败、2 项恢复内置组件的控制项通过，复现保存工厂在实例失效后仍执行、有效工厂缺少实际任务登记及关闭准入后仍可执行。修复后两类工厂各覆盖普通重载、资源重载失败、销毁、每次同步执行的任务生命周期、宿主与工厂接收者、逐参数身份、冻结组件返回值与原错误（含 `undefined`）、关闭准入不借其他通知、已接受执行内同步失效/关闭后持有许可至返回、不重放及 `undefined` 恢复；原 JSONL 逐字不变。旧同步 UI 测试仅将两类工厂的透传身份断言迁移为已绑定函数，其他同步入口保持原断言。限定会话、ExtensionRunner 与变更测试入口的严格 TypeScript 检查及三份文件的 Biome 检查通过。`0082` 单独应用与 `0001`–`0082` 链式应用均生成原生完整树 `fe3e55e3abd1066f9490d3d5c0cd3faaf618d9d1`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，最新补丁工作树逆向检查通过；自有临时配置和独立索引清理。本次使用真实会话及受控宿主保留工厂，无模型请求或终端启动，不包含返回组件后续方法、CLI/终端/供应商实机或整体跨后端切换验收。

pi 原生 widget 组件工厂新增验证：九份直接相关定向测试共 228 项通过、无失败或跳过，其中新增 11 项；首批新增 9 项在旧实现下 8 项失败、1 项清除控制通过，原有 18 项通过，复现旧 widget 工厂在实例失效后仍执行、有效执行没有任务登记及关闭准入后仍执行。修复后复用组件工厂回归覆盖重载、资源重载失败、销毁、实际同步执行、接收者与逐参数身份、冻结组件身份、原错误或 `undefined`、关闭准入不借通知和已接受执行内同步失效/关闭；另验证字符串数组、清除重载、准确参数个数与宿主原错误，以及宿主立即调用工厂时的实际任务生命周期。旧同步 UI 仅迁移 widget 工厂注册参数的身份预期。限定会话、ExtensionRunner 与变更测试入口的严格 TypeScript 检查及三份文件的 Biome 检查通过；测试 mock 的重载类型修正后，组件工厂 29 项复测通过。`0083` 单独应用与 `0001`–`0083` 链式应用均生成原生完整树 `84e8fb446fbedc73cd9f4dacbd176b62a6219ef5`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，最新补丁工作树逆向检查通过；自有临时配置、独立索引和核查脚本清理。本次使用真实会话及受控宿主，无模型请求或终端启动，不包含返回组件后续方法、CLI/终端/供应商实机或整体跨后端切换验收。

pi 原生编辑器工厂新增验证：十份直接相关定向测试共 238 项通过、无失败或跳过，其中新增 10 项；旧实现下新增 9 项失败、1 项恢复控制通过，复现保存工厂在原实例失效后仍执行、实际执行没有任务登记及关闭准入后仍执行。修复后覆盖普通重载、资源重载失败、销毁、宿主立即执行与保存后经 getter 取回执行、宿主及工厂接收者与参数身份、冻结编辑器身份、原错误或 `undefined`、关闭准入不借通知、已接受执行内同步失效/关闭与恢复入口。限定会话、ExtensionRunner 与新增测试入口的严格 TypeScript 检查及两份文件的 Biome 检查通过。`0084` 单独应用与 `0001`–`0084` 链式应用均生成原生完整树 `0faf58c65d988ebd674182f8f5816d2cbf4c70c6`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，最新补丁工作树逆向检查通过；自有临时配置、独立索引和核查脚本清理。本次使用真实会话与受控宿主，无模型请求或终端启动，不包含返回编辑器后续方法、custom 工厂、CLI/终端/供应商实机或整体跨后端切换验收。

pi 原生 custom 工厂新增验证：十一份直接相关定向测试共 249 项通过、无失败或跳过，其中新增 11 项；新增项在旧实现均失败，复现保留工厂在实例失效后仍执行、实际同步或异步执行没有登记，以及关闭准入后仍执行。修复后覆盖重载、资源重载失败、销毁、保存后逐次调用、接收者及四个参数与 options 身份、冻结组件、同步/异步原错误或 `undefined`、关闭准入不借通知、并行工厂分别退出，以及受控宿主立即调用异步工厂、done 提前结束外层提示后工厂跨失效/关闭仍持有许可至 Promise 退出；原生 JSONL 保持不变。限定会话、ExtensionRunner 与新增测试入口的严格 TypeScript 检查和两份文件的 Biome 检查通过。`0085` 单独应用及 `0001`–`0085` 链式应用均生成原生完整树 `8e21793792c224ccee190e273c21f018a54c3741`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，最新补丁工作树逆向检查通过；自有临时配置与独立索引清理。验证使用真实会话和受控宿主，不含模型请求、终端启动、返回组件后续方法、overlay 其他回调、CLI/供应商实机或整体跨后端切换验收。

pi 原生 custom onHandle 回调新增验证：十二份直接相关定向测试共 262 项通过、无失败或跳过，其中新增 13 项；首批 8 项在旧实现全部失败，复现保存回调失效后仍执行、实际执行未登记及关闭准入后仍执行。修复后覆盖重载、资源重载失败、销毁、逐次同步执行、接收者和 handle 身份、冻结 options 与静态嵌套对象透传、同步/异步原错误或 `undefined`、关闭准入不借通知、重入失效及关闭、提示结束后异步回调跨重载至实际退出，以及受控宿主立即调用时回调与提示分别登记；原生 JSONL 保持不变。限定会话、ExtensionRunner 与新增测试入口的严格 TypeScript 检查和两份文件的 Biome 检查通过，删除未使用夹具后新增 13 项再次通过。`0086` 单独应用及 `0001`–`0086` 链式应用均生成原生完整树 `768e6538aeeb86654f956efb3ac8023ce3603d22`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，最新补丁工作树逆向检查通过；自有临时配置与独立索引已清理。验证使用真实会话与受控宿主，不含模型请求、终端启动、handle 方法及 overlayOptions 后续执行、CLI/供应商实机或整体跨后端切换验收。

pi 原生 custom 动态 overlayOptions 新增验证：十三份直接相关定向测试共 272 项通过、无失败或跳过，其中新增 10 项在旧实现全部失败，复现保存定位函数失效后仍执行、实际执行未登记及关闭准入后仍执行。覆盖重载、资源重载失败、销毁、逐次同步执行及动态结果、接收者与返回对象身份、冻结原 options、同步原错误或 `undefined`、关闭准入不借通知、重入失效及关闭、受控宿主立即调用时定位与提示分别登记、原有 onHandle 绑定，以及无 onHandle 的动态配置和静态/缺省 options 透传；原生 JSONL 保持不变。限定会话、ExtensionRunner 与新增测试入口的严格 TypeScript 检查和两份文件的 Biome 检查通过。`0087` 单独应用及 `0001`–`0087` 链式应用均生成原生完整树 `1ff168294093170377cda6990d908379c95bfbb1`，逆向链还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，最新补丁工作树逆向检查通过；自有临时索引和类型检查配置已清理。这些验证使用真实会话内核与受控宿主，不属于 CLI、终端或供应商实机验收，也不证明静态配置 getter、返回对象后续方法或全部后台工作已覆盖。

第 127 单元补充验证：原生十四份定向测试共 **288 项通过、0 跳过、0 失败**。新增 16 项覆盖静态及动态 OverlayOptions 的 visible 保存回调：重载/重载失败/销毁后返回 false 且不执行原回调、逐次实际工作登记、接收者/宽高参数/布尔结果/冻结原配置、同步 Error 与 `undefined` 原错误、关闭后新调用不借其他通知、已接收回调跨重入失效与关闭至实际返回，以及原生 JSONL 不变。旧实现下新增 16 项全部失败。限定 strict 类型检查、两份改动文件的 Biome 无写入检查及差异检查通过；`0088` 单独应用与 `0001`–`0088` 顺序应用均复现原生提交完整 tree，逆序全部撤回还原官方 tree，当前源码逆向应用检查通过。测试使用真实 AgentSession、内存凭据及受控宿主，不调用模型；未进行 CLI、真实终端或供应商实机验收，不能视为整体跨后端切换验收。

第 128 单元补充验证：原生十五份直接相关定向测试共 **302 项通过、0 跳过、0 失败**，新增 14 项 footer 分支回归，首批 10 项在旧实现全部失败。覆盖重载/重载失败/销毁后忽略通知、关闭准入拒绝新通知及订阅且不借其他工作、逐次同步登记与接收者、只读 provider 的原接收者和结果、重复回调去重、同步/异步 Error 和 `undefined`、异步回调跨重载/关闭持有至实际退出、同步重入失效/关闭、宿主订阅时立即通知分别登记、订阅原错误与关闭后退订清理；原生 JSONL 不变。限定 AgentSession、ExtensionRunner 和两份测试入口的严格 TypeScript 检查、三份改动文件的 Biome 无写入检查及差异检查通过。`0089` 单独应用与 `0001`–`0089` 顺序应用均复现完整原生 tree `7fc090a3041052b9506cdfbc2dd2575ce7d929b5`，逆序全部撤回还原官方 tree `2e6c7425587fe76294f51d18db4baa7a5270fd24`，当前源码逆向应用检查通过；自有临时配置及独立索引已清理。测试使用真实 AgentSession、内存凭据及受控宿主，不请求模型或启动终端；不包含返回组件后续方法、provider 三个只读方法的生命周期登记、CLI/供应商实机或整体跨后端切换验收。

第 129 单元补充验证：原生十六份直接相关定向测试共 **311 项通过、0 跳过、0 失败**，新增 9 项消息渲染器回归。覆盖重载/重载失败/销毁后忽略保存渲染器及普通组件原文回退、逐次同步登记、稳定包装与缺省查找、接收者/参数/冻结组件身份、同步 Error 与 `undefined`、关闭准入不借通知、同步重入失效及关闭、真实 CustomMessageComponent 构造/展开/失效重建与 `undefined` 回退，原生 JSONL 不变。首轮修正主题初始化夹具后，旧实现 8 项失败、1 项控制通过；最终回退用例改为组件外断言实际工作计数，避免内部断言被组件既有错误回退吞掉。限定 AgentSession、ExtensionRunner 与新增测试入口的严格 TypeScript 检查、两份改动文件的 Biome 无写入检查及差异检查通过。`0090` 单独应用与 `0001`–`0090` 顺序应用均复现完整原生 tree `2d50e84f347cc82ce3e0f33b9e1567106aba2f2d`，逆序全部撤回还原官方 tree `2e6c7425587fe76294f51d18db4baa7a5270fd24`，当前源码逆向应用检查通过；自有临时配置及独立索引已清理。测试使用真实 AgentSession、普通消息组件与内存凭据，不请求模型或启动终端；不包含返回组件后续方法、CLI/供应商实机或整体跨后端切换验收。

第 130 单元补充验证：原生十六份直接相关定向测试共 **335 项通过、0 跳过、0 失败**，新增 24 项 footer 只读方法回归，旧实现全部失败、既有 14 项 footer 测试仍通过。三个方法均覆盖重载/重载失败/销毁后的副作用前拒绝、逐次同步读取登记、原接收者及结果身份、同步 Error 与 `undefined`、关闭准入不借通知、已接收读取跨同步重入失效及关闭完成与晚到调用不重播；原生 JSONL 不变。限定 AgentSession、ExtensionRunner 与改动测试入口的严格 TypeScript 检查、两份改动文件的 Biome 无写入检查及差异检查通过。`0091` 单独应用与 `0001`–`0091` 顺序应用均复现完整原生 tree `a1a764580fa9a5b1049cc205c75ac3ab6f10d991`，逆序全部撤回还原官方 tree `2e6c7425587fe76294f51d18db4baa7a5270fd24`，当前源码逆向应用检查通过；自有临时配置及独立索引已清理。测试使用真实 AgentSession、内存凭据和受控宿主，不请求模型或启动终端；不包含返回组件后续方法、其他 getter、CLI/供应商实机或整体跨后端切换验收。

第 131 单元补充验证：原生十七份直接相关定向测试共 **344 项通过、0 跳过、0 失败**，新增 9 项条目渲染器回归，旧实现全部失败。覆盖重载/重载失败/销毁后忽略保存渲染器及真实普通条目组件空内容、逐次同步登记、稳定包装与缺省查找、接收者/参数/冻结组件身份、同步 Error 与 `undefined`、关闭准入不借通知及普通组件错误框、同步重入失效与关闭，以及真实 CustomEntryComponent 构造/展开/输出间距变化/失效重建的四次实际登记；原生 JSONL 不变。限定 AgentSession、ExtensionRunner 与新增测试入口的严格 TypeScript 检查、两份改动文件的 Biome 无写入检查及差异检查通过。`0092` 单独应用与 `0001`–`0092` 顺序应用均复现完整原生 tree `77276ff42d87dddf35c522a0ab29f06f5cc2bf13`，逆序全部撤回还原官方 tree `2e6c7425587fe76294f51d18db4baa7a5270fd24`，当前源码逆向应用检查通过；自有临时配置及独立索引已清理。测试使用真实 AgentSession、普通条目组件与内存凭据，不请求模型或启动终端；不包含返回组件后续方法、其他 getter、CLI/供应商实机或整体跨后端切换验收。

第 132 单元补充验证：原生五份直接相关定向测试共 **111 项通过、0 跳过、0 失败**，新增 10 项 Markdown 转换器回归，旧实现 9 项失败、1 项排除消息类型控制通过。覆盖重载/重载失败/销毁后保存转换器忽略及真实转换链原文回退、逐次同步登记、原上下文身份与裸函数接收者、默认消息类型筛选、同步 Error 与 `undefined`、关闭准入不借通知、排除类型关闭后仍透传、已接收转换跨同步重入失效/关闭，以及真实 `createMarkdownTransform` 的加载顺序、流式状态/宽度/消息标识/时间戳和中间转换失败后的后续执行；原生 JSONL 不变。限定 AgentSession、ExtensionRunner 与新增测试入口的严格 TypeScript 检查、两份改动文件的 Biome 无写入检查及差异检查通过。`0093` 单独应用与 `0001`–`0093` 顺序应用均复现完整原生 tree `261de5fda5effc5e865e8e5c7f7f2ec5d7638aea`，逆序全部撤回还原官方 tree `2e6c7425587fe76294f51d18db4baa7a5270fd24`，当前源码逆向应用检查通过；自有临时配置及独立索引已清理。这些验证使用真实会话与普通 Markdown 转换链、内存模型运行时和受控扩展，不是 CLI、供应商或真实终端实机验收，也不证明组件后续方法、其他 getter、后台全集或完整跨后端切换已完成。

第 133 单元补充验证：原生八份直接相关定向测试共 **132 项通过、0 跳过、0 失败**，新增 11 项工具渲染解析回归，旧实现 10 项失败、1 项无解析器控制通过。覆盖重载/重载失败/销毁后只走默认路径、完整同步链逐次登记、原数组接收者、覆盖/回退顺序与重复 `next`、原结果身份及 Error/`undefined`、关闭准入不借通知、已接收链跨同步关闭继续、链内失效后跳过旧下游、默认路径失败释放，以及无解析器关闭后直接回退；原生 JSONL 不变。现有 MCP 工具与 HTML 导出回归亦通过。限定 AgentSession、ExtensionRunner 与新增测试入口的严格 TypeScript 检查、两份改动文件的 Biome 无写入检查及差异检查通过。`0094` 单独应用与 `0001`–`0094` 顺序应用均复现完整原生 tree `5e57c5019680369d2af9ed228a4e6733d29ed366`，逆序全部撤回还原官方 tree `2e6c7425587fe76294f51d18db4baa7a5270fd24`，当前工作树逆向检查通过；临时核查索引与限定配置已清理。以上使用受控扩展及临时原生会话，不含真实终端、供应商请求、原 CLI 或完整跨后端切换实机验收，亦不覆盖保存后延迟调用的 `next` 或返回渲染函数的后续执行。

第 134 单元补充验证：原生八份直接相关定向测试共 **143 项通过、0 跳过、0 失败**，新增 11 项保存 next 回归；旧实现 8 项失败、3 项失效默认路径控制通过，既有 11 项解析测试仍通过。覆盖链外逐次登记及重复下游调用、关闭准入拒绝且不借通知、重载/重载失败/销毁后仅默认回退、Error/`undefined` 失败后释放与标记复位、已接受保存调用内关闭后的完整链收尾、调用内失效跳过旧下游、不同解析的任务计数 `1 → 2 → 1`，以及原解析器抛错后保存调用的独立登记；原生 JSONL 不变。现有 MCP 工具与 HTML 导出回归亦通过。限定 AgentSession、ExtensionRunner 与改动测试入口的严格 TypeScript 检查、两份改动文件的 Biome 无写入检查及差异检查通过。`0095` 单独应用与 `0001`–`0095` 顺序应用均复现完整原生 tree `37c9f1547188b12d58f3ef64aa1f335ceb45c93b`，逆序全部撤回还原官方 tree `2e6c7425587fe76294f51d18db4baa7a5270fd24`，当前工作树逆向检查通过；临时核查索引与限定配置已清理。以上使用受控扩展及临时原生会话，不含真实终端、供应商请求、原 CLI 或完整跨后端切换实机验收，亦不覆盖返回渲染函数的后续执行或后台全集。

第 135 单元补充验证：原生九份直接相关定向测试共 **164 项通过、0 跳过、0 失败**，新增 21 项返回工具渲染函数回归；首批 18 项在旧实现中 17 项失败、1 项默认身份控制通过。覆盖 renderCall/renderResult 在重载、重载失败和销毁后的拒绝及真实普通工具组件的原文回退、逐次同步登记与接收者/参数/冻结组件身份、Error/`undefined` 释放、关闭后不借通知、已接受同步重入收尾、动态方法替换和删除、保存 next 返回后的独立渲染登记，以及展开下游绑定方法只登记一次。原生 JSONL 不变，默认工具渲染与 HTML 导出回归通过。限定 AgentSession、ExtensionRunner 与两份改动测试入口的严格 TypeScript 检查、三份改动文件的 Biome 无写入检查及差异检查通过；严格检查发现的类型入口引用已改为直接类型模块导入。`0096` 单独应用与 `0001`–`0096` 顺序应用均复现完整原生 tree `60405eb8a2b0d170d19fb6137d6a46eb87167baf`，逆序全部撤回还原官方 tree `2e6c7425587fe76294f51d18db4baa7a5270fd24`，工作树逆向检查通过。自有临时配置和独立索引已清理；以上不含真实 CLI/供应商模型、真实终端交互、返回组件后续方法/属性 getter、后台全集、RPC 冻结或完整跨后端切换验收。

第 136 单元补充验证：原生十份直接相关定向测试共 **229 项通过、0 跳过、0 失败**，新增三个门面属性各 8 项、共 24 项读取回归；旧实现新增 24 项全部失败，既有 21 项渲染回归通过。覆盖重载、重载失败和销毁后不触及原 getter、逐次同步工作登记与原接收者、动态属性缺失、Error/`undefined` 原样传播与释放、关闭准入不借其他通知，以及已接受读取内同步失效/关闭后的收尾和防重播。真实普通工具组件验证属性失败、失效和关闭后的内容回退；原生 JSONL 不变，既有渲染、默认路径、工具组件及 HTML 导出回归通过。限定 AgentSession、ExtensionRunner、ToolExecutionComponent 与改动测试入口的严格 TypeScript 检查、三份改动文件的 Biome 无写入检查及差异检查通过。`0097` 单独应用与 `0001`–`0097` 顺序应用均复现完整原生 tree `3c191d2c880528c8eef928f6d051e9eda1db7ed1`，逆序全部撤回还原官方 tree `2e6c7425587fe76294f51d18db4baa7a5270fd24`，最新补丁工作树逆向检查亦通过。上述测试采用真实会话和普通组件、内存模型运行时及受控扩展，不请求模型；不代表真实终端、供应商 CLI、后台全集或完整跨后端切换验收。

第 137 单元补充验证：原生六份直接相关定向测试共 **126 项通过、0 跳过、0 失败**，新增 12 项真实事件总线及扩展加载回归；旧实现新增 8 项失败、4 项控制通过。覆盖首项、中项、末项退订抛 Error 或 `undefined`、多项失败保首错、同步重入失效、手动退订失败防重播、正常清理及宿主监听保留。退订实际移除前抛错的独立用例明确验证：其余监听移除，但失败项仍保留且能响应；不把未知状态误记为成功或补偿完成。既有普通会话 reload/dispose 事件生命周期、原生 dispose 异常隔离、扩展生命周期和派发回归通过。限定 ExtensionLoader 与新增测试入口的严格 TypeScript 检查、两份改动文件的 Biome 无写入检查及差异检查通过。`0098` 单独应用与 `0001`–`0098` 顺序应用均复现完整原生 tree `1c59df2c64d0f53ae8d69405b9b9c3eab8ce8192`，逆序全部撤回还原官方 tree `2e6c7425587fe76294f51d18db4baa7a5270fd24`，最新补丁工作树逆向检查亦通过。测试使用真实运行时与事件总线、受控退订故障，不请求模型；不代表失败退订内部补偿、失败加载 discard、真实终端、供应商 CLI、后台全集或完整跨后端切换验收。

第 138 单元补充验证：原生七份直接相关定向测试共 **131 项通过、0 跳过、0 失败**，新增 13 项真实事件总线及扩展加载回归；旧实现新增 8 项失败、5 项控制通过。覆盖首项、中项、末项退订抛 Error 或 `undefined`、多项失败保首错、清理成功时原工厂错误保持、提交失败后的清理及原错误优先级、失败 API 拒绝、正常扩展和宿主监听保留、手动及最终退出清理不重播已尝试项。独立用例验证实际移除前抛错仍可残留并响应，提交阶段失败前已应用的 flag 不自动回滚，均不误记为补偿成功。既有扩展加载失败、普通 reload/dispose 事件生命周期、扩展生命周期、实际处理器及 runner 回归通过。限定 ExtensionLoader 与新增测试入口的严格 TypeScript 检查、两份改动文件的 Biome 无写入检查及差异检查通过。`0099` 单独应用与 `0001`–`0099` 顺序应用均复现完整原生 tree `8684e7e6432c9ea33ef704f8f971c5290371fafd`，逆序全部撤回还原官方 tree `2e6c7425587fe76294f51d18db4baa7a5270fd24`，最新补丁工作树逆向检查通过。未执行供应商、终端或 CLI 实机验收，也不作为完整跨后端切换验收。

第 139 单元补充验证：原生八份直接相关定向测试共 **132 项通过、0 跳过、0 失败**，新增 10 项真实事件总线、扩展加载及工作登记回归，旧实现新增 10 项全部失败。覆盖手动退订成功及抛 Error/`undefined`、运行时失效或加载失败后物理残留、加载失败清理重入、保存事件快照忽略，以及已开始回调在退订/失效/关闭后的实际退出和错误报告期间仍持有登记。两份既有清理回归仍验证物理监听残留，但更新为不执行旧回调；普通会话事件快照回归改为忽略已退订处理器，并保留宿主调用及错误报告检查。其余已接收回调退出、加载失败回调收养、reload/dispose、扩展生命周期与 runner 回归通过。限定 ExtensionLoader 与四份改动测试入口的严格 TypeScript 检查、五份改动文件的 Biome 无写入检查及差异检查通过。`0100` 单独应用与 `0001`–`0100` 顺序应用均复现完整原生 tree `811931470fbe3b5ed7dde813dd73047e9d42b03d`，逆序全部撤回还原官方 tree `2e6c7425587fe76294f51d18db4baa7a5270fd24`，最新补丁工作树逆向检查通过。未执行原生 CLI、终端、供应商模型或跨后端端到端验收，不将物理残留隔离等同于退订成功或后台全集已核实。

第 140 单元补充验证：原生八份直接相关定向测试共 **138 项通过、0 跳过、0 失败**，新增 6 项真实事件总线、扩展加载及工作登记回归，旧实现新增 6 项全部失败。覆盖第一项退订成功或抛 Error/`undefined`、准入开放或关闭时重入触发尚未退订的后续监听；检查旧处理器及错误报告均不执行、宿主监听准确收到一次、原清理错误及失效消息保持、重复失效不重播清理，并继续如实验证底层失败仍可能留下物理监听。既有已开始回调及错误报告的实际退出登记、失败加载清理重入、加载失败收养、reload/dispose、扩展生命周期及 runner 回归通过。限定 ExtensionLoader 与改动测试入口的严格 TypeScript 检查、两份改动文件的 Biome 无写入检查及差异检查通过。`0101` 单独应用与 `0001`–`0101` 顺序应用均复现完整原生 tree `1a88a9e0c1456c85064abdca2bc6a11a4b8add0f`，逆序全部撤回还原官方 tree `2e6c7425587fe76294f51d18db4baa7a5270fd24`，最新补丁工作树逆向检查通过。未执行原生 CLI、终端、供应商模型或跨后端端到端验收，不作为后台全集已核实或普通切换已开放的证明。

第 141 单元补充验证：原生八份直接相关定向测试共 **248 项通过、0 跳过、0 失败**，新增 30 项真实 AgentSession、生产扩展绑定及受控组件回归；旧实现新增 27 项失败、3 项兼容性控制通过。覆盖 footer/header/widget 保存组件在 reload、失败 reload、dispose 后的 render/invalidate 隔离，冻结原对象、方法 getter 与实际执行期间工作计数、原 receiver 及缓存行数组身份、动态方法替换、Error/`undefined`、关闭准入前置拒绝及其他通知不被借用、已接收调用重入失效/关闭后的实际退出，以及继承能力、focus 写入和私有字段清理透传。既有组件工厂回归更新为稳定门面身份，原参数、工厂调用次数和不提前执行组件方法的检查保留；footer 分支、编辑器/custom 工厂、同步 UI、处理器及 runner 回归通过。限定 ExtensionRunner 与两份改动测试入口的严格 TypeScript 检查、三份改动文件的 Biome 无写入检查及差异检查通过。`0102` 单独应用与 `0001`–`0102` 顺序应用均复现完整原生 tree `bdf87709f5b50c064354f7e29ed83193a8cfe027`，逆序全部撤回还原官方 tree `2e6c7425587fe76294f51d18db4baa7a5270fd24`，最新补丁工作树逆向检查通过。未请求模型，未执行原生 CLI、真实终端或跨后端端到端验收；其他组件能力、编辑器/custom 返回组件及后台全集仍待覆盖，普通切换尚未开放。

第 142 单元补充验证：原生七份直接相关定向测试共 **209 项通过、0 跳过、0 失败**，新增 10 项真实 AgentSession、生产扩展绑定及受控编辑器回归；旧实现新增 9 项失败、1 项兼容性控制通过。覆盖 reload、失败 reload、dispose 后的保存编辑器渲染隔离、冻结原对象与稳定门面、render/invalidate getter 及实际执行的工作计数、原 receiver/缓存行数组/动态方法替换、原 Error/`undefined`、关闭后在 getter 前拒绝及不借其他通知、已接收调用同步重入失效/关闭后的实际退出，并验证私有字段文本读写、输入、宿主 onSubmit/onChange 与 focus 赋值、继承能力和失效关闭后清理保持。既有编辑器工厂回归只迁移为稳定门面身份，保留原参数、工厂调用次数、undefined 恢复及不提前执行方法检查；展示组件及工厂、同步 UI、处理器和 runner 回归通过。限定 ExtensionRunner、AgentSession 与两份改动测试入口的严格 TypeScript 检查、三份改动文件的 Biome 无写入检查及差异检查通过。`0103` 单独应用与 `0001`–`0103` 顺序应用均复现完整原生 tree `ea33691e9e72528f1cf298761c4c41017180f41a`，逆序全部撤回还原官方 tree `2e6c7425587fe76294f51d18db4baa7a5270fd24`，最新补丁工作树逆向检查通过。未请求模型，未执行原生 CLI、真实终端或跨后端端到端验收；编辑器其他操作、custom 返回组件及后台全集仍待覆盖，普通切换尚未开放。

第 143 单元定向验证：新增 `agent-session-custom-render-work.test.ts` 22 条回归，旧实现为 20 失败、2 条兼容性控制通过；覆盖同步/异步工厂、重载/失败重载/销毁后保留组件、方法 getter 前准入、实际方法登记、稳定绑定及动态替换、原 Error/`undefined`、关闭时不借通知、已接收调用重入关闭后的实际退出、focus/input/width/私有清理，以及 `done()` 结束提示后异步工厂在关闭或失效后才返回的绑定。连同 custom 工厂/onHandle/overlayOptions/visible、编辑器及展示组件工厂/渲染、同步 UI、处理器登记和 runner 共 12 份定向测试 **281 条通过，0 失败、0 跳过**；仅更新旧 custom 工厂测试中原组件身份断言为稳定门面，保留工厂参数、receiver、options、异步独立退出和原错误断言。限定变更源码及测试的严格类型检查、三份变更文件 Biome 无写检查及差异检查通过；独立临时索引核对 `0104` 单独应用及 `0001`–`0104` 顺链的完整源码树均为 `2d3b895996f19a7914d9851d588880bd7786d72f`，逆序还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，当前原生工作树逆向检查通过，临时索引已清理。以上为受控原生源码测试，未调用模型或运行 CLI/终端/跨后端实机验收；组件非渲染能力、其他后台所有者、RPC 协商及普通切换门禁仍待后续完成。

第 144 单元定向验证：新增 `agent-session-component-input-work.test.ts` 45 条回归，旧实现 44 条失败、1 条可选能力缺失控制通过。覆盖 footer/header/widget、编辑器和同步/异步 custom 六种返回组件在 reload、失败 reload、dispose 后的保存方法及属性隔离、原 Error/`undefined`、关闭后不借通知、已接收调用重入失效/关闭后的实际退出，以及可选 getter 的原 receiver、稳定绑定、动态替换、显式替代 receiver、缺失能力和异步输入的实际退出；源 JSONL 逐字不变。连同组件/编辑器/custom 工厂及渲染、终端输入、处理器登记和 runner 共十份定向测试 **250 条通过，0 失败、0 跳过**。限定 AgentSession、ExtensionRunner 与新增测试入口的严格 TypeScript 检查、两份改动文件的 Biome 无写检查和差异检查通过；夹具只补充明确的组件返回类型后，新增 45 条复测通过。`0105` 单独应用和 `0001`–`0105` 顺链均复现完整原生树 `a25e6f8a3a9f671f1b3ae6001b0bce254184bae1`，逆序还原官方树 `2e6c7425587fe76294f51d18db4baa7a5270fd24`，最新补丁工作树逆向检查通过，临时配置及独立索引已清理。以上未请求模型或运行 CLI、真实终端及跨后端端到端验收；其他能力和后台全集未算作已覆盖，普通切换仍关闭。

第 145 单元补充验证：新增 `agent-session-component-mouse-work.test.ts` 46 项真实 AgentSession、生产扩展绑定及受控鼠标组件回归，旧实现为 45 项失败、1 项可选能力缺失控制通过。覆盖 footer/header/widget、编辑器及同步/异步 custom 六种返回组件在 reload、失败 reload、dispose 后的属性及保存方法隔离，原 Error/`undefined`、关闭后不借其他通知、已接收调用重入失效/关闭后的实际退出，以及 getter 前准入、原 receiver、稳定绑定、动态替换、显式替代 receiver、保存旧方法、缺失能力、getter 原错误及私有字段清理；事件参数和鼠标结果对象身份保持，源 JSONL 逐字不变。连同键盘输入、组件/编辑器/custom 工厂及渲染、终端输入、处理器登记和 runner 共十一份定向测试 **296 项通过、0 失败、0 跳过**。限定 AgentSession、ExtensionRunner 与新增测试入口的严格 TypeScript 检查、两份改动文件的 Biome 无写检查及差异检查通过。`0106` 单独应用与 `0001`–`0106` 顺序应用均复现完整原生 tree `39a7371c9cc213808b5f3c3571e3a171303bb5be`，逆序全部撤回还原官方 tree `2e6c7425587fe76294f51d18db4baa7a5270fd24`，最新补丁工作树逆向检查通过。未请求模型，未执行原生 CLI、真实终端或跨后端端到端验收；其他组件能力/getter、编辑器文本操作与后台全集仍待覆盖，普通切换尚未开放。

第 146 单元补充验证：新增 `agent-session-editor-text-work.test.ts` 23 项真实 AgentSession、生产扩展绑定及受控编辑器回归，旧实现为 22 项失败、1 项可选插入缺失与文本读取兼容性控制通过。覆盖 `setText/insertTextAtCursor` 在 reload、失败 reload、dispose 后的属性及保存方法隔离，原 Error/`undefined`、关闭后在 getter 前拒绝且不借其他通知、已接收写入重入失效/关闭后的收尾、异步写入实际退出，以及 getter 前准入、原 receiver、稳定方法、动态替换、显式替代 receiver、保存旧函数、getter 原错误和私有字段清理；失效后的文本读取保留，源 JSONL 逐字不变。连同鼠标/键盘输入、组件/编辑器/custom 工厂及渲染、处理器登记和 runner 共十一份定向测试 **309 项通过、0 失败、0 跳过**。限定 AgentSession、ExtensionRunner 与新增测试入口的严格 TypeScript 检查、两份改动文件的 Biome 无写检查及差异检查通过。`0107` 单独应用与 `0001`–`0107` 顺序应用均复现完整原生 tree `ab80150597afb4aead70bc1aafb51c27a18973a9`，逆序全部撤回还原官方 tree `2e6c7425587fe76294f51d18db4baa7a5270fd24`，最新补丁工作树逆向检查通过，临时配置及独立索引已清理。未请求模型，未执行原生 CLI、真实终端或跨后端端到端验收；其他编辑器能力、文本读取和后台全集仍未算作已登记，普通切换尚未开放。

第 147 单元补充验证：新增 `agent-session-editor-history-work.test.ts` 12 项真实 AgentSession、生产扩展绑定及受控编辑器回归，旧实现为 11 项失败、1 项可选历史能力缺失与文本读取兼容性控制通过。覆盖 `addToHistory` 在 reload、失败 reload、dispose 后的属性及保存方法隔离，原 Error/`undefined`、关闭后在 getter 前拒绝且不借其他通知、已接收调用重入失效/关闭后的收尾、异步写入实际退出，以及 getter 前准入、原 receiver、稳定方法、动态替换、显式替代 receiver、保存旧函数、getter 原错误和私有字段清理；失效后的文本读取保持兼容，源 JSONL 逐字不变。连同文本写入、鼠标/键盘输入、组件/编辑器/custom 工厂及渲染、处理器登记和 runner 共十二份定向测试 **321 项通过、0 失败、0 跳过**。限定 AgentSession、ExtensionRunner 与新增测试入口的严格 TypeScript 检查、两份改动文件的 Biome 无写检查及差异检查通过。`0108` 单独应用与 `0001`–`0108` 顺序应用均复现完整原生 tree `ad4a770b146e64b93da811f68b7137373dd19898`，逆序全部撤回还原官方 tree `2e6c7425587fe76294f51d18db4baa7a5270fd24`，最新补丁工作树逆向检查通过，临时配置及独立索引已清理。未请求模型，未执行原生 CLI、真实终端或跨后端端到端验收；其他编辑器能力、文本读取和后台全集仍未算作已登记，普通切换尚未开放。

第 148 单元验证：新增编辑器补全 provider 安装工作回归 12 项，旧实现下 11 项失败、1 项可选能力缺失与草稿读取兼容控制通过；接线后 13 个定向测试文件共 333 项通过，0 跳过、0 失败。覆盖 reload/失败 reload/dispose 后保存方法与属性晚到、getter 与实际调用分别登记、关闭后不借其他通知、已接收调用重入关闭及真实异步退出、原 Error/`undefined`、provider 参数身份、动态替换和 receiver/私有字段兼容。限定严格类型检查及两个变更文件的 Biome 无写检查通过。`0109` 单独应用及 `0001`—`0109` 顺序应用后的完整 tree 均等于本轮原生提交，逆序还原官方基点 tree；源 JSONL 逐字不变，未运行真实模型请求、CLI、终端或跨后端端到端验收，不能据此认定其他编辑器入口、后台全集或普通切换已完成。

第 149 单元验证：新增 25 项编辑器外观设置回归，旧实现先复现 23 项失败、2 项可选能力缺失控制通过；接入后 14 个相关测试文件共 358 项通过，无失败或跳过。覆盖 `setPaddingX`/`setAutocompleteMaxVisible` 在重载、失败重载和销毁后属性读取与保存调用的隔离，getter 前准入、关闭后不借其他活动通知、同步重入失效及关闭后的原调用收尾、异步实际退出、原 Error/`undefined`、数值参数、动态方法、receiver、私有状态、两项设置独立性及草稿读取与清理兼容。限定严格类型检查、两个改动文件的无写入 Biome 检查及差异检查通过；独立临时 index 验证 `0110` 单独应用及 `0001`–`0110` 正向完整树均与原生提交一致，逆向还原官方基点完整树，工作树逆向检查通过。使用真实会话和生产扩展绑定、内存凭据、受控 faux 模型且不发送模型请求，源 JSONL 逐字不变；并非 CLI、真实终端、供应商模型或完整跨后端切换端到端验收，其他能力/getter、文本读取、后台全集及 RPC 门禁仍未解除。

第 150 单元验证：新增 23 项有效编辑器文本读取与失效兼容回归，旧实现先复现 16 项失败、7 项兼容控制通过；接入后 15 个相关测试文件共 381 项通过，无失败或跳过，最后修正夹具对可选方法的类型断言后 23 项新增回归复测全过。覆盖 getter 前及保存方法每次调用的独立准入、关闭后不借其他活动通知、原调用重入失效后的实际退出、动态方法与 receiver、返回值和原 Error/`undefined`，以及失效后草稿读取和可选能力缺失回退。限定严格类型检查、两个改动文件的无写入 Biome 检查及差异检查通过；独立临时 index 验证 `0111` 单独应用及 `0001`–`0111` 正向完整树均与原生提交一致，逆向还原官方基点完整树，工作树逆向检查通过。使用真实会话和生产扩展绑定、内存凭据、受控 faux 模型且不发送模型请求，源 JSONL 逐字不变；不是 CLI、真实终端、供应商模型或完整跨后端切换端到端验收，失效后草稿读取、后台全集及 RPC 门禁仍未解除。

第 151 单元验证：修改生产代码前，三个定向测试文件的 33 项中复现 7 项失败、26 项通过；修复后八个相关测试文件共 82 项通过，无失败或跳过。覆盖真实取消操作异常（包括 `undefined`）、仍有压缩工作时不提前关闭、达到空闲后按顺序尝试关闭与清理且不覆盖首错、不重复清理、不创建失败替换的运行时，以及源 JSONL 逐字不变。限定严格类型、四个改动文件的 Biome 无写检查及差异检查通过。`0112` 单独应用与 `0001`–`0112` 正向应用的完整树均与本轮原生提交一致，逆向还原官方基点完整树，工作树逆向检查通过。未执行真实 CLI、供应商或跨后端端到端验收。

第 152 单元验证：修改生产代码前，13 项替换前置回归中复现 4 项失败、9 项通过；修复后八个相关测试文件共 69 项通过，无失败或跳过，测试数据表排版调整后 13 项前置回归复测全过。覆盖四种操作的迟到前置事件不再读取或创建目标、未新增原生文件、源及外部 JSONL 逐字不变、明确取消与并发替换原行为保留。限定严格类型、两个改动文件的 Biome 无写检查和差异检查通过。`0113` 单独应用及 `0001`–`0113` 正向应用的完整树均与原生提交一致，逆向还原官方基点完整树，工作树逆向检查通过。未执行真实 CLI、供应商或完整跨后端端到端验收。

第 153 单元验证：新增 14 项回归，修改生产代码前连同原有回归共 22 项中复现 8 项失败、14 项通过；修复后八个相关测试文件共 83 项通过，无失败或跳过。覆盖 setup、重新绑定和 withSession 在独立退出后返回时不再继续或虚报成功，三阶段原始 Error/`undefined` 拒绝值保持，回调实际退出前新旧生命周期登记仍保留，四种替换入口重新绑定内部退出及同步上下文刷新触发退出均被拦截；单独关闭准入仍允许已接收回调完成，源及所核对的新会话 JSONL 逐字不变。限定严格类型、两个改动文件的 Biome 无写检查和差异检查通过。`0114` 单独应用及 `0001`–`0114` 正向应用的完整树均与原生提交一致，逆向还原官方基点完整树，工作树逆向检查通过。未执行真实 CLI、供应商或完整跨后端端到端验收。

第 154 单元验证：新增 19 项回归，修改生产代码前，29 项销毁清理测试中复现 16 项失败、13 项通过；修复后六个相关测试文件共 102 项通过，无失败或跳过。覆盖设置退订、扩展失效、Agent 退订、缓存取消和真实资源清理回调的同步重入，以及取消操作内部重入；各阶段成功、原 Error 或 `undefined` 退出时不重复清理，资源错误保留原聚合，成功或失败后的后续显式销毁行为保持，源 JSONL 逐字不变。限定严格类型检查、两个改动文件的 Biome 无写检查和差异检查通过。`0115` 单独应用及 `0001`–`0115` 正向应用的完整树均与原生提交一致，逆向还原官方基点完整树，工作树逆向检查通过。未执行真实 CLI、供应商或完整跨后端端到端验收。

第 155 单元验证：新增 13 项回归，修改生产代码前，20 项替换设置测试中复现 13 项失败、7 项通过；修复后八个相关测试文件共 101 项通过，无失败或跳过。覆盖取消、宿主失效及原生会话清理的 Error/`undefined` 失败后仍等待真实设置队列，四种替换入口，以及后续 flush 再次以 Error/`undefined` 拒绝时保持首错；等待期间保留两项续接登记，实际退出后释放，不清除无关通知、不创建失败替换的运行时、不重复清理，设置已落盘且源 JSONL 逐字不变。限定严格类型检查、两个改动文件的 Biome 无写检查及差异检查通过。`0116` 单独应用及 `0001`–`0116` 正向应用的完整树均与原生提交一致，逆向还原官方基点完整树，工作树逆向检查通过。未执行真实 CLI、供应商或完整跨后端端到端验收。

第 156 单元验证（PiDeck）：旧实现复现了未提供退出证明仍推进 `sending` 的问题。修复后 workbench 的 45 项定向测试通过，覆盖缺少证明、退出未确认、检查期间取消、旧事务 token、仍持锁的发送者、现有元数据收尾及 pi/Codex/CodeBuddy 确认保存失败后的恢复。三后端使用本地协议夹具，只有发送已退出才将 `sending` 标为 `delivery_unknown`，不重复发送；这未接入普通恢复调度，也不提供应用重启后的孤立进程退出证明或真实 CLI 验收。

第 157 单元验证（PiDeck）：修复前复现了仅凭原生发送确认写入 `completed`，以及仅凭发送者退出证明清除已标 `completed` 事务的 pending。修复后 workbench 的 84 项定向测试通过；两条通用入口拒绝后 manifest 和 handoff 保持不变，准备态与发送前失败仍可恢复，pi、Codex 和 CodeBuddy 的本地终态投影仍可提交或补齐中断的写入。未开启普通会话切换，未执行真实 CLI 或供应商验收。

第 158 单元验证（PiDeck）：旧实现中，模型缺失、null、类型错误、ID 缺失或 provider 为空的纯文本交接，在两次启动查询和发送前查询分别复现（15 个失败子用例）；修复后 workbench 的 218 项定向测试通过。拒绝时确认未写 prompt，启动侧不绑定目标且确认进程已退出，发送侧保持 `target_ready` 和写入围栏，冻结事务不变；身份有效的纯文本不要求图片能力，带图检查保持。使用本地 RPC 测试进程，未验证供应商认证、上下文容量、真实 CLI 或普通切换入口。

第 159 单元验证（PiDeck）：三后端分别在准备写 `delivery_unknown` 和 `accepted` 时模拟退出证明不再成立、以及检查返回成功前取消，共 12 个回归子用例，修复前均错误推进至 `completed`。修复后 workbench 的 323 项定向测试通过；拒绝后事务修订、pending、原生文件均不变，不写显示投影，Codex 在拒绝写 `delivery_unknown` 时不启动只读进程。使用本地协议夹具，未接入普通恢复或验证应用重启后的孤立进程退出。

第 160 单元验证（PiDeck）：在 pi、Codex 和 CodeBuddy 的目标绑定写入前分别模拟源新增待投通知、检查期间取消，旧实现的 6 个回归子用例均误发布 `target_ready`。修复后 workbench 的 313 项定向测试通过；拒绝时 manifest、handoff 与原 pending 不变，确认已启动目标退出、双侧 writer 仍保留且未发送。验证使用本地协议夹具，不开启普通切换，也不代替真实 CLI 验收。

第 161 单元验证（PiDeck）：普通启动覆盖的 8 个事务状态场景和 1 个损坏场景均通过；修复前 6 个场景误展示尚未确认的 Codex 目标。定向测试同时覆盖现有普通重开、待处理历史校验、活跃 worker 保留、启动中用户操作和 ACP 归档引用。逻辑会话、草稿、已保存历史及原生文件保留，不修改事务或启动 Agent。此验证使用本地数据及无头界面，不开启普通切换，不代替真实 CLI 验收。

第 162 单元验证（PiDeck）：普通会话树的 5 个父 ID 场景均通过；修复前，引用原生 pi ID 或已登记 Codex 归档别名的子会话不能归入逻辑父节点。直接逻辑 ID、独立 Agent 以及未登记的原生 ID 保持原行为。相邻父路径、手动父链接、孤儿与循环处理、分段不新增节点和手动刷新回归均通过。未开启普通切换，也未执行真实 CLI 验收。

第 163 单元验证（PiDeck）：普通恢复、晚到的 ACP 归档分别覆盖另一个工作区已注册同 ID 的场景，归档加载还覆盖受管 worker。3 个新增场景在修复前都把原标签页重绑到逻辑会话；修复后与普通启动、归档和会话身份共 49 项定向测试通过。此验证不代表普通切换已开放，也未运行真实 CLI。

第 164 单元验证（PiDeck）：3 个普通启动场景覆盖同工作区的不同 pi 文件、不同工作区和已登记且有本地编辑的独立会话。旧实现的前两个场景会把独立会话的草稿转给逻辑会话；修复后原标签页、固定项和草稿没有被转移，逻辑会话仍作为独立只读项保留。启动、归档及相关身份测试同组复验 53 项通过；前一次同组运行有两个既有 ACP 测试遇到 Windows 临时目录清理错误，复验未重现。未启动真实 CLI 或开放普通切换。

第 165 单元验证（PiDeck）：两个回归分别在准备阶段的两次证据检查期间取消，且让检查返回成功。旧实现均误报准备成功；修复后第一次取消不保存 handoff，第二次仅保留未引用的 `prepared` handoff，两种情形的 manifest 均不变。事务与 pi 源准备定向测试共 152 项通过；未启动真实 CLI 或开放普通切换。

第 166 单元验证（PiDeck）：目标绑定后、首次发送前取消，旧实现因活动 pi 不是最后一个分段而无法再次准备。新增 4 个场景验证目标文件已存在或尚未创建时都能同步源历史并绑定新目标，保留旧事务和原生文件；无有效取消证据或目标已有投影时拒绝，且不写新交接。相关 workbench 定向测试共 362 项通过，未启动真实 CLI 或开放普通切换。

第 167 单元验证（PiDeck）：冻结新交接后、写入前，分别移除旧失败交接记录或让被排除的目标出现投影。旧实现两种情况都留下新 handoff；修复后均拒绝且不写新 handoff、不修改 manifest。相关 workbench 定向测试 415 项通过，2 项因 Windows 符号链接权限跳过；未启动真实 CLI 或开放普通切换。

第 168 单元验证（PiDeck）：两个旧回归证明通用阶段推进能在没有目标退出证明时取消 `prepared` 与 `target_ready`。修复后覆盖缺失或失败的检查、检查期间取消、陈旧修订、元数据锁竞争及可能已投递请求的拒绝；用本地 pi 协议进程验证在运行时不能取消，等待进程退出及在途操作排空后才恢复源绑定，保留原请求与分段且未发出 prompt。相关 workbench 定向测试 533 项通过，2 项因 Windows 符号链接权限跳过；未开放普通切换或运行真实 CLI 验收。

第 169 单元验证（PiDeck）：用本地 pi 协议子进程验证仍在运行和已退役的空目标均可取消，成功返回时进程已退出，原绑定和请求保留，迟到发送被拒绝且无 prompt 或空原生文件。外来或陈旧 token、租约被占用、已有在途活动、请求已取消和已确认发送均不会触发目标退役或更改持久状态。pi 启动、发送、退役、核对及切换事务的定向测试通过；未启动真实 CLI 或开放普通切换。

第 170 单元验证（PiDeck）：新增 10 个本地 CodeBuddy 协议场景，覆盖运行中与已退役的未发送目标取消，以及外来/陈旧 token、未绑定句柄、绑定失配、租约占用、在途活动、调用前取消和已发送的拒绝。成功返回时同一进程已退出且活动排空，恢复源绑定并保留请求、分段、原生文件及双侧 writer；迟到发送和终态保存均被拒绝，没有追加 prompt。扩展回归组触及工具 60 秒时限，未取得完整结果；确认无遗留测试进程后，按直接受影响范围串行验证启动、发送、权限、退役、取消、事务及退出后恢复，两批分别通过 181、75 项，共 256 项。gofmt 和差异检查通过；未启动真实 CLI 或开放普通切换。

第 171 单元验证（PiDeck）：新增 10 个本地 Codex 协议场景，覆盖运行中与已退役的未发送目标取消，以及外来/陈旧 token、未绑定句柄、绑定失配、租约占用、在途活动、调用前取消和已发送的拒绝。成功返回时同一子进程已退出且活动排空，恢复源绑定，保留请求、分段、原生文件及双侧 writer；拒绝不封闭目标输入、不重发 prompt。首次验证发现新测试对完成后错误类型的假设过窄，已改为核对拒绝及持久状态不变；既有终态落盘测试把 200 毫秒退役超时当作进程已经退出，现保留短超时断言，再有界等待真实退出信号，仍验证落盘未完成时不能取得排空证明。取消/退役 25 项通过；包含该组的直接相关回归 140 项、单独离线恢复 50 项，共 190 项通过。gofmt 和差异检查通过；未启动真实 CLI 或开放普通切换。

第 172 单元验证（PiDeck）：新增 13 个本地 pi 协议场景，覆盖首次状态检查失败、二次确认失败、绑定写入前源变忙和目标原生文件已存在时的未绑定启动取消；修复前这四种场景均因缺少成功绑定 token 而无法取消。成功取消后同一进程已回收、活动已排空，原请求、源分段、已有目标文件和写租约保留，没有发出 prompt，旧计划及迟到发送不能复用。外来/陈旧 token、持久事务已推进、启动计划或租约被占用、已有在途活动、租约已关闭和调用前取消均保留持久状态及原输入门禁；已绑定目标不能用原 prepared token 取消。最终 pi 启动、未绑定与已绑定取消、退役及三后端绑定前源检查共 72 项定向测试通过，gofmt 和差异检查通过。测试仅运行本地协议夹具，没有启动真实 CLI、接入普通取消调度或开放跨后端切换。

第 173 单元验证（PiDeck）：新增 14 个本地 CodeBuddy 协议场景，覆盖初始化版本不兼容、非法原生 ID、绑定写入前源变忙、目标已有历史和目标文件已存在时的未绑定启动取消；修复前这五种失败启动均因缺少绑定 token 而拒绝取消。成功返回时同一进程已退出、活动已排空，清除 pending 并保留原请求、分段、已有原生文件和所有已取得的 writer；旧计划不能重启，迟到发送被拒绝且没有发出 prompt。外来/陈旧 token、持久事务已推进、计划或租约占用、已有活动、租约已关闭和调用前取消均保留持久状态及原输入准入；已绑定目标不能使用原 prepared token 取消。CodeBuddy 启动、未绑定与已绑定取消、退役及三后端绑定前源检查共 86 项定向测试通过，gofmt 和差异检查通过。仅运行绝对测试程序路径指定的本地协议夹具，没有启动真实 CLI、接入普通取消调度或开放跨后端切换。

第 174 单元验证（PiDeck）：新增 14 个本地 Codex 协议场景，覆盖工作目录不匹配、打开线程时断连、初始化无响应后取消、原生目标已被其他 writer 占用、原生路径越界及绑定写入前源变忙时的未绑定失败启动取消；修复前这六种场景均因缺少成功绑定 token 而无法取消。成功返回时同一子进程已退出且活动排空，清除 pending 并保留请求、源分段、已有原生文件及所有已取得的 writer，没有发出 prompt，旧计划和迟到发送均不能复用。外来/陈旧 token、持久事务已推进、计划或租约占用、租约已关闭和调用前取消均保留持久状态及失败启动已有的输入门禁；已绑定目标不能使用原 prepared token 取消。Codex 启动、未绑定与已绑定取消、退役及三后端绑定前源检查共 68 项定向测试通过，gofmt 和差异检查通过。仅运行绝对测试程序路径指定的本地协议夹具，没有启动真实 CLI、接入普通取消调度或开放跨后端切换。

第 175 单元验证（PiDeck）：新增 18 个逻辑场景，Go 计数含两个父用例共 20 项，覆盖首次原生准备后的未启动取消、普通重载保留结果、源文件与请求/历史/分段不变、原输入与 writer 继续占用、明确再准备及陈旧回执拒绝；外来或过期 token、代次失配、租约占用/关闭/重取、调用前取消和缺失租约均拒绝。三后端分别验证前置检查拒绝保留回执，而进入启动器后即使传输准备失败且没有运行句柄也消耗回执；另以本地 pi 协议进程验证失败启动仍须原运行句柄的退出证明，取消与已获准启动竞争时拒绝且不破坏启动。新接口不声称有旧行为失败复现；首轮 CodeBuddy 夹具修改了冻结命令而提前被拒，现改为保持命令不变、受控触发启动器的传输准备失败。扩展回归组触及工具 60 秒时限，未取得完整结果，确认无遗留测试进程后按相同直接相关范围串行拆分，三组分别通过 20、146、119 项，共 285 项，无失败或跳过。gofmt 和差异检查通过；仅使用临时文件、受控状态与绝对测试程序路径指定的本地协议夹具，没有启动真实 CLI、改变持久格式、接入普通取消调度或开放跨后端切换。

第 176 单元验证（PiDeck）：新增两个 pi 启动边界场景。修复前，输入管道准备失败会过早消耗原生准备回执，显式未启动取消因修订冲突而被拒绝；修复后，在同一 writer 租约锁内，待三个管道全部准备成功、紧邻实际进程创建之前才同步消耗回执。管道准备失败可用原回执明确取消；实际尝试进程创建失败，即使没有进程句柄、没有生成原生文件，仍拒绝无退出证据的取消。两个场景均保留单用计划、请求、历史、分段、原生源文件、输入门禁及 writer；旧计划不能重试。普通 pi 启动传入空回调，原启动顺序与错误保持不变，CodeBuddy、Codex 的保守消耗边界未改。包含新场景、三后端回执矩阵及 pi 准备、启动、已绑定和未绑定取消、退役、绑定前源检查与 writer 的 178 项定向测试通过，无失败或跳过；gofmt 和差异检查通过。仅使用临时文件、受控状态与绝对测试程序路径指定的本地协议夹具，没有启动真实 CLI、改变持久格式、接入普通取消调度或开放跨后端切换。

第 177 单元验证（PiDeck）：新增三个 CodeBuddy 启动边界场景。修复前，输入或输出管道准备失败均会过早消耗原生准备回执，显式未启动取消因修订冲突而被拒绝；实际进程创建失败的控制场景保持拒绝。修复后，在同一 writer 租约锁内，待输入、输出管道及错误缓冲准备完成、紧邻进程创建之前才同步消耗回执；管道准备失败保留原回执，单用计划仍不能重试，真正尝试进程创建后即使未取得运行句柄也不返还回执。场景同时核对原请求、历史、分段、源文件、输入门禁和 writer 保留，未生成协议命令。共享启动器的普通调用及 Codex 启动、离线核对调用传入空回调，保留既有启动顺序和错误，Codex 的保守回执消耗边界不变。CodeBuddy 启动、取消、退役、三后端回执矩阵与绑定前源检查 110 项，以及 Codex 启动、取消、离线核对和普通协议调用 100 项，共 210 项定向测试通过，无失败或跳过；gofmt 和差异检查通过。仅使用临时文件、受控状态与绝对测试程序路径指定的本地协议夹具，没有启动真实 CLI、改变持久格式、接入普通取消调度或开放跨后端切换。

第 178 单元验证（PiDeck）：新增三个 Codex 启动边界场景。修复前，输入或输出管道准备失败均会过早消耗原生准备回执，显式未启动取消因修订冲突而被拒绝；真正尝试进程创建失败的控制场景保持拒绝。修复后，Codex 在原 writer 租约锁内，使用既有共享启动器回调，于管道和错误缓冲准备成功后、紧邻实际进程创建前消耗回执。管道准备失败可明确取消，旧单用计划仍不能重试；真正尝试进程创建后，即使没有返回运行句柄也不返还回执。新场景核对原请求、历史、分段、源文件、输入门禁和 writer 保留，没有生成初始化或 prompt 协议记录；三后端共用矩阵更新为传输准备失败均可使用原回执。Codex 启动、已绑定及未绑定取消、退役、离线恢复、三后端回执矩阵与绑定前源检查共 142 项定向测试通过，无失败或跳过；gofmt 和差异检查通过。共享启动器、普通启动及离线核对调用不变；仅使用临时文件、受控状态与绝对测试程序路径指定的本地协议夹具，没有启动真实 CLI、改变持久格式、接入普通取消调度或开放跨后端切换。

第 179 单元验证（PiDeck）：新增六个共用启动器失败场景，分别在 ACP 与 Codex 调用下覆盖输入管道准备失败、输出管道准备失败和实际进程创建失败。Windows 上以第二次 Close 核对已关闭资源，避免把 Stat 返回的无效句柄错误误判为仍未关闭；修复前只有两个输出管道场景失败，其余四个控制场景通过。修复后，输出管道准备失败会关闭本次已创建的输入管道两端，保留调用方自有流、原错误及未触发的进程创建回调；真正尝试创建进程时仍触发回调，沿用标准库的失败清理，不返还已消耗回执。共用启动器、普通 Codex 协议调用、CodeBuddy 启动与取消、三后端回执矩阵及绑定前源检查 121 项，加上 Codex 启动、取消、退役和离线恢复 115 项，共 236 项定向测试通过，无失败或跳过；gofmt 和差异检查通过。仅使用临时文件、受控启动错误及绝对测试程序路径指定的本地协议夹具，没有启动真实 CLI、改变持久格式、扩大退出证明、接入普通取消调度或开放跨后端切换；pi 独立启动器的管道清理未在本单元修改。

第 180 单元验证（PiDeck）：新增四个 pi 独立启动器失败场景，覆盖输入、输出、错误管道准备失败及实际进程创建失败。修复前，输出管道失败会遗留输入管道，错误管道失败会同时遗留输入和输出管道，两个控制场景通过；修复后，在返回原始准备错误前关闭此前由启动器创建的管道两端，保留调用方自有流且不触发进程创建回调。真正尝试创建进程失败仍触发回调，沿用标准库的失败清理，不返还已消耗回执。新场景以第二次 Close 核对已关闭管道；结合 pi 准备、启动、已绑定与未绑定取消、退役、三后端未启动回执矩阵、绑定前源检查及 writer，183 项定向测试通过，无失败或跳过；gofmt 和差异检查通过。仅使用临时文件、受控启动错误及绝对测试程序路径指定的本地协议夹具，没有启动真实 CLI、改变持久格式、扩大退出证明、接入普通取消调度或开放跨后端切换。

第 181 单元验证（PiDeck）：新增九个本地启动场景（三后端各覆盖管道准备失败、实际进程创建失败和运行期校验失败，Go 计数含父用例共十项）。修复前，六个已尝试进程创建的场景都能通过新计划再次拉起目标，三个管道失败后新计划正常绑定的控制场景通过。修复后，原 writer 租约在实际进程创建前记录交接身份；同一次交接的新计划返回源忙，计划未消费且没有第二个进程，原持久状态、源文件、协议记录及 writer 保留，原失败运行句柄仍可明确取消。管道准备失败不记录启动尝试，新计划仍可正常绑定并用绑定 token 取消。包含新场景、三后端启动、未启动回执边界、绑定前源检查与 writer 的 169 项，以及已绑定和未绑定目标取消的 81 项，共 250 项定向测试通过，无失败或跳过；gofmt 和差异检查通过。仅使用临时文件、受控启动错误及绝对测试程序路径指定的本地协议夹具；记录仅在原租约有效期内生效，没有新增持久格式、重启孤立进程退出证明或真实 CLI 验收，普通切换仍未开放。

第 182 单元验证（PiDeck）：新增十二个本地启动场景（三后端各覆盖实时源检查中改变工作目录、改变后端配置目录、作用域不变及检查中取消，Go 计数含父用例共十三项）。修复前，六个目录变更场景均已消费计划并创建子进程，直到后续校验或协议调用才失败；六个正常启动与取消控制场景通过。修复后，在实时源检查返回并通过 generation 校验后重新执行原作用域检查；初始准入拒绝不消费计划、原回执或交接启动记录，不创建子进程或协议记录，交接元数据、源文件和 writer 保留。作用域不变时仍正常绑定并可使用原取消入口，检查中取消仍返回取消错误。同一检查器也继续用于绑定前校验。包含新场景、三后端启动、防同交接重复启动、未启动回执边界、绑定前源检查与 writer 的 182 项，以及已绑定和未绑定目标取消的 81 项，共 263 项定向测试通过，无失败或跳过；gofmt 和差异检查通过。仅使用临时文件和绝对测试程序路径指定的本地协议夹具，没有启动真实 CLI、改变持久格式、扩大孤立进程退出证明或开放普通跨后端切换。

第 183 单元验证（PiDeck）：新增六个 Codex 发送场景（Go 计数含父用例共七项），覆盖实时源检查中改变工作目录、改变配置目录、把原配置目录路径变成文件，以及检查中取消、检查错误和作用域不变。修复前三个作用域变更场景均已发送并完成，三个控制场景通过；修复后，在实时源检查返回后、认领发送前重新执行原作用域检查，拒绝时没有 `turn/start`，交接元数据和源文件不变，本次 turn 保留已释放，目标连接和双侧 writer 保留。取消与原检查错误保持，正常场景仍完成并产生协议记录。包含新场景、Codex 启动与计划、发送前置检查、确认与终态、先终态后确认、已绑定取消，以及 pi 和 CodeBuddy 发送前置对照的 100 项定向测试通过，无失败或跳过；gofmt 和差异检查通过。仅使用临时文件和绝对测试程序路径指定的本地协议夹具，没有启动真实 CLI、改变持久格式、扩大退出证明或开放普通跨后端切换。

第 184 单元验证（PiDeck）：新增六个 Codex 本地发送场景，覆盖检查中目录联接转向 home 外部、尚未创建的记录路径随联接转向外部、检查前已经转向外部，以及正常路径、正常未创建路径和省略路径三个控制场景。Windows 使用无需符号链接权限的真实目录联接；修复前三个重定向场景均未被阻止，三个控制场景通过。根因是当前 Go 的 `filepath.EvalSymlinks` 不展开 Windows 目录联接；修复只在 Codex 原生记录校验内解析实际路径，并在实时源检查后再次校验。拒绝时没有 `turn/start`，交接元数据、源文件及两侧原生文件字节保持，本次 turn 保留释放，连接及双侧 native 身份 writer 保留。另有长 Unicode 路径、别名 home、多级未创建后缀和非法路径边界检查；新测试含父用例共十项。包含上述测试、原作用域回归、Codex 启动与计划、投递确认、投影与已绑定取消，以及 pi 和 CodeBuddy 发送前置对照的 131 项定向测试通过，无失败或跳过；桌面平台构建约束检查一项通过，gofmt 和差异检查通过。本轮在 Windows 验证，未进行 UNC 网络共享、其他桌面系统或真实 CLI 验收；没有改变持久格式、共享路径身份规则、退出证明或开放普通跨后端切换。

第 185 单元验证（PiDeck）：新增十二个 Codex 本地启动场景，在实时源检查前、检查中和最终绑定检查中分别覆盖可执行路径变化、原位修改参数、追加参数及命令不变（Go 计数含父用例共十三项）。修复前九个变更场景均未在要求的边界被拒绝：两个提前改路径的场景已经消费计划才遇到进程创建错误，另外七个已经发布 `target_ready`；三个正常启动控制场景通过。修复后，计划独立保存可执行路径和参数副本，共用作用域校验拒绝变更；前两个阶段不消费单用计划、未启动回执或交接启动记录，也不创建进程。绑定阶段已经启动的目标仍保留原运行句柄，核实同一进程退出且活动排空后，可通过原入口显式取消。拒绝时交接元数据、源文件字节及 writer 保留，没有发送 prompt；命令不变时仍正常绑定并可取消。包含上述测试、Codex 计划、启动、发送前置检查、路径复核、确认与终态、只读恢复、取消，以及三后端启动作用域和防同交接重复启动的 139 项定向测试通过，无失败或跳过；gofmt 和差异检查通过。仅使用临时文件和绝对测试程序路径指定的本地协议夹具，没有启动真实 CLI、改变持久格式、冻结其他环境变量、扩大退出证明或开放普通跨后端切换。

第 186 单元验证（PiDeck）：新增十二个 pi 本地启动场景，在实时源检查前、检查中和最终绑定检查中分别覆盖可执行路径变化、原位修改参数、追加参数及命令不变（Go 计数含父用例共十三项）。修复前九个变更场景未在要求的边界被拒绝：两个提前改路径的场景已经消费计划才遇到进程创建错误，另外七个已经发布 `target_ready`；三个正常启动控制场景通过。修复后，计划独立保存可执行路径和参数副本，共用作用域校验拒绝变更；前两个阶段不消费单用计划、未启动回执或交接启动记录，也不创建进程。绑定阶段保留已启动的原失败句柄，核实同一进程退出后，仍可通过原取消入口完成退役和排空核验。交接元数据、源文件字节及 writer 保留，没有发送 prompt；命令不变仍正常绑定并可取消。既有进程创建失败和共用发送夹具改为完成命令设置后重新构造计划，保留原失败边界及发送断言，没有放宽生产校验。包含新场景、pi 计划、启动、模型与图片声明、发送前置检查、取消、只读恢复，以及三后端启动作用域和防同交接重复启动的 172 项，另有发送回执、防重发、投影与退役的 72 项，共 244 项定向测试通过，无失败或跳过；gofmt 和差异检查通过。仅使用临时文件和绝对测试程序路径指定的本地协议夹具，没有启动真实 CLI、改变持久格式、冻结其他环境变量、扩大退出证明或开放普通跨后端切换。

第 187 单元验证（PiDeck）：新增六个 pi 本地发送后收据场景，覆盖工作目录、配置目录、可执行路径、原位修改参数、追加参数五种变化及正常控制（Go 计数含父用例共七项）。复用先发 `agent_end`、后返回 prompt 响应的真实本地协议夹具，在读取线程的事件回调内确定性修改准备作用域，不增加等待或供应商调用；修复前五种变更均被错误保存为 `accepted`，正常控制通过。修复后，原生收据读取前以及接受状态落盘的元数据锁内均复核作用域和记录路径；变化场景退役连接并保留 `delivery_unknown`，没有保存原生 entry ID，pending 和双侧 writer 持续保留。正常收据仍以原生 user entry ID 保存 `accepted`，不提前完成交接；所有场景均只发出一次 prompt，源与目标原生文件字节不变。包含上述测试、pi 投递确认、防重发、投影、退役、模型与图片声明、已绑定取消及恢复的 204 项定向测试通过，无失败或跳过；gofmt 和差异检查通过。仅使用临时文件及绝对测试程序路径指定的本地协议夹具，没有进行真实 CLI 或完整跨后端实机验收，没有改变持久格式、扩大退出证明或开放普通切换入口。

第 188 单元验证（PiDeck）：新增九个 Codex 本地发送后确认场景，覆盖工作目录、配置目录、可执行路径、原位修改参数、追加参数、原生 thread ID、原生 cwd、已登记原生路径八种变化及正常控制（Go 计数含父用例共十项）。复用先发送终态、后返回 `turn/start` 正向响应的本地协议夹具，在 `callContext` 返回前的同步协议回调内完成变更，不增加等待或生产测试钩子；修复前八种变化均被错误保存为 `completed`，正常控制通过。修复后，真实运行句柄向接受状态持久化入口提供必需检查，在元数据锁内复核准备作用域、原生路径、未退役状态及客户端绑定；不重新采集源检查或扩大旧服务省略路径时的约束。八种变化保留 `delivery_unknown`、空原生 turn ID、pending 和双侧 writer，退役连接且禁止重发；正常控制仍发布一次原生确认并完成终态投影。源文件、已预置目标文件及原请求字节保持不变；目标预置文件只用于作用域测试，不作为真实原生历史有效性的证明。包含新场景、Codex 投递确认、防重发、启动、发送前置检查、投影、退役及已绑定取消的 122 项定向测试通过，无失败或跳过；gofmt 和差异检查通过。仅使用临时文件及绝对测试程序路径指定的本地协议夹具，没有进行真实 CLI 或完整跨后端实机验收，没有改变持久格式、扩大退出证明、证明后续所有终态写入边界或开放普通切换入口。

第 189 单元验证（PiDeck）：新增十一个 Codex 已接受后的终态持久化场景，覆盖工作目录、配置目录、可执行路径、原位修改参数、追加参数、原生 thread ID、原生 cwd、已登记原生路径八种变化，以及正常完成、原生失败和原生中断三个控制（Go 计数含父用例共十二项）。复用真实本地协议子进程：等待 `accepted`，持有元数据锁，收到终态通知之后的 `test/finish` 响应，再同步变更作用域或绑定，最后放行持久化；不在原生事件路由中途更换 thread，也不使用等待猜测或生产测试钩子。修复前八种变化均被错误发布为 `completed`，三个控制通过。修复后发送入口向现有 `finishContinuationCodexProjectionWithCheck` 提供独立的终态检查，复用各次持久化前的校验；八种变化返回错误，原 `accepted` 元数据逐项保持、原生 turn ID 和 pending 保留、不追加 journal，双侧 writer 保留且禁止重发；三个控制仍恰好保存一份对应成功、失败或取消状态的快照。源检查只调用一次，源文件、预置目标文件和原请求字节不变。原有“连接退役、进程已退出而终态持久化尚未退出”的回归保持通过，未把关闭连接误作拒绝已接受工作的条件。包含新场景、Codex 回执、启动、发送前置检查、投影、退役及已绑定取消的 134 项定向测试通过，gofmt 与差异检查通过；未运行全仓测试、全量构建或供应商 CLI。目标预置文件仍只用于作用域测试，不构成真实原生历史有效性或完整跨后端验收；普通切换门禁保持关闭。

第 190 单元验证（PiDeck）：新增十个 CodeBuddy 后续持久化边界场景，覆盖实时句柄共用存储与显式离线核对、分段引用及 handoff 已落盘两个边界、运行或退出检查失效与原生文件变化，以及两个正常控制（Go 计数含父用例共十一项）。检查器读取实际持久状态后触发失效，不依赖回调次数、等待猜测或新增生产测试钩子；修复前八个失效场景均被跳过并错误清除 pending，两个正常控制通过。修复仅在保存 manifest 后及保存 handoff 后、清除 pending 前各复用一次既有 verify；失效时返回最近落盘状态，保留原生确认 ID、pending、完整 journal 和双侧 writer。运行或退出检查恢复后，显式重试仅补齐元数据且 journal 字节不变；被测试改坏的原生文件再次核对仍失败，不自动修复、重发或清除 pending。正常完成与普通只读历史重开保持通过，离线测试不启动命令；静态退出检查夹具不构成真实进程退出证明。扩展 Projection/Recovery 组合在 45 秒、Projection 组在 35 秒分别超时，未取得完整结果，尾栈分别位于 Windows 文件重命名和既有协议子进程清理；确认无遗留协议夹具后，按直接受影响的终态持久化、存储重试、附件复核及离线恢复串行验证，两批分别通过 39、75 项，共 114 项。gofmt 与差异检查通过；未运行全仓测试、全量构建或供应商 CLI，未扩大退出证明或开放普通切换入口。

第 191 单元验证（PiDeck）：新增十个共同绑定后、就绪发布前的场景，覆盖 pi、Codex、CodeBuddy 在目标分段及活动 manifest 已落盘后出现待投通知、检查期间取消和正常启动九个场景，以及检查器取消请求但返回成功的独立存储场景（Go 计数含父用例共十一项）。检查器读取实际持久状态后触发变化，不依赖回调次数、等待猜测或新增生产测试钩子；修复前七个失效场景均误发布 `target_ready`，三个正常控制通过。修复仅在共用绑定入口保存 manifest 后、发布就绪 handoff 前复用既有检查，再次核对取消；拒绝时返回已保存的目标绑定与原 `prepared` handoff，保留 pending、冻结请求和双侧 writer，已启动目标确认退出，旧 token 被修订围栏拒绝，未就绪记录不能申请发送。源文件字节保持不变，没有发送 prompt；正常启动及取消控制保持通过。新增检查使正常启动的源检查由两次增加到三次，两处旧命令冻结测试仅更新这一计数断言，原命令变化的提前拒绝、失败进程退出及显式取消断言保持。元数据、修订围栏及取消的 55 项，另有三后端启动、源与作用域复核、命令冻结和失败清理的 146 项，共 201 项定向测试通过，无失败或跳过；gofmt 与差异检查通过。仅使用临时文件和绝对测试程序路径指定的本地协议子进程，未运行全仓测试、全量构建或真实 CLI，未扩大重启后孤立进程的退出证明或开放普通切换入口。

第 192 单元验证（PiDeck）：新增六个部分绑定失败后的显式取消场景，覆盖 pi、Codex、CodeBuddy 在 manifest 已保存后源会话出现待投通知或检查期间取消（Go 计数含父用例共七项）。复用绝对测试程序路径指定的真实本地协议子进程，检查器读取实际目标绑定后触发失败；修复前六个场景均因丢失本次部分绑定回执而无法取消。修复仅将私有就绪 token 改为绑定回执，精确保留本次 manifest 写入后的完整 token，并允许该回执取消仍为 `prepared` 的精确目标绑定；不采纳任意最新修订，不改变共用存储或持久格式。旧准备 token、外来 handoff、未发布修订、缺少回执、原生绑定失配、租约占用、已有活动及调用前取消均拒绝且元数据不变；合法取消确认同一子进程退出与操作排空，恢复源段并清除 pending，保留原请求、全部分段、源与目标文件和双侧 writer。取消后拒绝新活动，重开存储结果一致，没有发送 prompt 或创建第二个目标。新场景与三后端已绑定、未绑定取消的 88 项，原退役与排空的 30 项，以及启动、绑定后证据复核、作用域和命令冻结的 146 项，三批无重叠共 264 项定向测试通过；gofmt 与差异检查通过。仅使用临时文件和本地协议夹具，未运行全仓测试、全量构建或供应商 CLI，未扩大重启后退出证明或开放普通切换入口。

第 193 单元验证（PiDeck）：新增九个取消收尾边界场景，覆盖未绑定 `prepared`、部分绑定 `prepared` 和 `target_ready` 三种状态，在取消 handoff 已落盘后退出证明失效、检查器取消请求但返回成功，以及证据不变的三个正常控制（Go 计数含父用例共十项）。检查器读取实际持久化的 `failed` 记录后触发变化，不依赖回调次数、等待猜测或生产测试钩子；修复前六个失效场景均跳过后续检查并错误清除 pending，三个正常控制通过。修复仅在共用取消入口保存 handoff 后、清除 pending 前，复用同一被动退出检查并再次核对取消信号；失效时返回最新落盘记录，原 manifest、活动绑定、pending、冻结请求和原生文件保持。旧 token 和缺少有效退出证明的显式恢复均被拒绝；提供当前完整 token 和有效证明后，只补齐元数据收尾，取消记录不再改写，原目标文件字节或文件不存在状态保持。新增场景、状态机及修订围栏的 65 项，另有三后端部分绑定、已绑定、未绑定及尚未尝试启动取消的 108 项，两批无重叠共 173 项定向测试通过；gofmt 与差异检查通过。新增场景为不启动进程的元数据夹具，其静态检查不构成真实退出证明；未运行全仓测试、全量构建或供应商 CLI，未扩大重启后退出证明或开放普通切换入口。

第 194 单元验证（PiDeck）：新增六个共同确认保存场景，覆盖 `sending` 与 `delivery_unknown` 两种起始状态下缺少 native turn ID、记录超过真实存储上限，以及正常确认两个控制（Go 计数含父用例共七项）。修复前四个拒绝场景均在磁盘保持原记录时，返回尚未落盘的 `accepted`；两个正常控制通过。修复仅在共同推进入口保存成功后更新返回的 handoff，校验或保存失败保留原错误及推进前读取的相位、确认 ID 和修订，不向调用方发布拟保存状态。拒绝场景核对 manifest 与 handoff 文件逐字不变；使用返回 token 重开存储并显式恢复，仍保持未确认，只有另行提供正向收据才能推进接受。新增场景、状态机、取消及修订围栏的 71 项，另有三后端确认保存失败、不重发、正常确认和离线恢复的 42 项，两批无重叠共 113 项定向测试通过；gofmt 与差异检查通过。新增场景使用不启动进程的元数据夹具，直接调用方回归仅使用本地协议子进程；未运行全仓测试、全量构建或供应商 CLI，未扩大真实退出证明或开放普通切换入口。

第 195 单元验证（PiDeck）：新增四个共同绑定保存场景，覆盖目标 native ID 缺失、manifest 超过真实存储上限、可读取的 handoff 修订已耗尽，以及正常绑定一个控制（Go 计数含父用例共五项）。修复前三个拒绝场景均返回未落盘的目标绑定或 `target_ready`，正常控制通过。修复仅在两次保存分别成功后更新返回快照：首次保存失败返回原 manifest 与 handoff；后一次保存失败保留已落盘的目标分段、活动 manifest 与原 `prepared` handoff，不把拟保存内容当成回执。场景核对返回值与重开存储后的完整状态一致、失败 handoff 文件逐字不变，以及首次保存失败时 manifest 逐字不变；元数据夹具可凭原 token 明确提交修正后的合法绑定，部分绑定则拒绝旧 token 和发送申请。新增场景、共同状态机、确认保存、取消及修订围栏的 76 项，另有三后端正常启动、预检、失败清理、绑定写入与就绪前的源检查，以及部分绑定后显式取消的 107 项，两批无重叠共 183 项定向测试通过；gofmt 与差异检查通过。新增场景为不启动进程的元数据夹具，修订耗尽状态通过临时记录构造，不能作为真实退出证明；直接调用方回归仅使用本地协议子进程，未运行全仓测试、全量构建或供应商 CLI，未开放普通切换入口。

第 196 单元验证（PiDeck）：新增共同收尾的六个场景，覆盖取消、已保存 `failed` 后的显式恢复、已保存 `completed` 后的终态收尾三个入口，各自包含 manifest 修订耗尽与正常保存一个控制（Go 计数含父用例共七项）。修复前三个保存拒绝场景均在磁盘保留 pending 时，返回未落盘的已清除 pending 状态；取消和失败恢复还错误返回拟恢复的源活动段，三个正常控制通过。修复仅在共同收尾保存成功后更新返回 manifest；保存失败时保留已落盘的 `failed/completed` handoff、原 manifest、pending、活动绑定和实际修订，返回原错误。场景核对返回值与重开存储的完整状态一致、被拒绝的 manifest 文件逐字不变，并确认返回 token 仍指向真实持久边界；失败恢复不能越过原保存错误，通用恢复也不能收尾 `completed`。新增场景、共同状态机、绑定与确认保存、取消及修订围栏的 83 项，另有三后端终态投影、保存重试、离线恢复、已绑定取消及部分绑定取消的 65 项，两批无重叠共 148 项定向测试通过；gofmt 与差异检查通过。新增场景使用不启动进程的元数据夹具，修订耗尽及已保存终态通过临时记录构造，不构成原生终态或真实退出证明；直接调用方回归仅使用本地协议子进程，未运行全仓测试、全量构建或供应商 CLI，未开放普通切换入口。

第 197 单元验证（PiDeck）：新增共同恢复的四个场景，覆盖已保存目标绑定但 handoff 仍为 `prepared`、已进入 `sending` 两个起点，各自包含 handoff 修订耗尽与正常保存一个控制（Go 计数含父用例共五项）。修复前两个保存拒绝场景分别返回未落盘的 `target_ready` 和 `delivery_unknown`，两个正常控制通过。修复仅在恢复保存成功后更新返回 handoff；保存失败保留恢复前的完整持久快照和原错误。场景核对返回值与重开存储的完整状态一致、manifest 文件逐字不变、保存拒绝时 handoff 文件逐字不变；失败后重开仍要求退出证明，有效证明也不能越过原保存错误，成功保存则拒绝旧 token，使用当前 token 重复显式恢复保持稳定。新增场景、共同状态机、收尾、绑定与确认保存、取消及修订围栏的 88 项，另有三后端确认保存失败后停止发送者并恢复、writer 恢复不能中断活动所有者的 4 项，两批无重叠共 92 项定向测试通过；gofmt 与差异检查通过。新增场景使用不启动进程的元数据夹具，修订耗尽通过临时合法记录构造，不构成真实退出证明；直接调用方回归仅使用本地协议子进程，未运行全仓测试、全量构建或供应商 CLI，未开放普通切换入口。

第 198 单元验证（PiDeck）：新增共同取消保存的六个场景，覆盖尚未绑定的 `prepared`、已保存目标绑定但仍为 `prepared`、`target_ready` 三个起点，各自包含 handoff 修订耗尽与正常保存一个控制（Go 计数含父用例共七项）。修复前三个保存拒绝场景均返回未落盘的 `failed`，三个正常控制通过。修复仅在取消记录保存成功后更新返回 handoff；保存失败保留原持久快照、pending、活动绑定和原错误，不继续收尾。场景核对返回值与重开存储的完整状态一致，保存拒绝时 manifest 与 handoff 文件逐字不变；失败后重开仍要求退出证明，有效证明也不能越过原保存错误，正常保存仍恢复源段并保留原请求和分段。新增场景、共同状态机、恢复、收尾、绑定与确认保存、取消及修订围栏的 95 项，另有三后端已绑定、未绑定及部分绑定的未发送取消、未启动回执和启动准入边界的 119 项，两批无重叠共 214 项定向测试通过；gofmt 与差异检查通过。新增场景使用不启动进程的元数据夹具，修订耗尽通过临时合法记录构造，不构成真实退出证明；直接调用方回归仅使用本地协议子进程，未运行全仓测试、全量构建或供应商 CLI，未开放普通切换入口。

第 199 单元验证（PiDeck）：新增共同准备的三个场景，覆盖 handoff 记录超出真实存储上限、handoff 已保存而 manifest 修订耗尽、正常发布一个控制（Go 计数含父用例共四项）。修复前两个保存拒绝场景分别返回未落盘的 handoff、未落盘的 pending 引用，正常控制通过。修复仅在对应保存成功后更新返回快照；首次保存失败返回原 manifest 与空 handoff，第二次保存失败保留已落盘的孤立 handoff、原 manifest 和实际修订，返回原错误。场景核对重开存储后的完整状态及 manifest 文件逐字不变，确认失败发布不能通过通用恢复变为待处理切换，同一 ID 的孤立 handoff 也不能被准备重试覆盖；正常发布仍保存两份记录的准确修订。新增场景、共同状态机、取消、恢复、收尾、绑定与确认保存及修订围栏的 99 项，另有实际 pi 源准备、首次接管、同步历史、附件冻结、实时证据检查与显式重试的 125 项，两批无重叠共 224 项定向测试通过；gofmt 与差异检查通过。新增场景使用不启动进程的元数据夹具，记录上限与修订耗尽不构成真实退出证明；直接调用方回归仅使用本地协议子进程，未运行全仓测试、全量构建或供应商 CLI，未开放普通切换入口。

第 200 单元验证（PiDeck）：新增共同发送认领保存的两个场景，覆盖 `target_ready` 起点的 handoff 修订耗尽与正常认领一个控制（Go 计数含父用例共三项）。修复前保存拒绝场景返回未落盘的 `sending`，正常控制通过。修复仅在 handoff 保存成功后更新返回快照；保存失败保留原持久相位、完整状态、实际修订和原错误。场景核对返回值与重开存储的完整状态一致，manifest 文件逐字不变，handoff 仅成功认领时改变；保存失败后仍不能跳过原生 writer 与当前源运行检查，正常认领仍拒绝旧 token 和重复认领。新增场景、此前保存失败边界、共同状态机、writer 与修订围栏的 129 项，另有三后端首次发送准入、原生收据确认、保存失败退役与防重发的 58 项，两批无重叠共 187 项定向测试通过；gofmt 与差异检查通过。新增场景使用不启动进程的元数据夹具，修订耗尽不构成真实退出证明；直接调用方回归仅使用本地协议子进程，未运行全仓测试、全量构建或供应商 CLI，未开放普通切换入口。

第 201 单元验证（PiDeck）：新增三后端终态投影保存的九个场景，各覆盖 manifest 修订耗尽、handoff 修订耗尽和正常保存一个控制（Go 计数含父用例共十项）。修复前六个保存拒绝场景返回未落盘的目标引用或 `completed`，三个正常控制通过。修复仅在三个投影提交入口的六处保存成功后更新返回快照，保留原检查、保存顺序与错误；首次保存失败返回原持久状态，第二次保存失败保留已落盘的目标引用及原 handoff、pending。场景核对返回值与重开存储的完整状态一致、正常修订准确、拒绝写入的记录逐字不变，投影日志只有一轮；使用当前 token 重开存储并显式重试只返回原保存错误，不重复追加日志。pi 与 CodeBuddy 场景同时核对源和目标原生文件、协议命令记录逐字不变；Codex 场景使用已有归属事件快照的存储夹具，不启动原生进程。一组扩大投影范围的回归在工具 55 秒截止时未取得完整结果，不计为通过；确认没有本轮测试进程遗留后拆分验证，新增十项、pi 十一项、CodeBuddy 二十二项、Codex 三十二项，四批无重叠共 75 项定向测试通过；gofmt 与差异检查通过。修订边界仅通过临时合法记录构造，不构成真实进程退出证明；本轮未运行全仓测试、全量构建或供应商 CLI，未开放普通切换入口。

第 202 单元验证（PiDeck）：新增 pi 历史同步保存的八个场景，覆盖空显示分段、追加原生轮次、journal 已保存而 manifest 尚未发布、仅补模型四种起点，各包含 manifest 修订耗尽和正常保存一个控制（Go 计数含父用例共九项）。修复前四个保存拒绝场景返回未落盘的分段首末引用或模型，四个正常控制通过。修复只在独立分段切片中构造待存快照，保存成功后才更新返回 manifest；保存失败保留原持久状态和原错误，不返回可用源观察。场景核对返回值与重开存储后的完整状态一致，正常修订和源观察有效，拒绝保存时 manifest 文件逐字不变；journal 只追加缺少的完整轮次，既有前缀不重写。使用当前修订重开存储并显式重试后，manifest、journal 与原生文件逐字不变，不重复导入历史。新增场景、既有同步、前缀恢复、源历史边界与实际交接准备的 98 项定向测试通过；gofmt 与差异检查通过。新增场景只读写本地临时 version 3 原生历史及合法元数据，不启动进程或调用供应商；修订耗尽不构成退出证明。本轮未运行全仓测试、全量构建或供应商 CLI，未开放普通切换入口。

第 203 单元验证（PiDeck）：普通历史读取在每段分页结束后核对已提交的首末轮引用，缺失时返回分段冲突及可读历史，不回填原生文件、不修复或截断投影。新增单页两轮和跨页 129 轮各六种情形：完整行截短末轮、空日志、首轮引用不符，以及正常历史、未发布的后续日志、尚未发布首末引用的日志，共十二个场景（Go 计数含父用例十三项）；修复前六个不完整或不符场景被错误接受，六个正常控制通过。修复后保留可读轮次的内容和原始来源，允许物理 journal 超前于已提交末轮；每种情形重开存储读取两次，核对结果稳定、manifest 与 journal 逐字不变。原跨页身份夹具补入其实际首末轮引用，保留跨页读取及来源身份稳定性的原断言。普通加载、历史读取和三后端正常终态投影共 56 项定向测试通过，gofmt 与差异检查通过；未运行全仓测试或全量构建，未进行供应商 CLI 实机或完整切换验收，普通切换入口与未核实后台覆盖门禁保持关闭。

## 9. 最终验收

以下是未来实现的验收标准，不是本次已通过的测试。验收记录应保存脱敏逻辑 ID、分段/native ID 对照、后端版本、cwd/profile 作用域、关键截图和失败恢复结果。

| 编号 | 场景与动作 | 通过标准 |
| --- | --- | --- |
| A1 | 新建普通 pi 会话聊 3 轮，切 Codex 聊 2 轮，切 CodeBuddy 聊 2 轮，再切 pi 聊 2 轮 | 逻辑 ID、标签页、父关系不变；4 个原生分段、9 个实际用户轮次各显示一次；分隔正确；历史交接不被计为额外用户轮次 |
| A2 | 第一轮说明一个可验证事实，切后端后询问；再用超预算历史复测 | 交接包可核查且目标能使用已传事实；新请求完整；省略明确。确定性通过项是包内容/来源/预算；模型是否正确回答另记实机结果 |
| A3 | 每次切换后关闭重开 PiDeck，并从普通列表、原 tab、父子树入口打开 | 仍加载同一个普通会话；分段顺序与后端归属不变；只恢复当前原生 ID，无重复交接 |
| A4 | 原生扫描先到、manifest 先到、ACP 归档先到；启动时同时新建会话 | 结果一致；绑定原生记录不另增重复列表行；新建会话不丢失、不被旧状态覆盖 |
| A5 | 已有 pi 父子/fork 树、多个兄弟 Agent 会话；只对其中一条切换 | 各自历史和 ID 独立，树关系不变；分段不成为新子节点；父原生引用正确归入逻辑 ID |
| A6 | 固定编排 worker、运行中、准备中、等待权限、停止中，或源后端有原生子任务/待投递完成通知/自动续接；从 UI/HTTP/自动化尝试切换 | 实际执行入口全部拒绝；任务模型、凭证、输入与运行实例不变；没有竞态绕过；其他独立 Agent 会话继续正常工作 |
| A7 | 选择后端后取消、改选；目标未安装、认证失败、工作目录不合法 | 仅选择后端、尚未点击发送时不创建目标原生会话；点击发送后的准备失败仍保留原会话、草稿/本轮附件 |
| A8 | 在 prepared、target_ready、sending、accepted 各阶段注入进程退出或断线 | 可证明未发送的恢复/取消正确；未知发送不自动重发或自动 fallback；已接受请求不会重复执行 |
| A9 | 切换后源 pi/ACP 迟到回复、旧 history 回调；目标恢复回放含交接包装的首条 prompt | 事件只归原段或被丢弃；不污染目标；目标原生历史不覆盖其他段；凭交接记录核对后还原用户原文，无重复轮次 |
| A10 | 用同一 cwd/home/profile 打开 pi、Codex、CodeBuddy 原生客户端 | 分别记录原生落盘、列表发现、指定 ID 恢复、交接历史读入和原生续聊结果；能打开对应原生分段，交接与后续轮次可见，并可在退出 PiDeck 写实例后续聊；仅投影/文件/索引存在不算全部通过 |
| A11 | 不同 profile/home、同 native ID、不同 cwd/执行目标 | 不误合并、不误恢复、不跨账号读取；配置改变后失配明确提示 |
| A12 | 历史超过旧 ACP 8 MiB 上限，含长工具输出、中文截断、图片/文件 | PiDeck 保存的历史可分页恢复、无静默截断；缺失可见；交接含来源/遗漏/包装的总字节数不超限，UTF-8 有效，长文本摘录有标记；不自动重发旧附件 |
| A13 | 原生文件删除/不可恢复、投影损坏、manifest 未知版本、写盘失败 | 不静默换 SID、不覆盖源数据；能读部分保留；失败不发送；不把投影显示当上下文已恢复 |
| A14 | 活动段被原生客户端追加；已封存段被外部追加；两个 PiDeck 写实例竞争 | 继续前核对新尾部；封存段不被悄悄重排；自身写实例互斥；无法协调的外部变化阻止发送并给出明确处理入口 |
| A15 | 旧 pi、原生 Codex、ACP 档案、草稿、旧关联会话；从未使用新切换 | 全部沿现有普通加载继续工作；不产生批量迁移或新文件；原有关联交接能力保留 |
| A16 | 手机/Web 浏览与允许的切换/发送请求 | 看到相同逻辑会话和分段；由宿主执行门禁与后端操作；不引入客户端桌面依赖 |
| A17 | 存在清空/新上下文边界后再切换，或改了目标权限配置 | 交接不复活边界前历史；核对目标实际权限与指令，源 approval、转换器硬编码权限不迁移 |
| A18 | 源历史有工具调用/结果、分支、被中断且结果未知的调用 | 显示与交接保持来源和分支边界，工具结果摘录注明出处；丢失/未知有标识；不把孤立结果伪造成完整调用，不补造成功/失败或宣称副作用回滚 |

自动化最窄验证应覆盖新存储、预算选择、事务恢复、身份归并和直接受影响的加载/树/发送测试；NSGo 测试按仓库要求串行。实机验证只运行涉及的桌面目标与后端，不以全仓编译代替行为验收。

功能完成的判定：A1–A18 的适用项有证据，未支持的后端/执行目标明确禁用或标记；三个原生客户端均通过 A10 后，才可以对用户承诺 pi、Codex、CodeBuddy 三方可见的同会话切换。不能以选择器可切换或 PiDeck 内历史看起来连续作为完成依据。
