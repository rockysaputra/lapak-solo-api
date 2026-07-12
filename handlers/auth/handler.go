package auth

import (
	"errors"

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

// Register is public self-serve signup. Provisions a PENDING store + owner and
// logs them straight in (returns the same token payload as Login).
func (h *Handler) Register(c *fiber.Ctx) error {
	var input struct {
		StoreName string `json:"storeName"`
		OwnerName string `json:"ownerName"`
		Email     string `json:"email"`
		Password  string `json:"password"`
		Whatsapp  string `json:"whatsapp"`
		Slug      string `json:"slug"`
		Category  string `json:"category"`
		City      string `json:"city"`
	}
	if err := c.BodyParser(&input); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "invalid request body")
	}

	accessToken, refreshToken, user, err := h.svc.Register(authSvc.RegisterInput{
		StoreName: input.StoreName,
		OwnerName: input.OwnerName,
		Email:     input.Email,
		Password:  input.Password,
		Whatsapp:  input.Whatsapp,
		Slug:      input.Slug,
		Category:  input.Category,
		City:      input.City,
	})
	if err != nil {
		switch {
		case errors.Is(err, authSvc.ErrSlugTaken):
			return response.Error(c, fiber.StatusConflict, "slug_taken", "Alamat toko sudah dipakai, coba nama lain")
		case errors.Is(err, authSvc.ErrEmailTaken):
			return response.Error(c, fiber.StatusConflict, "email_taken", "Email sudah terdaftar, silakan masuk")
		case errors.Is(err, authSvc.ErrInvalidInput):
			return response.Error(c, fiber.StatusBadRequest, "validation_error", err.Error())
		default:
			return response.Error(c, fiber.StatusInternalServerError, "internal_error", err.Error())
		}
	}

	return response.Created(c, fiber.Map{
		"accessToken":  accessToken,
		"refreshToken": refreshToken,
		"user":         user,
	})
}

// Forgot starts password reset. Always 200 (no account enumeration); the reset
// link is emailed, never returned here.
func (h *Handler) Forgot(c *fiber.Ctx) error {
	var input struct {
		Email string `json:"email"`
	}
	if err := c.BodyParser(&input); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "invalid request body")
	}
	if err := h.svc.RequestPasswordReset(input.Email); err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "internal_error", err.Error())
	}
	return response.OK(c, fiber.Map{"ok": true})
}

// Reset completes password reset with a token from the emailed link.
func (h *Handler) Reset(c *fiber.Ctx) error {
	var input struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if err := c.BodyParser(&input); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "invalid request body")
	}
	if err := h.svc.ResetPassword(input.Token, input.Password); err != nil {
		if errors.Is(err, authSvc.ErrInvalidInput) {
			return response.Error(c, fiber.StatusBadRequest, "validation_error", err.Error())
		}
		return response.Error(c, fiber.StatusBadRequest, "reset_error", err.Error())
	}
	return response.OK(c, fiber.Map{"ok": true})
}

// Verify confirms an email using the token from the verification link.
func (h *Handler) Verify(c *fiber.Ctx) error {
	var input struct {
		Token string `json:"token"`
	}
	if err := c.BodyParser(&input); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "invalid request body")
	}
	if err := h.svc.VerifyEmail(input.Token); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "verify_error", err.Error())
	}
	return response.OK(c, fiber.Map{"ok": true})
}

// ResendVerification re-sends the verification email to the logged-in user.
func (h *Handler) ResendVerification(c *fiber.Ctx) error {
	user, ok := c.Locals("user").(*model.SessionUser)
	if !ok || user == nil {
		return response.Error(c, fiber.StatusUnauthorized, "unauthorized", "not authenticated")
	}
	h.svc.ResendVerification(user.ID, user.Email, user.Name)
	return response.OK(c, fiber.Map{"ok": true})
}
