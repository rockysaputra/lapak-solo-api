package model

import "time"

// SessionUser is the authenticated user injected by auth middleware via c.Locals("user").
// JSON tags emit camelCase so /auth/login and /auth/me match the frontend contract
// (FE reads user.roleSlug, user.permissions, user.tenantId). Role mirrors RoleSlug
// because the FE SessionUser type also reads user.role.
type SessionUser struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Email       string   `json:"email"`
	RoleID      string   `json:"roleId"`
	RoleSlug    string   `json:"roleSlug"`
	Role        string   `json:"role"`
	Permissions []string `json:"permissions"`
	TenantID    string   `json:"tenantId"`
}

// --- GORM Models ---

type Tenant struct {
	ID                   string    `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	Slug                 string    `gorm:"unique;not null" json:"slug"`
	Subdomain            string    `gorm:"not null" json:"subdomain"`
	CustomDomain         *string   `gorm:"column:custom_domain" json:"customDomain"`
	StoreName            string    `gorm:"column:store_name;not null" json:"storeName"`
	LogoUrl              *string   `gorm:"column:logo_url" json:"logoUrl"`
	WhatsappNumber       *string   `gorm:"column:whatsapp_number" json:"whatsappNumber"`
	InstagramUrl         *string   `gorm:"column:instagram_url" json:"instagramUrl"`
	Status               string    `gorm:"not null" json:"status"`
	Plan                 string    `gorm:"not null" json:"plan"`
	Category             *string   `json:"category"`
	City                 *string   `json:"city"`
	Verified             bool      `gorm:"not null" json:"verified"`
	FlatShippingCost     int64     `gorm:"column:flat_shipping_cost;not null" json:"flatShippingCost"`
	PaymentMethodsEnabled string   `gorm:"column:payment_methods_enabled;not null" json:"paymentMethodsEnabled"`
	QrisImageURL         *string   `gorm:"column:qris_image_url" json:"qrisImageUrl"`
	ReorderSigningSecret string    `gorm:"column:reorder_signing_secret;not null" json:"-"`
	ReorderDiscountPct   int       `gorm:"column:reorder_discount_pct;not null" json:"reorderDiscountPct"`
	CreatedAt            time.Time `json:"createdAt"`
	UpdatedAt            time.Time `json:"updatedAt"`
}

type User struct {
	ID        string    `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	TenantID  string    `gorm:"type:uuid;not null;index" json:"tenantId"`
	Name      string    `gorm:"not null" json:"name"`
	Email     string    `gorm:"not null" json:"email"`
	PasswordHash string    `gorm:"column:password_hash;not null" json:"-"`
	RoleID    string    `gorm:"type:uuid;not null" json:"roleId"`
	Role      Role      `gorm:"foreignKey:RoleID" json:"role,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type Role struct {
	ID          string           `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	TenantID    *string          `gorm:"type:uuid;index" json:"tenantId"`
	Name        string           `gorm:"not null" json:"name"`
	Slug        string           `gorm:"not null" json:"slug"`
	Permissions []RolePermission `gorm:"foreignKey:RoleID" json:"permissions,omitempty"`
	CreatedAt   time.Time        `json:"createdAt"`
	UpdatedAt   time.Time        `json:"updatedAt"`
}

type RolePermission struct {
	ID         string `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	RoleID     string `gorm:"type:uuid;not null;index" json:"roleId"`
	Permission string `gorm:"not null" json:"permission"`
}

type Session struct {
	ID        string    `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	UserID    string    `gorm:"type:uuid;not null;index" json:"userId"`
	TokenHash string    `gorm:"not null;unique" json:"-"`
	ExpiresAt time.Time `gorm:"not null" json:"expiresAt"`
	CreatedAt time.Time `json:"createdAt"`
}

type Product struct {
	ID          string           `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	TenantID    string           `gorm:"type:uuid;not null;index" json:"tenantId"`
	Name        string           `gorm:"not null" json:"name"`
	Slug        string           `gorm:"not null" json:"slug"`
	Description *string          `json:"description"`
	Status      string           `gorm:"not null;default:'draft'" json:"status"`
	CategoryID  *string          `gorm:"type:uuid" json:"categoryId"`
	Variants    []ProductVariant `gorm:"foreignKey:ProductID" json:"variants,omitempty"`
	Images      []ProductImage   `gorm:"foreignKey:ProductID" json:"images,omitempty"`
	CreatedAt   time.Time        `json:"createdAt"`
	UpdatedAt   time.Time        `json:"updatedAt"`
}

type ProductVariant struct {
	ID          string    `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	ProductID   string    `gorm:"type:uuid;not null;index" json:"productId"`
	VariantName string    `gorm:"column:variant_name;not null" json:"variantName"`
	Price       int64     `gorm:"not null" json:"price"`
	Stock       int       `gorm:"not null;default:0" json:"stock"`
	SKU         *string   `json:"sku"`
	WeightGram  int       `gorm:"column:weight_gram" json:"weightGram"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

type ProductImage struct {
	ID        string    `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	ProductID string    `gorm:"type:uuid;not null;index" json:"productId"`
	ImageURL  string    `gorm:"column:image_url;not null" json:"imageUrl"`
	SortOrder int       `gorm:"column:sort_order;not null;default:0" json:"sortOrder"`
	CreatedAt time.Time `json:"createdAt"`
}

type ProductCategory struct {
	ID        string    `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	TenantID  string    `gorm:"type:uuid;not null;index" json:"tenantId"`
	Name      string    `gorm:"not null" json:"name"`
	Slug      string    `gorm:"not null" json:"slug"`
	ParentID  *string   `gorm:"type:uuid" json:"parentId"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type Order struct {
	ID              string      `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	TenantID        string      `gorm:"type:uuid;not null;index" json:"tenantId"`
	CustomerID      string      `gorm:"type:uuid;not null;index" json:"customerId"`
	OrderNumber     string      `gorm:"column:order_number;not null;unique" json:"orderNumber"`
	Status          string      `gorm:"not null;default:'PENDING_PAYMENT'" json:"status"`
	TotalAmount     int64       `gorm:"column:total_amount;not null" json:"totalAmount"`
	BuyerName       string      `gorm:"column:buyer_name;not null" json:"buyerName"`
	BuyerPhone      string      `gorm:"column:buyer_phone;not null" json:"buyerPhone"`
	BuyerAddress    string      `gorm:"column:buyer_address;not null" json:"buyerAddress"`
	BuyerCity       string      `gorm:"column:buyer_city;not null" json:"buyerCity"`
	CourierName     *string     `gorm:"column:courier_name" json:"courierName"`
	CourierService  *string     `gorm:"column:courier_service" json:"courierService"`
	TrackingNumber  *string     `gorm:"column:tracking_number" json:"trackingNumber"`
	ShippedAt       *time.Time  `gorm:"column:shipped_at" json:"shippedAt"`
	CompletedAt     *time.Time  `gorm:"column:completed_at" json:"completedAt"`
	Items           []OrderItem `gorm:"foreignKey:OrderID" json:"items,omitempty"`
	Payment         *Payment    `gorm:"foreignKey:OrderID" json:"payment,omitempty"`
	CreatedAt       time.Time   `json:"createdAt"`
	UpdatedAt       time.Time   `json:"updatedAt"`
}

type OrderItem struct {
	ID        string    `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	OrderID   string    `gorm:"type:uuid;not null;index" json:"orderId"`
	VariantID string    `gorm:"type:uuid;not null" json:"variantId"`
	Name      string    `gorm:"not null" json:"name"`
	Price     int64     `gorm:"not null" json:"price"`
	Quantity  int       `gorm:"not null" json:"quantity"`
	Subtotal  int64     `gorm:"not null" json:"subtotal"`
	CreatedAt time.Time `json:"createdAt"`
}

type Payment struct {
	ID         string     `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	OrderID    string     `gorm:"type:uuid;not null;unique" json:"orderId"`
	TenantID   string     `gorm:"type:uuid;not null;index" json:"tenantId"`
	Provider   string     `gorm:"not null" json:"provider"`
	ExternalID string     `gorm:"not null" json:"externalId"`
	Amount     int64      `gorm:"not null" json:"amount"`
	Status     string     `gorm:"not null;default:'pending'" json:"status"`
	PaymentURL *string    `gorm:"column:payment_url" json:"paymentUrl"`
	QRISUrl    *string    `gorm:"column:qris_url" json:"qrisUrl"`
	Method     string     `gorm:"column:method" json:"method"`
	ProofURL   *string    `gorm:"column:proof_url" json:"proofUrl"`
	PaidAt     *time.Time `json:"paidAt"`
	CreatedAt  time.Time  `json:"createdAt"`
	UpdatedAt  time.Time  `json:"updatedAt"`
}

type Customer struct {
	ID        string    `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	TenantID  string    `gorm:"type:uuid;not null;index" json:"tenantId"`
	Name      string    `gorm:"not null" json:"name"`
	Phone     string    `gorm:"not null" json:"phone"`
	Email     *string   `json:"email"`
	Address   *string   `json:"address"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type SellerBankAccount struct {
	ID            string    `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	TenantID      string    `gorm:"type:uuid;not null;index" json:"tenantId"`
	BankName      string    `gorm:"not null" json:"bankName"`
	AccountNumber string    `gorm:"not null" json:"accountNumber"`
	AccountHolderName string    `gorm:"column:account_holder_name;not null" json:"accountHolderName"`
	IsDefault     bool      `gorm:"not null;default:false" json:"isDefault"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

type Notification struct {
	ID        string    `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	TenantID  string    `gorm:"type:uuid;not null;index" json:"tenantId"`
	UserID    string    `gorm:"type:uuid;not null;index" json:"userId"`
	Title     string    `gorm:"not null" json:"title"`
	Body      string    `gorm:"not null" json:"body"`
	IsRead    bool      `gorm:"not null;default:false" json:"isRead"`
	CreatedAt time.Time `json:"createdAt"`
}

type Carousel struct {
	ID        string    `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	TenantID  string    `gorm:"type:uuid;not null;index" json:"tenantId"`
	ImageURL  string    `gorm:"not null" json:"imageUrl"`
	LinkURL   *string   `json:"linkUrl"`
	Position  int       `gorm:"not null;default:0" json:"position"`
	IsActive  bool      `gorm:"not null;default:true" json:"isActive"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type ProductReview struct {
	ID        string    `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	TenantID  string    `gorm:"type:uuid;not null;index" json:"tenantId"`
	ProductID string    `gorm:"type:uuid;not null;index" json:"productId"`
	OrderID   string    `gorm:"type:uuid;not null" json:"orderId"`
	Rating    int       `gorm:"not null" json:"rating"`
	Comment   *string   `json:"comment"`
	Reply     *string   `json:"reply"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type ReorderLink struct {
	ID        string    `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	TenantID  string    `gorm:"type:uuid;not null;index" json:"tenantId"`
	OrderID   string    `gorm:"type:uuid;not null" json:"orderId"`
	Token     string    `gorm:"unique;not null" json:"token"`
	ExpiresAt time.Time `gorm:"not null" json:"expiresAt"`
	CreatedAt time.Time `json:"createdAt"`
}

type Menu struct {
	ID        string    `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	TenantID  string    `gorm:"type:uuid;not null;index" json:"tenantId"`
	Key       string    `gorm:"not null" json:"key"`
	Label     string    `gorm:"not null" json:"label"`
	Path      string    `gorm:"not null" json:"path"`
	Icon      *string   `json:"icon"`
	ParentID  *string   `gorm:"type:uuid;column:parent_id" json:"parentId"`
	SortOrder int       `gorm:"column:sort_order;not null;default:0" json:"sortOrder"`
	IsActive  bool      `gorm:"not null;default:true" json:"isActive"`
}
