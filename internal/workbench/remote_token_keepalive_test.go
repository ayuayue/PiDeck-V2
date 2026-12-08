//go:build !js && !android && !ios

package workbench

import (
	"bufio"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRemoteTokenManualRevocationOnKeepAlive(t *testing.T) {
	a, screen := remoteTokenEditorFixture(t, "old-current")
	onNativeUI(t, screen, a, func() {
		a.remote.mu.Lock()
		a.remote.tokenExpire = true
		a.remote.prevToken, a.remote.prevReplaced = "old-grace", a.remote.now().UnixMilli()
		a.remote.mu.Unlock()
	})
	request := remoteTokenKeepAliveRequests(t, a.remote)
	request("old-current", http.StatusOK, "")
	request("old-grace", http.StatusOK, "old-current")
	onNativeUI(t, screen, a, func() {
		if !a.remote.setToken("replacement") {
			t.Error("manual replacement rejected")
		}
	})
	request("old-current", http.StatusUnauthorized, "")
	request("old-grace", http.StatusUnauthorized, "")
	request("replacement", http.StatusOK, "")
}

func TestRemoteTokenGraceExpiryOnKeepAlive(t *testing.T) {
	host, clock := newTokenTestHost(t, true)
	host.prevToken, host.prevReplaced = "previous", clock.Now().UnixMilli()
	request := remoteTokenKeepAliveRequests(t, host)
	request("previous", http.StatusOK, "current")
	clock.Advance(remoteTokenGrace - time.Millisecond)
	request("previous", http.StatusOK, "current")
	clock.Advance(time.Millisecond)
	request("previous", http.StatusUnauthorized, "")
	request("current", http.StatusOK, "")
	request("unknown", http.StatusUnauthorized, "")
}

// Exercise the production router repeatedly on one HTTP/1.1 connection, without
// the system TCP handshake. No connection is redialed between token changes.
func remoteTokenKeepAliveRequests(t *testing.T, host *remoteHost) func(string, int, string) {
	t.Helper()
	client, peer := net.Pipe()
	listener := &remoteTokenPipeListener{ready: make(chan net.Conn, 1), done: make(chan struct{})}
	listener.ready <- peer
	server := &http.Server{Handler: host.handler()}
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()
	t.Cleanup(func() {
		_ = client.Close()
		if err := server.Close(); err != nil {
			t.Errorf("close token HTTP server: %v", err)
		}
		select {
		case err := <-served:
			if !errors.Is(err, http.ErrServerClosed) {
				t.Errorf("serve token HTTP: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Error("token HTTP server did not exit")
		}
		if got := listener.accepted.Load(); got != 1 {
			t.Errorf("accepted connections = %d, want exactly one", got)
		}
	})
	reader := bufio.NewReader(client)
	return func(token string, status int, replacement string) {
		t.Helper()
		if err := client.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequest(http.MethodGet, "http://token.test/api/ping", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		if err := req.Write(client); err != nil {
			t.Fatalf("write keep-alive request: %v", err)
		}
		resp, err := http.ReadResponse(reader, req)
		if err != nil {
			t.Fatalf("read keep-alive response: %v", err)
		}
		body := map[string]any{}
		decodeErr := json.NewDecoder(resp.Body).Decode(&body)
		closeErr := resp.Body.Close()
		if decodeErr != nil || closeErr != nil {
			t.Fatalf("response body decode=%v close=%v", decodeErr, closeErr)
		}
		if resp.StatusCode != status || resp.Close || resp.ProtoMajor != 1 || resp.ProtoMinor != 1 {
			t.Fatalf("response status=%d close=%v protocol=%s, want status=%d and persistent HTTP/1.1", resp.StatusCode, resp.Close, resp.Proto, status)
		}
		if resp.Header.Get(remoteTokenHeader) != replacement {
			t.Error("replacement-token header does not match authorization outcome")
		}
		if status == http.StatusOK && body["name"] != "Pinica" {
			t.Error("authorized request did not reach the production ping handler")
		}
		if status == http.StatusUnauthorized && (body["error"] != "访问令牌无效" || body["name"] != nil) {
			t.Error("revoked request received protected ping data or an unexpected error")
		}
		t.Logf("same connection: status=%d replacement header=%v", resp.StatusCode, resp.Header.Get(remoteTokenHeader) != "")
	}
}

type remoteTokenPipeListener struct {
	ready    chan net.Conn
	done     chan struct{}
	once     sync.Once
	accepted atomic.Int32
}

func (l *remoteTokenPipeListener) Accept() (net.Conn, error) {
	select {
	case conn := <-l.ready:
		l.accepted.Add(1)
		return conn, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

func (l *remoteTokenPipeListener) Close() error {
	l.once.Do(func() { close(l.done) })
	return nil
}

func (*remoteTokenPipeListener) Addr() net.Addr { return remoteTokenPipeAddr{} }

type remoteTokenPipeAddr struct{}

func (remoteTokenPipeAddr) Network() string { return "pipe" }
func (remoteTokenPipeAddr) String() string  { return "token.test" }
