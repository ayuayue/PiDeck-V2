//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestSessionContinuationCodeBuddyCancelUnstartedUsesProcessLaunchBoundary(t *testing.T) {
	for _, stage := range []string{"stdin", "stdout", "process"} {
		t.Run(stage, func(t *testing.T) {
			f := newContinuationPiPrepareFixture(t, nil)
			_, _, _, plan, _, commands := continuationCodeBuddyStartFixture(t, "empty")
			if stage == "process" {
				// Freeze an invalid executable from the start, rather than changing the prepared command.
				path := filepath.Join(t.TempDir(), "invalid-codebuddy.exe")
				if err := os.WriteFile(path, []byte("not an executable\n"), 0700); err != nil {
					t.Fatal(err)
				}
				var err error
				plan, err = planContinuationCodeBuddy(plan.selection.Cwd, path, plan.command.Args[1:], plan.command.Env)
				if err != nil {
					t.Fatal(err)
				}
			}
			f.draft.Target, f.draft.Request.Images = plan.selection, nil
			c, source, err := f.prepare(settledContinuationSource(7))
			if err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(f.binding.NativePath)
			if err != nil {
				t.Fatal(err)
			}
			switch stage {
			case "stdin":
				plan.command.Stdin = bytes.NewReader(nil)
			case "stdout":
				plan.command.Stdout = &bytes.Buffer{}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			run, got, startErr := f.st.startContinuationCodeBuddy(ctx, c.token(), f.lease, plan, source, settledContinuationSource(7))
			cleanupContinuationCodeBuddyRuntime(t, run)
			if startErr == nil || run != nil || !plan.used || got.token() != c.token() || plan.command.Process != nil {
				t.Fatalf("failed startup: run=%v used=%v process=%v err=%v", run != nil, plan.used, plan.command.Process, startErr)
			}
			if stage == "process" {
				var pathError *os.PathError
				if !errors.As(startErr, &pathError) || pathError.Path != plan.command.Path {
					t.Fatalf("failure did not reach process creation: %v", startErr)
				}
			} else if stage == "stdin" && !strings.Contains(startErr.Error(), "Stdin already set") ||
				stage == "stdout" && !strings.Contains(startErr.Error(), "Stdout already set") {
				t.Fatalf("unexpected transport failure: %v", startErr)
			}
			assertContinuationSwitchUnchanged(t, f.st, c)
			next, err := f.st.cancelUnstartedContinuationSwitch(ctx, c.token(), f.lease)
			if stage != "process" {
				if err != nil || next.Handoff.Phase != continuationFailed || next.Manifest.PendingHandoffID != "" ||
					next.Manifest.ActiveSegmentID != c.Handoff.SourceSegmentID ||
					!reflect.DeepEqual(next.Manifest.Segments, c.Manifest.Segments) || !reflect.DeepEqual(next.Handoff.Request, c.Handoff.Request) ||
					next.Handoff.History != c.Handoff.History {
					t.Fatalf("transport setup failure lost unstarted evidence: %+v, %v", next, err)
				}
			} else {
				if err == nil {
					t.Fatal("process creation attempt restored an unstarted receipt without exit evidence")
				}
				assertContinuationSwitchUnchanged(t, f.st, c)
			}
			if _, _, err := f.st.startContinuationCodeBuddy(ctx, c.token(), f.lease, plan, source, settledContinuationSource(7)); err == nil {
				t.Fatal("reused a failed single-use launch plan")
			}
			if _, err := os.Stat(commands); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("failed launch created a protocol record: %v", err)
			}
			if after, err := os.ReadFile(f.binding.NativePath); err != nil || !bytes.Equal(after, before) {
				t.Fatalf("failed launch or cancellation changed native source: %v", err)
			}
			if err := f.wire.client.write(map[string]any{"type": "prompt"}); !errors.Is(err, errContinuationSourceBusy) {
				t.Fatalf("failed launch or cancellation released source input: %v", err)
			}
			if other, err := f.st.acquireContinuationWriter(ctx, c.Manifest.SessionID, []continuationNativeBinding{f.binding}); !errors.Is(err, errContinuationLeaseBusy) {
				if other != nil {
					_ = other.Close()
				}
				t.Fatalf("failed launch or cancellation released writer: %v", err)
			}
		})
	}
}
