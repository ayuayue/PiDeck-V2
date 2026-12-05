---
name: nsgo
description: 写或改 PiDeck 里的 NSGo 界面/测试代码前先读它：指向与 go.mod 版本匹配的官方 NSGo 技能（API 事实、组件、测试、打包），并说明本项目的规则优先。覆盖原生点击、可选中文字拦截、选项交互回归。Use when touching core/base/ui elements, signals, styles, layout, nsgotest, nsgo.yaml, or go tool nsgo commands.
---

# NSGo：本项目入口

NSGo 的官方技能随依赖一起发布，**按当前 `go.mod` 锁定的版本读它**，不要凭记忆写 API（Go 少一个字段就编译不过）：

```sh
go list -m -f '{{.Dir}}' github.com/nsgo-dev/nsgo
```

然后读这个目录下的：

- `skills/nsgo/SKILL.md` —— 应用作者视角的总纲（`go tool nsgo` 命令、`nsgotest`、打包、发布）。
- `skills/nsgo/references/authoring.md`、`components.md`、`testing.md`、`shipping.md` —— 细则。
- `examples/gallery` 与 `examples/hello` —— 每个元素/组件/服务的真实写法，照它写而不是另发明。

模块目录不在本地时先 `go mod download github.com/nsgo-dev/nsgo`。文档全文在 <https://nsgo.dev/llms-full.txt>，与本地版本可能有偏差，以模块源码为准。

## 项目规则优先

按仓库约束选取直接覆盖改动的测试包和构建目标。涉及文案、配置项、命令或设置时，按相应的扩展清单补齐。[代理工作指南](../../../AGENTS.md) · [架构说明](../../../ARCHITECTURE.md) · [代码与测试规范](../../../docs/CODING-STANDARDS.md)

## 原生点击回归

修改可点击行及其子文字的 `Selectable` 或点击处理时，使用 `screen.PressAt("text:...", core.Point{X: 6, Y: 6})` 点击可点击文字，并用 `go tool nsgo test -target windows -run '<相关测试>' -timeout 30s ./internal/workbench` 验证实际选中、取消和提交结果；无头测试通过不能证明原生命中正确。Windows 上可选文字会先取得鼠标事件：需要普通文字拖选时，将作答控件与可选文字分开，不在文字祖先上绑定作答点击。用 `screen.DragAt` 分别拖选题目、选项名称及说明，核对系统剪贴板并验证不误答；输入框仍有焦点时也要覆盖复制及返回输入框继续编辑。参考 `TestAskQuestionAndOptionsCanBeCopied`、`TestAskSelectsRequestWithoutAnswer`、`TestAskOptionTextPointerSelection` 与 `TestAskSelectTextPointerSelection`。

## 边界

- 不修改模块缓存里的 nsgo（只读，且它不是本仓库的代码）；要反馈框架问题就另开 issue。
- 桌面能力只属于 `internal/workbench`，`internal/client` 不得触碰（H2/H4）。
