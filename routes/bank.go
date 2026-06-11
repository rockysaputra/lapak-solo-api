package routes

import (
	"github.com/gofiber/fiber/v2"
	bankh "lapak-solo/api-go/handlers/bank"
	mw "lapak-solo/api-go/internal/middleware"
	"lapak-solo/api-go/internal/permissions"
	catalogSvc "lapak-solo/api-go/services/catalog"
)

func registerBank(app *fiber.App, d Deps, authMW fiber.Handler) {
	svc := catalogSvc.NewService(d.DB)
	h := bankh.NewHandler(svc)

	// Gated by settings.manage (matches TS backend) — bank accounts live under
	// the seller's payment settings, which SELLER_OWNER manages.
	g := app.Group("/bank-accounts", authMW, mw.RBAC(permissions.SettingsManage))
	g.Get("/", h.List)
	g.Post("/", h.Create)
	g.Post("/:id/default", h.SetDefault)
	g.Put("/:id", h.Update)
	g.Delete("/:id", h.Delete)
}
