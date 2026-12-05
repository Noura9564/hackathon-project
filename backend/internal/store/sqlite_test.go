package store

import (
	"database/sql"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"ghostwallet/backend/internal/domain"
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

func TestIntentAIContextSurvivesLegacyDatabaseMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	legacy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = legacy.Exec(`CREATE TABLE intents (
		id TEXT PRIMARY KEY, original_message TEXT NOT NULL, category TEXT NOT NULL,
		keywords_json TEXT NOT NULL, requirements_json TEXT NOT NULL, brand TEXT NOT NULL,
		max_price_cents INTEGER NOT NULL, currency TEXT NOT NULL, status TEXT NOT NULL,
		assistant_message TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL
	)`)
	if err != nil {
		t.Fatal(err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}

	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	intent := domain.Intent{
		ID: "intent-1", OriginalMessage: "laptop", AIIntent: json.RawMessage(`{"hard_constraints":[{"attribute":"ram_gb","value":32}]}`),
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	if err := db.SaveIntent(intent); err != nil {
		t.Fatal(err)
	}
	got, err := db.GetIntent(intent.ID)
	if err != nil {
		t.Fatal(err)
	}
	if string(got.AIIntent) != string(intent.AIIntent) {
		t.Fatalf("AI intent = %s, want %s", got.AIIntent, intent.AIIntent)
	}
}
