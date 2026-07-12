package routes

import (
	"github.com/gofiber/fiber/v2"
	cronh "lapak-solo/api-go/handlers/cron"
	catalogSvc "lapak-solo/api-go/services/catalog"
	ordersSvc "lapak-solo/api-go/services/orders"
)

func registerCron(app *fiber.App, d Deps) {
	h := cronh.NewHandler(
		catalogSvc.NewService(d.DB),
		ordersSvc.NewService(d.DB),
		d.Config.CronSecret,
		d.Config.OrderExpiryHours,
	)
	// No authMW — guarded by the X-Cron-Secret header inside the handler.
	app.Post("/internal/cron/sweep", h.Sweep)
}
