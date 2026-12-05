package llm

import "testing"

func TestFallbackInterpretExtractsCategoryAndBudget(t *testing.T) {
	result := fallbackInterpret(InterpretRequest{UserMessage: "Find headphones under €200 with Bluetooth"})
	if result.IntentProposal.Category != "headphones" {
		t.Fatalf("category = %q, want headphones", result.IntentProposal.Category)
	}
	if result.IntentProposal.MaxPriceCents != 20000 {
		t.Fatalf("max price = %d, want 20000 cents", result.IntentProposal.MaxPriceCents)
	}
}
