# Pinica 品牌与兼容策略

[返回首页](../README.md) · [开发与发布](DEVELOPMENT.md) · [整理数据](USER-GUIDE.md#整理数据)

## 名称与定位

- **Pinica** 是产品名称，取代面向用户的 PiDeck / PiDeck V2 称呼。
- 产品以本地 pi 为底座，接入 pi RPC、ACP 与原生 Codex App Server，围绕多 Agent 会话管理、切换和桌面编排组织工作。

当前支持通过关联会话准备可编辑的交接草稿，由用户检查后发送；这不保证同一逻辑会话跨 Agent 无损接管。
桌面编排提供固定工作流和步骤结果；可持久恢复、动态拆解与调度的 durable 编排仍在规划中，不能作为当前已交付能力宣传。

新文案使用 Pinica；旧版本对照、历史验收记录和协议字面值保留其原名。
文档中的当前界面截图应从隔离的开发实例采集，使用演示内容，不包含真实会话、凭据或连接令牌。

## 图标资产

Pinica 小猫标识采用向右迈步、尾巴向上卷起的无五官猫剪影。`assets/pinica.svg` 是可编辑的矢量母版，不使用概念图的位图裁切作为正式图标。

在仓库根目录执行 `go run ./scripts/iconassets`，生成 `assets/Icon.png`、`assets/Icon-windows.png`、`assets/Icon.ico`、`assets/logo.png`、`assets/tray.png` 和 `assets/tray-logo.png`。主标使用黑白配色；通知区使用铜色猫轮廓，macOS 菜单栏使用透明底模板字形。

生成器使用现有 Go 图像依赖；`scripts/icons.py` 仅转调生成器，无需 Pillow。修改母版后重新生成并运行 `go tool nsgo test ./assets ./scripts/iconassets`，核对生成一致性、尺寸、透明度和 ICO 各尺寸。图标资产检查不代表各平台安装与真实托盘显示已经验收。

应用内默认使用 Pinica 小猫，既有 pi TUI、经典和自定义标识的显式选择保留，不强制覆盖用户品牌设置。

## 版本与发布状态

**当前源码版本为 `1.0.0`，安装包尚未发布。** 文档与源码中的名称、版本变更不等于已经发布、签名或完成平台安装验收。

旧原生版安装可能使用 `2.0.0`；重置为 `1.0.0` 是新品牌的产品版本起点，不代表回退用户数据格式，也不修改插件或协议的版本字段。
后续发布、标签和分发需单独执行；本次品牌文档变更不创建标签或发布产物。

## 源码仓库与下载通道

源码仓库为 <https://github.com/ayuayue/pinica>，Git origin 为 `https://github.com/ayuayue/pinica.git`，默认分支为 `main`。
不再将本仓库描述为与 Electron 版共享仓库的 `nsgo` 分支。历史工作流或发布标签中出现的 `nsgo` 需按其实际配置理解，不能据此选择 PR 目标分支。

**源码仓库地址与更新供给地址分别保留各自用途。** 下载和更新继续使用旧仓库中的两个固定通道：

| 通道 | Feed 基址 | 发布与附件入口 |
| --- | --- | --- |
| 稳定版 | `https://github.com/ayuayue/PiDeck/releases/download/nsgo-stable/` | [nsgo-stable](https://github.com/ayuayue/PiDeck/releases/tag/nsgo-stable) |
| Dev 版 | `https://github.com/ayuayue/PiDeck/releases/download/nsgo-dev/` | [nsgo-dev](https://github.com/ayuayue/PiDeck/releases/tag/nsgo-dev) |

各平台的 `appcast-<目标>.xml` 与安装附件位于对应通道。这些 URL 不随源码仓库改名而自动改变，也不保证通道中已存在 Pinica 包。

## 应用身份与兼容标识

| 范围 | 保留策略 |
| --- | --- |
| 应用 ID | 稳定版 `app.pinica`、Dev 版 `app.pinica.dev`；与旧 PiDeck 的安装、快捷方式、通知和 Windows 应用分组独立，通道间也是独立安装 |
| 环境变量与 CLI | `PIDECK_V2_*`、现有 `PIDECK_ADDR` / `PIDECK_TOKEN` 和 `cmd/pideck` 等入口不随展示名称改名 |
| 数据位置 | 桌面业务数据改用 `pinica` / `pinica-dev`，首次启动按下述规则复制原生版旧目录；`PIDECK_V2_HOME` 保持显式覆盖语义；pi 自己的配置与共享会话不搬迁 |
| URL scheme | `pideck-v2` / `pideck-v2-dev` 保留，已有深度链接继续使用这些协议名 |
| 插件契约 | `runtime: "pideck-v2"`、清单版本及插件 ID 不因品牌改名而迁移 |
| MCP 与远程协议 | 已有 MCP server / tool 名称及协议头（如 `X-PiDeck-Token`）保留，不按产品名批量替换 |
| 更新签名 | `nsgo.yaml` 的更新公钥与 `updates.pub` 保留；发布继续使用配对私钥，不重新生成密钥来消除构建提示 |
| 下载与更新源 | 上述 `nsgo-stable` / `nsgo-dev` feed 与旧 Releases 供给 URL 保留 |
| PostHog | 继续使用原统计项目；新事件 `app=pinica`、`app_name=Pinica`，事件名、匿名安装 ID 和用户开关沿用，历史事件不改写 |

这些技术标识仍会出现在配置、工具和错误信息中。目录调整不修改配置文件格式或凭据语义；既有 Electron 元数据导入与本节的原生版目录复制是两种不同操作。

## 安装目录与业务数据目录

| 平台 | 稳定版业务数据 | Dev 版业务数据 |
| --- | --- | --- |
| Windows | `%APPDATA%\pinica` | `%APPDATA%\pinica-dev` |
| macOS | `~/Library/Application Support/pinica` | `~/Library/Application Support/pinica-dev` |
| Linux | `$XDG_DATA_HOME/pinica`，未设置时为 `~/.local/share/pinica` | 同级 `pinica-dev` |

Windows **全新安装**默认进入 `%LOCALAPPDATA%\Programs\Pinica`（Dev 为 `Pinica Dev`）。新应用 ID 不沿用旧 PiDeck 的安装登记；已有同一 Pinica ID 的安装仍以其注册表位置为准。早期使用旧 ID 安装的 Pinica 可能留在 `Programs\PiDeck`，旧 EXE 和快捷方式不会自动删除。新包可独立安装到默认目录，或使用最终参数 `/D=<完整安装目录>` 指定位置；这是安装目录，不是业务数据目录。先正常退出旧应用并备份，不要通过卸载删除旧数据。macOS / Linux 的程序位置由所选安装方式决定。

旧 PiDeck 与新 Pinica 若共用应用 ID，旧快捷方式可能让 Windows 继续关联旧名称或图标。新包使用独立 ID，EXE、运行窗口和快捷方式都使用新的猫形图标。旧安装与快捷方式保留；安装后核对启动的是新目录下的 Pinica，不以清空系统图标缓存替代身份修复。

第一次以默认业务路径启动时，先退出所有旧应用（包括托盘和开发实例）。应用在后台把对应的 `dev.nsgo.pideckv2` / `.dev` 原生数据目录复制到新目录，然后才打开存储：

- 旧目录和文件保留，不自动清理；新目录已经存在时以新目录为准，不覆盖、不合并旧数据。
- 显式设置 `PIDECK_V2_HOME` 时不进行目录映射或这项自动复制，可继续使用独立测试环境或原位置。
- 使用专属迁移锁和 `.pinica-migration-incomplete-v1` 标记；复制失败、中途退出、特殊文件或符号链接会阻断这项迁移，不把半份数据当作全新配置继续启动。阻断时窗口显示启动失败页（数据目录、原因和可复制的错误），不会带着半份状态进入工作台。
- 若提示迁移中断，先退出全部相关进程，保留并核对旧目录、失败的新目录及同级 `<新目录>.migration-v1.lock`。核实这份新目录只是没搬完的副本后，可用启动失败页的「重新迁移」删掉它和锁再重试；该操作只清理这个未完成的副本，不读取或改动旧目录。其他情况下将失败的新目录和锁另存备份后再重试；不要只移除标记就打开半份数据。也可在核对后临时用 `PIDECK_V2_HOME` 指向原目录回退。迁移不能替代完整备份，也不保证识别所有其他进程的并行写入。
- 数据内已有的绝对附件路径、Git worktree 引用等不做字符串改写；旧目录、项目仓库和外部附件仍须保留。设置导出不是这些内容的完整备份。

WSL / SSH **新会话**写入远端 `~/.pinica/sessions`；继续扫描和读取 `~/.pideck-v2/sessions` 中的旧会话，不自动搬动远端文件。删除已确认的会话时仍移入其所属根目录的 `trash/`，不越界处理其他项目文件。

应用 ID 已独立。NSGo 的框架基础状态、缓存和日志改用 `app.pinica` / `app.pinica.dev` 对应的目录，不从旧框架目录复制这些状态；工作台业务存储仍映射到既有 `pinica` / `pinica-dev`，没有搬动现有业务数据。第一次需要旧原生业务数据复制时仍明确读取旧 `dev.nsgo.pideckv2` / `.dev` 目录，不把新框架目录当作迁移来源。不要同时运行使用同一业务目录的早期 Pinica 与新 Pinica；应用 ID 不同后它们的框架单实例限制也独立。此次代码变更没有实际执行用户数据迁移、安装或设备验收。

## 旧安装如何进入 Pinica

NSGo 更新器优先比较 appcast 的构建版本（`sparkle:version`）；当前安装没有独立构建号时才回退到产品版本。Windows / macOS 的 Sparkle 系列更新器也按更新清单中的版本决定是否提示。因此将 `2.0.0` 重置为 `1.0.0` 可能不被旧安装视为更新，本次不绕过比较或签名校验。**独立 ID 的首个 Pinica 安装包发布后，旧用户需手动下载并按新应用安装对应通道、平台与架构的包。** 不依赖旧 PiDeck 自动覆盖升级，不应为尝试新品牌而卸载现有应用。

安装前：

1. 停止需要保存的任务，正常退出应用，再备份既有应用数据目录、pi 配置与会话，以及项目文件。使用编排候选时还需保留项目 Git 仓库及其公共目录，详见[使用指南](USER-GUIDE.md)。
2. 设置导出只能覆盖其声明范围，不是完整备份，也可能包含凭据；妥善保管备份与密钥。
3. 核对新包的应用 ID、通道和签名身份。新 Pinica 使用上述独立 ID，不作为旧 PiDeck 的同 ID 更新；现有更新公钥保留。签名和分发身份仍须按新应用核对。

| 平台或场景 | 安装边界 |
| --- | --- |
| Windows / macOS / Linux | 独立 ID 的 Pinica 按新应用安装；手动安装后的业务数据沿用仍需实际验证，不自动删除或覆盖旧安装 |
| Android 等移动平台 | 新包名是独立应用，不会覆盖旧 PiDeck 的私有沙箱；本次桌面业务目录映射不迁移移动端沙箱，设备数据需另外备份与验收 |
| iOS | 受应用身份、签名和分发渠道限制；版本与构建号是否允许安装需按实际分发方式验收 |
| Web | 刷新桌面提供的页面；相同站点来源下保留浏览器本地记录，换域名、端口或清除站点数据另论 |

若系统拒绝覆盖，保留现有安装和备份，等待满足系统要求的安装包或明确的数据迁移方案。**不要用先卸载再安装绕过限制**：卸载可能删除本机数据，系统备份也不能保证恢复。

安装后先核对存储位置、项目、会话、设置和凭据，再决定是否继续使用。需要回退时按备份与对应平台的安装规则处理，保留完整备份，不依赖自动降级或自动恢复承诺。
