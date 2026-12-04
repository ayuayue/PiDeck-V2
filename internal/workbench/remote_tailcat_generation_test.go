//go:build !js && !android && !ios

package workbench

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The test executable acts as genkey, without a relay connection or user keys.
func init() {
	mode := os.Getenv("PIDECK_TEST_TAILCAT_CLI")
	if mode == "" || len(os.Args) < 2 || os.Args[1] != "genkey" {
		return
	}
	if mode != "valid" || len(os.Args) != 4 || !strings.HasPrefix(os.Args[2], "--key=") || os.Args[3] != "--fixed-region" || os.Getenv("TAILCAT_ADDR_FILE") != "" {
		os.Exit(2)
	}
	path := strings.TrimPrefix(os.Args[2], "--key=")
	if filepath.Base(path) != "identity.private.json" || !strings.HasPrefix(filepath.Base(filepath.Dir(path)), ".identity-") {
		os.Exit(3)
	}
	if err := os.WriteFile(path, []byte(fixtureTailcatKey), 0600); err != nil {
		os.Exit(4)
	}
	os.Exit(0)
}

func TestTailcatIdentityGeneratesOnceWithFixedRegion(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	directory := filepath.Join(t.TempDir(), "tailcat")
	t.Setenv("PIDECK_TEST_TAILCAT_CLI", "valid")
	t.Setenv("TAILCAT_ADDR_FILE", "must-not-export")
	path, err := tailcatIdentity(context.Background(), executable, directory)
	if err != nil {
		t.Fatal(err)
	}
	if path != filepath.Join(directory, "identity.private.json") {
		t.Fatal("identity published outside private directory")
	}
	entries, err := os.ReadDir(directory)
	if err != nil || len(entries) != 1 {
		t.Fatalf("staging files remain: %v, %v", entries, err)
	}
	t.Setenv("PIDECK_TEST_TAILCAT_CLI", "fail")
	again, err := tailcatIdentity(context.Background(), executable, directory)
	if err != nil || again != path {
		t.Fatalf("saved identity was regenerated: %v", err)
	}
}

func TestTailcatIdentityFailedGenerationDoesNotPublish(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	directory := filepath.Join(t.TempDir(), "tailcat")
	t.Setenv("PIDECK_TEST_TAILCAT_CLI", "fail")
	if _, err := tailcatIdentity(context.Background(), executable, directory); err == nil {
		t.Fatal("failed genkey accepted")
	}
	entries, err := os.ReadDir(directory)
	if err != nil || len(entries) != 0 {
		t.Fatalf("failed generation published an identity: %v, %v", entries, err)
	}
}
