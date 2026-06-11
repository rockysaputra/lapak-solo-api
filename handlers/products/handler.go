package products

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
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

func tenantID(c *fiber.Ctx) string {
	u, _ := c.Locals("user").(*model.SessionUser)
	if u == nil {
		return ""
	}
	return u.TenantID
}

// List handles GET /products with optional pagination and filters.
func (h *Handler) List(c *fiber.Ctx) error {
	tid := tenantID(c)
	q := c.Query("q")
	category := c.Query("category")
	status := c.Query("status")
	page, _ := strconv.Atoi(c.Query("page", "1"))
	pageSize, _ := strconv.Atoi(c.Query("pageSize", "20"))

	result, err := h.svc.ListPaged(tid, q, page, pageSize, category, status)
	if err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "internal_error", err.Error())
	}
	return response.OK(c, result)
}

// Create handles POST /products.
func (h *Handler) Create(c *fiber.Ctx) error {
	tid := tenantID(c)

	var input catalogSvc.CreateProductInput
	if err := c.BodyParser(&input); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "invalid_body", err.Error())
	}
	if input.Name == "" {
		return response.Error(c, fiber.StatusBadRequest, "validation_error", "name is required")
	}

	p, err := h.svc.CreateProduct(tid, input)
	if err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "internal_error", err.Error())
	}
	return response.Created(c, fiber.Map{"product": p})
}

// Get handles GET /products/:id.
func (h *Handler) Get(c *fiber.Ctx) error {
	tid := tenantID(c)
	id := c.Params("id")

	p, err := h.svc.GetByID(tid, id)
	if err != nil {
		if errors.Is(err, catalogSvc.ErrNotFound) {
			return response.Error(c, fiber.StatusNotFound, "not_found", "product not found")
		}
		return response.Error(c, fiber.StatusInternalServerError, "internal_error", err.Error())
	}

	images, _ := h.svc.ListImages(tid, id)
	variants, _ := h.svc.ListVariants(tid, id)

	return response.OK(c, fiber.Map{
		"product":  p,
		"images":   images,
		"variants": variants,
	})
}

// Update handles PUT /products/:id.
func (h *Handler) Update(c *fiber.Ctx) error {
	tid := tenantID(c)
	id := c.Params("id")

	var input catalogSvc.UpdateProductInput
	if err := c.BodyParser(&input); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "invalid_body", err.Error())
	}

	p, err := h.svc.UpdateProduct(tid, id, input)
	if err != nil {
		if errors.Is(err, catalogSvc.ErrNotFound) {
			return response.Error(c, fiber.StatusNotFound, "not_found", "product not found")
		}
		return response.Error(c, fiber.StatusInternalServerError, "internal_error", err.Error())
	}
	return response.OK(c, fiber.Map{"product": p})
}

// Delete handles DELETE /products/:id.
func (h *Handler) Delete(c *fiber.Ctx) error {
	tid := tenantID(c)
	id := c.Params("id")

	if err := h.svc.DeleteProduct(tid, id); err != nil {
		if errors.Is(err, catalogSvc.ErrNotFound) {
			return response.Error(c, fiber.StatusNotFound, "not_found", "product not found")
		}
		return response.Error(c, fiber.StatusInternalServerError, "internal_error", err.Error())
	}
	return response.NoContent(c)
}

// ListImages handles GET /products/:id/images.
func (h *Handler) ListImages(c *fiber.Ctx) error {
	tid := tenantID(c)
	productID := c.Params("id")

	images, err := h.svc.ListImages(tid, productID)
	if err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "internal_error", err.Error())
	}
	return response.OK(c, fiber.Map{"images": images})
}

// AddImage handles POST /products/:id/images (multipart, field "file").
func (h *Handler) AddImage(c *fiber.Ctx) error {
	tid := tenantID(c)
	productID := c.Params("id")

	if _, err := h.svc.GetByID(tid, productID); err != nil {
		if errors.Is(err, catalogSvc.ErrNotFound) {
			return response.Error(c, fiber.StatusNotFound, "not_found", "product not found")
		}
		return response.Error(c, fiber.StatusInternalServerError, "internal_error", err.Error())
	}

	fh, err := c.FormFile("file")
	if err != nil {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "file 'file' wajib diunggah")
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
	url, err := h.storage.Save(fmt.Sprintf("products/%s-%d%s", productID, time.Now().UnixNano(), ext), data)
	if err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "storage_error", err.Error())
	}
	if _, err := h.svc.AddImage(tid, productID, url); err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "internal_error", err.Error())
	}
	return response.Created(c, fiber.Map{"imageUrl": url})
}

// DeleteImage handles DELETE /products/:id/images/:imageId.
func (h *Handler) DeleteImage(c *fiber.Ctx) error {
	tid := tenantID(c)
	imageID := c.Params("imageId")

	if err := h.svc.DeleteImage(tid, imageID); err != nil {
		if errors.Is(err, catalogSvc.ErrNotFound) {
			return response.Error(c, fiber.StatusNotFound, "not_found", "image not found")
		}
		return response.Error(c, fiber.StatusInternalServerError, "internal_error", err.Error())
	}
	return response.NoContent(c)
}

// ListVariants handles GET /products/:id/variants.
func (h *Handler) ListVariants(c *fiber.Ctx) error {
	tid := tenantID(c)
	productID := c.Params("id")

	variants, err := h.svc.ListVariants(tid, productID)
	if err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "internal_error", err.Error())
	}
	return response.OK(c, fiber.Map{"variants": variants})
}

// CreateVariant handles POST /products/:id/variants.
func (h *Handler) CreateVariant(c *fiber.Ctx) error {
	tid := tenantID(c)
	productID := c.Params("id")

	if _, err := h.svc.GetByID(tid, productID); err != nil {
		if errors.Is(err, catalogSvc.ErrNotFound) {
			return response.Error(c, fiber.StatusNotFound, "not_found", "product not found")
		}
		return response.Error(c, fiber.StatusInternalServerError, "internal_error", err.Error())
	}

	var input catalogSvc.CreateVariantInput
	if err := c.BodyParser(&input); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "invalid_body", err.Error())
	}
	if input.VariantName == "" {
		return response.Error(c, fiber.StatusBadRequest, "validation_error", "variantName is required")
	}

	v, err := h.svc.AddVariant(tid, productID, input)
	if err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "internal_error", err.Error())
	}
	return response.Created(c, fiber.Map{"variant": v})
}

// UpdateVariant handles PUT /products/:id/variants/:variantId.
func (h *Handler) UpdateVariant(c *fiber.Ctx) error {
	tid := tenantID(c)
	variantID := c.Params("variantId")

	var input catalogSvc.UpdateVariantInput
	if err := c.BodyParser(&input); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "invalid_body", err.Error())
	}

	v, err := h.svc.UpdateVariant(tid, variantID, input)
	if err != nil {
		if errors.Is(err, catalogSvc.ErrNotFound) {
			return response.Error(c, fiber.StatusNotFound, "not_found", "variant not found")
		}
		return response.Error(c, fiber.StatusInternalServerError, "internal_error", err.Error())
	}
	return response.OK(c, v)
}

// DeleteVariant handles DELETE /products/:id/variants/:variantId.
func (h *Handler) DeleteVariant(c *fiber.Ctx) error {
	tid := tenantID(c)
	variantID := c.Params("variantId")

	if err := h.svc.DeleteVariant(tid, variantID); err != nil {
		if errors.Is(err, catalogSvc.ErrNotFound) {
			return response.Error(c, fiber.StatusNotFound, "not_found", "variant not found")
		}
		return response.Error(c, fiber.StatusInternalServerError, "internal_error", err.Error())
	}
	return response.NoContent(c)
}

func (h *Handler) ListPaged(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	page, _ := strconv.Atoi(c.Query("page", "1"))
	pageSize, _ := strconv.Atoi(c.Query("pageSize", "20"))
	result, err := h.svc.ListPaged(user.TenantID, c.Query("q"), page, pageSize, c.Query("category"), c.Query("status"))
	if err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "error", err.Error())
	}
	return response.OK(c, result)
}
