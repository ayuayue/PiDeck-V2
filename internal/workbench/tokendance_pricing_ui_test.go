//go:build !js && !android && !ios

package workbench

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestTokenDancePriceBadgesRefreshAndFailWithoutBlocking(t *testing.T) {
	var requests atomic.Int32
	var offline atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if offline.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(`{"models":[{"slug":"free-chat","pricing":{"items":[{"id":"openai:chat-completions:input_tokens","plans":[{"rate":"0","unit":"millionTokens"}]},{"id":"openai:chat-completions:completion_tokens","plans":[{"rate":"0","unit":"millionTokens"}]}]}},{"slug":"discount-chat","pricing":{"items":[{"id":"openai:chat-completions:input_tokens","plans":[{"rate":"1","unit":"millionTokens"}]},{"id":"openai:chat-completions:completion_tokens","plans":[{"rate":"3","unit":"millionTokens"}]}],"reference":[{"id":"openai:chat-completions:input_tokens","plans":[{"rate":"2","unit":"millionTokens"}]},{"id":"openai:chat-completions:completion_tokens","plans":[{"rate":"6","unit":"millionTokens"}]}]}}]}`))
	}))
	defer srv.Close()
	old := tokenDanceRoot
	tokenDanceRoot = srv.URL
	defer func() { tokenDanceRoot = old }()
	var a *app
	var modelID *core.Signal[string]
	screen := nsgotest.Start(t, core.Func(func(cx *core.Scope) core.Node {
		a = &app{cx: cx}
		modelID = core.NewSignal(cx, "free-chat")
		return core.View{Style: core.Style{Gap: 8, Padding: core.All(16)}, Children: []core.Node{
			a.tokenDancePriceBadge(tokenDanceProvider, func() string { return "free-chat" }, "free-price", false),
			a.tokenDancePriceBadge(tokenDanceProvider, func() string { return "discount-chat" }, "discount-price", false),
			a.tokenDancePriceBadge(tokenDanceProvider, func() string { return "unknown" }, "unknown-price", false),
			a.tokenDancePriceBadge("another-provider", func() string { return "free-chat" }, "other-price", false),
			a.tokenDancePriceBadge(tokenDanceProvider, modelID.Get, "form-price", true),
		}}
	}), nsgotest.Size(700, 400))
	screen.WaitFor("id:free-price", 5*time.Second)
	screen.WaitFor("id:discount-price", 5*time.Second)
	if !screen.Exists("id:free-price >> text:免费") || !screen.Exists("id:discount-price >> text:省 50%") {
		t.Fatal("model badges did not display free and discount states")
	}
	if requests.Load() != 1 || screen.Exists("id:unknown-price") || screen.Exists("id:other-price") {
		t.Fatal("rows fetched individually or showed unverified pricing")
	}
	screen.Post(func() { modelID.Set("discount-chat"); a.loadTokenDancePrices() })
	screen.WaitFor("id:form-price >> text:省 50%", time.Second)
	if requests.Load() != 1 {
		t.Fatal("cached prices were fetched again")
	}
	screen.Post(func() { modelID.Set("unknown") })
	screen.WaitForGone("id:form-price", time.Second)
	screen.Post(func() { modelID.Set("free-chat") })
	screen.WaitFor("id:form-price >> text:免费", time.Second)
	if !strings.Contains(strings.Join(screen.Texts(), " "), "实际费用以平台计费为准") {
		t.Error("model form did not explain current platform billing")
	}
	screen.Screenshot("tokendance/model-prices")
	offline.Store(true)
	screen.Post(func() {
		a.tdPricing.next = time.Time{}
		a.loadTokenDancePrices()
	})
	screen.WaitForGone("id:free-price", 5*time.Second)
	if requests.Load() != 2 || screen.Exists("id:discount-price") {
		t.Fatal("failed refresh retained an unverified promotion")
	}
	screen.Post(func() { a.loadTokenDancePrices() })
	screen.Settle()
	if requests.Load() != 2 {
		t.Fatal("failed refresh immediately retried")
	}
}
