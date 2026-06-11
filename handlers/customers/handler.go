package customers

import (
	"strconv"
	"time"

	"github.com/gofiber/fiber/v2"
	"lapak-solo/api-go/internal/model"
	"lapak-solo/api-go/internal/response"
	catalogSvc "lapak-solo/api-go/services/catalog"
	reorderSvc "lapak-solo/api-go/services/reorder"
)

type Handler struct {
	svc     *catalogSvc.Service
	reorder *reorderSvc.Service
}

func NewHandler(s *catalogSvc.Service, r *reorderSvc.Service) *Handler {
	return &Handler{svc: s, reorder: r}
}

type Customer struct {
	ID           string     `gorm:"type:uuid;primaryKey" json:"id"`
	TenantID     string     `gorm:"not null;index" json:"tenantId"`
	Name         string     `gorm:"not null" json:"name"`
	Phone        string     `gorm:"not null" json:"phone"`
	Email        *string    `json:"email"`
	City         *string    `json:"city"`
	Address      *string    `json:"address"`
	TotalOrders  int        `json:"totalOrders"`
	TotalSpent   int64      `json:"totalSpent"`
	LastOrderAt  *time.Time `json:"lastOrderAt"`
	FirstOrderAt *time.Time `json:"firstOrderAt"`
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    time.Time  `json:"updatedAt"`
}

func (h *Handler) List(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	tenantID := user.TenantID

	customers := []Customer{}
	if err := h.svc.DB().
		Where("tenant_id = ?", tenantID).
		Order("last_order_at DESC NULLS LAST").
		Find(&customers).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	return response.OK(c, fiber.Map{"customers": customers})
}

// ListPaged handles GET /customers/paged — returns { data, total, page, pageSize }
// which the FE normalizes to Paged<Customer>. Must be registered before /:id so
// "paged" isn't swallowed as a customer id.
func (h *Handler) ListPaged(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	tenantID := user.TenantID

	page, _ := strconv.Atoi(c.Query("page", "1"))
	if page < 1 {
		page = 1
	}
	pageSize, _ := strconv.Atoi(c.Query("pageSize", "20"))
	if pageSize < 1 {
		pageSize = 20
	}

	tx := h.svc.DB().Model(&Customer{}).Where("tenant_id = ?", tenantID)
	if q := c.Query("q"); q != "" {
		like := "%" + q + "%"
		tx = tx.Where("name ILIKE ? OR phone ILIKE ?", like, like)
	}

	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}

	rows := []Customer{}
	if err := tx.
		Order("last_order_at DESC NULLS LAST").
		Offset((page - 1) * pageSize).
		Limit(pageSize).
		Find(&rows).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}

	return response.OK(c, fiber.Map{
		"data":     rows,
		"total":    total,
		"page":     page,
		"pageSize": pageSize,
	})
}

func (h *Handler) Get(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	tenantID := user.TenantID
	id := c.Params("id")

	var customer Customer
	if err := h.svc.DB().
		Where("tenant_id = ? AND id = ?", tenantID, id).
		First(&customer).Error; err != nil {
		return response.Error(c, fiber.StatusNotFound, "not_found", "customer not found")
	}

	// Fetch order count for this customer (cross-check / supplemental).
	var orderCount int64
	h.svc.DB().
		Table("orders").
		Where("tenant_id = ? AND customer_id = ?", tenantID, id).
		Count(&orderCount)

	return response.OK(c, fiber.Map{
		"customer":   customer,
		"orderCount": orderCount,
	})
}

var fulfillableStatuses = []string{"PAID", "PACKING", "SHIPPED", "COMPLETED"}

// ReorderLink signs a reorder token for the customer's latest fulfillable order
// and returns { token, path } (path = /reorder/<token>). The buyer-side
// /store/reorder/:token resolves it back into a cart.
func (h *Handler) ReorderLink(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	tenantID := user.TenantID
	customerID := c.Params("id")
	db := h.svc.DB()

	// Tenant's reorder signing secret.
	var secret string
	if err := db.Raw("SELECT reorder_signing_secret FROM tenants WHERE id = ? LIMIT 1", tenantID).
		Scan(&secret).Error; err != nil || secret == "" {
		return response.Error(c, fiber.StatusNotFound, "not_found", "tenant not found")
	}

	// Latest order that actually happened (paid-or-beyond).
	var orderID string
	db.Raw(`SELECT id FROM orders WHERE tenant_id = ? AND customer_id = ? AND status IN ?
		ORDER BY created_at DESC LIMIT 1`, tenantID, customerID, fulfillableStatuses).Scan(&orderID)
	if orderID == "" {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "Belum ada pesanan yang bisa di-reorder")
	}

	token, err := h.reorder.GenerateLink(tenantID, secret, customerID, orderID)
	if err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	return response.OK(c, fiber.Map{"token": token, "path": "/reorder/" + token})
}
