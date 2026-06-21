package routes

import (
	"github.com/gofiber/fiber/v2"
	ordersh "lapak-solo/api-go/handlers/orders"
	mw "lapak-solo/api-go/internal/middleware"
	"lapak-solo/api-go/internal/permissions"
	ordersSvc "lapak-solo/api-go/services/orders"
)

func registerOrders(app *fiber.App, d Deps, authMW fiber.Handler) {
	svc := ordersSvc.NewService(d.DB)
	h := ordersh.NewHandler(svc, d.Config.JWTSecret)

	g := app.Group("/orders", authMW, mw.RBAC(permissions.OrdersManage))
	g.Get("/", h.List)
	g.Get("/paged", h.ListPaged)
	g.Get("/:id", h.Get)
	g.Post("/:id/packing", h.Packing)
	g.Post("/:id/ship", h.Ship)
	g.Post("/:id/complete", h.Complete)
	g.Post("/:id/cancel", h.Cancel)
	g.Post("/:id/payment/approve", h.ApprovePayment)
	g.Post("/:id/payment/reject", h.RejectPayment)
}
