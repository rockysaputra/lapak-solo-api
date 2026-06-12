package reorder

import (
	"fmt"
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

type attrFixture struct {
	tenantID   string
	customerID string
	orderID    string
	secret     string
}

// seedAttrBase inserts the minimal FK chain (tenant -> customer -> order)
// inside the test transaction.
func seedAttrBase(t *testing.T, tx *gorm.DB) attrFixture {
	t.Helper()
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	secret := "test-reorder-secret-" + suffix

	var tenantID string
	if err := tx.Raw(`
		INSERT INTO tenants (slug, subdomain, store_name, reorder_signing_secret)
		VALUES (?, ?, ?, ?) RETURNING id::text`,
		"t-"+suffix, "t-"+suffix, "Attr Test Store", secret,
	).Scan(&tenantID).Error; err != nil {
		t.Fatalf("seed tenant: %v", err)
	}

	var customerID string
	if err := tx.Raw(`
		INSERT INTO customers (tenant_id, name, phone)
		VALUES (?, ?, ?) RETURNING id::text`,
		tenantID, "Attr Customer", "+62"+suffix[len(suffix)-10:],
	).Scan(&customerID).Error; err != nil {
		t.Fatalf("seed customer: %v", err)
	}

	var orderID string
	if err := tx.Raw(`
		INSERT INTO orders (tenant_id, customer_id, order_number, buyer_name, buyer_phone,
		                    subtotal_amount, total_amount, status)
		VALUES (?, ?, ?, ?, ?, ?, ?, 'COMPLETED') RETURNING id::text`,
		tenantID, customerID, "ORD-ATTR-1", "Attr Customer", "+62"+suffix[len(suffix)-10:],
		100000, 100000,
	).Scan(&orderID).Error; err != nil {
		t.Fatalf("seed order: %v", err)
	}

	return attrFixture{tenantID: tenantID, customerID: customerID, orderID: orderID, secret: secret}
}

func insertLink(t *testing.T, tx *gorm.DB, fx attrFixture, tokenHash string, expiresAt time.Time, revoked bool) string {
	t.Helper()
	var id string
	if err := tx.Raw(`
		INSERT INTO reorder_links (tenant_id, customer_id, source_order_id, token_hash, expires_at, revoked)
		VALUES (?, ?, ?, ?, ?, ?) RETURNING id::text`,
		fx.tenantID, fx.customerID, fx.orderID, tokenHash, expiresAt, revoked,
	).Scan(&id).Error; err != nil {
		t.Fatalf("seed reorder link: %v", err)
	}
	return id
}

func TestAttributeLink(t *testing.T) {
	tx := testTx(t)
	svc := NewService(tx)
	fx := seedAttrBase(t, tx)
	now := time.Now()

	// Tokens must differ per case (token_hash is globally unique); SignToken's
	// payload embeds Exp in ms, so distinct `now` offsets yield distinct tokens.
	validToken := SignToken(fx.secret, fx.tenantID, fx.customerID, fx.orderID, now)
	validID := insertLink(t, tx, fx, TokenHash(validToken), now.Add(time.Hour), false)

	revokedToken := SignToken(fx.secret, fx.tenantID, fx.customerID, fx.orderID, now.Add(time.Second))
	insertLink(t, tx, fx, TokenHash(revokedToken), now.Add(time.Hour), true)

	// Signature-valid, token-level Exp in the future, but the DB row's
	// expires_at is in the past (e.g. seller revoke-by-expiry).
	dbExpiredToken := signRaw(fx.secret, payload{
		T: fx.tenantID, C: fx.customerID, O: fx.orderID,
		Exp: now.Add(time.Hour).UnixMilli(),
	})
	insertLink(t, tx, fx, TokenHash(dbExpiredToken), now.Add(-time.Hour), false)

	// Valid signature but never stored in reorder_links.
	ghostToken := SignToken(fx.secret, fx.tenantID, fx.customerID, fx.orderID, now.Add(2*time.Second))

	t.Run("valid token returns link id", func(t *testing.T) {
		got := svc.AttributeLink(fx.tenantID, fx.secret, validToken)
		if got == nil {
			t.Fatal("AttributeLink() = nil, want link id")
		}
		if *got != validID {
			t.Fatalf("AttributeLink() = %q, want %q", *got, validID)
		}
	})

	t.Run("foreign tenant arg returns nil", func(t *testing.T) {
		if got := svc.AttributeLink("00000000-0000-0000-0000-000000000000", fx.secret, validToken); got != nil {
			t.Fatalf("AttributeLink() = %q, want nil", *got)
		}
	})

	t.Run("revoked link returns nil", func(t *testing.T) {
		if got := svc.AttributeLink(fx.tenantID, fx.secret, revokedToken); got != nil {
			t.Fatalf("AttributeLink() = %q, want nil", *got)
		}
	})

	t.Run("db expires_at in past returns nil", func(t *testing.T) {
		if got := svc.AttributeLink(fx.tenantID, fx.secret, dbExpiredToken); got != nil {
			t.Fatalf("AttributeLink() = %q, want nil", *got)
		}
	})

	t.Run("valid signature without db row returns nil", func(t *testing.T) {
		if got := svc.AttributeLink(fx.tenantID, fx.secret, ghostToken); got != nil {
			t.Fatalf("AttributeLink() = %q, want nil", *got)
		}
	})
}
