package httpapi

import (
	"testing"

	"ghostwallet/backend/internal/domain"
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
