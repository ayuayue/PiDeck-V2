//go:build !js

package client

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"syscall"
	"testing"
	"time"
)

type remoteWriteDeadlineTransport func(*http.Request) (*http.Response, error)

func (f remoteWriteDeadlineTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestRemoteWriteRetrySharesDeadline(t *testing.T) {
	slots := make(chan struct{}, 2)
	for _, tt := range []struct {
		name        string
		limit       time.Duration
		parentLimit time.Duration
		expireFirst bool
		wantTimeout bool
	}{
		{name: "budget expires during retry wait", limit: 100 * time.Millisecond, wantTimeout: true},
		{name: "budget expires in first attempt", limit: 100 * time.Millisecond, expireFirst: true, wantTimeout: true},
		{name: "retry keeps original deadline", limit: 2 * time.Second},
		{name: "parent expires during retry wait", limit: 2 * time.Second, parentLimit: 100 * time.Millisecond, wantTimeout: true},
		{name: "shorter parent caps both attempts", limit: 3 * time.Second, parentLimit: 2 * time.Second},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			slots <- struct{}{}
			// Queue before creating deadlines and keep the slot through case cleanup.
			t.Cleanup(func() { <-slots })
			parentLimit := tt.parentLimit
			if parentLimit == 0 {
				parentLimit = 5 * time.Second
			}
			parent, cancel := context.WithTimeout(context.Background(), parentLimit)
			defer cancel()
			var deadlines []time.Time
			transport := remoteWriteDeadlineTransport(func(req *http.Request) (*http.Response, error) {
				deadline, ok := req.Context().Deadline()
				if !ok {
					t.Fatal("write attempt has no deadline")
				}
				deadlines = append(deadlines, deadline)
				body, err := io.ReadAll(req.Body)
				_ = req.Body.Close()
				if err != nil || string(body) != `{"text":"once"}` || req.Header.Get("Authorization") != "Bearer test-token" {
					t.Fatalf("changed write: body=%q auth=%q error=%v", body, req.Header.Get("Authorization"), err)
				}
				if len(deadlines) == 1 {
					cause := error(syscall.ECONNREFUSED)
					if tt.expireFirst {
						<-req.Context().Done()
						cause = req.Context().Err()
					}
					return nil, &net.OpError{Op: "dial", Net: "tcp", Err: cause}
				}
				return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"id":"applied"}`))}, nil
			})
			client := &remoteClient{base: "http://desk.invalid", token: "test-token", ctx: parent, http: &http.Client{Transport: transport}}
			var out struct{ ID string }
			err := client.postWithin("/api/sessions/session-a/prompt", map[string]string{"text": "once"}, &out, tt.limit)
			if tt.wantTimeout {
				if !errors.Is(err, context.DeadlineExceeded) || len(deadlines) != 1 || out.ID != "" {
					t.Fatalf("expired write: error=%v attempts=%d output=%q, want deadline exceeded, 1 attempt and no output", err, len(deadlines), out.ID)
				}
				return
			}
			if err != nil || len(deadlines) != 2 || out.ID != "applied" {
				t.Fatalf("recovering write: error=%v attempts=%d output=%q, want 2 attempts and applied", err, len(deadlines), out.ID)
			}
			if !deadlines[0].Equal(deadlines[1]) {
				t.Fatalf("retry extended deadline by %s; want the original operation deadline", deadlines[1].Sub(deadlines[0]))
			}
			if tt.parentLimit != 0 {
				parentDeadline, _ := parent.Deadline()
				if !deadlines[1].Equal(parentDeadline) {
					t.Fatalf("attempt deadline = %v, want parent deadline %v", deadlines[1], parentDeadline)
				}
			}
		})
	}
}
