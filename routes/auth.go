package routes

import (
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/limiter"
	authh "lapak-solo/api-go/handlers/auth"
	mw "lapak-solo/api-go/internal/middleware"
	authSvc "lapak-solo/api-go/services/auth"
)

func registerAuth(app *fiber.App, d Deps) {
	svc := authSvc.NewService(d.DB, d.Config)
	h := authh.NewHandler(svc)

	authMW := mw.Auth(d.Config.JWTSecret, d.DB)

	// Throttle credential endpoints: blunts brute force / credential stuffing.
	// 10 attempts/min per IP — generous for humans, useless for a guesser.
	authLimit := limiter.New(limiter.Config{Max: 10, Expiration: time.Minute})

	g := app.Group("/auth")
	g.Post("/login", authLimit, h.Login)
	g.Post("/register", authLimit, h.Register)
	g.Post("/forgot", authLimit, h.Forgot)
	g.Post("/reset", authLimit, h.Reset)
	g.Post("/verify", authLimit, h.Verify)
	g.Post("/resend-verification", authMW, h.ResendVerification)
	g.Post("/refresh", authLimit, h.Refresh)
	g.Post("/logout", h.Logout)
	g.Get("/me", authMW, h.Me)
}
