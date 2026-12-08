//go:build !js

package client

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync"
	"testing"
)

type remoteReadServer func(*testing.T, http.Handler) (string, http.RoundTripper)

func TestRemoteReadPipeResponseMustFinish(t *testing.T) {
	testRemoteReadResponseMustFinish(t, pipeRemoteReadServer, true)
}

func TestRemoteReadPipeResponseRetryIsBounded(t *testing.T) {
	testRemoteReadResponseRetryIsBounded(t, pipeRemoteReadServer, true)
}

// pipeRemoteReadServer keeps HTTP framing and cancellation real while removing
// the operating system's TCP handshake from the shared body-failure scenarios.
func pipeRemoteReadServer(t *testing.T, handler http.Handler) (string, http.RoundTripper) {
	t.Helper()
	listener := &remoteReadPipeListener{incoming: make(chan net.Conn), done: make(chan struct{})}
	server := &http.Server{Handler: handler}
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		client, peer := net.Pipe()
		select {
		case listener.incoming <- peer:
			return client, nil
		case <-ctx.Done():
			_ = client.Close()
			_ = peer.Close()
			return nil, ctx.Err()
		case <-listener.done:
			_ = client.Close()
			_ = peer.Close()
			return nil, net.ErrClosed
		}
	}}
	t.Cleanup(func() {
		transport.CloseIdleConnections()
		if err := server.Close(); err != nil {
			t.Errorf("close in-memory HTTP server: %v", err)
		}
		if err := <-served; !errors.Is(err, http.ErrServerClosed) {
			t.Errorf("serve in-memory HTTP: %v", err)
		}
	})
	return "http://remote-read.test", transport
}

type remoteReadPipeListener struct {
	incoming chan net.Conn
	done     chan struct{}
	once     sync.Once
}

func (listener *remoteReadPipeListener) Accept() (net.Conn, error) {
	select {
	case conn := <-listener.incoming:
		return conn, nil
	case <-listener.done:
		return nil, net.ErrClosed
	}
}

func (listener *remoteReadPipeListener) Close() error {
	listener.once.Do(func() { close(listener.done) })
	return nil
}

func (*remoteReadPipeListener) Addr() net.Addr { return remoteReadPipeAddr{} }

type remoteReadPipeAddr struct{}

func (remoteReadPipeAddr) Network() string { return "pipe" }
func (remoteReadPipeAddr) String() string  { return "remote-read.test" }
