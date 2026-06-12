package analytics

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"os"
	"testing"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// testTx opens the local dev DB and returns a transaction that is rolled back
// when the test finishes, so the database is never mutated.
func testTx(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		dsn = "postgres://postgres@localhost:5432/lapak_solo"
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Skipf("no test DB: %v", err)
	}
	tx := db.Begin()
	if tx.Error != nil {
		t.Skipf("begin tx: %v", tx.Error)
	}
	t.Cleanup(func() { tx.Rollback() })
	return tx
}

// fakeTokenHash builds a unique 64-char hex value for reorder_links.token_hash
// (globally unique column; the funnel never verifies tokens).
func fakeTokenHash(seed string) string {
	h := sha256.Sum256([]byte(seed + fmt.Sprint(time.Now().UnixNano())))
	return hex.EncodeToString(h[:])
}

func seedTenant(t *testing.T, tx *gorm.DB) string {
	t.Helper()
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	var id string
	if err := tx.Raw(`
		INSERT INTO tenants (slug, subdomain, store_name, reorder_signing_secret)
		VALUES (?, ?, ?, ?) RETURNING id::text`,
		"f-"+suffix, "f-"+suffix, "Funnel Test Store", "funnel-secret-"+suffix,
	).Scan(&id).Error; err != nil {
		t.Fatalf("seed tenant: %v", err)
	}
	return id
}

func seedCustomer(t *testing.T, tx *gorm.DB, tenantID, name, phone string) string {
	t.Helper()
	var id string
	if err := tx.Raw(`
		INSERT INTO customers (tenant_id, name, phone)
		VALUES (?, ?, ?) RETURNING id::text`,
		tenantID, name, phone,
	).Scan(&id).Error; err != nil {
		t.Fatalf("seed customer %s: %v", name, err)
	}
	return id
}

func seedOrder(t *testing.T, tx *gorm.DB, tenantID, orderNumber, status string, reorderLinkID *string) string {
	t.Helper()
	var id string
	if err := tx.Raw(`
		INSERT INTO orders (tenant_id, order_number, buyer_name, buyer_phone,
		                    subtotal_amount, total_amount, status, reorder_link_id)
		VALUES (?, ?, 'Buyer', '+620000000000', 50000, 50000, ?::order_status, ?)
		RETURNING id::text`,
		tenantID, orderNumber, status, reorderLinkID,
	).Scan(&id).Error; err != nil {
		t.Fatalf("seed order %s: %v", orderNumber, err)
	}
	return id
}

// humanOpenAt is the JS-beacon timestamp (reorder_links.first_human_open_at) —
// the funnel's "clicked" signal. nil means previewed-but-no-human-tap.
func seedLink(t *testing.T, tx *gorm.DB, tenantID, customerID, sourceOrderID string, createdAt time.Time, humanOpenAt *time.Time) string {
	t.Helper()
	var id string
	if err := tx.Raw(`
		INSERT INTO reorder_links (tenant_id, customer_id, source_order_id, token_hash,
		                           expires_at, revoked, first_human_open_at, created_at)
		VALUES (?, ?, ?, ?, ?, false, ?, ?) RETURNING id::text`,
		tenantID, customerID, sourceOrderID, fakeTokenHash(customerID),
		createdAt.Add(60*24*time.Hour), humanOpenAt, createdAt,
	).Scan(&id).Error; err != nil {
		t.Fatalf("seed link: %v", err)
	}
	return id
}

func TestGetReorderFunnel(t *testing.T) {
	tx := testTx(t)
	svc := NewService(tx)
	tenantID := seedTenant(t, tx)

	// Distinct customer per link so distinct counts are unambiguous.
	cA := seedCustomer(t, tx, tenantID, "Cust A", "+6281100000001")
	cB := seedCustomer(t, tx, tenantID, "Cust B", "+6281100000002")
	cC := seedCustomer(t, tx, tenantID, "Cust C", "+6281100000003")
	cD := seedCustomer(t, tx, tenantID, "Cust D", "+6281100000004")

	// One shared source order satisfies the reorder_links FK; it has no
	// reorder_link_id, so it never joins into the funnel's orders leg.
	source := seedOrder(t, tx, tenantID, "ORD-SRC", "COMPLETED", nil)

	now := time.Now()

	// Link A: in-window, human beacon fired (clicked), PAID order.
	openedA := now.Add(2 * time.Minute)
	linkA := seedLink(t, tx, tenantID, cA, source, now, &openedA)
	seedOrder(t, tx, tenantID, "ORD-A", "PAID", &linkA)

	// Link B: in-window, only a link-preview crawler fetch (no JS beacon) ->
	// first_human_open_at NULL, NOT clicked.
	seedLink(t, tx, tenantID, cB, source, now, nil)

	// Link C: created 40 days ago (outside the 30d window) with a PAID order
	// created today. Sent-cohort semantics: must not appear in ANY 30d number.
	linkC := seedLink(t, tx, tenantID, cC, source, now.AddDate(0, 0, -40), nil)
	seedOrder(t, tx, tenantID, "ORD-C", "PAID", &linkC)

	// Link D: in-window, never opened, no order.
	seedLink(t, tx, tenantID, cD, source, now, nil)

	f, err := svc.GetReorderFunnel(tenantID, 30)
	if err != nil {
		t.Fatalf("GetReorderFunnel: %v", err)
	}

	if f.LinksCreated != 3 {
		t.Errorf("LinksCreated = %d, want 3 (A,B,D; C is out of window)", f.LinksCreated)
	}
	if f.CustomersNudged != 3 {
		t.Errorf("CustomersNudged = %d, want 3", f.CustomersNudged)
	}
	if f.CustomersClicked != 1 {
		t.Errorf("CustomersClicked = %d, want 1 (B previewed but no human beacon)", f.CustomersClicked)
	}
	if f.OrdersConverted != 1 {
		t.Errorf("OrdersConverted = %d, want 1 (C's order is outside the sent cohort)", f.OrdersConverted)
	}
	if f.OrdersPaid != 1 {
		t.Errorf("OrdersPaid = %d, want 1", f.OrdersPaid)
	}
	if f.CustomersPaid != 1 {
		t.Errorf("CustomersPaid = %d, want 1", f.CustomersPaid)
	}
	if math.Abs(f.ClickRatePct-100.0/3.0) > 0.1 {
		t.Errorf("ClickRatePct = %f, want ~33.3", f.ClickRatePct)
	}
	if math.Abs(f.PaidRatePct-100.0/3.0) > 0.1 {
		t.Errorf("PaidRatePct = %f, want ~33.3", f.PaidRatePct)
	}
	if f.PaidRatePct > 100 {
		t.Errorf("PaidRatePct = %f, must never exceed 100", f.PaidRatePct)
	}

	clamped, err := svc.GetReorderFunnel(tenantID, 9999)
	if err != nil {
		t.Fatalf("GetReorderFunnel(9999): %v", err)
	}
	if clamped.Days != 30 {
		t.Errorf("Days = %d, want 30 (out-of-range days clamps to 30)", clamped.Days)
	}
}
