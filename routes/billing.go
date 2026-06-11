package routes

import (
	"github.com/gofiber/fiber/v2"
	billingh "lapak-solo/api-go/handlers/billing"
	mw "lapak-solo/api-go/internal/middleware"
	"lapak-solo/api-go/internal/permissions"
	catalogSvc "lapak-solo/api-go/services/catalog"
)

func registerBilling(app *fiber.App, d Deps, authMW fiber.Handler) {
	svc := catalogSvc.NewService(d.DB)
	h := billingh.NewHandler(svc)

	g := app.Group("/billing", authMW, mw.RBAC(permissions.BillingManage))
	g.Get("/", h.Get)
	g.Post("/subscribe", h.Subscribe)
	// Platform billing (admin) — PLATFORM_ADMIN bypasses the RBAC gate.
	g.Get("/stats", h.Stats)
	g.Get("/subscriptions", h.Subscriptions)
	g.Get("/invoices", h.Invoices)
}
