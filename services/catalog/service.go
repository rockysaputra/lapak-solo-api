package catalog

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"gorm.io/gorm"
	"lapak-solo/api-go/internal/model"
)

var ErrNotFound = errors.New("not found")
var ErrNotImplemented = errors.New("not implemented")

// ErrTenantNotFound is returned when a storefront request names a tenant slug
// (via x-tenant-slug) that does not exist. Handlers map it to HTTP 404 instead
// of 500, and it must never silently fall back to the default tenant.
var ErrTenantNotFound = errors.New("tenant not found")

// Local structs with correct column mappings (DB columns differ from model.go)

type ProductVariant struct {
	ID          string    `gorm:"primaryKey" json:"id"`
	TenantID    string    `gorm:"column:tenant_id" json:"tenantId"`
	ProductID   string    `gorm:"column:product_id" json:"productId"`
	VariantName string    `gorm:"column:variant_name" json:"variantName"`
	Price       int64     `gorm:"column:price" json:"price"`
	Stock       int       `gorm:"column:stock" json:"stock"`
	WeightGram  int       `gorm:"column:weight_gram" json:"weightGram"`
	SKU         *string   `gorm:"column:sku" json:"sku"`
	CreatedAt   time.Time `gorm:"column:created_at" json:"createdAt"`
	UpdatedAt   time.Time `gorm:"column:updated_at" json:"updatedAt"`
}

func (ProductVariant) TableName() string { return "product_variants" }

type ProductImage struct {
	ID        string    `gorm:"primaryKey" json:"id"`
	TenantID  string    `gorm:"column:tenant_id" json:"tenantId"`
	ProductID string    `gorm:"column:product_id" json:"productId"`
	ImageURL  string    `gorm:"column:image_url" json:"imageUrl"`
	SortOrder int       `gorm:"column:sort_order" json:"sortOrder"`
	CreatedAt time.Time `gorm:"column:created_at" json:"createdAt"`
}

func (ProductImage) TableName() string { return "product_images" }

// product_categories has NO slug column (etalase match products by name, not
// slug). Do not add a Slug field — GORM would write it on Create/Update and the
// INSERT fails with "column slug does not exist".
type ProductCategory struct {
	ID        string    `gorm:"primaryKey"`
	TenantID  string    `gorm:"column:tenant_id"`
	Name      string    `gorm:"column:name"`
	SortOrder int       `gorm:"column:sort_order"`
	CreatedAt time.Time `gorm:"column:created_at"`
	UpdatedAt time.Time `gorm:"column:updated_at"`
}

func (ProductCategory) TableName() string { return "product_categories" }

// ProductRow uses the real DB columns for products table.
type ProductRow struct {
	ID          string    `gorm:"column:id"          json:"id"`
	TenantID    string    `gorm:"column:tenant_id"   json:"-"`
	Name        string    `gorm:"column:name"        json:"name"`
	Slug        string    `gorm:"column:slug"        json:"slug"`
	Description *string   `gorm:"column:description" json:"description"`
	Price       int64     `gorm:"column:price"       json:"price"`
	WeightGram  int       `gorm:"column:weight_gram" json:"weightGram"`
	Stock       int       `gorm:"column:stock"       json:"stock"`
	TrackStock  bool      `gorm:"column:track_stock" json:"trackStock"`
	Status      string    `gorm:"column:status"      json:"status"`
	Category    *string   `gorm:"column:category"    json:"category"`
	Tag         *string   `gorm:"column:tag"         json:"tag"`
	SoldCount   int       `gorm:"column:sold_count"  json:"soldCount"`
	ReorderCycleDays *int  `gorm:"column:reorder_cycle_days" json:"reorderCycleDays"`
	CreatedAt   time.Time `gorm:"column:created_at"  json:"createdAt"`
	UpdatedAt   time.Time `gorm:"column:updated_at"  json:"updatedAt"`
}

func (ProductRow) TableName() string { return "products" }

// ProductEnriched wraps ProductRow with variant aggregate data.
type ProductEnriched struct {
	ProductRow
	VariantCount int   `json:"variantCount"`
	StockTotal   int   `json:"stockTotal"`
	PriceMin     int64 `json:"priceMin"`
	PriceMax     int64 `json:"priceMax"`
}

type variantAgg struct {
	ProductID string
	Count     int
	StockSum  int
	PriceMin  int64
	PriceMax  int64
}

// --- Input types ---

type CreateProductInput struct {
	Name        string  `json:"name"`
	Description *string `json:"description"`
	Price       int64   `json:"price"`
	WeightGram  int     `json:"weightGram"`
	Stock       int     `json:"stock"`
	TrackStock  bool    `json:"trackStock"`
	Status      string  `json:"status"`
	Category    *string `json:"category"`
	Tag         *string `json:"tag"`
	ReorderCycleDays *int `json:"reorderCycleDays"`
}

type UpdateProductInput struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
	Price       *int64  `json:"price"`
	WeightGram  *int    `json:"weightGram"`
	Stock       *int    `json:"stock"`
	TrackStock  *bool   `json:"trackStock"`
	Status      *string `json:"status"`
	Category    *string `json:"category"`
	Tag         *string `json:"tag"`
	// nil here means "leave unchanged"; the full product form always submits the
	// field (null when empty), and UpdateProduct writes it unconditionally so an
	// emptied field clears to NULL.
	ReorderCycleDays *int `json:"reorderCycleDays"`
}

type CreateVariantInput struct {
	VariantName string  `json:"variantName"`
	Price       int64   `json:"price"`
	Stock       int     `json:"stock"`
	WeightGram  int     `json:"weightGram"`
	SKU         *string `json:"sku"`
}

type UpdateVariantInput struct {
	VariantName *string `json:"variantName"`
	Price       *int64  `json:"price"`
	Stock       *int    `json:"stock"`
	WeightGram  *int    `json:"weightGram"`
	SKU         *string `json:"sku"`
}

type CreateCategoryInput struct {
	Name      string `json:"name"`
	SortOrder int    `json:"sortOrder"`
}

type UpdateCategoryInput struct {
	Name      *string `json:"name"`
	SortOrder *int    `json:"sortOrder"`
}

// ListPagedResult holds paginated products with enrichment.
type ListPagedResult struct {
	Items      []ProductEnriched `json:"items"`
	Total      int64             `json:"total"`
	Page       int               `json:"page"`
	PageSize   int               `json:"pageSize"`
	TotalPages int               `json:"totalPages"`
}

// TenantProfile is the flat storefront tenant shape the frontend expects.
type TenantProfile struct {
	ID               string           `json:"id"`
	Slug             string           `json:"slug"`
	Subdomain        string           `json:"subdomain"`
	StoreName        string           `json:"storeName"`
	LogoUrl          *string          `json:"logoUrl"`
	WhatsappNumber   *string          `json:"whatsappNumber"`
	InstagramUrl     *string          `json:"instagramUrl"`
	Status           string           `json:"status"`
	Verified         bool             `json:"verified"`
	City             *string          `json:"city"`
	FlatShippingCost int64            `json:"flatShippingCost"`
	PaymentMethodsEnabled string      `json:"paymentMethodsEnabled"`
	QrisImageURL     *string          `json:"qrisImageUrl"`
	ReorderDiscountPct int            `json:"reorderDiscountPct"`
	OwnerName        *string          `json:"ownerName"`
	CreatedAt        time.Time        `json:"createdAt"`
	DefaultBank      *DefaultBankInfo `json:"defaultBank"`
}

// DefaultBankInfo is the bank subset exposed on the storefront.
type DefaultBankInfo struct {
	BankName          string `json:"bankName"`
	AccountHolderName string `json:"accountHolderName"`
}

// StoreInfo is returned by GetStore.
type StoreInfo struct {
	Tenant TenantProfile `json:"tenant"`
}

// StorefrontBank holds default bank account info for the storefront.
type StorefrontBank struct {
	ID                string `gorm:"column:id"                  json:"id"`
	BankName          string `gorm:"column:bank_name"           json:"bankName"`
	AccountHolderName string `gorm:"column:account_holder_name" json:"accountHolderName"`
	AccountNumber     string `gorm:"column:account_number"      json:"accountNumber"`
	IsDefault         bool   `gorm:"column:is_default"          json:"isDefault"`
}

func (StorefrontBank) TableName() string { return "seller_bank_accounts" }

// StorefrontProduct is a product row enriched for the public storefront list.
type StorefrontProduct struct {
	ProductRow
	ImageUrl    *string `json:"imageUrl"`
	HasVariants bool    `json:"hasVariants"`
}

// StorefrontProductDetail includes images and variants for the detail page.
// The FE store.product() destructures { product, images, variants }, so the
// product must be nested (not flattened via struct embedding).
type StorefrontProductDetail struct {
	Product  ProductRow       `json:"product"`
	Images   []ProductImage   `json:"images"`
	Variants []ProductVariant `json:"variants"`
}

// Service holds the DB connection for all catalog operations.
type Service struct {
	db *gorm.DB
}

func NewService(db *gorm.DB) *Service {
	return &Service{db: db}
}

// DB exposes the raw gorm.DB for other packages that need it.
func (s *Service) DB() *gorm.DB { return s.db }

// slugify converts a name into a URL-safe slug.
var nonAlphanumDash = regexp.MustCompile(`[^a-z0-9-]`)
var multiDash = regexp.MustCompile(`-+`)

func slugify(name string) string {
	s := strings.ToLower(name)
	s = strings.ReplaceAll(s, " ", "-")
	s = nonAlphanumDash.ReplaceAllString(s, "")
	s = multiDash.ReplaceAllString(s, "-")
	return strings.Trim(s, "-")
}

// newUUID generates a UUID via Postgres.
func (s *Service) newUUID() string {
	var id string
	s.db.Raw("SELECT gen_random_uuid()").Scan(&id)
	return id
}

// =====================
// PRODUCT METHODS
// =====================

func (s *Service) ListAll(tenantID string) ([]ProductRow, error) {
	var products []ProductRow
	err := s.db.Where("tenant_id = ?", tenantID).Order("name").Find(&products).Error
	return products, err
}

func (s *Service) ListPaged(tenantID, q string, page, pageSize int, category, status string) (*ListPagedResult, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}

	query := s.db.Model(&ProductRow{}).Where("tenant_id = ?", tenantID)
	if q != "" {
		like := "%" + q + "%"
		query = query.Where("name ILIKE ? OR category ILIKE ?", like, like)
	}
	if category != "" {
		query = query.Where("category = ?", category)
	}
	if status != "" {
		query = query.Where("status = ?", status)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, err
	}

	var products []ProductRow
	offset := (page - 1) * pageSize
	if err := query.Order("name").Offset(offset).Limit(pageSize).Find(&products).Error; err != nil {
		return nil, err
	}

	ids := make([]string, len(products))
	for i, p := range products {
		ids[i] = p.ID
	}

	aggMap := map[string]variantAgg{}
	if len(ids) > 0 {
		var aggs []variantAgg
		err := s.db.Raw(
			"SELECT product_id, COUNT(*)::int as count, COALESCE(SUM(stock),0)::int as stock_sum, MIN(price)::bigint as price_min, MAX(price)::bigint as price_max FROM product_variants WHERE tenant_id = ? AND product_id IN ? GROUP BY product_id",
			tenantID, ids,
		).Scan(&aggs).Error
		if err != nil {
			return nil, err
		}
		for _, a := range aggs {
			aggMap[a.ProductID] = a
		}
	}

	enriched := make([]ProductEnriched, len(products))
	for i, p := range products {
		e := ProductEnriched{ProductRow: p}
		if agg, ok := aggMap[p.ID]; ok {
			e.VariantCount = agg.Count
			e.StockTotal = agg.StockSum
			e.PriceMin = agg.PriceMin
			e.PriceMax = agg.PriceMax
		} else {
			e.VariantCount = 0
			e.StockTotal = p.Stock
			e.PriceMin = p.Price
			e.PriceMax = p.Price
		}
		enriched[i] = e
	}

	totalPages := int((total + int64(pageSize) - 1) / int64(pageSize))
	return &ListPagedResult{
		Items:      enriched,
		Total:      total,
		Page:       page,
		PageSize:   pageSize,
		TotalPages: totalPages,
	}, nil
}

func (s *Service) GetByID(tenantID, id string) (*ProductRow, error) {
	var p ProductRow
	err := s.db.Where("tenant_id = ? AND id = ?", tenantID, id).First(&p).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &p, err
}

func (s *Service) GetBySlug(tenantID, slug string) (*ProductRow, error) {
	var p ProductRow
	err := s.db.Where("tenant_id = ? AND slug = ?", tenantID, slug).First(&p).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &p, err
}

func (s *Service) CreateProduct(tenantID string, input CreateProductInput) (*ProductRow, error) {
	status := input.Status
	if status == "" {
		status = "DRAFT"
	}
	now := time.Now()
	p := ProductRow{
		ID:          s.newUUID(),
		TenantID:    tenantID,
		Name:        input.Name,
		Slug:        slugify(input.Name),
		Description: input.Description,
		Price:       input.Price,
		WeightGram:  input.WeightGram,
		Stock:       input.Stock,
		TrackStock:  input.TrackStock,
		Status:      status,
		Category:    input.Category,
		Tag:         input.Tag,
		ReorderCycleDays: input.ReorderCycleDays,
		SoldCount:   0,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.db.Create(&p).Error; err != nil {
		return nil, err
	}
	return &p, nil
}

func (s *Service) UpdateProduct(tenantID, id string, input UpdateProductInput) (*ProductRow, error) {
	if _, err := s.GetByID(tenantID, id); err != nil {
		return nil, err
	}

	updates := map[string]interface{}{"updated_at": time.Now()}
	if input.Name != nil {
		updates["name"] = *input.Name
		updates["slug"] = slugify(*input.Name)
	}
	if input.Description != nil {
		updates["description"] = *input.Description
	}
	if input.Price != nil {
		updates["price"] = *input.Price
	}
	if input.WeightGram != nil {
		updates["weight_gram"] = *input.WeightGram
	}
	if input.Stock != nil {
		updates["stock"] = *input.Stock
	}
	if input.TrackStock != nil {
		updates["track_stock"] = *input.TrackStock
	}
	if input.Status != nil {
		updates["status"] = *input.Status
	}
	if input.Category != nil {
		updates["category"] = *input.Category
	}
	if input.Tag != nil {
		updates["tag"] = *input.Tag
	}
	// Written unconditionally (the product form always submits it): a nil pointer
	// clears reorder_cycle_days to NULL via GORM's map-based update.
	updates["reorder_cycle_days"] = input.ReorderCycleDays

	if err := s.db.Model(&ProductRow{}).
		Where("tenant_id = ? AND id = ?", tenantID, id).
		Updates(updates).Error; err != nil {
		return nil, err
	}

	return s.GetByID(tenantID, id)
}

func (s *Service) DeleteProduct(tenantID, id string) error {
	result := s.db.Where("tenant_id = ? AND id = ?", tenantID, id).Delete(&ProductRow{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// =====================
// IMAGE METHODS
// =====================

func (s *Service) ListImages(tenantID, productID string) ([]ProductImage, error) {
	var images []ProductImage
	err := s.db.Where("tenant_id = ? AND product_id = ?", tenantID, productID).
		Order("sort_order").Find(&images).Error
	return images, err
}

func (s *Service) AddImage(tenantID, productID, imageURL string) (*ProductImage, error) {
	var count int64
	s.db.Model(&ProductImage{}).Where("tenant_id = ? AND product_id = ?", tenantID, productID).Count(&count)

	img := ProductImage{
		ID:        s.newUUID(),
		TenantID:  tenantID,
		ProductID: productID,
		ImageURL:  imageURL,
		SortOrder: int(count),
		CreatedAt: time.Now(),
	}
	if err := s.db.Create(&img).Error; err != nil {
		return nil, err
	}
	return &img, nil
}

func (s *Service) DeleteImage(tenantID, imageID string) error {
	result := s.db.Where("tenant_id = ? AND id = ?", tenantID, imageID).Delete(&ProductImage{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// =====================
// VARIANT METHODS
// =====================

func (s *Service) ListVariants(tenantID, productID string) ([]ProductVariant, error) {
	var variants []ProductVariant
	err := s.db.Where("tenant_id = ? AND product_id = ?", tenantID, productID).
		Order("created_at").Find(&variants).Error
	return variants, err
}

func (s *Service) AddVariant(tenantID, productID string, input CreateVariantInput) (*ProductVariant, error) {
	now := time.Now()
	v := ProductVariant{
		ID:          s.newUUID(),
		TenantID:    tenantID,
		ProductID:   productID,
		VariantName: input.VariantName,
		Price:       input.Price,
		Stock:       input.Stock,
		WeightGram:  input.WeightGram,
		SKU:         input.SKU,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.db.Create(&v).Error; err != nil {
		return nil, err
	}
	return &v, nil
}

func (s *Service) UpdateVariant(tenantID, variantID string, input UpdateVariantInput) (*ProductVariant, error) {
	updates := map[string]interface{}{"updated_at": time.Now()}
	if input.VariantName != nil {
		updates["variant_name"] = *input.VariantName
	}
	if input.Price != nil {
		updates["price"] = *input.Price
	}
	if input.Stock != nil {
		updates["stock"] = *input.Stock
	}
	if input.WeightGram != nil {
		updates["weight_gram"] = *input.WeightGram
	}
	if input.SKU != nil {
		updates["sku"] = *input.SKU
	}

	result := s.db.Model(&ProductVariant{}).
		Where("tenant_id = ? AND id = ?", tenantID, variantID).
		Updates(updates)
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, ErrNotFound
	}

	var v ProductVariant
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, variantID).First(&v).Error; err != nil {
		return nil, err
	}
	return &v, nil
}

func (s *Service) DeleteVariant(tenantID, variantID string) error {
	result := s.db.Where("tenant_id = ? AND id = ?", tenantID, variantID).Delete(&ProductVariant{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// =====================
// CATEGORY METHODS
// =====================

func (s *Service) ListCategories(tenantID string) ([]ProductCategory, error) {
	var cats []ProductCategory
	err := s.db.Where("tenant_id = ?", tenantID).Order("sort_order, name").Find(&cats).Error
	return cats, err
}

// CategoryWithCount is the etalase shape the dashboard expects: each category
// plus its product count (products are matched to an etalase by NAME, since
// products.category stores the etalase name).
type CategoryWithCount struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	SortOrder    int    `json:"sortOrder"`
	ProductCount int    `json:"productCount"`
}

// ListCategoriesWithCounts returns all etalase for a tenant (each with its
// current product count) plus the tenant's total product count. Mirrors the TS
// listCategoriesWithCounts contract: { categories, totalProducts }.
func (s *Service) ListCategoriesWithCounts(tenantID string) ([]CategoryWithCount, int, error) {
	cats, err := s.ListCategories(tenantID)
	if err != nil {
		return nil, 0, err
	}

	// Product counts grouped by category name.
	type countRow struct {
		Name  *string `gorm:"column:name"`
		Count int     `gorm:"column:count"`
	}
	var counts []countRow
	if err := s.db.Raw(
		"SELECT category AS name, count(*)::int AS count FROM products WHERE tenant_id = ? GROUP BY category",
		tenantID,
	).Scan(&counts).Error; err != nil {
		return nil, 0, err
	}
	countByName := map[string]int{}
	total := 0
	for _, r := range counts {
		total += r.Count
		if r.Name != nil {
			countByName[*r.Name] = r.Count
		}
	}

	out := make([]CategoryWithCount, 0, len(cats))
	for _, c := range cats {
		out = append(out, CategoryWithCount{
			ID:           c.ID,
			Name:         c.Name,
			SortOrder:    c.SortOrder,
			ProductCount: countByName[c.Name],
		})
	}
	return out, total, nil
}

func (s *Service) CreateCategory(tenantID string, input CreateCategoryInput) (*ProductCategory, error) {
	now := time.Now()
	cat := ProductCategory{
		ID:        s.newUUID(),
		TenantID:  tenantID,
		Name:      input.Name,
		SortOrder: input.SortOrder,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := s.db.Create(&cat).Error; err != nil {
		return nil, err
	}
	return &cat, nil
}

func (s *Service) UpdateCategory(tenantID, id string, input UpdateCategoryInput) (*ProductCategory, error) {
	updates := map[string]interface{}{"updated_at": time.Now()}
	if input.Name != nil {
		updates["name"] = *input.Name
	}
	if input.SortOrder != nil {
		updates["sort_order"] = *input.SortOrder
	}

	result := s.db.Model(&ProductCategory{}).
		Where("tenant_id = ? AND id = ?", tenantID, id).
		Updates(updates)
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, ErrNotFound
	}

	var cat ProductCategory
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, id).First(&cat).Error; err != nil {
		return nil, err
	}
	return &cat, nil
}

func (s *Service) DeleteCategory(tenantID, id string) error {
	result := s.db.Where("tenant_id = ? AND id = ?", tenantID, id).Delete(&ProductCategory{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// =====================
// STOREFRONT METHODS
// =====================

// GetTenantID resolves the storefront tenant. Priority:
//  1. reqSlug — the per-request x-tenant-slug (subdomain / ?tenant= resolved in
//     the web proxy). An unknown reqSlug is ErrTenantNotFound (→ HTTP 404); it
//     must NOT fall back to the default, which would leak the wrong store.
//  2. DEFAULT_TENANT_SLUG env.
//  3. first tenant in DB (dev convenience when neither is set).
func (s *Service) GetTenantID(reqSlug string) (string, error) {
	reqSlug = strings.TrimSpace(reqSlug)
	var tenant model.Tenant
	if reqSlug != "" {
		// Only ACTIVE tenants are publicly resolvable. A PENDING/SUSPENDED store
		// is invisible to the storefront (browse, checkout, shipping, tracking)
		// until an admin activates it — this is the "pay to go live" gate.
		if err := s.db.Where("slug = ? AND status = ?", reqSlug, "ACTIVE").First(&tenant).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return "", ErrTenantNotFound
			}
			return "", err
		}
		return tenant.ID, nil
	}

	slug := os.Getenv("DEFAULT_TENANT_SLUG")
	if slug != "" {
		if err := s.db.Where("slug = ?", slug).First(&tenant).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return "", fmt.Errorf("tenant with slug %q not found", slug)
			}
			return "", err
		}
	} else {
		if err := s.db.Order("created_at").First(&tenant).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return "", errors.New("no tenant found")
			}
			return "", err
		}
	}
	return tenant.ID, nil
}

func (s *Service) GetStore(slug string) (*StoreInfo, error) {
	tenantID, err := s.GetTenantID(slug)
	if err != nil {
		return nil, err
	}

	var tenant model.Tenant
	if err := s.db.Where("id = ?", tenantID).First(&tenant).Error; err != nil {
		return nil, err
	}

	// Get owner (first user of tenant)
	var ownerName *string
	var owner model.User
	if err := s.db.Where("tenant_id = ?", tenantID).Order("created_at").First(&owner).Error; err == nil {
		ownerName = &owner.Name
	}

	// Get default bank account
	var defaultBank *DefaultBankInfo
	var bank StorefrontBank
	if err := s.db.Where("tenant_id = ? AND is_default = true", tenantID).First(&bank).Error; err == nil {
		defaultBank = &DefaultBankInfo{
			BankName:          bank.BankName,
			AccountHolderName: bank.AccountHolderName,
		}
	}

	profile := TenantProfile{
		ID:               tenant.ID,
		Slug:             tenant.Slug,
		Subdomain:        tenant.Subdomain,
		StoreName:        tenant.StoreName,
		LogoUrl:          tenant.LogoUrl,
		WhatsappNumber:   tenant.WhatsappNumber,
		InstagramUrl:     tenant.InstagramUrl,
		Status:           tenant.Status,
		Verified:         tenant.Verified,
		City:             tenant.City,
		FlatShippingCost: tenant.FlatShippingCost,
		PaymentMethodsEnabled: tenant.PaymentMethodsEnabled,
		QrisImageURL:     tenant.QrisImageURL,
		ReorderDiscountPct: tenant.ReorderDiscountPct,
		OwnerName:        ownerName,
		CreatedAt:        tenant.CreatedAt,
		DefaultBank:      defaultBank,
	}

	return &StoreInfo{Tenant: profile}, nil
}

func (s *Service) StorefrontListProducts(slug string) ([]StorefrontProduct, error) {
	tenantID, err := s.GetTenantID(slug)
	if err != nil {
		return nil, err
	}

	var products []ProductRow
	if err := s.db.Where("tenant_id = ? AND status = 'ACTIVE'", tenantID).
		Order("name").Find(&products).Error; err != nil {
		return nil, err
	}

	if len(products) == 0 {
		return []StorefrontProduct{}, nil
	}

	ids := make([]string, len(products))
	for i, p := range products {
		ids[i] = p.ID
	}

	// First image per product (DISTINCT ON)
	type imageRow struct {
		ProductID string `gorm:"column:product_id"`
		ImageURL  string `gorm:"column:image_url"`
	}
	var images []imageRow
	s.db.Raw(
		"SELECT DISTINCT ON (product_id) product_id, image_url FROM product_images WHERE tenant_id = ? AND product_id IN ? ORDER BY product_id, sort_order",
		tenantID, ids,
	).Scan(&images)
	imageMap := map[string]string{}
	for _, img := range images {
		imageMap[img.ProductID] = img.ImageURL
	}

	// Variant counts per product
	type variantCountRow struct {
		ProductID string `gorm:"column:product_id"`
		Count     int    `gorm:"column:count"`
	}
	var vcounts []variantCountRow
	s.db.Raw(
		"SELECT product_id, COUNT(*)::int as count FROM product_variants WHERE tenant_id = ? AND product_id IN ? GROUP BY product_id",
		tenantID, ids,
	).Scan(&vcounts)
	variantMap := map[string]int{}
	for _, vc := range vcounts {
		variantMap[vc.ProductID] = vc.Count
	}

	result := make([]StorefrontProduct, len(products))
	for i, p := range products {
		sp := StorefrontProduct{ProductRow: p}
		if url, ok := imageMap[p.ID]; ok {
			sp.ImageUrl = &url
		}
		sp.HasVariants = variantMap[p.ID] > 0
		result[i] = sp
	}
	return result, nil
}

func (s *Service) StorefrontGetProduct(tenantSlug, slug string) (*StorefrontProductDetail, error) {
	tenantID, err := s.GetTenantID(tenantSlug)
	if err != nil {
		return nil, err
	}

	var p ProductRow
	if err := s.db.Where("tenant_id = ? AND slug = ? AND status = 'ACTIVE'", tenantID, slug).First(&p).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}

	images, err := s.ListImages(tenantID, p.ID)
	if err != nil {
		return nil, err
	}

	variants, err := s.ListVariants(tenantID, p.ID)
	if err != nil {
		return nil, err
	}

	return &StorefrontProductDetail{
		Product:  p,
		Images:   images,
		Variants: variants,
	}, nil
}

// =====================
// STOREFRONT — extra routes
// =====================

type Carousel struct {
	ID        string    `gorm:"primaryKey"        json:"id"`
	TenantID  string    `gorm:"column:tenant_id"  json:"-"`
	Badge     *string   `gorm:"column:badge"      json:"badge"`
	Title     string    `gorm:"column:title"      json:"title"`
	Subtitle  *string   `gorm:"column:subtitle"   json:"subtitle"`
	Tint      *string   `gorm:"column:tint"       json:"tint"`
	SortOrder int       `gorm:"column:sort_order" json:"sortOrder"`
	IsActive  bool      `gorm:"column:is_active"  json:"isActive"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (Carousel) TableName() string { return "carousels" }

type Review struct {
	ID          string    `gorm:"column:id;primaryKey" json:"id"`
	TenantID    string    `gorm:"column:tenant_id"     json:"-"`
	ProductID   string    `gorm:"column:product_id"    json:"productId"`
	AuthorName  string    `gorm:"column:author_name"   json:"authorName"`
	Rating      int       `gorm:"column:rating"        json:"rating"`
	VariantName *string   `gorm:"column:variant_name"  json:"variantName"`
	Body        *string   `gorm:"column:body"          json:"body"`
	HasPhoto    bool      `gorm:"column:has_photo"     json:"hasPhoto"`
	SellerReply *string   `gorm:"column:seller_reply"  json:"sellerReply"`
	CreatedAt   time.Time `gorm:"column:created_at"    json:"createdAt"`
	UpdatedAt   time.Time `gorm:"column:updated_at"    json:"updatedAt"`
}

func (Review) TableName() string { return "product_reviews" }

// ReviewStats matches the FE ReviewStats type: { count, avg, counts:[5] }.
type ReviewStats struct {
	Count  int     `json:"count"`
	Avg    float64 `json:"avg"`
	Counts [5]int  `json:"counts"` // index 0=1star .. 4=5star
}

type StorefrontOrderPayment struct {
	Order        interface{}   `json:"order"`
	Payment      interface{}   `json:"payment"`
	BankAccounts []StorefrontBank `json:"bankAccounts"`
}

type orderRow struct {
	ID             string    `gorm:"column:id"              json:"id"`
	TenantID       string    `gorm:"column:tenant_id"       json:"-"`
	OrderNumber    string    `gorm:"column:order_number"    json:"orderNumber"`
	Status         string    `gorm:"column:status"          json:"status"`
	SubtotalAmount int64     `gorm:"column:subtotal_amount" json:"subtotalAmount"`
	ShippingCost   int64     `gorm:"column:shipping_cost"   json:"shippingCost"`
	TotalAmount    int64     `gorm:"column:total_amount"    json:"totalAmount"`
	BuyerName      string    `gorm:"column:buyer_name"      json:"buyerName"`
	CourierName    *string   `gorm:"column:courier_name"    json:"courierName"`
	CourierService *string   `gorm:"column:courier_service" json:"courierService"`
	TrackingNumber *string   `gorm:"column:tracking_number" json:"trackingNumber"`
	CreatedAt      time.Time `json:"createdAt"`
}

func (orderRow) TableName() string { return "orders" }

type paymentRow struct {
	ID         string     `gorm:"column:id"          json:"id"`
	Provider   string     `gorm:"column:provider"    json:"provider"`
	ExternalID string     `gorm:"column:external_id" json:"externalId"`
	Amount     int64      `gorm:"column:amount"      json:"amount"`
	Status     string     `gorm:"column:status"      json:"status"`
	QRISUrl    *string    `gorm:"column:qris_url"    json:"qrisUrl"`
	PaymentURL *string    `gorm:"column:payment_url" json:"paymentUrl"`
	Method     string     `gorm:"column:method"      json:"method"`
	ProofURL   *string    `gorm:"column:proof_url"   json:"proofUrl"`
	PaidAt     *time.Time `gorm:"column:paid_at"     json:"paidAt"`
}

func (paymentRow) TableName() string { return "payments" }

func (s *Service) StorefrontListCarousels(slug string) ([]Carousel, error) {
	tenantID, err := s.GetTenantID(slug)
	if err != nil {
		return nil, err
	}
	var rows []Carousel
	err = s.db.Where("tenant_id = ? AND is_active = true", tenantID).
		Order("sort_order").Find(&rows).Error
	return rows, err
}

func (s *Service) StorefrontListReviews(tenantSlug, slug string) ([]Review, ReviewStats, error) {
	tenantID, err := s.GetTenantID(tenantSlug)
	if err != nil {
		return nil, ReviewStats{}, err
	}
	var product ProductRow
	if err := s.db.Where("tenant_id = ? AND slug = ?", tenantID, slug).First(&product).Error; err != nil {
		return nil, ReviewStats{}, ErrNotFound
	}
	var reviews []Review
	s.db.Where("tenant_id = ? AND product_id = ?", tenantID, product.ID).
		Order("created_at DESC").Find(&reviews)

	stats := ReviewStats{}
	if len(reviews) > 0 {
		var total int
		for _, r := range reviews {
			total += r.Rating
			if r.Rating >= 1 && r.Rating <= 5 {
				stats.Counts[r.Rating-1]++
			}
		}
		stats.Count = len(reviews)
		stats.Avg = float64(total) / float64(len(reviews))
	}
	return reviews, stats, nil
}

func (s *Service) StorefrontGetProductByID(tenantSlug, id string) (*StorefrontProductDetail, error) {
	tenantID, err := s.GetTenantID(tenantSlug)
	if err != nil {
		return nil, err
	}
	var p ProductRow
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, id).First(&p).Error; err != nil {
		return nil, ErrNotFound
	}
	var images []ProductImage
	s.db.Where("tenant_id = ? AND product_id = ?", tenantID, p.ID).Order("sort_order").Find(&images)
	var variants []ProductVariant
	s.db.Where("tenant_id = ? AND product_id = ?", tenantID, p.ID).Order("created_at").Find(&variants)
	return &StorefrontProductDetail{Product: p, Images: images, Variants: variants}, nil
}

// signProof, when non-nil, rewrites the payment proof URL into a short-lived
// signed link (proofs are not served from the public static mount).
func (s *Service) StorefrontGetOrderPayment(tenantSlug, orderID string, signProof func(string) string) (*StorefrontOrderPayment, error) {
	tenantID, err := s.GetTenantID(tenantSlug)
	if err != nil {
		return nil, err
	}
	var order orderRow
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, orderID).First(&order).Error; err != nil {
		return nil, ErrNotFound
	}
	var payment paymentRow
	s.db.Where("tenant_id = ? AND order_id = ?", tenantID, orderID).First(&payment)
	if signProof != nil && payment.ProofURL != nil {
		signed := signProof(*payment.ProofURL)
		payment.ProofURL = &signed
	}

	var banks []StorefrontBank
	s.db.Where("tenant_id = ?", tenantID).Order("is_default DESC, created_at").Find(&banks)

	return &StorefrontOrderPayment{Order: order, Payment: payment, BankAccounts: banks}, nil
}

func (s *Service) StorefrontGetOrderByNumber(tenantSlug, orderNumber string) (*orderRow, error) {
	tenantID, err := s.GetTenantID(tenantSlug)
	if err != nil {
		return nil, err
	}
	var order orderRow
	if err := s.db.Where("tenant_id = ? AND order_number = ?", tenantID, orderNumber).First(&order).Error; err != nil {
		return nil, ErrNotFound
	}
	return &order, nil
}

func (s *Service) StorefrontGetTenantForReorder(slug string) (id, secret string, err error) {
	tenantID, err := s.GetTenantID(slug)
	if err != nil {
		return "", "", err
	}
	var row struct {
		ID                  string `gorm:"column:id"`
		ReorderSigningSecret string `gorm:"column:reorder_signing_secret"`
	}
	if err := s.db.Table("tenants").Select("id, reorder_signing_secret").
		Where("id = ?", tenantID).First(&row).Error; err != nil {
		return "", "", err
	}
	return row.ID, row.ReorderSigningSecret, nil
}
