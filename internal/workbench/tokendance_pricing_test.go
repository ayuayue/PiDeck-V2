//go:build !js && !android && !ios

package workbench

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
)

func tokenDanceTestPriceItem(fee string, rates ...string) tokenDancePriceItem {
	item := tokenDancePriceItem{ID: tokenDanceOpenAI + ":" + fee}
	for _, rate := range rates {
		item.Plans = append(item.Plans, tokenDancePricePlan{Rate: rate, Unit: "millionTokens"})
	}
	return item
}

func TestTokenDancePricingSummary(t *testing.T) {
	input := func(rates ...string) tokenDancePriceItem { return tokenDanceTestPriceItem("input_tokens", rates...) }
	output := func(rates ...string) tokenDancePriceItem {
		return tokenDanceTestPriceItem("completion_tokens", rates...)
	}
	cached := func(rate string) tokenDancePriceItem { return tokenDanceTestPriceItem("cached_tokens", rate) }
	tests := []struct {
		name      string
		items     []tokenDancePriceItem
		reference []tokenDancePriceItem
		label     string
	}{
		{name: "unknown"},
		{name: "input-only", items: []tokenDancePriceItem{input("0")}},
		{name: "missing-rate", items: []tokenDancePriceItem{input(""), output("0")}},
		{name: "negative-rate", items: []tokenDancePriceItem{input("-1"), output("0")}},
		{name: "nonfinite-rate", items: []tokenDancePriceItem{input("NaN"), output("0")}},
		{name: "infinite-rate", items: []tokenDancePriceItem{input("+Inf"), output("0")}},
		{name: "paid-without-reference", items: []tokenDancePriceItem{input("1"), output("4")}, label: "付费"},
		{name: "free-without-reference", items: []tokenDancePriceItem{input("0"), output("0"), cached("0")}, label: "免费"},
		{name: "cache-only-free", items: []tokenDancePriceItem{input("1"), output("4"), cached("0")}, label: "部分免费"},
		{name: "input-only-free", items: []tokenDancePriceItem{input("0"), output("4")}, label: "部分免费"},
		{name: "free-tier-only", items: []tokenDancePriceItem{input("0", "1"), output("0", "4")}, label: "部分免费"},
		{name: "discount", items: []tokenDancePriceItem{input("1.5"), output("6"), cached("0.03")}, reference: []tokenDancePriceItem{input("2"), output("8"), cached("0.04")}, label: "省 25%"},
		{name: "different-discounts", items: []tokenDancePriceItem{input("1"), output("6")}, reference: []tokenDancePriceItem{input("4"), output("8")}, label: "最高省 75%"},
		{name: "partial-reference", items: []tokenDancePriceItem{input("1"), output("4")}, reference: []tokenDancePriceItem{input("2")}, label: "最高省 50%"},
		{name: "zero-reference", items: []tokenDancePriceItem{input("1"), output("4")}, reference: []tokenDancePriceItem{input("0"), output("0")}, label: "付费"},
		{name: "no-discount", items: []tokenDancePriceItem{input("1"), output("4")}, reference: []tokenDancePriceItem{input("1"), output("4")}, label: "付费"},
		{name: "price-increase", items: []tokenDancePriceItem{input("2"), output("8")}, reference: []tokenDancePriceItem{input("1"), output("4")}, label: "付费"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			price, ok := tokenDancePriceSummary(tokenDancePricing{Items: tt.items, Reference: tt.reference})
			if ok != (tt.label != "") {
				t.Fatalf("summary availability = %v, want label %q", ok, tt.label)
			}
			if ok && price.label() != tt.label {
				t.Errorf("summary = %q, want %q", price.label(), tt.label)
			}
		})
	}
}

func TestTokenDancePricingProtocolUnitsAndSKUs(t *testing.T) {
	input := tokenDanceTestPriceItem("input_tokens", "0.001")
	input.Plans[0].Unit = "kTokens"
	output := tokenDanceTestPriceItem("completion_tokens", "0.000002")
	output.Plans[0].Unit = "tokens"
	otherProtocol := tokenDanceTestPriceItem("cache_creation_input_tokens", "0")
	otherProtocol.ID = "anthropic:messages:cache_creation_input_tokens"
	pricing := tokenDancePricing{
		Items:     []tokenDancePriceItem{input, output, otherProtocol},
		Reference: []tokenDancePriceItem{tokenDanceTestPriceItem("input_tokens", "2"), tokenDanceTestPriceItem("completion_tokens", "4")},
	}
	price, ok := tokenDancePriceSummary(pricing)
	if !ok || price.label() != "省 50%" || price.partialFree {
		t.Fatalf("token units or other protocol skewed discount: %+v, %v", price, ok)
	}
	pricing.Items[0].Plans[0].Unit = "counts"
	if _, ok := tokenDancePriceSummary(pricing); ok {
		t.Error("unsupported unit was interpreted as a token rate")
	}
	pricing.Items[0] = tokenDanceTestPriceItem("input_tokens")
	if _, ok := tokenDancePriceSummary(pricing); ok {
		t.Error("empty pricing plans were interpreted as free")
	}
	input.Mode = "sku"
	input.Plans = nil
	input.SKUs = []tokenDancePricePlan{
		{Rate: "1", Unit: "millionTokens", Specs: map[string]string{"context": "short"}},
		{Rate: "2", Unit: "millionTokens", Specs: map[string]string{"context": "long"}},
	}
	ref := input
	ref.SKUs = []tokenDancePricePlan{
		{Rate: "4", Unit: "millionTokens", Specs: map[string]string{"context": "long"}},
		{Rate: "2", Unit: "millionTokens", Specs: map[string]string{"context": "short"}},
	}
	pricing.Items[0] = input
	pricing.Reference[0] = ref
	price, ok = tokenDancePriceSummary(pricing)
	if !ok || math.Abs(price.saving-50) > 0.0001 || !price.uniform {
		t.Fatalf("SKU prices were not paired by specs: %+v, %v", price, ok)
	}
}

func TestTokenDancePricingPublicCatalog(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/portal/api/models/all" || r.Header.Get("Authorization") != "" {
			t.Errorf("public pricing request = %s, authorization present: %v", r.URL.Path, r.Header.Get("Authorization") != "")
		}
		_, _ = w.Write([]byte(`{"models":[{"id":"internal-record-id","slug":"free-chat","pricing":{"items":[{"id":"openai:chat-completions:input_tokens","plans":[{"rate":"0","unit":"millionTokens"}]},{"id":"openai:chat-completions:completion_tokens","plans":[{"rate":"0","unit":"millionTokens"}]}]}},{"slug":"unknown","pricing":{}},{"slug":"image-only","pricing":{"items":[{"id":"openai:images:counts","plans":[{"rate":"0","unit":"images"}]}]}}]}`))
	}))
	defer srv.Close()
	prices, err := fetchTokenDancePrices(context.Background(), srv.URL)
	if err != nil || len(prices) != 1 || !prices["free-chat"].free {
		t.Fatalf("prices = %+v, %v", prices, err)
	}
	if _, ok := prices["internal-record-id"]; ok {
		t.Error("internal record ID was used instead of model slug")
	}
}
