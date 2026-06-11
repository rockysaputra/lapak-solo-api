package routes

import (
	"github.com/gofiber/fiber/v2"
	reviewsh "lapak-solo/api-go/handlers/reviews"
	mw "lapak-solo/api-go/internal/middleware"
	"lapak-solo/api-go/internal/permissions"
	catalogSvc "lapak-solo/api-go/services/catalog"
)

func registerReviews(app *fiber.App, d Deps, authMW fiber.Handler) {
	svc := catalogSvc.NewService(d.DB)
	h := reviewsh.NewHandler(svc)

	// Gated by products.manage (matches TS backend) — SELLER_OWNER has no
	// reviews.manage key, so that gate 403'd the whole reviews page.
	g := app.Group("/reviews", authMW, mw.RBAC(permissions.ProductsManage))
	g.Get("/", h.List)
	// FE replies via POST (TS reference contract).
	g.Post("/:id/reply", h.Reply)
}
