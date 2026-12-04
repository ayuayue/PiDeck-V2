package remotewire

import (
	"errors"
	"net/url"
	"strconv"
	"strings"
)

// TailcatPairing carries the tunnel capability separately from PiDeck's HTTP
// credential. It is secret connection data, never a shell command.
type TailcatPairing struct {
	Address string
	Port    int
	Token   string
}

const MaxTailcatLink = 8192

var errTailcatLink = errors.New("invalid Tailcat pairing link")

func IsTailcatLink(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && u.Scheme == "pideck-v2" && u.Host == "tailcat"
}

// ValidTailcatAddress admits only a literal capability, not DNS or CLI options.
func ValidTailcatAddress(address string) bool {
	if len(address) < 18 || len(address) > 4096 || !strings.HasPrefix(address, "tc") {
		return false
	}
	for _, c := range address[2:] {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

func validTailcatPairing(p TailcatPairing) bool {
	if !ValidTailcatAddress(p.Address) || p.Port < 1024 || p.Port > 65535 || p.Token == "" {
		return false
	}
	for _, c := range p.Token {
		if c < '!' || c > '~' {
			return false
		}
	}
	return true
}

func TailcatLink(p TailcatPairing) (string, error) {
	if !validTailcatPairing(p) {
		return "", errTailcatLink
	}
	q := url.Values{"v": {"1"}, "address": {p.Address}, "port": {strconv.Itoa(p.Port)}, "token": {p.Token}}
	link := "pideck-v2://tailcat?" + q.Encode()
	if len(link) > MaxTailcatLink {
		return "", errTailcatLink
	}
	return link, nil
}

func ParseTailcatLink(raw string) (TailcatPairing, error) {
	raw = strings.TrimSpace(raw)
	if len(raw) > MaxTailcatLink {
		return TailcatPairing{}, errTailcatLink
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "pideck-v2" || u.Host != "tailcat" || u.User != nil || u.Path != "" || u.Fragment != "" || u.Opaque != "" {
		return TailcatPairing{}, errTailcatLink
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil || len(q) != 4 {
		return TailcatPairing{}, errTailcatLink
	}
	for _, key := range []string{"v", "address", "port", "token"} {
		if len(q[key]) != 1 {
			return TailcatPairing{}, errTailcatLink
		}
	}
	port, err := strconv.Atoi(q.Get("port"))
	p := TailcatPairing{q.Get("address"), port, q.Get("token")}
	if err != nil || q.Get("v") != "1" || !validTailcatPairing(p) {
		return TailcatPairing{}, errTailcatLink
	}
	return p, nil
}
