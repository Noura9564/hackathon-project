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
