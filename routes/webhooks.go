package routes

import (
	"github.com/gofiber/fiber/v2"
	webhooksh "lapak-solo/api-go/handlers/webhooks"
	paymentSvc "lapak-solo/api-go/services/payment"
)

func registerWebhooks(app *fiber.App, d Deps) {
	svc := paymentSvc.NewService(d.DB, d.Config)
	h := webhooksh.NewHandler(svc, d.Config)

	g := app.Group("/webhooks")
	g.Post("/payment", h.Payment)
}
