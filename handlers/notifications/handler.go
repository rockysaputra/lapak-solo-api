package notifications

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

// Notification maps to the notifications table. Notifications are tenant-scoped
// (no user_id column); the read flag column is "read". Matches the Drizzle
// schema + the TS backend's tenant-only queries.
type Notification struct {
	ID        string    `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	TenantID  string    `gorm:"column:tenant_id"                               json:"tenantId"`
	Type      string    `gorm:"column:type"                                    json:"type"`
	Title     string    `gorm:"column:title"                                   json:"title"`
	Body      *string   `gorm:"column:body"                                    json:"body"`
	OrderID   *string   `gorm:"column:order_id"                                json:"orderId"`
	Read      bool      `gorm:"column:read"                                    json:"read"`
	CreatedAt time.Time `gorm:"column:created_at"                              json:"createdAt"`
}

func (Notification) TableName() string { return "notifications" }

// unreadCount counts unread notifications for the tenant.
func (h *Handler) unreadCount(tenantID string) (int64, error) {
	var n int64
	err := h.svc.DB().Model(&Notification{}).
		Where("tenant_id = ? AND read = ?", tenantID, false).
		Count(&n).Error
	return n, err
}

// List returns the tenant's notifications plus the unread count. The FE
// notificationApi.list() destructures { notifications, unread }.
func (h *Handler) List(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	tenantID := user.TenantID

	var items []Notification
	if err := h.svc.DB().
		Where("tenant_id = ?", tenantID).
		Order("created_at DESC").
		Limit(50).
		Find(&items).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	unread, err := h.unreadCount(tenantID)
	if err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	return response.OK(c, fiber.Map{"notifications": items, "unread": unread})
}

// UnreadCount returns just the unread badge count for the dashboard bell.
func (h *Handler) UnreadCount(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	n, err := h.unreadCount(user.TenantID)
	if err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	return response.OK(c, fiber.Map{"unread": n})
}

// MarkRead marks a single notification read (own tenant only).
func (h *Handler) MarkRead(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	tenantID := user.TenantID
	id := c.Params("id")

	result := h.svc.DB().
		Model(&Notification{}).
		Where("tenant_id = ? AND id = ?", tenantID, id).
		Update("read", true)
	if result.Error != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", result.Error.Error())
	}
	if result.RowsAffected == 0 {
		return response.Error(c, fiber.StatusNotFound, "not_found", "notification not found")
	}
	return response.NoContent(c)
}

// MarkAllRead marks every notification for the tenant read.
func (h *Handler) MarkAllRead(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	tenantID := user.TenantID

	if err := h.svc.DB().
		Model(&Notification{}).
		Where("tenant_id = ?", tenantID).
		Update("read", true).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	return response.NoContent(c)
}
