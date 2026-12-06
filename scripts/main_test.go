package main

import (
	"testing"

	"example.com/pideck/internal/appinfo"
)

func TestPinicaManifestIdentity(t *testing.T) {
	name, id, version := readManifest("..")
	if appinfo.Version != "1.0.0" {
		t.Fatalf("app version = %q, want Pinica's first version 1.0.0", appinfo.Version)
	}
	if name != "Pinica" || id != "dev.nsgo.pideckv2" || version != appinfo.Version {
		t.Fatalf("manifest identity = (%q, %q, %q); expected Pinica 1.0.0 with the existing app ID", name, id, version)
	}
}

func TestReadManifestMissingUsesAppVersion(t *testing.T) {
	name, id, version := readManifest(t.TempDir())
	if name != "Pinica" || id != fallbackID || version != appinfo.Version {
		t.Fatalf("manifest fallback = (%q, %q, %q), want (%q, %q, %q)", name, id, version,
			"Pinica", fallbackID, appinfo.Version)
	}
}
