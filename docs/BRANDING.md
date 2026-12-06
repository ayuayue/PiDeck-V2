# Pinica 品牌与兼容策略

[返回首页](../README.md) · [开发与发布](DEVELOPMENT.md) · [整理数据](USER-GUIDE.md#整理数据)

## 名称与定位

- **Pinica** 是产品名称，取代面向用户的 PiDeck / PiDeck V2 称呼。
- 命名灵感是把“莫妮卡”（Monica）的“莫”替换为 pi，形成 **Monica→Pinica** 的自创品牌名。
- 吉祥物称为 **Pinica 小猫**，用于品牌形象与图标；矢量源文件见 [assets/pinica.svg](../assets/pinica.svg)。
- 产品以本地 pi 为底座，接入 pi RPC、ACP 与原生 Codex App Server，围绕多 Agent 会话管理、切换和桌面编排组织工作。

当前支持通过关联会话准备可编辑的交接草稿，由用户检查后发送；这不保证同一逻辑会话跨 Agent 无损接管。
桌面编排提供固定工作流和步骤结果；可持久恢复、动态拆解与调度的 durable 编排仍在规划中，不能作为当前已交付能力宣传。

新文案使用 Pinica；旧版本对照、历史验收记录和协议字面值保留其原名。已有截图可以继续用于说明布局，但须标注为旧品牌截图，不代表新品牌界面验收。

## Pinica 小猫与品牌资产

Pinica 小猫标识采用向右迈步、尾巴向上卷起的无五官猫剪影。`assets/pinica.svg` 是可编辑的矢量母版，不使用概念图的位图裁切作为正式图标。

在仓库根目录执行 `go run ./scripts/iconassets`，生成 `assets/Icon.png`、`assets/Icon-windows.png`、`assets/Icon.ico`、`assets/logo.png`、`assets/tray.png` 和 `assets/tray-logo.png`。主标使用黑白配色；通知区使用铜色猫轮廓，macOS 菜单栏使用透明底模板字形。

生成器使用现有 Go 图像依赖；`scripts/icons.py` 仅转调生成器，无需 Pillow。修改母版后重新生成并运行 `go tool nsgo test ./assets ./scripts/iconassets`，核对生成一致性、尺寸、透明度和 ICO 各尺寸。图标资产检查不代表各平台安装与真实托盘显示已经验收。

应用内默认使用 Pinica 小猫，既有 pi TUI、经典和自定义标识的显式选择保留，不强制覆盖用户品牌设置。

## 版本与发布状态

**1.0.0 是新品牌 Pinica 的首个版本，安装包尚未发布。** 文档与源码中的名称、版本变更不等于已经发布、签名或完成平台安装验收。

旧原生版安装可能使用 `2.0.0`；重置为 `1.0.0` 是新品牌的产品版本起点，不代表回退用户数据格式，也不修改插件或协议的版本字段。
后续发布、标签和分发需单独执行；本次品牌文档变更不创建标签或发布产物。

## 源码仓库与下载通道

源码仓库为 <https://github.com/ayuayue/PiDeck-V2>，Git origin 为 `https://github.com/ayuayue/PiDeck-V2.git`，默认分支为 `main`。
不再将本仓库描述为与 Electron 版共享仓库的 `nsgo` 分支。历史工作流或发布标签中出现的 `nsgo` 需按其实际配置理解，不能据此选择 PR 目标分支。

**源码仓库地址与更新供给地址分别保留各自用途。** 下载和更新继续使用旧仓库中的两个固定通道：

| 通道 | Feed 基址 | 发布与附件入口 |
| --- | --- | --- |
| 稳定版 | `https://github.com/ayuayue/PiDeck/releases/download/nsgo-stable/` | [nsgo-stable](https://github.com/ayuayue/PiDeck/releases/tag/nsgo-stable) |
| Dev 版 | `https://github.com/ayuayue/PiDeck/releases/download/nsgo-dev/` | [nsgo-dev](https://github.com/ayuayue/PiDeck/releases/tag/nsgo-dev) |

各平台的 `appcast-<目标>.xml` 与安装附件位于对应通道。品牌变更不把这些 URL 改到 `PiDeck-V2`，也不保证通道中已存在 Pinica 包。

## 本次保留的兼容标识

| 范围 | 保留策略 |
| --- | --- |
| 应用 ID | 稳定版 `dev.nsgo.pideckv2`、Dev 版 `dev.nsgo.pideckv2.dev`；通道间仍是独立安装与数据 |
| 环境变量与 CLI | `PIDECK_V2_*`、现有 `PIDECK_ADDR` / `PIDECK_TOKEN` 和 `cmd/pideck` 等入口不随展示名称改名 |
| 数据位置 | 既有应用数据目录、pi 配置与会话位置不搬迁；Windows 默认 `%APPDATA%\dev.nsgo.pideckv2`，Dev 版追加 `.dev`；`PIDECK_V2_HOME` 仍可覆盖 |
| URL scheme | `pideck-v2` / `pideck-v2-dev` 保留，已有深度链接继续使用这些协议名 |
| 插件契约 | `runtime: "pideck-v2"`、清单版本及插件 ID 不因品牌改名而迁移 |
| MCP 与远程协议 | 已有 MCP server / tool 名称及协议头（如 `X-PiDeck-Token`）保留，不按产品名批量替换 |
| 更新签名 | `nsgo.yaml` 的更新公钥与 `updates.pub` 保留；发布继续使用配对私钥，不重新生成密钥来消除构建提示 |
| 下载与更新源 | 上述 `nsgo-stable` / `nsgo-dev` feed 与旧 Releases 供给 URL 保留 |

这些名称仍会出现在配置、路径、工具和错误信息中。显示名称变更不构成数据迁移或凭据迁移；既有 Electron 数据导入行为仍按[使用指南](USER-GUIDE.md#整理数据)执行。

## 旧安装如何进入 Pinica

NSGo 更新器优先比较 appcast 的构建版本（`sparkle:version`）；当前安装没有独立构建号时才回退到产品版本。Windows / macOS 的 Sparkle 系列更新器也按更新清单中的版本决定是否提示。因此将 `2.0.0` 重置为 `1.0.0` 可能不被旧安装视为更新，本次不绕过比较或签名校验。**首个 Pinica 安装包发布后，旧用户应准备手动下载并安装对应通道、平台与架构的包。** 目前不应为尝试新品牌而卸载现有应用。

安装前：

1. 停止需要保存的任务，正常退出应用，再备份既有应用数据目录、pi 配置与会话，以及项目文件。使用编排候选时还需保留项目 Git 仓库及其公共目录，详见[使用指南](USER-GUIDE.md)。
2. 设置导出只能覆盖其声明范围，不是完整备份，也可能包含凭据；妥善保管备份与密钥。
3. 核对新包的应用 ID、通道和签名身份。应用 ID、更新签名公钥及平台签名应保持连续；只有 ID 相同并不足以证明可以覆盖安装。

| 平台或场景 | 安装边界 |
| --- | --- |
| Windows / macOS / Linux | 使用原通道对应的安装方式并满足签名、权限与安装器条件；手动安装后的数据沿用仍需实际验证，不承诺全部平台无缝覆盖 |
| Android 等移动平台 | 系统会检查包名、签名与构建版本；较低 `versionCode` 可能被拒绝，即使产品版本已改为 `1.0.0` 且签名一致也不保证可覆盖 |
| iOS | 受应用身份、签名和分发渠道限制；版本与构建号是否允许安装需按实际分发方式验收 |
| Web | 刷新桌面提供的页面；相同站点来源下保留浏览器本地记录，换域名、端口或清除站点数据另论 |

若系统拒绝覆盖，保留现有安装和备份，等待满足系统要求的安装包或明确的数据迁移方案。**不要用先卸载再安装绕过限制**：卸载可能删除本机数据，系统备份也不能保证恢复。

安装后先核对存储位置、项目、会话、设置和凭据，再决定是否继续使用。需要回退时按备份与对应平台的安装规则处理，保留完整备份，不依赖自动降级或自动恢复承诺。
