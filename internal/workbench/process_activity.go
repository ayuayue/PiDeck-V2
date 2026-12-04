//go:build !js && !android && !ios

package workbench

import (
	"strings"

	"example.com/pideck/internal/apptext"
)

type processActivityKind string

const (
	processActivityRead      processActivityKind = "read"
	processActivityReadImage processActivityKind = "readImage"
	processActivitySearch    processActivityKind = "search"
	processActivityWrite     processActivityKind = "write"
	processActivityEdit      processActivityKind = "edit"
	processActivityCommands  processActivityKind = "commands"
	processActivityCode      processActivityKind = "code"
	processActivityWebSearch processActivityKind = "webSearch"
	processActivityWebFetch  processActivityKind = "webFetch"
	processActivitySubagents processActivityKind = "subagents"
	processActivityPlan      processActivityKind = "plan"
	processActivityQuestions processActivityKind = "questions"
	processActivityTools     processActivityKind = "tools"
)

type processActivityCount struct {
	kind  processActivityKind
	count int
}

func processActivityForTool(run toolRun) processActivityKind {
	name := strings.ToLower(strings.TrimSpace(run.Name))
	if strings.HasSuffix(name, "_inspect") {
		return processActivitySearch
	}
	switch name {
	case "read":
		return processActivityRead
	case "read_image":
		return processActivityReadImage
	case "grep", "glob", "search", "find", "ls", "list":
		return processActivitySearch
	case "write", "create":
		return processActivityWrite
	case "edit", "multi_edit", "apply_patch", "patch":
		return processActivityEdit
	case "bash", "shell", "pwsh", "powershell", "exec_command", "write_stdin", "run":
		return processActivityCommands
	case "run_code", "codemode", "code":
		return processActivityCode
	case "web_search", "websearch":
		return processActivityWebSearch
	case "web_fetch", "webfetch", "fetch", "fetch_content", "url", "http":
		return processActivityWebFetch
	case "subagent", "agent", "task", "delegate", "acp_delegate":
		return processActivitySubagents
	case "todo", "todowrite", "todo_write", "todolist", "plan", "create_goal", "update_goal", "get_goal":
		return processActivityPlan
	case "ask_question", "ask_user_question", "request_user_input":
		return processActivityQuestions
	}
	if strings.HasPrefix(name, "subagent_") {
		return processActivitySubagents
	}
	if strings.HasPrefix(name, "terminal_") {
		return processActivityCommands
	}
	switch run.Action {
	case "读取":
		return processActivityRead
	case "写入":
		return processActivityWrite
	case "编辑", "删除", "移动":
		return processActivityEdit
	case "运行":
		return processActivityCommands
	case "联网搜索":
		return processActivityWebSearch
	case "抓取":
		return processActivityWebFetch
	case "子代理", "工作流", "会话":
		return processActivitySubagents
	case "任务清单":
		return processActivityPlan
	case "提问":
		return processActivityQuestions
	case "查找", "搜索", "列目录":
		return processActivitySearch
	}
	return processActivityTools
}

func processActivityCounts(runs []toolRun) []processActivityCount {
	counts := make([]processActivityCount, 0, len(runs))
	for _, run := range runs {
		kind := processActivityForTool(run)
		found := false
		for i := range counts {
			if counts[i].kind == kind {
				counts[i].count++
				found = true
				break
			}
		}
		if !found {
			counts = append(counts, processActivityCount{kind: kind, count: 1})
		}
	}
	for i := 1; i < len(counts); i++ {
		for j := i; j > 0 && counts[j].count > counts[j-1].count; j-- {
			counts[j], counts[j-1] = counts[j-1], counts[j]
		}
	}
	return counts
}

func processActivityLabel(kind processActivityKind, phase string) string {
	if phase == "running" {
		switch kind {
		case processActivityRead:
			return apptext.T("正在读取文件")
		case processActivityReadImage:
			return apptext.T("正在读取图片")
		case processActivitySearch:
			return apptext.T("正在搜索代码")
		case processActivityWrite:
			return apptext.T("正在写入文件")
		case processActivityEdit:
			return apptext.T("正在编辑文件")
		case processActivityCommands:
			return apptext.T("正在运行命令")
		case processActivityCode:
			return apptext.T("正在运行代码")
		case processActivityWebSearch:
			return apptext.T("正在搜索网页")
		case processActivityWebFetch:
			return apptext.T("正在访问网页")
		case processActivitySubagents:
			return apptext.T("正在协调子代理")
		case processActivityPlan:
			return apptext.T("正在更新计划")
		case processActivityQuestions:
			return apptext.T("等待你的操作")
		case processActivityTools:
			return apptext.T("正在调用工具")
		}
		return apptext.T("正在分析请求")
	}
	switch kind {
	case processActivityRead:
		return apptext.T("已读取文件")
	case processActivityReadImage:
		return apptext.T("已读取图片")
	case processActivitySearch:
		return apptext.T("已搜索代码")
	case processActivityWrite:
		return apptext.T("已写入文件")
	case processActivityEdit:
		return apptext.T("修改了文件")
	case processActivityCommands:
		return apptext.T("执行了命令")
	case processActivityCode:
		return apptext.T("运行了代码")
	case processActivityWebSearch:
		return apptext.T("已搜索网页")
	case processActivityWebFetch:
		return apptext.T("已访问网页")
	case processActivitySubagents:
		return apptext.T("已协调子代理")
	case processActivityPlan:
		return apptext.T("更新了计划")
	case processActivityQuestions:
		return apptext.T("向用户提出了问题")
	case processActivityTools:
		return apptext.T("已调用工具")
	}
	return apptext.T("已完成分析")
}

func processActivityRunningLabel(kind processActivityKind) string {
	if kind == "" {
		return apptext.T("正在分析请求")
	}
	return processActivityLabel(kind, "running")
}

func processActivityDoneLabel(counts []processActivityCount) string {
	if len(counts) == 0 {
		return apptext.T("已完成分析")
	}
	labels := make([]string, 0, min(3, len(counts)))
	for _, count := range counts {
		if len(labels) == 3 {
			break
		}
		labels = append(labels, processActivityLabel(count.kind, "done"))
	}
	if len(labels) == 1 {
		return labels[0]
	}
	if len(labels) == 2 {
		return apptext.T("%s并%s", labels[0], labels[1])
	}
	label := strings.Join(labels, apptext.T("、"))
	if len(counts) > 3 {
		return apptext.T("%s等", label)
	}
	return label
}
