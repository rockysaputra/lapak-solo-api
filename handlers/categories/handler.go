package categories

import (
	"errors"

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

func tenantID(c *fiber.Ctx) string {
	u, _ := c.Locals("user").(*model.SessionUser)
	if u == nil {
		return ""
	}
	return u.TenantID
}

// List handles GET /categories — returns { categories, totalProducts } with a
// per-category product count, matching the FE Etalase sidebar contract.
func (h *Handler) List(c *fiber.Ctx) error {
	tid := tenantID(c)

	cats, total, err := h.svc.ListCategoriesWithCounts(tid)
	if err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "internal_error", err.Error())
	}
	return response.OK(c, fiber.Map{"categories": cats, "totalProducts": total})
}

// Create handles POST /categories.
func (h *Handler) Create(c *fiber.Ctx) error {
	tid := tenantID(c)

	var input catalogSvc.CreateCategoryInput
	if err := c.BodyParser(&input); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "invalid_body", err.Error())
	}
	if input.Name == "" {
		return response.Error(c, fiber.StatusBadRequest, "validation_error", "name is required")
	}

	cat, err := h.svc.CreateCategory(tid, input)
	if err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "internal_error", err.Error())
	}
	return response.Created(c, fiber.Map{"category": catalogSvc.CategoryWithCount{
		ID:           cat.ID,
		Name:         cat.Name,
		SortOrder:    cat.SortOrder,
		ProductCount: 0,
	}})
}

// Update handles PUT /categories/:id.
func (h *Handler) Update(c *fiber.Ctx) error {
	tid := tenantID(c)
	id := c.Params("id")

	var input catalogSvc.UpdateCategoryInput
	if err := c.BodyParser(&input); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "invalid_body", err.Error())
	}

	cat, err := h.svc.UpdateCategory(tid, id, input)
	if err != nil {
		if errors.Is(err, catalogSvc.ErrNotFound) {
			return response.Error(c, fiber.StatusNotFound, "not_found", "category not found")
		}
		return response.Error(c, fiber.StatusInternalServerError, "internal_error", err.Error())
	}
	return response.OK(c, cat)
}

// Delete handles DELETE /categories/:id.
func (h *Handler) Delete(c *fiber.Ctx) error {
	tid := tenantID(c)
	id := c.Params("id")

	if err := h.svc.DeleteCategory(tid, id); err != nil {
		if errors.Is(err, catalogSvc.ErrNotFound) {
			return response.Error(c, fiber.StatusNotFound, "not_found", "category not found")
		}
		return response.Error(c, fiber.StatusInternalServerError, "internal_error", err.Error())
	}
	return response.NoContent(c)
}
