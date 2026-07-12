package shipping

import (
	"fmt"
	"testing"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"lapak-solo/api-go/internal/config"
)

func testTx(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := "postgres://postgres:postgres@localhost:5432/lapak_solo"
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

// TestRatesFallback proves production never serves fake courier rates: with no
// live carrier key configured, the quote is the seller's flat cost (safe), and
// the mock is reachable only via SHIPPING_MOCK=1 (dev).
func TestRatesFallback(t *testing.T) {
	tx := testTx(t)
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	var tenantID string
	if err := tx.Raw(`
		INSERT INTO tenants (slug, subdomain, store_name, flat_shipping_cost, reorder_signing_secret)
		VALUES (?, ?, 'Ship Test', 15000, ?) RETURNING id`,
		"ship-"+suffix, "ship-"+suffix, "sec-"+suffix,
	).Scan(&tenantID).Error; err != nil {
		t.Fatalf("seed tenant: %v", err)
	}

	svc := NewService(tx, &config.Config{}) // no carrier keys
	items := []CartItem{{ProductID: "00000000-0000-0000-0000-000000000000", Quantity: 1}}
	dest := Destination{City: "Jakarta"}

	t.Run("no carrier + no SHIPPING_MOCK -> seller flat cost, never mock", func(t *testing.T) {
		t.Setenv("SHIPPING_MOCK", "")
		opts, err := svc.Rates(tenantID, items, dest)
		if err != nil {
			t.Fatal(err)
		}
		if len(opts) != 1 {
			t.Fatalf("got %d options, want exactly 1 flat option (env=%+v)", len(opts), opts)
		}
		if opts[0].Provider != "flat" || opts[0].Cost != 15000 {
			t.Fatalf("got %+v, want provider=flat cost=15000", opts[0])
		}
	})

	t.Run("SHIPPING_MOCK=1 -> mock courier rates (dev only)", func(t *testing.T) {
		t.Setenv("SHIPPING_MOCK", "1")
		opts, err := svc.Rates(tenantID, items, dest)
		if err != nil {
			t.Fatal(err)
		}
		if len(opts) == 0 {
			t.Fatal("want mock options with SHIPPING_MOCK=1")
		}
		for _, o := range opts {
			if o.Provider != "mock" {
				t.Fatalf("provider = %q, want mock", o.Provider)
			}
		}
	})
}
