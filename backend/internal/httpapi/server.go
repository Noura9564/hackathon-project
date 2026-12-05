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

	"ghostwallet/backend/internal/config"
	"ghostwallet/backend/internal/domain"
	"ghostwallet/backend/internal/llm"
	"ghostwallet/backend/internal/payments"
	"ghostwallet/backend/internal/store"
)

type Server struct {
	cfg config.Config
	db  *store.Store
	ai  *llm.Client
	mux *http.ServeMux
}

func New(cfg config.Config, db *store.Store, ai *llm.Client) *Server {
	s := &Server{cfg: cfg, db: db, ai: ai, mux: http.NewServeMux()}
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
	s.mux.HandleFunc("GET /api/v1/policies", s.getPolicy)
	s.mux.HandleFunc("POST /api/v1/stripe/webhook", s.stripeWebhook)
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "service": "ghostwallet-api", "timestamp": time.Now().UTC()})
}

func (s *Server) listProducts(w http.ResponseWriter, r *http.Request) {
	products, err := s.db.ListProducts()
	if err != nil {
		writeError(w, 500, "could not load products")
		return
	}
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	category := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("category")))
	maxPrice := parseInt64(r.URL.Query().Get("max_price_cents"))
	out := make([]domain.Product, 0)
	for _, p := range products {
		if category != "" && !strings.Contains(strings.ToLower(p.Category), category) {
			continue
		}
		if maxPrice > 0 && p.PriceCents > maxPrice {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(p.Name+" "+p.Brand+" "+p.Description+" "+strings.Join(p.Tags, " ")), q) {
			continue
		}
		out = append(out, p)
	}
	writeJSON(w, 200, map[string]any{"products": out, "count": len(out), "catalog": "demo_seeded"})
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
	now := time.Now().UTC()
	id := newID("int")
	aiResp, aiLive := s.ai.Interpret(r.Context(), llm.InterpretRequest{ContractVersion: "1.0", Operation: "interpret_request", RequestID: id, Locale: "en", UserMessage: input.Message, Conversation: []llm.ConversationMessage{}, SupportedCapabilities: []string{"product_search", "price_monitoring", "notifications", "stripe_checkout"}})
	proposal := aiResp.IntentProposal
	if proposal.Currency == "" {
		proposal.Currency = "EUR"
	}
	intent := domain.Intent{ID: id, OriginalMessage: input.Message, Category: proposal.Category, Keywords: proposal.Keywords, Requirements: proposal.Requirements, Brand: proposal.Brand, MaxPriceCents: proposal.MaxPriceCents, Currency: proposal.Currency, Status: aiResp.Status, AssistantMessage: aiResp.AssistantMessage, CreatedAt: now, UpdatedAt: now}
	if intent.Status == "" {
		intent.Status = "ready_to_search"
	}
	if intent.AssistantMessage == "" {
		intent.AssistantMessage = "I interpreted your request and searched the demo catalog."
	}
	if err := s.db.SaveIntent(intent); err != nil {
		writeError(w, 500, "could not save intent")
		return
	}
	_ = s.db.AddIntentMessage(domain.IntentMessage{ID: newID("msg"), IntentID: id, Role: "user", Content: input.Message, CreatedAt: now})
	_ = s.db.AddIntentMessage(domain.IntentMessage{ID: newID("msg"), IntentID: id, Role: "assistant", Content: intent.AssistantMessage, CreatedAt: now})
	products, _ := s.db.ListProducts()
	filtered := filterForIntent(products, intent)
	evaluated, rankingLive := s.ai.Evaluate(r.Context(), llm.EvaluateRequest{ContractVersion: "1.0", Operation: "evaluate_products", RequestID: id, Intent: intent, Products: filtered})
	writeJSON(w, 201, map[string]any{"intent": intent, "products": decorateProducts(filtered, evaluated.Recommendations), "assistant_message": intent.AssistantMessage, "ai_source": sourceLabel(aiLive, aiResp.Engine), "ranking_source": sourceLabel(rankingLive, evaluated.Engine)})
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
	messages, _ := s.db.GetIntentMessages(v.ID)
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
	prior, _ := s.db.GetIntentMessages(id)
	conversation := make([]llm.ConversationMessage, 0, len(prior))
	for _, m := range prior {
		conversation = append(conversation, llm.ConversationMessage{Role: m.Role, Content: m.Content})
	}
	aiResp, aiLive := s.ai.Interpret(r.Context(), llm.InterpretRequest{ContractVersion: "1.0", Operation: "interpret_request", RequestID: id, Locale: "en", UserMessage: input.Message, Conversation: conversation, CurrentIntent: &current, SupportedCapabilities: []string{"product_search", "price_monitoring", "notifications", "stripe_checkout"}})
	p := aiResp.IntentProposal
	if p.Category == "" {
		p.Category = current.Category
	}
	if len(p.Keywords) == 0 {
		p.Keywords = current.Keywords
	}
	if len(p.Requirements) == 0 {
		p.Requirements = current.Requirements
	}
	if p.Brand == "" {
		p.Brand = current.Brand
	}
	if p.MaxPriceCents == 0 {
		p.MaxPriceCents = current.MaxPriceCents
	}
	if p.Currency == "" {
		p.Currency = current.Currency
	}
	current.Category = p.Category
	current.Keywords = p.Keywords
	current.Requirements = p.Requirements
	current.Brand = p.Brand
	current.MaxPriceCents = p.MaxPriceCents
	current.Currency = p.Currency
	current.Status = "ready_to_search"
	current.UpdatedAt = time.Now().UTC()
	current.AssistantMessage = aiResp.AssistantMessage
	if current.AssistantMessage == "" {
		current.AssistantMessage = "I updated your shopping criteria and refreshed the matches."
	}
	if err := s.db.SaveIntent(current); err != nil {
		writeError(w, 500, "could not update intent")
		return
	}
	now := time.Now().UTC()
	_ = s.db.AddIntentMessage(domain.IntentMessage{ID: newID("msg"), IntentID: id, Role: "user", Content: input.Message, CreatedAt: now})
	_ = s.db.AddIntentMessage(domain.IntentMessage{ID: newID("msg"), IntentID: id, Role: "assistant", Content: current.AssistantMessage, CreatedAt: now})
	products, _ := s.db.ListProducts()
	filtered := filterForIntent(products, current)
	evaluated, rankingLive := s.ai.Evaluate(r.Context(), llm.EvaluateRequest{ContractVersion: "1.0", Operation: "evaluate_products", RequestID: id, Intent: current, Products: filtered})
	writeJSON(w, 200, map[string]any{"intent": current, "products": decorateProducts(filtered, evaluated.Recommendations), "assistant_message": current.AssistantMessage, "ai_source": sourceLabel(aiLive, aiResp.Engine), "ranking_source": sourceLabel(rankingLive, evaluated.Engine)})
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
	all, _ := s.db.ListProducts()
	products := filterForIntent(all, intent)
	ranked, _ := s.ai.Evaluate(r.Context(), llm.EvaluateRequest{ContractVersion: "1.0", Operation: "evaluate_products", RequestID: intent.ID, Intent: intent, Products: products})
	writeJSON(w, 200, map[string]any{"products": decorateProducts(products, ranked.Recommendations)})
}

type decoratedProduct struct {
	domain.Product
	MatchScore  int      `json:"match_score"`
	MatchReason string   `json:"match_reason"`
	Pros        []string `json:"pros"`
	Cons        []string `json:"cons"`
}

func decorateProducts(products []domain.Product, recs []domain.Recommendation) []decoratedProduct {
	byID := map[string]domain.Recommendation{}
	for _, r := range recs {
		byID[r.ProductID] = r
	}
	out := make([]decoratedProduct, 0, len(products))
	for _, p := range products {
		r := byID[p.ID]
		out = append(out, decoratedProduct{Product: p, MatchScore: r.Score, MatchReason: r.Reason, Pros: r.Pros, Cons: r.Cons})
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
		if intent.Brand != "" && !strings.EqualFold(p.Brand, intent.Brand) {
			continue
		}
		out = append(out, p)
	}
	if len(out) == 0 && intent.Brand != "" {
		fallback := intent
		fallback.Brand = ""
		return filterForIntent(products, fallback)
	}
	return out
}

func (s *Server) getPolicy(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, domain.Policy{Currency: "EUR", MaxPurchaseCents: 50000, ApprovalRequiredAboveCents: 20000, AutomaticPurchasesEnabled: false})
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
	product, err := s.db.GetProduct(input.ProductID)
	if store.IsNotFound(err) {
		writeError(w, 404, "product not found")
		return
	}
	if err != nil {
		writeError(w, 500, "could not load product")
		return
	}
	policy := domain.Policy{Currency: "EUR", MaxPurchaseCents: 50000, ApprovalRequiredAboveCents: 20000}
	if product.PriceCents > policy.MaxPurchaseCents {
		writeError(w, 403, "This item exceeds the demo spending limit of €500.")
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
	return payments.CreateCheckout(ctx, s.cfg.StripeSecretKey, successURL, cancelURL, purchase, product)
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
		s.triggerWatch(watch, p)
	}
	updated, _ := s.db.GetPriceWatch(watch.ID)
	writeJSON(w, 201, map[string]any{"price_watch": updated, "message": "Price watch created. The demo checker compares the target with the catalog price when you press Check now."})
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
	if watch.Status == "active" && watch.CurrentPriceCents <= watch.TargetPriceCents {
		product, _ := s.db.GetProduct(watch.ProductID)
		s.triggerWatch(watch, product)
	}
	updated, _ := s.db.GetPriceWatch(watch.ID)
	writeJSON(w, 200, map[string]any{"price_watch": updated, "triggered": updated.Status == "triggered"})
}
func (s *Server) triggerWatch(watch domain.PriceWatch, p domain.Product) {
	now := time.Now().UTC()
	if err := s.db.TriggerPriceWatch(watch.ID, now); err != nil {
		return
	}
	_ = s.db.AddNotification(domain.Notification{ID: newID("note"), Title: "Your price target was reached", Body: p.Name + " is currently listed at " + formatMoney(p.PriceCents, p.Currency) + ", at or below your target of " + formatMoney(watch.TargetPriceCents, watch.Currency) + ".", Kind: "price_alert", CreatedAt: now})
}
func (s *Server) deletePriceWatch(w http.ResponseWriter, r *http.Request) {
	if err := s.db.DeletePriceWatch(r.PathValue("id")); err != nil {
		writeError(w, 500, "could not delete price watch")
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
		Type string `json:"type"`
		Data struct {
			Object struct {
				ID       string            `json:"id"`
				Metadata map[string]string `json:"metadata"`
			} `json:"object"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &event); err != nil {
		writeError(w, 400, "invalid Stripe event")
		return
	}
	if event.Type == "checkout.session.completed" {
		purchaseID := event.Data.Object.Metadata["purchase_id"]
		if purchaseID != "" {
			purchase, err := s.db.GetPurchase(purchaseID)
			if err == nil && purchase.Status != "paid" && purchase.StripeCheckoutSession == event.Data.Object.ID {
				purchase.Status = "paid"
				purchase.UpdatedAt = time.Now().UTC()
				purchase.StripeCheckoutSession = event.Data.Object.ID
				_ = s.db.UpdatePurchase(purchase)
				_ = s.db.AddNotification(domain.Notification{ID: newID("note"), Title: "Payment confirmed", Body: "Your payment for " + purchase.ProductName + " was confirmed by Stripe.", Kind: "purchase_paid", CreatedAt: time.Now().UTC()})
			}
		}
	}
	writeJSON(w, 200, map[string]string{"received": "true"})
}

func sourceLabel(live bool, engine string) string {
	if !live {
		return "local_fallback"
	}
	if engine == "deterministic_stub" {
		return "python_stub"
	}
	return "python_llm"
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
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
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
