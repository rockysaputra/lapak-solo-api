package bank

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

type BankAccount struct {
	ID                string    `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	TenantID          string    `gorm:"not null;index" json:"tenantId"`
	BankName          string    `gorm:"not null" json:"bankName"`
	AccountHolderName string    `gorm:"not null" json:"accountHolderName"`
	AccountNumber     string    `gorm:"not null" json:"accountNumber"`
	IsDefault         bool      `gorm:"not null;default:false" json:"isDefault"`
	CreatedAt         time.Time `json:"createdAt"`
	UpdatedAt         time.Time `json:"updatedAt"`
}

func (BankAccount) TableName() string { return "seller_bank_accounts" }

type bankBody struct {
	BankName          string `json:"bankName"`
	AccountHolderName string `json:"accountHolderName"`
	AccountNumber     string `json:"accountNumber"`
	IsDefault         bool   `json:"isDefault"`
}

func (h *Handler) List(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	tenantID := user.TenantID

	accounts := []BankAccount{}
	if err := h.svc.DB().
		Where("tenant_id = ?", tenantID).
		Order("created_at ASC").
		Find(&accounts).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	return response.OK(c, fiber.Map{"bankAccounts": accounts})
}

func (h *Handler) Create(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	tenantID := user.TenantID

	var body bankBody
	if err := c.BodyParser(&body); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "invalid body")
	}
	if body.BankName == "" || body.AccountHolderName == "" || body.AccountNumber == "" {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "bankName, accountHolderName, and accountNumber are required")
	}

	// If setting as default, clear other defaults first.
	if body.IsDefault {
		h.svc.DB().Model(&BankAccount{}).
			Where("tenant_id = ?", tenantID).
			Update("is_default", false)
	}

	account := BankAccount{
		TenantID:          tenantID,
		BankName:          body.BankName,
		AccountHolderName: body.AccountHolderName,
		AccountNumber:     body.AccountNumber,
		IsDefault:         body.IsDefault,
	}
	if err := h.svc.DB().Create(&account).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	return response.Created(c, account)
}

func (h *Handler) Update(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	tenantID := user.TenantID
	id := c.Params("id")

	var body bankBody
	if err := c.BodyParser(&body); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "invalid body")
	}

	var account BankAccount
	if err := h.svc.DB().
		Where("tenant_id = ? AND id = ?", tenantID, id).
		First(&account).Error; err != nil {
		return response.Error(c, fiber.StatusNotFound, "not_found", "bank account not found")
	}

	// If setting as default, clear other defaults first.
	if body.IsDefault {
		h.svc.DB().Model(&BankAccount{}).
			Where("tenant_id = ? AND id != ?", tenantID, id).
			Update("is_default", false)
	}

	updates := map[string]any{
		"bank_name":           body.BankName,
		"account_holder_name": body.AccountHolderName,
		"account_number":      body.AccountNumber,
		"is_default":          body.IsDefault,
	}
	if err := h.svc.DB().Model(&account).Updates(updates).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	return response.OK(c, account)
}

// SetDefault handles POST /bank-accounts/:id/default — makes :id the sole
// default account for the tenant.
func (h *Handler) SetDefault(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	tenantID := user.TenantID
	id := c.Params("id")

	var account BankAccount
	if err := h.svc.DB().
		Where("tenant_id = ? AND id = ?", tenantID, id).
		First(&account).Error; err != nil {
		return response.Error(c, fiber.StatusNotFound, "not_found", "bank account not found")
	}

	if err := h.svc.DB().Model(&BankAccount{}).
		Where("tenant_id = ? AND id != ?", tenantID, id).
		Update("is_default", false).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	if err := h.svc.DB().Model(&account).Update("is_default", true).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	account.IsDefault = true
	return response.OK(c, account)
}

func (h *Handler) Delete(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	tenantID := user.TenantID
	id := c.Params("id")

	result := h.svc.DB().
		Where("tenant_id = ? AND id = ?", tenantID, id).
		Delete(&BankAccount{})
	if result.Error != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", result.Error.Error())
	}
	if result.RowsAffected == 0 {
		return response.Error(c, fiber.StatusNotFound, "not_found", "bank account not found")
	}
	return response.NoContent(c)
}
