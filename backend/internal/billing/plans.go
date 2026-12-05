package billing

type Entitlements struct {
	AIRequestsPerMonth          int
	ProductsPerComparison       int
	TrackedProducts             int
	UnlimitedTracked            bool
	AdvancedAlerts              bool
	PersonalizedRecommendations bool
	SmartAutomation             bool
	AutomaticPurchasing         bool
	CustomSpendingLimits        bool
	AdvancedAnalysis            bool
	PriorityAI                  bool
	AdvancedReports             bool
	PurchaseFeeCents            int64
}

type Plan struct {
	ID                  string         `json:"id"`
	Name                string         `json:"name"`
	Description         string         `json:"description"`
	PriceCents          int64          `json:"price_cents"`
	Currency            string         `json:"currency"`
	Interval            string         `json:"interval"`
	MostPopular         bool           `json:"most_popular,omitempty"`
	AIShoppingAssistant string         `json:"ai_shopping_assistant"`
	Features            map[string]any `json:"features"`
	Entitlements        Entitlements   `json:"entitlements"`
}

func Plans() []Plan {
	freeEntitlements := Entitlements{ProductsPerComparison: 3, TrackedProducts: 3, PurchaseFeeCents: 299}
	plusEntitlements := Entitlements{AIRequestsPerMonth: 150, ProductsPerComparison: 10, TrackedProducts: 20, AdvancedAlerts: true, PersonalizedRecommendations: true, SmartAutomation: true, CustomSpendingLimits: true}
	proEntitlements := Entitlements{AIRequestsPerMonth: 500, ProductsPerComparison: 10, TrackedProducts: -1, UnlimitedTracked: true, AdvancedAlerts: true, PersonalizedRecommendations: true, SmartAutomation: true, AutomaticPurchasing: true, CustomSpendingLimits: true, AdvancedAnalysis: true, AdvancedReports: true}

	return []Plan{
		{ID: "free", Name: "Free", Description: "For everyone.", PriceCents: 0, Currency: "USD", Interval: "month", AIShoppingAssistant: "Basic",
			Features:     map[string]any{"ai_requests_month": "No specified limit", "products_per_comparison": 3, "tracked_products": 3, "basic_price_alerts": true, "advanced_price_alerts": false, "personalized_recommendations": "Basic", "smart_shopping_automation": false, "automatic_purchasing_rules": false, "custom_spending_limits": "Basic", "advanced_product_analysis": false, "priority_ai_processing": false, "advanced_financial_reports": false, "ghostwalllet_fee_per_completed_purchase": 299},
			Entitlements: freeEntitlements},
		{ID: "plus", Name: "Plus", Description: "For regular shoppers.", PriceCents: 799, Currency: "USD", Interval: "month", MostPopular: true, AIShoppingAssistant: "Yes",
			Features:     map[string]any{"ai_requests_month": 150, "products_per_comparison": 10, "tracked_products": 20, "basic_price_alerts": true, "advanced_price_alerts": true, "personalized_recommendations": "Yes", "smart_shopping_automation": true, "automatic_purchasing_rules": false, "custom_spending_limits": "Existing Plus capabilities", "advanced_product_analysis": false, "priority_ai_processing": false, "advanced_financial_reports": false, "ghostwalllet_fee_per_completed_purchase": 0},
			Entitlements: plusEntitlements},
		{ID: "pro", Name: "Pro", Description: "For advanced shoppers.", PriceCents: 1499, Currency: "USD", Interval: "month", AIShoppingAssistant: "Yes",
			Features:     map[string]any{"ai_requests_month": 500, "products_per_comparison": 10, "tracked_products": "Unlimited", "basic_price_alerts": true, "advanced_price_alerts": true, "personalized_recommendations": "Yes", "smart_shopping_automation": true, "automatic_purchasing_rules": true, "custom_spending_limits": "Yes", "advanced_product_analysis": true, "priority_ai_processing": false, "advanced_financial_reports": true, "ghostwalllet_fee_per_completed_purchase": 0},
			Entitlements: proEntitlements},
	}
}

func Resolve(id string) (Plan, bool) {
	for _, plan := range Plans() {
		if plan.ID == id {
			return plan, true
		}
	}
	return Plan{}, false
}
