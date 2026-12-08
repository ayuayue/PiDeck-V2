//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"example.com/pideck/internal/remotewire"
)

// Only the fixture executable reached through the private PATH handles this mode.
func init() {
	dir := os.Getenv("PIDECK_TEST_HISTORY_SSH")
	if dir == "" || len(os.Args) != 9 || os.Args[7] != "history-fixture" {
		return
	}
	if os.Args[1] != "-o" || os.Args[2] != "BatchMode=yes" || os.Args[4] != "ConnectTimeout=10" || !strings.Contains(os.Args[8], `head -c 33554433`) {
		os.Exit(2)
	}
	switch os.Getenv("PIDECK_TEST_HISTORY_MODE") {
	case "missing":
		os.Exit(41)
	case "failed":
		os.Exit(43)
	}
	fmt.Fprintln(os.Stdout, `{"type":"message","id":"target-user","message":{"role":"user","content":"target question"}}`)
	if os.Getenv("PIDECK_TEST_HISTORY_MODE") == "completed" {
		os.Exit(0)
	}
	if err := os.WriteFile(filepath.Join(dir, "ready"), []byte("ready"), 0600); err != nil {
		os.Exit(3)
	}
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	limit := time.NewTimer(8 * time.Second)
	defer limit.Stop()
	for {
		select {
		case <-tick.C:
			if _, err := os.Stat(filepath.Join(dir, "release")); err == nil {
				os.Exit(0)
			}
		case <-limit.C:
			os.Exit(4)
		}
	}
}

func historySSHFixture(t *testing.T, mode string) string {
	t.Helper()
	dir := t.TempDir()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	name := "ssh"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	input, err := os.Open(executable)
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	output, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
	if err != nil {
		t.Fatal(err)
	}
	_, copyErr := io.Copy(output, input)
	closeErr := output.Close()
	if copyErr != nil || closeErr != nil {
		t.Fatalf("fixture executable: copy=%v close=%v", copyErr, closeErr)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("PIDECK_TEST_HISTORY_SSH", dir)
	t.Setenv("PIDECK_TEST_HISTORY_MODE", mode)
	if got, err := exec.LookPath("ssh"); err != nil || got != filepath.Join(dir, name) {
		t.Fatalf("fixture PATH resolved %q, %v", got, err)
	}
	return dir
}

func TestTargetHistoryContextCancellation(t *testing.T) {
	for _, mode := range []string{"already-canceled", "cancel", "deadline"} {
		t.Run(mode, func(t *testing.T) {
			dir := historySSHFixture(t, mode)
			limit := 6 * time.Second
			if mode == "deadline" {
				limit = 2 * time.Second
			}
			ctx, cancel := context.WithTimeout(context.Background(), limit)
			defer cancel()
			if mode == "already-canceled" {
				cancel()
			}
			type result struct {
				entry historyEntry
				err   error
			}
			done := make(chan result, 1)
			go func() {
				entry, err := targetSessionHistoryContext(ctx, target{Kind: targetSSH, Host: "history-fixture"}, "/home/fixture/.pinica/sessions/history.jsonl")
				done <- result{entry, err}
			}()
			if mode != "already-canceled" {
				tick := time.NewTicker(10 * time.Millisecond)
				defer tick.Stop()
				for {
					if _, err := os.Stat(filepath.Join(dir, "ready")); err == nil {
						break
					}
					select {
					case got := <-done:
						t.Fatalf("target returned before blocked read: %v", got.err)
					case <-ctx.Done():
						t.Fatal("target did not reach blocked read before deadline")
					case <-tick.C:
					}
				}
				if mode == "cancel" {
					cancel()
				}
			}
			<-ctx.Done()
			select {
			case got := <-done:
				if !errors.Is(got.err, ctx.Err()) || len(got.entry.msgs) != 0 || len(got.entry.view) != 0 {
					t.Fatalf("canceled read: error=%v want=%v msgs=%d view=%d", got.err, ctx.Err(), len(got.entry.msgs), len(got.entry.view))
				}
			case <-time.After(time.Second):
				t.Fatal("target reader did not stop after cancellation")
			}
			if mode == "already-canceled" {
				if _, err := os.Stat(filepath.Join(dir, "ready")); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("already canceled read started target command")
				}
			}
		})
	}
}

func TestRemoteTargetHistoryRequestCancellation(t *testing.T) {
	for _, mode := range []string{"completed", "missing", "failed", "cancel", "deadline"} {
		t.Run(mode, func(t *testing.T) {
			dir := historySSHFixture(t, mode)
			a, s, posts := transcriptCancellationFixture(t)
			s.Target = target{Kind: targetSSH, Host: "history-fixture"}
			s.File = "/home/fixture/.pinica/sessions/history.jsonl"
			limit := 6 * time.Second
			if mode == "deadline" {
				limit = 2 * time.Second
			}
			ctx, cancel := context.WithTimeout(context.Background(), limit)
			defer cancel()
			req := httptest.NewRequest(http.MethodGet, "/api/session/"+s.ID, nil).WithContext(ctx)
			req.Header.Set("Authorization", "Bearer transcript-test-token")
			rec := httptest.NewRecorder()
			h := (&remoteHost{app: a, token: "transcript-test-token"}).handler()
			done := make(chan struct{})
			go func() { defer close(done); h.ServeHTTP(rec, req) }()
			select {
			case post := <-posts:
				post()
			case <-time.After(5 * time.Second):
				t.Fatal("target capture was not posted")
			}
			if mode == "cancel" || mode == "deadline" {
				tick := time.NewTicker(10 * time.Millisecond)
				defer tick.Stop()
				for {
					if _, err := os.Stat(filepath.Join(dir, "ready")); err == nil {
						break
					}
					select {
					case <-done:
						t.Fatal("target returned before blocked read")
					case <-ctx.Done():
						t.Fatal("target did not reach blocked read before deadline")
					case <-tick.C:
					}
				}
				if mode == "cancel" {
					cancel()
				}
				<-ctx.Done()
				select {
				case <-done:
				case <-time.After(time.Second):
					t.Error("canceled request left target history command running")
					if err := os.WriteFile(filepath.Join(dir, "release"), nil, 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("target history handler did not finish")
			}
			if mode == "cancel" || mode == "deadline" {
				if rec.Body.Len() != 0 || rec.Header().Get("Content-Type") != "" || s.loaded.GetUntracked() || len(s.turns.GetUntracked()) != 0 {
					t.Fatal("canceled target read published a response or session history")
				}
				return
			}
			var got remotewire.Transcript
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
				t.Fatalf("target response=%d %q, %v", rec.Code, rec.Body.String(), err)
			}
			switch mode {
			case "completed":
				if len(got.Messages) != 1 || got.Messages[0].Text != "target question" || got.Error != "" {
					t.Fatalf("target projection: %+v", got)
				}
			case "missing":
				if len(got.Messages) != 0 || got.Error != "" {
					t.Fatalf("missing target projection: %+v", got)
				}
			case "failed":
				if got.Error == "" || len(got.Messages) != 0 {
					t.Fatalf("failed target projection: %+v", got)
				}
			}
		})
	}
}
