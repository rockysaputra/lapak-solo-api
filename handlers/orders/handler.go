package orders

import (
	"errors"
	"strconv"
	"time"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
	"lapak-solo/api-go/internal/model"
	"lapak-solo/api-go/internal/response"
	"lapak-solo/api-go/internal/signurl"
	ordersSvc "lapak-solo/api-go/services/orders"
)

const proofURLTTL = 15 * time.Minute

type Handler struct {
	svc    *ordersSvc.Service
	secret string // signs short-lived payment-proof URLs
}

func NewHandler(s *ordersSvc.Service, secret string) *Handler {
	return &Handler{svc: s, secret: secret}
}

func tenantID(c *fiber.Ctx) string {
	return c.Locals("user").(*model.SessionUser).TenantID
}

// List handles GET /orders
func (h *Handler) List(c *fiber.Ctx) error {
	page, _ := strconv.Atoi(c.Query("page", "1"))
	pageSize, _ := strconv.Atoi(c.Query("pageSize", "20"))

	var q, status *string
	if v := c.Query("q"); v != "" {
		q = &v
	}
	if v := c.Query("status"); v != "" {
		status = &v
	}

	result, err := h.svc.ListPaged(tenantID(c), q, status, page, pageSize)
	if err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
	}
	// GET /orders is the non-paged list the FE orderApi.list() consumes as
	// { orders: [...] }. (GET /orders/paged keeps the full paged envelope.)
	orders := result.Data
	if orders == nil {
		orders = []ordersSvc.Order{}
	}
	return response.OK(c, fiber.Map{"orders": orders})
}

// Get handles GET /orders/:id
func (h *Handler) Get(c *fiber.Ctx) error {
	id := c.Params("id")
	order, err := h.svc.GetWithItems(tenantID(c), id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return response.Error(c, fiber.StatusNotFound, "NOT_FOUND", "order not found")
		}
		return response.Error(c, fiber.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
	}
	// Proof images aren't on the public static mount — hand the seller a
	// short-lived signed link instead of the bare path.
	if order.Payment != nil && order.Payment.ProofURL != nil {
		signed := signurl.Append(h.secret, *order.Payment.ProofURL, proofURLTTL)
		order.Payment.ProofURL = &signed
	}
	return response.OK(c, order)
}

// Packing handles POST /orders/:id/packing  (PAID -> PACKING)
func (h *Handler) Packing(c *fiber.Ctx) error {
	return h.doTransition(c, ordersSvc.StatusPacking, nil)
}

// Ship handles POST /orders/:id/ship  (PACKING -> SHIPPED)
func (h *Handler) Ship(c *fiber.Ctx) error {
	var body struct {
		CourierName    string `json:"courierName"`
		TrackingNumber string `json:"trackingNumber"`
		CourierService string `json:"courierService"`
	}
	if err := c.BodyParser(&body); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "BAD_REQUEST", "invalid request body")
	}
	if body.CourierName == "" || body.TrackingNumber == "" {
		return response.Error(c, fiber.StatusBadRequest, "BAD_REQUEST", "courierName and trackingNumber are required")
	}

	now := time.Now().UTC()
	extra := map[string]interface{}{
		"courier_name":    body.CourierName,
		"tracking_number": body.TrackingNumber,
		"shipped_at":      now,
	}
	if body.CourierService != "" {
		extra["courier_service"] = body.CourierService
	}
	return h.doTransition(c, ordersSvc.StatusShipped, extra)
}

// Complete handles POST /orders/:id/complete  (SHIPPED -> COMPLETED)
func (h *Handler) Complete(c *fiber.Ctx) error {
	now := time.Now().UTC()
	return h.doTransition(c, ordersSvc.StatusCompleted, map[string]interface{}{
		"completed_at": now,
	})
}

// Cancel handles POST /orders/:id/cancel  (-> CANCELLED)
func (h *Handler) Cancel(c *fiber.Ctx) error {
	return h.doTransition(c, ordersSvc.StatusCancelled, nil)
}

// ApprovePayment confirms a manual payment (transfer / static QRIS) → PAID.
func (h *Handler) ApprovePayment(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	if err := h.svc.ApprovePayment(user.TenantID, c.Params("id"), user.ID); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "approve_error", err.Error())
	}
	return response.OK(c, fiber.Map{"ok": true, "status": ordersSvc.StatusPaid})
}

// RejectPayment rejects a manual payment → back to PENDING_PAYMENT.
func (h *Handler) RejectPayment(c *fiber.Ctx) error {
	var body struct {
		Reason string `json:"reason"`
	}
	_ = c.BodyParser(&body)
	tenantID := tenantID(c)
	if err := h.svc.RejectPayment(tenantID, c.Params("id"), body.Reason); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "reject_error", err.Error())
	}
	return response.OK(c, fiber.Map{"ok": true, "status": ordersSvc.StatusPendingPayment})
}

// doTransition is a shared helper for status-transition endpoints.
func (h *Handler) doTransition(c *fiber.Ctx, to ordersSvc.OrderStatus, extra map[string]interface{}) error {
	id := c.Params("id")
	err := h.svc.Transition(tenantID(c), id, to, extra)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return response.Error(c, fiber.StatusNotFound, "NOT_FOUND", "order not found")
		}
		return response.Error(c, fiber.StatusBadRequest, "INVALID_TRANSITION", err.Error())
	}
	return response.OK(c, fiber.Map{"status": to})
}

func (h *Handler) ListPaged(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	page, _ := strconv.Atoi(c.Query("page", "1"))
	pageSize, _ := strconv.Atoi(c.Query("pageSize", "20"))
	q := c.Query("q")
	status := c.Query("status")
	var qPtr, statusPtr *string
	if q != "" {
		qPtr = &q
	}
	if status != "" {
		statusPtr = &status
	}
	result, err := h.svc.ListPaged(user.TenantID, qPtr, statusPtr, page, pageSize)
	if err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "error", err.Error())
	}
	return response.OK(c, result)
}
