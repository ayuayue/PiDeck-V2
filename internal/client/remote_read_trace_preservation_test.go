//go:build !js

package client

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptrace"
	"testing"
)

type remoteReadTraceStub struct {
	roundTrip func(*http.Request) (*http.Response, error)
	closed    bool
}

func (stub *remoteReadTraceStub) RoundTrip(req *http.Request) (*http.Response, error) {
	return stub.roundTrip(req)
}

func (stub *remoteReadTraceStub) CloseIdleConnections() { stub.closed = true }

type remoteReadTraceStubBody struct {
	closed bool
	err    error
}

func (body *remoteReadTraceStubBody) Read(p []byte) (int, error) {
	return copy(p, "x"), body.err
}

func (body *remoteReadTraceStubBody) Close() error {
	body.closed = true
	return body.err
}

func TestRemoteReadTracePreservesTransport(t *testing.T) {
	for _, failTransport := range []bool{false, true} {
		t.Run(map[bool]string{false: "body-error", true: "transport-error"}[failTransport], func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://loopback.invalid/api/state", nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", "Bearer fixed-test-token")
			sentinel := errors.New("trace-test-error")
			body := &remoteReadTraceStubBody{err: sentinel}
			stub := &remoteReadTraceStub{roundTrip: func(got *http.Request) (*http.Response, error) {
				if got.Method != req.Method || got.URL != req.URL || got.Header.Get("Authorization") != req.Header.Get("Authorization") || httptrace.ContextClientTrace(got.Context()) == nil {
					t.Fatal("tracing changed the request or omitted the HTTP trace")
				}
				cancel()
				if !errors.Is(got.Context().Err(), context.Canceled) {
					t.Fatal("tracing detached request cancellation")
				}
				if failTransport {
					return nil, sentinel
				}
				return &http.Response{StatusCode: http.StatusOK, Body: body}, nil
			}}
			client := &remoteClient{http: &http.Client{Transport: stub}}
			traceRemoteRead(t, client)
			resp, err := client.http.Transport.RoundTrip(req)
			if failTransport {
				if resp != nil || err != sentinel {
					t.Fatalf("transport result = %v, %v; want nil and original error", resp, err)
				}
			} else {
				if err != nil || resp.StatusCode != http.StatusOK {
					t.Fatalf("response = %v, %v", resp, err)
				}
				buf := make([]byte, 1)
				if n, err := resp.Body.Read(buf); n != 1 || string(buf) != "x" || err != sentinel {
					t.Fatalf("body result = %q, %d, %v; want x, 1 and original error", buf, n, err)
				}
				if err := resp.Body.Close(); err != sentinel || !body.closed {
					t.Fatalf("body close = %v, closed=%v", err, body.closed)
				}
			}
			client.close()
			if !stub.closed {
				t.Fatal("tracing omitted idle connection cleanup")
			}
		})
	}
}

var _ io.ReadCloser = (*remoteReadTraceStubBody)(nil)
