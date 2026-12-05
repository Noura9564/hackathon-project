package httpapi

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"ghostwallet/backend/internal/config"
	"ghostwallet/backend/internal/domain"
	"ghostwallet/backend/internal/llm"
	"ghostwallet/backend/internal/store"
)

func TestFilterForIntentEnforcesCategoryAndBudget(t *testing.T) {
	products := []domain.Product{
		{ID: "under", Category: "headphones", PriceCents: 15000},
		{ID: "over", Category: "headphones", PriceCents: 25000},
		{ID: "other", Category: "laptops", PriceCents: 12000},
	}
	result := filterForIntent(products, domain.Intent{Category: "headphones", MaxPriceCents: 20000})
	if len(result) != 1 || result[0].ID != "under" {
		t.Fatalf("unexpected filtered products: %#v", result)
	}
}

func TestFilterForIntentReturnsNoProductsWithoutCategory(t *testing.T) {
	products := []domain.Product{{ID: "one", Category: "headphones", PriceCents: 10000}}
	result := filterForIntent(products, domain.Intent{})
	if len(result) != 0 {
		t.Fatalf("expected no products without category, got %d", len(result))
	}
}

func TestPurchaseIntentRejectionEnforcesCategoryAndBudget(t *testing.T) {
	product := domain.Product{Category: "headphones", PriceCents: 25000}
	wrongCategory := domain.Intent{Category: "laptops", MaxPriceCents: 30000}
	if got := purchaseIntentRejection(product, wrongCategory); got == "" {
		t.Fatal("expected category mismatch to be rejected")
	}
	tooExpensive := domain.Intent{Category: "headphones", MaxPriceCents: 20000}
	if got := purchaseIntentRejection(product, tooExpensive); got == "" {
		t.Fatal("expected intent budget violation to be rejected")
	}
	withinBudget := domain.Intent{Category: "headphones", MaxPriceCents: 30000}
	if got := purchaseIntentRejection(product, withinBudget); got != "" {
		t.Fatalf("expected purchase to pass, got %q", got)
	}
}

func TestPurchaseIntentRejectionEnforcesStructuredRequirements(t *testing.T) {
	intent := domain.Intent{
		Category:      "laptop",
		MaxPriceCents: 120000,
		AIIntent:      []byte(`{"budget":{"max_total_amount_minor":120000},"hard_constraints":[{"attribute":"total_price_minor","operator":"less_than","value":120000},{"attribute":"ram_gb","operator":"greater_than_or_equal","value":32},{"attribute":"brand","operator":"in","value":["Lenovo","Dell"]},{"attribute":"features","operator":"contains_all","value":["wifi 6","backlit"]}],"excluded_brands":["Acme"]}`),
	}
	product := domain.Product{
		Category:   "laptop",
		Brand:      "Lenovo",
		PriceCents: 119999,
		Specs: map[string]string{
			"ram_gb":   "32",
			"features": "WiFi 6, backlit keyboard",
		},
	}
	if got := purchaseIntentRejection(product, intent); got != "" {
		t.Fatalf("expected product to satisfy structured requirements, got %q", got)
	}

	product.PriceCents = 120000
	if got := purchaseIntentRejection(product, intent); got == "" {
		t.Fatal("expected strict price constraint to reject the upper boundary")
	}
	product.PriceCents = 119999
	product.Specs["ram_gb"] = "16"
	if got := purchaseIntentRejection(product, intent); got == "" {
		t.Fatal("expected RAM constraint violation to be rejected")
	}
	product.Specs["ram_gb"] = "32"
	product.Brand = "Acme"
	if got := purchaseIntentRejection(product, intent); got == "" {
		t.Fatal("expected excluded brand to be rejected")
	}
	product.Brand = "Lenovo"
	product.Specs["ram_gb"] = "unknown"
	if got := purchaseIntentRejection(product, intent); got == "" {
		t.Fatal("expected unverifiable numeric constraint to fail closed")
	}
}

func TestFilterForIntentKeepsAlternativeBrandsForSoftPreference(t *testing.T) {
	products := []domain.Product{
		{ID: "bose", Category: "headphones", Brand: "Bose", PriceCents: 15000},
		{ID: "sony", Category: "headphones", Brand: "Sony", PriceCents: 18000},
	}
	result := filterForIntent(products, domain.Intent{Category: "headphones", Brand: "Sony"})
	if len(result) != 2 {
		t.Fatalf("brand preference should not remove alternative brands: %#v", result)
	}
}

func TestCreateIntentReturnsAIServiceFailureWithoutFallback(t *testing.T) {
	aiService := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":"LLM provider is not configured"}`))
	}))
	defer aiService.Close()

	db, err := store.Open(filepath.Join(t.TempDir(), "ai-failure.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	api := New(config.Config{FrontendURL: "http://localhost:4200", MaxBodyBytes: 1 << 20}, db, llm.New(aiService.URL))
	request := httptest.NewRequest(http.MethodPost, "/api/v1/intents", strings.NewReader(`{"message":"Find a laptop"}`))
	response := httptest.NewRecorder()
	api.Handler().ServeHTTP(response, request)

	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d; body = %s", response.Code, http.StatusServiceUnavailable, response.Body)
	}
	if !strings.Contains(response.Body.String(), "LLM provider is not configured") {
		t.Fatalf("expected the provider failure in response, got %s", response.Body)
	}
}
