package llm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"ghostwallet/backend/internal/domain"
)

func TestFallbackInterpretExtractsCategoryAndBudget(t *testing.T) {
	result := fallbackInterpret(InterpretRequest{UserMessage: "Find over-ear headphones under €200 with Bluetooth"})
	if result.IntentProposal.Category != "headphones" {
		t.Fatalf("category = %q, want headphones", result.IntentProposal.Category)
	}
	if result.IntentProposal.MaxPriceCents != 20000 {
		t.Fatalf("max price = %d, want 20000 cents", result.IntentProposal.MaxPriceCents)
	}
	if len(result.IntentProposal.Requirements) == 0 || result.IntentProposal.Requirements[0] != "over-ear" {
		t.Fatalf("requirements = %#v, want over-ear", result.IntentProposal.Requirements)
	}
}

func TestFallbackInterpretRequestsClarificationWithoutCategory(t *testing.T) {
	result := fallbackInterpret(InterpretRequest{UserMessage: "Find something useful"})
	if result.Status != "needs_clarification" {
		t.Fatalf("status = %q, want needs_clarification", result.Status)
	}
}

func TestEvaluateRejectsProductIDsNotProvidedByBackend(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"engine":"test-model","recommendations":[{"product_id":"invented-id","score":100,"reason":"fake","pros":[],"cons":[]}],"best_match_product_id":"invented-id","assistant_message":"done"}`))
	}))
	defer server.Close()

	client := New(server.URL)
	products := []domain.Product{{ID: "catalog-id", Category: "headphones", PriceCents: 10000}}
	result, live := client.Evaluate(context.Background(), EvaluateRequest{Intent: domain.Intent{Category: "headphones"}, Products: products})
	if live {
		t.Fatal("expected invalid model ranking to use local fallback")
	}
	if len(result.Recommendations) != 1 || result.Recommendations[0].ProductID != "catalog-id" {
		t.Fatalf("unexpected fallback recommendations: %#v", result.Recommendations)
	}
}

func TestFallbackInterpretParsesThousandsAndDecimalSeparators(t *testing.T) {
	cases := []struct {
		message string
		want    int64
	}{
		{"Find a laptop under €1,000", 100000},
		{"Find a laptop under €1.000", 100000},
		{"Find a laptop under €200,50", 20050},
		{"Find a laptop under €1.000,50", 100050},
		{"Find a laptop under €1,000.50", 100050},
	}
	for _, test := range cases {
		result := fallbackInterpret(InterpretRequest{UserMessage: test.message})
		if result.IntentProposal.MaxPriceCents != test.want {
			t.Errorf("%q parsed as %d cents, want %d", test.message, result.IntentProposal.MaxPriceCents, test.want)
		}
	}
}
