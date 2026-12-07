//go:build !js && !android && !ios

package workbench

import (
	"context"
	"strings"
	"time"

	"example.com/pideck/internal/apptext"
	"example.com/pideck/internal/viewkit"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
)

type tokenDancePricingState struct {
	prices *core.Signal[map[string]tokenDancePrice]
	busy   bool
	next   time.Time
}

func (a *app) tokenDancePrices() *tokenDancePricingState {
	if a.tdPricing == nil {
		a.tdPricing = &tokenDancePricingState{prices: core.NewSignalFunc(a.cx, map[string]tokenDancePrice{}, nil)}
	}
	return a.tdPricing
}

// Reopening a model surface refreshes the current prices at most every
// five minutes. All rows share one request; price availability never
// blocks configuring or choosing a model.
func (a *app) loadTokenDancePrices() {
	state := a.tokenDancePrices()
	if state.busy || a.cx.Now().Before(state.next) {
		return
	}
	state.busy = true
	root := tokenDanceRoot
	lifetime := a.lifetime
	if lifetime == nil {
		lifetime = context.Background()
	}
	go func() {
		ctx, cancel := context.WithTimeout(lifetime, 8*time.Second)
		defer cancel()
		prices, err := fetchTokenDancePrices(ctx, root)
		a.cx.Post(func() {
			state.busy = false
			interval := 5 * time.Minute
			if err != nil {
				// Do not keep claiming a discount after a failed refresh.
				prices = nil
				interval = time.Minute
			}
			state.next = a.cx.Now().Add(interval)
			state.prices.Set(prices)
		})
	}()
}

func (a *app) tokenDancePriceBadge(provider string, modelID func() string, id string, details bool) core.Node {
	if provider != tokenDanceProvider {
		return nil
	}
	return core.Func(func(cx *core.Scope) core.Node {
		state := a.tokenDancePrices()
		a.loadTokenDancePrices()
		return core.Dynamic(func(cx *core.Scope) core.Node {
			price, ok := state.prices.Get()[strings.TrimSpace(modelID())]
			if !ok {
				return nil
			}
			variant := ui.BadgeNeutral
			if price.free || price.partialFree || price.saving > 0 {
				variant = ui.BadgeSuccess
			}
			hint := apptext.T("按 TokenDance 当前费率与参考价显示；分项、阶梯或时段价格可能不同，实际费用以平台计费为准。")
			children := []core.Node{ui.Badge{Text: price.label(), Variant: variant, TestID: id}}
			if details {
				children = append(children, ui.Text(hint, viewkit.PanelCaptionSize, ui.Regular, ui.ColorsOf(cx).Muted))
			}
			return core.View{Tooltip: ui.Text(hint, viewkit.PanelCaptionSize, ui.Regular, ui.ColorsOf(cx).Text), Style: core.Style{Gap: 4, MinWidth: core.Pt(0)}, Children: children}
		})
	})
}
