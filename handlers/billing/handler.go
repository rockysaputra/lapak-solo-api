package billing

import (
	"time"

	"github.com/gofiber/fiber/v2"
	"lapak-solo/api-go/internal/model"
	"lapak-solo/api-go/internal/response"
	catalogSvc "lapak-solo/api-go/services/catalog"
)

type Handler struct {
	svc *catalogSvc.Service
}

func NewHandler(s *catalogSvc.Service) *Handler {
	return &Handler{svc: s}
}

// Subscription maps to the subscriptions table.
type Subscription struct {
	ID        string     `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	TenantID  string     `gorm:"column:tenant_id"                               json:"tenantId"`
	Plan      string     `gorm:"column:plan"                                    json:"plan"`
	Status    string     `gorm:"column:status"                                  json:"status"`
	Amount    int64      `gorm:"column:amount"                                  json:"amount"`
	DueDate   *time.Time `gorm:"column:due_date"                                json:"dueDate"`
	CreatedAt time.Time  `json:"createdAt"`
	UpdatedAt time.Time  `json:"updatedAt"`
}

func (h *Handler) Get(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	tenantID := user.TenantID

	var sub Subscription
	if err := h.svc.DB().
		Where("tenant_id = ?", tenantID).
		Order("created_at DESC").
		Limit(1).
		First(&sub).Error; err != nil {
		return response.Error(c, fiber.StatusNotFound, "not_found", "no subscription found")
	}
	return response.OK(c, sub)
}

// Subscribe records the seller's manual subscription payment (beta model: no
// payment gateway). The seller transfers the fee to the platform bank account
// out-of-band, then calls this to mark the subscription WAITING_CONFIRM. A
// PLATFORM_ADMIN then activates the tenant (admin ActivateTenant) after
// confirming the transfer, which flips the store live.
func (h *Handler) Subscribe(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	tenantID := user.TenantID

	res := h.svc.DB().Exec(
		"UPDATE subscriptions SET status = 'WAITING_CONFIRM', payment_method = 'manual_transfer', updated_at = now() WHERE tenant_id = ?",
		tenantID,
	)
	if res.Error != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", res.Error.Error())
	}
	// Older tenants (created before self-serve) may have no subscription row yet.
	if res.RowsAffected == 0 {
		if err := h.svc.DB().Exec(
			"INSERT INTO subscriptions (tenant_id, plan_name, cycle, amount, status, payment_method) VALUES (?, 'Pro bulanan', 'monthly', 599000, 'WAITING_CONFIRM', 'manual_transfer')",
			tenantID,
		).Error; err != nil {
			return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
		}
	}
	return response.OK(c, fiber.Map{"ok": true, "status": "WAITING_CONFIRM"})
}

// ── Platform billing (admin) — ported from TS lib/billing.ts ────────────────

// payingStatuses count toward MRR (non-trial).
var payingStatuses = []string{"PAID", "DUE", "OVERDUE"}

// Stats returns platform billing KPIs: MRR, paying, ARPU, trials, overdue.
func (h *Handler) Stats(c *fiber.Ctx) error {
	db := h.svc.DB()
	var mrr, paying, trialActive, overdue int64
	db.Raw("SELECT coalesce(sum(amount),0) FROM subscriptions WHERE status IN ?", payingStatuses).Scan(&mrr)
	db.Raw("SELECT count(*) FROM subscriptions WHERE status IN ?", payingStatuses).Scan(&paying)
	db.Raw("SELECT count(*) FROM subscriptions WHERE status = ?", "TRIAL").Scan(&trialActive)
	db.Raw("SELECT count(*) FROM subscriptions WHERE status = ?", "OVERDUE").Scan(&overdue)

	var arpu int64
	if paying > 0 {
		arpu = mrr / paying
	}
	return response.OK(c, fiber.Map{"stats": fiber.Map{
		"mrr": mrr, "paying": paying, "arpu": arpu, "trialActive": trialActive, "overdue": overdue,
	}})
}

type subscriptionRow struct {
	ID            string     `gorm:"column:id" json:"id"`
	TenantID      string     `gorm:"column:tenant_id" json:"tenantId"`
	TenantName    string     `gorm:"column:tenant_name" json:"tenantName"`
	PlanName      string     `gorm:"column:plan_name" json:"planName"`
	Cycle         string     `gorm:"column:cycle" json:"cycle"`
	Amount        int64      `gorm:"column:amount" json:"amount"`
	Status        string     `gorm:"column:status" json:"status"`
	DueDate       *time.Time `gorm:"column:due_date" json:"dueDate"`
	PaymentMethod *string    `gorm:"column:payment_method" json:"paymentMethod"`
}

// Subscriptions lists all subscriptions joined with tenant name.
func (h *Handler) Subscriptions(c *fiber.Ctx) error {
	rows := []subscriptionRow{}
	if err := h.svc.DB().Raw(`
		SELECT s.id, s.tenant_id, t.store_name AS tenant_name, s.plan_name, s.cycle,
			s.amount, s.status, s.due_date, s.payment_method
		FROM subscriptions s INNER JOIN tenants t ON t.id = s.tenant_id
		ORDER BY s.amount DESC`).Scan(&rows).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	return response.OK(c, fiber.Map{"subscriptions": rows})
}

type invoiceRow struct {
	ID            string    `gorm:"column:id" json:"id"`
	InvoiceNumber string    `gorm:"column:invoice_number" json:"invoiceNumber"`
	TenantID      string    `gorm:"column:tenant_id" json:"tenantId"`
	TenantName    string    `gorm:"column:tenant_name" json:"tenantName"`
	Amount        int64     `gorm:"column:amount" json:"amount"`
	IssuedDate    time.Time `gorm:"column:issued_date" json:"issuedDate"`
	Status        string    `gorm:"column:status" json:"status"`
}

// Invoices lists the most recent subscription invoices.
func (h *Handler) Invoices(c *fiber.Ctx) error {
	rows := []invoiceRow{}
	if err := h.svc.DB().Raw(`
		SELECT i.id, i.invoice_number, i.tenant_id, t.store_name AS tenant_name,
			i.amount, i.issued_date, i.status
		FROM subscription_invoices i INNER JOIN tenants t ON t.id = i.tenant_id
		ORDER BY i.issued_date DESC LIMIT 50`).Scan(&rows).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	return response.OK(c, fiber.Map{"invoices": rows})
}
