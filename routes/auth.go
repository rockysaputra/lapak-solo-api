package routes

import (
	"github.com/gofiber/fiber/v2"
	authh "lapak-solo/api-go/handlers/auth"
	mw "lapak-solo/api-go/internal/middleware"
	authSvc "lapak-solo/api-go/services/auth"
)

func registerAuth(app *fiber.App, d Deps) {
	svc := authSvc.NewService(d.DB, d.Config)
	h := authh.NewHandler(svc)

	authMW := mw.Auth(d.Config.JWTSecret, d.DB)

	g := app.Group("/auth")
	g.Post("/login", h.Login)
	g.Post("/refresh", h.Refresh)
	g.Post("/logout", h.Logout)
	g.Get("/me", authMW, h.Me)
}
