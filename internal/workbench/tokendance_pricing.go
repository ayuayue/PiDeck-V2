//go:build !js && !android && !ios

package workbench

import (
	"context"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"example.com/pideck/internal/apptext"
)

// These prices are display metadata from TokenDance, in yuan. They must
// never be copied into pi's dollar-denominated model cost estimates.
type tokenDancePrice struct {
	free, partialFree bool
	saving            float64
	uniform           bool
}

type tokenDancePricePlan struct {
	Rate  string            `json:"rate"`
	Unit  string            `json:"unit"`
	Specs map[string]string `json:"specs"`
}

type tokenDancePriceItem struct {
	ID    string                `json:"id"`
	Mode  string                `json:"mode"`
	Plans []tokenDancePricePlan `json:"plans"`
	SKUs  []tokenDancePricePlan `json:"skus"`
}

type tokenDancePricing struct {
	Items     []tokenDancePriceItem `json:"items"`
	Reference []tokenDancePriceItem `json:"reference"`
}

func fetchTokenDancePrices(ctx context.Context, root string) (map[string]tokenDancePrice, error) {
	var result struct {
		Models []struct {
			Slug    string            `json:"slug"`
			Pricing tokenDancePricing `json:"pricing"`
		} `json:"models"`
	}
	if err := tokenDanceDo(ctx, http.MethodGet, root+"/portal/api/models/all", "", nil, &result); err != nil {
		return nil, err
	}
	prices := make(map[string]tokenDancePrice)
	for _, model := range result.Models {
		if price, ok := tokenDancePriceSummary(model.Pricing); ok && model.Slug != "" {
			prices[model.Slug] = price
		}
	}
	return prices, nil
}

// Compare only the protocol used by the built-in provider. A zero cache
// charge alone does not make input and output free; missing or invalid
// fees must not be interpreted as zero, either.
func tokenDancePriceSummary(pricing tokenDancePricing) (tokenDancePrice, bool) {
	var ratios []float64
	planCount := 0
	input, output, allZero, someZero, valid := false, false, true, false, true
	for _, item := range pricing.Items {
		if !strings.HasPrefix(item.ID, tokenDanceOpenAI+":") {
			continue
		}
		plans := item.Plans
		if item.Mode == "sku" {
			plans = item.SKUs
		}
		if len(plans) == 0 {
			valid = false
			continue
		}
		input = input || item.ID == tokenDanceOpenAI+":input_tokens"
		output = output || item.ID == tokenDanceOpenAI+":completion_tokens"
		var ref *tokenDancePriceItem
		if i := slices.IndexFunc(pricing.Reference, func(r tokenDancePriceItem) bool { return r.ID == item.ID && r.Mode == item.Mode }); i >= 0 {
			ref = &pricing.Reference[i]
		}
		for i, plan := range plans {
			planCount++
			rate, ok := tokenDanceTokenRate(plan)
			if !ok {
				valid = false
				continue
			}
			allZero = allZero && rate == 0
			someZero = someZero || rate == 0
			if ref == nil {
				continue
			}
			var reference tokenDancePricePlan
			if item.Mode == "sku" {
				for _, sku := range ref.SKUs {
					if tokenDanceSameSpecs(plan.Specs, sku.Specs) {
						reference = sku
						break
					}
				}
			} else if i < len(ref.Plans) {
				reference = ref.Plans[i]
			}
			if original, ok := tokenDanceTokenRate(reference); ok && original > 0 {
				ratios = append(ratios, rate/original)
			}
		}
	}
	if !valid || !input || !output {
		return tokenDancePrice{}, false
	}
	price := tokenDancePrice{free: allZero, partialFree: someZero && !allZero}
	if len(ratios) > 0 {
		lowest := slices.Min(ratios)
		if lowest < 1 && !math.IsInf(lowest, 0) && !math.IsNaN(lowest) {
			price.saving = (1 - lowest) * 100
			price.uniform = len(ratios) == planCount
			for _, ratio := range ratios {
				price.uniform = price.uniform && math.Abs(ratio-lowest) < 0.0001
			}
		}
	}
	return price, true
}

func tokenDanceSameSpecs(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if other, ok := b[k]; !ok || other != v {
			return false
		}
	}
	return true
}

// Normalize token units before comparing rates from different catalogs.
func tokenDanceTokenRate(plan tokenDancePricePlan) (float64, bool) {
	rate, err := strconv.ParseFloat(plan.Rate, 64)
	if err != nil || rate < 0 || math.IsNaN(rate) || math.IsInf(rate, 0) {
		return 0, false
	}
	switch plan.Unit {
	case "millionTokens":
	case "kTokens":
		rate *= 1000
	case "tokens":
		rate *= 1e6
	default:
		return 0, false
	}
	return rate, !math.IsInf(rate, 0)
}

func (price tokenDancePrice) label() string {
	if price.free {
		return apptext.T("免费")
	}
	if price.partialFree {
		return apptext.T("部分免费")
	}
	if price.saving > 0 {
		percent := strconv.FormatFloat(price.saving, 'f', 1, 64)
		percent = strings.TrimSuffix(percent, ".0")
		if price.uniform {
			return apptext.T("省 %s%%", percent)
		}
		return apptext.T("最高省 %s%%", percent)
	}
	return apptext.T("付费")
}
