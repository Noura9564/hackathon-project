package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"ghostwallet/backend/internal/domain"
)

type Client struct {
	BaseURL string
	HTTP    *http.Client
}

func New(baseURL string) *Client {
	return &Client{BaseURL: strings.TrimRight(baseURL, "/"), HTTP: &http.Client{Timeout: 6 * time.Second}}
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
}
type EvaluateResponse struct {
	Engine             string                  `json:"engine"`
	Recommendations    []domain.Recommendation `json:"recommendations"`
	BestMatchProductID string                  `json:"best_match_product_id"`
	AssistantMessage   string                  `json:"assistant_message"`
}

func (c *Client) Interpret(ctx context.Context, req InterpretRequest) (domain.InterpretResponse, bool) {
	var out domain.InterpretResponse
	if c.BaseURL == "" {
		return fallbackInterpret(req), false
	}
	if err := c.post(ctx, "/api/v1/interpret", req, &out); err != nil {
		return fallbackInterpret(req), false
	}
	switch out.Status {
	case "ready_to_search", "needs_clarification", "ready_to_monitor", "no_action":
	default:
		return fallbackInterpret(req), false
	}
	if out.IntentProposal.MaxPriceCents < 0 {
		return fallbackInterpret(req), false
	}
	if out.IntentProposal.Currency == "" {
		out.IntentProposal.Currency = "EUR"
	}
	if out.IntentProposal.Currency != "EUR" {
		return fallbackInterpret(req), false
	}
	if out.Status == "ready_to_search" && out.IntentProposal.Category == "" {
		out.Status = "needs_clarification"
	}
	return out, true
}

func (c *Client) Evaluate(ctx context.Context, req EvaluateRequest) (EvaluateResponse, bool) {
	var out EvaluateResponse
	if c.BaseURL == "" {
		return fallbackEvaluate(req), false
	}
	if err := c.post(ctx, "/api/v1/evaluate-products", req, &out); err != nil || len(out.Recommendations) == 0 {
		return fallbackEvaluate(req), false
	}
	allowed := make(map[string]bool, len(req.Products))
	for _, product := range req.Products {
		allowed[product.ID] = true
	}
	seen := make(map[string]bool, len(out.Recommendations))
	valid := make([]domain.Recommendation, 0, len(out.Recommendations))
	for _, item := range out.Recommendations {
		if !allowed[item.ProductID] || seen[item.ProductID] {
			continue
		}
		seen[item.ProductID] = true
		if item.Score < 0 {
			item.Score = 0
		}
		if item.Score > 100 {
			item.Score = 100
		}
		valid = append(valid, item)
	}
	if len(valid) == 0 {
		return fallbackEvaluate(req), false
	}
	out.Recommendations = valid
	return out, true
}

func (c *Client) post(ctx context.Context, path string, input any, output any) error {
	body, err := json.Marshal(input)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return &httpError{status: res.Status}
	}
	return json.NewDecoder(res.Body).Decode(output)
}

type httpError struct{ status string }

func (e *httpError) Error() string { return e.status }

func fallbackInterpret(req InterpretRequest) domain.InterpretResponse {
	message := strings.ToLower(strings.TrimSpace(req.UserMessage))
	normalizedMessage := strings.ReplaceAll(message, "-", " ")
	proposal := domain.IntentProposal{Currency: "EUR", Keywords: []string{}, Requirements: []string{}}
	categories := []string{"headphones", "laptops", "robot vacuums", "smartwatches", "computer accessories", "coffee machines"}
	for _, c := range categories {
		if strings.Contains(message, c) {
			proposal.Category = c
			break
		}
	}
	if proposal.Category == "" {
		switch {
		case strings.Contains(message, "headphone") || strings.Contains(message, "earbud"):
			proposal.Category = "headphones"
		case strings.Contains(message, "laptop") || strings.Contains(message, "computer"):
			proposal.Category = "laptops"
		case strings.Contains(message, "vacuum") || strings.Contains(message, "roborock"):
			proposal.Category = "robot vacuums"
		case strings.Contains(message, "watch"):
			proposal.Category = "smartwatches"
		case strings.Contains(message, "mouse"):
			proposal.Category = "computer accessories"
		case strings.Contains(message, "coffee") || strings.Contains(message, "espresso"):
			proposal.Category = "coffee machines"
		}
	}
	budgetRE := regexp.MustCompile(`(?i)(?:under|below|less than|no more than|not more than|at most|up to|max(?:imum)?|budget(?:\s+(?:of|to|at))?|€|eur)\s*€?\s*([\d.,]+)`)
	if match := budgetRE.FindStringSubmatch(req.UserMessage); len(match) > 1 {
		proposal.MaxPriceCents = parseEuroCents(match[1])
	}
	for _, term := range []string{"noise cancelling", "wireless", "over-ear", "portable", "programming", "oled", "pet hair", "self emptying", "ergonomic", "automatic", "bluetooth"} {
		normalizedTerm := strings.ReplaceAll(term, "-", " ")
		if strings.Contains(normalizedMessage, normalizedTerm) {
			proposal.Requirements = append(proposal.Requirements, term)
		}
	}
	for _, brand := range []string{"sony", "bose", "apple", "jbl", "lenovo", "asus", "samsung", "logitech", "roborock", "irobot"} {
		if strings.Contains(message, brand) {
			proposal.Brand = strings.ToUpper(brand[:1]) + brand[1:]
		}
	}
	words := strings.Fields(message)
	for _, w := range words {
		w = strings.Trim(w, ".,!?€")
		if len(w) > 3 && !isStopWord(w) {
			proposal.Keywords = appendUnique(proposal.Keywords, w)
		}
	}
	assistant := "I translated your request into product filters."
	if proposal.Category == "" {
		assistant = "I couldn't identify a product category yet. Try headphones, laptops, robot vacuums, smartwatches or coffee machines."
	}
	status := "ready_to_search"
	if proposal.Category == "" {
		status = "needs_clarification"
	}
	return domain.InterpretResponse{Status: status, IntentProposal: proposal, AssistantMessage: assistant}
}

func fallbackEvaluate(req EvaluateRequest) EvaluateResponse {
	out := EvaluateResponse{Recommendations: []domain.Recommendation{}, AssistantMessage: "Ranked against the requirements you provided."}
	for _, p := range req.Products {
		score := 50
		pros := []string{}
		cons := []string{}
		if req.Intent.Category != "" && strings.EqualFold(p.Category, req.Intent.Category) {
			score += 25
			pros = append(pros, "Matches the requested category")
		}
		if req.Intent.Brand != "" && strings.EqualFold(p.Brand, req.Intent.Brand) {
			score += 15
			pros = append(pros, "Matches your preferred brand")
		}
		if req.Intent.MaxPriceCents > 0 {
			if p.PriceCents <= req.Intent.MaxPriceCents {
				score += 10
				pros = append(pros, "Within your stated budget")
			} else {
				score -= 30
				cons = append(cons, "Above your stated budget")
			}
		}
		text := strings.ReplaceAll(strings.ToLower(p.Name+" "+p.Description+" "+strings.Join(p.Tags, " ")), "-", " ")
		for _, r := range req.Intent.Requirements {
			if strings.Contains(text, strings.ReplaceAll(strings.ToLower(r), "-", " ")) {
				score += 4
				pros = append(pros, "Matches: "+r)
			} else {
				cons = append(cons, "No clear evidence for: "+r)
			}
		}
		if score > 100 {
			score = 100
		}
		if score < 0 {
			score = 0
		}
		out.Recommendations = append(out.Recommendations, domain.Recommendation{ProductID: p.ID, Score: score, Reason: reasonFor(score), Pros: pros, Cons: cons})
	}
	for i := 0; i < len(out.Recommendations); i++ {
		for j := i + 1; j < len(out.Recommendations); j++ {
			if out.Recommendations[j].Score > out.Recommendations[i].Score {
				out.Recommendations[i], out.Recommendations[j] = out.Recommendations[j], out.Recommendations[i]
			}
		}
	}
	if len(out.Recommendations) > 0 {
		out.BestMatchProductID = out.Recommendations[0].ProductID
	}
	return out
}
func reasonFor(score int) string {
	if score >= 85 {
		return "Strong match for your requirements"
	}
	if score >= 65 {
		return "Good match with a few trade-offs"
	}
	return "Possible alternative — review the details"
}
func isStopWord(w string) bool {
	for _, v := range []string{"find", "under", "below", "with", "that", "this", "for", "and", "the", "from", "less", "than", "please", "want", "need", "buy", "looking", "show", "me", "price", "budget"} {
		if w == v {
			return true
		}
	}
	return false
}
func appendUnique(values []string, v string) []string {
	for _, x := range values {
		if x == v {
			return values
		}
	}
	return append(values, v)
}

// parseEuroCents accepts common European and US money formats. A single
// three-digit group is treated as a thousands separator (1.000 / 1,000).
func parseEuroCents(raw string) int64 {
	value := strings.ReplaceAll(strings.TrimSpace(raw), " ", "")
	if value == "" {
		return 0
	}
	lastComma := strings.LastIndex(value, ",")
	lastDot := strings.LastIndex(value, ".")
	decimalSep := byte(0)
	if lastComma >= 0 && lastDot >= 0 {
		if lastComma > lastDot {
			decimalSep = ','
		} else {
			decimalSep = '.'
		}
	} else if lastComma >= 0 || lastDot >= 0 {
		idx := lastComma
		sep := byte(',')
		if lastDot >= 0 {
			idx, sep = lastDot, '.'
		}
		trailing := len(value) - idx - 1
		if trailing == 1 || trailing == 2 {
			decimalSep = sep
		}
	}
	normalized := strings.Builder{}
	decimalSeen := false
	for i := 0; i < len(value); i++ {
		ch := value[i]
		if ch == ',' || ch == '.' {
			if ch == decimalSep && !decimalSeen {
				normalized.WriteByte('.')
				decimalSeen = true
			}
			continue
		}
		if ch < '0' || ch > '9' {
			return 0
		}
		normalized.WriteByte(ch)
	}
	parts := strings.SplitN(normalized.String(), ".", 2)
	whole, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || whole > (int64(^uint64(0)>>1))/100 {
		return 0
	}
	cents := whole * 100
	if len(parts) == 2 {
		fraction := parts[1]
		if len(fraction) > 2 {
			return 0
		}
		if len(fraction) == 1 {
			fraction += "0"
		}
		if fraction != "" {
			value, parseErr := strconv.ParseInt(fraction, 10, 64)
			if parseErr != nil {
				return 0
			}
			cents += value
		}
	}
	return cents
}
