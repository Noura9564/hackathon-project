package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"ghostwallet/backend/internal/billing"
	"ghostwallet/backend/internal/config"
	"ghostwallet/backend/internal/domain"
	"ghostwallet/backend/internal/llm"
	"ghostwallet/backend/internal/payments"
	"ghostwallet/backend/internal/products"
	"ghostwallet/backend/internal/store"
)

type Server struct {
	cfg      config.Config
	db       *store.Store
	ai       *llm.Client
	provider products.Provider
	mux      *http.ServeMux
}

func New(cfg config.Config, db *store.Store, ai *llm.Client) *Server {
	var provider products.Provider = products.NewSerpAPI(cfg.SerpAPIKey, cfg.ProductCountry, cfg.ProductLocale)
	s := &Server{cfg: cfg, db: db, ai: ai, provider: provider, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) Handler() http.Handler {
	return s.recoverMiddleware(s.corsMiddleware(s.requestLog(s.mux)))
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /api/v1/health", s.health)
	s.mux.HandleFunc("GET /api/v1/products", s.listProducts)
	s.mux.HandleFunc("GET /api/v1/products/{id}", s.getProduct)
	s.mux.HandleFunc("POST /api/v1/intents", s.createIntent)
	s.mux.HandleFunc("GET /api/v1/intents/{id}", s.getIntent)
	s.mux.HandleFunc("POST /api/v1/intents/{id}/messages", s.refineIntent)
	s.mux.HandleFunc("GET /api/v1/intents/{id}/products", s.getIntentProducts)
	s.mux.HandleFunc("POST /api/v1/purchases", s.createPurchase)
	s.mux.HandleFunc("GET /api/v1/purchases", s.listPurchases)
	s.mux.HandleFunc("POST /api/v1/purchases/{id}/approve", s.approvePurchase)
	s.mux.HandleFunc("GET /api/v1/price-watches", s.listPriceWatches)
	s.mux.HandleFunc("POST /api/v1/price-watches", s.createPriceWatch)
	s.mux.HandleFunc("POST /api/v1/price-watches/{id}/check", s.checkPriceWatch)
	s.mux.HandleFunc("DELETE /api/v1/price-watches/{id}", s.deletePriceWatch)
	s.mux.HandleFunc("GET /api/v1/notifications", s.listNotifications)
	s.mux.HandleFunc("POST /api/v1/notifications/{id}/read", s.markNotificationRead)
	s.mux.HandleFunc("GET /api/v1/policies", s.getPolicy)
	s.mux.HandleFunc("GET /api/v1/billing/plans", s.billingPlans)
	s.mux.HandleFunc("GET /api/v1/billing/subscription", s.billingSubscription)
	s.mux.HandleFunc("GET /api/v1/billing/usage", s.billingUsage)
	s.mux.HandleFunc("POST /api/v1/billing/checkout", s.billingCheckout)
	s.mux.HandleFunc("POST /api/v1/billing/portal", s.billingPortal)
	s.mux.HandleFunc("POST /api/v1/stripe/webhook", s.stripeWebhook)
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "service": "ghostwalllet-api", "timestamp": time.Now().UTC()})
}

func (s *Server) listProducts(w http.ResponseWriter, r *http.Request) {
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	category := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("category")))
	maxPrice := parseInt64(r.URL.Query().Get("max_price_cents"))
	query := products.Query{
		Category:      category,
		Keywords:      strings.Fields(q),
		MaxPriceCents: maxPrice,
		Currency:      "EUR",
	}
	out, err := s.searchProducts(r.Context(), query)
	if err != nil {
		writeError(w, 503, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"products": out, "count": len(out), "catalog": s.provider.Name(), "source": s.provider.Name()})
}

func (s *Server) getProduct(w http.ResponseWriter, r *http.Request) {
	p, err := s.db.GetProduct(r.PathValue("id"))
	if store.IsNotFound(err) {
		writeError(w, 404, "product not found")
		return
	}
	if err != nil {
		writeError(w, 500, "could not load product")
		return
	}
	writeJSON(w, 200, p)
}

func (s *Server) searchProducts(ctx context.Context, query products.Query) ([]domain.Product, error) {
	found, err := s.provider.Search(ctx, query)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Product, 0, len(found))
	for _, product := range found {
		if product.Source == "" || product.ProductURL == "" || product.PriceCents <= 0 || product.Currency == "" {
			continue
		}
		if err := s.db.UpsertProduct(product); err != nil {
			log.Printf("cache live product %s: %v", product.ID, err)
			continue
		}
		out = append(out, product)
	}
	return out, nil
}

type intentInput struct {
	Message string `json:"message"`
}

func (s *Server) createIntent(w http.ResponseWriter, r *http.Request) {
	var input intentInput
	if !decodeJSON(w, r, &input, s.cfg.MaxBodyBytes) {
		return
	}
	input.Message = strings.TrimSpace(input.Message)
	if input.Message == "" {
		writeError(w, 400, "message is required")
		return
	}
	if len(input.Message) > 8000 {
		writeError(w, 400, "message must be at most 8000 characters")
		return
	}
	now := time.Now().UTC()
	id := newID("int")
	aiResp, aiLive, err := s.ai.Interpret(r.Context(), llm.InterpretRequest{ContractVersion: "1.0", Operation: "interpret_request", RequestID: id, Locale: "en", UserMessage: input.Message, Conversation: []llm.ConversationMessage{}, SupportedCapabilities: []string{"product_search"}})
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "AI interpretation is unavailable: "+err.Error())
		return
	}
	if err := s.consumeAIOperation(r, "anonymous", "interpret", id); err != nil {
		if limit, ok := err.(*limitError); ok {
			writeLimitError(w, limit)
			return
		}
		writeError(w, 500, "could not record AI usage")
		return
	}
	proposal := aiResp.IntentProposal
	if proposal.Currency == "" {
		proposal.Currency = "EUR"
	}
	intent := domain.Intent{ID: id, OriginalMessage: input.Message, Category: proposal.Category, Keywords: proposal.Keywords, Requirements: proposal.Requirements, Brand: proposal.Brand, MaxPriceCents: proposal.MaxPriceCents, Currency: proposal.Currency, Status: aiResp.Status, AssistantMessage: aiResp.AssistantMessage, AIIntent: aiResp.AIIntent, CreatedAt: now, UpdatedAt: now}
	if intent.Status == "" {
		intent.Status = "ready_to_search"
	}
	if intent.AssistantMessage == "" {
		intent.AssistantMessage = "I interpreted your request and searched live product sources."
	}
	if err := s.db.SaveIntent(intent); err != nil {
		writeError(w, 500, "could not save intent")
		return
	}
	if err := s.db.AddIntentMessage(domain.IntentMessage{ID: newID("msg"), IntentID: id, Role: "user", Content: input.Message, CreatedAt: now}); err != nil {
		writeError(w, 500, "could not save the shopping conversation")
		return
	}
	if err := s.db.AddIntentMessage(domain.IntentMessage{ID: newID("msg"), IntentID: id, Role: "assistant", Content: intent.AssistantMessage, CreatedAt: now.Add(time.Nanosecond)}); err != nil {
		writeError(w, 500, "could not save the shopping conversation")
		return
	}
	filtered := []domain.Product{}
	if intent.Status == "ready_to_search" {
		var searchErr error
		filtered, searchErr = s.searchProducts(r.Context(), productsQuery(intent))
		if searchErr != nil {
			writeError(w, 503, "Live product search is unavailable: "+searchErr.Error())
			return
		}
	}
	recommendations := []domain.Recommendation{}
	rankingSource := "not_run"
	recommendationMessage := ""
	evaluationStatus := ""
	rejectedProducts := []llm.RejectedProduct{}
	if intent.Status == "ready_to_search" && len(filtered) > 0 {
		evaluated, rankingLive, evaluateErr := s.ai.Evaluate(r.Context(), llm.EvaluateRequest{ContractVersion: "1.0", Operation: "evaluate_products", RequestID: id, Intent: intent, Products: filtered, Policy: spendingPolicy()})
		if evaluateErr != nil {
			writeError(w, http.StatusServiceUnavailable, "AI product evaluation is unavailable: "+evaluateErr.Error())
			return
		}
		if err := s.consumeAIOperation(r, "anonymous", "evaluate", id+":evaluate"); err != nil {
			if limit, ok := err.(*limitError); ok {
				writeLimitError(w, limit)
				return
			}
		}
		recommendations = evaluated.Recommendations
		rankingSource = sourceLabel(rankingLive, evaluated.Engine)
		recommendationMessage = evaluated.AssistantMessage
		evaluationStatus = evaluated.FinalStatus
		rejectedProducts = evaluated.RejectedProductsReport
	}
	filtered = limitComparisonProducts(filtered)
	writeJSON(w, 201, map[string]any{"intent": intent, "products": decorateProducts(filtered, recommendations), "assistant_message": intent.AssistantMessage, "recommendation_message": recommendationMessage, "evaluation_status": evaluationStatus, "rejected_products_report": rejectedProducts, "ai_source": sourceLabel(aiLive, aiResp.Engine), "ranking_source": rankingSource})
}

func (s *Server) getIntent(w http.ResponseWriter, r *http.Request) {
	v, err := s.db.GetIntent(r.PathValue("id"))
	if store.IsNotFound(err) {
		writeError(w, 404, "intent not found")
		return
	}
	if err != nil {
		writeError(w, 500, "could not load intent")
		return
	}
	messages, err := s.db.GetIntentMessages(v.ID)
	if err != nil {
		writeError(w, 500, "could not load the shopping conversation")
		return
	}
	writeJSON(w, 200, map[string]any{"intent": v, "messages": messages})
}

func (s *Server) refineIntent(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	current, err := s.db.GetIntent(id)
	if store.IsNotFound(err) {
		writeError(w, 404, "intent not found")
		return
	}
	if err != nil {
		writeError(w, 500, "could not load intent")
		return
	}
	var input intentInput
	if !decodeJSON(w, r, &input, s.cfg.MaxBodyBytes) {
		return
	}
	input.Message = strings.TrimSpace(input.Message)
	if input.Message == "" {
		writeError(w, 400, "message is required")
		return
	}
	if len(input.Message) > 8000 {
		writeError(w, 400, "message must be at most 8000 characters")
		return
	}
	prior, err := s.db.GetIntentMessages(id)
	if err != nil {
		writeError(w, 500, "could not load the shopping conversation")
		return
	}
	conversation := make([]llm.ConversationMessage, 0, len(prior))
	for _, m := range prior {
		conversation = append(conversation, llm.ConversationMessage{Role: m.Role, Content: m.Content})
	}
	aiResp, aiLive, err := s.ai.Interpret(r.Context(), llm.InterpretRequest{ContractVersion: "1.0", Operation: "interpret_request", RequestID: id, Locale: "en", UserMessage: input.Message, Conversation: conversation, CurrentIntent: &current, SupportedCapabilities: []string{"product_search"}})
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "AI interpretation is unavailable: "+err.Error())
		return
	}
	if err := s.consumeAIOperation(r, "anonymous", "interpret", id+":"+input.Message); err != nil {
		if limit, ok := err.(*limitError); ok {
			writeLimitError(w, limit)
			return
		}
		writeError(w, 500, "could not record AI usage")
		return
	}
	p := aiResp.IntentProposal
	if p.Currency == "" {
		p.Currency = current.Currency
	}
	current.Category = p.Category
	current.Keywords = p.Keywords
	current.Requirements = p.Requirements
	current.Brand = p.Brand
	current.MaxPriceCents = p.MaxPriceCents
	current.Currency = p.Currency
	current.Status = aiResp.Status
	current.UpdatedAt = time.Now().UTC()
	current.AssistantMessage = aiResp.AssistantMessage
	current.AIIntent = aiResp.AIIntent
	if current.AssistantMessage == "" {
		current.AssistantMessage = "I updated your shopping criteria and refreshed the matches."
	}
	if err := s.db.SaveIntent(current); err != nil {
		writeError(w, 500, "could not update intent")
		return
	}
	now := time.Now().UTC()
	if err := s.db.AddIntentMessage(domain.IntentMessage{ID: newID("msg"), IntentID: id, Role: "user", Content: input.Message, CreatedAt: now}); err != nil {
		writeError(w, 500, "could not save the shopping conversation")
		return
	}
	if err := s.db.AddIntentMessage(domain.IntentMessage{ID: newID("msg"), IntentID: id, Role: "assistant", Content: current.AssistantMessage, CreatedAt: now.Add(time.Nanosecond)}); err != nil {
		writeError(w, 500, "could not save the shopping conversation")
		return
	}
	filtered := []domain.Product{}
	if current.Status == "ready_to_search" {
		filtered, err = s.searchProducts(r.Context(), productsQuery(current))
		if err != nil {
			writeError(w, 503, "Live product search is unavailable: "+err.Error())
			return
		}
	}
	recommendations := []domain.Recommendation{}
	rankingSource := "not_run"
	recommendationMessage := ""
	evaluationStatus := ""
	rejectedProducts := []llm.RejectedProduct{}
	if len(filtered) > 0 {
		evaluated, rankingLive, evaluateErr := s.ai.Evaluate(r.Context(), llm.EvaluateRequest{ContractVersion: "1.0", Operation: "evaluate_products", RequestID: id, Intent: current, Products: filtered, Policy: spendingPolicy()})
		if evaluateErr != nil {
			writeError(w, http.StatusServiceUnavailable, "AI product evaluation is unavailable: "+evaluateErr.Error())
			return
		}
		if err := s.consumeAIOperation(r, "anonymous", "evaluate", id+":evaluate:"+input.Message); err != nil {
			if limit, ok := err.(*limitError); ok {
				writeLimitError(w, limit)
				return
			}
		}
		recommendations = evaluated.Recommendations
		rankingSource = sourceLabel(rankingLive, evaluated.Engine)
		recommendationMessage = evaluated.AssistantMessage
		evaluationStatus = evaluated.FinalStatus
		rejectedProducts = evaluated.RejectedProductsReport
	}
	filtered = limitComparisonProducts(filtered)
	writeJSON(w, 200, map[string]any{"intent": current, "products": decorateProducts(filtered, recommendations), "assistant_message": current.AssistantMessage, "recommendation_message": recommendationMessage, "evaluation_status": evaluationStatus, "rejected_products_report": rejectedProducts, "ai_source": sourceLabel(aiLive, aiResp.Engine), "ranking_source": rankingSource})
}

func (s *Server) getIntentProducts(w http.ResponseWriter, r *http.Request) {
	intent, err := s.db.GetIntent(r.PathValue("id"))
	if store.IsNotFound(err) {
		writeError(w, 404, "intent not found")
		return
	}
	if err != nil {
		writeError(w, 500, "could not load intent")
		return
	}
	products := []domain.Product{}
	if intent.Status == "ready_to_search" {
		products, err = s.searchProducts(r.Context(), productsQuery(intent))
		if err != nil {
			writeError(w, 503, "Live product search is unavailable: "+err.Error())
			return
		}
	}
	ranked := llm.EvaluateResponse{
		Recommendations:        []domain.Recommendation{},
		RejectedProductsReport: []llm.RejectedProduct{},
		FinalStatus:            "not_run",
	}
	if len(products) > 0 {
		var evalErr error
		ranked, _, evalErr = s.ai.Evaluate(r.Context(), llm.EvaluateRequest{ContractVersion: "1.0", Operation: "evaluate_products", RequestID: intent.ID, Intent: intent, Products: products, Policy: spendingPolicy()})
		if evalErr != nil {
			writeError(w, http.StatusServiceUnavailable, "AI product evaluation is unavailable: "+evalErr.Error())
			return
		}
	}
	if err := s.consumeAIOperation(r, "anonymous", "evaluate", intent.ID+":get-products"); err != nil {
		if limit, ok := err.(*limitError); ok {
			writeLimitError(w, limit)
			return
		}
	}
	products = limitComparisonProducts(products)
	recommendationMessage := ranked.AssistantMessage
	if recommendationMessage == "" {
		recommendationMessage = intent.AssistantMessage
	}
	writeJSON(w, 200, map[string]any{"products": decorateProducts(products, ranked.Recommendations), "recommendation_message": recommendationMessage, "evaluation_status": ranked.FinalStatus, "rejected_products_report": ranked.RejectedProductsReport})
}

type decoratedProduct struct {
	domain.Product
	MatchScore            int      `json:"match_score"`
	MatchReason           string   `json:"match_reason"`
	Pros                  []string `json:"pros"`
	Cons                  []string `json:"cons"`
	EvaluationChecked     bool     `json:"evaluation_checked"`
	Purchasable           bool     `json:"purchasable"`
	RequiresHumanApproval bool     `json:"requires_human_approval"`
	GuardrailViolations   []string `json:"guardrail_violations"`
}

func decorateProducts(products []domain.Product, recs []domain.Recommendation) []decoratedProduct {
	byID := map[string]domain.Recommendation{}
	for _, r := range recs {
		byID[r.ProductID] = r
	}
	out := make([]decoratedProduct, 0, len(products))
	for _, p := range products {
		r, checked := byID[p.ID]
		out = append(out, decoratedProduct{
			Product: p, MatchScore: r.Score, MatchReason: r.Reason, Pros: r.Pros, Cons: r.Cons,
			EvaluationChecked: checked, Purchasable: r.Purchasable,
			RequiresHumanApproval: r.RequiresHumanApproval, GuardrailViolations: r.GuardrailViolations,
		})
	}
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j].MatchScore > out[i].MatchScore {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

func limitComparisonProducts(products []domain.Product) []domain.Product {
	limit := billing.Plans()[0].Entitlements.ProductsPerComparison
	if len(products) > limit {
		return products[:limit]
	}
	return products
}

func monthPeriod(now time.Time) string {
	return now.UTC().Format("2006-01")
}

func effectivePaidSubscription(sub domain.Subscription, now time.Time) bool {
	if sub.Status == "active" || sub.Status == "trialing" {
		return true
	}
	return sub.Status == "canceled" && sub.CancelAtPeriodEnd && !sub.CurrentPeriodEnd.IsZero() && now.Before(sub.CurrentPeriodEnd)
}

func (s *Server) consumeAIOperation(r *http.Request, userID, operation, requestID string) error {
	now := time.Now().UTC()
	period := monthPeriod(now)
	plan, _ := billing.Resolve("free")
	sub, err := s.db.GetSubscription(userID)
	if err == nil {
		if paid, ok := billing.Resolve(sub.PlanID); ok && effectivePaidSubscription(sub, now) {
			plan = paid
		}
	}
	key := r.Header.Get("Idempotency-Key")
	if key == "" {
		key = requestID + ":" + operation
	}
	key = userID + ":" + period + ":" + key
	accepted, err := s.db.ConsumeAIUsage(userID, key, operation, period, now)
	if err != nil {
		return err
	}
	if !accepted {
		return nil
	}
	if plan.Entitlements.AIRequestsPerMonth <= 0 {
		return nil
	}
	used, err := s.db.CountAIUsage(userID, period)
	if err != nil {
		return err
	}
	if used > plan.Entitlements.AIRequestsPerMonth {
		return &limitError{Code: "AI_QUOTA_EXCEEDED", Used: used, Limit: plan.Entitlements.AIRequestsPerMonth, RequiredPlan: "plus"}
	}
	return nil
}

type limitError struct {
	Code         string
	Used         int
	Limit        int
	RequiredPlan string
}

func (e *limitError) Error() string {
	return e.Code
}

func writeLimitError(w http.ResponseWriter, limit *limitError) {
	writeJSON(w, http.StatusForbidden, map[string]any{
		"error":           "Plan limit reached.",
		"code":            limit.Code,
		"usage":           limit.Used,
		"limit":           limit.Limit,
		"required_plan":   limit.RequiredPlan,
		"upgrade_message": "Upgrade to continue using this feature.",
	})
}
func filterForIntent(products []domain.Product, intent domain.Intent) []domain.Product {
	if strings.TrimSpace(intent.Category) == "" {
		return []domain.Product{}
	}
	out := []domain.Product{}
	for _, p := range products {
		if intent.Category != "" && !strings.EqualFold(p.Category, intent.Category) {
			continue
		}
		if intent.MaxPriceCents > 0 && p.PriceCents > intent.MaxPriceCents {
			continue
		}
		out = append(out, p)
	}
	return out
}

func productsQuery(intent domain.Intent) products.Query {
	return products.Query{
		Category:      intent.Category,
		Keywords:      intent.Keywords,
		Requirements:  intent.Requirements,
		Brand:         intent.Brand,
		MaxPriceCents: intent.MaxPriceCents,
		Currency:      intent.Currency,
	}
}

func purchaseIntentRejection(product domain.Product, intent domain.Intent) string {
	if intent.Category == "" || !strings.EqualFold(intent.Category, product.Category) {
		return "This product does not match the selected shopping intent."
	}
	if intent.MaxPriceCents > 0 && product.PriceCents > intent.MaxPriceCents {
		return "This product exceeds the maximum price in your shopping intent."
	}
	if len(intent.AIIntent) == 0 {
		return ""
	}
	var details struct {
		Budget *struct {
			MaxTotalAmountMinor int64 `json:"max_total_amount_minor"`
		} `json:"budget"`
		HardConstraints []struct {
			Attribute string `json:"attribute"`
			Operator  string `json:"operator"`
			Value     any    `json:"value"`
		} `json:"hard_constraints"`
		ExcludedBrands []string `json:"excluded_brands"`
	}
	if err := json.Unmarshal(intent.AIIntent, &details); err != nil {
		return "The structured shopping requirements could not be verified."
	}
	if details.Budget != nil && details.Budget.MaxTotalAmountMinor > 0 && product.PriceCents > details.Budget.MaxTotalAmountMinor {
		return "This product exceeds the maximum price in your shopping intent."
	}
	for _, excluded := range details.ExcludedBrands {
		if strings.EqualFold(excluded, product.Brand) {
			return fmt.Sprintf("Brand %q is excluded by your shopping intent.", product.Brand)
		}
	}
	for _, constraint := range details.HardConstraints {
		if reason := intentConstraintRejection(product, constraint.Attribute, constraint.Operator, constraint.Value); reason != "" {
			return reason
		}
	}
	return ""
}

func intentConstraintRejection(product domain.Product, attribute, operator string, expected any) string {
	var actual any
	switch attribute {
	case "total_price_minor":
		actual = float64(product.PriceCents)
	case "brand":
		actual = product.Brand
	case "category":
		actual = product.Category
	default:
		value, ok := product.Specs[attribute]
		if !ok || strings.TrimSpace(value) == "" {
			return fmt.Sprintf("Could not verify required attribute %q.", attribute)
		}
		if number, err := strconv.ParseFloat(strings.TrimSpace(value), 64); err == nil {
			actual = number
		} else {
			actual = value
		}
	}

	failure := fmt.Sprintf("Product does not satisfy required constraint %q.", attribute)
	switch operator {
	case "greater_than_or_equal", "less_than_or_equal", "less_than":
		actualNumber, actualOK := numericValue(actual)
		expectedNumber, expectedOK := numericValue(expected)
		if !actualOK || !expectedOK {
			return fmt.Sprintf("Could not verify numeric constraint %q.", attribute)
		}
		switch operator {
		case "greater_than_or_equal":
			if actualNumber >= expectedNumber {
				return ""
			}
		case "less_than_or_equal":
			if actualNumber <= expectedNumber {
				return ""
			}
		case "less_than":
			if actualNumber < expectedNumber {
				return ""
			}
		}
		return failure
	case "equal":
		if actualString, ok := actual.(string); ok {
			if expectedString, expectedOK := expected.(string); expectedOK && strings.EqualFold(actualString, expectedString) {
				return ""
			}
		} else if actualNumber, actualOK := numericValue(actual); actualOK {
			if expectedNumber, expectedOK := numericValue(expected); expectedOK && actualNumber == expectedNumber {
				return ""
			}
		}
		return failure
	case "in":
		values, ok := expected.([]any)
		if !ok {
			return fmt.Sprintf("Could not verify allowed values for %q.", attribute)
		}
		for _, value := range values {
			if actualString, stringOK := actual.(string); stringOK {
				if expectedString, expectedOK := value.(string); expectedOK && strings.EqualFold(actualString, expectedString) {
					return ""
				}
			} else if actualNumber, actualOK := numericValue(actual); actualOK {
				if expectedNumber, expectedOK := numericValue(value); expectedOK && actualNumber == expectedNumber {
					return ""
				}
			}
		}
		return failure
	case "contains_all":
		actualString, ok := actual.(string)
		values, valuesOK := expected.([]any)
		if !ok || !valuesOK {
			return fmt.Sprintf("Could not verify required items for %q.", attribute)
		}
		for _, value := range values {
			required, requiredOK := value.(string)
			if !requiredOK || !strings.Contains(strings.ToLower(actualString), strings.ToLower(required)) {
				return failure
			}
		}
		return ""
	default:
		return fmt.Sprintf("Unsupported required constraint %q.", attribute)
	}
}

func numericValue(value any) (float64, bool) {
	switch number := value.(type) {
	case float64:
		return number, true
	case int:
		return float64(number), true
	case int64:
		return float64(number), true
	default:
		return 0, false
	}
}

func (s *Server) getPolicy(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, spendingPolicy())
}

func spendingPolicy() domain.Policy {
	return domain.Policy{Currency: "EUR", MaxPurchaseCents: 50000, ApprovalRequiredAboveCents: 20000, AutomaticPurchasesEnabled: false}
}

func (s *Server) billingPlans(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"plans": billing.Plans(), "currency": "USD"})
}

func billingAuthRequired(w http.ResponseWriter) {
	writeError(w, http.StatusUnauthorized, "Authentication is required to access billing subscriptions.")
}

func (s *Server) billingSubscription(w http.ResponseWriter, r *http.Request) {
	billingAuthRequired(w)
}

func (s *Server) billingUsage(w http.ResponseWriter, r *http.Request) {
	billingAuthRequired(w)
}

func (s *Server) billingCheckout(w http.ResponseWriter, r *http.Request) {
	billingAuthRequired(w)
}

func (s *Server) billingPortal(w http.ResponseWriter, r *http.Request) {
	billingAuthRequired(w)
}

type purchaseInput struct {
	ProductID string `json:"product_id"`
	IntentID  string `json:"intent_id"`
}

func (s *Server) createPurchase(w http.ResponseWriter, r *http.Request) {
	var input purchaseInput
	if !decodeJSON(w, r, &input, s.cfg.MaxBodyBytes) {
		return
	}
	if strings.TrimSpace(input.ProductID) == "" {
		writeError(w, 400, "product_id is required")
		return
	}
	product, err := s.db.GetProduct(input.ProductID)
	if store.IsNotFound(err) {
		writeError(w, 404, "product not found")
		return
	}
	if err != nil {
		writeError(w, 500, "could not load product")
		return
	}
	policy := spendingPolicy()
	if !strings.EqualFold(product.Currency, policy.Currency) {
		writeError(w, 403, "The spending policy supports EUR products only.")
		return
	}
	if product.Availability != "in_stock" && product.Availability != "limited" {
		writeError(w, 409, "This product is not currently available for purchase.")
		return
	}
	if input.IntentID != "" {
		intent, intentErr := s.db.GetIntent(input.IntentID)
		if store.IsNotFound(intentErr) {
			writeError(w, 404, "purchase intent not found")
			return
		}
		if intentErr != nil {
			writeError(w, 500, "could not validate purchase intent")
			return
		}
		if reason := purchaseIntentRejection(product, intent); reason != "" {
			writeError(w, 403, reason)
			return
		}
	}
	if product.PriceCents > policy.MaxPurchaseCents {
		writeError(w, 403, "This item exceeds the spending limit of €500.")
		return
	}
	now := time.Now().UTC()
	status := "pending_payment"
	if product.PriceCents > policy.ApprovalRequiredAboveCents {
		status = "awaiting_approval"
	}
	purchase := domain.Purchase{ID: newID("buy"), IntentID: input.IntentID, ProductID: product.ID, AmountCents: product.PriceCents, Currency: product.Currency, Status: status, CreatedAt: now, UpdatedAt: now}
	if status == "pending_payment" {
		if s.cfg.StripeSecretKey == "" {
			writeError(w, 503, "Stripe is not configured. Add a Stripe test secret key to backend/.env.")
			return
		}
		result, err := s.createStripeSession(r.Context(), purchase, product)
		if err != nil {
			log.Printf("Stripe checkout creation failed: %v", err)
			writeError(w, 502, "Could not create Stripe Checkout session. Check the Stripe test key and try again.")
			return
		}
		purchase.StripeCheckoutSession = result.SessionID
		purchase.CheckoutURL = result.URL
	}
	if err := s.db.CreatePurchase(purchase); err != nil {
		writeError(w, 500, "could not create purchase")
		return
	}
	if status == "awaiting_approval" {
		writeJSON(w, 202, map[string]any{"purchase": purchase, "message": "This purchase is above the automatic approval threshold. Review and approve it before checkout."})
		return
	}
	writeJSON(w, 201, map[string]any{"purchase": purchase, "checkout_url": purchase.CheckoutURL, "message": "Stripe Checkout is ready."})
}

func (s *Server) createStripeSession(ctx context.Context, purchase domain.Purchase, product domain.Product) (payments.CheckoutResult, error) {
	successURL := s.cfg.FrontendURL + "/?checkout=success&session_id={CHECKOUT_SESSION_ID}"
	cancelURL := s.cfg.FrontendURL + "/?checkout=cancelled"
	plan, _ := billing.Resolve("free")
	sub, err := s.db.GetSubscription("anonymous")
	if err == nil {
		if paid, ok := billing.Resolve(sub.PlanID); ok && effectivePaidSubscription(sub, time.Now().UTC()) {
			plan = paid
		}
	}
	purchase.FeeCents = plan.Entitlements.PurchaseFeeCents
	purchase.FeeCurrency = purchase.Currency
	return payments.CreateCheckout(ctx, s.cfg.StripeSecretKey, successURL, cancelURL, purchase, product, purchase.FeeCents)
}

func (s *Server) approvePurchase(w http.ResponseWriter, r *http.Request) {
	purchase, err := s.db.GetPurchase(r.PathValue("id"))
	if store.IsNotFound(err) {
		writeError(w, 404, "purchase not found")
		return
	}
	if err != nil {
		writeError(w, 500, "could not load purchase")
		return
	}
	if purchase.Status != "awaiting_approval" {
		writeError(w, 409, "purchase is not awaiting approval")
		return
	}
	if !strings.EqualFold(purchase.Currency, "EUR") || purchase.AmountCents > 50000 || purchase.AmountCents <= 20000 {
		writeError(w, 403, "This purchase no longer satisfies the approval policy.")
		return
	}
	if s.cfg.StripeSecretKey == "" {
		writeError(w, 503, "Stripe is not configured. Add a Stripe test secret key to backend/.env.")
		return
	}
	product, err := s.db.GetProduct(purchase.ProductID)
	if err != nil {
		writeError(w, 500, "could not load product")
		return
	}
	result, err := s.createStripeSession(r.Context(), purchase, product)
	if err != nil {
		log.Printf("Stripe checkout creation failed: %v", err)
		writeError(w, 502, "Could not create Stripe Checkout session.")
		return
	}
	purchase.Status = "pending_payment"
	purchase.StripeCheckoutSession = result.SessionID
	purchase.CheckoutURL = result.URL
	purchase.UpdatedAt = time.Now().UTC()
	if err := s.db.UpdatePurchase(purchase); err != nil {
		writeError(w, 500, "could not update purchase")
		return
	}
	writeJSON(w, 200, map[string]any{"purchase": purchase, "checkout_url": purchase.CheckoutURL})
}

func (s *Server) listPurchases(w http.ResponseWriter, r *http.Request) {
	items, err := s.db.ListPurchases()
	if err != nil {
		writeError(w, 500, "could not load purchases")
		return
	}
	writeJSON(w, 200, map[string]any{"purchases": items})
}

func (s *Server) listPriceWatches(w http.ResponseWriter, r *http.Request) {
	items, err := s.db.ListPriceWatches()
	if err != nil {
		writeError(w, 500, "could not load price watches")
		return
	}
	writeJSON(w, 200, map[string]any{"price_watches": items})
}

type watchInput struct {
	ProductID        string `json:"product_id"`
	TargetPriceCents int64  `json:"target_price_cents"`
	Action           string `json:"action"`
}

func (s *Server) createPriceWatch(w http.ResponseWriter, r *http.Request) {
	var input watchInput
	if !decodeJSON(w, r, &input, s.cfg.MaxBodyBytes) {
		return
	}
	if input.TargetPriceCents <= 0 {
		writeError(w, 400, "target_price_cents must be greater than zero")
		return
	}
	if input.Action == "" {
		input.Action = "notify"
	}
	if input.Action != "notify" {
		writeError(w, 400, "For this MVP, only notify actions are enabled. Automatic unattended purchases require a separately authorized off-session payment setup.")
		return
	}
	count, err := s.db.CountPriceWatches()
	if err != nil {
		writeError(w, 500, "could not check tracked product limit")
		return
	}
	freePlan, _ := billing.Resolve("free")
	if count >= freePlan.Entitlements.TrackedProducts {
		writeLimitError(w, &limitError{Code: "TRACKED_PRODUCT_LIMIT", Used: count, Limit: 3, RequiredPlan: "plus"})
		return
	}
	p, err := s.db.GetProduct(input.ProductID)
	if store.IsNotFound(err) {
		writeError(w, 404, "product not found")
		return
	}
	if err != nil {
		writeError(w, 500, "could not load product")
		return
	}
	watch := domain.PriceWatch{ID: newID("watch"), ProductID: p.ID, ProductName: p.Name, CurrentPriceCents: p.PriceCents, TargetPriceCents: input.TargetPriceCents, Currency: p.Currency, Action: "notify", Status: "active", CreatedAt: time.Now().UTC()}
	if err := s.db.CreatePriceWatch(watch); err != nil {
		writeError(w, 500, "could not create price watch")
		return
	}
	if p.PriceCents <= watch.TargetPriceCents {
		if err := s.triggerWatch(watch, p); err != nil {
			log.Printf("trigger price watch %s: %v", watch.ID, err)
		}
	}
	updated, err := s.db.GetPriceWatch(watch.ID)
	if err != nil {
		writeError(w, 500, "price watch was created but could not be reloaded")
		return
	}
	writeJSON(w, 201, map[string]any{"price_watch": updated, "message": "Price watch created. Live background polling is not enabled; use Check now to compare the latest provider result."})
}
func (s *Server) checkPriceWatch(w http.ResponseWriter, r *http.Request) {
	watch, err := s.db.GetPriceWatch(r.PathValue("id"))
	if store.IsNotFound(err) {
		writeError(w, 404, "price watch not found")
		return
	}
	if err != nil {
		writeError(w, 500, "could not load price watch")
		return
	}
	product, productErr := s.db.GetProduct(watch.ProductID)
	if productErr == nil {
		live, searchErr := s.searchProducts(r.Context(), productsQuery(domain.Intent{
			Category: product.Category,
			Keywords: []string{product.Name},
			Brand:    product.Brand,
			Currency: product.Currency,
		}))
		if searchErr == nil {
			for _, candidate := range live {
				if candidate.ProductURL == product.ProductURL {
					watch.CurrentPriceCents = candidate.PriceCents
					product = candidate
					break
				}
			}
		}
	}
	if watch.Status == "active" && watch.CurrentPriceCents <= watch.TargetPriceCents {
		product, productErr := s.db.GetProduct(watch.ProductID)
		if productErr != nil {
			writeError(w, 500, "could not load watched product")
			return
		}
		if err := s.triggerWatch(watch, product); err != nil {
			log.Printf("trigger price watch %s: %v", watch.ID, err)
			writeError(w, 500, "could not trigger price watch")
			return
		}
	}
	updated, err := s.db.GetPriceWatch(watch.ID)
	if err != nil {
		writeError(w, 500, "could not reload price watch")
		return
	}
	writeJSON(w, 200, map[string]any{"price_watch": updated, "triggered": updated.Status == "triggered"})
}
func (s *Server) triggerWatch(watch domain.PriceWatch, p domain.Product) error {
	now := time.Now().UTC()
	updated, err := s.db.TriggerPriceWatch(watch.ID, now)
	if err != nil || !updated {
		return err
	}
	return s.db.AddNotification(domain.Notification{ID: newID("note"), Title: "Your price target was reached", Body: p.Name + " is currently listed at " + formatMoney(p.PriceCents, p.Currency) + ", at or below your target of " + formatMoney(watch.TargetPriceCents, watch.Currency) + ".", Kind: "price_alert", CreatedAt: now})
}
func (s *Server) deletePriceWatch(w http.ResponseWriter, r *http.Request) {
	deleted, err := s.db.DeletePriceWatch(r.PathValue("id"))
	if err != nil {
		writeError(w, 500, "could not delete price watch")
		return
	}
	if !deleted {
		writeError(w, 404, "price watch not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
func (s *Server) listNotifications(w http.ResponseWriter, r *http.Request) {
	items, err := s.db.ListNotifications()
	if err != nil {
		writeError(w, 500, "could not load notifications")
		return
	}
	writeJSON(w, 200, map[string]any{"notifications": items})
}

func (s *Server) markNotificationRead(w http.ResponseWriter, r *http.Request) {
	updated, err := s.db.MarkNotificationRead(r.PathValue("id"))
	if err != nil {
		writeError(w, 500, "could not update notification")
		return
	}
	if !updated {
		writeError(w, 404, "notification not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) stripeWebhook(w http.ResponseWriter, r *http.Request) {
	if s.cfg.StripeWebhookSecret == "" {
		writeError(w, 503, "Stripe webhook secret is not configured")
		return
	}
	body, err := readLimited(r.Body, s.cfg.MaxBodyBytes)
	if err != nil {
		writeError(w, 400, "invalid webhook body")
		return
	}
	if err := payments.VerifyWebhook(body, r.Header.Get("Stripe-Signature"), s.cfg.StripeWebhookSecret, time.Now()); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	var event struct {
		ID   string `json:"id"`
		Type string `json:"type"`
		Data struct {
			Object struct {
				ID                 string            `json:"id"`
				Metadata           map[string]string `json:"metadata"`
				PaymentStatus      string            `json:"payment_status"`
				AmountTotal        int64             `json:"amount_total"`
				Currency           string            `json:"currency"`
				Customer           string            `json:"customer"`
				Subscription       string            `json:"subscription"`
				Status             string            `json:"status"`
				CancelAtPeriodEnd  bool              `json:"cancel_at_period_end"`
				CurrentPeriodStart int64             `json:"current_period_start"`
				CurrentPeriodEnd   int64             `json:"current_period_end"`
			} `json:"object"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &event); err != nil {
		writeError(w, 400, "invalid Stripe event")
		return
	}
	if event.ID != "" {
		seen, err := s.db.HasWebhookEvent(event.ID)
		if err != nil {
			writeError(w, 500, "could not check webhook event")
			return
		}
		if seen {
			writeJSON(w, 200, map[string]string{"received": "true", "duplicate": "true"})
			return
		}
	}
	if event.Type == "checkout.session.completed" || event.Type == "checkout.session.async_payment_succeeded" {
		purchaseID := event.Data.Object.Metadata["purchase_id"]
		if purchaseID != "" && event.Data.Object.PaymentStatus == "paid" {
			plan, _ := billing.Resolve("free")
			purchase, updated, updateErr := s.db.MarkPurchasePaid(purchaseID, event.Data.Object.ID, event.Data.Object.AmountTotal, event.Data.Object.Currency, plan.Entitlements.PurchaseFeeCents, time.Now().UTC())
			if updateErr != nil {
				log.Printf("mark purchase %s paid: %v", purchaseID, updateErr)
			} else if updated {
				if err := s.db.AddNotification(domain.Notification{ID: newID("note"), Title: "Payment confirmed", Body: "Your payment for " + purchase.ProductName + " was confirmed by Stripe.", Kind: "purchase_paid", CreatedAt: time.Now().UTC()}); err != nil {
					log.Printf("create payment notification for %s: %v", purchase.ID, err)
				}
			}
			userID := event.Data.Object.Metadata["user_id"]
			planID := event.Data.Object.Metadata["plan_id"]
			if userID != "" {
				if _, ok := billing.Resolve(planID); ok {
					sub := domain.Subscription{UserID: userID, PlanID: planID, Status: "active", StripeCustomerID: event.Data.Object.Customer, StripeSubscriptionID: event.Data.Object.Subscription, UpdatedAt: time.Now().UTC()}
					if err := s.db.UpsertSubscription(sub); err != nil {
						log.Printf("activate subscription checkout %s: %v", event.Data.Object.Subscription, err)
					}
				}
			}
		}
	}
	if strings.HasPrefix(event.Type, "customer.subscription.") {
		userID := event.Data.Object.Metadata["user_id"]
		planID := event.Data.Object.Metadata["plan_id"]
		if userID != "" {
			status := event.Data.Object.Status
			if event.Type == "customer.subscription.deleted" {
				status = "canceled"
			}
			if _, ok := billing.Resolve(planID); !ok {
				planID = "free"
			}
			sub := domain.Subscription{UserID: userID, PlanID: planID, Status: status, StripeCustomerID: event.Data.Object.Customer, StripeSubscriptionID: event.Data.Object.ID, CancelAtPeriodEnd: event.Data.Object.CancelAtPeriodEnd, UpdatedAt: time.Now().UTC()}
			if event.Data.Object.CurrentPeriodStart > 0 {
				sub.CurrentPeriodStart = time.Unix(event.Data.Object.CurrentPeriodStart, 0).UTC()
			}
			if event.Data.Object.CurrentPeriodEnd > 0 {
				sub.CurrentPeriodEnd = time.Unix(event.Data.Object.CurrentPeriodEnd, 0).UTC()
			}
			if err := s.db.UpsertSubscription(sub); err != nil {
				log.Printf("sync subscription %s: %v", event.Data.Object.ID, err)
			}
		}
	}
	if event.Type == "invoice.paid" || event.Type == "invoice.payment_failed" {
		sub, err := s.db.GetSubscriptionByStripeID(event.Data.Object.Subscription)
		if err == nil {
			sub.Status = "active"
			if event.Type == "invoice.payment_failed" {
				sub.Status = "past_due"
			}
			sub.UpdatedAt = time.Now().UTC()
			_ = s.db.UpsertSubscription(sub)
		}
	}
	if event.ID != "" {
		if err := s.db.RecordWebhookEvent(event.ID, event.Type, time.Now().UTC()); err != nil {
			log.Printf("record webhook event %s: %v", event.ID, err)
		}
	}
	writeJSON(w, 200, map[string]string{"received": "true"})
}

func sourceLabel(live bool, engine string) string {
	if !live {
		return "unavailable"
	}
	if engine == "openai_compatible" {
		return "openai_compatible"
	}
	return "python_ai"
}
func parseInt64(v string) int64 { n, _ := strconv.ParseInt(v, 10, 64); return n }
func formatMoney(cents int64, currency string) string {
	if strings.EqualFold(currency, "EUR") {
		return fmt.Sprintf("€%.2f", float64(cents)/100)
	}
	return fmt.Sprintf("%s %.2f", strings.ToUpper(currency), float64(cents)/100)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, target any, maxBytes int64) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON request: "+err.Error())
		return false
	}
	if decoder.Decode(&struct{}{}) != io.EOF {
		writeError(w, http.StatusBadRequest, "request body must contain a single JSON object")
		return false
	}
	return true
}
func readLimited(body io.ReadCloser, maxBytes int64) ([]byte, error) {
	defer body.Close()
	data, err := io.ReadAll(io.LimitReader(body, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("request body too large")
	}
	return data, nil
}
func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Printf("encode response: %v", err)
	}
}
func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]any{"error": message})
}
func newID(prefix string) string {
	buf := make([]byte, 12)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("%s_%d", prefix, time.Now().UnixNano())
	}
	return prefix + "_" + hex.EncodeToString(buf)
}
func (s *Server) requestLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("%s %s %s", r.Method, r.URL.Path, time.Since(start).Round(time.Millisecond))
	})
}
func (s *Server) corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" && (origin == s.cfg.FrontendURL || strings.HasPrefix(origin, "http://localhost:") || strings.HasPrefix(origin, "http://127.0.0.1:")) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Stripe-Signature")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, PATCH, OPTIONS")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
func (s *Server) recoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if recovered := recover(); recovered != nil {
				log.Printf("panic: %v", recovered)
				writeError(w, http.StatusInternalServerError, "unexpected server error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}
