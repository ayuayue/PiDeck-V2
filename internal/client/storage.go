package client

// The phone build: it connects to a desktop PiDeck server and browses
// its projects, sessions and transcripts. The same package builds the
// desktop; Root picks this screen on iOS and Android (or with
// PIDECK_V2_MOBILE=1 for a preview on a desktop).

import (
	"encoding/json"
	"errors"

	"github.com/nsgo-dev/nsgo/core"
)

func loadMobileSaved(cx *core.Scope) mobileSaved {
	raw, err := readMobileStore(cx)
	if err != nil {
		return mobileSaved{}
	}
	var saved mobileSaved
	if json.Unmarshal(raw, &saved) != nil {
		return mobileSaved{}
	}
	return saved
}

// rememberConnection puts one server first in the list, keeping five.
func rememberConnection(list []mobileRecent, item mobileRecent) mobileSaved {
	out := make([]mobileRecent, 0, 5)
	out = append(out, item)
	for _, old := range list {
		if mobileRecentIdentity(old) == mobileRecentIdentity(item) || len(out) >= 5 {
			continue
		}
		out = append(out, old)
	}
	return mobileSaved{Server: item.Server, Token: item.Token, Tailcat: item.Tailcat, Recent: out}
}

func saveMobileSaved(cx *core.Scope, saved mobileSaved) error {
	// Keep this guard at the actual ordinary-store boundary, including calls
	// outside saveLook. Pairing credentials belong only in Secrets.
	valid := func(server, token, account string) bool {
		return !isTailcatInput(server) && (account == "" || (validTailcatAccount(account) && server == "" && token == ""))
	}
	if !valid(saved.Server, saved.Token, saved.Tailcat) {
		return errors.New("unprotected Tailcat connection")
	}
	for _, item := range saved.Recent {
		if !valid(item.Server, item.Token, item.Tailcat) {
			return errors.New("unprotected Tailcat connection")
		}
	}
	raw, err := json.Marshal(saved)
	if err != nil {
		return err
	}
	return writeMobileStore(cx, raw)
}
