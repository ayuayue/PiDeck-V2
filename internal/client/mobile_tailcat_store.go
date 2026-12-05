package client

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"

	"example.com/pideck/internal/apptext"
	"example.com/pideck/internal/remotewire"
	"github.com/nsgo-dev/nsgo/core"
)

const tailcatSecretPrefix = "pideck-tailcat-v1-"

func tailcatSecretAccount(pairing remotewire.TailcatPairing) string {
	digest := sha256.Sum256([]byte(pairing.Address + ":" + strconv.Itoa(pairing.Port)))
	return tailcatSecretPrefix + hex.EncodeToString(digest[:])
}

func validTailcatAccount(account string) bool {
	if !strings.HasPrefix(account, tailcatSecretPrefix) || len(account) != len(tailcatSecretPrefix)+64 {
		return false
	}
	_, err := hex.DecodeString(strings.TrimPrefix(account, tailcatSecretPrefix))
	return err == nil
}

func mobileRecentIdentity(item mobileRecent) string {
	if item.Tailcat != "" {
		return item.Tailcat
	}
	if pairing, err := remotewire.ParseTailcatLink(item.Server); err == nil {
		return tailcatSecretAccount(pairing)
	}
	return item.Server
}

// Full pairing links stay in the platform's secure store, never remote.json or
// localStorage. The reference is stable across token rotations and app restarts.
// This runs under saveWriteMu, off the graph, before the ordinary store write.
func protectTailcatSaved(secrets core.Secrets, saved mobileSaved) (mobileSaved, error) {
	protect := func(item mobileRecent) (mobileRecent, error) {
		if !isTailcatInput(item.Server) {
			if item.Tailcat != "" {
				if !validTailcatAccount(item.Tailcat) || item.Token != "" || (item.Server != "" && item.Server != "Tailcat") {
					return mobileRecent{}, errors.New("invalid Tailcat connection")
				}
				item.Server = ""
			}
			return item, nil
		}
		pairing, err := remotewire.ParseTailcatLink(item.Server)
		if err != nil {
			return mobileRecent{}, errors.New("invalid Tailcat connection")
		}
		link, err := remotewire.TailcatLink(pairing)
		if err != nil {
			return mobileRecent{}, errors.New("invalid Tailcat connection")
		}
		account := tailcatSecretAccount(pairing)
		if err := secrets.Set(account, link); err != nil {
			return mobileRecent{}, errors.New("Tailcat secure store unavailable")
		}
		item.Server, item.Token, item.Tailcat = "", "", account
		return item, nil
	}
	saved.Recent = append([]mobileRecent(nil), saved.Recent...)
	// Newest credentials win when an older recent entry names the same target.
	for index := len(saved.Recent) - 1; index >= 0; index-- {
		var err error
		saved.Recent[index], err = protect(saved.Recent[index])
		if err != nil {
			return mobileSaved{}, err
		}
	}
	last, err := protect(mobileRecent{Server: saved.Server, Token: saved.Token, Tailcat: saved.Tailcat})
	if err != nil {
		return mobileSaved{}, err
	}
	saved.Server, saved.Token, saved.Tailcat = last.Server, last.Token, last.Tailcat
	return saved, nil
}

func (a *mobileApp) reconnectRecent(item mobileRecent) {
	if item.Tailcat == "" {
		if a.connected.GetUntracked() || a.busy.GetUntracked() || a.tailcat.owned {
			a.disconnect()
		}
		a.setConnectionServer(item.Server)
		a.token.Set(item.Token)
		a.connect()
		return
	}
	if !a.tailcat.enabled {
		a.err.Set(tailcatUnavailableText())
		return
	}
	if !validTailcatAccount(item.Tailcat) {
		a.err.Set(apptext.T("Tailcat 配对凭据不可用，请重新扫码。"))
		return
	}
	if a.usingLocalHost() {
		a.chooseLocalHost(false)
	}
	a.disconnect()
	a.tailcat.selected.Set(true)
	a.tailcat.saved = item.Tailcat
	a.server.Set("Tailcat")
	a.token.Set("")
	a.busy.Set(true)
	a.err.Set("")
	a.tailcat.ctx, a.tailcat.cancel = context.WithCancel(a.tailcat.lifetime)
	ctx := a.tailcat.ctx
	gen := a.gen
	secrets := a.tailcat.secrets
	go func() {
		raw, exists, err := secrets.Get(item.Tailcat)
		pairing, parseErr := remotewire.ParseTailcatLink(raw)
		valid := err == nil && exists && parseErr == nil && tailcatSecretAccount(pairing) == item.Tailcat
		a.cx.Post(func() {
			if ctx.Err() != nil || a.gen != gen || a.tailcat.saved != item.Tailcat || a.usingLocalHost() {
				return
			}
			a.busy.Set(false)
			if !valid {
				a.cancelTailcatWork()
				a.err.Set(apptext.T("Tailcat 配对凭据不可用，请重新扫码。"))
				return
			}
			a.connectTailcat(raw)
		})
	}()
}
