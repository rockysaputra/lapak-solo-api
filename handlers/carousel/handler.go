package carousel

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

// Carousel maps to the carousels table. Defined locally to match exact DB columns.
type Carousel struct {
	ID        string    `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	TenantID  string    `gorm:"column:tenant_id"                               json:"tenantId"`
	ImageURL  string    `gorm:"column:image_url"                               json:"imageUrl"`
	LinkURL   *string   `gorm:"column:link_url"                                json:"linkUrl"`
	SortOrder int       `gorm:"column:sort_order"                              json:"sortOrder"`
	IsActive  bool      `gorm:"column:is_active"                               json:"isActive"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type createInput struct {
	ImageURL  string  `json:"imageUrl"`
	LinkURL   *string `json:"linkUrl"`
	SortOrder int     `json:"sortOrder"`
	IsActive  bool    `json:"isActive"`
}

type updateInput struct {
	ImageURL  *string `json:"imageUrl"`
	LinkURL   *string `json:"linkUrl"`
	SortOrder *int    `json:"sortOrder"`
	IsActive  *bool   `json:"isActive"`
}

func (h *Handler) List(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	tenantID := user.TenantID

	var items []Carousel
	if err := h.svc.DB().
		Where("tenant_id = ?", tenantID).
		Order("sort_order ASC").
		Find(&items).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	return response.OK(c, items)
}

func (h *Handler) Create(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	tenantID := user.TenantID

	var in createInput
	if err := c.BodyParser(&in); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "invalid_body", err.Error())
	}
	if in.ImageURL == "" {
		return response.Error(c, fiber.StatusBadRequest, "validation_error", "imageUrl is required")
	}

	item := Carousel{
		TenantID:  tenantID,
		ImageURL:  in.ImageURL,
		LinkURL:   in.LinkURL,
		SortOrder: in.SortOrder,
		IsActive:  in.IsActive,
	}
	if err := h.svc.DB().Create(&item).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	return response.Created(c, item)
}

func (h *Handler) Update(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	tenantID := user.TenantID
	id := c.Params("id")

	var item Carousel
	if err := h.svc.DB().
		Where("tenant_id = ? AND id = ?", tenantID, id).
		First(&item).Error; err != nil {
		return response.Error(c, fiber.StatusNotFound, "not_found", "carousel not found")
	}

	var in updateInput
	if err := c.BodyParser(&in); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "invalid_body", err.Error())
	}

	updates := map[string]any{}
	if in.ImageURL != nil {
		updates["image_url"] = *in.ImageURL
	}
	if in.LinkURL != nil {
		updates["link_url"] = in.LinkURL
	}
	if in.SortOrder != nil {
		updates["sort_order"] = *in.SortOrder
	}
	if in.IsActive != nil {
		updates["is_active"] = *in.IsActive
	}

	if len(updates) > 0 {
		if err := h.svc.DB().Model(&item).Updates(updates).Error; err != nil {
			return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
		}
	}
	return response.OK(c, item)
}

func (h *Handler) Delete(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	tenantID := user.TenantID
	id := c.Params("id")

	result := h.svc.DB().
		Where("tenant_id = ? AND id = ?", tenantID, id).
		Delete(&Carousel{})
	if result.Error != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", result.Error.Error())
	}
	if result.RowsAffected == 0 {
		return response.Error(c, fiber.StatusNotFound, "not_found", "carousel not found")
	}
	return response.NoContent(c)
}
