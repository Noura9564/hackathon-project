package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("ping sqlite database: %w", err)
	}
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	if err := s.seedProducts(); err != nil {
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
			assistant_message TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL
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
		`CREATE INDEX IF NOT EXISTS idx_products_category ON products(category)`,
		`CREATE INDEX IF NOT EXISTS idx_purchases_created ON purchases(created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_watches_status ON price_watches(status)`,
	}
	for _, stmt := range statements {
		if _, err := s.db.Exec(stmt); err != nil {
			return fmt.Errorf("database migration failed: %w", err)
		}
	}
	return nil
}

func (s *Store) seedProducts() error {
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM products`).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	products := demoProducts()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, p := range products {
		tags, _ := json.Marshal(p.Tags)
		specs, _ := json.Marshal(p.Specs)
		_, err := tx.Exec(`INSERT INTO products(id,name,brand,category,description,price_cents,currency,merchant,availability,rating,review_count,tags_json,specs_json) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			p.ID, p.Name, p.Brand, p.Category, p.Description, p.PriceCents, p.Currency, p.Merchant, p.Availability, p.Rating, p.ReviewCount, string(tags), string(specs))
		if err != nil {
			return fmt.Errorf("seed product %s: %w", p.ID, err)
		}
	}
	return tx.Commit()
}

func demoProducts() []domain.Product {
	return []domain.Product{
		{ID: "p-head-001", Name: "QuietComfort Ultra Headphones", Brand: "Bose", Category: "headphones", Description: "Premium over-ear headphones with adaptive noise cancellation and immersive audio.", PriceCents: 37900, Currency: "EUR", Merchant: "Audio House", Availability: "in_stock", Rating: 4.7, ReviewCount: 1842, Tags: []string{"noise cancelling", "wireless", "over-ear", "travel", "bluetooth"}, Specs: map[string]string{"Battery": "Up to 24 hours", "Connectivity": "Bluetooth 5.3", "Weight": "250 g"}},
		{ID: "p-head-002", Name: "WH-1000XM5 Wireless Headphones", Brand: "Sony", Category: "headphones", Description: "Comfortable wireless headphones with excellent noise cancellation and long battery life.", PriceCents: 28900, Currency: "EUR", Merchant: "Tech Market", Availability: "in_stock", Rating: 4.8, ReviewCount: 2310, Tags: []string{"noise cancelling", "wireless", "over-ear", "travel", "bluetooth"}, Specs: map[string]string{"Battery": "Up to 30 hours", "Connectivity": "Bluetooth 5.2", "Weight": "250 g"}},
		{ID: "p-head-003", Name: "AirPods Pro (2nd generation)", Brand: "Apple", Category: "headphones", Description: "Compact wireless earbuds with active noise cancellation and seamless Apple integration.", PriceCents: 22900, Currency: "EUR", Merchant: "Digital Corner", Availability: "in_stock", Rating: 4.6, ReviewCount: 3105, Tags: []string{"noise cancelling", "wireless", "earbuds", "bluetooth", "portable"}, Specs: map[string]string{"Battery": "Up to 6 hours", "Connectivity": "Bluetooth", "Water resistance": "IPX4"}},
		{ID: "p-head-004", Name: "Tune 770NC", Brand: "JBL", Category: "headphones", Description: "Affordable over-ear headphones with adaptive noise cancelling and foldable design.", PriceCents: 8999, Currency: "EUR", Merchant: "Sound & Co.", Availability: "in_stock", Rating: 4.4, ReviewCount: 876, Tags: []string{"noise cancelling", "wireless", "over-ear", "budget", "bluetooth"}, Specs: map[string]string{"Battery": "Up to 70 hours", "Connectivity": "Bluetooth 5.3", "Weight": "232 g"}},
		{ID: "p-laptop-001", Name: "MacBook Air 13-inch M4", Brand: "Apple", Category: "laptops", Description: "Thin and light laptop with Apple M4 performance and all-day battery life.", PriceCents: 119900, Currency: "EUR", Merchant: "Digital Corner", Availability: "in_stock", Rating: 4.8, ReviewCount: 945, Tags: []string{"laptop", "portable", "programming", "battery", "macos"}, Specs: map[string]string{"Processor": "Apple M4", "Memory": "16 GB", "Storage": "256 GB SSD"}},
		{ID: "p-laptop-002", Name: "ThinkPad E14 Gen 6", Brand: "Lenovo", Category: "laptops", Description: "Business laptop with a durable chassis, comfortable keyboard and upgradeable memory.", PriceCents: 89900, Currency: "EUR", Merchant: "Office Tech", Availability: "in_stock", Rating: 4.5, ReviewCount: 422, Tags: []string{"laptop", "business", "programming", "windows", "durable"}, Specs: map[string]string{"Processor": "Intel Core Ultra 5", "Memory": "16 GB", "Storage": "512 GB SSD"}},
		{ID: "p-laptop-003", Name: "Zenbook 14 OLED", Brand: "ASUS", Category: "laptops", Description: "Compact laptop with a vivid OLED display and modern Intel processor.", PriceCents: 99900, Currency: "EUR", Merchant: "Tech Market", Availability: "limited", Rating: 4.6, ReviewCount: 618, Tags: []string{"laptop", "portable", "oled", "programming", "windows"}, Specs: map[string]string{"Processor": "Intel Core Ultra 7", "Memory": "16 GB", "Storage": "1 TB SSD"}},
		{ID: "p-vac-001", Name: "Roborock Q8 Max+", Brand: "Roborock", Category: "robot vacuums", Description: "Robot vacuum with auto-empty dock, LiDAR navigation and strong suction.", PriceCents: 39900, Currency: "EUR", Merchant: "Home Lab", Availability: "in_stock", Rating: 4.6, ReviewCount: 722, Tags: []string{"robot vacuum", "mapping", "pet hair", "self emptying", "mopping"}, Specs: map[string]string{"Suction": "5,500 Pa", "Navigation": "PreciSense LiDAR", "Dock": "Auto-empty"}},
		{ID: "p-vac-002", Name: "Roomba Combo Essential", Brand: "iRobot", Category: "robot vacuums", Description: "Simple robot vacuum and mop for everyday cleaning.", PriceCents: 19900, Currency: "EUR", Merchant: "Home Lab", Availability: "in_stock", Rating: 4.2, ReviewCount: 518, Tags: []string{"robot vacuum", "mopping", "compact", "budget"}, Specs: map[string]string{"Cleaning": "Vacuum and mop", "Navigation": "Smart mapping", "Runtime": "120 minutes"}},
		{ID: "p-watch-001", Name: "Galaxy Watch7 44mm", Brand: "Samsung", Category: "smartwatches", Description: "Everyday smartwatch with fitness tracking, health insights and bright display.", PriceCents: 23900, Currency: "EUR", Merchant: "Tech Market", Availability: "in_stock", Rating: 4.5, ReviewCount: 1032, Tags: []string{"smartwatch", "fitness", "android", "gps"}, Specs: map[string]string{"Display": "1.5-inch AMOLED", "Water resistance": "5 ATM", "Compatibility": "Android"}},
		{ID: "p-watch-002", Name: "Apple Watch SE", Brand: "Apple", Category: "smartwatches", Description: "Essential Apple Watch features for activity, notifications and safety.", PriceCents: 24900, Currency: "EUR", Merchant: "Digital Corner", Availability: "in_stock", Rating: 4.6, ReviewCount: 1291, Tags: []string{"smartwatch", "fitness", "ios", "gps"}, Specs: map[string]string{"Display": "Retina OLED", "Water resistance": "50 metres", "Compatibility": "iPhone"}},
		{ID: "p-mouse-001", Name: "MX Master 3S", Brand: "Logitech", Category: "computer accessories", Description: "Ergonomic wireless mouse with precise tracking and quiet clicks.", PriceCents: 8999, Currency: "EUR", Merchant: "Office Tech", Availability: "in_stock", Rating: 4.7, ReviewCount: 2022, Tags: []string{"mouse", "wireless", "ergonomic", "productivity", "bluetooth"}, Specs: map[string]string{"DPI": "8,000", "Battery": "Up to 70 days", "Connectivity": "Bluetooth / USB receiver"}},
		{ID: "p-coffee-001", Name: "Magnifica Evo", Brand: "De’Longhi", Category: "coffee machines", Description: "Automatic espresso machine with one-touch coffee drinks.", PriceCents: 44900, Currency: "EUR", Merchant: "Home Lab", Availability: "in_stock", Rating: 4.4, ReviewCount: 690, Tags: []string{"coffee", "espresso", "automatic", "home"}, Specs: map[string]string{"Pressure": "15 bar", "Drinks": "7 one-touch recipes", "Milk": "Manual frother"}},
	}
}

func (s *Store) ListProducts() ([]domain.Product, error) {
	rows, err := s.db.Query(`SELECT id,name,brand,category,description,price_cents,currency,merchant,availability,rating,review_count,tags_json,specs_json FROM products ORDER BY category,name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.Product, 0)
	for rows.Next() {
		var p domain.Product
		var tags, specs string
		if err := rows.Scan(&p.ID, &p.Name, &p.Brand, &p.Category, &p.Description, &p.PriceCents, &p.Currency, &p.Merchant, &p.Availability, &p.Rating, &p.ReviewCount, &tags, &specs); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(tags), &p.Tags)
		_ = json.Unmarshal([]byte(specs), &p.Specs)
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) GetProduct(id string) (domain.Product, error) {
	var p domain.Product
	var tags, specs string
	err := s.db.QueryRow(`SELECT id,name,brand,category,description,price_cents,currency,merchant,availability,rating,review_count,tags_json,specs_json FROM products WHERE id=?`, id).Scan(&p.ID, &p.Name, &p.Brand, &p.Category, &p.Description, &p.PriceCents, &p.Currency, &p.Merchant, &p.Availability, &p.Rating, &p.ReviewCount, &tags, &specs)
	if err != nil {
		return p, err
	}
	_ = json.Unmarshal([]byte(tags), &p.Tags)
	_ = json.Unmarshal([]byte(specs), &p.Specs)
	return p, nil
}

func (s *Store) SaveIntent(v domain.Intent) error {
	keywords, _ := json.Marshal(v.Keywords)
	requirements, _ := json.Marshal(v.Requirements)
	_, err := s.db.Exec(`INSERT INTO intents(id,original_message,category,keywords_json,requirements_json,brand,max_price_cents,currency,status,assistant_message,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET original_message=excluded.original_message,category=excluded.category,keywords_json=excluded.keywords_json,requirements_json=excluded.requirements_json,brand=excluded.brand,max_price_cents=excluded.max_price_cents,currency=excluded.currency,status=excluded.status,assistant_message=excluded.assistant_message,updated_at=excluded.updated_at`,
		v.ID, v.OriginalMessage, v.Category, string(keywords), string(requirements), v.Brand, v.MaxPriceCents, v.Currency, v.Status, v.AssistantMessage, stamp(v.CreatedAt), stamp(v.UpdatedAt))
	return err
}

func (s *Store) GetIntent(id string) (domain.Intent, error) {
	var v domain.Intent
	var keywords, requirements, created, updated string
	err := s.db.QueryRow(`SELECT id,original_message,category,keywords_json,requirements_json,brand,max_price_cents,currency,status,assistant_message,created_at,updated_at FROM intents WHERE id=?`, id).Scan(&v.ID, &v.OriginalMessage, &v.Category, &keywords, &requirements, &v.Brand, &v.MaxPriceCents, &v.Currency, &v.Status, &v.AssistantMessage, &created, &updated)
	if err != nil {
		return v, err
	}
	_ = json.Unmarshal([]byte(keywords), &v.Keywords)
	_ = json.Unmarshal([]byte(requirements), &v.Requirements)
	v.CreatedAt = parseStamp(created)
	v.UpdatedAt = parseStamp(updated)
	return v, nil
}

func (s *Store) AddIntentMessage(v domain.IntentMessage) error {
	_, err := s.db.Exec(`INSERT INTO intent_messages(id,intent_id,role,content,created_at) VALUES(?,?,?,?,?)`, v.ID, v.IntentID, v.Role, v.Content, stamp(v.CreatedAt))
	return err
}

func (s *Store) GetIntentMessages(intentID string) ([]domain.IntentMessage, error) {
	rows, err := s.db.Query(`SELECT id,intent_id,role,content,created_at FROM intent_messages WHERE intent_id=? ORDER BY created_at`, intentID)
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

func (s *Store) TriggerPriceWatch(id string, at time.Time) error {
	_, err := s.db.Exec(`UPDATE price_watches SET status='triggered',triggered_at=? WHERE id=? AND status='active'`, stamp(at), id)
	return err
}
func (s *Store) DeletePriceWatch(id string) error {
	_, err := s.db.Exec(`DELETE FROM price_watches WHERE id=?`, id)
	return err
}

func (s *Store) AddNotification(v domain.Notification) error {
	_, err := s.db.Exec(`INSERT INTO notifications(id,title,body,kind,is_read,created_at) VALUES(?,?,?,?,?,?)`, v.ID, v.Title, v.Body, v.Kind, boolInt(v.Read), stamp(v.CreatedAt))
	return err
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
