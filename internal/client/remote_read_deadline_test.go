//go:build !js

package client

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

type remoteReadDeadlineTransport func(*http.Request) (*http.Response, error)

func (f remoteReadDeadlineTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestRemoteReadRetrySharesDeadline(t *testing.T) {
	slots := make(chan struct{}, 2)
	for _, tt := range []struct {
		name        string
		parentLimit time.Duration
		stallSecond bool
		wantTimeout bool
	}{
		{name: "retry keeps original twelve-second deadline"},
		{name: "shorter parent caps both attempts", parentLimit: 2 * time.Second},
		{name: "parent expires during retry wait", parentLimit: 100 * time.Millisecond, wantTimeout: true},
		{name: "parent expires in second response", parentLimit: 500 * time.Millisecond, stallSecond: true, wantTimeout: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			slots <- struct{}{}
			// Queue before creating deadlines and hold the slot through HTTP cleanup.
			t.Cleanup(func() { <-slots })
			parent := context.Background()
			if tt.parentLimit != 0 {
				var cancel context.CancelFunc
				parent, cancel = context.WithTimeout(parent, tt.parentLimit)
				defer cancel()
			}
			var received atomic.Int32
			address, base := pipeRemoteReadServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				attempt := received.Add(1)
				if r.Method != http.MethodGet || r.URL.Path != "/api/state" || r.Header.Get("Authorization") != "Bearer test-token" {
					t.Error("read retry changed method, path or authorization")
				}
				if attempt == 1 {
					body := `{"host":"discarded","version":"tainted"}`
					w.Header().Set("Content-Length", fmt.Sprint(len(body)+1))
					_, _ = fmt.Fprint(w, body)
					return
				}
				if tt.stallSecond {
					<-r.Context().Done()
					return
				}
				_, _ = fmt.Fprint(w, `{"host":"desk"}`)
			}))
			var deadlines []time.Time
			var firstAttemptAt time.Time
			transport := remoteReadDeadlineTransport(func(req *http.Request) (*http.Response, error) {
				if len(deadlines) == 0 {
					firstAttemptAt = time.Now()
				}
				deadline, ok := req.Context().Deadline()
				if !ok {
					t.Fatal("read attempt has no deadline")
				}
				deadlines = append(deadlines, deadline)
				return base.RoundTrip(req)
			})
			client, _, err := newRemoteClient(address, "test-token")
			if err != nil {
				t.Fatal(err)
			}
			defer client.close()
			client.http.Transport = transport
			started := time.Now()
			out, err := client.stateContext(parent)
			t.Logf("read error=%v attempts=%d received=%d deadline budget=%s elapsed=%s host=%q version=%q", err, len(deadlines), received.Load(), deadlines[0].Sub(started), time.Since(started), out.Host, out.Version)
			wantAttempts := 2
			if tt.wantTimeout && !tt.stallSecond {
				wantAttempts = 1
			}
			if len(deadlines) != wantAttempts || int(received.Load()) != wantAttempts {
				t.Fatalf("read attempts=%d received=%d, want %d", len(deadlines), received.Load(), wantAttempts)
			}
			if tt.wantTimeout {
				if !errors.Is(err, context.DeadlineExceeded) || out.Host != "" || out.Version != "" {
					t.Errorf("expired read error=%v output=%+v, want deadline exceeded and no failed response fields", err, out)
				}
			} else if err != nil || out.Host != "desk" || out.Version != "" {
				t.Errorf("recovering read error=%v output=%+v, want desk without failed response fields", err, out)
			}
			if len(deadlines) == 2 && !deadlines[0].Equal(deadlines[1]) {
				t.Errorf("retry extended deadline by %s; want the original operation deadline", deadlines[1].Sub(deadlines[0]))
			}
			if tt.parentLimit != 0 {
				parentDeadline, _ := parent.Deadline()
				if !deadlines[0].Equal(parentDeadline) {
					t.Errorf("attempt deadline=%v, want parent deadline %v", deadlines[0], parentDeadline)
				}
			} else if deadline := deadlines[0]; deadline.Before(started.Add(12*time.Second)) || deadline.After(firstAttemptAt.Add(12*time.Second)) {
				t.Errorf("initial read deadline=%v, want between %v and %v", deadline, started.Add(12*time.Second), firstAttemptAt.Add(12*time.Second))
			}
		})
	}
}
