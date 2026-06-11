package auth

import (
	"github.com/gofiber/fiber/v2"
	"lapak-solo/api-go/internal/model"
	"lapak-solo/api-go/internal/response"
	authSvc "lapak-solo/api-go/services/auth"
)

type Handler struct {
	svc *authSvc.Service
}

func NewHandler(s *authSvc.Service) *Handler {
	return &Handler{svc: s}
}

func (h *Handler) Login(c *fiber.Ctx) error {
	var input struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := c.BodyParser(&input); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "invalid request body")
	}
	if input.Email == "" || input.Password == "" {
		return response.Error(c, fiber.StatusBadRequest, "validation_error", "email and password are required")
	}

	accessToken, refreshToken, user, err := h.svc.Login(input.Email, input.Password)
	if err != nil {
		if err.Error() == "invalid credentials" {
			return response.Error(c, fiber.StatusUnauthorized, "invalid_credentials", "invalid credentials")
		}
		return response.Error(c, fiber.StatusInternalServerError, "internal_error", err.Error())
	}

	return response.OK(c, fiber.Map{
		"accessToken":  accessToken,
		"refreshToken": refreshToken,
		"user":         user,
	})
}

func (h *Handler) Refresh(c *fiber.Ctx) error {
	var input struct {
		RefreshToken string `json:"refreshToken"`
	}
	if err := c.BodyParser(&input); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "invalid request body")
	}
	if input.RefreshToken == "" {
		return response.Error(c, fiber.StatusBadRequest, "validation_error", "refreshToken is required")
	}

	accessToken, newRefreshToken, user, err := h.svc.Refresh(input.RefreshToken)
	if err != nil {
		if err.Error() == "invalid or expired refresh token" {
			return response.Error(c, fiber.StatusUnauthorized, "invalid_token", err.Error())
		}
		return response.Error(c, fiber.StatusInternalServerError, "internal_error", err.Error())
	}

	return response.OK(c, fiber.Map{
		"accessToken":  accessToken,
		"refreshToken": newRefreshToken,
		"user":         user,
	})
}

func (h *Handler) Logout(c *fiber.Ctx) error {
	var input struct {
		RefreshToken string `json:"refreshToken"`
	}
	if err := c.BodyParser(&input); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "invalid request body")
	}
	if input.RefreshToken == "" {
		return response.Error(c, fiber.StatusBadRequest, "validation_error", "refreshToken is required")
	}

	if err := h.svc.Logout(input.RefreshToken); err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "internal_error", err.Error())
	}

	return response.OK(c, fiber.Map{"ok": true})
}

func (h *Handler) Me(c *fiber.Ctx) error {
	user, ok := c.Locals("user").(*model.SessionUser)
	if !ok || user == nil {
		return response.Error(c, fiber.StatusUnauthorized, "unauthorized", "not authenticated")
	}
	return response.OK(c, fiber.Map{"user": user})
}
