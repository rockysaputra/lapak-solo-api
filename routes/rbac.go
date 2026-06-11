package routes

import (
	"github.com/gofiber/fiber/v2"
	rbacsh "lapak-solo/api-go/handlers/rbac"
	mw "lapak-solo/api-go/internal/middleware"
	"lapak-solo/api-go/internal/permissions"
	catalogSvc "lapak-solo/api-go/services/catalog"
)

func registerRBAC(app *fiber.App, d Deps, authMW fiber.Handler) {
	svc := catalogSvc.NewService(d.DB)
	h := rbacsh.NewHandler(svc)

	g := app.Group("/rbac", authMW, mw.RBAC(permissions.RBACManage))
	g.Get("/roles", h.ListRoles)
	g.Post("/roles", h.CreateRole)
	g.Put("/roles/:id", h.UpdateRole)
	g.Delete("/roles/:id", h.DeleteRole)
	g.Get("/menus", h.ListMenus)
	g.Put("/roles/:id/permissions", h.UpdatePermissions)
	g.Put("/roles/:id/menus", h.UpdateMenus)
}
