package storefront

import (
	"errors"
	"io"
	"path/filepath"

	"github.com/gofiber/fiber/v2"
	"lapak-solo/api-go/internal/response"
	catalogSvc "lapak-solo/api-go/services/catalog"
	ordersSvc "lapak-solo/api-go/services/orders"
	reorderSvc "lapak-solo/api-go/services/reorder"
	shippingSvc "lapak-solo/api-go/services/shipping"
	storageSvc "lapak-solo/api-go/services/storage"
)

type Handler struct {
	catalog  *catalogSvc.Service
	orders   *ordersSvc.Service
	reorders *reorderSvc.Service
	storage  *storageSvc.Service
	shipping *shippingSvc.Service
}

func NewHandler(c *catalogSvc.Service, o *ordersSvc.Service, r *reorderSvc.Service, st *storageSvc.Service, sh *shippingSvc.Service) *Handler {
	return &Handler{catalog: c, orders: o, reorders: r, storage: st, shipping: sh}
}

// tenantSlug reads the per-request x-tenant-slug header (subdomain / ?tenant=
// resolved in the web proxy). Empty means "fall back to default tenant".
func tenantSlug(c *fiber.Ctx) string {
	return c.Get("X-Tenant-Slug")
}

// resolveErr maps a tenant-resolution failure to a response: an unknown tenant
// slug is a 404 store-not-found, anything else is a 500.
func resolveErr(c *fiber.Ctx, err error) error {
	if errors.Is(err, catalogSvc.ErrTenantNotFound) {
		return response.Error(c, fiber.StatusNotFound, "tenant_not_found", "Toko tidak ditemukan")
	}
	return response.Error(c, fiber.StatusInternalServerError, "error", err.Error())
}

// ShippingRates returns courier options for the buyer's cart + destination.
func (h *Handler) ShippingRates(c *fiber.Ctx) error {
	var body struct {
		Destination shippingSvc.Destination `json:"destination"`
		Items       []shippingSvc.CartItem  `json:"items"`
	}
	if err := c.BodyParser(&body); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", err.Error())
	}
	tenantID, err := h.catalog.GetTenantID(tenantSlug(c))
	if err != nil {
		return resolveErr(c, err)
	}
	opts, err := h.shipping.Rates(tenantID, body.Items, body.Destination)
	if err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "shipping_error", err.Error())
	}
	return response.OK(c, fiber.Map{"options": opts})
}

func (h *Handler) GetStore(c *fiber.Ctx) error {
	store, err := h.catalog.GetStore(tenantSlug(c))
	if err != nil {
		return resolveErr(c, err)
	}
	return response.OK(c, store)
}

func (h *Handler) ListProducts(c *fiber.Ctx) error {
	products, err := h.catalog.StorefrontListProducts(tenantSlug(c))
	if err != nil {
		return resolveErr(c, err)
	}
	return response.OK(c, fiber.Map{"products": products})
}

func (h *Handler) ListCarousels(c *fiber.Ctx) error {
	slides, err := h.catalog.StorefrontListCarousels(tenantSlug(c))
	if err != nil {
		return resolveErr(c, err)
	}
	return response.OK(c, fiber.Map{"slides": slides})
}

func (h *Handler) GetProductBySlug(c *fiber.Ctx) error {
	detail, err := h.catalog.StorefrontGetProduct(tenantSlug(c), c.Params("slug"))
	if err != nil {
		return response.Error(c, fiber.StatusNotFound, "not_found", "product not found")
	}
	return response.OK(c, detail)
}

func (h *Handler) GetProductByID(c *fiber.Ctx) error {
	detail, err := h.catalog.StorefrontGetProductByID(tenantSlug(c), c.Params("id"))
	if err != nil {
		return response.Error(c, fiber.StatusNotFound, "not_found", "product not found")
	}
	return response.OK(c, detail)
}

func (h *Handler) ListProductReviews(c *fiber.Ctx) error {
	reviews, stats, err := h.catalog.StorefrontListReviews(tenantSlug(c), c.Params("slug"))
	if err != nil {
		return response.Error(c, fiber.StatusNotFound, "not_found", "product not found")
	}
	return response.OK(c, fiber.Map{"reviews": reviews, "stats": stats})
}

func (h *Handler) ListCategories(c *fiber.Ctx) error {
	cats, err := h.catalog.ListCategories("")
	if err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "error", err.Error())
	}
	return response.OK(c, fiber.Map{"categories": cats})
}

func (h *Handler) Checkout(c *fiber.Ctx) error {
	var body struct {
		Cart           []ordersSvc.CartLine `json:"cart"`
		Buyer          ordersSvc.BuyerInfo  `json:"buyer"`
		ShippingCost   int64                `json:"shippingCost"`
		PaymentMethod  string               `json:"paymentMethod"`
		CourierName    string               `json:"courierName"`
		CourierService string               `json:"courierService"`
		ReorderToken   string               `json:"reorderToken"`
	}
	if err := c.BodyParser(&body); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", err.Error())
	}
	if len(body.Cart) == 0 {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "cart is empty")
	}
	method := body.PaymentMethod
	if method == "" {
		method = "manual_transfer"
	}

	slug := tenantSlug(c)
	tenantID, err := h.catalog.GetTenantID(slug)
	if err != nil {
		return resolveErr(c, err)
	}

	// Anti-tamper: if the buyer chose a courier, re-compute rates server-side and
	// confirm the submitted cost is one we actually offered.
	if body.CourierName != "" {
		items := make([]shippingSvc.CartItem, 0, len(body.Cart))
		for _, l := range body.Cart {
			vid := ""
			if l.VariantID != nil {
				vid = *l.VariantID
			}
			items = append(items, shippingSvc.CartItem{ProductID: l.ProductID, VariantID: vid, Quantity: l.Quantity})
		}
		dest := shippingSvc.Destination{}
		if body.Buyer.Province != nil {
			dest.Province = *body.Buyer.Province
		}
		if body.Buyer.City != nil {
			dest.City = *body.Buyer.City
		}
		if body.Buyer.PostalCode != nil {
			dest.PostalCode = *body.Buyer.PostalCode
		}
		opts, _ := h.shipping.Rates(tenantID, items, dest)
		if len(opts) > 0 {
			ok := false
			for _, o := range opts {
				if o.Cost == body.ShippingCost {
					ok = true
					break
				}
			}
			if !ok {
				return response.Error(c, fiber.StatusBadRequest, "invalid_shipping", "ongkir tidak valid, cek ongkir ulang")
			}
		}
	}

	// Reorder attribution (best-effort): a valid token stamps the order with
	// its reorder link id. Any failure silently degrades to no attribution —
	// it must never block the checkout.
	var reorderLinkID *string
	if body.ReorderToken != "" {
		if _, secret, err := h.catalog.StorefrontGetTenantForReorder(slug); err == nil {
			reorderLinkID = h.reorders.AttributeLink(tenantID, secret, body.ReorderToken)
		}
	}

	// Manual methods (transfer / static QRIS) create a PENDING payment with no
	// gateway invoice; the seller approves an uploaded proof. The mock provider
	// only matters for the auto/gateway path.
	result, err := h.orders.Checkout(tenantID, body.Cart, body.Buyer, body.ShippingCost, method, body.CourierName, body.CourierService, reorderLinkID, ordersSvc.MockInvoiceProvider{})
	if err != nil {
		return response.Error(c, fiber.StatusBadRequest, "checkout_error", err.Error())
	}
	return response.Created(c, result)
}

func (h *Handler) GetOrderPayment(c *fiber.Ctx) error {
	result, err := h.catalog.StorefrontGetOrderPayment(tenantSlug(c), c.Params("id"), h.storage.SignProofURL)
	if err != nil {
		return response.Error(c, fiber.StatusNotFound, "not_found", "order not found")
	}
	return response.OK(c, result)
}

// UploadProof accepts a buyer's payment-proof image (multipart field "proof"),
// stores it, and moves the order to WAITING_PAYMENT_CONFIRMATION.
func (h *Handler) UploadProof(c *fiber.Ctx) error {
	orderID := c.Params("id")
	fh, err := c.FormFile("proof")
	if err != nil {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "file 'proof' wajib diunggah")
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
		ext = ".jpg"
	}
	url, err := h.storage.Save("proofs/"+orderID+ext, data)
	if err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "storage_error", err.Error())
	}

	tenantID, err := h.catalog.GetTenantID(tenantSlug(c))
	if err != nil {
		return resolveErr(c, err)
	}
	if err := h.orders.AttachProof(tenantID, orderID, url); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "proof_error", err.Error())
	}
	return response.OK(c, fiber.Map{"proofUrl": url})
}

func (h *Handler) GetOrderByNumber(c *fiber.Ctx) error {
	order, err := h.catalog.StorefrontGetOrderByNumber(tenantSlug(c), c.Params("orderNumber"))
	if err != nil {
		return response.Error(c, fiber.StatusNotFound, "not_found", "order not found")
	}
	return response.OK(c, fiber.Map{"order": order})
}

func (h *Handler) GetReorderToken(c *fiber.Ctx) error {
	tenantID, secret, err := h.catalog.StorefrontGetTenantForReorder(tenantSlug(c))
	if err != nil {
		return resolveErr(c, err)
	}
	result := h.reorders.Resolve(tenantID, secret, c.Params("token"))
	// FE store.resolveReorder expects the discriminated union
	// { ok:true, result } | { ok:false, reason }, both as 2xx.
	if !result.OK {
		return response.OK(c, fiber.Map{"ok": false, "reason": result.Reason})
	}
	return response.OK(c, fiber.Map{"ok": true, "result": result.Result})
}

// MarkReorderOpen handles POST /store/reorder/:token/open — the fire-and-forget
// beacon the reorder page sends after it hydrates in a real browser. It records
// a human open (see reorder.MarkHumanOpen) and always returns 204; the beacon
// ignores the body, and a bad/expired token is a silent no-op by design.
func (h *Handler) MarkReorderOpen(c *fiber.Ctx) error {
	tenantID, secret, err := h.catalog.StorefrontGetTenantForReorder(tenantSlug(c))
	if err == nil {
		h.reorders.MarkHumanOpen(tenantID, secret, c.Params("token"))
	}
	return c.SendStatus(fiber.StatusNoContent)
}
