package analytics

import (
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
