package billing

import "testing"

func TestPlanDefinitions(t *testing.T) {
	plans := Plans()
	if len(plans) != 3 {
		t.Fatalf("got %d plans, want 3", len(plans))
	}
	free, _ := Resolve("free")
	plus, _ := Resolve("plus")
	pro, _ := Resolve("pro")
	if free.PriceCents != 0 || plus.PriceCents != 799 || pro.PriceCents != 1499 {
		t.Fatal("unexpected monthly prices")
	}
	if free.Entitlements.PurchaseFeeCents != 299 || plus.Entitlements.PurchaseFeeCents != 0 || pro.Entitlements.PurchaseFeeCents != 0 {
		t.Fatal("unexpected purchase fee entitlements")
	}
	if plus.Entitlements.AIRequestsPerMonth != 150 || pro.Entitlements.AIRequestsPerMonth != 500 {
		t.Fatal("unexpected AI quotas")
	}
	if !pro.Entitlements.AdvancedAnalysis || pro.Entitlements.PriorityAI {
		t.Fatal("unexpected Pro-only entitlements")
	}
}
