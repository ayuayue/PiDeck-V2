package client

import (
	"context"
	"encoding/json"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"time"

	"example.com/pideck/internal/apptext"
	"example.com/pideck/internal/remotewire"
	"github.com/nsgo-dev/nsgo/core"
)

// Tailcat has its own lifetime: the local host can be stopped or installed
// independently, and a native status is useful only after our request was acked.
type mobileTailcat struct {
	selected     *core.Signal[bool]
	enabled      bool
	secrets      core.Secrets
	lifetime     context.Context
	saved        string
	pairing      remotewire.TailcatPairing
	source       string
	owned        bool
	epoch        int
	attempts     int
	requestID    int
	acknowledged bool
	connecting   bool
	ctx          context.Context
	cancel       context.CancelFunc
	timer        func() bool
}

type tailcatRuntimeStatus struct {
	Available bool   `json:"available"`
	Busy      bool   `json:"busy"`
	Ready     bool   `json:"ready"`
	Endpoint  string `json:"endpoint"`
	Error     string `json:"error"`
	Address   string `json:"address"`
	Port      int    `json:"port"`
}

// Set by the APK packager when the verified Android forwarding assets are bundled.
// This capability does not depend on the optional Linux host.
var androidTailcat string

func tailcatEnabled() bool {
	return runtime.GOOS == "android" && runtime.GOARCH == "arm64" && androidTailcat == "1"
}

func newMobileTailcat(cx *core.Scope) mobileTailcat {
	return mobileTailcat{selected: core.NewSignal(cx, false), enabled: tailcatEnabled(), secrets: cx.Secrets(), lifetime: cx.Context()}
}

func isTailcatInput(raw string) bool {
	return remotewire.IsTailcatLink(raw) || strings.HasPrefix(strings.ToLower(strings.TrimSpace(raw)), "pideck-v2://tailcat")
}

func connectionServerLabel(server string) string {
	if isTailcatInput(server) {
		return "Tailcat"
	}
	return server
}

func tailcatUnavailableText() string {
	return apptext.T("此版本不包含 Tailcat 转发。请使用 Android ARM64 完整版 APK，无需安装本机运行环境。")
}

func tailcatFailedText() string {
	return apptext.T("Tailcat 连接失败，请重新连接。")
}

func (a *mobileApp) connectTailcat(raw string) {
	pairing, err := remotewire.ParseTailcatLink(raw)
	if err != nil {
		a.err.Set(apptext.T("Tailcat 配对链接无效，请在电脑端重新生成。"))
		return
	}
	if !a.tailcat.enabled {
		a.err.Set(tailcatUnavailableText())
		return
	}
	source, _ := remotewire.TailcatLink(pairing)
	if a.usingLocalHost() {
		a.chooseLocalHost(false)
	}
	if a.connected.GetUntracked() || a.busy.GetUntracked() || a.tailcat.owned {
		a.disconnect()
	}
	a.tailcat.selected.Set(true)
	a.tailcat.saved = ""
	a.tailcat.pairing, a.tailcat.source, a.tailcat.owned = pairing, source, true
	a.tailcat.attempts = 0
	a.server.Set(source)
	a.token.Set(pairing.Token)
	a.busy.Set(true)
	a.err.Set("")
	a.startTailcatAttempt()
}

func (a *mobileApp) tailcatCurrent() bool {
	return a.tailcat.owned && !a.usingLocalHost() && a.server.GetUntracked() == a.tailcat.source
}

func (a *mobileApp) cancelTailcatWork() {
	if a.tailcat.timer != nil {
		a.tailcat.timer()
		a.tailcat.timer = nil
	}
	if a.tailcat.cancel != nil {
		a.tailcat.cancel()
		a.tailcat.cancel = nil
	}
}

func (a *mobileApp) tailcatAfter(delay time.Duration, fn func()) {
	epoch := a.tailcat.epoch
	a.cx.Run(func() {
		a.tailcat.timer = a.cx.AfterFunc(delay, func() {
			a.tailcat.timer = nil
			if epoch == a.tailcat.epoch && a.tailcatCurrent() {
				fn()
			}
		})
	})
}

func (a *mobileApp) startTailcatAttempt() {
	if !a.tailcatCurrent() {
		return
	}
	a.cancelTailcatWork()
	a.tailcat.attempts++
	a.tailcat.acknowledged, a.tailcat.connecting = false, false
	a.tailcat.ctx, a.tailcat.cancel = context.WithCancel(a.tailcat.lifetime)
	content, _ := json.Marshal(struct {
		Address string `json:"address"`
		Port    int    `json:"port"`
	}{a.tailcat.pairing.Address, a.tailcat.pairing.Port})
	a.tailcat.requestID = a.runtimeRequest("tailcat_connect", string(content))
	a.tailcatAfter(30*time.Second, func() { a.tailcatFailed(tailcatFailedText(), true) })
}

// stopTailcat never uses the host's busy/installed flags. A queued start must
// also be canceled when disconnect happens before the first native status.
func (a *mobileApp) stopTailcat() {
	a.cancelTailcatWork()
	a.tailcat.epoch++
	if a.tailcat.owned {
		a.runtimeRequest("tailcat_stop", "")
	}
	a.tailcat.owned, a.tailcat.acknowledged, a.tailcat.connecting = false, false, false
	a.tailcat.pairing = remotewire.TailcatPairing{}
	a.tailcat.source, a.tailcat.requestID = "", 0
}

func (a *mobileApp) tailcatFailed(message string, retry bool) {
	if !a.tailcatCurrent() {
		return
	}
	pairing, source, attempts := a.tailcat.pairing, a.tailcat.source, a.tailcat.attempts
	a.disconnectWith(message)
	if !retry || attempts >= 2 {
		return
	}
	a.tailcat.pairing, a.tailcat.source, a.tailcat.owned = pairing, source, true
	a.tailcat.attempts = attempts
	a.busy.Set(true)
	a.err.Set(apptext.T("网络不稳，正在重连…"))
	a.tailcatAfter(1500*time.Millisecond, a.startTailcatAttempt)
}

func (a *mobileApp) applyTailcatRuntime(status localRuntimeStatus) {
	if !a.tailcatCurrent() || a.tailcat.requestID == 0 || (status.RequestID > 0 && status.RequestID < a.tailcat.requestID) {
		return
	}
	if status.RequestID == a.tailcat.requestID {
		a.tailcat.acknowledged = true
	}
	if !a.tailcat.acknowledged {
		return
	}
	if status.RequestID == a.tailcat.requestID && status.Error != "" {
		a.tailcatFailed(tailcatFailedText(), true)
		return
	}
	tunnel := status.Tailcat
	// A late readiness event for another pairing cannot take over this attempt.
	if (tunnel.Address != "" || tunnel.Port != 0) && (tunnel.Address != a.tailcat.pairing.Address || tunnel.Port != a.tailcat.pairing.Port) {
		return
	}
	if tunnel.Ready && (tunnel.Address != a.tailcat.pairing.Address || tunnel.Port != a.tailcat.pairing.Port) {
		return
	}
	if tunnel.Busy {
		return
	}
	// The bridge acknowledges an Intent before the service handles it. Its
	// initial idle state is not the result of that connection attempt.
	if !tunnel.Ready && tunnel.Error == "" && tunnel.Address == "" && tunnel.Port == 0 && !a.tailcat.connecting && !a.connected.GetUntracked() {
		return
	}
	if !tunnel.Available || tunnel.Error != "" || !tunnel.Ready {
		// A view remount publishes an empty initial status before rebinding.
		if !tunnel.Available && tunnel.Error == "" && status.RequestID == 0 {
			return
		}
		a.tailcatFailed(tailcatFailedText(), true)
		return
	}
	endpoint, ok := tailcatEndpoint(tunnel.Endpoint)
	if !ok {
		a.tailcatFailed(tailcatFailedText(), false)
		return
	}
	if a.tailcat.connecting || a.connected.GetUntracked() {
		return
	}
	if a.tailcat.timer != nil {
		a.tailcat.timer()
		a.tailcat.timer = nil
	}
	client, token, err := newRemoteClient(endpoint, a.tailcat.pairing.Token)
	if err != nil {
		a.tailcatFailed(tailcatFailedText(), false)
		return
	}
	client.source, client.ctx = a.tailcat.source, a.tailcat.ctx
	pairing := a.tailcat.pairing
	client.tokenAllowed = func(token string) bool {
		candidate := pairing
		candidate.Token = token
		_, err := remotewire.TailcatLink(candidate)
		return err == nil
	}
	a.tailcat.connecting = true
	a.connectClient(client, token)
}

// Only the native service's literal, assigned HTTP loopback endpoint is a
// transport. In particular, localhost, userinfo, queries and paths are refused.
func tailcatEndpoint(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" || (u.Path != "" && u.Path != "/") {
		return "", false
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil || port < 1024 || port > 65535 || u.Host != "127.0.0.1:"+strconv.Itoa(port) {
		return "", false
	}
	endpoint := "http://" + u.Host
	if raw != endpoint && raw != endpoint+"/" {
		return "", false
	}
	return endpoint, true
}

func (a *mobileApp) acceptTailcatToken(client *remoteClient, token string) bool {
	if !remotewire.IsTailcatLink(client.source) {
		return true
	}
	if !a.tailcatCurrent() {
		return false
	}
	pairing := a.tailcat.pairing
	pairing.Token = token
	source, err := remotewire.TailcatLink(pairing)
	if err != nil {
		return false
	}
	a.tailcat.pairing, a.tailcat.source = pairing, source
	client.source = source
	return true
}

// Edits are target changes too, including while native startup/backoff runs.
func (a *mobileApp) setConnectionServer(value string) {
	if (a.tailcat.owned || a.tailcat.saved != "") && value != a.server.GetUntracked() {
		a.disconnect()
	}
	a.tailcat.saved = ""
	a.tailcat.selected.Set(false)
	a.server.Set(value)
}
