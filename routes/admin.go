package routes

import (
	"github.com/gofiber/fiber/v2"
	adminh "lapak-solo/api-go/handlers/admin"
	mw "lapak-solo/api-go/internal/middleware"
	"lapak-solo/api-go/internal/permissions"
	catalogSvc "lapak-solo/api-go/services/catalog"
)

func registerAdmin(app *fiber.App, d Deps, authMW fiber.Handler) {
	svc := catalogSvc.NewService(d.DB)
	h := adminh.NewHandler(svc)

	g := app.Group("/admin", authMW, mw.RBAC(permissions.RolePlatformAdmin))

	// Overview
	g.Get("/stats", h.Stats)
	g.Get("/orders", h.ListAllOrders)
	g.Get("/orders/paged", h.OrdersPaged)
	g.Get("/top-tenants", h.TopTenants)

	// Tenants — static paths (/paged) before dynamic /:id so they aren't swallowed.
	g.Get("/tenants", h.ListTenants)
	g.Get("/tenants/paged", h.TenantsPaged)
	g.Post("/tenants", h.CreateTenant)
	g.Get("/tenants/:id", h.GetTenant)
	g.Get("/tenants/:id/detail", h.GetTenantDetail)
	g.Post("/tenants/:id/reminder", h.SendReminder)
	g.Patch("/tenants/:id/status", h.SetTenantStatus)
	g.Post("/tenants/:id/activate", h.ActivateTenant)
	g.Patch("/tenants/:id", h.UpdateTenant)
	g.Delete("/tenants/:id", h.DeleteTenant)

	// Users
	g.Get("/users", h.ListUsers)
	g.Get("/users/paged", h.UsersPaged)
	g.Post("/users", h.CreateUser)
	g.Get("/users/:id", h.GetUser)
	g.Patch("/users/:id/role", h.SetUserRole)
	g.Patch("/users/:id", h.UpdateUser)
	g.Delete("/users/:id", h.DeleteUser)
}
