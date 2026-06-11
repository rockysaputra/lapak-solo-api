package staff

import (
	"time"

	"github.com/gofiber/fiber/v2"
	"lapak-solo/api-go/internal/auth"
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

// StaffUser is a local projection of the users table for staff management.
type StaffUser struct {
	ID           string    `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	TenantID     string    `gorm:"not null;index" json:"tenantId"`
	Name         string    `gorm:"not null" json:"name"`
	Email        string    `gorm:"not null" json:"email"`
	PasswordHash string    `gorm:"column:password_hash;not null" json:"-"`
	RoleID       *string   `gorm:"type:uuid" json:"roleId"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

func (StaffUser) TableName() string { return "users" }

type createStaffBody struct {
	Name     string  `json:"name"`
	Email    string  `json:"email"`
	Password string  `json:"password"`
	RoleID   *string `json:"roleId"`
}

type updateStaffBody struct {
	Name   *string `json:"name"`
	RoleID *string `json:"roleId"`
}

func (h *Handler) List(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	tenantID := user.TenantID

	var staffUsers []StaffUser
	if err := h.svc.DB().
		Where("tenant_id = ?", tenantID).
		Order("created_at ASC").
		Find(&staffUsers).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	return response.OK(c, staffUsers)
}

func (h *Handler) Create(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	tenantID := user.TenantID

	var body createStaffBody
	if err := c.BodyParser(&body); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "invalid body")
	}
	if body.Name == "" || body.Email == "" || body.Password == "" {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "name, email, and password are required")
	}

	hash, err := auth.HashPassword(body.Password)
	if err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "hash_error", "failed to hash password")
	}

	newUser := StaffUser{
		TenantID:     tenantID,
		Name:         body.Name,
		Email:        body.Email,
		PasswordHash: hash,
		RoleID:       body.RoleID,
	}
	if err := h.svc.DB().Create(&newUser).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	return response.Created(c, newUser)
}

func (h *Handler) Update(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	tenantID := user.TenantID
	id := c.Params("id")

	var body updateStaffBody
	if err := c.BodyParser(&body); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "invalid body")
	}

	var staffUser StaffUser
	if err := h.svc.DB().
		Where("tenant_id = ? AND id = ?", tenantID, id).
		First(&staffUser).Error; err != nil {
		return response.Error(c, fiber.StatusNotFound, "not_found", "staff user not found")
	}

	updates := map[string]any{}
	if body.Name != nil {
		updates["name"] = *body.Name
	}
	if body.RoleID != nil {
		updates["role_id"] = *body.RoleID
	}

	if len(updates) == 0 {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "no fields to update")
	}

	if err := h.svc.DB().Model(&staffUser).Updates(updates).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	return response.OK(c, staffUser)
}

func (h *Handler) Delete(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	tenantID := user.TenantID
	id := c.Params("id")

	// Prevent self-deletion.
	if id == user.ID {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "cannot delete your own account")
	}

	result := h.svc.DB().
		Where("tenant_id = ? AND id = ?", tenantID, id).
		Delete(&StaffUser{})
	if result.Error != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", result.Error.Error())
	}
	if result.RowsAffected == 0 {
		return response.Error(c, fiber.StatusNotFound, "not_found", "staff user not found")
	}
	return response.NoContent(c)
}
