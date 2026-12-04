//go:build !js && !android && !ios

package workbench

import (
	"testing"
	"time"

	"example.com/pideck/internal/apptext"
	"github.com/nsgo-dev/nsgo/ui/chat"
)

func TestProcessActivityClassifiesToolStages(t *testing.T) {
	cases := []struct {
		name   string
		action string
		want   processActivityKind
	}{
		{name: "read", want: processActivityRead},
		{name: "read_image", want: processActivityReadImage},
		{name: "grep", want: processActivitySearch},
		{name: "edit", want: processActivityEdit},
		{name: "bash", want: processActivityCommands},
		{name: "run_code", want: processActivityCode},
		{name: "web_search", want: processActivityWebSearch},
		{name: "fetch_content", want: processActivityWebFetch},
		{name: "agent", want: processActivitySubagents},
		{name: "todo_write", want: processActivityPlan},
		{name: "request_user_input", want: processActivityQuestions},
		{name: " Read ", want: processActivityRead},
		{name: "terminal_read", action: "读取", want: processActivityCommands},
		{name: "subagent_inspect", want: processActivitySearch},
		{name: "subagent_status", want: processActivitySubagents},
		{name: "functions.read", want: processActivityTools},
		{name: "mcp__fs__read", want: processActivityTools},
		{name: "unknown_tool", want: processActivityTools},
		{action: "读取", want: processActivityRead},
		{action: "子代理", want: processActivitySubagents},
	}
	for _, tc := range cases {
		t.Run(tc.name+tc.action, func(t *testing.T) {
			if got := processActivityForTool(toolRun{Name: tc.name, Action: tc.action}); got != tc.want {
				t.Fatalf("activity = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestProcessActivityDoneLabelUsesLanguageAndTopCategories(t *testing.T) {
	previous := apptext.CurrentLanguage()
	defer apptext.SetLanguage(previous)

	apptext.SetLanguage(apptext.LangZhCN)
	counts := processActivityCounts([]toolRun{{Name: "read"}, {Name: "grep"}, {Name: "bash"}, {Name: "edit"}})
	if got := processActivityDoneLabel(counts); got != "已读取文件、已搜索代码、执行了命令等" {
		t.Fatalf("Chinese stage = %q", got)
	}

	apptext.SetLanguage(apptext.LangEnUS)
	if got := processActivityDoneLabel(counts); got != "Read files, Searched the code, Ran commands, and more" {
		t.Fatalf("English stage = %q", got)
	}
}

func TestProcessGroupTitleUsesRunningStageOrCompletedSummary(t *testing.T) {
	previous := apptext.CurrentLanguage()
	defer apptext.SetLanguage(previous)
	apptext.SetLanguage(apptext.LangZhCN)

	if got := processGroupTitleLabel(true, "", nil); got != "正在分析请求" {
		t.Fatalf("running without a live tool = %q", got)
	}
	if got := processGroupTitleLabel(true, processActivityWebSearch, nil); got != "正在搜索网页" {
		t.Fatalf("running web search = %q", got)
	}
	if got := processGroupTitleLabel(false, processActivityRead, []processActivityCount{{kind: processActivityRead, count: 2}}); got != "已读取文件" {
		t.Fatalf("completed reads = %q", got)
	}
	if got := processGroupTitleLabel(false, "", nil); got != "已完成分析" {
		t.Fatalf("completed thinking = %q", got)
	}
}

func TestProcessActivityCountsRankByFrequencyWithStableTies(t *testing.T) {
	counts := processActivityCounts([]toolRun{{Name: "read"}, {Name: "bash"}, {Name: "grep"}, {Name: "grep"}, {Name: "bash"}})
	want := []processActivityCount{{kind: processActivityCommands, count: 2}, {kind: processActivitySearch, count: 2}, {kind: processActivityRead, count: 1}}
	if len(counts) != len(want) {
		t.Fatalf("counts = %v, want %v", counts, want)
	}
	for index := range want {
		if counts[index] != want[index] {
			t.Fatalf("counts = %v, want %v", counts, want)
		}
	}
}

func TestProcessHeaderTracksCurrentToolAndFinishesAtProse(t *testing.T) {
	built, screen, sess := startNativeSurfaceApp(t)
	now := time.Now()
	current := turn{ID: "stages", Prompt: "搜索并读取", Status: chat.Running, Start: now, Msgs: 1, Tools: 3,
		Steps: []turnStep{{ID: "stages-s0", Start: now, Tools: []toolRun{
			{CallID: "search-a", Name: "grep", Action: "搜索", Detail: "first", Status: chat.Completed},
			{CallID: "search-b", Name: "grep", Action: "搜索", Detail: "second", Status: chat.Completed},
			{CallID: "read", Name: "read", Action: "读取", Detail: "current.md", Status: chat.Running},
		}}}}
	onNativeUI(t, screen, built, func() {
		sess.loaded.Set(true)
		sess.readySig.Set(true)
		sess.turns.Set([]turn{current})
		sess.runningSig.Set(true)
	})
	header := "id:process-g:stages-s0/p0"
	screen.WaitFor("text:正在读取文件 · 3 个工具调用", 5*time.Second)
	screen.WaitFor("id:process-body", 5*time.Second)
	if got := len(screen.Query(`text:"current.md"`)); got != 1 {
		t.Fatalf("expanded tool target appears %d times, want once in its row", got)
	}
	screen.Press(header)
	screen.WaitForGone("id:process-body", 5*time.Second)
	screen.WaitFor(`text:"current.md"`, 5*time.Second)
	screen.Press(header)
	screen.WaitFor("id:process-body", 5*time.Second)

	onNativeUI(t, screen, built, func() {
		sess.turns.Update(func(turns []turn) []turn {
			turns[0].Steps[0].Tools[2].Status = chat.Completed
			return turns
		})
		sess.streamText.Set("已经读完，接着整理结果。")
	})
	screen.WaitFor("text:已经读完，接着整理结果。", 5*time.Second)
	screen.WaitFor("text:已搜索代码并已读取文件 · 3 个工具调用", 5*time.Second)
	if screen.Exists("text:正在读取文件 · 3 个工具调用") || screen.Exists("text:正在分析请求 · 3 个工具调用") {
		t.Fatal("the group before the reply still reports a running stage")
	}
}
