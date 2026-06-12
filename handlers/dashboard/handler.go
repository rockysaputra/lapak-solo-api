package dashboard

import (
	"strconv"

	"github.com/gofiber/fiber/v2"
	"lapak-solo/api-go/internal/model"
	"lapak-solo/api-go/internal/response"
	analyticsSvc "lapak-solo/api-go/services/analytics"
)

type Handler struct {
	svc *analyticsSvc.Service
}

func NewHandler(s *analyticsSvc.Service) *Handler {
	return &Handler{svc: s}
}

func (h *Handler) Stats(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	stats, err := h.svc.GetStats(user.TenantID)
	if err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
	}
	return response.OK(c, fiber.Map{"stats": stats})
}

func (h *Handler) Analytics(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	analytics, err := h.svc.GetAnalytics(user.TenantID)
	if err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
	}
	return response.OK(c, fiber.Map{"analytics": analytics})
}

// ReorderFunnel handles GET /dashboard/reorder-funnel?days=30.
func (h *Handler) ReorderFunnel(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	days, _ := strconv.Atoi(c.Query("days", "30"))
	funnel, err := h.svc.GetReorderFunnel(user.TenantID, days)
	if err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
	}
	return response.OK(c, fiber.Map{"funnel": funnel})
}

// ReorderDue handles GET /dashboard/reorder-due?days=30 — the worklist of
// customers overdue for a reorder nudge.
func (h *Handler) ReorderDue(c *fiber.Ctx) error {
	user := c.Locals("user").(*model.SessionUser)
	days, _ := strconv.Atoi(c.Query("days", "30"))
	customers, err := h.svc.GetReorderDue(user.TenantID, days)
	if err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
	}
	return response.OK(c, fiber.Map{"customers": customers})
}
