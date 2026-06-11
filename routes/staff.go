package routes

import (
	"github.com/gofiber/fiber/v2"
	staffh "lapak-solo/api-go/handlers/staff"
	mw "lapak-solo/api-go/internal/middleware"
	"lapak-solo/api-go/internal/permissions"
	catalogSvc "lapak-solo/api-go/services/catalog"
)

func registerStaff(app *fiber.App, d Deps, authMW fiber.Handler) {
	svc := catalogSvc.NewService(d.DB)
	h := staffh.NewHandler(svc)

	// Gated by settings.manage (matches TS backend) — SELLER_OWNER has no
	// staff.manage key, so that gate 403'd the staff settings page.
	g := app.Group("/staff", authMW, mw.RBAC(permissions.SettingsManage))
	g.Get("/", h.List)
	g.Post("/", h.Create)
	g.Put("/:id", h.Update)
	g.Delete("/:id", h.Delete)
}
