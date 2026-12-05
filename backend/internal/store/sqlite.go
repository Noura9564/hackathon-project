package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ghostwallet/backend/internal/domain"
	_ "modernc.org/sqlite"
)

type Store struct{ db *sql.DB }

func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create database directory: %w", err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite database: %w", err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA foreign_keys=ON`); err != nil {
		db.Close()
		return nil, fmt.Errorf("enable SQLite foreign keys: %w", err)
	}
	if _, err := db.Exec(`PRAGMA busy_timeout=5000`); err != nil {
		db.Close()
		return nil, fmt.Errorf("configure SQLite busy timeout: %w", err)
	}
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("ping sqlite database: %w", err)
	}
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate() error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS products (
			id TEXT PRIMARY KEY, name TEXT NOT NULL, brand TEXT NOT NULL, category TEXT NOT NULL,
			description TEXT NOT NULL, price_cents INTEGER NOT NULL, currency TEXT NOT NULL,
			merchant TEXT NOT NULL, availability TEXT NOT NULL, rating REAL NOT NULL,
			review_count INTEGER NOT NULL, tags_json TEXT NOT NULL, specs_json TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS intents (
			id TEXT PRIMARY KEY, original_message TEXT NOT NULL, category TEXT NOT NULL,
			keywords_json TEXT NOT NULL, requirements_json TEXT NOT NULL, brand TEXT NOT NULL,
			max_price_cents INTEGER NOT NULL, currency TEXT NOT NULL, status TEXT NOT NULL,
			assistant_message TEXT NOT NULL, ai_intent_json TEXT NOT NULL DEFAULT '{}',
			created_at TEXT NOT NULL, updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS intent_messages (
			id TEXT PRIMARY KEY, intent_id TEXT NOT NULL, role TEXT NOT NULL,
			content TEXT NOT NULL, created_at TEXT NOT NULL,
			FOREIGN KEY(intent_id) REFERENCES intents(id)
		)`,
		`CREATE TABLE IF NOT EXISTS purchases (
			id TEXT PRIMARY KEY, intent_id TEXT, product_id TEXT NOT NULL, amount_cents INTEGER NOT NULL,
			currency TEXT NOT NULL, status TEXT NOT NULL, stripe_checkout_session TEXT NOT NULL,
			checkout_url TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
			FOREIGN KEY(product_id) REFERENCES products(id)
		)`,
		`CREATE TABLE IF NOT EXISTS price_watches (
			id TEXT PRIMARY KEY, product_id TEXT NOT NULL, target_price_cents INTEGER NOT NULL,
			currency TEXT NOT NULL, action TEXT NOT NULL, status TEXT NOT NULL,
			created_at TEXT NOT NULL, triggered_at TEXT,
			FOREIGN KEY(product_id) REFERENCES products(id)
		)`,
		`CREATE TABLE IF NOT EXISTS notifications (
			id TEXT PRIMARY KEY, title TEXT NOT NULL, body TEXT NOT NULL, kind TEXT NOT NULL,
			is_read INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS audit_events (
			id TEXT PRIMARY KEY, event_type TEXT NOT NULL, entity_id TEXT NOT NULL,
			payload_json TEXT NOT NULL, created_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS subscriptions (
			user_id TEXT PRIMARY KEY, plan_id TEXT NOT NULL, status TEXT NOT NULL,
			stripe_customer_id TEXT NOT NULL DEFAULT '', stripe_subscription_id TEXT NOT NULL DEFAULT '',
			current_period_start TEXT NOT NULL DEFAULT '', current_period_end TEXT NOT NULL DEFAULT '',
			cancel_at_period_end INTEGER NOT NULL DEFAULT 0, updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS ai_usage (
			id INTEGER PRIMARY KEY AUTOINCREMENT, user_id TEXT NOT NULL,
			request_id TEXT NOT NULL, operation TEXT NOT NULL, period_start TEXT NOT NULL,
			created_at TEXT NOT NULL, UNIQUE(user_id, request_id)
		)`,
		`CREATE TABLE IF NOT EXISTS stripe_webhook_events (
			event_id TEXT PRIMARY KEY, event_type TEXT NOT NULL, processed_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS purchase_fees (
			purchase_id TEXT PRIMARY KEY, fee_cents INTEGER NOT NULL,
			currency TEXT NOT NULL, status TEXT NOT NULL, created_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_products_category ON products(category)`,
		`CREATE INDEX IF NOT EXISTS idx_purchases_created ON purchases(created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_watches_status ON price_watches(status)`,
	}
	for _, stmt := range statements {
		if _, err := s.db.Exec(stmt); err != nil {
			return fmt.Errorf("database migration failed: %w", err)
		}
	}
	alterations := []string{
		`ALTER TABLE products ADD COLUMN product_url TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE products ADD COLUMN image_url TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE products ADD COLUMN source TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE products ADD COLUMN fetched_at TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE purchases ADD COLUMN fee_cents INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE purchases ADD COLUMN fee_currency TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE intents ADD COLUMN ai_intent_json TEXT NOT NULL DEFAULT '{}'`,
	}
	for _, stmt := range alterations {
		if _, err := s.db.Exec(stmt); err != nil {
			if !strings.Contains(strings.ToLower(err.Error()), "duplicate column") {
				return fmt.Errorf("database migration failed: %w", err)
			}
		}
	}
	if _, err := s.db.Exec(`UPDATE products SET source='removed_unverifiable_seed' WHERE source=''`); err != nil {
		return fmt.Errorf("mark unverifiable seeded catalog: %w", err)
	}
	return nil
}

func (s *Store) UpsertProduct(p domain.Product) error {
	tags, err := json.Marshal(p.Tags)
	if err != nil {
		return err
	}
	specs, err := json.Marshal(p.Specs)
	if err != nil {
		return err
	}
	fetchedAt := p.FetchedAt
	if fetchedAt.IsZero() {
		fetchedAt = time.Now().UTC()
	}
	_, err = s.db.Exec(`INSERT INTO products(
		id,name,brand,category,description,price_cents,currency,merchant,availability,rating,review_count,tags_json,specs_json,
		product_url,image_url,source,fetched_at
	) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
	ON CONFLICT(id) DO UPDATE SET
		name=excluded.name,brand=excluded.brand,category=excluded.category,description=excluded.description,
		price_cents=excluded.price_cents,currency=excluded.currency,merchant=excluded.merchant,
		availability=excluded.availability,rating=excluded.rating,review_count=excluded.review_count,
		tags_json=excluded.tags_json,specs_json=excluded.specs_json,product_url=excluded.product_url,
		image_url=excluded.image_url,source=excluded.source,fetched_at=excluded.fetched_at`,
		p.ID, p.Name, p.Brand, p.Category, p.Description, p.PriceCents, p.Currency, p.Merchant, p.Availability,
		p.Rating, p.ReviewCount, string(tags), string(specs), p.ProductURL, p.ImageURL, p.Source, stamp(fetchedAt))
	return err
}

func (s *Store) ListProducts() ([]domain.Product, error) {
	rows, err := s.db.Query(`SELECT id,name,brand,category,description,price_cents,currency,merchant,availability,rating,review_count,tags_json,specs_json,
		product_url,image_url,source,fetched_at FROM products
		WHERE source<>'' AND source<> 'removed_unverifiable_seed'
		ORDER BY category,name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.Product, 0)
	for rows.Next() {
		var p domain.Product
		var tags, specs string
		var fetchedAt string
		if err := rows.Scan(&p.ID, &p.Name, &p.Brand, &p.Category, &p.Description, &p.PriceCents, &p.Currency, &p.Merchant, &p.Availability, &p.Rating, &p.ReviewCount, &tags, &specs,
			&p.ProductURL, &p.ImageURL, &p.Source, &fetchedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(tags), &p.Tags)
		_ = json.Unmarshal([]byte(specs), &p.Specs)
		p.FetchedAt = parseStamp(fetchedAt)
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) GetProduct(id string) (domain.Product, error) {
	var p domain.Product
	var tags, specs, fetchedAt string
	err := s.db.QueryRow(`SELECT id,name,brand,category,description,price_cents,currency,merchant,availability,rating,review_count,tags_json,specs_json,
		product_url,image_url,source,fetched_at FROM products WHERE id=? AND source<>'' AND source<> 'removed_unverifiable_seed'`, id).Scan(&p.ID, &p.Name, &p.Brand, &p.Category, &p.Description, &p.PriceCents, &p.Currency, &p.Merchant, &p.Availability, &p.Rating, &p.ReviewCount, &tags, &specs,
		&p.ProductURL, &p.ImageURL, &p.Source, &fetchedAt)
	if err != nil {
		return p, err
	}
	_ = json.Unmarshal([]byte(tags), &p.Tags)
	_ = json.Unmarshal([]byte(specs), &p.Specs)
	p.FetchedAt = parseStamp(fetchedAt)
	return p, nil
}

func (s *Store) SaveIntent(v domain.Intent) error {
	keywords, _ := json.Marshal(v.Keywords)
	requirements, _ := json.Marshal(v.Requirements)
	aiIntent := v.AIIntent
	if len(aiIntent) == 0 {
		aiIntent = json.RawMessage(`{}`)
	}
	if !json.Valid(aiIntent) {
		return fmt.Errorf("invalid AI intent JSON")
	}
	_, err := s.db.Exec(`INSERT INTO intents(id,original_message,category,keywords_json,requirements_json,brand,max_price_cents,currency,status,assistant_message,ai_intent_json,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET original_message=excluded.original_message,category=excluded.category,keywords_json=excluded.keywords_json,requirements_json=excluded.requirements_json,brand=excluded.brand,max_price_cents=excluded.max_price_cents,currency=excluded.currency,status=excluded.status,assistant_message=excluded.assistant_message,ai_intent_json=excluded.ai_intent_json,updated_at=excluded.updated_at`,
		v.ID, v.OriginalMessage, v.Category, string(keywords), string(requirements), v.Brand, v.MaxPriceCents, v.Currency, v.Status, v.AssistantMessage, string(aiIntent), stamp(v.CreatedAt), stamp(v.UpdatedAt))
	return err
}

func (s *Store) GetIntent(id string) (domain.Intent, error) {
	var v domain.Intent
	var keywords, requirements, aiIntent, created, updated string
	err := s.db.QueryRow(`SELECT id,original_message,category,keywords_json,requirements_json,brand,max_price_cents,currency,status,assistant_message,ai_intent_json,created_at,updated_at FROM intents WHERE id=?`, id).Scan(&v.ID, &v.OriginalMessage, &v.Category, &keywords, &requirements, &v.Brand, &v.MaxPriceCents, &v.Currency, &v.Status, &v.AssistantMessage, &aiIntent, &created, &updated)
	if err != nil {
		return v, err
	}
	_ = json.Unmarshal([]byte(keywords), &v.Keywords)
	_ = json.Unmarshal([]byte(requirements), &v.Requirements)
	v.AIIntent = json.RawMessage(aiIntent)
	v.CreatedAt = parseStamp(created)
	v.UpdatedAt = parseStamp(updated)
	return v, nil
}

func (s *Store) AddIntentMessage(v domain.IntentMessage) error {
	_, err := s.db.Exec(`INSERT INTO intent_messages(id,intent_id,role,content,created_at) VALUES(?,?,?,?,?)`, v.ID, v.IntentID, v.Role, v.Content, stamp(v.CreatedAt))
	return err
}

func (s *Store) GetIntentMessages(intentID string) ([]domain.IntentMessage, error) {
	rows, err := s.db.Query(`SELECT id,intent_id,role,content,created_at FROM intent_messages WHERE intent_id=? ORDER BY created_at,rowid`, intentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.IntentMessage{}
	for rows.Next() {
		var v domain.IntentMessage
		var created string
		if err := rows.Scan(&v.ID, &v.IntentID, &v.Role, &v.Content, &created); err != nil {
			return nil, err
		}
		v.CreatedAt = parseStamp(created)
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) CreatePurchase(v domain.Purchase) error {
	_, err := s.db.Exec(`INSERT INTO purchases(id,intent_id,product_id,amount_cents,currency,status,stripe_checkout_session,checkout_url,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?)`, v.ID, nullString(v.IntentID), v.ProductID, v.AmountCents, v.Currency, v.Status, v.StripeCheckoutSession, v.CheckoutURL, stamp(v.CreatedAt), stamp(v.UpdatedAt))
	return err
}

func (s *Store) GetPurchase(id string) (domain.Purchase, error) {
	var v domain.Purchase
	var intentID, created, updated string
	err := s.db.QueryRow(`SELECT id,COALESCE(intent_id,''),product_id,amount_cents,currency,status,stripe_checkout_session,checkout_url,created_at,updated_at FROM purchases WHERE id=?`, id).Scan(&v.ID, &intentID, &v.ProductID, &v.AmountCents, &v.Currency, &v.Status, &v.StripeCheckoutSession, &v.CheckoutURL, &created, &updated)
	if err != nil {
		return v, err
	}
	v.IntentID = intentID
	v.CreatedAt = parseStamp(created)
	v.UpdatedAt = parseStamp(updated)
	if p, e := s.GetProduct(v.ProductID); e == nil {
		v.ProductName = p.Name
	}
	return v, nil
}

func (s *Store) UpdatePurchase(v domain.Purchase) error {
	_, err := s.db.Exec(`UPDATE purchases SET status=?,stripe_checkout_session=?,checkout_url=?,updated_at=? WHERE id=?`, v.Status, v.StripeCheckoutSession, v.CheckoutURL, stamp(v.UpdatedAt), v.ID)
	return err
}

func (s *Store) MarkPurchasePaid(id, sessionID string, amountCents int64, currency string, feeCents int64, at time.Time) (domain.Purchase, bool, error) {
	purchaseBefore, err := s.GetPurchase(id)
	if err != nil {
		return domain.Purchase{}, false, err
	}
	expectedAmount := purchaseBefore.AmountCents + feeCents
	if amountCents != expectedAmount {
		return domain.Purchase{}, false, fmt.Errorf("Stripe amount mismatch")
	}
	result, err := s.db.Exec(`UPDATE purchases SET status='paid',updated_at=?
		WHERE id=? AND stripe_checkout_session=? AND status='pending_payment'
		AND amount_cents=? AND LOWER(currency)=LOWER(?)`, stamp(at), id, sessionID, purchaseBefore.AmountCents, currency)
	if err != nil {
		return domain.Purchase{}, false, err
	}
	rows, err := result.RowsAffected()
	if err != nil || rows == 0 {
		return domain.Purchase{}, false, err
	}
	_, _ = s.db.Exec(`UPDATE purchases SET fee_cents=?,fee_currency=? WHERE id=?`, feeCents, currency, id)
	if feeCents > 0 {
		_, _ = s.RecordPurchaseFee(id, feeCents, currency, at)
	}
	purchase, err := s.GetPurchase(id)
	if err != nil {
		return domain.Purchase{}, false, err
	}
	return purchase, true, nil
}

func (s *Store) ListPurchases() ([]domain.Purchase, error) {
	rows, err := s.db.Query(`SELECT p.id,COALESCE(p.intent_id,''),p.product_id,pr.name,p.amount_cents,p.currency,p.status,p.stripe_checkout_session,p.checkout_url,p.created_at,p.updated_at FROM purchases p JOIN products pr ON pr.id=p.product_id ORDER BY p.created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Purchase{}
	for rows.Next() {
		var v domain.Purchase
		var created, updated string
		if err := rows.Scan(&v.ID, &v.IntentID, &v.ProductID, &v.ProductName, &v.AmountCents, &v.Currency, &v.Status, &v.StripeCheckoutSession, &v.CheckoutURL, &created, &updated); err != nil {
			return nil, err
		}
		v.CreatedAt = parseStamp(created)
		v.UpdatedAt = parseStamp(updated)
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) CreatePriceWatch(v domain.PriceWatch) error {
	_, err := s.db.Exec(`INSERT INTO price_watches(id,product_id,target_price_cents,currency,action,status,created_at,triggered_at) VALUES(?,?,?,?,?,?,?,NULL)`, v.ID, v.ProductID, v.TargetPriceCents, v.Currency, v.Action, v.Status, stamp(v.CreatedAt))
	return err
}

func (s *Store) GetPriceWatch(id string) (domain.PriceWatch, error) {
	var v domain.PriceWatch
	var created string
	var triggered sql.NullString
	err := s.db.QueryRow(`SELECT w.id,w.product_id,p.name,p.price_cents,w.target_price_cents,w.currency,w.action,w.status,w.created_at,w.triggered_at FROM price_watches w JOIN products p ON p.id=w.product_id WHERE w.id=?`, id).Scan(&v.ID, &v.ProductID, &v.ProductName, &v.CurrentPriceCents, &v.TargetPriceCents, &v.Currency, &v.Action, &v.Status, &created, &triggered)
	if err != nil {
		return v, err
	}
	v.CreatedAt = parseStamp(created)
	if triggered.Valid {
		t := parseStamp(triggered.String)
		v.TriggeredAt = &t
	}
	return v, nil
}

func (s *Store) ListPriceWatches() ([]domain.PriceWatch, error) {
	rows, err := s.db.Query(`SELECT w.id,w.product_id,p.name,p.price_cents,w.target_price_cents,w.currency,w.action,w.status,w.created_at,w.triggered_at FROM price_watches w JOIN products p ON p.id=w.product_id ORDER BY w.created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.PriceWatch{}
	for rows.Next() {
		var v domain.PriceWatch
		var created string
		var triggered sql.NullString
		if err := rows.Scan(&v.ID, &v.ProductID, &v.ProductName, &v.CurrentPriceCents, &v.TargetPriceCents, &v.Currency, &v.Action, &v.Status, &created, &triggered); err != nil {
			return nil, err
		}
		v.CreatedAt = parseStamp(created)
		if triggered.Valid {
			t := parseStamp(triggered.String)
			v.TriggeredAt = &t
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) TriggerPriceWatch(id string, at time.Time) (bool, error) {
	result, err := s.db.Exec(`UPDATE price_watches SET status='triggered',triggered_at=? WHERE id=? AND status='active'`, stamp(at), id)
	if err != nil {
		return false, err
	}
	rows, err := result.RowsAffected()
	return rows > 0, err
}
func (s *Store) CountPriceWatches() (int, error) {
	var count int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM price_watches WHERE status='active'`).Scan(&count)
	return count, err
}
func (s *Store) DeletePriceWatch(id string) (bool, error) {
	result, err := s.db.Exec(`DELETE FROM price_watches WHERE id=?`, id)
	if err != nil {
		return false, err
	}
	rows, err := result.RowsAffected()
	return rows > 0, err
}

func (s *Store) AddNotification(v domain.Notification) error {
	_, err := s.db.Exec(`INSERT INTO notifications(id,title,body,kind,is_read,created_at) VALUES(?,?,?,?,?,?)`, v.ID, v.Title, v.Body, v.Kind, boolInt(v.Read), stamp(v.CreatedAt))
	return err
}
func (s *Store) MarkNotificationRead(id string) (bool, error) {
	result, err := s.db.Exec(`UPDATE notifications SET is_read=1 WHERE id=?`, id)
	if err != nil {
		return false, err
	}
	rows, err := result.RowsAffected()
	return rows > 0, err
}

func (s *Store) ListNotifications() ([]domain.Notification, error) {
	rows, err := s.db.Query(`SELECT id,title,body,kind,is_read,created_at FROM notifications ORDER BY created_at DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Notification{}
	for rows.Next() {
		var v domain.Notification
		var read int
		var created string
		if err := rows.Scan(&v.ID, &v.Title, &v.Body, &v.Kind, &read, &created); err != nil {
			return nil, err
		}
		v.Read = read != 0
		v.CreatedAt = parseStamp(created)
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) GetSubscription(userID string) (domain.Subscription, error) {
	var v domain.Subscription
	var periodStart, periodEnd, updated string
	err := s.db.QueryRow(`SELECT user_id,plan_id,status,stripe_customer_id,stripe_subscription_id,
		current_period_start,current_period_end,cancel_at_period_end,updated_at
		FROM subscriptions WHERE user_id=?`, userID).Scan(
		&v.UserID, &v.PlanID, &v.Status, &v.StripeCustomerID, &v.StripeSubscriptionID,
		&periodStart, &periodEnd, &v.CancelAtPeriodEnd, &updated)
	if err == nil {
		v.CurrentPeriodStart = parseStamp(periodStart)
		v.CurrentPeriodEnd = parseStamp(periodEnd)
		v.UpdatedAt = parseStamp(updated)
	}
	return v, err
}

func (s *Store) UpsertSubscription(v domain.Subscription) error {
	_, err := s.db.Exec(`INSERT INTO subscriptions(
		user_id,plan_id,status,stripe_customer_id,stripe_subscription_id,current_period_start,current_period_end,cancel_at_period_end,updated_at
	) VALUES(?,?,?,?,?,?,?,?,?)
	ON CONFLICT(user_id) DO UPDATE SET plan_id=excluded.plan_id,status=excluded.status,
		stripe_customer_id=excluded.stripe_customer_id,stripe_subscription_id=excluded.stripe_subscription_id,
		current_period_start=excluded.current_period_start,current_period_end=excluded.current_period_end,
		cancel_at_period_end=excluded.cancel_at_period_end,updated_at=excluded.updated_at`,
		v.UserID, v.PlanID, v.Status, v.StripeCustomerID, v.StripeSubscriptionID,
		stampOptional(v.CurrentPeriodStart), stampOptional(v.CurrentPeriodEnd), boolInt(v.CancelAtPeriodEnd), stamp(v.UpdatedAt))
	return err
}

func (s *Store) GetSubscriptionByStripeID(subscriptionID string) (domain.Subscription, error) {
	var v domain.Subscription
	var periodStart, periodEnd, updated string
	err := s.db.QueryRow(`SELECT user_id,plan_id,status,stripe_customer_id,stripe_subscription_id,
		current_period_start,current_period_end,cancel_at_period_end,updated_at
		FROM subscriptions WHERE stripe_subscription_id=?`, subscriptionID).Scan(
		&v.UserID, &v.PlanID, &v.Status, &v.StripeCustomerID, &v.StripeSubscriptionID,
		&periodStart, &periodEnd, &v.CancelAtPeriodEnd, &updated)
	if err == nil {
		v.CurrentPeriodStart = parseStamp(periodStart)
		v.CurrentPeriodEnd = parseStamp(periodEnd)
		v.UpdatedAt = parseStamp(updated)
	}
	return v, err
}

func (s *Store) HasWebhookEvent(eventID string) (bool, error) {
	var count int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM stripe_webhook_events WHERE event_id=?`, eventID).Scan(&count)
	return count > 0, err
}

func (s *Store) RecordWebhookEvent(eventID, eventType string, at time.Time) error {
	_, err := s.db.Exec(`INSERT OR IGNORE INTO stripe_webhook_events(event_id,event_type,processed_at) VALUES(?,?,?)`,
		eventID, eventType, stamp(at))
	return err
}

func (s *Store) CountAIUsage(userID, periodStart string) (int, error) {
	var count int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM ai_usage WHERE user_id=? AND period_start=?`, userID, periodStart).Scan(&count)
	return count, err
}

func (s *Store) ConsumeAIUsage(userID, requestID, operation, periodStart string, at time.Time) (bool, error) {
	result, err := s.db.Exec(`INSERT OR IGNORE INTO ai_usage(user_id,request_id,operation,period_start,created_at) VALUES(?,?,?,?,?)`,
		userID, requestID, operation, periodStart, stamp(at))
	if err != nil {
		return false, err
	}
	rows, err := result.RowsAffected()
	return rows > 0, err
}

func (s *Store) RecordPurchaseFee(purchaseID string, feeCents int64, currency string, at time.Time) (bool, error) {
	result, err := s.db.Exec(`INSERT OR IGNORE INTO purchase_fees(purchase_id,fee_cents,currency,status,created_at) VALUES(?,?,?,?,?)`,
		purchaseID, feeCents, currency, "charged", stamp(at))
	if err != nil {
		return false, err
	}
	rows, err := result.RowsAffected()
	return rows > 0, err
}

func stampOptional(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return stamp(t)
}

func stamp(t time.Time) string {
	if t.IsZero() {
		t = time.Now().UTC()
	}
	return t.UTC().Format(time.RFC3339Nano)
}
func parseStamp(v string) time.Time { t, _ := time.Parse(time.RFC3339Nano, v); return t }
func nullString(v string) any {
	if v == "" {
		return nil
	}
	return v
}
func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
func IsNotFound(err error) bool { return errors.Is(err, sql.ErrNoRows) }
