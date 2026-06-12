package settings

import (
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"lapak-solo/api-go/internal/model"
	"lapak-solo/api-go/internal/response"
	catalogSvc "lapak-solo/api-go/services/catalog"
	storageSvc "lapak-solo/api-go/services/storage"
)

type Handler struct {
	svc     *catalogSvc.Service
	storage *storageSvc.Service
}

func NewHandler(s *catalogSvc.Service, st *storageSvc.Service) *Handler {
	return &Handler{svc: s, storage: st}
}

var allowedPaymentMethods = map[string]bool{
	"manual_transfer": true,
	"static_qris":     true,
	"xendit":          true,
}

// UpdatePaymentMethods sets which payment methods the seller accepts.
func (h *Handler) UpdatePaymentMethods(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	var body struct {
		Methods []string `json:"methods"`
	}
	if err := c.BodyParser(&body); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "invalid_body", err.Error())
	}
	clean := make([]string, 0, len(body.Methods))
	seen := map[string]bool{}
	for _, m := range body.Methods {
		m = strings.TrimSpace(m)
		if allowedPaymentMethods[m] && !seen[m] {
			seen[m] = true
			clean = append(clean, m)
		}
	}
	if len(clean) == 0 {
		clean = []string{"manual_transfer"} // never leave a store with no method
	}
	csv := strings.Join(clean, ",")
	if err := h.svc.DB().Model(&model.Tenant{}).Where("id = ?", user.TenantID).
		Updates(map[string]any{"payment_methods_enabled": csv, "updated_at": time.Now()}).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	return response.OK(c, fiber.Map{"ok": true, "paymentMethodsEnabled": csv})
}

// UploadQris stores the seller's static QRIS image and saves its URL.
func (h *Handler) UploadQris(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	fh, err := c.FormFile("qris")
	if err != nil {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "file 'qris' wajib diunggah")
	}
	f, err := fh.Open()
	if err != nil {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", err.Error())
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", err.Error())
	}
	ext := filepath.Ext(fh.Filename)
	if ext == "" {
		ext = ".png"
	}
	url, err := h.storage.Save("qris/"+user.TenantID+ext, data)
	if err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "storage_error", err.Error())
	}
	if err := h.svc.DB().Model(&model.Tenant{}).Where("id = ?", user.TenantID).
		Updates(map[string]any{"qris_image_url": url, "updated_at": time.Now()}).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	return response.OK(c, fiber.Map{"qrisImageUrl": url})
}

type TenantSettings struct {
	ID              string    `gorm:"type:uuid;primaryKey" json:"id"`
	Name            string    `gorm:"not null" json:"name"`
	Slug            string    `gorm:"not null" json:"slug"`
	StoreName       *string   `json:"storeName"`
	LogoURL         *string   `json:"logoUrl"`
	WhatsappNumber  *string   `json:"whatsappNumber"`
	City            *string   `json:"city"`
	FlatShippingCost int64    `json:"flatShippingCost"`
	Status          string    `json:"status"`
	CreatedAt       time.Time `json:"createdAt"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

func (TenantSettings) TableName() string { return "tenants" }

type settingsBody struct {
	StoreName        *string `json:"storeName"`
	City             *string `json:"city"`
	WhatsappNumber   *string `json:"whatsappNumber"`
	FlatShippingCost *int64  `json:"flatShippingCost"`
}

func (h *Handler) Get(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	tenantID := user.TenantID

	var settings TenantSettings
	if err := h.svc.DB().
		Select("id, name, slug, store_name, logo_url, whatsapp_number, city, flat_shipping_cost, status, created_at, updated_at").
		Where("id = ?", tenantID).
		First(&settings).Error; err != nil {
		return response.Error(c, fiber.StatusNotFound, "not_found", "tenant not found")
	}
	return response.OK(c, settings)
}

func (h *Handler) Update(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	tenantID := user.TenantID

	var body settingsBody
	if err := c.BodyParser(&body); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "invalid body")
	}

	updates := map[string]any{}
	if body.StoreName != nil {
		updates["store_name"] = body.StoreName
	}
	if body.City != nil {
		updates["city"] = body.City
	}
	if body.WhatsappNumber != nil {
		updates["whatsapp_number"] = body.WhatsappNumber
	}
	if body.FlatShippingCost != nil {
		updates["flat_shipping_cost"] = body.FlatShippingCost
	}

	if len(updates) == 0 {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "no fields to update")
	}

	if err := h.svc.DB().Model(&TenantSettings{}).
		Where("id = ?", tenantID).
		Updates(updates).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}

	// Return updated record.
	var settings TenantSettings
	if err := h.svc.DB().
		Select("id, name, slug, store_name, logo_url, whatsapp_number, city, flat_shipping_cost, status, created_at, updated_at").
		Where("id = ?", tenantID).
		First(&settings).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	return response.OK(c, settings)
}

// storeBody is the PATCH /settings/store payload (mirrors the TS storeSchema).
type storeBody struct {
	StoreName          *string `json:"storeName"`
	LogoURL            *string `json:"logoUrl"`
	WhatsappNumber     *string `json:"whatsappNumber"`
	InstagramURL       *string `json:"instagramUrl"`
	ReorderDiscountPct *int    `json:"reorderDiscountPct"`
}

// shippingBody is the PATCH /settings/shipping payload.
type shippingBody struct {
	FlatShippingCost *int64 `json:"flatShippingCost"`
}

func emptyToNil(s *string) any {
	if s == nil || *s == "" {
		return nil
	}
	return *s
}

// GetStore returns the full own-tenant record the dashboard shell + settings
// forms need: { tenant: {...} }. (The dashboard layout reads tenant.storeName.)
func (h *Handler) GetStore(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)

	var tenant model.Tenant
	if err := h.svc.DB().Where("id = ?", user.TenantID).First(&tenant).Error; err != nil {
		return response.Error(c, fiber.StatusNotFound, "not_found", "tenant not found")
	}
	return response.OK(c, fiber.Map{"tenant": tenant})
}

// UpdateStore patches the store profile (storeName required; empty optional
// fields are cleared to NULL, matching the TS handler).
func (h *Handler) UpdateStore(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)

	var body storeBody
	if err := c.BodyParser(&body); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "invalid body")
	}
	if body.StoreName == nil || *body.StoreName == "" {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "storeName is required")
	}

	updates := map[string]any{
		"store_name":      *body.StoreName,
		"logo_url":        emptyToNil(body.LogoURL),
		"whatsapp_number": emptyToNil(body.WhatsappNumber),
		"instagram_url":   emptyToNil(body.InstagramURL),
		"updated_at":      time.Now(),
	}
	// Reorder incentive %, clamped to 0..100. Only updated when present so the
	// field is optional in the PATCH body.
	if body.ReorderDiscountPct != nil {
		pct := *body.ReorderDiscountPct
		if pct < 0 {
			pct = 0
		}
		if pct > 100 {
			pct = 100
		}
		updates["reorder_discount_pct"] = pct
	}
	if err := h.svc.DB().Model(&model.Tenant{}).
		Where("id = ?", user.TenantID).
		Updates(updates).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	return response.OK(c, fiber.Map{"ok": true})
}

// UpdateShipping patches the tenant's flat shipping cost.
func (h *Handler) UpdateShipping(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)

	var body shippingBody
	if err := c.BodyParser(&body); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "invalid body")
	}
	if body.FlatShippingCost == nil || *body.FlatShippingCost < 0 {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "flatShippingCost must be a non-negative integer")
	}

	if err := h.svc.DB().Model(&model.Tenant{}).
		Where("id = ?", user.TenantID).
		Updates(map[string]any{"flat_shipping_cost": *body.FlatShippingCost, "updated_at": time.Now()}).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	return response.OK(c, fiber.Map{"ok": true})
}

// ShippingAddress mirrors seller_shipping_addresses (origin for cek-ongkir).
type ShippingAddress struct {
	ID          string  `gorm:"column:id" json:"id"`
	TenantID    string  `gorm:"column:tenant_id" json:"tenantId"`
	Label       *string `gorm:"column:label" json:"label"`
	ContactName *string `gorm:"column:contact_name" json:"contactName"`
	Phone       *string `gorm:"column:phone" json:"phone"`
	Province    *string `gorm:"column:province" json:"province"`
	City        *string `gorm:"column:city" json:"city"`
	District    *string `gorm:"column:district" json:"district"`
	PostalCode  *string `gorm:"column:postal_code" json:"postalCode"`
	AreaID      *string `gorm:"column:area_id" json:"areaId"`
	FullAddress *string `gorm:"column:full_address" json:"fullAddress"`
	IsDefault   bool    `gorm:"column:is_default" json:"isDefault"`
}

func (ShippingAddress) TableName() string { return "seller_shipping_addresses" }

// GetShippingAddress returns the tenant's default origin (or null).
func (h *Handler) GetShippingAddress(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	var rows []ShippingAddress
	if err := h.svc.DB().Where("tenant_id = ?", user.TenantID).
		Order("is_default DESC, created_at ASC").Limit(1).Find(&rows).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	var addr *ShippingAddress
	if len(rows) > 0 {
		addr = &rows[0]
	}
	return response.OK(c, fiber.Map{"address": addr})
}

type shippingAddressBody struct {
	Label       *string `json:"label"`
	ContactName *string `json:"contactName"`
	Phone       *string `json:"phone"`
	Province    *string `json:"province"`
	City        *string `json:"city"`
	District    *string `json:"district"`
	PostalCode  *string `json:"postalCode"`
	FullAddress *string `json:"fullAddress"`
}

// UpdateShippingAddress upserts the tenant's single default origin address.
func (h *Handler) UpdateShippingAddress(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	var body shippingAddressBody
	if err := c.BodyParser(&body); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "invalid_body", err.Error())
	}
	db := h.svc.DB()

	var existing []ShippingAddress
	db.Where("tenant_id = ?", user.TenantID).Order("is_default DESC, created_at ASC").Limit(1).Find(&existing)

	if len(existing) > 0 {
		err := db.Exec(`UPDATE seller_shipping_addresses
			SET label=?, contact_name=?, phone=?, province=?, city=?, district=?, postal_code=?, full_address=?,
			    is_default=true, updated_at=now()
			WHERE id=?`,
			body.Label, body.ContactName, body.Phone, body.Province, body.City, body.District, body.PostalCode, body.FullAddress,
			existing[0].ID).Error
		if err != nil {
			return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
		}
	} else {
		err := db.Exec(`INSERT INTO seller_shipping_addresses
			(id, tenant_id, label, contact_name, phone, province, city, district, postal_code, full_address, is_default)
			VALUES (gen_random_uuid(), ?, ?, ?, ?, ?, ?, ?, ?, ?, true)`,
			user.TenantID, body.Label, body.ContactName, body.Phone, body.Province, body.City, body.District, body.PostalCode, body.FullAddress).Error
		if err != nil {
			return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
		}
	}
	return response.OK(c, fiber.Map{"ok": true})
}
