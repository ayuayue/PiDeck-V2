//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestSessionContinuationCodexSendRechecksNativePathAfterInspect(t *testing.T) {
	for _, action := range []string{"redirected-in-inspection", "redirected-missing-in-inspection", "already-redirected", "unchanged", "missing-unchanged", "omitted-path"} {
		t.Run(action, func(t *testing.T) {
			st, prepared, lease, plan, source, packet, _ := continuationCodexStartFixture(t, "projection-early", acpHooks{})
			inside, outside := filepath.Join(plan.home, "sessions"), t.TempDir()
			if err := os.MkdirAll(inside, 0700); err != nil {
				t.Fatal(err)
			}
			native := []byte("original native transcript\n")
			foreign := []byte("outside native transcript\n")
			for path, contents := range map[string][]byte{
				filepath.Join(inside, "thread.jsonl"):  native,
				filepath.Join(outside, "thread.jsonl"): foreign,
			} {
				if err := os.WriteFile(path, contents, 0600); err != nil {
					t.Fatal(err)
				}
			}
			alias := filepath.Join(plan.home, "alias")
			linkTo := func(target string) error { return continuationCodexTestPathAlias(alias, target) }
			if err := linkTo(inside); err != nil {
				t.Fatal(err)
			}
			name := "thread.jsonl"
			if strings.Contains(action, "missing") {
				name = "future.jsonl"
			}
			if action != "omitted-path" {
				plan.command.Env = append(plan.command.Env, "PIDECK_CONTINUATION_CODEX_THREAD_PATH="+filepath.Join(alias, name))
			}
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			run, ready, err := st.startContinuationCodex(ctx, prepared.token(), lease, plan, source, settledContinuationSource(prepared.Handoff.Generation))
			cleanupContinuationCodexRuntime(t, run)
			if err != nil {
				t.Fatal(err)
			}
			if action != "omitted-path" && run.binding.NativePath != filepath.Join(alias, name) {
				t.Fatalf("fixture native path = %q", run.binding.NativePath)
			}
			before, err := os.ReadFile(source.files[0].path)
			if err != nil {
				t.Fatal(err)
			}
			redirect := func() error {
				if err := os.Remove(alias); err != nil {
					return err
				}
				if err := linkTo(outside); err != nil {
					return err
				}
				actual, err := os.Stat(alias)
				if err != nil {
					return err
				}
				want, err := os.Stat(outside)
				if err != nil {
					return err
				}
				if !os.SameFile(actual, want) {
					return errors.New("fixture alias does not reference the outside directory")
				}
				return nil
			}
			if action == "already-redirected" {
				if err := redirect(); err != nil {
					t.Fatal(err)
				}
			}
			inspections := 0
			got, result, err := run.send(ctx, ready.token(), func(ctx context.Context) (continuationSourceState, error) {
				inspections++
				if strings.HasPrefix(action, "redirected-") {
					if err := redirect(); err != nil {
						return continuationSourceState{}, err
					}
				}
				return settledContinuationSource(ready.Handoff.Generation)(ctx)
			})
			wantInspections := 1
			if action == "already-redirected" {
				wantInspections = 0
			}
			if inspections != wantInspections {
				t.Fatalf("source inspections = %d, want %d", inspections, wantInspections)
			}
			if strings.HasPrefix(action, "redirected-") || action == "already-redirected" {
				if err == nil {
					t.Fatalf("redirected native path reached send: phase=%s result=%+v", got.Handoff.Phase, result)
				}
				if action != "already-redirected" && !strings.Contains(err.Error(), "Codex transcript is outside the prepared home") {
					t.Fatal("lost native path rejection", err)
				}
				assertContinuationSwitchUnchanged(t, st, ready)
				if _, err := os.Stat(packet); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("rejected send wrote turn/start", err)
				}
				run.client.codex.mu.Lock()
				reserved := run.client.codex.active != nil
				run.client.codex.mu.Unlock()
				if reserved || run.client.isClosed() || run.client.continuationCodexRetired.Load() {
					t.Fatalf("path rejection changed transport: reserved=%v", reserved)
				}
				for _, binding := range []continuationNativeBinding{ready.Manifest.Segments[0].Binding, run.binding} {
					// Check the native identity too: its path now resolves elsewhere.
					binding.NativePath = ""
					if other, err := st.acquireContinuationWriter(context.Background(), "other-owner", []continuationNativeBinding{binding}); err == nil {
						other.Close()
						t.Fatal("rejected send released a writer")
					}
				}
			} else if err != nil || got.Handoff.Phase != continuationCompleted || !result.Terminal {
				t.Fatalf("normal native path send = %s, %+v, %v", got.Handoff.Phase, result, err)
			} else if _, err := os.Stat(packet); err != nil {
				t.Fatal("normal send did not reach target", err)
			}
			for path, contents := range map[string][]byte{
				source.files[0].path:                   before,
				filepath.Join(inside, "thread.jsonl"):  native,
				filepath.Join(outside, "thread.jsonl"): foreign,
			} {
				if after, err := os.ReadFile(path); err != nil || !bytes.Equal(contents, after) {
					t.Fatal("send changed native history", path, err)
				}
			}
		})
	}
}

func TestSessionContinuationCodexNativePathPreservesLongPathsAndAliasedHome(t *testing.T) {
	home := t.TempDir()
	component := strings.Repeat("directory-", 18) + "原生记录"
	parent := filepath.Join(home, component)
	if err := os.MkdirAll(parent, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(parent, "thread.jsonl"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "home-alias")
	if err := continuationCodexTestPathAlias(alias, home); err != nil {
		t.Fatal(err)
	}
	plan := &continuationCodexPlan{home: alias}
	for _, suffix := range []string{"thread.jsonl", filepath.Join("missing", "nested", "future.jsonl")} {
		t.Run(suffix, func(t *testing.T) {
			path := filepath.Join(alias, component, suffix)
			if err := plan.checkNativePath(path); err != nil {
				t.Fatal("rejected native path inside an aliased home", err)
			}
			resolved, err := continuationCodexNativePath(path)
			if err != nil || !samePath(resolved, filepath.Join(parent, suffix)) {
				t.Fatalf("resolved native path = %q, %v", resolved, err)
			}
		})
	}
	if _, err := continuationCodexNativePath(filepath.Join(home, "invalid\x00path")); err == nil {
		t.Fatal("accepted an invalid native path")
	}
}

func continuationCodexTestPathAlias(alias, target string) error {
	if runtime.GOOS != "windows" {
		return os.Symlink(target, alias)
	}
	// Directory junctions exercise path resolution without requiring
	// the Windows symbolic-link privilege.
	cmd := exec.Command("cmd.exe", "/c", "mklink", "/J", alias, target)
	hideWindow(cmd)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("create test junction: %w: %s", err, output)
	}
	return nil
}
