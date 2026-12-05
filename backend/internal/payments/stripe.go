package payments

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"ghostwallet/backend/internal/domain"
)

type CheckoutResult struct {
	SessionID string
	URL       string
}
type stripeSessionResponse struct {
	ID    string `json:"id"`
	URL   string `json:"url"`
	Error struct {
		Message string `json:"message"`
	} `json:"error"`
}

func CreateCheckout(ctx context.Context, secret, successURL, cancelURL string, purchase domain.Purchase, product domain.Product, feeCents int64) (CheckoutResult, error) {
	if !strings.HasPrefix(secret, "sk_test_") {
		return CheckoutResult{}, errors.New("Stripe test-mode secret key is missing or is not a test key")
	}
	values := url.Values{}
	values.Set("mode", "payment")
	values.Set("success_url", successURL)
	values.Set("cancel_url", cancelURL)
	values.Set("line_items[0][price_data][currency]", strings.ToLower(purchase.Currency))
	values.Set("line_items[0][price_data][unit_amount]", strconv.FormatInt(purchase.AmountCents, 10))
	values.Set("line_items[0][price_data][product_data][name]", product.Name)
	values.Set("line_items[0][price_data][product_data][description]", product.Description)
	values.Set("line_items[0][quantity]", "1")
	if feeCents > 0 {
		values.Set("line_items[1][price_data][currency]", strings.ToLower(purchase.Currency))
		values.Set("line_items[1][price_data][unit_amount]", strconv.FormatInt(feeCents, 10))
		values.Set("line_items[1][price_data][product_data][name]", "GhostWalllet service fee")
		values.Set("line_items[1][quantity]", "1")
	}
	values.Set("client_reference_id", purchase.ID)
	values.Set("metadata[purchase_id]", purchase.ID)
	values.Set("payment_intent_data[metadata][purchase_id]", purchase.ID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.stripe.com/v1/checkout/sessions", strings.NewReader(values.Encode()))
	if err != nil {
		return CheckoutResult{}, err
	}
	req.SetBasicAuth(secret, "")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Idempotency-Key", "ghostwalllet-"+purchase.ID)
	client := &http.Client{Timeout: 15 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		return CheckoutResult{}, err
	}
	defer res.Body.Close()
	var body stripeSessionResponse
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return CheckoutResult{}, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return CheckoutResult{}, fmt.Errorf("Stripe error: %s", body.Error.Message)
	}
	if body.ID == "" || body.URL == "" {
		return CheckoutResult{}, errors.New("Stripe returned an incomplete checkout session")
	}
	return CheckoutResult{SessionID: body.ID, URL: body.URL}, nil
}

type SubscriptionCheckoutResult struct {
	SessionID string
	URL       string
}

type stripeSubscriptionSessionResponse struct {
	ID       string `json:"id"`
	URL      string `json:"url"`
	Customer string `json:"customer"`
	Error    struct {
		Message string `json:"message"`
	} `json:"error"`
}

func CreateSubscriptionCheckout(ctx context.Context, secret, priceID, successURL, cancelURL, userID, planID string) (SubscriptionCheckoutResult, error) {
	if !strings.HasPrefix(secret, "sk_test_") {
		return SubscriptionCheckoutResult{}, errors.New("Stripe test-mode secret key is missing or is not a test key")
	}
	if strings.TrimSpace(priceID) == "" {
		return SubscriptionCheckoutResult{}, errors.New("The Stripe Price ID for this plan is not configured")
	}
	values := url.Values{}
	values.Set("mode", "subscription")
	values.Set("success_url", successURL)
	values.Set("cancel_url", cancelURL)
	values.Set("line_items[0][price]", priceID)
	values.Set("line_items[0][quantity]", "1")
	values.Set("client_reference_id", userID)
	values.Set("metadata[user_id]", userID)
	values.Set("metadata[plan_id]", planID)
	values.Set("subscription_data[metadata][user_id]", userID)
	values.Set("subscription_data[metadata][plan_id]", planID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.stripe.com/v1/checkout/sessions", strings.NewReader(values.Encode()))
	if err != nil {
		return SubscriptionCheckoutResult{}, err
	}
	req.SetBasicAuth(secret, "")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Idempotency-Key", "ghostwalllet-sub-"+userID+"-"+planID)
	res, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return SubscriptionCheckoutResult{}, err
	}
	defer res.Body.Close()
	var body stripeSubscriptionSessionResponse
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return SubscriptionCheckoutResult{}, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return SubscriptionCheckoutResult{}, fmt.Errorf("Stripe error: %s", body.Error.Message)
	}
	if body.ID == "" || body.URL == "" {
		return SubscriptionCheckoutResult{}, errors.New("Stripe returned an incomplete checkout session")
	}
	return SubscriptionCheckoutResult{SessionID: body.ID, URL: body.URL}, nil
}

func CreatePortalSession(ctx context.Context, secret, customerID, returnURL string) (SubscriptionCheckoutResult, error) {
	if !strings.HasPrefix(secret, "sk_test_") {
		return SubscriptionCheckoutResult{}, errors.New("Stripe test-mode secret key is missing or is not a test key")
	}
	if strings.TrimSpace(customerID) == "" {
		return SubscriptionCheckoutResult{}, errors.New("No Stripe customer is associated with this subscription")
	}
	values := url.Values{}
	values.Set("customer", customerID)
	values.Set("return_url", returnURL)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.stripe.com/v1/billing_portal/sessions", strings.NewReader(values.Encode()))
	if err != nil {
		return SubscriptionCheckoutResult{}, err
	}
	req.SetBasicAuth(secret, "")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return SubscriptionCheckoutResult{}, err
	}
	defer res.Body.Close()
	var body stripeSubscriptionSessionResponse
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return SubscriptionCheckoutResult{}, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return SubscriptionCheckoutResult{}, fmt.Errorf("Stripe error: %s", body.Error.Message)
	}
	if body.URL == "" {
		return SubscriptionCheckoutResult{}, errors.New("Stripe returned an incomplete portal session")
	}
	return SubscriptionCheckoutResult{URL: body.URL}, nil
}

func VerifyWebhook(payload []byte, signatureHeader, secret string, now time.Time) error {
	if secret == "" {
		return errors.New("Stripe webhook secret is not configured")
	}
	var timestamp string
	var signatures []string
	for _, part := range strings.Split(signatureHeader, ",") {
		pair := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(pair) != 2 {
			continue
		}
		switch pair[0] {
		case "t":
			timestamp = pair[1]
		case "v1":
			signatures = append(signatures, pair[1])
		}
	}
	if timestamp == "" || len(signatures) == 0 {
		return errors.New("invalid Stripe-Signature header")
	}
	ts, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return errors.New("invalid Stripe signature timestamp")
	}
	if delta := now.Sub(time.Unix(ts, 0)); delta > 5*time.Minute || delta < -5*time.Minute {
		return errors.New("Stripe signature timestamp outside tolerance")
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = io.WriteString(mac, timestamp+".")
	_, _ = mac.Write(payload)
	expected := hex.EncodeToString(mac.Sum(nil))
	for _, sig := range signatures {
		provided, err := hex.DecodeString(sig)
		if err == nil {
			want, _ := hex.DecodeString(expected)
			if hmac.Equal(provided, want) {
				return nil
			}
		}
	}
	return errors.New("Stripe webhook signature verification failed")
}
