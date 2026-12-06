<p align="center">
  <img src="assets/logo.png" width="128" alt="Pinica 应用图标">
</p>

<h1 align="center">Pinica</h1>

<p align="center">以本地 pi 为底座的多 Agent 桌面工作台</p>

<p align="center">
  <a href="#快速上手">快速上手</a> ·
  <a href="#下载">下载</a> ·
  <a href="docs/USER-GUIDE.md">使用指南</a> ·
  <a href="docs/ROADMAP.md">路线图</a>
</p>

Pinica 把项目、会话、文件和工具放在同一个桌面工作区。
你可以使用 pi RPC、ACP 或原生 Codex App Server，管理不同 Agent 的会话，在任务之间切换，并按固定工作流组织实现与评审。

吉祥物是 **Pinica 小猫**。名称灵感是把“莫妮卡”（Monica）的“莫”替换为 pi，形成 Monica→Pinica 的自创品牌名。**1.0.0 是 Pinica 新品牌的首个版本，安装包尚未发布。**
名称变化与旧安装的兼容策略见[品牌说明](docs/BRANDING.md)。

<p align="center">
  <img src="assets/screenshot.png" width="960" alt="旧品牌 PiDeck 桌面工作台截图">
</p>

<p align="center"><em>以上为旧品牌 PiDeck 截图，用于展示工作区布局，并非 Pinica 新界面截图。</em></p>

## 在一个工作区里推进任务

- **项目与会话**：统一浏览本机、WSL、SSH 项目，搜索、分组、置顶和归档会话；活动列表集中显示运行中与待确认任务。
- **多 Agent 切换**：发现已有 CLI 历史，通过支持的后端继续对话；也可建立关联会话，准备交接草稿。
- **桌面编排**：为固定工作流的实现、评审和汇总步骤选择 Agent，查看步骤结果与候选提交，打开 worker 会话或取消运行。
- **开发工具**：文件树、分屏编辑与预览、Git 差异和提交、终端与评审面板都围绕当前项目工作。
- **模型与扩展**：管理 pi 的模型、凭据、技能、扩展、提示词，以及应用主题、键位和声明式插件。
- **手机与 Web**：连接仍在运行的桌面宿主，查看会话、发消息、处理审批与操作项目文件。
- **七种界面语言**：简体中文、繁体中文、英语、法语、日语、韩语与俄语。

### 三种 Agent 接入方式

| 接入 | 用途 | 运行条件 |
| --- | --- | --- |
| pi RPC | 本地 pi 会话、模型与扩展生态 | 安装 pi，能在目标运行环境找到 `pi` |
| ACP | 通过统一协议使用不同 Agent CLI | 安装对应 CLI，并完成各自登录与配置 |
| 原生 Codex App Server | 直接使用 Codex 的原生会话能力 | 本机安装并配置 Codex CLI |

后端实际支持的模型、权限和恢复能力由对应 Agent 决定。
开始发送后，会话继续由原后端拥有；跨 Agent 交接会创建关联会话，交接内容是**可编辑草稿**，由你检查后发送。
这不保证同一逻辑会话跨 Agent 无损接管。可持久恢复、动态拆解与调度的 durable 编排仍是规划，当前提供的是固定工作流。

## 快速上手

### 1. 准备 Agent

使用 pi 时，先安装 [pi](https://github.com/badlogic/pi-mono)，完成模型或账号配置，再在终端确认：

```sh
pi --version
```

使用 ACP 或原生 Codex 时，先安装相应 CLI，并在终端完成登录。
基于 `npx` 的 ACP 预设首次运行还需要 Node.js 和网络；应用内可检测与管理预设。

### 2. 打开项目并发送第一条消息

1. 打开应用，选择一个项目文件夹；不绑定项目时可使用「直接对话」。
2. 新建会话，在第一条消息前选择 pi、原生 Codex 或 ACP 预设，再选择模型与思考等级。
3. 输入任务并确认项目信任；在对话中查看工具过程，按提示处理问题或权限确认。
4. 需要并行处理时新建另一会话；需要交接时检查关联会话的草稿，选择发送。

具体操作和已知限制见[使用指南](docs/USER-GUIDE.md)。

### 3. 从源码运行

当前源码仓库为 `ayuayue/pinica`，默认分支为 `main`：

```sh
git clone --branch main https://github.com/ayuayue/pinica.git
cd pinica
go run ./scripts dev
```

Go 与 NSGo 版本以 [go.mod](go.mod) 为准。桌面原生依赖、单目标打包和移动端开发见[开发指南](docs/DEVELOPMENT.md)。

## 下载

Pinica 1.0.0 尚未发布。本次品牌变更不代表已生成或分发新安装包；现有发布入口保留旧品牌与旧通道名：

| 通道 | 入口 | 选择建议 |
| --- | --- | --- |
| 稳定通道 | [nsgo-stable 发布与附件](https://github.com/ayuayue/PiDeck/releases/tag/nsgo-stable) | 日常使用先查看此通道 |
| 开发通道 | [nsgo-dev 发布与附件](https://github.com/ayuayue/PiDeck/releases/tag/nsgo-dev) | 用于尝鲜与反馈，数据和稳定版独立 |

桌面面向 Windows、macOS 和 Linux；Android、iOS 与 Web 主要作为桌面远程客户端。
具体平台是否有可用安装包、签名与设备验收情况，以发布附件和[开发指南](docs/DEVELOPMENT.md)为准。

### 从旧品牌安装迁入

- 旧安装可能显示 `2.0.0`。新品牌从 `1.0.0` 起步，旧语义版本更新器可能不会识别它为更新；**首个 Pinica 包发布后需手动安装**。
- 安装前正常退出应用，备份应用数据、pi 配置与会话、项目文件。设置导出不等于完整数据备份，并可能包含凭据。
- 品牌变更保留应用 ID、URL scheme 与签名公钥；业务数据改用 `pinica` / `pinica-dev`，首次默认启动复制旧原生目录且保留原文件，已有新目录不覆盖。安装目录与迁移边界见[品牌说明](docs/BRANDING.md#安装目录与业务数据目录)。
- Android 等移动平台可能拒绝低 `versionCode` 覆盖。遇到拒绝时保留现有安装与数据，不要靠卸载绕过；等待满足系统要求的安装包或明确迁移方案。

不承诺所有平台都能无缝覆盖。完整保留项、下载 feed 和安装注意事项见[品牌与兼容策略](docs/BRANDING.md)。

## 连接手机与浏览器

在桌面「设置 → 远程」开启服务，再复制链接或显示二维码。
手机客户端扫码或粘贴连接，浏览器直接打开链接；电脑需要保持运行。

局域网可直接连接；跨网络可选择 Tailscale、EasyTier、Tailcat、中继或自有 HTTPS 入口。
连接链接含访问令牌，只分享给可信设备。网络方式与边界见[手机与 Web](docs/REMOTE.md)和[公网接入](docs/remote-self-host.md)。

Android 可选本机运行环境有独立的安装与设备限制，见 [Android 运行环境](docs/ANDROID-RUNTIME.md)。

## 数据与控制

会话、配置和项目主要保存在本地；pi 会话默认与其他 pi 客户端共享 `~/.pi/agent/sessions`。
向模型发送消息会访问所选供应商；登录、市场、更新、远程连接等能力也会按配置访问相应服务。
匿名使用统计可在设置中关闭，诊断日志在宿主本机保存；分享或导出前请检查凭据与私密内容。
工具安全门只作用于本机 pi 会话；ACP 与原生 Codex 使用各自的权限与沙箱策略，不受同一安全门统一约束。

备份范围、旧数据导入与隐私设置见[整理数据](docs/USER-GUIDE.md#整理数据)。

## 文档与参与

| 文档 | 内容 |
| --- | --- |
| [使用指南](docs/USER-GUIDE.md) | 会话、输入框、项目工具、设置与已知限制 |
| [自定义与扩展](docs/CUSTOMIZATION.md) | 主题、提示词、键位和插件 |
| [品牌说明](docs/BRANDING.md) | Pinica、Pinica 小猫、1.0.0 与旧安装兼容 |
| [开发指南](docs/DEVELOPMENT.md) | 源码上手、构建目标、签名与更新通道 |
| [架构说明](ARCHITECTURE.md) | 桌面宿主、客户端与状态边界 |
| [路线图](docs/ROADMAP.md) | 已实现能力、规划和待验收项 |

问题与建议请提交到 [Pinica Issues](https://github.com/ayuayue/pinica/issues)，贡献从 [CONTRIBUTING.md](CONTRIBUTING.md) 开始，PR 目标分支为 `main`。
Pinica 使用 NSGo 构建原生界面；感谢 pi、NSGo 和各 Agent 协议生态的维护者。
