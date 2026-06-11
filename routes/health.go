package routes

import (
	"github.com/gofiber/fiber/v2"
)

func registerHealth(app *fiber.App, _ Deps) {
	app.Get("/health", func(c *fiber.Ctx) error {
		return c.JSON(fiber.Map{"status": "ok", "service": "lapak-solo-api-go"})
	})
}
