package reviews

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

// Review maps to the product_reviews table (real columns: author_name, body,
// seller_reply, variant_name, has_photo — see Drizzle schema).
type Review struct {
	ID          string    `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	TenantID    string    `gorm:"column:tenant_id"    json:"tenantId"`
	ProductID   string    `gorm:"column:product_id"   json:"productId"`
	AuthorName  string    `gorm:"column:author_name"  json:"authorName"`
	Rating      int       `gorm:"column:rating"       json:"rating"`
	VariantName *string   `gorm:"column:variant_name" json:"variantName"`
	Body        *string   `gorm:"column:body"         json:"body"`
	HasPhoto    bool      `gorm:"column:has_photo"    json:"hasPhoto"`
	SellerReply *string   `gorm:"column:seller_reply" json:"sellerReply"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

func (Review) TableName() string { return "product_reviews" }

// reviewRow is the seller-inbox list shape: review + joined product name.
type reviewRow struct {
	ID          string    `json:"id"`
	TenantID    string    `json:"tenantId"`
	ProductID   string    `json:"productId"`
	AuthorName  string    `json:"authorName"`
	Rating      int       `json:"rating"`
	VariantName *string   `json:"variantName"`
	Body        *string   `json:"body"`
	HasPhoto    bool      `json:"hasPhoto"`
	SellerReply *string   `json:"sellerReply"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
	ProductName string    `json:"productName"`
}

type replyInput struct {
	Reply string `json:"reply"`
}

func (h *Handler) List(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	tenantID := user.TenantID

	query := `SELECT r.id, r.tenant_id, r.product_id, r.author_name, r.rating,
		r.variant_name, r.body, r.has_photo, r.seller_reply, r.created_at, r.updated_at,
		p.name AS product_name
		FROM product_reviews r
		JOIN products p ON p.id = r.product_id
		WHERE r.tenant_id = ?`
	args := []any{tenantID}
	if productID := c.Query("productId"); productID != "" {
		query += " AND r.product_id = ?"
		args = append(args, productID)
	}
	query += " ORDER BY r.created_at DESC"

	rows := []reviewRow{}
	if err := h.svc.DB().Raw(query, args...).Scan(&rows).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	return response.OK(c, fiber.Map{"reviews": rows})
}

func (h *Handler) Reply(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	tenantID := user.TenantID
	id := c.Params("id")

	var in replyInput
	if err := c.BodyParser(&in); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "invalid_body", err.Error())
	}
	if in.Reply == "" {
		return response.Error(c, fiber.StatusBadRequest, "validation_error", "reply is required")
	}

	result := h.svc.DB().
		Model(&Review{}).
		Where("tenant_id = ? AND id = ?", tenantID, id).
		Update("seller_reply", in.Reply)
	if result.Error != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", result.Error.Error())
	}
	if result.RowsAffected == 0 {
		return response.Error(c, fiber.StatusNotFound, "not_found", "review not found")
	}

	var review Review
	if err := h.svc.DB().
		Where("tenant_id = ? AND id = ?", tenantID, id).
		First(&review).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	return response.OK(c, review)
}
