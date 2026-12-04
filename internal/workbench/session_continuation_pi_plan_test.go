//go:build !js && !android && !ios

package workbench

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

func TestSessionContinuationPiPlanPinsActualChildScopeWithoutLaunch(t *testing.T) {
	for _, value := range []string{"", "relative-agent", "~/custom-agent", "~"} {
		t.Run(value, func(t *testing.T) {
			cwd, home, sessions := t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "sessions")
			homeKey := "HOME"
			if runtime.GOOS == "windows" {
				homeKey = "USERPROFILE"
			}
			t.Setenv(homeKey, home)
			t.Setenv("PI_CODING_AGENT_DIR", value)
			plan, err := planContinuationPi(cwd, os.Args[0], sessions)
			if err != nil {
				t.Fatal(err)
			}
			want := filepath.Join(home, ".pi", "agent")
			switch value {
			case "relative-agent":
				want = filepath.Join(cwd, value)
			case "~/custom-agent":
				want = filepath.Join(home, "custom-agent")
			case "~":
				want = home
			}
			if !samePath(plan.agentDir, want) || continuationChildEnv(plan.command.Env, "PI_CODING_AGENT_DIR") != plan.agentDir ||
				plan.selection.Driver != "pi" || plan.selection.Profile != continuationPiProfile(plan.agentDir) || plan.command.Process != nil {
				t.Fatalf("plan = %+v", plan)
			}
			for _, pair := range [][2]string{{"--session-dir", plan.sessions}, {"--session-id", plan.nativeID}, {"--mode", "rpc"}} {
				index := slices.Index(plan.command.Args, pair[0])
				if index < 0 || index+1 >= len(plan.command.Args) || plan.command.Args[index+1] != pair[1] {
					t.Fatalf("unfrozen %s: %v", pair[0], plan.command.Args)
				}
			}
			if err := plan.checkScope(); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(sessions); !os.IsNotExist(err) {
				t.Fatalf("planning created native session directory: %v", err)
			}
			if value != "~" {
				if _, err := os.Stat(plan.agentDir); !os.IsNotExist(err) {
					t.Fatalf("planning created agent directory: %v", err)
				}
			}
			next, err := planContinuationPi(cwd, os.Args[0], sessions)
			if err != nil || next.nativeID == plan.nativeID || !validContinuationID(plan.nativeID) {
				t.Fatalf("fresh identity = %v, %v", next, err)
			}
		})
	}
}

func TestSessionContinuationPiPlanRejectsNonPersistentOrInvalidScope(t *testing.T) {
	cwd, root := t.TempDir(), t.TempDir()
	if _, err := planContinuationPi(cwd, os.Args[0], root, piLocalTools{modelProbe: true}); err == nil {
		t.Fatal("planned a nonpersistent target")
	}
	file := filepath.Join(root, "not-directory")
	if err := os.WriteFile(file, []byte("file"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := planContinuationPi(file, os.Args[0], root); err == nil {
		t.Fatal("planned a file as cwd")
	}
	t.Setenv("PI_CODING_AGENT_DIR", file)
	if _, err := planContinuationPi(cwd, os.Args[0], root); err == nil {
		t.Fatal("planned a file as agent directory")
	}
	t.Setenv("PI_CODING_AGENT_DIR", filepath.Join(root, "agent"))
	if _, err := planContinuationPi(cwd, os.Args[0], file); err == nil {
		t.Fatal("planned a file as session directory")
	}
}
