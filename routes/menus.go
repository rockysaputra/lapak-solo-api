package routes

import (
	"github.com/gofiber/fiber/v2"
	menush "lapak-solo/api-go/handlers/menus"
)

// registerMenus mounts the DB-driven nav endpoints used by the dashboard +
// admin shells. Auth-only: visibility is scoped by per-user menu filtering,
// not by a single RBAC permission key.
func registerMenus(app *fiber.App, d Deps, authMW fiber.Handler) {
	h := menush.NewHandler(d.DB)

	g := app.Group("/menus", authMW)
	g.Get("/", h.List)
	g.Get("/tree", h.Tree)
	g.Get("/can-access", h.CanAccess)
}
