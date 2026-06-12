package reorder

import (
	"testing"
	"time"

	"gorm.io/gorm"
)

// readOpenState returns (first_human_open_at, human_open_count) for a link.
func readOpenState(t *testing.T, tx *gorm.DB, tokenHash string) (*time.Time, int) {
	t.Helper()
	var row struct {
		FirstHumanOpenAt *time.Time
		HumanOpenCount   int
	}
	if err := tx.Raw(`
		SELECT first_human_open_at, human_open_count
		FROM reorder_links WHERE token_hash = ?`, tokenHash,
	).Scan(&row).Error; err != nil {
		t.Fatalf("read open state: %v", err)
	}
	return row.FirstHumanOpenAt, row.HumanOpenCount
}

func TestMarkHumanOpen(t *testing.T) {
	tx := testTx(t)
	svc := NewService(tx)
	fx := seedAttrBase(t, tx)
	now := time.Now()

	validToken := SignToken(fx.secret, fx.tenantID, fx.customerID, fx.orderID, now)
	validHash := TokenHash(validToken)
	insertLink(t, tx, fx, validHash, now.Add(time.Hour), false)

	revokedToken := SignToken(fx.secret, fx.tenantID, fx.customerID, fx.orderID, now.Add(time.Second))
	revokedHash := TokenHash(revokedToken)
	insertLink(t, tx, fx, revokedHash, now.Add(time.Hour), true)

	expiredToken := signRaw(fx.secret, payload{
		T: fx.tenantID, C: fx.customerID, O: fx.orderID,
		Exp: now.Add(time.Hour).UnixMilli(),
	})
	expiredHash := TokenHash(expiredToken)
	insertLink(t, tx, fx, expiredHash, now.Add(-time.Hour), false)

	t.Run("first beacon sets timestamp and count", func(t *testing.T) {
		svc.MarkHumanOpen(fx.tenantID, fx.secret, validToken)
		at, n := readOpenState(t, tx, validHash)
		if at == nil {
			t.Fatal("first_human_open_at = nil, want set")
		}
		if n != 1 {
			t.Fatalf("human_open_count = %d, want 1", n)
		}
	})

	t.Run("second beacon increments count, keeps earliest timestamp", func(t *testing.T) {
		first, _ := readOpenState(t, tx, validHash)
		svc.MarkHumanOpen(fx.tenantID, fx.secret, validToken)
		at, n := readOpenState(t, tx, validHash)
		if n != 2 {
			t.Fatalf("human_open_count = %d, want 2", n)
		}
		if !at.Equal(*first) {
			t.Fatalf("first_human_open_at moved: %v -> %v (COALESCE must keep earliest)", first, at)
		}
	})

	t.Run("revoked link is a no-op", func(t *testing.T) {
		svc.MarkHumanOpen(fx.tenantID, fx.secret, revokedToken)
		at, n := readOpenState(t, tx, revokedHash)
		if at != nil || n != 0 {
			t.Fatalf("revoked link mutated: at=%v count=%d", at, n)
		}
	})

	t.Run("db-expired link is a no-op", func(t *testing.T) {
		svc.MarkHumanOpen(fx.tenantID, fx.secret, expiredToken)
		at, n := readOpenState(t, tx, expiredHash)
		if at != nil || n != 0 {
			t.Fatalf("expired link mutated: at=%v count=%d", at, n)
		}
	})

	t.Run("foreign tenant is a no-op", func(t *testing.T) {
		svc.MarkHumanOpen("00000000-0000-0000-0000-000000000000", fx.secret, validToken)
		_, n := readOpenState(t, tx, validHash)
		if n != 2 {
			t.Fatalf("human_open_count = %d after foreign-tenant call, want unchanged 2", n)
		}
	})
}
