package response

import (
	"time"

	"github.com/gofiber/fiber/v2"
)

type Envelope struct {
	Status string         `json:"status"`
	Data   any            `json:"data,omitempty"`
	Error  *ErrorPayload  `json:"error,omitempty"`
	Meta   map[string]any `json:"meta"`
}

type ErrorPayload struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func OK(c *fiber.Ctx, data any) error {
	return c.Status(fiber.StatusOK).JSON(Envelope{
		Status: "ok",
		Data:   data,
		Meta:   meta(),
	})
}

func Created(c *fiber.Ctx, data any) error {
	return c.Status(fiber.StatusCreated).JSON(Envelope{
		Status: "ok",
		Data:   data,
		Meta:   meta(),
	})
}

func NoContent(c *fiber.Ctx) error {
	return c.SendStatus(fiber.StatusNoContent)
}

func Error(c *fiber.Ctx, status int, code, msg string) error {
	return c.Status(status).JSON(Envelope{
		Status: "error",
		Error:  &ErrorPayload{Code: code, Message: msg},
		Meta:   meta(),
	})
}

func meta() map[string]any {
	return map[string]any{
		"timestamp": time.Now().UTC().Format(time.RFC3339),
	}
}
