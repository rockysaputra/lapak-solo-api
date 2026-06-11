package middleware

import (
	"github.com/gofiber/fiber/v2"
	"lapak-solo/api-go/internal/model"
	"lapak-solo/api-go/internal/permissions"
	"lapak-solo/api-go/internal/response"
)

func RBAC(key string) fiber.Handler {
	return func(c *fiber.Ctx) error {
		user, ok := c.Locals("user").(*model.SessionUser)
		if !ok || user == nil {
			return response.Error(c, fiber.StatusUnauthorized, "unauthorized", "no session")
		}
		if user.RoleSlug == permissions.RolePlatformAdmin {
			return c.Next()
		}
		for _, p := range user.Permissions {
			if p == key {
				return c.Next()
			}
		}
		return response.Error(c, fiber.StatusForbidden, "forbidden", "insufficient permissions")
	}
}
