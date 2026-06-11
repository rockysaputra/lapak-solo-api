package rbac

import (
	"time"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
	"lapak-solo/api-go/internal/model"
	"lapak-solo/api-go/internal/response"
	catalogSvc "lapak-solo/api-go/services/catalog"
)

// ---- local models ----

// Role mirrors the roles table.
type Role struct {
	ID          string    `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	TenantID    *string   `gorm:"type:uuid;index"                               json:"tenantId"`
	Name        string    `gorm:"not null"                                       json:"name"`
	Slug        string    `gorm:"not null"                                       json:"slug"`
	Description string    `json:"description"`
	IsSystem    bool      `gorm:"not null;default:false"                         json:"isSystem"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// Menu mirrors the menus table.
type Menu struct {
	ID        string    `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	TenantID  *string   `gorm:"type:uuid;index"                               json:"tenantId"`
	Key       string    `gorm:"not null"                                       json:"key"`
	Label     string    `gorm:"not null"                                       json:"label"`
	Path      string    `gorm:"not null"                                       json:"path"`
	Icon      *string   `json:"icon"`
	ParentID  *string   `gorm:"type:uuid"                                      json:"parentId"`
	SortOrder int       `gorm:"not null;default:0"                             json:"sortOrder"`
	IsActive  bool      `gorm:"not null;default:true"                          json:"isActive"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// RolePermission mirrors the role_permissions table.
type RolePermission struct {
	ID         string `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	RoleID     string `gorm:"type:uuid;not null;index"                       json:"roleId"`
	Permission string `gorm:"not null"                                       json:"permission"`
}

func (RolePermission) TableName() string { return "role_permissions" }

// RoleMenu mirrors the role_menus table.
type RoleMenu struct {
	ID     string `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	RoleID string `gorm:"type:uuid;not null;index"                       json:"roleId"`
	MenuID string `gorm:"type:uuid;not null"                             json:"menuId"`
}

func (RoleMenu) TableName() string { return "role_menus" }

// ---- handler ----

// Handler holds the catalog service.
type Handler struct {
	svc *catalogSvc.Service
}

func NewHandler(s *catalogSvc.Service) *Handler {
	return &Handler{svc: s}
}

// ListRoles returns tenant-owned roles plus all system roles.
func (h *Handler) ListRoles(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	db := h.svc.DB()

	var roles []Role
	if err := db.Where("tenant_id = ? OR is_system = true", user.TenantID).
		Order("name ASC").
		Find(&roles).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	return response.OK(c, roles)
}

// CreateRole inserts a new tenant-scoped role.
func (h *Handler) CreateRole(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)

	var body struct {
		Name        string `json:"name"`
		Slug        string `json:"slug"`
		Description string `json:"description"`
	}
	if err := c.BodyParser(&body); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "invalid_body", err.Error())
	}
	if body.Name == "" || body.Slug == "" {
		return response.Error(c, fiber.StatusBadRequest, "validation_error", "name and slug are required")
	}

	tid := user.TenantID
	role := Role{
		TenantID:    &tid,
		Name:        body.Name,
		Slug:        body.Slug,
		Description: body.Description,
		IsSystem:    false,
	}
	if err := h.svc.DB().Create(&role).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	return response.Created(c, role)
}

// UpdateRole updates name/description for a non-system tenant role.
func (h *Handler) UpdateRole(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	id := c.Params("id")
	db := h.svc.DB()

	var body struct {
		Name        *string `json:"name"`
		Description *string `json:"description"`
	}
	if err := c.BodyParser(&body); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "invalid_body", err.Error())
	}

	var role Role
	if err := db.Where("id = ? AND tenant_id = ? AND is_system = false", id, user.TenantID).
		First(&role).Error; err != nil {
		return response.Error(c, fiber.StatusNotFound, "not_found", "role not found or is a system role")
	}

	updates := map[string]any{}
	if body.Name != nil {
		updates["name"] = *body.Name
	}
	if body.Description != nil {
		updates["description"] = *body.Description
	}
	if len(updates) == 0 {
		return response.OK(c, role)
	}
	if err := db.Model(&role).Updates(updates).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	return response.OK(c, role)
}

// DeleteRole removes a non-system tenant role.
func (h *Handler) DeleteRole(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	id := c.Params("id")
	db := h.svc.DB()

	result := db.Where("id = ? AND tenant_id = ? AND is_system = false", id, user.TenantID).
		Delete(&Role{})
	if result.Error != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", result.Error.Error())
	}
	if result.RowsAffected == 0 {
		return response.Error(c, fiber.StatusNotFound, "not_found", "role not found or is a system role")
	}
	return response.NoContent(c)
}

// ListMenus returns menus scoped to the tenant or global (tenant_id IS NULL).
func (h *Handler) ListMenus(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	db := h.svc.DB()

	var menus []Menu
	if err := db.Where("tenant_id = ? OR tenant_id IS NULL", user.TenantID).
		Order("sort_order ASC").
		Find(&menus).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	return response.OK(c, menus)
}

// UpdatePermissions replaces all permissions for a role (DELETE + INSERT).
func (h *Handler) UpdatePermissions(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	id := c.Params("id")
	db := h.svc.DB()

	// Verify role belongs to tenant (or is system, also accessible).
	var role Role
	if err := db.Where("id = ? AND (tenant_id = ? OR is_system = true)", id, user.TenantID).
		First(&role).Error; err != nil {
		return response.Error(c, fiber.StatusNotFound, "not_found", "role not found")
	}

	var body struct {
		Permissions []string `json:"permissions"`
	}
	if err := c.BodyParser(&body); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "invalid_body", err.Error())
	}

	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("role_id = ?", id).Delete(&RolePermission{}).Error; err != nil {
			return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
		}
		if len(body.Permissions) > 0 {
			rows := make([]RolePermission, 0, len(body.Permissions))
			for _, p := range body.Permissions {
				rows = append(rows, RolePermission{RoleID: id, Permission: p})
			}
			if err := tx.Create(&rows).Error; err != nil {
				return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
			}
		}
		return response.OK(c, fiber.Map{"roleId": id, "permissions": body.Permissions})
	})
}

// UpdateMenus replaces all menu assignments for a role (DELETE + INSERT).
func (h *Handler) UpdateMenus(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	id := c.Params("id")
	db := h.svc.DB()

	// Verify role belongs to tenant (or is system).
	var role Role
	if err := db.Where("id = ? AND (tenant_id = ? OR is_system = true)", id, user.TenantID).
		First(&role).Error; err != nil {
		return response.Error(c, fiber.StatusNotFound, "not_found", "role not found")
	}

	var body struct {
		MenuIDs []string `json:"menuIds"`
	}
	if err := c.BodyParser(&body); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "invalid_body", err.Error())
	}

	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("role_id = ?", id).Delete(&RoleMenu{}).Error; err != nil {
			return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
		}
		if len(body.MenuIDs) > 0 {
			rows := make([]RoleMenu, 0, len(body.MenuIDs))
			for _, mid := range body.MenuIDs {
				rows = append(rows, RoleMenu{RoleID: id, MenuID: mid})
			}
			if err := tx.Create(&rows).Error; err != nil {
				return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
			}
		}
		return response.OK(c, fiber.Map{"roleId": id, "menuIds": body.MenuIDs})
	})
}
