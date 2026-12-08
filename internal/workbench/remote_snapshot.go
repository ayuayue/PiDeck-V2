//go:build !js && !android && !ios

package workbench

// The phone server and its network channels. The desktop app can expose
// its projects and sessions to the mobile build over HTTP; a token guards
// every request. The same page reports the addresses the phone can use on
// the LAN, over Tailscale or over EasyTier.

import (
	"context"
	"errors"
	"os"
	"strings"

	"example.com/pideck/internal/appinfo"
	"example.com/pideck/internal/apptext"
	"example.com/pideck/internal/remotewire"
	"github.com/nsgo-dev/nsgo/ui/chat"
)

// remoteAskOf is the question a session is waiting on, if any.
func remoteAskOf(s *session) *remotewire.Ask {
	ask := s.ask.GetUntracked()
	if ask == nil {
		return nil
	}
	if ask.Method == remotewire.AskMethodBatch {
		// The phone draws the same card the desktop does: every question
		// travels with its type and choices, so either side can answer it.
		title := apptext.T("批量提问")
		out := &remotewire.Ask{Method: ask.Method, Title: title, Review: ask.Review,
			Questions: make([]remotewire.AskQuestion, 0, len(ask.Questions))}
		for _, q := range ask.Questions {
			wire := remotewire.AskQuestion{ID: q.ID, Type: q.Type, Question: q.Question,
				AllowOther: q.AllowOther, Placeholder: q.Placeholder, Prefill: q.Prefill}
			for _, opt := range q.Options {
				wire.Options = append(wire.Options, remotewire.AskOption{Label: opt.Label, Value: opt.Value, Description: opt.Description})
			}
			out.Questions = append(out.Questions, wire)
		}
		return out
	}
	return &remotewire.Ask{Method: ask.Method, Title: ask.Title, Message: ask.Message,
		Options: append([]string(nil), ask.Options...)}
}

// remoteSnapshot reads the projects and sessions on the UI thread.
func (a *app) remoteSnapshot(ctx context.Context) (remotewire.Snapshot, error) {
	var out remotewire.Snapshot
	host, _ := os.Hostname()
	out.Name, out.Version, out.Host = "Pinica", appinfo.Version, host
	ok := a.withUIContext(ctx, func() {
		sessionsByTarget := map[string][]*session{}
		var projectTargets []string
		for _, ws := range a.workspaces.GetUntracked() {
			a.scanProject(ws)
			pinned, rest := a.projectSessions(ws)
			sessionsByTarget[ws.Target.key()] = append(sessionsByTarget[ws.Target.key()], append(pinned, rest...)...)
			projectTargets = append(projectTargets, ws.Target.key())
			project := remotewire.Project{Path: projectWireKey(ws), Name: ws.label()}
			if ws.Target.remote() {
				project.Target, project.Root = ws.Target.shortLabel(), ws.Path
			}
			for _, s := range append(pinned, rest...) {
				if s == nil {
					continue
				}
				stats := s.stats.Get()
				usage := s.usage.Get()
				project.Sessions = append(project.Sessions, remotewire.Session{
					ID: s.ID, Title: s.title.Get(), Status: remoteStatus(s),
					Updated: s.updated.Get().UnixMilli(), External: s.External,
					Pinned: a.isPinned(s.ID), Running: s.busyNow(), Ask: remoteAskOf(s),
					Mode:   remoteModeOf(s),
					Tokens: usage.Total, Context: stats.ContextTokens, ContextWindow: stats.ContextWindow, Cost: usage.Cost,
				})
			}
			out.Projects = append(out.Projects, project)
		}
		parentsByTarget := map[string]map[string]string{}
		for key, sessions := range sessionsByTarget {
			parentsByTarget[key] = sessionParents(sessions, a.organization.GetUntracked().Links, a.cfg.ForkParents)
		}
		for i := range out.Projects {
			for j := range out.Projects[i].Sessions {
				s := &out.Projects[i].Sessions[j]
				s.ParentID = parentsByTarget[projectTargets[i]][s.ID]
			}
		}
	})
	if !ok {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		return out, errors.New("界面正忙，请稍后再试")
	}
	return out, nil
}

// remoteModeOf is the session's mode as the phone names it: empty for a
// normal prompt.
func remoteModeOf(s *session) string {
	switch {
	case modeOn(s, modePlan):
		return modePlan
	case modeOn(s, modeGoal):
		return modeGoal
	case modeOn(s, modeImage):
		return modeImage
	}
	return ""
}

// remoteStatus is the state the phone draws beside a session's title. It is
// empty for a session nothing has started: the other hosts then paint no dot,
// as the desktop rail does, and the words the phone adds under the title carry
// what is known.
func remoteStatus(s *session) string {
	switch s.status.Get() {
	case statusStarting:
		return "starting"
	case statusRunning:
		return "running"
	case statusWaiting:
		return "waiting"
	case statusFailed:
		return "failed"
	}
	if !s.hasAgent() {
		return ""
	}
	return "idle"
}

// remoteTranscript reads one session's history, from memory when it is
// open and from its file otherwise.
func (a *app) remoteTranscript(id string, before int) (remotewire.Transcript, error) {
	return a.remoteTranscriptContext(context.Background(), id, before)
}

func (a *app) remoteTranscriptContext(ctx context.Context, id string, before int) (remotewire.Transcript, error) {
	var out remotewire.Transcript
	var title, file string
	var native *nativeAgentSession
	var t target
	var snapshot remoteTranscriptSnapshot
	var found, loaded, running bool
	var live, liveThinking string
	var liveTools []toolRun
	var activity remotewire.SessionActivity
	var ask *remotewire.Ask
	ok := a.withUIContext(ctx, func() {
		s := a.byID[id]
		if s == nil {
			return
		}
		found, title, file, loaded = true, s.title.Get(), s.File, s.loaded.GetUntracked()
		native = s.nativeRef
		t = s.Target
		running = s.busyNow()
		ask = remoteAskOf(s)
		activity = a.remoteSessionActivity(s)
		liveTools = append([]toolRun(nil), s.liveTools.GetUntracked()...)
		live, liveThinking = s.streamText.GetUntracked(), s.streamThinking.GetUntracked()
		if loaded {
			snapshot = s.turns.remoteSnapshot(before)
		}
	})
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if !ok {
		return out, errors.New("界面正忙，请稍后再试")
	}
	if !found {
		return out, errors.New("找不到这个会话")
	}
	out.ID, out.Title, out.Ask, out.Activity = id, title, ask, &activity
	if !loaded || (snapshot.turnCount == 0 && native != nil && native.path != "") {
		if file == "" && (native == nil || native.path == "") {
			// A session that never ran has no file yet; that is empty, not
			// an error.
			return out, nil
		}
		var history []turn
		var err error
		switch {
		case native != nil && native.path != "":
			history, err = readNativeTranscriptContext(ctx, native.source, native.path)
			if ctx.Err() != nil {
				return out, ctx.Err()
			}
			if err == nil && len(history) != 0 {
				// Keep the disk projection for subsequent polls, provided
				// a refresh or active conversation did not supersede it.
				snapshot := cloneTranscriptTurns(history)
				a.cx.Post(func() {
					if ctx.Err() != nil {
						return
					}
					s := a.byID[id]
					if s != nil && !s.deleting && s.nativeRef == native && !s.historyLoading && len(s.turns.GetUntracked()) == 0 {
						s.turns.Set(snapshot)
						s.loaded.Set(true)
					}
				})
			}
		case t.remote():
			var entry historyEntry
			entry, err = targetSessionHistoryContext(ctx, t, file)
			if err == nil {
				history = turnsFromMessages(entry.msgs)
			}
		default:
			history, err = readSessionTurnsContext(ctx, file)
		}
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		if err != nil {
			out.Error = "读取会话失败：" + err.Error()
			return out, nil
		}
		snapshot = snapshotRemoteTranscript(history, before)
	}
	activity.Delegations = snapshot.delegations(liveTools)
	out.Messages, out.Before, out.Truncated = snapshot.messages()
	out.Running = running
	// The live buffers are what pi is saying right now; the turns only
	// carry what it has finished.
	if running && before <= 0 {
		current := max(0, snapshot.turnCount-1)
		if thinking := strings.TrimSpace(liveThinking); thinking != "" {
			out.Messages = append(out.Messages, remotewire.Message{Role: "thinking", Text: thinking, Turn: current})
		}
		if text := strings.TrimSpace(live); text != "" {
			last := len(out.Messages) > 0 && out.Messages[len(out.Messages)-1].Role == "assistant" &&
				out.Messages[len(out.Messages)-1].Text == text
			if !last {
				out.Messages = append(out.Messages, remotewire.Message{Role: "assistant", Text: text, Turn: current})
			}
		}
	}
	return out, ctx.Err()
}

// readSessionTurns reads the messages of a pi session file, from the parse
// the desktop keeps, so a phone polling a long session does not read it
// again on every request.
func readSessionTurns(path string) ([]turn, error) {
	return readSessionTurnsContext(context.Background(), path)
}

func readSessionTurnsContext(ctx context.Context, path string) ([]turn, error) {
	entry, err := sessionFileHistoryContext(ctx, path)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	turns := entry.phone()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return turns, nil
}

// remotePageTurns is how many turns one reply carries: enough to read,
// few enough that the phone draws the page at once. Older turns come with
// ?before=, so nothing is lost.
const remotePageTurns = 20

// remotePageBudget keeps a page under the client's read limit even when
// its turns are huge: the page then carries fewer turns, never less text.
const remotePageBudget = 1_500_000

// remoteMessageRunes guards a page made of one enormous turn: that line
// cannot travel whole, so it is sent by its head and the client says so.
// Anything that fits a page is sent untouched.
const remoteMessageRunes = 200_000

// remoteMessages flattens one page of turns into the phone's chat lines:
// the turns ending at before, at most remotePageTurns of them. It returns
// where the page starts, which is the client's cursor for the turns
// before it, and whether a single line had to be cut.
func remoteMessages(turns []turn, before int) ([]remotewire.Message, int, bool) {
	start, end := remotePageRange(turns, before)
	return remotePageMessages(turns[start:end], start)
}

func remotePageRange(turns []turn, before int) (int, int) {
	if before <= 0 || before > len(turns) {
		before = len(turns)
	}
	start := before - remotePageTurns
	if start < 0 {
		start = 0
	}
	// A page of enormous turns keeps its newest turn and gives up the
	// older ones: the client asks for those next.
	for start < before-1 && turnTextSize(turns[start:before]) > remotePageBudget {
		start++
	}
	return start, before
}

// remotePageMessages preserves absolute turn numbers, including image refs,
// when a request owns only the selected page rather than the whole history.
func remotePageMessages(turns []turn, offset int) ([]remotewire.Message, int, bool) {
	// Only a page that is still over the budget after that — a single huge
	// turn — has its lines cut.
	clip := 0
	if turnTextSize(turns) > remotePageBudget {
		clip = remoteMessageRunes
	}
	truncated := false
	// toolBudget is how much of a page tool output may take: the calls'
	// own lines matter more than their output, and a page is one read.
	toolBudget := remoteToolOutputBudget
	var out []remotewire.Message
	// addTool is one tool call, with the line it always had and the row
	// the phone draws from it.
	addTool := func(text string, run toolRun, turn int) {
		if text == "" {
			return
		}
		line := &remotewire.ToolLine{Name: run.Name, Action: run.Action, Detail: run.Detail, Added: run.Added, Removed: run.Removed,
			DurationMs: run.DurationMs, Nested: len(run.Nested), Status: "done", Diff: run.Diff != ""}
		switch {
		case run.Status == chat.Running:
			line.Status = "running"
		case run.IsError:
			line.Status = "error"
		}
		if output := strings.TrimSpace(toolBodyText(run)); output != "" && toolBudget > 0 {
			if r := []rune(output); len(r) > toolBudget {
				output = string(r[:toolBudget]) + "…"
			}
			toolBudget -= len([]rune(output))
			line.Output = output
		}
		if clip > 0 {
			if r := []rune(text); len(r) > clip {
				text = string(r[:clip]) + "…"
				truncated = true
			}
		}
		out = append(out, remotewire.Message{Role: "tool", Text: text, Turn: turn, Tool: line})
	}
	for index, t := range turns {
		i := offset + index
		add := func(role, text string) {
			text = strings.TrimSpace(text)
			if text == "" {
				return
			}
			if clip > 0 {
				if r := []rune(text); len(r) > clip {
					text = string(r[:clip]) + "…"
					truncated = true
				}
			}
			out = append(out, remotewire.Message{Role: role, Text: text, Turn: i})
		}
		add("user", t.Prompt)
		remainingImages := 24
		addImages := func(step, tool int, images []remotewire.Image) {
			for index, img := range images[:min(len(images), remainingImages)] {
				ref := ""
				if len(img.Data) > 0 && len(img.Data) <= remotewire.MaxTranscriptImageBytes {
					ref = transcriptImageRef(i, step, tool, index, t.Start)
				}
				out = append(out, remotewire.Message{Role: "image", Text: "［图片］", Turn: i, Image: ref})
				remainingImages--
			}
		}
		addImages(-1, -1, t.Images)
		for stepIndex, step := range t.Steps {
			add("note", step.Note)
			add("thinking", step.Thinking)
			for toolIndex, tool := range step.Tools {
				addTool(strings.TrimSpace(tool.Action+" "+tool.Detail), tool, i)
				addImages(stepIndex, toolIndex, tool.Images)
			}
			add("assistant", step.Text)
		}
		if t.Final != "" {
			final := strings.TrimSpace(t.Final)
			last := len(out) > 0 && out[len(out)-1].Role == "assistant" && out[len(out)-1].Text == final
			if !last {
				add("assistant", t.Final)
			}
		}
		add("error", t.Err)
	}
	return out, offset, truncated
}

// turnTextSize is how much text a page of turns carries.
func turnTextSize(turns []turn) int {
	size := 0
	for _, t := range turns {
		size += len(t.Prompt) + len(t.Final) + len(t.Err)
		for _, step := range t.Steps {
			size += len(step.Note) + len(step.Thinking) + len(step.Text)
			for _, tool := range step.Tools {
				size += len(tool.Action) + len(tool.Detail)
			}
		}
	}
	return size
}

// remoteToolOutputBudget bounds what a page's tool calls may print between
// them, in runes: a page is read whole by a phone, and a call's output is
// a convenience rather than the transcript.
const remoteToolOutputBudget = 24_000
