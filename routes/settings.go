package routes

import (
	"github.com/gofiber/fiber/v2"
	settingsh "lapak-solo/api-go/handlers/settings"
	mw "lapak-solo/api-go/internal/middleware"
	"lapak-solo/api-go/internal/permissions"
	catalogSvc "lapak-solo/api-go/services/catalog"
	storageSvc "lapak-solo/api-go/services/storage"
)

func registerSettings(app *fiber.App, d Deps, authMW fiber.Handler) {
	svc := catalogSvc.NewService(d.DB)
	h := settingsh.NewHandler(svc, storageSvc.NewService(d.Config))

	g := app.Group("/settings", authMW, mw.RBAC(permissions.SettingsManage))
	g.Get("/", h.Get)
	g.Put("/", h.Update)
	g.Get("/store", h.GetStore)
	g.Patch("/store", h.UpdateStore)
	g.Patch("/shipping", h.UpdateShipping)
	g.Get("/shipping-address", h.GetShippingAddress)
	g.Put("/shipping-address", h.UpdateShippingAddress)
	g.Patch("/payment-methods", h.UpdatePaymentMethods)
	g.Post("/qris", h.UploadQris)
}
