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

func TestSessionContinuationPiCancelUnstartedUsesProcessLaunchBoundary(t *testing.T) {
	for _, stage := range []string{"transport", "process"} {
		t.Run(stage, func(t *testing.T) {
			f := newContinuationPiPrepareFixture(t, nil)
			_, _, _, plan, _, launch, commands := continuationPiStartFixture(t, "empty")
			f.draft.Target, f.draft.Request.Images = plan.selection, nil
			c, source, err := f.prepare(settledContinuationSource(7))
			if err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(f.binding.NativePath)
			if err != nil {
				t.Fatal(err)
			}
			if stage == "transport" {
				plan.command.Stdin = bytes.NewReader(nil)
			} else {
				plan.command.Path = filepath.Join(t.TempDir(), "missing-pi-executable")
				plan, err = scopedContinuationPiPlan(plan.command, plan.sessions, plan.nativeID)
				if err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			run, got, startErr := f.st.startContinuationPi(ctx, c.token(), f.lease, plan, source, settledContinuationSource(7))
			cleanupContinuationPiRuntime(t, run)
			if startErr == nil || run != nil || !plan.used || got.token() != c.token() || plan.command.Process != nil {
				t.Fatalf("failed startup: run=%v used=%v process=%v err=%v", run != nil, plan.used, plan.command.Process, startErr)
			}
			if stage == "transport" && !strings.Contains(startErr.Error(), "Stdin already set") ||
				stage == "process" && !strings.Contains(startErr.Error(), "启动 pi 失败") {
				t.Fatalf("unexpected startup failure: %v", startErr)
			}
			assertContinuationSwitchUnchanged(t, f.st, c)
			next, err := f.st.cancelUnstartedContinuationSwitch(ctx, c.token(), f.lease)
			if stage == "transport" {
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
			if _, _, err := f.st.startContinuationPi(ctx, c.token(), f.lease, plan, source, settledContinuationSource(7)); err == nil {
				t.Fatal("reused a failed single-use launch plan")
			}
			for _, path := range []string{launch, commands} {
				if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("failed launch created a protocol record: %v", err)
				}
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
