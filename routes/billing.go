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

	// Seller self-service: view + pay OWN subscription. Only authMW — a seller
	// (SELLER_OWNER) must reach these to activate their store, and they do NOT
	// hold billing.manage (that is a platform permission). Both handlers scope to
	// the caller's own tenant, so there is no cross-tenant exposure.
	g := app.Group("/billing", authMW)
	g.Get("/", h.Get)
	g.Post("/subscribe", h.Subscribe)

	// Platform billing (PLATFORM_ADMIN — bypasses the RBAC gate).
	g.Get("/stats", mw.RBAC(permissions.BillingManage), h.Stats)
	g.Get("/subscriptions", mw.RBAC(permissions.BillingManage), h.Subscriptions)
	g.Get("/invoices", mw.RBAC(permissions.BillingManage), h.Invoices)
}
