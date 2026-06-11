// Package disputes serves the platform-admin dispute-mediation queue.
// Ported from the TS backend (src/lib/disputes.ts). Cross-tenant; access gated
// by RBAC (PLATFORM_ADMIN) at the route layer.
package disputes

import (
	"strconv"
	"time"

	"github.com/gofiber/fiber/v2"
	"lapak-solo/api-go/internal/response"
	catalogSvc "lapak-solo/api-go/services/catalog"
)

type Handler struct {
	svc *catalogSvc.Service
}

func NewHandler(s *catalogSvc.Service) *Handler { return &Handler{svc: s} }

type disputeRow struct {
	ID            string    `gorm:"column:id" json:"id"`
	DisputeNumber string    `gorm:"column:dispute_number" json:"disputeNumber"`
	TenantID      string    `gorm:"column:tenant_id" json:"tenantId"`
	TenantName    string    `gorm:"column:tenant_name" json:"tenantName"`
	OrderNumber   *string   `gorm:"column:order_number" json:"orderNumber"`
	BuyerName     string    `gorm:"column:buyer_name" json:"buyerName"`
	Title         string    `gorm:"column:title" json:"title"`
	Description   *string   `gorm:"column:description" json:"description"`
	Amount        int64     `gorm:"column:amount" json:"amount"`
	Status        string    `gorm:"column:status" json:"status"`
	Urgent        bool      `gorm:"column:urgent" json:"urgent"`
	Resolution    *string   `gorm:"column:resolution" json:"resolution"`
	OpenedAt      time.Time `gorm:"column:opened_at" json:"openedAt"`
}

const disputeSelect = `SELECT d.id, d.dispute_number, d.tenant_id, t.store_name AS tenant_name,
	d.order_number, d.buyer_name, d.title, d.description, d.amount, d.status, d.urgent,
	d.resolution, d.opened_at
	FROM disputes d INNER JOIN tenants t ON t.id = d.tenant_id`

func isDStatus(s string) bool { return s == "NEW" || s == "HANDLING" || s == "RESOLVED" }

// List returns a paged dispute queue (urgent first) + status counts.
func (h *Handler) List(c *fiber.Ctx) error {
	page, _ := strconv.Atoi(c.Query("page", "1"))
	pageSize, _ := strconv.Atoi(c.Query("pageSize", "8"))
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 48 {
		pageSize = 8
	}
	db := h.svc.DB()

	where, args := "", []any{}
	if s := c.Query("status"); isDStatus(s) {
		where = " WHERE d.status = ?"
		args = append(args, s)
	}

	rows := []disputeRow{}
	listArgs := append(append([]any{}, args...), pageSize, (page-1)*pageSize)
	if err := db.Raw(disputeSelect+where+
		" ORDER BY d.urgent DESC, d.opened_at DESC LIMIT ? OFFSET ?", listArgs...).Scan(&rows).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}

	var total int64
	db.Raw("SELECT count(*) FROM disputes d"+where, args...).Scan(&total)

	var neu, handling, resolved int64
	db.Raw("SELECT count(*) FROM disputes WHERE status = ?", "NEW").Scan(&neu)
	db.Raw("SELECT count(*) FROM disputes WHERE status = ?", "HANDLING").Scan(&handling)
	db.Raw("SELECT count(*) FROM disputes WHERE status = ?", "RESOLVED").Scan(&resolved)

	return response.OK(c, fiber.Map{
		"disputes": rows, "total": total, "page": page, "pageSize": pageSize,
		"counts": fiber.Map{"neu": neu, "handling": handling, "resolved": resolved, "all": neu + handling + resolved},
	})
}

// Get returns one dispute.
func (h *Handler) Get(c *fiber.Ctx) error {
	rows := []disputeRow{}
	if err := h.svc.DB().Raw(disputeSelect+" WHERE d.id = ? LIMIT 1", c.Params("id")).Scan(&rows).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	if len(rows) == 0 {
		return response.Error(c, fiber.StatusNotFound, "not_found", "dispute not found")
	}
	return response.OK(c, fiber.Map{"dispute": rows[0]})
}

// Act applies a mediation outcome:
//
//	contact -> HANDLING; buyer/seller -> RESOLVED + resolution; resolve -> RESOLVED.
func (h *Handler) Act(c *fiber.Ctx) error {
	id := c.Params("id")
	var body struct {
		Action string `json:"action"`
	}
	if err := c.BodyParser(&body); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "invalid_body", err.Error())
	}
	db := h.svc.DB()

	switch body.Action {
	case "contact":
		db.Exec("UPDATE disputes SET status = 'HANDLING', updated_at = now() WHERE id = ?", id)
	case "buyer":
		db.Exec("UPDATE disputes SET resolution = 'BUYER', status = 'RESOLVED', updated_at = now() WHERE id = ?", id)
	case "seller":
		db.Exec("UPDATE disputes SET resolution = 'SELLER', status = 'RESOLVED', updated_at = now() WHERE id = ?", id)
	case "resolve":
		db.Exec("UPDATE disputes SET status = 'RESOLVED', updated_at = now() WHERE id = ?", id)
	default:
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "invalid action")
	}
	return response.OK(c, fiber.Map{"ok": true})
}
