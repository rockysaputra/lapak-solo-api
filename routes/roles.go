package routes

import (
	"github.com/gofiber/fiber/v2"
	rolesh "lapak-solo/api-go/handlers/roles"
	mw "lapak-solo/api-go/internal/middleware"
	"lapak-solo/api-go/internal/permissions"
	catalogSvc "lapak-solo/api-go/services/catalog"
)

// registerRoles mounts the platform RBAC config (role builder) at /roles to
// match the frontend roleApi. PLATFORM_ADMIN bypasses the RBAC gate.
func registerRoles(app *fiber.App, d Deps, authMW fiber.Handler) {
	svc := catalogSvc.NewService(d.DB)
	h := rolesh.NewHandler(svc)

	g := app.Group("/roles", authMW, mw.RBAC(permissions.RBACManage))
	g.Get("/permissions", h.Permissions) // before /:id
	g.Get("/", h.List)
	g.Post("/", h.Create)
	g.Get("/:id", h.Get)
	g.Patch("/:id", h.Update)
	g.Delete("/:id", h.Delete)
}
