//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"example.com/pideck/internal/remotewire"
)

// The fixture exposes the actual model independently at each read boundary.
func continuationPiFixtureModel(state map[string]any, read int) {
	state["model"] = json.RawMessage(`{"id":"fixture-vision","provider":"fixture","input":["text","image"]}`)
	if raw, ok := os.LookupEnv(fmt.Sprintf("PIDECK_PI_MODEL_STATE_%d", read)); ok {
		if raw == "missing" {
			delete(state, "model")
		} else {
			state["model"] = json.RawMessage(raw)
		}
	}
}

var continuationPiUnsupportedModels = []struct{ name, raw string }{
	{"missing", "missing"},
	{"null", "null"},
	{"text-only", `{"id":"text","provider":"fixture","input":["text"]}`},
	{"no-input", `{"id":"unknown","provider":"fixture"}`},
	{"wrong-input-type", `{"id":"unknown","provider":"fixture","input":"image"}`},
	{"missing-id", `{"provider":"fixture","input":["image"]}`},
	{"blank-provider", `{"id":"vision","provider":" ","input":["image"]}`},
	{"wrong-case", `{"id":"vision","provider":"fixture","input":["Image"]}`},
}

func TestSessionContinuationPiModelStartupRejectsUnverifiedImages(t *testing.T) {
	for _, stage := range []int{1, 2} {
		for _, model := range continuationPiUnsupportedModels {
			t.Run(fmt.Sprintf("read-%d/%s", stage, model.name), func(t *testing.T) {
				st, c, lease, plan, source, _, commands := continuationPiStartFixture(t, "empty", func(h *continuationHandoff) {
					h.Request.Images = []remotewire.Image{{Data: []byte{1, 2}, Name: "keep.png"}}
				})
				plan.command.Env = append(plan.command.Env, fmt.Sprintf("PIDECK_PI_MODEL_STATE_%d=%s", stage, model.raw))
				before := continuationLoadData(t, st, c.Manifest.SessionID)
				ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
				defer cancel()
				run, _, err := st.startContinuationPi(ctx, c.token(), lease, plan, source, settledContinuationSource(c.Handoff.Generation))
				cleanupContinuationPiRuntime(t, run)
				if err == nil || !strings.Contains(err.Error(), "image-capable model") || run == nil {
					t.Fatalf("unverified model accepted: %v", err)
				}
				select {
				case <-run.client.exited:
				default:
					t.Fatal("rejected target process is still live")
				}
				if !reflect.DeepEqual(before, continuationLoadData(t, st, c.Manifest.SessionID)) || len(lease.bindings) != 1 {
					t.Fatal("rejection changed frozen transaction or bound an unusable target")
				}
				log, err := os.ReadFile(commands)
				if err != nil || strings.Count(string(log), "get_state\n") != stage || strings.Contains(string(log), "prompt") {
					t.Fatalf("unexpected target input: %q, %v", log, err)
				}
				if other, err := st.acquireContinuationWriter(ctx, "other", []continuationNativeBinding{c.Manifest.Segments[0].Binding}); err == nil {
					other.Close()
					t.Fatal("rejected startup released source writer")
				}
			})
		}
	}
}

func TestSessionContinuationPiModelSendRechecksBeforeClaim(t *testing.T) {
	for _, model := range continuationPiUnsupportedModels {
		t.Run(model.name, func(t *testing.T) {
			st, c, run, packet, commands := continuationPiSendFixture(t, "started", func(plan *continuationPiPlan) {
				plan.command.Env = append(plan.command.Env, "PIDECK_PI_MODEL_STATE_3="+model.raw)
			})
			before := continuationLoadData(t, st, c.Manifest.SessionID)
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			got, err := run.send(ctx, c.token(), settledContinuationSource(c.Handoff.Generation))
			if err == nil || !strings.Contains(err.Error(), "image-capable model") || got.Handoff.Phase != continuationTargetReady {
				t.Fatalf("changed model crossed the sending claim: %+v, %v", got, err)
			}
			if !reflect.DeepEqual(before, continuationLoadData(t, st, c.Manifest.SessionID)) {
				t.Fatal("model rejection changed transaction or frozen attachments")
			}
			if _, err := os.Stat(packet); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("unverified images reached native input: %v", err)
			}
			log, err := os.ReadFile(commands)
			if err != nil || string(log) != "get_state\nget_state\nget_state\n" {
				t.Fatalf("unexpected commands: %q, %v", log, err)
			}
			if err := run.client.write(map[string]any{"type": "prompt"}); !errors.Is(err, errContinuationSourceBusy) {
				t.Fatalf("rejection opened the input fence: %v", err)
			}
			other, err := st.acquireContinuationWriter(ctx, "other", []continuationNativeBinding{run.binding})
			if err == nil {
				other.Close()
				t.Fatal("model rejection released target writer")
			}
		})
	}
}

func TestSessionContinuationPiModelAllowsTextAndDeclaredVision(t *testing.T) {
	for _, model := range []struct{ name, raw string }{
		{"missing", "missing"},
		{"text-only", `{"id":"text","provider":"fixture","input":["text"]}`},
		{"unknown-shape", `{"input":false}`},
		{"changed-vision", `{"id":"other-vision","provider":"other","input":["image","text"]}`},
	} {
		t.Run(model.name, func(t *testing.T) {
			mode := "no-images"
			if model.name == "changed-vision" {
				mode = "started"
			}
			_, c, run, _, commands := continuationPiSendFixture(t, mode, func(plan *continuationPiPlan) {
				for stage := 1; stage <= 3; stage++ {
					if mode == "no-images" || stage == 3 {
						plan.command.Env = append(plan.command.Env, fmt.Sprintf("PIDECK_PI_MODEL_STATE_%d=%s", stage, model.raw))
					}
				}
			})
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			got, err := run.send(ctx, c.token(), settledContinuationSource(c.Handoff.Generation))
			if err != nil || got.Handoff.Phase != continuationAccepted {
				t.Fatalf("supported request rejected: %+v, %v", got, err)
			}
			log, err := os.ReadFile(commands)
			if err != nil || strings.Count(string(log), "prompt\n") != 1 {
				t.Fatalf("supported request delivery = %q, %v", log, err)
			}
		})
	}
}
