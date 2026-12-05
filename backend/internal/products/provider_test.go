package products

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestUnavailableProviderFailsClosed(t *testing.T) {
	provider := NewSerpAPI("", "it", "it")
	_, err := provider.Search(context.Background(), Query{Category: "headphones", Currency: "EUR"})
	if err == nil {
		t.Fatal("expected missing provider credentials to fail closed")
	}
}

func TestSerpAPIProviderNormalizesSuppliedFacts(t *testing.T) {
	provider := &SerpAPIProvider{
		APIKey:  "test-key",
		Country: "it",
		Locale:  "it",
		Client: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			body := `{"shopping_results":[
				{"product_id":"offer-1","title":"Live headphones","link":"https://example.com/p/1","source":"Retailer","merchant":"Retailer","thumbnail":"https://example.com/p/1.jpg","extracted_price":199.0,"rating":4.5,"reviews":42,"delivery":"In stock"},
				{"title":"Missing link","extracted_price":50.0}
			]}`
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader(body)),
				Request:    r,
			}, nil
		})},
	}
	found, err := provider.Search(context.Background(), Query{
		Category:      "headphones",
		Currency:      "EUR",
		MaxPriceCents: 25000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 {
		t.Fatalf("expected one valid product, got %d", len(found))
	}
	product := found[0]
	if product.PriceCents != 19900 || product.Currency != "EUR" ||
		product.ProductURL != "https://example.com/p/1" ||
		product.Source != "serpapi/google_shopping" {
		t.Fatalf("unexpected normalized product: %#v", product)
	}
}
