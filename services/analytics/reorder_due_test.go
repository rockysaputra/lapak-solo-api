package analytics

import (
	"fmt"
	"testing"
	"time"

	"gorm.io/gorm"
)

// seedOrderForCustomer inserts an order linked to a customer (unlike funnel
// test's seedOrder, which leaves customer_id null) with an explicit created_at,
// and returns its id for use as a reorder_links.source_order_id FK.
func seedOrderForCustomer(t *testing.T, tx *gorm.DB, tenantID, customerID, orderNumber, status string, createdAt time.Time) string {
	t.Helper()
	var id string
	if err := tx.Raw(`
		INSERT INTO orders (tenant_id, customer_id, order_number, buyer_name, buyer_phone,
		                    subtotal_amount, total_amount, status, created_at)
		VALUES (?, ?, ?, 'Buyer', '+620000000000', 50000, 50000, ?::order_status, ?)
		RETURNING id::text`,
		tenantID, customerID, orderNumber, status, createdAt,
	).Scan(&id).Error; err != nil {
		t.Fatalf("seed order %s: %v", orderNumber, err)
	}
	return id
}

func TestGetReorderDue(t *testing.T) {
	tx := testTx(t)
	svc := NewService(tx)
	tenantID := seedTenant(t, tx)
	now := time.Now()

	cOld := seedCustomer(t, tx, tenantID, "Old", "+6281100000101")   // 40d ago -> due, most overdue
	cMid := seedCustomer(t, tx, tenantID, "Mid", "+6281100000102")   // 35d ago -> due
	cNew := seedCustomer(t, tx, tenantID, "New", "+6281100000103")   // 5d ago  -> not due at 30
	cPend := seedCustomer(t, tx, tenantID, "Pend", "+6281100000104") // only non-fulfillable -> excluded

	oldOrder := seedOrderForCustomer(t, tx, tenantID, cOld, "RD-OLD", "COMPLETED", now.AddDate(0, 0, -40))
	seedOrderForCustomer(t, tx, tenantID, cMid, "RD-MID", "PAID", now.AddDate(0, 0, -35))
	seedOrderForCustomer(t, tx, tenantID, cNew, "RD-NEW", "PAID", now.AddDate(0, 0, -5))
	seedOrderForCustomer(t, tx, tenantID, cPend, "RD-PEND", "PENDING_PAYMENT", now.AddDate(0, 0, -50))

	// Old was nudged 3 days ago (link's source FK is its own 40d order, so it
	// does not introduce a newer fulfillable order that would reset due-ness).
	seedLink(t, tx, tenantID, cOld, oldOrder, now.AddDate(0, 0, -3), nil)

	due, err := svc.GetReorderDue(tenantID, 30)
	if err != nil {
		t.Fatalf("GetReorderDue: %v", err)
	}

	if len(due) != 2 {
		t.Fatalf("len(due) = %d, want 2 (Old+Mid; New too recent, Pend not fulfillable)", len(due))
	}
	// Most-overdue first: Old (40d) before Mid (35d).
	if due[0].CustomerID != cOld || due[1].CustomerID != cMid {
		t.Fatalf("order = [%s,%s], want most-overdue-first [Old=%s, Mid=%s]",
			due[0].CustomerID, due[1].CustomerID, cOld, cMid)
	}
	if due[0].DaysSince < 39 || due[0].DaysSince > 41 {
		t.Errorf("Old DaysSince = %d, want ~40", due[0].DaysSince)
	}
	if due[0].TotalOrders != 1 {
		t.Errorf("Old TotalOrders = %d, want 1", due[0].TotalOrders)
	}
	if due[0].LastNudgedAt == nil {
		t.Error("Old LastNudgedAt = nil, want set (was nudged 3d ago)")
	}
	if due[1].LastNudgedAt != nil {
		t.Errorf("Mid LastNudgedAt = %v, want nil (never nudged)", due[1].LastNudgedAt)
	}
}

func seedProduct(t *testing.T, tx *gorm.DB, tenantID, name string, cycleDays *int) string {
	t.Helper()
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	var id string
	if err := tx.Raw(`
		INSERT INTO products (tenant_id, name, slug, price, status, reorder_cycle_days)
		VALUES (?, ?, ?, 50000, 'ACTIVE', ?) RETURNING id::text`,
		tenantID, name, name+"-"+suffix, cycleDays,
	).Scan(&id).Error; err != nil {
		t.Fatalf("seed product %s: %v", name, err)
	}
	return id
}

func seedItem(t *testing.T, tx *gorm.DB, tenantID, orderID, productID string) {
	t.Helper()
	if err := tx.Exec(`
		INSERT INTO order_items (tenant_id, order_id, product_id, product_name, quantity, unit_price, total_price)
		VALUES (?, ?, ?, 'Item', 1, 50000, 50000)`,
		tenantID, orderID, productID,
	).Error; err != nil {
		t.Fatalf("seed item: %v", err)
	}
}

// TestGetReorderDue_PerProductCycle isolates the per-product cycle logic by
// passing a large flat fallback (365d) so ONLY a configured product cycle can
// make a 35-day-old order due.
func TestGetReorderDue_PerProductCycle(t *testing.T) {
	tx := testTx(t)
	svc := NewService(tx)
	tenantID := seedTenant(t, tx)
	now := time.Now()
	d30, d60, d90 := 30, 60, 90

	cFast := seedCustomer(t, tx, tenantID, "Fast", "+6281100000201")   // product cycle 30 -> due (35>30)
	cSlow := seedCustomer(t, tx, tenantID, "Slow", "+6281100000202")   // product cycle 60 -> not due (35<60)
	cMixed := seedCustomer(t, tx, tenantID, "Mixed", "+6281100000203") // cycles 90+30 -> min 30 -> due
	cNone := seedCustomer(t, tx, tenantID, "None", "+6281100000204")   // no cycle -> fallback 365 -> not due

	pFast := seedProduct(t, tx, tenantID, "serum", &d30)
	pSlow := seedProduct(t, tx, tenantID, "cleanser", &d60)
	pSlow2 := seedProduct(t, tx, tenantID, "toner", &d90)
	pNone := seedProduct(t, tx, tenantID, "plain", nil)

	o35 := now.AddDate(0, 0, -35)
	oFast := seedOrderForCustomer(t, tx, tenantID, cFast, "PC-FAST", "PAID", o35)
	seedItem(t, tx, tenantID, oFast, pFast)
	oSlow := seedOrderForCustomer(t, tx, tenantID, cSlow, "PC-SLOW", "PAID", o35)
	seedItem(t, tx, tenantID, oSlow, pSlow)
	oMixed := seedOrderForCustomer(t, tx, tenantID, cMixed, "PC-MIX", "PAID", o35)
	seedItem(t, tx, tenantID, oMixed, pSlow2)
	seedItem(t, tx, tenantID, oMixed, pFast) // adds the 30-day item -> min cycle 30
	oNone := seedOrderForCustomer(t, tx, tenantID, cNone, "PC-NONE", "PAID", o35)
	seedItem(t, tx, tenantID, oNone, pNone)

	due, err := svc.GetReorderDue(tenantID, 365)
	if err != nil {
		t.Fatalf("GetReorderDue: %v", err)
	}

	got := map[string]int{}
	for _, d := range due {
		got[d.CustomerID] = d.CycleDays
	}
	if len(due) != 2 {
		t.Fatalf("len(due) = %d, want 2 (Fast+Mixed). got=%v", len(due), got)
	}
	if _, ok := got[cFast]; !ok {
		t.Errorf("Fast missing from due (cycle 30, 35d old)")
	}
	if _, ok := got[cMixed]; !ok {
		t.Errorf("Mixed missing from due (min cycle 30)")
	}
	if _, ok := got[cSlow]; ok {
		t.Errorf("Slow should NOT be due (cycle 60 > 35d)")
	}
	if _, ok := got[cNone]; ok {
		t.Errorf("None should NOT be due (no cycle -> fallback 365)")
	}
	if got[cFast] != 30 || got[cMixed] != 30 {
		t.Errorf("cycleDays: Fast=%d Mixed=%d, want both 30", got[cFast], got[cMixed])
	}
}
