// Package cron serves platform maintenance sweeps, guarded by a shared secret
// (X-Cron-Secret header) rather than a user session — meant to be hit by a
// scheduler (system cron, cron-job.org, etc.), not a browser.
package cron

import (
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
	"lapak-solo/api-go/internal/response"
	catalogSvc "lapak-solo/api-go/services/catalog"
	ordersSvc "lapak-solo/api-go/services/orders"
)

type Handler struct {
	svc              *catalogSvc.Service
	orders           *ordersSvc.Service
	secret           string
	orderExpiryHours int
}

func NewHandler(svc *catalogSvc.Service, orders *ordersSvc.Service, secret string, orderExpiryHours int) *Handler {
	return &Handler{svc: svc, orders: orders, secret: secret, orderExpiryHours: orderExpiryHours}
}

// Sweep is idempotent maintenance:
//  1. subscriptions past due_date (still PAID) → OVERDUE
//  2. their ACTIVE tenants → SUSPENDED (storefront goes dark)
//  3. PENDING_PAYMENT orders older than ORDER_EXPIRY_HOURS → EXPIRED + stock restored
//
// Guarded by X-Cron-Secret == CRON_SECRET. If CRON_SECRET is unset, the endpoint
// is disabled (always 401) so it can never run unauthenticated.
func (h *Handler) Sweep(c *fiber.Ctx) error {
	if h.secret == "" || c.Get("X-Cron-Secret") != h.secret {
		return response.Error(c, fiber.StatusUnauthorized, "unauthorized", "invalid cron secret")
	}

	db := h.svc.DB()
	var subsOverdue, tenantsSuspended int64
	if err := db.Transaction(func(tx *gorm.DB) error {
		r1 := tx.Exec(`UPDATE subscriptions SET status='OVERDUE', updated_at=now()
			WHERE due_date IS NOT NULL AND due_date < now() AND status='PAID'`)
		if r1.Error != nil {
			return r1.Error
		}
		subsOverdue = r1.RowsAffected

		r2 := tx.Exec(`UPDATE tenants SET status='SUSPENDED', updated_at=now()
			WHERE status='ACTIVE' AND id IN (
				SELECT tenant_id FROM subscriptions
				WHERE due_date IS NOT NULL AND due_date < now() AND status='OVERDUE')`)
		if r2.Error != nil {
			return r2.Error
		}
		tenantsSuspended = r2.RowsAffected
		return nil
	}); err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}

	ordersExpired, err := h.orders.ExpireStale(h.orderExpiryHours)
	if err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}

	return response.OK(c, fiber.Map{
		"subscriptionsOverdue": subsOverdue,
		"tenantsSuspended":     tenantsSuspended,
		"ordersExpired":        ordersExpired,
	})
}
