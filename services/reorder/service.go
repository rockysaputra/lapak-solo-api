package reorder

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
)

const reorderTTL = 60 * 24 * time.Hour // 60 days

// --- Token types ---

type payload struct {
	T   string `json:"t"`   // tenantId
	C   string `json:"c"`   // customerId
	O   string `json:"o"`   // sourceOrderId
	Exp int64  `json:"exp"` // epoch ms
}

// SignToken creates a signed reorder token.
// Format: base64url(payloadJSON).base64url(HMAC-SHA256(payload, secret))
func SignToken(secret string, tenantID, customerID, orderID string, now time.Time) string {
	p := payload{
		T:   tenantID,
		C:   customerID,
		O:   orderID,
		Exp: now.Add(reorderTTL).UnixMilli(),
	}
	body, _ := json.Marshal(p)
	enc := base64.RawURLEncoding.EncodeToString(body)
	sig := tokenHMAC(secret, enc)
	return enc + "." + sig
}

// VerifyToken checks signature + expiry. Returns payload or nil.
func VerifyToken(secret, token string, now time.Time) *payload {
	dot := -1
	for i, c := range token {
		if c == '.' {
			dot = i
			break
		}
	}
	if dot <= 0 {
		return nil
	}
	enc := token[:dot]
	sig := token[dot+1:]

	expected := tokenHMAC(secret, enc)
	if !hmac.Equal([]byte(sig), []byte(expected)) {
		return nil
	}

	raw, err := base64.RawURLEncoding.DecodeString(enc)
	if err != nil {
		return nil
	}
	var p payload
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil
	}
	if p.T == "" || p.C == "" || p.O == "" {
		return nil
	}
	if p.Exp < now.UnixMilli() {
		return nil
	}
	return &p
}

// TokenHash returns SHA-256 hex of the raw token for DB storage.
func TokenHash(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

func tokenHMAC(secret, body string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(body))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// --- DB types ---

type ReorderLink struct {
	ID            string     `gorm:"primaryKey"`
	TenantID      string     `gorm:"column:tenant_id"`
	CustomerID    string     `gorm:"column:customer_id"`
	SourceOrderID string     `gorm:"column:source_order_id"`
	TokenHash     string     `gorm:"column:token_hash"`
	ExpiresAt     time.Time  `gorm:"column:expires_at"`
	Revoked       bool       `gorm:"column:revoked"`
	LastOpenedAt  *time.Time `gorm:"column:last_opened_at"`
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// FirstHumanOpenAt/HumanOpenCount are written only by MarkHumanOpen (the JS
// beacon path), never by Resolve — kept off the struct above so a stray Save
// can't clobber them.

func (ReorderLink) TableName() string { return "reorder_links" }

type orderItemRow struct {
	ProductID   *string `gorm:"column:product_id"`
	ProductName string  `gorm:"column:product_name"`
	Quantity    int     `gorm:"column:quantity"`
	UnitPrice   int64   `gorm:"column:unit_price"`
}

type liveProductRow struct {
	ID     string `gorm:"column:id"`
	Name   string `gorm:"column:name"`
	Price  int64  `gorm:"column:price"`
	Status string `gorm:"column:status"`
	Stock  int    `gorm:"column:stock"`
}

// --- Reconcile types ---

type ReorderLine struct {
	ProductID         string `json:"productId"`
	Name              string `json:"name"`
	Quantity          int    `json:"quantity"`
	UnitPrice         int64  `json:"unitPrice"`
	LineTotal         int64  `json:"lineTotal"`
	PriceChanged      bool   `json:"priceChanged"`
	PreviousUnitPrice int64  `json:"previousUnitPrice"`
}

type DroppedItem struct {
	Name   string `json:"name"`
	Reason string `json:"reason"` // deleted | inactive | out_of_stock
}

type ReconcileResult struct {
	Lines    []ReorderLine `json:"lines"`
	Dropped  []DroppedItem `json:"dropped"`
	Subtotal int64         `json:"subtotal"`
}

// --- Resolved result ---

type ResolvedReorder struct {
	OK     bool            `json:"ok"`
	Result *ReconcileResult `json:"result,omitempty"`
	Reason string          `json:"reason,omitempty"` // invalid | revoked | expired | empty
}

// --- Service ---

type Service struct {
	db *gorm.DB
}

func NewService(db *gorm.DB) *Service {
	return &Service{db: db}
}

// GenerateLink signs a token and stores its hash in reorder_links.
func (s *Service) GenerateLink(tenantID, reorderSecret, customerID, sourceOrderID string) (string, error) {
	token := SignToken(reorderSecret, tenantID, customerID, sourceOrderID, time.Now())
	hash := TokenHash(token)
	expiresAt := time.Now().Add(reorderTTL)

	link := ReorderLink{
		TenantID:      tenantID,
		CustomerID:    customerID,
		SourceOrderID: sourceOrderID,
		TokenHash:     hash,
		ExpiresAt:     expiresAt,
	}
	if err := s.db.Exec(
		`INSERT INTO reorder_links (id, tenant_id, customer_id, source_order_id, token_hash, expires_at, revoked)
		 VALUES (gen_random_uuid(), ?, ?, ?, ?, ?, false)`,
		link.TenantID, link.CustomerID, link.SourceOrderID, link.TokenHash, link.ExpiresAt,
	).Error; err != nil {
		return "", fmt.Errorf("insert reorder link: %w", err)
	}
	return token, nil
}

// Resolve verifies a token, checks the DB, and reconciles the cart.
func (s *Service) Resolve(tenantID, reorderSecret, token string) ResolvedReorder {
	now := time.Now()
	p := VerifyToken(reorderSecret, token, now)
	if p == nil || p.T != tenantID {
		return ResolvedReorder{OK: false, Reason: "invalid"}
	}

	hash := TokenHash(token)
	var link ReorderLink
	if err := s.db.Table("reorder_links").
		Where("tenant_id = ? AND token_hash = ?", tenantID, hash).
		First(&link).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ResolvedReorder{OK: false, Reason: "invalid"}
		}
		return ResolvedReorder{OK: false, Reason: "invalid"}
	}
	if link.Revoked {
		return ResolvedReorder{OK: false, Reason: "revoked"}
	}
	if link.ExpiresAt.Before(now) {
		return ResolvedReorder{OK: false, Reason: "expired"}
	}

	var items []orderItemRow
	s.db.Table("order_items").
		Select("product_id, product_name, quantity, unit_price").
		Where("tenant_id = ? AND order_id = ?", tenantID, p.O).
		Scan(&items)

	if len(items) == 0 {
		return ResolvedReorder{OK: false, Reason: "empty"}
	}

	// Collect product IDs to load live catalog.
	ids := make([]string, 0, len(items))
	for _, it := range items {
		if it.ProductID != nil {
			ids = append(ids, *it.ProductID)
		}
	}

	liveByID := make(map[string]liveProductRow)
	if len(ids) > 0 {
		var rows []liveProductRow
		s.db.Table("products").
			Select("id, name, price, status, stock").
			Where("tenant_id = ? AND id IN ?", tenantID, ids).
			Scan(&rows)
		for _, r := range rows {
			liveByID[r.ID] = r
		}
	}

	result := reconcile(items, liveByID)

	// Update last_opened_at + open_count (best-effort).
	s.db.Table("reorder_links").
		Where("id = ?", link.ID).
		Updates(map[string]any{
			"last_opened_at": now,
			"open_count":     gorm.Expr("open_count + 1"),
		})

	return ResolvedReorder{OK: true, Result: &result}
}

// AttributeLink returns the reorder_links.id for a valid, unexpired, unrevoked
// token belonging to tenantID, else nil. Attribution must never block a
// checkout, so this returns nil on every failure instead of an error.
func (s *Service) AttributeLink(tenantID, secret, token string) *string {
	now := time.Now()
	p := VerifyToken(secret, token, now)
	if p == nil || p.T != tenantID {
		return nil
	}
	var link ReorderLink
	if err := s.db.Table("reorder_links").
		Where("tenant_id = ? AND token_hash = ?", tenantID, TokenHash(token)).
		First(&link).Error; err != nil {
		return nil
	}
	if link.Revoked || link.ExpiresAt.Before(now) {
		return nil
	}
	return &link.ID
}

// MarkHumanOpen records a real human open reported by the reorder page's
// post-hydration JS beacon. WhatsApp/Telegram/FB link-preview crawlers fetch
// the page HTML but never run JS, so they never reach here — this is the
// reliable "clicked" signal the funnel reads, replacing the old time-threshold
// guess. first_human_open_at is set once (COALESCE keeps the earliest);
// human_open_count counts every beacon. Best-effort: any failure is swallowed,
// it must never surface an error to a fire-and-forget beacon.
func (s *Service) MarkHumanOpen(tenantID, secret, token string) {
	now := time.Now()
	p := VerifyToken(secret, token, now)
	if p == nil || p.T != tenantID {
		return
	}
	s.db.Exec(
		`UPDATE reorder_links
		 SET first_human_open_at = COALESCE(first_human_open_at, ?),
		     human_open_count = human_open_count + 1
		 WHERE tenant_id = ? AND token_hash = ? AND revoked = false AND expires_at > ?`,
		now, tenantID, TokenHash(token), now,
	)
}

func reconcile(items []orderItemRow, live map[string]liveProductRow) ReconcileResult {
	lines := make([]ReorderLine, 0)
	dropped := make([]DroppedItem, 0)

	for _, item := range items {
		if item.ProductID == nil {
			dropped = append(dropped, DroppedItem{Name: item.ProductName, Reason: "deleted"})
			continue
		}
		p, ok := live[*item.ProductID]
		if !ok {
			dropped = append(dropped, DroppedItem{Name: item.ProductName, Reason: "deleted"})
			continue
		}
		if p.Status != "ACTIVE" {
			dropped = append(dropped, DroppedItem{Name: p.Name, Reason: "inactive"})
			continue
		}
		lines = append(lines, ReorderLine{
			ProductID:         p.ID,
			Name:              p.Name,
			Quantity:          item.Quantity,
			UnitPrice:         p.Price,
			LineTotal:         p.Price * int64(item.Quantity),
			PriceChanged:      p.Price != item.UnitPrice,
			PreviousUnitPrice: item.UnitPrice,
		})
	}

	var subtotal int64
	for _, l := range lines {
		subtotal += l.LineTotal
	}
	return ReconcileResult{Lines: lines, Dropped: dropped, Subtotal: subtotal}
}
