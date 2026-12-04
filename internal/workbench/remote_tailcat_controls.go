//go:build !js && !android && !ios

package workbench

import (
	"errors"
	"os"
	"path/filepath"

	"example.com/pideck/internal/apptext"
	"example.com/pideck/internal/remotewire"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
)

func (h *remoteHost) setTailcatEnabled(on bool) {
	state := h.tailcat.view.GetUntracked()
	if state.resetting {
		return
	}
	state.enabled = on
	h.tailcat.view.Set(state)
	h.app.cfg.RemoteTailcat = on
	h.app.st.change(func(c *config) { c.RemoteTailcat = on })
	h.app.saveConfigAsync()
	if on {
		h.restoreTailcat()
	} else {
		h.tailcat.restart = false
		h.stopTailcat()
	}
}

func (h *remoteHost) restoreTailcat() {
	state := h.tailcat.view.GetUntracked()
	if !state.enabled || state.resetting || !h.state.GetUntracked().Running {
		return
	}
	if h.tailcat.run != nil {
		if state.phase == tailcatStopping {
			h.tailcat.restart = true
		}
		return
	}
	if !state.checked {
		h.detectTailcat()
	} else {
		h.launchTailcat()
	}
}

func (h *remoteHost) tailcatPairingLink() string {
	state := h.tailcat.view.GetUntracked()
	if state.phase != tailcatListening {
		return ""
	}
	link, err := remotewire.TailcatLink(remotewire.TailcatPairing{Address: state.address, Port: state.port, Token: h.currentToken()})
	if err != nil {
		h.app.toast(ui.ToastError, "配对链接过长或无效", "")
		return ""
	}
	return link
}

func (h *remoteHost) invalidateTailcatQR() {
	if a := h.app; a.qrLink != nil && a.qrOpen != nil && remotewire.IsTailcatLink(a.qrLink.GetUntracked()) {
		a.qrOpen.Set(false)
	}
}

func (h *remoteHost) confirmResetTailcat() {
	h.app.cx.ShowAlert(core.AlertConfig{
		Title:      apptext.T("重置 Tailcat 配对"),
		Message:    apptext.T("将生成新的隧道身份并更换远程访问令牌。所有旧配对和其他连接方式的旧令牌都会失效，手机需重新扫码。"),
		Cancelable: true,
		Actions:    []core.AlertAction{{Label: apptext.T("取消")}, {Label: apptext.T("重置")}},
	}, func(index int) {
		if index == 1 {
			h.resetTailcat()
		}
	})
}

func (h *remoteHost) resetTailcat() {
	state := h.tailcat.view.GetUntracked()
	if state.resetting || state.checking {
		return
	}
	state.resetting = true
	h.tailcat.view.Set(state)
	h.tailcat.restart = false
	run := h.tailcat.run
	h.stopTailcat()
	ctx := h.tailcatContext()
	directory := filepath.Join(h.app.dataDir, "tailcat")
	go func() {
		if run != nil && run.done != nil {
			<-run.done
		}
		if ctx.Err() != nil {
			return
		}
		err := privateTailcatDirectory(directory)
		if err == nil {
			err = os.Remove(filepath.Join(directory, "identity.private.json"))
			if errors.Is(err, os.ErrNotExist) {
				err = nil
			}
		}
		h.app.cx.Post(func() {
			if ctx.Err() != nil {
				return
			}
			state := h.tailcat.view.GetUntracked()
			state.resetting = false
			state.failed, state.identityFailed = err != nil, err != nil
			h.tailcat.view.Set(state)
			if err != nil {
				return
			}
			// Revoke the HTTP credential too, so an old connection is rejected
			// even if its transport has not closed yet.
			h.rotateToken()
			h.app.qrOpen.Set(false)
			h.restoreTailcat()
		})
	}()
}
