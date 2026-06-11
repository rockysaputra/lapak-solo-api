package routes

import (
	"github.com/gofiber/fiber/v2"
	customersh "lapak-solo/api-go/handlers/customers"
	mw "lapak-solo/api-go/internal/middleware"
	"lapak-solo/api-go/internal/permissions"
	catalogSvc "lapak-solo/api-go/services/catalog"
	reorderSvc "lapak-solo/api-go/services/reorder"
)

func registerCustomers(app *fiber.App, d Deps, authMW fiber.Handler) {
	svc := catalogSvc.NewService(d.DB)
	h := customersh.NewHandler(svc, reorderSvc.NewService(d.DB))

	g := app.Group("/customers", authMW, mw.RBAC(permissions.CustomersView))
	g.Get("/", h.List)
	g.Get("/paged", h.ListPaged) // before /:id so "paged" isn't matched as an id
	g.Get("/:id", h.Get)
	g.Post("/:id/reorder-link", h.ReorderLink)
}
