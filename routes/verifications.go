package routes

import (
	"github.com/gofiber/fiber/v2"
	verificationsh "lapak-solo/api-go/handlers/verifications"
	mw "lapak-solo/api-go/internal/middleware"
	"lapak-solo/api-go/internal/permissions"
	catalogSvc "lapak-solo/api-go/services/catalog"
)

func registerVerifications(app *fiber.App, d Deps, authMW fiber.Handler) {
	svc := catalogSvc.NewService(d.DB)
	h := verificationsh.NewHandler(svc)

	g := app.Group("/verifications", authMW, mw.RBAC(permissions.VerificationsManage))
	g.Get("/", h.List)
	g.Get("/:id", h.Get)
	g.Post("/:id/approve", h.Approve)
	g.Post("/:id/reject", h.Reject)
}
