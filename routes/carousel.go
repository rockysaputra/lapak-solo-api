package routes

import (
	"github.com/gofiber/fiber/v2"
	carouselh "lapak-solo/api-go/handlers/carousel"
	mw "lapak-solo/api-go/internal/middleware"
	"lapak-solo/api-go/internal/permissions"
	catalogSvc "lapak-solo/api-go/services/catalog"
)

func registerCarousel(app *fiber.App, d Deps, authMW fiber.Handler) {
	svc := catalogSvc.NewService(d.DB)
	h := carouselh.NewHandler(svc)

	// Gated by settings.manage (matches TS backend) — SELLER_OWNER has no
	// carousel.manage key, so that gate 403'd the carousel settings page.
	g := app.Group("/carousel", authMW, mw.RBAC(permissions.SettingsManage))
	g.Get("/", h.List)
	g.Post("/", h.Create)
	// FE updates via PATCH (TS reference contract).
	g.Patch("/:id", h.Update)
	g.Delete("/:id", h.Delete)
}
