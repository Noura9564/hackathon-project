package store

import (
	"path/filepath"
	"testing"
	"time"
)

func TestAIUsageDeduplicatesRequest(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "billing.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UTC()
	first, err := db.ConsumeAIUsage("anonymous", "request-1", "interpret", "2026-12", now)
	if err != nil {
		t.Fatal(err)
	}
	duplicate, err := db.ConsumeAIUsage("anonymous", "request-1", "interpret", "2026-12", now)
	if err != nil {
		t.Fatal(err)
	}
	used, err := db.CountAIUsage("anonymous", "2026-12")
	if err != nil {
		t.Fatal(err)
	}
	if !first || duplicate || used != 1 {
		t.Fatalf("dedupe failed: first=%v duplicate=%v used=%d", first, duplicate, used)
	}
}

func TestPurchaseFeeRecordedOnce(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "fee.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UTC()
	first, err := db.RecordPurchaseFee("buy-1", 299, "EUR", now)
	if err != nil {
		t.Fatal(err)
	}
	duplicate, err := db.RecordPurchaseFee("buy-1", 299, "EUR", now)
	if err != nil {
		t.Fatal(err)
	}
	if !first || duplicate {
		t.Fatalf("fee dedupe failed: first=%v duplicate=%v", first, duplicate)
	}
}
