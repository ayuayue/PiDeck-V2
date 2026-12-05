//go:build !js && !android && !ios

package workbench

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSessionContinuationCodeBuddyProjectEncoding(t *testing.T) {
	cases := []struct{ input, want string }{
		{`C:\Users\a--b\project`, "C-Users-a-b-project"},
		{"///tmp//a:b---", "tmp-a-b"},
		{"/项目/😀", "项目-😀"},
		{strings.Repeat("a", 255), strings.Repeat("a", 255)},
		{strings.Repeat("a", 256), strings.Repeat("a", 180) + "-77f405"},
		{strings.Repeat("中", 86), strings.Repeat("中", 60) + "-c5xr6t"},
		{strings.Repeat("a", 179) + strings.Repeat("😀", 20), strings.Repeat("a", 179) + "-1wauqec"},
	}
	for _, c := range cases {
		if got := continuationCodeBuddyProject(c.input); got != c.want {
			t.Fatalf("workspace encoding: got %q, want %q", got, c.want)
		}
	}
}

func TestSessionContinuationCodeBuddyStartupFileChangesAreRejected(t *testing.T) {
	for _, mode := range []string{"append", "replace", "symlink-file", "symlink-project"} {
		t.Run(mode, func(t *testing.T) {
			_, _, _, plan, _, _ := continuationCodeBuddyStartFixture(t, "empty")
			dir, err := plan.projectDirectory()
			if err != nil {
				t.Fatal(err)
			}
			before, err := plan.startupFiles()
			if err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "new-native.jsonl")
			if err := os.WriteFile(path, nil, 0600); err != nil {
				t.Fatal(err)
			}
			_, observation, err := plan.startupBinding(context.Background(), "new-native", before)
			if err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "append":
				if err := os.WriteFile(path, []byte("changed\n"), 0600); err != nil {
					t.Fatal(err)
				}
			case "replace":
				if err := os.Rename(path, path+".old"); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, nil, 0600); err != nil {
					t.Fatal(err)
				}
			case "symlink-file":
				other := filepath.Join(t.TempDir(), "other.jsonl")
				if err := os.WriteFile(other, nil, 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(other, path); err != nil {
					t.Skipf("symlink unavailable: %v", err)
				}
				if _, _, err := plan.startupBinding(context.Background(), "new-native", before); err == nil {
					t.Fatal("adopted symlink transcript")
				}
			case "symlink-project":
				if err := os.Rename(dir, dir+"-old"); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(dir+"-old", dir); err != nil {
					t.Skipf("symlink unavailable: %v", err)
				}
				if _, err := plan.projectDirectory(); err == nil {
					t.Fatal("accepted redirected project directory")
				}
				return
			}
			if err := checkContinuationCodeBuddyFile(context.Background(), observation); err == nil {
				t.Fatal("accepted changed startup transcript")
			}
		})
	}
}
