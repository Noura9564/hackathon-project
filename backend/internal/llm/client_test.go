package llm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ghostwallet/backend/internal/domain"
)

func TestInterpretAcceptsStructuredIntentFromPythonService(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/interpret" {
			t.Fatalf("path = %q, want /api/v1/interpret", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"engine":"openai_compatible",
			"status":"ready_to_search",
			"intent_proposal":{"category":"laptop","keywords":["laptop"],"requirements":["ram_gb >= 32"],"brand":"","max_price_cents":100000,"currency":"EUR"},
			"ai_intent":{"category":"laptop","hard_constraints":[{"attribute":"ram_gb","operator":"greater_than_or_equal","value":32}]},
			"assistant_message":"I found your laptop criteria."
		}`))
	}))
	defer server.Close()

	client := New(server.URL)
	result, live, err := client.Interpret(context.Background(), InterpretRequest{UserMessage: "laptop"})
	if err != nil {
		t.Fatal(err)
	}
	if !live || result.IntentProposal.Category != "laptop" || !strings.Contains(string(result.AIIntent), "ram_gb") {
		t.Fatalf("unexpected interpretation result: %#v (live=%v)", result, live)
	}
}

func TestInterpretRejectsMalformedStatusAndMissingStructuredIntent(t *testing.T) {
	responses := []string{
		`{"status":"invented","intent_proposal":{"currency":"EUR"},"ai_intent":{},"assistant_message":"ok"}`,
		`{"status":"ready_to_search","intent_proposal":{"category":"laptop","currency":"EUR"},"assistant_message":"ok"}`,
	}
	for _, response := range responses {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(response))
		}))
		client := New(server.URL)
		if _, _, err := client.Interpret(context.Background(), InterpretRequest{}); err == nil {
			t.Fatalf("expected invalid response to fail: %s", response)
		}
		server.Close()
	}
}

func TestEvaluateRejectsProductIDsNotProvidedByBackend(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"engine":"openai_compatible",
			"recommendations":[{"product_id":"invented-id","score":100,"reason":"fake","pros":[],"cons":[],"purchasable":true}],
			"best_match_product_id":"invented-id",
			"assistant_message":"done",
			"final_status":"ready_for_checkout"
		}`))
	}))
	defer server.Close()

	client := New(server.URL)
	products := []domain.Product{{ID: "catalog-id", Category: "headphones", PriceCents: 10000}}
	_, _, err := client.Evaluate(context.Background(), EvaluateRequest{Intent: domain.Intent{Category: "headphones"}, Products: products})
	if err == nil || !strings.Contains(err.Error(), "unknown or duplicate") {
		t.Fatalf("expected invented product ID rejection, got %v", err)
	}
}

func TestEvaluateAcceptsAndReturnsFinalStageMetadata(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"engine":"openai_compatible",
			"recommendations":[{
				"product_id":"catalog-id","score":90,"reason":"Good fit","pros":["Within budget"],"cons":[],
				"purchasable":true,"requires_human_approval":false,"guardrail_violations":[]
			}],
			"best_match_product_id":"catalog-id",
			"assistant_message":"This is a suitable match.",
			"final_status":"ready_for_checkout",
			"rejected_products_report":[]
		}`))
	}))
	defer server.Close()

	product := domain.Product{ID: "catalog-id", Category: "headphones", PriceCents: 10000}
	result, live, err := New(server.URL).Evaluate(context.Background(), EvaluateRequest{
		Intent:   domain.Intent{Category: "headphones"},
		Products: []domain.Product{product},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !live || result.FinalStatus != "ready_for_checkout" || !result.Recommendations[0].Purchasable {
		t.Fatalf("unexpected evaluation response: %#v (live=%v)", result, live)
	}
}

func TestAIServiceFailureIsReturnedInsteadOfFallback(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":"LLM provider is unavailable or timed out."}`))
	}))
	defer server.Close()

	client := New(server.URL)
	_, _, err := client.Interpret(context.Background(), InterpretRequest{UserMessage: "Find a laptop"})
	if err == nil || !strings.Contains(err.Error(), "LLM provider is unavailable") {
		t.Fatalf("expected provider error, got %v", err)
	}
}

func TestMissingAIServiceURLIsExplicit(t *testing.T) {
	client := New("")
	if _, _, err := client.Interpret(context.Background(), InterpretRequest{}); err != ErrNotConfigured {
		t.Fatalf("error = %v, want ErrNotConfigured", err)
	}
}
