//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"example.com/pideck/internal/orchestration"
)

func TestRemoteWorkflowReadRoutesAreProjectScopedAndBounded(t *testing.T) {
	a, screen, _, _, foreign := orchestrationFixture(t)
	ctx := context.Background()
	_, store, err := a.orchestration.open()
	if err != nil {
		t.Fatal(err)
	}
	trustedProject := a.workspaces.GetUntracked()[0].Path
	scope := orchestration.Scope{Owner: desktopWorkflowOwner, Grant: "desktop-grant", Project: trustedProject, Deadline: time.Now().Add(time.Hour)}
	run := seedRepairPlanHost(t, ctx, store, scope)
	h := (&remoteHost{app: a, token: "workflow-http-token"}).handler()
	request := func(target, token string, requestCtx context.Context) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, target, nil).WithContext(requestCtx)
		req.Header.Set("Authorization", "Bearer "+token)
		done := make(chan struct{})
		go func() { h.ServeHTTP(rec, req); close(done) }()
		screen.WaitUntil(5*time.Second, func() bool {
			select {
			case <-done:
				return true
			default:
				return false
			}
		})
		return rec
	}
	base := "/api/workflows/snapshot?project=" + url.QueryEscape(trustedProject) + "&id=" + url.QueryEscape(run.ID)
	unauthorized := request(base, "wrong", context.Background())
	if unauthorized.Code != http.StatusUnauthorized || unauthorized.Body.Len() == 0 {
		t.Fatalf("unauthorized snapshot status=%d body=%q", unauthorized.Code, unauthorized.Body.String())
	}
	snapshot := request(base, "workflow-http-token", context.Background())
	if snapshot.Code != http.StatusOK || snapshot.Body.Len() > remoteWorkflowPageBytes || snapshot.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("snapshot status=%d bytes=%d cache=%q body=%s", snapshot.Code, snapshot.Body.Len(), snapshot.Header().Get("Cache-Control"), snapshot.Body.String())
	}
	var projected map[string]any
	if err := json.Unmarshal(snapshot.Body.Bytes(), &projected); err != nil {
		t.Fatal(err)
	}
	if projected["lastSeq"] == nil || projected["nextCursor"] == "" || strings.Contains(snapshot.Body.String(), "must-not-start") || strings.Contains(snapshot.Body.String(), "failure output") {
		t.Fatalf("snapshot lacks history checkpoint or leaked private input: %s", snapshot.Body.String())
	}
	wrongProject := request("/api/workflows/snapshot?project="+url.QueryEscape(foreign.WS)+"&id="+url.QueryEscape(run.ID), "workflow-http-token", context.Background())
	if wrongProject.Code != http.StatusForbidden || strings.Contains(wrongProject.Body.String(), run.ID) {
		t.Fatalf("untrusted project response=%d %s", wrongProject.Code, wrongProject.Body.String())
	}
	missing := request("/api/workflows/snapshot?id="+url.QueryEscape(run.ID), "workflow-http-token", context.Background())
	if missing.Code != http.StatusBadRequest {
		t.Fatalf("missing project status=%d", missing.Code)
	}
	for _, target := range []string{
		base + "&unexpected=1",
		base + "&=1",
		base + "&unexpected=%ZZ",
		base + "&id=" + url.QueryEscape(run.ID),
		"/api/workflows/events?project=" + url.QueryEscape(trustedProject) + "&id=" + url.QueryEscape(run.ID) + "&limit=999999",
	} {
		bad := request(target, "workflow-http-token", context.Background())
		if bad.Code != http.StatusBadRequest || bad.Body.Len() > 512 {
			t.Fatalf("invalid query status=%d bytes=%d body=%s", bad.Code, bad.Body.Len(), bad.Body.String())
		}
	}

	eventsURL := "/api/workflows/events?project=" + url.QueryEscape(trustedProject) + "&id=" + url.QueryEscape(run.ID) + "&limit=1"
	first := request(eventsURL, "workflow-http-token", context.Background())
	if first.Code != http.StatusOK || first.Body.Len() > remoteWorkflowPageBytes {
		t.Fatalf("event page status=%d bytes=%d body=%s", first.Code, first.Body.Len(), first.Body.String())
	}
	var page orchestration.WorkflowEventCursorPage
	if err := json.Unmarshal(first.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Events) != 1 || page.NextCursor == "" || page.Next != page.Events[0].Seq {
		t.Fatalf("first page lacks event-bound cursor: %+v", page)
	}
	secondURL := eventsURL + "&cursor=" + url.QueryEscape(page.NextCursor)
	second := request(secondURL, "workflow-http-token", context.Background())
	var next orchestration.WorkflowEventCursorPage
	if second.Code != http.StatusOK || json.Unmarshal(second.Body.Bytes(), &next) != nil || len(next.Events) != 1 || next.Events[0].Seq != page.Events[0].Seq+1 {
		t.Fatalf("second page status=%d body=%s", second.Code, second.Body.String())
	}
	staleCursor := request(eventsURL+"&cursor=not-a-valid-cursor", "workflow-http-token", context.Background())
	if staleCursor.Code != http.StatusConflict || strings.Contains(staleCursor.Body.String(), "nextCursor") {
		t.Fatalf("stale cursor status=%d body=%s", staleCursor.Code, staleCursor.Body.String())
	}
}

func TestWorkflowReadResponseWriterHonorsCancellationAndHidesInternalErrors(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	rec := httptest.NewRecorder()
	writeWorkflowReadJSON(rec, ctx, http.StatusOK, map[string]string{"secret": "must-not-write"})
	if rec.Body.Len() != 0 || rec.Header().Get("Content-Type") != "" {
		t.Fatalf("canceled writer wrote response: headers=%v body=%q", rec.Header(), rec.Body.String())
	}

	rec = httptest.NewRecorder()
	writeWorkflowReadError(rec, context.Background(), errors.New("sqlite private path"))
	if rec.Code != http.StatusServiceUnavailable || strings.Contains(rec.Body.String(), "sqlite private path") || !strings.Contains(rec.Body.String(), "workflow read unavailable") {
		t.Fatalf("internal error was not hidden: status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestRemoteWorkflowReadRequestCancellationWritesNothing(t *testing.T) {
	a, screen, _, _, _ := orchestrationFixture(t)
	h := (&remoteHost{app: a, token: "workflow-http-token"}).handler()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/workflows/snapshot?project=%2Ftmp&id=missing", nil).WithContext(ctx)
	req.Header.Set("Authorization", "Bearer workflow-http-token")
	done := make(chan struct{})
	go func() { h.ServeHTTP(rec, req); close(done) }()
	screen.WaitUntil(5*time.Second, func() bool {
		select {
		case <-done:
			return true
		default:
			return false
		}
	})
	if rec.Body.Len() != 0 || rec.Header().Get("Content-Type") != "" {
		t.Fatalf("canceled request wrote response: status=%d body=%q", rec.Code, rec.Body.String())
	}
}
