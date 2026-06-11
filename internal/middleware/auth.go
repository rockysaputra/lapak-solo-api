package middleware

import (
	"strings"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
	"lapak-solo/api-go/internal/auth"
	"lapak-solo/api-go/internal/model"
	"lapak-solo/api-go/internal/response"
)

func Auth(secret string, db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		header := c.Get("Authorization")
		if !strings.HasPrefix(header, "Bearer ") {
			return response.Error(c, fiber.StatusUnauthorized, "unauthorized", "missing token")
		}
		tokenStr := strings.TrimPrefix(header, "Bearer ")

		claims, err := auth.VerifyAccessToken(tokenStr, secret)
		if err != nil {
			return response.Error(c, fiber.StatusUnauthorized, "unauthorized", "invalid token")
		}

		// Reload fresh user + permissions from DB on every request.
		var user model.User
		if err := db.Preload("Role.Permissions").
			Where("id = ? AND tenant_id = ?", claims.Subject, claims.TenantID).
			First(&user).Error; err != nil {
			return response.Error(c, fiber.StatusUnauthorized, "unauthorized", "user not found")
		}

		perms := make([]string, 0, len(user.Role.Permissions))
		for _, p := range user.Role.Permissions {
			perms = append(perms, p.Permission)
		}

		session := &model.SessionUser{
			ID:          user.ID,
			Name:        user.Name,
			Email:       user.Email,
			RoleID:      user.RoleID,
			RoleSlug:    user.Role.Slug,
			Role:        user.Role.Slug,
			Permissions: perms,
			TenantID:    user.TenantID,
		}

		c.Locals("user", session)
		return c.Next()
	}
}
