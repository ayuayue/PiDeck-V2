//go:build !js

package client

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"sync"
	"testing"
	"time"
)

// remoteReadTraceTransport observes the real transport without changing its
// dialing, cancellation, pooling or retry policy. Each RoundTrip owns its trace
// so a late connect callback cannot be mistaken for a later retry.
type remoteReadTraceTransport struct {
	base  http.RoundTripper
	mu    sync.Mutex
	start time.Time
	next  int
	lines []string
	drops int
}

func traceRemoteRead(t *testing.T, client *remoteClient) {
	t.Helper()
	base := client.http.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	trace := &remoteReadTraceTransport{base: base, start: time.Now()}
	client.http.Transport = trace
	t.Cleanup(func() {
		trace.mu.Lock()
		lines, drops := append([]string(nil), trace.lines...), trace.drops
		trace.mu.Unlock()
		for _, line := range lines {
			t.Log(line)
		}
		if drops != 0 {
			t.Logf("transport trace dropped %d events after its 128-event limit", drops)
		}
	})
}

func (tr *remoteReadTraceTransport) record(attempt int, event string) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	if len(tr.lines) == 128 {
		tr.drops++
		return
	}
	tr.lines = append(tr.lines, fmt.Sprintf("transport attempt=%d elapsed=%s %s", attempt, time.Since(tr.start).Round(time.Microsecond), event))
}

func (tr *remoteReadTraceTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	tr.mu.Lock()
	tr.next++
	attempt := tr.next
	tr.mu.Unlock()
	tr.record(attempt, "start")
	trace := &httptrace.ClientTrace{
		ConnectStart: func(network, addr string) {
			tr.record(attempt, "connect-start "+network+" "+addr)
		},
		ConnectDone: func(network, addr string, err error) {
			tr.record(attempt, fmt.Sprintf("connect-done %s %s err=%v", network, addr, err))
		},
		GotConn: func(info httptrace.GotConnInfo) {
			tr.record(attempt, fmt.Sprintf("got-conn reused=%v", info.Reused))
		},
		WroteRequest: func(info httptrace.WroteRequestInfo) {
			tr.record(attempt, fmt.Sprintf("wrote-request err=%v", info.Err))
		},
		GotFirstResponseByte: func() { tr.record(attempt, "first-response-byte") },
	}
	resp, err := tr.base.RoundTrip(req.WithContext(httptrace.WithClientTrace(req.Context(), trace)))
	if err != nil {
		tr.record(attempt, fmt.Sprintf("round-trip-error %T: %v", err, err))
	} else {
		tr.record(attempt, fmt.Sprintf("response-headers status=%d", resp.StatusCode))
		resp.Body = &remoteReadTraceBody{ReadCloser: resp.Body, trace: tr, attempt: attempt}
	}
	return resp, err
}

type remoteReadTraceBody struct {
	io.ReadCloser
	trace   *remoteReadTraceTransport
	attempt int
	started bool
}

func (body *remoteReadTraceBody) Read(p []byte) (int, error) {
	if !body.started {
		body.started = true
		body.trace.record(body.attempt, "body-read-start")
	}
	n, err := body.ReadCloser.Read(p)
	if err != nil {
		body.trace.record(body.attempt, fmt.Sprintf("body-read-end err=%v", err))
	}
	return n, err
}

func (body *remoteReadTraceBody) Close() error {
	err := body.ReadCloser.Close()
	body.trace.record(body.attempt, fmt.Sprintf("body-close err=%v", err))
	return err
}

func (tr *remoteReadTraceTransport) CloseIdleConnections() {
	if closer, ok := tr.base.(interface{ CloseIdleConnections() }); ok {
		closer.CloseIdleConnections()
	}
}
