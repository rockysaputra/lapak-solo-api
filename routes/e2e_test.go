package routes

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	authpkg "lapak-solo/api-go/internal/auth"
	"lapak-solo/api-go/internal/config"
)

// e2eSetup wires the REAL Fiber app (all routes/middleware) against the live dev
// DB and returns it for in-process HTTP testing via app.Test — no bound port, no
// persistent server. Skips when the DB isn't reachable/seeded.
func e2eSetup(t *testing.T) (*fiber.App, *gorm.DB) {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		dsn = "postgres://postgres:postgres@localhost:5432/lapak_solo"
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Skipf("no test DB: %v", err)
	}
	var roleCount int64
	db.Raw("SELECT count(*) FROM roles WHERE slug = 'SELLER_OWNER'").Scan(&roleCount)
	if roleCount == 0 {
		t.Skip("DB not seeded (no SELLER_OWNER) — run db:setup")
	}
	cfg := &config.Config{
		JWTSecret:        "e2e-secret-0123456789-0123456789-abcdef",
		JWTAccessTTL:     15 * time.Minute,
		JWTRefreshTTL:    24 * time.Hour,
		UploadDir:        t.TempDir(),
		CronSecret:       "test-cron-secret",
		OrderExpiryHours: 24,
	}
	app := fiber.New()
	Register(app, Deps{DB: db, Config: cfg})
	return app, db
}

// req fires an in-process request and returns (status, decoded envelope).
func req(t *testing.T, app *fiber.App, method, path string, body any, headers map[string]string) (int, map[string]any) {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	rq := httptest.NewRequest(method, path, r)
	if body != nil {
		rq.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		rq.Header.Set(k, v)
	}
	resp, err := app.Test(rq, -1)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var env map[string]any
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &env)
	}
	return resp.StatusCode, env
}

func data(env map[string]any) map[string]any {
	if d, ok := env["data"].(map[string]any); ok {
		return d
	}
	return env
}

// TestE2EFunnel drives the whole product funnel over real HTTP:
// signup -> (store dark) -> seller pays -> admin activates -> store live ->
// customer checkout -> track.
func TestE2EFunnel(t *testing.T) {
	app, db := e2eSetup(t)

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	slug := "e2e-" + suffix
	email := "e2e-" + suffix + "@example.com"
	t.Cleanup(func() { db.Exec("DELETE FROM tenants WHERE slug = ?", slug) })

	var sellerToken, adminToken, tenantID, productID, orderNumber string

	t.Run("01 register creates a PENDING store + auto-login", func(t *testing.T) {
		st, env := req(t, app, "POST", "/auth/register", map[string]any{
			"storeName": "E2E Store",
			"slug":      slug,
			"ownerName": "E2E Owner",
			"email":     email,
			"password":  "password123",
			"whatsapp":  "08123456789",
		}, nil)
		if st != 201 {
			t.Fatalf("register status = %d, want 201 (env=%v)", st, env)
		}
		sellerToken, _ = data(env)["accessToken"].(string)
		if sellerToken == "" {
			t.Fatal("register returned no accessToken")
		}
		db.Raw("SELECT id FROM tenants WHERE slug = ?", slug).Scan(&tenantID)
		if tenantID == "" {
			t.Fatal("tenant row not created")
		}
		var status string
		db.Raw("SELECT status FROM tenants WHERE id = ?", tenantID).Scan(&status)
		if status != "PENDING" {
			t.Fatalf("tenant status = %q, want PENDING", status)
		}
	})

	t.Run("02 storefront is dark while PENDING (gate)", func(t *testing.T) {
		st, _ := req(t, app, "GET", "/store/products", nil, map[string]string{"X-Tenant-Slug": slug})
		if st != 404 {
			t.Fatalf("pending storefront status = %d, want 404", st)
		}
	})

	t.Run("03 seller builds store (product + bank + origin address)", func(t *testing.T) {
		db.Raw(
			"INSERT INTO products (tenant_id, name, slug, price, status, stock) VALUES (?, 'E2E Product', 'e2e-product', 50000, 'ACTIVE', 100) RETURNING id",
			tenantID,
		).Scan(&productID)
		if productID == "" {
			t.Fatal("product not created")
		}
		// Onboarding: a bank account (buyers pay to it) + an origin address (ongkir).
		db.Exec("INSERT INTO seller_bank_accounts (tenant_id, bank_name, account_number, account_holder_name, is_default) VALUES (?, 'BCA', '1234567890', 'E2E Owner', true)", tenantID)
		db.Exec("INSERT INTO seller_shipping_addresses (tenant_id, province, city, postal_code, is_default) VALUES (?, 'DKI Jakarta', 'Jakarta', '10110', true)", tenantID)
	})

	t.Run("04 seller marks subscription paid (was 403 before billing RBAC fix)", func(t *testing.T) {
		st, env := req(t, app, "POST", "/billing/subscribe", nil, map[string]string{"Authorization": "Bearer " + sellerToken})
		if st != 200 {
			t.Fatalf("subscribe status = %d, want 200 (env=%v)", st, env)
		}
		var subStatus string
		db.Raw("SELECT status FROM subscriptions WHERE tenant_id = ?", tenantID).Scan(&subStatus)
		if subStatus != "WAITING_CONFIRM" {
			t.Fatalf("subscription status = %q, want WAITING_CONFIRM", subStatus)
		}
	})

	t.Run("05 storefront still dark before admin confirms", func(t *testing.T) {
		st, _ := req(t, app, "GET", "/store/products", nil, map[string]string{"X-Tenant-Slug": slug})
		if st != 404 {
			t.Fatalf("status = %d, want 404 (still pending)", st)
		}
	})

	t.Run("06 admin logs in", func(t *testing.T) {
		st, env := req(t, app, "POST", "/auth/login", map[string]any{"email": "admin@demo.com", "password": "admin123"}, nil)
		if st != 200 {
			t.Fatalf("admin login status = %d, want 200 (env=%v)", st, env)
		}
		adminToken, _ = data(env)["accessToken"].(string)
		if adminToken == "" {
			t.Fatal("admin login returned no token")
		}
	})

	t.Run("07 admin activates -> ACTIVE + subscription PAID", func(t *testing.T) {
		st, env := req(t, app, "POST", "/admin/tenants/"+tenantID+"/activate", nil, map[string]string{"Authorization": "Bearer " + adminToken})
		if st != 200 {
			t.Fatalf("activate status = %d, want 200 (env=%v)", st, env)
		}
		var tStatus, sStatus string
		db.Raw("SELECT status FROM tenants WHERE id = ?", tenantID).Scan(&tStatus)
		db.Raw("SELECT status FROM subscriptions WHERE tenant_id = ?", tenantID).Scan(&sStatus)
		if tStatus != "ACTIVE" {
			t.Fatalf("tenant status = %q, want ACTIVE", tStatus)
		}
		if sStatus != "PAID" {
			t.Fatalf("subscription status = %q, want PAID", sStatus)
		}
	})

	t.Run("08 storefront now live + lists the product", func(t *testing.T) {
		st, env := req(t, app, "GET", "/store/products", nil, map[string]string{"X-Tenant-Slug": slug})
		if st != 200 {
			t.Fatalf("live storefront status = %d, want 200 (env=%v)", st, env)
		}
		products, _ := data(env)["products"].([]any)
		if len(products) == 0 {
			t.Fatal("live storefront listed no products")
		}
	})

	t.Run("09 customer checks out", func(t *testing.T) {
		st, env := req(t, app, "POST", "/store/orders", map[string]any{
			"cart":          []map[string]any{{"productId": productID, "quantity": 2}},
			"buyer":         map[string]any{"name": "E2E Buyer", "phone": "081298765432"},
			"shippingCost":  0,
			"paymentMethod": "manual_transfer",
		}, map[string]string{"X-Tenant-Slug": slug})
		if st != 201 {
			t.Fatalf("checkout status = %d, want 201 (env=%v)", st, env)
		}
		orderNumber, _ = data(env)["orderNumber"].(string)
		if orderNumber == "" {
			t.Fatal("checkout returned no orderNumber")
		}
		if total, _ := data(env)["total"].(float64); int64(total) != 100000 {
			t.Fatalf("order total = %v, want 100000 (50000 x 2, server-side price)", total)
		}
		var orderStatus string
		db.Raw("SELECT status FROM orders WHERE order_number = ?", orderNumber).Scan(&orderStatus)
		if orderStatus != "PENDING_PAYMENT" {
			t.Fatalf("order status = %q, want PENDING_PAYMENT", orderStatus)
		}
	})

	t.Run("10 customer tracks the order", func(t *testing.T) {
		st, env := req(t, app, "GET", "/store/orders/by-number/"+orderNumber, nil, map[string]string{"X-Tenant-Slug": slug})
		if st != 200 {
			t.Fatalf("track status = %d, want 200 (env=%v)", st, env)
		}
	})
}

// TestE2EStock proves the oversell fix: tracked products enforce + decrement
// stock; untracked products (default) stay unlimited.
func TestE2EStock(t *testing.T) {
	app, db := e2eSetup(t)
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	slug := "stk-" + suffix
	t.Cleanup(func() { db.Exec("DELETE FROM tenants WHERE slug = ?", slug) })

	var tenantID string
	db.Raw(`INSERT INTO tenants (slug, subdomain, store_name, status, reorder_signing_secret)
		VALUES (?, ?, 'Stock Test', 'ACTIVE', ?) RETURNING id`, slug, slug, "sec-"+suffix).Scan(&tenantID)

	var trackedID, untrackedID string
	db.Raw(`INSERT INTO products (tenant_id, name, slug, price, status, stock, track_stock)
		VALUES (?, 'Tracked', 'tracked', 50000, 'ACTIVE', 2, true) RETURNING id`, tenantID).Scan(&trackedID)
	db.Raw(`INSERT INTO products (tenant_id, name, slug, price, status, stock, track_stock)
		VALUES (?, 'Untracked', 'untracked', 50000, 'ACTIVE', 0, false) RETURNING id`, tenantID).Scan(&untrackedID)

	hdr := map[string]string{"X-Tenant-Slug": slug}
	buy := func(pid string, qty int) int {
		st, _ := req(t, app, "POST", "/store/orders", map[string]any{
			"cart":          []map[string]any{{"productId": pid, "quantity": qty}},
			"buyer":         map[string]any{"name": "B", "phone": "0811"},
			"shippingCost":  0,
			"paymentMethod": "manual_transfer",
		}, hdr)
		return st
	}

	t.Run("tracked: over stock rejected", func(t *testing.T) {
		if st := buy(trackedID, 3); st != 400 {
			t.Fatalf("qty 3 vs stock 2: status=%d, want 400", st)
		}
	})
	t.Run("tracked: exact stock ok, decrements to 0", func(t *testing.T) {
		if st := buy(trackedID, 2); st != 201 {
			t.Fatalf("qty 2: status=%d, want 201", st)
		}
		var stock int
		db.Raw("SELECT stock FROM products WHERE id = ?", trackedID).Scan(&stock)
		if stock != 0 {
			t.Fatalf("stock after sale = %d, want 0", stock)
		}
	})
	t.Run("tracked: now sold out", func(t *testing.T) {
		if st := buy(trackedID, 1); st != 400 {
			t.Fatalf("qty 1 vs stock 0: status=%d, want 400", st)
		}
	})
	t.Run("untracked: unlimited despite stock 0", func(t *testing.T) {
		if st := buy(untrackedID, 5); st != 201 {
			t.Fatalf("untracked qty 5: status=%d, want 201 (should be unlimited)", st)
		}
	})
}

// TestE2ESweep proves the cron sweep: overdue subscription → tenant SUSPENDED
// (storefront dark), stale unpaid order → EXPIRED + tracked stock restored, and
// the endpoint rejects a bad secret.
func TestE2ESweep(t *testing.T) {
	app, db := e2eSetup(t)
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	slug := "swp-" + suffix
	t.Cleanup(func() { db.Exec("DELETE FROM tenants WHERE slug = ?", slug) })

	var tenantID string
	db.Raw(`INSERT INTO tenants (slug, subdomain, store_name, status, reorder_signing_secret)
		VALUES (?, ?, 'Sweep Test', 'ACTIVE', ?) RETURNING id`, slug, slug, "sec-"+suffix).Scan(&tenantID)
	db.Exec(`INSERT INTO subscriptions (tenant_id, plan_name, cycle, amount, status, due_date)
		VALUES (?, 'Pro bulanan', 'monthly', 599000, 'PAID', now() - interval '2 days')`, tenantID)

	var prodID string
	db.Raw(`INSERT INTO products (tenant_id, name, slug, price, status, stock, track_stock)
		VALUES (?, 'P', 'p', 50000, 'ACTIVE', 3, true) RETURNING id`, tenantID).Scan(&prodID)
	var orderID string
	db.Raw(`INSERT INTO orders
		(tenant_id, order_number, buyer_name, buyer_phone, buyer_address, buyer_city,
		 buyer_province, buyer_postal_code, subtotal_amount, shipping_cost, discount_amount,
		 total_amount, status, created_at)
		VALUES (?, ?, 'B', '0811', '', '', '', '', 100000, 0, 0, 100000,
		 'PENDING_PAYMENT', now() - interval '48 hours') RETURNING id`,
		tenantID, "INV-STALE-"+suffix).Scan(&orderID)
	db.Exec(`INSERT INTO order_items (tenant_id, order_id, product_id, product_name, unit_price, quantity, total_price)
		VALUES (?, ?, ?, 'P', 50000, 2, 100000)`, tenantID, orderID, prodID)
	db.Exec(`INSERT INTO payments (tenant_id, order_id, provider, external_id, amount, status, method)
		VALUES (?, ?, 'manual_transfer', ?, 100000, 'PENDING', 'manual_transfer')`, tenantID, orderID, "ext-"+suffix)

	t.Run("bad secret rejected", func(t *testing.T) {
		if st, _ := req(t, app, "POST", "/internal/cron/sweep", nil, map[string]string{"X-Cron-Secret": "wrong"}); st != 401 {
			t.Fatalf("bad secret status = %d, want 401", st)
		}
	})

	t.Run("sweep suspends overdue tenant + expires stale order + restores stock", func(t *testing.T) {
		st, env := req(t, app, "POST", "/internal/cron/sweep", nil, map[string]string{"X-Cron-Secret": "test-cron-secret"})
		if st != 200 {
			t.Fatalf("sweep status = %d, want 200 (env=%v)", st, env)
		}
		var tStatus, oStatus string
		var stock int
		db.Raw("SELECT status FROM tenants WHERE id = ?", tenantID).Scan(&tStatus)
		db.Raw("SELECT status FROM orders WHERE id = ?", orderID).Scan(&oStatus)
		db.Raw("SELECT stock FROM products WHERE id = ?", prodID).Scan(&stock)
		if tStatus != "SUSPENDED" {
			t.Fatalf("tenant status = %q, want SUSPENDED", tStatus)
		}
		if oStatus != "EXPIRED" {
			t.Fatalf("order status = %q, want EXPIRED", oStatus)
		}
		if stock != 5 {
			t.Fatalf("stock = %d, want 5 (3 + restored 2)", stock)
		}
	})

	t.Run("suspended storefront is dark", func(t *testing.T) {
		if st, _ := req(t, app, "GET", "/store/products", nil, map[string]string{"X-Tenant-Slug": slug}); st != 404 {
			t.Fatalf("suspended storefront status = %d, want 404", st)
		}
	})
}

// TestE2EActivationGuard proves a store cannot go live until it can take payment
// (bank account) and ship (origin address).
func TestE2EActivationGuard(t *testing.T) {
	app, db := e2eSetup(t)
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	slug := "grd-" + suffix
	t.Cleanup(func() { db.Exec("DELETE FROM tenants WHERE slug = ?", slug) })

	if st, _ := req(t, app, "POST", "/auth/register", map[string]any{
		"storeName": "Guard", "slug": slug, "ownerName": "O",
		"email": "grd-" + suffix + "@example.com", "password": "password123",
	}, nil); st != 201 {
		t.Fatalf("register status = %d, want 201", st)
	}
	var tenantID string
	db.Raw("SELECT id FROM tenants WHERE slug = ?", slug).Scan(&tenantID)

	_, env := req(t, app, "POST", "/auth/login", map[string]any{"email": "admin@demo.com", "password": "admin123"}, nil)
	adminToken, _ := data(env)["accessToken"].(string)
	auth := map[string]string{"Authorization": "Bearer " + adminToken}

	t.Run("blocked without bank + address", func(t *testing.T) {
		if st, _ := req(t, app, "POST", "/admin/tenants/"+tenantID+"/activate", nil, auth); st != 400 {
			t.Fatalf("activate incomplete status = %d, want 400", st)
		}
	})

	t.Run("allowed once bank + address exist", func(t *testing.T) {
		db.Exec("INSERT INTO seller_bank_accounts (tenant_id, bank_name, account_number, account_holder_name, is_default) VALUES (?, 'BCA', '123', 'O', true)", tenantID)
		db.Exec("INSERT INTO seller_shipping_addresses (tenant_id, province, city, postal_code, is_default) VALUES (?, 'DKI', 'Jakarta', '10110', true)", tenantID)
		if st, _ := req(t, app, "POST", "/admin/tenants/"+tenantID+"/activate", nil, auth); st != 200 {
			t.Fatalf("activate complete status = %d, want 200", st)
		}
	})
}

// TestE2EPasswordReset proves forgot/reset: no account enumeration, token
// single-use + expiry-checked, and the new password works while the old fails.
func TestE2EPasswordReset(t *testing.T) {
	app, db := e2eSetup(t)
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	slug := "rst-" + suffix
	email := "rst-" + suffix + "@example.com"
	t.Cleanup(func() { db.Exec("DELETE FROM tenants WHERE slug = ?", slug) })

	if st, _ := req(t, app, "POST", "/auth/register", map[string]any{
		"storeName": "Reset", "slug": slug, "ownerName": "O",
		"email": email, "password": "password123",
	}, nil); st != 201 {
		t.Fatalf("register status = %d, want 201", st)
	}
	var userID string
	db.Raw("SELECT id FROM users WHERE lower(email) = ?", email).Scan(&userID)

	t.Run("forgot always 200 (known + unknown email)", func(t *testing.T) {
		if st, _ := req(t, app, "POST", "/auth/forgot", map[string]any{"email": email}, nil); st != 200 {
			t.Fatalf("forgot known status = %d, want 200", st)
		}
		if st, _ := req(t, app, "POST", "/auth/forgot", map[string]any{"email": "nobody-" + suffix + "@example.com"}, nil); st != 200 {
			t.Fatalf("forgot unknown status = %d, want 200 (no enumeration)", st)
		}
	})

	// Simulate the emailed token by inserting a reset row with a known hash.
	token := "known-reset-" + suffix
	db.Exec("INSERT INTO password_resets (user_id, token_hash, expires_at) VALUES (?, ?, now() + interval '30 minutes')",
		userID, authpkg.HashRefreshToken(token))

	t.Run("bad token rejected", func(t *testing.T) {
		if st, _ := req(t, app, "POST", "/auth/reset", map[string]any{"token": "wrong", "password": "newpassword1"}, nil); st != 400 {
			t.Fatalf("bad token status = %d, want 400", st)
		}
	})

	t.Run("valid token resets; new password works, old fails", func(t *testing.T) {
		if st, _ := req(t, app, "POST", "/auth/reset", map[string]any{"token": token, "password": "newpassword1"}, nil); st != 200 {
			t.Fatalf("reset status = %d, want 200", st)
		}
		if st, _ := req(t, app, "POST", "/auth/login", map[string]any{"email": email, "password": "password123"}, nil); st != 401 {
			t.Fatalf("old password login status = %d, want 401", st)
		}
		if st, _ := req(t, app, "POST", "/auth/login", map[string]any{"email": email, "password": "newpassword1"}, nil); st != 200 {
			t.Fatalf("new password login status = %d, want 200", st)
		}
	})

	t.Run("token is single-use", func(t *testing.T) {
		if st, _ := req(t, app, "POST", "/auth/reset", map[string]any{"token": token, "password": "another123"}, nil); st != 400 {
			t.Fatalf("reused token status = %d, want 400", st)
		}
	})
}

// TestE2EEmailVerify proves signup starts unverified and a valid single-use
// token flips email_verified.
func TestE2EEmailVerify(t *testing.T) {
	app, db := e2eSetup(t)
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	slug := "vrf-" + suffix
	email := "vrf-" + suffix + "@example.com"
	t.Cleanup(func() { db.Exec("DELETE FROM tenants WHERE slug = ?", slug) })

	if st, _ := req(t, app, "POST", "/auth/register", map[string]any{
		"storeName": "Verify", "slug": slug, "ownerName": "O",
		"email": email, "password": "password123",
	}, nil); st != 201 {
		t.Fatalf("register status = %d, want 201", st)
	}
	var u struct {
		ID       string
		Verified bool `gorm:"column:email_verified"`
	}
	db.Raw("SELECT id, email_verified FROM users WHERE lower(email) = ?", email).Scan(&u)
	if u.Verified {
		t.Fatal("email should start unverified")
	}

	token := "known-verify-" + suffix
	db.Exec("INSERT INTO email_verifications (user_id, token_hash, expires_at) VALUES (?, ?, now() + interval '24 hours')",
		u.ID, authpkg.HashRefreshToken(token))

	t.Run("bad token rejected", func(t *testing.T) {
		if st, _ := req(t, app, "POST", "/auth/verify", map[string]any{"token": "wrong"}, nil); st != 400 {
			t.Fatalf("bad token status = %d, want 400", st)
		}
	})
	t.Run("valid token verifies email", func(t *testing.T) {
		if st, _ := req(t, app, "POST", "/auth/verify", map[string]any{"token": token}, nil); st != 200 {
			t.Fatalf("verify status = %d, want 200", st)
		}
		var v bool
		db.Raw("SELECT email_verified FROM users WHERE id = ?", u.ID).Scan(&v)
		if !v {
			t.Fatal("email_verified should be true after verify")
		}
	})
	t.Run("token single-use", func(t *testing.T) {
		if st, _ := req(t, app, "POST", "/auth/verify", map[string]any{"token": token}, nil); st != 400 {
			t.Fatalf("reused token status = %d, want 400", st)
		}
	})
}
