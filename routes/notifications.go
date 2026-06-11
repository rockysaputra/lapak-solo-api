package routes

import (
	"github.com/gofiber/fiber/v2"
	notificationsh "lapak-solo/api-go/handlers/notifications"
	catalogSvc "lapak-solo/api-go/services/catalog"
)

// registerNotifications mounts seller in-app notifications. Auth-only: the
// notification bell lives in the shared dashboard shell, so every authenticated
// tenant user must reach it (matches the TS backend — no RBAC permission gate).
func registerNotifications(app *fiber.App, d Deps, authMW fiber.Handler) {
	svc := catalogSvc.NewService(d.DB)
	h := notificationsh.NewHandler(svc)

	g := app.Group("/notifications", authMW)
	g.Get("/", h.List)
	g.Get("/unread-count", h.UnreadCount)
	g.Post("/mark-read", h.MarkAllRead)
	g.Patch("/:id/read", h.MarkRead)
	g.Post("/read-all", h.MarkAllRead)
}
