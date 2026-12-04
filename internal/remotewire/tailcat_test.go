package remotewire

import (
	"strings"
	"testing"
)

func TestTailcatPairingRoundTrip(t *testing.T) {
	want := TailcatPairing{"tcFixture0123456789_abcdef", 8787, "!punctuation&+=?#%:~"}
	link, err := TailcatLink(want)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ParseTailcatLink(link)
	if err != nil || got != want || !IsTailcatLink(link) {
		t.Fatal("pairing did not round trip")
	}
}

func TestTailcatPairingRejectsUntrustedInput(t *testing.T) {
	link, _ := TailcatLink(TailcatPairing{"tcFixture0123456789_abcdef", 8787, "token"})
	for _, bad := range []string{
		strings.Replace(link, "v=1", "v=2", 1), link + "&v=1", link + "&command=anything",
		link + "#fragment", strings.Replace(link, "8787", "0", 1),
		strings.Replace(link, "tcFixture0123456789_abcdef", "example.com", 1),
		strings.Replace(link, "token=token", "token=%0a", 1),
		strings.Replace(link, "//tailcat?", "//user@tailcat?", 1),
		strings.Replace(link, "//tailcat?", "//tailcat/path?", 1),
		strings.Replace(link, "token=token", "token=%ZZ", 1), link + strings.Repeat("x", MaxTailcatLink),
	} {
		if _, err := ParseTailcatLink(bad); err == nil {
			t.Errorf("accepted malformed pairing (%d bytes)", len(bad))
		}
	}
	if _, err := TailcatLink(TailcatPairing{"tcFixture0123456789_abcdef", 8787, strings.Repeat("!", MaxTailcatLink)}); err == nil {
		t.Fatal("oversized pairing accepted")
	}
}
