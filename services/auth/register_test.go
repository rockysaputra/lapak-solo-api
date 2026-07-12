package auth

import (
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"lapak-solo/api-go/internal/config"
)

// TestRegisterSlugify is a pure unit test (no DB) — always runs.
func TestRegisterSlugify(t *testing.T) {
	cases := map[string]string{
		"Glowdara Skincare": "glowdara-skincare",
		"  Toko  ABC  ":     "toko-abc",
		"Café Niké!!":       "caf-nik",
		"UPPER":             "upper",
		"---":               "",
		"Toko_123":          "toko-123",
	}
	for in, want := range cases {
		if got := registerSlugify(in); got != want {
			t.Errorf("registerSlugify(%q) = %q, want %q", in, got, want)
		}
	}
}

// testTx opens the local dev DB and returns a transaction rolled back on
// cleanup, so the database is never mutated. Skips when no DB is reachable.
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

func testService(tx *gorm.DB) *Service {
	return NewService(tx, &config.Config{
		JWTSecret:     "test-secret-0123456789-0123456789-abcdef",
		JWTAccessTTL:  15 * time.Minute,
		JWTRefreshTTL: 24 * time.Hour,
	})
}

func TestRegister(t *testing.T) {
	tx := testTx(t)

	var roleCount int64
	tx.Raw("SELECT count(*) FROM roles WHERE slug = 'SELLER_OWNER'").Scan(&roleCount)
	if roleCount == 0 {
		t.Skip("SELLER_OWNER role not seeded — run db seeds")
	}

	svc := testService(tx)
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	in := RegisterInput{
		StoreName: "Uji Toko " + suffix,
		OwnerName: "Uji Owner",
		Email:     "owner-" + suffix + "@example.com",
		Password:  "password123",
		Whatsapp:  "08123456789",
	}

	t.Run("happy path: pending tenant + owner + subscription + auto-login", func(t *testing.T) {
		access, refresh, user, err := svc.Register(in)
		if err != nil {
			t.Fatalf("Register() error = %v", err)
		}
		if access == "" || refresh == "" {
			t.Fatal("Register() returned empty tokens")
		}
		if user == nil || user.TenantID == "" {
			t.Fatal("Register() returned no session user")
		}
		if user.RoleSlug != "SELLER_OWNER" {
			t.Fatalf("role = %q, want SELLER_OWNER", user.RoleSlug)
		}

		var status string
		tx.Raw("SELECT status FROM tenants WHERE id = ?", user.TenantID).Scan(&status)
		if status != "PENDING" {
			t.Fatalf("tenant status = %q, want PENDING (store must be dark until activated)", status)
		}

		var sub struct {
			Status string
			Amount int64
		}
		tx.Raw("SELECT status, amount FROM subscriptions WHERE tenant_id = ?", user.TenantID).Scan(&sub)
		if sub.Status != "PENDING" {
			t.Fatalf("subscription status = %q, want PENDING", sub.Status)
		}
		if sub.Amount != 599000 {
			t.Fatalf("subscription amount = %d, want 599000", sub.Amount)
		}

		var sessions int64
		tx.Raw("SELECT count(*) FROM sessions WHERE user_id = ?", user.ID).Scan(&sessions)
		if sessions != 1 {
			t.Fatalf("sessions = %d, want 1 (auto-login)", sessions)
		}
	})

	t.Run("duplicate slug rejected", func(t *testing.T) {
		dup := in
		dup.Email = "other-" + suffix + "@example.com" // unique email, same store name -> same slug
		if _, _, _, err := svc.Register(dup); !errors.Is(err, ErrSlugTaken) {
			t.Fatalf("err = %v, want ErrSlugTaken", err)
		}
	})

	t.Run("duplicate email rejected", func(t *testing.T) {
		dup := in
		dup.StoreName = "Toko Lain " + suffix // unique slug, same email
		if _, _, _, err := svc.Register(dup); !errors.Is(err, ErrEmailTaken) {
			t.Fatalf("err = %v, want ErrEmailTaken", err)
		}
	})

	t.Run("invalid input rejected", func(t *testing.T) {
		bad := RegisterInput{StoreName: "", OwnerName: "x", Email: "not-an-email", Password: "short"}
		if _, _, _, err := svc.Register(bad); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("err = %v, want ErrInvalidInput", err)
		}
	})
}
