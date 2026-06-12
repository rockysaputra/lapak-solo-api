package routes

import (
	"github.com/gofiber/fiber/v2"
	dashboardh "lapak-solo/api-go/handlers/dashboard"
	analyticsSvc "lapak-solo/api-go/services/analytics"
)

// registerDashboard mounts the seller overview stats + analytics. Auth-only:
// the overview is the seller's home page (matches the TS backend — no RBAC gate).
func registerDashboard(app *fiber.App, d Deps, authMW fiber.Handler) {
	svc := analyticsSvc.NewService(d.DB)
	h := dashboardh.NewHandler(svc)

	g := app.Group("/dashboard", authMW)
	g.Get("/stats", h.Stats)
	g.Get("/analytics", h.Analytics)
	g.Get("/reorder-funnel", h.ReorderFunnel)
	g.Get("/reorder-due", h.ReorderDue)
}
