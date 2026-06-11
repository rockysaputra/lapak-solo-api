package webhooks

import (
	"errors"

	"github.com/gofiber/fiber/v2"
	"lapak-solo/api-go/internal/config"
	"lapak-solo/api-go/internal/response"
	paymentSvc "lapak-solo/api-go/services/payment"
)

type Handler struct {
	svc *paymentSvc.Service
	cfg *config.Config
}

func NewHandler(s *paymentSvc.Service, cfg *config.Config) *Handler {
	return &Handler{svc: s, cfg: cfg}
}

// Payment handles POST /webhooks/payment.
// Always returns 200 once the payload is accepted (prevents Xendit retries).
// Returns 401 for bad callback token, 400 for unparseable body.
func (h *Handler) Payment(c *fiber.Ctx) error {
	token := c.Get("x-callback-token")
	rawBody := string(c.Body())

	result, err := h.svc.HandleWebhook(token, rawBody)
	if err != nil {
		switch {
		case errors.Is(err, paymentSvc.ErrUnauthorized):
			return response.Error(c, fiber.StatusUnauthorized, "UNAUTHORIZED", "invalid callback token")
		case errors.Is(err, paymentSvc.ErrBadPayload):
			return response.Error(c, fiber.StatusBadRequest, "BAD_PAYLOAD", "could not parse webhook payload")
		default:
			return response.Error(c, fiber.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		}
	}

	switch result {
	case "PAID", "EXPIRED":
		return response.OK(c, fiber.Map{"ok": true, "status": result})
	case "ignore":
		return response.OK(c, fiber.Map{"ok": true, "ignored": true})
	default:
		// "unknown payment", "ok", etc.
		return response.OK(c, fiber.Map{"ok": true, "note": result})
	}
}
