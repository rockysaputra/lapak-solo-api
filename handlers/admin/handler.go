// Package admin serves the platform-admin (PLATFORM_ADMIN) cross-tenant views.
// CROSS-TENANT BY DESIGN: queries here are intentionally NOT tenant-scoped —
// the admin sees every tenant. Access is gated by RBAC at the route layer.
// Ported from the TS backend (src/lib/admin.ts, src/lib/admin-users.ts).
package admin

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
	"lapak-solo/api-go/internal/auth"
	"lapak-solo/api-go/internal/model"
	"lapak-solo/api-go/internal/obs"
	"lapak-solo/api-go/internal/response"
	catalogSvc "lapak-solo/api-go/services/catalog"
)

// Handler holds the catalog service (DB access).
type Handler struct {
	svc *catalogSvc.Service
}

func NewHandler(s *catalogSvc.Service) *Handler {
	return &Handler{svc: s}
}

// GMV counts orders that are paid-or-beyond.
var gmvStatuses = []string{"PAID", "PACKING", "SHIPPED", "COMPLETED"}

var emailRe = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
var slugStripRe = regexp.MustCompile(`[^a-z0-9]+`)

func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = slugStripRe.ReplaceAllString(s, "-")
	return strings.Trim(s, "-")
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func clampPage(p, size, def, max int) (int, int) {
	if p < 1 {
		p = 1
	}
	if size < 1 {
		size = def
	}
	if size > max {
		size = max
	}
	return p, size
}

// ── Overview ────────────────────────────────────────────────────────────────

// Stats returns platform-wide counts + realized GMV.
func (h *Handler) Stats(c *fiber.Ctx) error {
	db := h.svc.DB()
	var totalTenants, activeTenants, awaitingActivation, users, products, orders, customers, gmv int64

	db.Raw("SELECT count(*) FROM tenants").Scan(&totalTenants)
	db.Raw("SELECT count(*) FROM tenants WHERE status = ?", "ACTIVE").Scan(&activeTenants)
	// Awaiting activation: self-signed-up stores still PENDING (seller may have
	// already clicked "I paid") — the admin must confirm payment + activate.
	db.Raw("SELECT count(*) FROM tenants WHERE status = ?", "PENDING").Scan(&awaitingActivation)
	db.Raw("SELECT count(*) FROM users").Scan(&users)
	db.Raw("SELECT count(*) FROM products").Scan(&products)
	db.Raw("SELECT count(*) FROM orders").Scan(&orders)
	db.Raw("SELECT count(*) FROM customers").Scan(&customers)
	db.Raw("SELECT coalesce(sum(total_amount),0) FROM orders WHERE status IN ?", gmvStatuses).Scan(&gmv)

	return response.OK(c, fiber.Map{"stats": fiber.Map{
		"tenants":            activeTenants, // active
		"totalTenants":       totalTenants,
		"awaitingActivation": awaitingActivation,
		"users":              users,
		"products":           products,
		"orders":             orders,
		"customers":          customers,
		"gmv":                gmv,
	}})
}

type adminOrderRow struct {
	ID          string `gorm:"column:id" json:"id"`
	OrderNumber string `gorm:"column:order_number" json:"orderNumber"`
	BuyerName   string `gorm:"column:buyer_name" json:"buyerName"`
	TotalAmount int64  `gorm:"column:total_amount" json:"totalAmount"`
	Status      string `gorm:"column:status" json:"status"`
	StoreName   string `gorm:"column:store_name" json:"storeName"`
}

const adminOrderSelect = `SELECT o.id, o.order_number, o.buyer_name, o.total_amount, o.status, t.store_name
	FROM orders o INNER JOIN tenants t ON t.id = o.tenant_id`

// ListAllOrders returns up to ?limit cross-tenant orders, newest first.
func (h *Handler) ListAllOrders(c *fiber.Ctx) error {
	limit, _ := strconv.Atoi(c.Query("limit", "100"))
	if limit < 1 {
		limit = 100
	}
	rows := []adminOrderRow{}
	if err := h.svc.DB().Raw(adminOrderSelect+" ORDER BY o.created_at DESC LIMIT ?", limit).
		Scan(&rows).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	return response.OK(c, fiber.Map{"orders": rows})
}

// OrdersPaged returns paged cross-tenant orders (search: order#/buyer/store).
func (h *Handler) OrdersPaged(c *fiber.Ctx) error {
	page, _ := strconv.Atoi(c.Query("page", "1"))
	pageSize, _ := strconv.Atoi(c.Query("pageSize", "10"))
	page, pageSize = clampPage(page, pageSize, 10, 48)
	db := h.svc.DB()

	where, args := "", []any{}
	if q := strings.TrimSpace(c.Query("q")); q != "" {
		like := "%" + q + "%"
		where = " WHERE (o.order_number ILIKE ? OR o.buyer_name ILIKE ? OR t.store_name ILIKE ?)"
		args = append(args, like, like, like)
	}

	var total int64
	db.Raw("SELECT count(*) FROM orders o INNER JOIN tenants t ON t.id = o.tenant_id"+where, args...).Scan(&total)

	rows := []adminOrderRow{}
	listArgs := append(append([]any{}, args...), pageSize, (page-1)*pageSize)
	if err := db.Raw(adminOrderSelect+where+" ORDER BY o.created_at DESC LIMIT ? OFFSET ?", listArgs...).
		Scan(&rows).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	return response.OK(c, fiber.Map{"data": rows, "total": total, "page": page, "pageSize": pageSize})
}

type topTenantRow struct {
	ID         string `gorm:"column:id" json:"id"`
	StoreName  string `gorm:"column:store_name" json:"storeName"`
	Status     string `gorm:"column:status" json:"status"`
	OrderCount int    `gorm:"column:order_count" json:"orderCount"`
}

// TopTenants returns the 6 tenants with the most orders.
func (h *Handler) TopTenants(c *fiber.Ctx) error {
	rows := []topTenantRow{}
	if err := h.svc.DB().Raw(`
		SELECT t.id, t.store_name, t.status, count(o.id) AS order_count
		FROM tenants t LEFT JOIN orders o ON o.tenant_id = t.id
		GROUP BY t.id ORDER BY count(o.id) DESC LIMIT 6`).Scan(&rows).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	return response.OK(c, fiber.Map{"tenants": rows})
}

// ── Tenants ─────────────────────────────────────────────────────────────────

// ListTenants returns all tenants, newest first.
func (h *Handler) ListTenants(c *fiber.Ctx) error {
	tenants := []model.Tenant{}
	if err := h.svc.DB().Order("created_at DESC").Find(&tenants).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	return response.OK(c, fiber.Map{"tenants": tenants})
}

type tenantCardRow struct {
	ID           string  `gorm:"column:id" json:"id"`
	StoreName    string  `gorm:"column:store_name" json:"storeName"`
	Subdomain    string  `gorm:"column:subdomain" json:"subdomain"`
	Status       string  `gorm:"column:status" json:"status"`
	Plan         string  `gorm:"column:plan" json:"plan"`
	ProductCount int     `gorm:"column:product_count" json:"productCount"`
	OrderCount   int     `gorm:"column:order_count" json:"orderCount"`
	OwnerName    *string `gorm:"column:owner_name" json:"ownerName"`
}

// TenantsPaged returns the card-grid tenant list (search + status filter) plus
// header/footer aggregates (totalAll, activeAll).
func (h *Handler) TenantsPaged(c *fiber.Ctx) error {
	page, _ := strconv.Atoi(c.Query("page", "1"))
	pageSize, _ := strconv.Atoi(c.Query("pageSize", "6"))
	page, pageSize = clampPage(page, pageSize, 6, 48)
	db := h.svc.DB()

	where, args := "WHERE 1=1", []any{}
	if s := c.Query("status"); s == "ACTIVE" || s == "SUSPENDED" {
		where += " AND t.status = ?"
		args = append(args, s)
	}
	if q := strings.TrimSpace(c.Query("q")); q != "" {
		like := "%" + q + "%"
		where += " AND (t.store_name ILIKE ? OR t.subdomain ILIKE ?)"
		args = append(args, like, like)
	}

	rows := []tenantCardRow{}
	listArgs := append(append([]any{}, args...), pageSize, (page-1)*pageSize)
	if err := db.Raw(`
		SELECT t.id, t.store_name, t.subdomain, t.status, t.plan,
			(SELECT count(*) FROM products p WHERE p.tenant_id = t.id) AS product_count,
			(SELECT count(*) FROM orders o WHERE o.tenant_id = t.id) AS order_count,
			(SELECT u.name FROM users u WHERE u.tenant_id = t.id ORDER BY u.created_at ASC LIMIT 1) AS owner_name
		FROM tenants t `+where+`
		ORDER BY t.created_at DESC LIMIT ? OFFSET ?`, listArgs...).Scan(&rows).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}

	var total, totalAll, activeAll int64
	db.Raw("SELECT count(*) FROM tenants t "+where, args...).Scan(&total)
	db.Raw("SELECT count(*) FROM tenants").Scan(&totalAll)
	db.Raw("SELECT count(*) FROM tenants WHERE status = ?", "ACTIVE").Scan(&activeAll)

	return response.OK(c, fiber.Map{
		"tenants": rows, "total": total, "page": page, "pageSize": pageSize,
		"totalAll": totalAll, "activeAll": activeAll,
	})
}

// GetTenant returns one tenant by id.
func (h *Handler) GetTenant(c *fiber.Ctx) error {
	var tenant model.Tenant
	if err := h.svc.DB().Where("id = ?", c.Params("id")).First(&tenant).Error; err != nil {
		return response.Error(c, fiber.StatusNotFound, "not_found", "tenant not found")
	}
	return response.OK(c, fiber.Map{"tenant": tenant})
}

type recentOrderRow struct {
	ID          string `gorm:"column:id" json:"id"`
	OrderNumber string `gorm:"column:order_number" json:"orderNumber"`
	TotalAmount int64  `gorm:"column:total_amount" json:"totalAmount"`
	Status      string `gorm:"column:status" json:"status"`
}

type subscriptionRow struct {
	PlanName      string     `gorm:"column:plan_name" json:"planName"`
	Cycle         string     `gorm:"column:cycle" json:"cycle"`
	Amount        int64      `gorm:"column:amount" json:"amount"`
	Status        string     `gorm:"column:status" json:"status"`
	DueDate       *time.Time `gorm:"column:due_date" json:"dueDate"`
	PaymentMethod *string    `gorm:"column:payment_method" json:"paymentMethod"`
}

// GetTenantDetail returns counts + recent orders + subscription for one tenant.
func (h *Handler) GetTenantDetail(c *fiber.Ctx) error {
	id := c.Params("id")
	db := h.svc.DB()

	var tenant model.Tenant
	if err := db.Where("id = ?", id).First(&tenant).Error; err != nil {
		return response.Error(c, fiber.StatusNotFound, "not_found", "tenant not found")
	}

	var productCount, orderCount, gmv, memberCount int64
	db.Raw("SELECT count(*) FROM products WHERE tenant_id = ?", id).Scan(&productCount)
	db.Raw("SELECT count(*) FROM orders WHERE tenant_id = ?", id).Scan(&orderCount)
	db.Raw("SELECT coalesce(sum(total_amount),0) FROM orders WHERE tenant_id = ? AND status IN ?", id, gmvStatuses).Scan(&gmv)
	db.Raw("SELECT count(*) FROM users WHERE tenant_id = ?", id).Scan(&memberCount)

	recent := []recentOrderRow{}
	db.Raw(`SELECT id, order_number, total_amount, status FROM orders
		WHERE tenant_id = ? ORDER BY created_at DESC LIMIT 5`, id).Scan(&recent)

	var ownerName *string
	db.Raw("SELECT name FROM users WHERE tenant_id = ? ORDER BY created_at ASC LIMIT 1", id).Scan(&ownerName)

	var subs []subscriptionRow
	db.Raw(`SELECT plan_name, cycle, amount, status, due_date, payment_method
		FROM subscriptions WHERE tenant_id = ? LIMIT 1`, id).Scan(&subs)
	var subscription *subscriptionRow
	if len(subs) > 0 {
		subscription = &subs[0]
	}

	return response.OK(c, fiber.Map{
		"tenant":       tenant,
		"ownerName":    ownerName,
		"productCount": productCount,
		"orderCount":   orderCount,
		"gmv":          gmv,
		"memberCount":  memberCount,
		"recentOrders": recent,
		"subscription": subscription,
	})
}

// SendReminder is a stub (no email system yet).
func (h *Handler) SendReminder(c *fiber.Ctx) error {
	return response.OK(c, fiber.Map{"ok": true})
}

// DeleteTenant removes a tenant (FK cascade clears its data).
func (h *Handler) DeleteTenant(c *fiber.Ctx) error {
	if err := h.svc.DB().Exec("DELETE FROM tenants WHERE id = ?", c.Params("id")).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	return response.OK(c, fiber.Map{"ok": true})
}

// CreateTenant provisions a tenant (+ optional SELLER_OWNER user).
func (h *Handler) CreateTenant(c *fiber.Ctx) error {
	var body struct {
		StoreName     string  `json:"storeName"`
		Slug          *string `json:"slug"`
		Category      *string `json:"category"`
		City          *string `json:"city"`
		OwnerName     *string `json:"ownerName"`
		OwnerWhatsapp *string `json:"ownerWhatsapp"`
		OwnerEmail    *string `json:"ownerEmail"`
	}
	if err := c.BodyParser(&body); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "invalid_body", err.Error())
	}
	storeName := strings.TrimSpace(body.StoreName)
	if storeName == "" {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "Nama toko wajib diisi")
	}
	slugSrc := storeName
	if body.Slug != nil && strings.TrimSpace(*body.Slug) != "" {
		slugSrc = strings.TrimSpace(*body.Slug)
	}
	slug := slugify(slugSrc)
	if slug == "" {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "Slug tidak valid")
	}
	db := h.svc.DB()

	var dupe int64
	db.Raw("SELECT count(*) FROM tenants WHERE slug = ?", slug).Scan(&dupe)
	if dupe > 0 {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "Slug/subdomain sudah dipakai")
	}

	var ownerEmail string
	if body.OwnerEmail != nil {
		ownerEmail = strings.ToLower(strings.TrimSpace(*body.OwnerEmail))
	}
	if ownerEmail != "" && !emailRe.MatchString(ownerEmail) {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "Email owner tidak valid")
	}

	trimPtr := func(p *string) any {
		if p == nil || strings.TrimSpace(*p) == "" {
			return nil
		}
		return strings.TrimSpace(*p)
	}

	type idSlug struct {
		ID   string `gorm:"column:id" json:"id"`
		Slug string `gorm:"column:slug" json:"slug"`
	}
	var created []idSlug
	if err := db.Raw(`
		INSERT INTO tenants (slug, subdomain, store_name, category, city, whatsapp_number, reorder_signing_secret)
		VALUES (?, ?, ?, ?, ?, ?, ?) RETURNING id, slug`,
		slug, slug, storeName, trimPtr(body.Category), trimPtr(body.City), trimPtr(body.OwnerWhatsapp), randomHex(32),
	).Scan(&created).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	if len(created) == 0 {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", "tenant not created")
	}
	t := created[0]

	// Provision owner if name+email present. No invite email yet, so return the
	// plain temp password once so the admin can hand it to the seller. nil when
	// no owner is provisioned.
	var tempPassword *string
	if ownerEmail != "" && body.OwnerName != nil && strings.TrimSpace(*body.OwnerName) != "" {
		var roleID *string
		db.Raw("SELECT id FROM roles WHERE slug = ? LIMIT 1", "SELLER_OWNER").Scan(&roleID)
		plain := randomHex(8)
		pw, err := auth.HashPassword(plain)
		if err != nil {
			return response.Error(c, fiber.StatusInternalServerError, "internal", err.Error())
		}
		if err := db.Exec(`
			INSERT INTO users (tenant_id, name, email, phone, password_hash, role, role_id)
			VALUES (?, ?, ?, ?, ?, ?, ?)`,
			t.ID, strings.TrimSpace(*body.OwnerName), ownerEmail, trimPtr(body.OwnerWhatsapp), pw, "SELLER_OWNER", roleID,
		).Error; err != nil {
			return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
		}
		tempPassword = &plain
	}

	return response.Created(c, fiber.Map{"tenant": fiber.Map{
		"id":           t.ID,
		"slug":         t.Slug,
		"tempPassword": tempPassword,
	}})
}

// SetTenantStatus patches a tenant's status.
func (h *Handler) SetTenantStatus(c *fiber.Ctx) error {
	var body struct {
		Status string `json:"status"`
	}
	if err := c.BodyParser(&body); err != nil || strings.TrimSpace(body.Status) == "" {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "status is required")
	}
	if err := h.svc.DB().Exec("UPDATE tenants SET status = ?, updated_at = now() WHERE id = ?",
		body.Status, c.Params("id")).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	return response.OK(c, fiber.Map{"ok": true})
}

// UpdateTenant patches status and/or verified (kept for compatibility).
func (h *Handler) UpdateTenant(c *fiber.Ctx) error {
	id := c.Params("id")
	var body struct {
		Status   *string `json:"status"`
		Verified *bool   `json:"verified"`
	}
	if err := c.BodyParser(&body); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "invalid_body", err.Error())
	}
	updates := map[string]any{}
	if body.Status != nil {
		updates["status"] = *body.Status
	}
	if body.Verified != nil {
		updates["verified"] = *body.Verified
	}
	if len(updates) > 0 {
		updates["updated_at"] = time.Now()
		if err := h.svc.DB().Model(&model.Tenant{}).Where("id = ?", id).Updates(updates).Error; err != nil {
			return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
		}
	}
	var tenant model.Tenant
	if err := h.svc.DB().Where("id = ?", id).First(&tenant).Error; err != nil {
		return response.Error(c, fiber.StatusNotFound, "not_found", "tenant not found")
	}
	return response.OK(c, fiber.Map{"tenant": tenant})
}

// ── Users ───────────────────────────────────────────────────────────────────

type adminUserRow struct {
	ID         string  `gorm:"column:id" json:"id"`
	Name       string  `gorm:"column:name" json:"name"`
	Email      string  `gorm:"column:email" json:"email"`
	RoleEnum   string  `gorm:"column:role_enum" json:"roleEnum"`
	RoleID     *string `gorm:"column:role_id" json:"roleId"`
	RoleName   *string `gorm:"column:role_name" json:"roleName"`
	TenantID   string  `gorm:"column:tenant_id" json:"tenantId"`
	TenantName *string `gorm:"column:tenant_name" json:"tenantName"`
}

const adminUserSelect = `SELECT u.id, u.name, u.email, u.role AS role_enum, u.role_id,
	r.name AS role_name, u.tenant_id, t.store_name AS tenant_name
	FROM users u
	LEFT JOIN roles r ON r.id = u.role_id
	LEFT JOIN tenants t ON t.id = u.tenant_id`

// ListUsers returns all users with role + tenant names.
func (h *Handler) ListUsers(c *fiber.Ctx) error {
	rows := []adminUserRow{}
	if err := h.svc.DB().Raw(adminUserSelect+" ORDER BY u.created_at DESC").Scan(&rows).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	return response.OK(c, fiber.Map{"users": rows})
}

// UsersPaged returns a paged + searchable (name/email) user list.
func (h *Handler) UsersPaged(c *fiber.Ctx) error {
	page, _ := strconv.Atoi(c.Query("page", "1"))
	pageSize, _ := strconv.Atoi(c.Query("pageSize", "8"))
	page, pageSize = clampPage(page, pageSize, 8, 48)
	db := h.svc.DB()

	where, args := "", []any{}
	if q := strings.TrimSpace(c.Query("q")); q != "" {
		like := "%" + q + "%"
		where = " WHERE (u.name ILIKE ? OR u.email ILIKE ?)"
		args = append(args, like, like)
	}

	var total int64
	db.Raw("SELECT count(*) FROM users u"+where, args...).Scan(&total)

	rows := []adminUserRow{}
	listArgs := append(append([]any{}, args...), pageSize, (page-1)*pageSize)
	if err := db.Raw(adminUserSelect+where+" ORDER BY u.created_at DESC LIMIT ? OFFSET ?", listArgs...).
		Scan(&rows).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	return response.OK(c, fiber.Map{"data": rows, "total": total, "page": page, "pageSize": pageSize})
}

// GetUser returns one detailed user row.
func (h *Handler) GetUser(c *fiber.Ctx) error {
	rows := []adminUserRow{}
	if err := h.svc.DB().Raw(adminUserSelect+" WHERE u.id = ? LIMIT 1", c.Params("id")).Scan(&rows).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	if len(rows) == 0 {
		return response.Error(c, fiber.StatusNotFound, "not_found", "user not found")
	}
	return response.OK(c, fiber.Map{"user": rows[0]})
}

var systemEnum = map[string]bool{"PLATFORM_ADMIN": true, "SELLER_OWNER": true, "SELLER_STAFF": true}

// enumForSlug keeps the legacy enum coherent (custom roles -> SELLER_STAFF).
func enumForSlug(slug string) string {
	if systemEnum[slug] {
		return slug
	}
	return "SELLER_STAFF"
}

// roleSlug looks up a role's slug by id.
func (h *Handler) roleSlug(id string) (string, error) {
	var slug string
	if err := h.svc.DB().Raw("SELECT slug FROM roles WHERE id = ? LIMIT 1", id).Scan(&slug).Error; err != nil {
		return "", err
	}
	if slug == "" {
		return "", errors.New("Role tidak ditemukan")
	}
	return slug, nil
}

// CreateUser creates a user under a tenant with a role.
func (h *Handler) CreateUser(c *fiber.Ctx) error {
	var body struct {
		Name     string `json:"name"`
		Email    string `json:"email"`
		Password string `json:"password"`
		TenantID string `json:"tenantId"`
		RoleID   string `json:"roleId"`
	}
	if err := c.BodyParser(&body); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "invalid_body", err.Error())
	}
	name := strings.TrimSpace(body.Name)
	email := strings.ToLower(strings.TrimSpace(body.Email))
	if name == "" {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "Nama wajib diisi")
	}
	if !emailRe.MatchString(email) {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "Email tidak valid")
	}
	if len(body.Password) < 6 {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "Password minimal 6 karakter")
	}
	slug, err := h.roleSlug(body.RoleID)
	if err != nil {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", err.Error())
	}
	pw, err := auth.HashPassword(body.Password)
	if err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "internal", err.Error())
	}
	if err := h.svc.DB().Exec(`
		INSERT INTO users (tenant_id, name, email, password_hash, role, role_id)
		VALUES (?, ?, ?, ?, ?, ?)`,
		body.TenantID, name, email, pw, enumForSlug(slug), body.RoleID).Error; err != nil {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", err.Error())
	}
	return response.Created(c, fiber.Map{"ok": true})
}

// SetUserRole reassigns a user's role (and keeps the legacy enum coherent).
func (h *Handler) SetUserRole(c *fiber.Ctx) error {
	var body struct {
		RoleID string `json:"roleId"`
	}
	if err := c.BodyParser(&body); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "invalid_body", err.Error())
	}
	slug, err := h.roleSlug(body.RoleID)
	if err != nil {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", err.Error())
	}
	if err := h.svc.DB().Exec("UPDATE users SET role_id = ?, role = ?, updated_at = now() WHERE id = ?",
		body.RoleID, enumForSlug(slug), c.Params("id")).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	return response.OK(c, fiber.Map{"ok": true})
}

// UpdateUser patches role_id (kept for compatibility with PATCH /users/:id).
func (h *Handler) UpdateUser(c *fiber.Ctx) error {
	var body struct {
		RoleID *string `json:"roleId"`
	}
	if err := c.BodyParser(&body); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "invalid_body", err.Error())
	}
	if body.RoleID == nil {
		return response.OK(c, fiber.Map{"ok": true})
	}
	slug, err := h.roleSlug(*body.RoleID)
	if err != nil {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", err.Error())
	}
	if err := h.svc.DB().Exec("UPDATE users SET role_id = ?, role = ?, updated_at = now() WHERE id = ?",
		*body.RoleID, enumForSlug(slug), c.Params("id")).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	return response.OK(c, fiber.Map{"ok": true})
}

// DeleteUser removes a user.
func (h *Handler) DeleteUser(c *fiber.Ctx) error {
	if err := h.svc.DB().Exec("DELETE FROM users WHERE id = ?", c.Params("id")).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	return response.OK(c, fiber.Map{"ok": true})
}

// ActivateTenant flips a tenant to ACTIVE and marks its subscription PAID (due in
// 30 days). Called by a PLATFORM_ADMIN after confirming the seller's manual
// subscription transfer. This is the "go live" step: once ACTIVE, the tenant's
// public storefront becomes resolvable (see catalog GetTenantID).
func (h *Handler) ActivateTenant(c *fiber.Ctx) error {
	id := c.Params("id")

	// Onboarding guard: a store must be able to take payment (>=1 bank account)
	// and ship (>=1 origin address) before it goes live — otherwise the
	// storefront is active but can't actually complete an order.
	db := h.svc.DB()
	var bankCount, addrCount int64
	db.Raw("SELECT count(*) FROM seller_bank_accounts WHERE tenant_id = ?", id).Scan(&bankCount)
	db.Raw("SELECT count(*) FROM seller_shipping_addresses WHERE tenant_id = ?", id).Scan(&addrCount)
	if bankCount == 0 || addrCount == 0 {
		return response.Error(c, fiber.StatusBadRequest, "incomplete_setup",
			"Toko belum lengkap: butuh minimal 1 rekening bank dan 1 alamat asal pengiriman sebelum diaktifkan")
	}

	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("UPDATE tenants SET status = 'ACTIVE', updated_at = now() WHERE id = ?", id).Error; err != nil {
			return err
		}
		res := tx.Exec(
			"UPDATE subscriptions SET status = 'PAID', payment_method = 'manual_transfer', due_date = now() + interval '30 days', updated_at = now() WHERE tenant_id = ?",
			id,
		)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return tx.Exec(
				"INSERT INTO subscriptions (tenant_id, plan_name, cycle, amount, status, payment_method, due_date) VALUES (?, 'Pro bulanan', 'monthly', 599000, 'PAID', 'manual_transfer', now() + interval '30 days')",
				id,
			).Error
		}
		return nil
	})
	if err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	obs.Event("tenant_activated", map[string]any{"tenantId": id})
	return response.OK(c, fiber.Map{"ok": true, "status": "ACTIVE"})
}
