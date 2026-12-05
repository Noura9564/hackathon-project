package payments

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"testing"
	"time"

	"ghostwallet/backend/internal/domain"
)

func TestVerifyWebhookAcceptsValidSignature(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	payload := []byte(`{"type":"checkout.session.completed"}`)
	secret := "whsec_test_secret"
	timestamp := fmt.Sprintf("%d", now.Unix())
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(timestamp + "."))
	_, _ = mac.Write(payload)
	header := "t=" + timestamp + ",v1=" + hex.EncodeToString(mac.Sum(nil))
	if err := VerifyWebhook(payload, header, secret, now); err != nil {
		t.Fatalf("expected valid signature, got %v", err)
	}
}

func TestVerifyWebhookRejectsInvalidSignature(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	payload := []byte(`{"type":"checkout.session.completed"}`)
	header := fmt.Sprintf("t=%d,v1=deadbeef", now.Unix())
	if err := VerifyWebhook(payload, header, "whsec_test_secret", now); err == nil {
		t.Fatal("expected invalid signature to be rejected")
	}
}

func TestVerifyWebhookRejectsStaleSignature(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	payload := []byte(`{"type":"checkout.session.completed"}`)
	secret := "whsec_test_secret"
	oldTimestamp := fmt.Sprintf("%d", now.Add(-6*time.Minute).Unix())
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(oldTimestamp + "."))
	_, _ = mac.Write(payload)
	header := "t=" + oldTimestamp + ",v1=" + hex.EncodeToString(mac.Sum(nil))
	if err := VerifyWebhook(payload, header, secret, now); err == nil {
		t.Fatal("expected stale signature to be rejected")
	}
}

func TestCreateCheckoutRejectsLiveKey(t *testing.T) {
	_, err := CreateCheckout(
		context.Background(),
		"sk_live_do_not_use",
		"http://localhost:4200/?success",
		"http://localhost:4200/?cancelled",
		domain.Purchase{ID: "purchase-1", AmountCents: 1000, Currency: "EUR"},
		domain.Product{ID: "product-1", Name: "Demo product", Currency: "EUR"},
		299,
	)
	if err == nil {
		t.Fatal("expected live Stripe key to be rejected")
	}
}
