package products

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"ghostwallet/backend/internal/domain"
)

type Query struct {
	Category      string
	Keywords      []string
	Requirements  []string
	Brand         string
	MaxPriceCents int64
	Currency      string
}

type Provider interface {
	Search(ctx context.Context, query Query) ([]domain.Product, error)
	Name() string
}

type unavailableProvider struct{}

func (unavailableProvider) Name() string { return "unconfigured" }
func (unavailableProvider) Search(context.Context, Query) ([]domain.Product, error) {
	return nil, errors.New("live product search is not configured: set SERPAPI_API_KEY")
}

type SerpAPIProvider struct {
	APIKey  string
	Country string
	Locale  string
	Client  *http.Client
}

func NewSerpAPI(apiKey, country, locale string) Provider {
	if strings.TrimSpace(apiKey) == "" {
		return unavailableProvider{}
	}
	return &SerpAPIProvider{
		APIKey: apiKey, Country: country, Locale: locale,
		Client: &http.Client{Timeout: 15 * time.Second},
	}
}

func (p *SerpAPIProvider) Name() string { return "serpapi" }

func (p *SerpAPIProvider) Search(ctx context.Context, query Query) ([]domain.Product, error) {
	terms := []string{query.Category}
	terms = append(terms, query.Keywords...)
	if query.Brand != "" {
		terms = append(terms, query.Brand)
	}
	terms = append(terms, query.Requirements...)
	requestURL, err := url.Parse("https://serpapi.com/search.json")
	if err != nil {
		return nil, err
	}
	values := requestURL.Query()
	values.Set("engine", "google_shopping")
	values.Set("q", strings.TrimSpace(strings.Join(terms, " ")))
	values.Set("api_key", p.APIKey)
	values.Set("gl", p.Country)
	values.Set("hl", p.Locale)
	values.Set("currency", strings.ToUpper(query.Currency))
	requestURL.RawQuery = values.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL.String(), nil)
	if err != nil {
		return nil, err
	}
	res, err := p.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, fmt.Errorf("product provider returned HTTP %d", res.StatusCode)
	}

	var payload struct {
		ShoppingResults []struct {
			ProductID  string   `json:"product_id"`
			Title      string   `json:"title"`
			Link       string   `json:"link"`
			Source     string   `json:"source"`
			Merchant   string   `json:"merchant"`
			Thumbnail  string   `json:"thumbnail"`
			Price      string   `json:"price"`
			Extracted  float64  `json:"extracted_price"`
			Rating     float64  `json:"rating"`
			Reviews    int      `json:"reviews"`
			Delivery   string   `json:"delivery"`
			Extensions []string `json:"extensions"`
		} `json:"shopping_results"`
		Error string `json:"error"`
	}
	if err := json.NewDecoder(res.Body).Decode(&payload); err != nil {
		return nil, err
	}
	if payload.Error != "" {
		return nil, fmt.Errorf("product provider error: %s", payload.Error)
	}

	fetchedAt := time.Now().UTC()
	out := make([]domain.Product, 0, len(payload.ShoppingResults))
	for _, item := range payload.ShoppingResults {
		if strings.TrimSpace(item.Title) == "" || strings.TrimSpace(item.Link) == "" || item.Extracted <= 0 {
			continue
		}
		priceCents := int64(item.Extracted*100 + 0.5)
		if query.MaxPriceCents > 0 && priceCents > query.MaxPriceCents {
			continue
		}
		merchant := strings.TrimSpace(item.Merchant)
		if merchant == "" {
			merchant = strings.TrimSpace(item.Source)
		}
		identity := strings.TrimSpace(item.ProductID)
		if identity == "" {
			identity = item.Link
		}
		sum := sha256.Sum256([]byte(identity))
		productID := "gw_" + hex.EncodeToString(sum[:12])
		availability := "in_stock"
		if strings.Contains(strings.ToLower(item.Delivery), "unavailable") ||
			strings.Contains(strings.ToLower(item.Delivery), "out of stock") {
			availability = "out_of_stock"
		}
		out = append(out, domain.Product{
			ID:           productID,
			Name:         item.Title,
			Brand:        "",
			Category:     query.Category,
			Description:  strings.TrimSpace(strings.Join(item.Extensions, " | ")),
			PriceCents:   priceCents,
			Currency:     strings.ToUpper(query.Currency),
			Merchant:     merchant,
			Availability: availability,
			Rating:       item.Rating,
			ReviewCount:  item.Reviews,
			Tags:         append([]string(nil), query.Requirements...),
			Specs:        map[string]string{},
			ProductURL:   item.Link,
			ImageURL:     item.Thumbnail,
			Source:       "serpapi/google_shopping",
			FetchedAt:    fetchedAt,
		})
	}
	return out, nil
}
