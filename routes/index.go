package routes

import (
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
	"lapak-solo/api-go/internal/config"
	mw "lapak-solo/api-go/internal/middleware"
)

type Deps struct {
	DB     *gorm.DB
	Config *config.Config
}

func Register(app *fiber.App, d Deps) {
	authMW := mw.Auth(d.Config.JWTSecret, d.DB)

	registerHealth(app, d)
	registerAuth(app, d)
	registerStorefront(app, d)
	registerWebhooks(app, d)
	registerCron(app, d)
	registerProducts(app, d, authMW)
	registerCategories(app, d, authMW)
	registerOrders(app, d, authMW)
	registerCustomers(app, d, authMW)
	registerBank(app, d, authMW)
	registerSettings(app, d, authMW)
	registerStaff(app, d, authMW)
	registerCarousel(app, d, authMW)
	registerReviews(app, d, authMW)
	registerNotifications(app, d, authMW)
	registerDashboard(app, d, authMW)
	registerMenus(app, d, authMW)
	registerRoles(app, d, authMW)
	registerRBAC(app, d, authMW)
	registerAdmin(app, d, authMW)
	registerBilling(app, d, authMW)
	registerVerifications(app, d, authMW)
	registerDisputes(app, d, authMW)
}
