package domain

import (
	"encoding/json"
	"time"
)

type Product struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Brand        string            `json:"brand"`
	Category     string            `json:"category"`
	Description  string            `json:"description"`
	PriceCents   int64             `json:"price_cents"`
	Currency     string            `json:"currency"`
	Merchant     string            `json:"merchant"`
	Availability string            `json:"availability"`
	Rating       float64           `json:"rating"`
	ReviewCount  int               `json:"review_count"`
	Tags         []string          `json:"tags"`
	Specs        map[string]string `json:"specs"`
	ProductURL   string            `json:"product_url,omitempty"`
	ImageURL     string            `json:"image_url,omitempty"`
	Source       string            `json:"source,omitempty"`
	FetchedAt    time.Time         `json:"fetched_at,omitempty"`
}

type Intent struct {
	ID               string          `json:"id"`
	OriginalMessage  string          `json:"original_message"`
	Category         string          `json:"category"`
	Keywords         []string        `json:"keywords"`
	Requirements     []string        `json:"requirements"`
	Brand            string          `json:"brand,omitempty"`
	MaxPriceCents    int64           `json:"max_price_cents,omitempty"`
	Currency         string          `json:"currency"`
	Status           string          `json:"status"`
	AssistantMessage string          `json:"assistant_message,omitempty"`
	AIIntent         json.RawMessage `json:"ai_intent,omitempty"`
	CreatedAt        time.Time       `json:"created_at"`
	UpdatedAt        time.Time       `json:"updated_at"`
}

type IntentMessage struct {
	ID        string    `json:"id"`
	IntentID  string    `json:"intent_id"`
	Role      string    `json:"role"`
	Content   string    `json:"content"`
	CreatedAt time.Time `json:"created_at"`
}

type Purchase struct {
	ID                    string    `json:"id"`
	IntentID              string    `json:"intent_id,omitempty"`
	ProductID             string    `json:"product_id"`
	ProductName           string    `json:"product_name,omitempty"`
	AmountCents           int64     `json:"amount_cents"`
	Currency              string    `json:"currency"`
	Status                string    `json:"status"`
	StripeCheckoutSession string    `json:"stripe_checkout_session,omitempty"`
	CheckoutURL           string    `json:"checkout_url,omitempty"`
	FeeCents              int64     `json:"fee_cents,omitempty"`
	FeeCurrency           string    `json:"fee_currency,omitempty"`
	CreatedAt             time.Time `json:"created_at"`
	UpdatedAt             time.Time `json:"updated_at"`
}

type PriceWatch struct {
	ID                string     `json:"id"`
	ProductID         string     `json:"product_id"`
	ProductName       string     `json:"product_name,omitempty"`
	CurrentPriceCents int64      `json:"current_price_cents,omitempty"`
	TargetPriceCents  int64      `json:"target_price_cents"`
	Currency          string     `json:"currency"`
	Action            string     `json:"action"`
	Status            string     `json:"status"`
	CreatedAt         time.Time  `json:"created_at"`
	TriggeredAt       *time.Time `json:"triggered_at,omitempty"`
}

type Notification struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	Kind      string    `json:"kind"`
	Read      bool      `json:"read"`
	CreatedAt time.Time `json:"created_at"`
}

type Policy struct {
	Currency                   string `json:"currency"`
	MaxPurchaseCents           int64  `json:"max_purchase_cents"`
	ApprovalRequiredAboveCents int64  `json:"approval_required_above_cents"`
	AutomaticPurchasesEnabled  bool   `json:"automatic_purchases_enabled"`
}

type Subscription struct {
	UserID               string    `json:"-"`
	PlanID               string    `json:"plan_id"`
	Status               string    `json:"status"`
	StripeCustomerID     string    `json:"-"`
	StripeSubscriptionID string    `json:"-"`
	CurrentPeriodStart   time.Time `json:"current_period_start,omitempty"`
	CurrentPeriodEnd     time.Time `json:"current_period_end,omitempty"`
	CancelAtPeriodEnd    bool      `json:"cancel_at_period_end"`
	UpdatedAt            time.Time `json:"updated_at,omitempty"`
}

type Usage struct {
	PeriodStart string `json:"period_start"`
	PeriodEnd   string `json:"period_end"`
	Used        int    `json:"used"`
	Limit       int    `json:"limit"`
}

type IntentProposal struct {
	Category      string   `json:"category"`
	Keywords      []string `json:"keywords"`
	Requirements  []string `json:"requirements"`
	Brand         string   `json:"brand"`
	MaxPriceCents int64    `json:"max_price_cents"`
	Currency      string   `json:"currency"`
}

type InterpretResponse struct {
	Engine           string          `json:"engine"`
	Status           string          `json:"status"`
	IntentProposal   IntentProposal  `json:"intent_proposal"`
	AIIntent         json.RawMessage `json:"ai_intent"`
	AssistantMessage string          `json:"assistant_message"`
}

type Recommendation struct {
	ProductID             string   `json:"product_id"`
	Score                 int      `json:"score"`
	Reason                string   `json:"reason"`
	Pros                  []string `json:"pros"`
	Cons                  []string `json:"cons"`
	Purchasable           bool     `json:"purchasable"`
	RequiresHumanApproval bool     `json:"requires_human_approval"`
	GuardrailViolations   []string `json:"guardrail_violations"`
}
