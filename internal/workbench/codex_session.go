//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"example.com/pideck/internal/apptext"
	"example.com/pideck/internal/remotewire"
)

const codexNativeID = "codex-native"

const (
	codexSandboxOption        = "sandbox"
	codexApprovalPolicyOption = "approval_policy"
	codexDefaultOptionValue   = "default"
)

var codexSandboxChoices = []acpConfigChoice{
	{Value: codexDefaultOptionValue, Name: "跟随 Codex 配置"},
	{Value: "read-only", Name: "只读"},
	{Value: "workspace-write", Name: "工作区可写"},
	{Value: "danger-full-access", Name: "完全访问"},
}

var codexApprovalPolicyChoices = []acpConfigChoice{
	{Value: codexDefaultOptionValue, Name: "跟随 Codex 配置"},
	{Value: "on-request", Name: "操作时询问"},
	{Value: "on-failure", Name: "操作失败时询问"},
	{Value: "never", Name: "不询问"},
}

func hasSessionHistory(s *session) bool {
	for _, t := range s.turns.GetUntracked() {
		if s.pendingPrompt == nil || t.ID != s.pendingPrompt.turnID {
			return true
		}
	}
	return false
}

// The existing external-session archive stores the preset ID, so native
// and ACP Codex have distinct identities without a new archive format.
func nativeCodexPreset() acpPreset {
	return acpPreset{ID: codexNativeID, Name: "Codex", Command: "codex", Args: []string{"app-server"}}
}

type codexLaunchSettings struct {
	model, effort, sandbox, approvalPolicy string
	readOnly                               bool
}

type codexSession struct {
	mu       sync.Mutex
	thread   string
	cwd      string
	path     string
	model    string
	effort   string
	models   []codexModel
	active   *codexActiveTurn
	settings codexLaunchSettings
	// Only delegated executions retain bounded tool correlation after turn end.
	delegatedTools map[string]bool
}

type codexActiveTurn struct {
	id         string
	cancel     bool
	finished   chan codexTurn
	completed  map[string]codexTurn // notifications received before the start response
	textItems  map[string]bool
	projection *continuationCodexProjection
}

type codexModel struct {
	Model   string `json:"model"`
	Name    string `json:"displayName"`
	Default string `json:"defaultReasoningEffort"`
	Efforts []struct {
		ID          string `json:"reasoningEffort"`
		Description string `json:"description"`
	} `json:"supportedReasoningEfforts"`
}

type codexTurn struct {
	ID     string      `json:"id"`
	Status string      `json:"status"`
	Items  []codexItem `json:"items"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (c *acpClient) initializeCodex(ctx context.Context) error {
	params := map[string]any{"clientInfo": map[string]string{"name": "pideck", "title": "Pinica", "version": "1.0.0"}}
	if err := c.callContext(ctx, "initialize", params, nil, 30*time.Second); err != nil {
		return err
	}
	if err := c.notify("initialized", nil); err != nil {
		return err
	}
	c.loadSupported, c.imageSupported = true, true
	return nil
}

func (c *acpClient) openCodex(savedID, cwd string) (acpModeState, error) {
	return c.openCodexContext(context.Background(), savedID, cwd)
}

func (c *acpClient) openCodexContext(ctx context.Context, savedID, cwd string) (acpModeState, error) {
	var out struct {
		Thread struct {
			ID    string      `json:"id"`
			Cwd   string      `json:"cwd"`
			Path  string      `json:"path"`
			Turns []codexTurn `json:"turns"`
		} `json:"thread"`
		Model    string `json:"model"`
		Effort   string `json:"reasoningEffort"`
		Provider string `json:"modelProvider"`
	}
	x := c.codex
	method := "thread/start"
	params := map[string]any{"cwd": cwd}
	if savedID != "" {
		method, params["threadId"] = "thread/resume", savedID
		params["excludeTurns"] = true
	}
	if x.settings.model != "" {
		params["model"] = x.settings.model
	}
	if x.settings.effort != "" {
		params["config"] = map[string]string{"model_reasoning_effort": x.settings.effort}
	}
	x.addPermissionSettings(params)
	if err := c.callContext(ctx, method, params, &out, 60*time.Second); err != nil {
		return acpModeState{}, err
	}
	if out.Thread.ID == "" || (savedID != "" && savedID != out.Thread.ID) {
		return acpModeState{}, errors.New("Codex returned an unexpected thread ID")
	}
	if out.Thread.Cwd != "" && !samePath(out.Thread.Cwd, cwd) {
		return acpModeState{}, errors.New("Codex returned an unexpected working directory")
	}
	models := c.codexModels(ctx, out.Provider)
	if err := ctx.Err(); err != nil {
		return acpModeState{}, err
	}
	x.mu.Lock()
	x.thread, x.cwd, x.path = out.Thread.ID, cwd, out.Thread.Path
	x.model, x.effort, x.models = out.Model, out.Effort, models
	state := acpModeState{Options: x.options()}
	x.mu.Unlock()
	if savedID != "" && len(out.Thread.Turns) == 0 {
		var page struct {
			Data []codexTurn `json:"data"`
		}
		if err := c.callContext(ctx, "thread/turns/list", map[string]any{"threadId": savedID, "limit": 16, "itemsView": "full"}, &page, 5*time.Second); err == nil {
			out.Thread.Turns = page.Data
			slices.Reverse(out.Thread.Turns)
		}
	}
	for _, turn := range out.Thread.Turns {
		for _, item := range turn.Items {
			c.codexHistoryItem(out.Thread.ID, item)
		}
	}
	return state, nil
}

func (c *acpClient) codexModels(ctx context.Context, provider string) []codexModel {
	var result []codexModel
	params := map[string]any{"limit": 100}
	if provider != "" {
		params["modelProvider"] = provider
	}
	seen := map[string]bool{}
	for range 5 {
		var page struct {
			Data []codexModel `json:"data"`
			Next string       `json:"nextCursor"`
		}
		if err := c.callContext(ctx, "model/list", params, &page, 3*time.Second); err != nil {
			break
		}
		result = append(result, page.Data...)
		if page.Next == "" || seen[page.Next] {
			break
		}
		seen[page.Next] = true
		params["cursor"] = page.Next
	}
	return result
}

func (x *codexSession) options() []acpConfigOption {
	var out []acpConfigOption
	if x.model != "" {
		models := []acpConfigChoice{{Value: x.model, Name: x.model}}
		var efforts []acpConfigChoice
		for _, model := range x.models {
			if model.Model == "" {
				continue
			}
			entry := acpConfigChoice{Value: model.Model, Name: firstNonEmpty(model.Name, model.Model)}
			if model.Model != x.model {
				models = append(models, entry)
				continue
			}
			models[0] = entry
			for _, effort := range model.Efforts {
				efforts = append(efforts, acpConfigChoice{Value: effort.ID, Name: effort.ID, Description: effort.Description})
			}
		}
		modelChoices, _ := json.Marshal(models)
		out = append(out, acpConfigOption{ID: "model", Name: "Model", Category: "model", Type: "select", CurrentValue: acpTextValue(x.model), Values: modelChoices})
		if len(efforts) > 0 || x.effort != "" {
			if len(efforts) == 0 {
				efforts = append(efforts, acpConfigChoice{Value: x.effort, Name: x.effort})
			}
			choices, _ := json.Marshal(efforts)
			out = append(out, acpConfigOption{ID: "effort", Name: "Reasoning effort", Category: "thought_level", Type: "select", CurrentValue: acpTextValue(x.effort), Values: choices})
		}
	}
	sandboxChoices, _ := json.Marshal(codexLocalizedChoices(codexSandboxChoices))
	approvalChoices, _ := json.Marshal(codexLocalizedChoices(codexApprovalPolicyChoices))
	out = append(out,
		acpConfigOption{ID: codexSandboxOption, Name: apptext.T("沙箱权限"), Category: "permissions", Type: "select",
			CurrentValue: acpTextValue(x.sandboxValue()), Values: sandboxChoices},
		acpConfigOption{ID: codexApprovalPolicyOption, Name: apptext.T("审批策略"), Category: "permissions", Type: "select",
			CurrentValue: acpTextValue(x.approvalPolicyValue()), Values: approvalChoices},
	)
	return out
}

func codexLocalizedChoices(choices []acpConfigChoice) []acpConfigChoice {
	out := slices.Clone(choices)
	for i := range out {
		out[i].Name = apptext.T(out[i].Name)
	}
	return out
}

func (x *codexSession) setOption(sid, id, value string) ([]acpConfigOption, error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if sid != x.thread || x.active != nil {
		return nil, errors.New("Codex thread is unavailable or running")
	}
	for _, option := range x.options() {
		if option.ID != id {
			continue
		}
		for _, choice := range option.Choices() {
			if choice.Value != value {
				continue
			}
			switch id {
			case "model":
				if x.model != value {
					x.model, x.effort = value, ""
					for _, model := range x.models {
						if model.Model == value {
							x.effort = model.Default
							break
						}
					}
				}
			case "effort":
				x.effort = value
			case codexSandboxOption:
				x.settings.sandbox = codexPermissionSetting(value)
			case codexApprovalPolicyOption:
				x.settings.approvalPolicy = codexPermissionSetting(value)
			}
			return x.options(), nil
		}
	}
	return nil, fmt.Errorf("unsupported Codex option %s=%s", id, value)
}

func (x *codexSession) sandboxValue() string {
	if x.settings.sandbox != "" {
		return x.settings.sandbox
	}
	if x.settings.readOnly {
		return "read-only"
	}
	return codexDefaultOptionValue
}

func (x *codexSession) approvalPolicyValue() string {
	if x.settings.approvalPolicy != "" {
		return x.settings.approvalPolicy
	}
	if x.settings.readOnly {
		return "never"
	}
	return codexDefaultOptionValue
}

func (x *codexSession) addPermissionSettings(params map[string]any) {
	sandbox, approval := x.settings.sandbox, x.settings.approvalPolicy
	if x.settings.readOnly {
		if sandbox == "" {
			sandbox = "read-only"
		}
		if approval == "" {
			approval = "never"
		}
	}
	if sandbox != "" {
		params["sandbox"] = sandbox
	}
	if approval != "" {
		params["approvalPolicy"] = approval
	}
}

func codexPermissionSetting(value string) string {
	if value == codexDefaultOptionValue {
		return ""
	}
	return value
}

func codexLaunchSettingsWithPreferences(settings codexLaunchSettings, values map[string]string) codexLaunchSettings {
	if settings.readOnly {
		return settings
	}
	if settings.sandbox == "" && slices.ContainsFunc(codexSandboxChoices[1:], func(choice acpConfigChoice) bool {
		return choice.Value == values[codexSandboxOption]
	}) {
		settings.sandbox = values[codexSandboxOption]
	}
	if settings.approvalPolicy == "" && slices.ContainsFunc(codexApprovalPolicyChoices[1:], func(choice acpConfigChoice) bool {
		return choice.Value == values[codexApprovalPolicyOption]
	}) {
		settings.approvalPolicy = values[codexApprovalPolicyOption]
	}
	return settings
}

func (c *acpClient) codexThreadID() string {
	c.codex.mu.Lock()
	defer c.codex.mu.Unlock()
	return c.codex.thread
}

func (c *acpClient) promptCodex(sid, text string, images []remotewire.Image) (string, error) {
	result, err := c.promptCodexRun(context.Background(), sid, text, images, nil, nil, nil)
	return result.Stop, err
}

func (c *acpClient) cancelCodex(sid string) {
	x := c.codex
	x.mu.Lock()
	if x.thread != sid || x.active == nil || x.active.cancel {
		x.mu.Unlock()
		return
	}
	x.active.cancel = true
	id := x.active.id
	x.mu.Unlock()
	if id != "" {
		c.interruptCodex(sid, id)
	}
}

func (c *acpClient) interruptCodex(sid, id string) {
	go func() {
		_ = c.call("turn/interrupt", map[string]string{"threadId": sid, "turnId": id}, nil, 15*time.Second)
	}()
}
