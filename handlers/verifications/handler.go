// Package verifications serves the platform-admin seller-verification queue.
// Ported from the TS backend (src/lib/verifications.ts). Cross-tenant; access
// gated by RBAC (PLATFORM_ADMIN) at the route layer.
package verifications

import (
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"lapak-solo/api-go/internal/response"
	catalogSvc "lapak-solo/api-go/services/catalog"
)

type Handler struct {
	svc *catalogSvc.Service
}

func NewHandler(s *catalogSvc.Service) *Handler { return &Handler{svc: s} }

type verificationRow struct {
	ID            string    `gorm:"column:id" json:"id"`
	TenantID      string    `gorm:"column:tenant_id" json:"tenantId"`
	TenantName    string    `gorm:"column:tenant_name" json:"tenantName"`
	City          *string   `gorm:"column:city" json:"city"`
	OwnerName     *string   `gorm:"column:owner_name" json:"ownerName"`
	Status        string    `gorm:"column:status" json:"status"`
	Documents     *string   `gorm:"column:documents" json:"documents"`
	BankName      *string   `gorm:"column:bank_name" json:"bankName"`
	AccountNumber *string   `gorm:"column:account_number" json:"accountNumber"`
	AccountHolder *string   `gorm:"column:account_holder" json:"accountHolder"`
	SubmittedAt   time.Time `gorm:"column:submitted_at" json:"submittedAt"`
}

func isVStatus(s string) bool { return s == "PENDING" || s == "VERIFIED" || s == "REJECTED" }

// List returns a paged verification queue + status counts.
func (h *Handler) List(c *fiber.Ctx) error {
	page, _ := strconv.Atoi(c.Query("page", "1"))
	pageSize, _ := strconv.Atoi(c.Query("pageSize", "5"))
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 48 {
		pageSize = 5
	}
	db := h.svc.DB()

	where, args := "", []any{}
	if s := c.Query("status"); isVStatus(s) {
		where = " WHERE v.status = ?"
		args = append(args, s)
	}

	rows := []verificationRow{}
	listArgs := append(append([]any{}, args...), pageSize, (page-1)*pageSize)
	if err := db.Raw(`
		SELECT v.id, v.tenant_id, t.store_name AS tenant_name, t.city, v.status,
			v.documents, v.bank_name, v.account_number, v.account_holder, v.submitted_at,
			(SELECT u.name FROM users u WHERE u.tenant_id = v.tenant_id ORDER BY u.created_at ASC LIMIT 1) AS owner_name
		FROM seller_verifications v INNER JOIN tenants t ON t.id = v.tenant_id`+where+`
		ORDER BY v.submitted_at DESC LIMIT ? OFFSET ?`, listArgs...).Scan(&rows).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}

	var total int64
	db.Raw("SELECT count(*) FROM seller_verifications v"+where, args...).Scan(&total)

	var pending, verified, rejected int64
	db.Raw("SELECT count(*) FROM seller_verifications WHERE status = ?", "PENDING").Scan(&pending)
	db.Raw("SELECT count(*) FROM seller_verifications WHERE status = ?", "VERIFIED").Scan(&verified)
	db.Raw("SELECT count(*) FROM seller_verifications WHERE status = ?", "REJECTED").Scan(&rejected)

	return response.OK(c, fiber.Map{
		"verifications": rows, "total": total, "page": page, "pageSize": pageSize,
		"counts": fiber.Map{"pending": pending, "verified": verified, "rejected": rejected, "all": pending + verified + rejected},
	})
}

type verificationDetail struct {
	verificationRow
	Subdomain    string  `gorm:"column:subdomain" json:"subdomain"`
	RejectReason *string `gorm:"column:reject_reason" json:"rejectReason"`
}

type docRow struct {
	ID      string `gorm:"column:id" json:"id"`
	Label   string `gorm:"column:label" json:"label"`
	FileURL string `gorm:"column:file_url" json:"fileUrl"`
}

// Get returns one verification with tenant subdomain, owner, and documents.
func (h *Handler) Get(c *fiber.Ctx) error {
	id := c.Params("id")
	db := h.svc.DB()

	rows := []verificationDetail{}
	if err := db.Raw(`
		SELECT v.id, v.tenant_id, t.store_name AS tenant_name, t.subdomain, t.city, v.status,
			v.documents, v.bank_name, v.account_number, v.account_holder, v.reject_reason, v.submitted_at,
			(SELECT u.name FROM users u WHERE u.tenant_id = v.tenant_id ORDER BY u.created_at ASC LIMIT 1) AS owner_name
		FROM seller_verifications v INNER JOIN tenants t ON t.id = v.tenant_id
		WHERE v.id = ? LIMIT 1`, id).Scan(&rows).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	if len(rows) == 0 {
		return response.Error(c, fiber.StatusNotFound, "not_found", "verification not found")
	}

	docs := []docRow{}
	db.Raw("SELECT id, label, file_url FROM verification_documents WHERE verification_id = ?", id).Scan(&docs)

	// Merge the detail row + docs into one object (FE reads verification.docs).
	out := map[string]any{}
	r := rows[0]
	out["id"] = r.ID
	out["tenantId"] = r.TenantID
	out["tenantName"] = r.TenantName
	out["subdomain"] = r.Subdomain
	out["city"] = r.City
	out["ownerName"] = r.OwnerName
	out["status"] = r.Status
	out["documents"] = r.Documents
	out["bankName"] = r.BankName
	out["accountNumber"] = r.AccountNumber
	out["accountHolder"] = r.AccountHolder
	out["rejectReason"] = r.RejectReason
	out["submittedAt"] = r.SubmittedAt
	out["docs"] = docs
	return response.OK(c, fiber.Map{"verification": out})
}

// Approve marks a verification VERIFIED and sets tenant.verified = true.
func (h *Handler) Approve(c *fiber.Ctx) error {
	id := c.Params("id")
	db := h.svc.DB()

	var tenantID string
	db.Raw(`UPDATE seller_verifications SET status = 'VERIFIED', reviewed_at = now(), updated_at = now()
		WHERE id = ? RETURNING tenant_id`, id).Scan(&tenantID)
	if tenantID != "" {
		db.Exec("UPDATE tenants SET verified = true, updated_at = now() WHERE id = ?", tenantID)
	}
	return response.OK(c, fiber.Map{"ok": true})
}

// Reject marks a verification REJECTED (with optional reason) and clears the badge.
func (h *Handler) Reject(c *fiber.Ctx) error {
	id := c.Params("id")
	var body struct {
		Reason *string `json:"reason"`
	}
	_ = c.BodyParser(&body)
	var reason any
	if body.Reason != nil && strings.TrimSpace(*body.Reason) != "" {
		reason = strings.TrimSpace(*body.Reason)
	}
	db := h.svc.DB()

	var tenantID string
	db.Raw(`UPDATE seller_verifications SET status = 'REJECTED', reject_reason = ?, reviewed_at = now(), updated_at = now()
		WHERE id = ? RETURNING tenant_id`, reason, id).Scan(&tenantID)
	if tenantID != "" {
		db.Exec("UPDATE tenants SET verified = false, updated_at = now() WHERE id = ?", tenantID)
	}
	return response.OK(c, fiber.Map{"ok": true})
}
