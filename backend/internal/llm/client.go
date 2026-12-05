package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"ghostwallet/backend/internal/domain"
)

var ErrNotConfigured = errors.New("AI service URL is not configured")

type Client struct {
	BaseURL string
	HTTP    *http.Client
}

func New(baseURL string) *Client {
	return &Client{BaseURL: strings.TrimRight(baseURL, "/"), HTTP: &http.Client{Timeout: 20 * time.Second}}
}

type ConversationMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type InterpretRequest struct {
	ContractVersion       string                `json:"contract_version"`
	Operation             string                `json:"operation"`
	RequestID             string                `json:"request_id"`
	Locale                string                `json:"locale"`
	UserMessage           string                `json:"user_message"`
	Conversation          []ConversationMessage `json:"conversation"`
	CurrentIntent         *domain.Intent        `json:"current_intent"`
	SupportedCapabilities []string              `json:"supported_capabilities"`
}

type EvaluateRequest struct {
	ContractVersion string           `json:"contract_version"`
	Operation       string           `json:"operation"`
	RequestID       string           `json:"request_id"`
	Intent          domain.Intent    `json:"intent"`
	Products        []domain.Product `json:"products"`
	Policy          domain.Policy    `json:"policy"`
}

type RejectedProduct struct {
	ProductID string   `json:"product_id"`
	Name      string   `json:"name"`
	PriceEUR  float64  `json:"price_eur"`
	Reasons   []string `json:"reasons"`
}

type EvaluateResponse struct {
	Engine                 string                  `json:"engine"`
	Recommendations        []domain.Recommendation `json:"recommendations"`
	BestMatchProductID     string                  `json:"best_match_product_id"`
	AssistantMessage       string                  `json:"assistant_message"`
	FinalStatus            string                  `json:"final_status"`
	RejectedProductsReport []RejectedProduct       `json:"rejected_products_report"`
}

func (c *Client) Interpret(ctx context.Context, req InterpretRequest) (domain.InterpretResponse, bool, error) {
	var out domain.InterpretResponse
	if c.BaseURL == "" {
		return out, false, ErrNotConfigured
	}
	if err := c.post(ctx, "/api/v1/interpret", req, &out); err != nil {
		return out, false, fmt.Errorf("interpretation service failed: %w", err)
	}
	switch out.Status {
	case "ready_to_search", "needs_clarification", "ready_to_monitor", "no_action":
	default:
		return out, false, fmt.Errorf("interpretation service returned an invalid status")
	}
	if out.IntentProposal.MaxPriceCents < 0 || out.IntentProposal.Currency != "EUR" {
		return out, false, fmt.Errorf("interpretation service returned an invalid budget")
	}
	if out.Status == "ready_to_search" && out.IntentProposal.Category == "" {
		return out, false, fmt.Errorf("interpretation service returned no category for a search")
	}
	if strings.TrimSpace(out.AssistantMessage) == "" || !json.Valid(out.AIIntent) {
		return out, false, fmt.Errorf("interpretation service returned an incomplete intent")
	}
	var aiIntent map[string]json.RawMessage
	if err := json.Unmarshal(out.AIIntent, &aiIntent); err != nil || aiIntent == nil {
		return out, false, fmt.Errorf("interpretation service returned an invalid structured intent")
	}
	return out, true, nil
}

func (c *Client) Evaluate(ctx context.Context, req EvaluateRequest) (EvaluateResponse, bool, error) {
	var out EvaluateResponse
	if c.BaseURL == "" {
		return out, false, ErrNotConfigured
	}
	if err := c.post(ctx, "/api/v1/evaluate-products", req, &out); err != nil {
		return out, false, fmt.Errorf("product evaluation service failed: %w", err)
	}
	if strings.TrimSpace(out.AssistantMessage) == "" {
		return out, false, fmt.Errorf("product evaluation service returned no explanation")
	}
	switch out.FinalStatus {
	case "ready_for_checkout", "no_purchasable_match":
	default:
		return out, false, fmt.Errorf("product evaluation service returned an invalid final status")
	}
	allowed := make(map[string]bool, len(req.Products))
	for _, product := range req.Products {
		allowed[product.ID] = true
	}
	seen := make(map[string]bool, len(out.Recommendations))
	for _, item := range out.Recommendations {
		if !allowed[item.ProductID] || seen[item.ProductID] {
			return out, false, fmt.Errorf("product evaluation service returned an unknown or duplicate product ID")
		}
		if item.Score < 0 || item.Score > 100 || strings.TrimSpace(item.Reason) == "" {
			return out, false, fmt.Errorf("product evaluation service returned an invalid recommendation")
		}
		if (item.Purchasable && len(item.GuardrailViolations) > 0) ||
			(!item.Purchasable && len(item.GuardrailViolations) == 0) ||
			(item.RequiresHumanApproval && !item.Purchasable) {
			return out, false, fmt.Errorf("product evaluation service returned inconsistent guardrail results")
		}
		seen[item.ProductID] = true
	}
	if len(req.Products) > 0 && len(out.Recommendations) == 0 {
		return out, false, fmt.Errorf("product evaluation service returned no recommendations")
	}
	if out.FinalStatus == "ready_for_checkout" {
		approved, ok := recommendationByID(out.Recommendations, out.BestMatchProductID)
		if !ok || !approved.Purchasable {
			return out, false, fmt.Errorf("product evaluation service returned an invalid approved product")
		}
	} else if out.BestMatchProductID != "" {
		return out, false, fmt.Errorf("product evaluation service returned a best match without an eligible product")
	}
	for _, rejected := range out.RejectedProductsReport {
		if !allowed[rejected.ProductID] || len(rejected.Reasons) == 0 {
			return out, false, fmt.Errorf("product evaluation service returned an invalid rejection report")
		}
	}
	return out, true, nil
}

func recommendationByID(items []domain.Recommendation, id string) (domain.Recommendation, bool) {
	for _, item := range items {
		if item.ProductID == id {
			return item, true
		}
	}
	return domain.Recommendation{}, false
}

func (c *Client) post(ctx context.Context, path string, input any, output any) error {
	body, err := json.Marshal(input)
	if err != nil {
		return fmt.Errorf("encode AI request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+path, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create AI request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("connect to AI service: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		var response struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&response)
		if response.Error != "" {
			return fmt.Errorf("AI service returned HTTP %d: %s", res.StatusCode, response.Error)
		}
		return fmt.Errorf("AI service returned HTTP %d", res.StatusCode)
	}
	decoder := json.NewDecoder(io.LimitReader(res.Body, 1<<20))
	if err := decoder.Decode(output); err != nil {
		return fmt.Errorf("decode AI response: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return fmt.Errorf("AI response contains trailing data")
	}
	return nil
}
