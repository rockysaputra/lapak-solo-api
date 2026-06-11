package routes

import (
	"github.com/gofiber/fiber/v2"
	categoriesh "lapak-solo/api-go/handlers/categories"
	mw "lapak-solo/api-go/internal/middleware"
	"lapak-solo/api-go/internal/permissions"
	catalogSvc "lapak-solo/api-go/services/catalog"
)

func registerCategories(app *fiber.App, d Deps, authMW fiber.Handler) {
	svc := catalogSvc.NewService(d.DB)
	h := categoriesh.NewHandler(svc)

	g := app.Group("/categories", authMW, mw.RBAC(permissions.ProductsManage))
	g.Get("/", h.List)
	g.Post("/", h.Create)
	g.Put("/:id", h.Update)
	g.Delete("/:id", h.Delete)
}
