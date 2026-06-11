package routes

import (
	"github.com/gofiber/fiber/v2"
	disputesh "lapak-solo/api-go/handlers/disputes"
	mw "lapak-solo/api-go/internal/middleware"
	"lapak-solo/api-go/internal/permissions"
	catalogSvc "lapak-solo/api-go/services/catalog"
)

func registerDisputes(app *fiber.App, d Deps, authMW fiber.Handler) {
	svc := catalogSvc.NewService(d.DB)
	h := disputesh.NewHandler(svc)

	g := app.Group("/disputes", authMW, mw.RBAC(permissions.DisputesManage))
	g.Get("/", h.List)
	g.Get("/:id", h.Get)
	g.Post("/:id/action", h.Act)
}
