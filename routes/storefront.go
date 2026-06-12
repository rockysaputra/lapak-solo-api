package routes

import (
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/limiter"
	storefronth "lapak-solo/api-go/handlers/storefront"
	catalogSvc "lapak-solo/api-go/services/catalog"
	ordersSvc "lapak-solo/api-go/services/orders"
	reorderSvc "lapak-solo/api-go/services/reorder"
	shippingSvc "lapak-solo/api-go/services/shipping"
	storageSvc "lapak-solo/api-go/services/storage"
)

func registerStorefront(app *fiber.App, d Deps) {
	catalog := catalogSvc.NewService(d.DB)
	orders := ordersSvc.NewService(d.DB)
	reorders := reorderSvc.NewService(d.DB)
	storage := storageSvc.NewService(d.Config)
	shipping := shippingSvc.NewService(d.DB, d.Config)
	h := storefronth.NewHandler(catalog, orders, reorders, storage, shipping)

	g := app.Group("/store")
	g.Get("/", h.GetStore)
	g.Get("/carousel", h.ListCarousels)
	g.Get("/products", h.ListProducts)
	g.Get("/products/by-id/:id", h.GetProductByID)
	g.Get("/products/:slug/reviews", h.ListProductReviews)
	g.Get("/products/:slug", h.GetProductBySlug)
	g.Get("/categories", h.ListCategories)
	g.Post("/shipping/rates", h.ShippingRates)
	// Same guard as the TS backend: 10 checkouts/min per IP.
	g.Post("/orders", limiter.New(limiter.Config{Max: 10, Expiration: time.Minute}), h.Checkout)
	g.Post("/orders/:id/proof", h.UploadProof)
	g.Get("/orders/by-number/:orderNumber", h.GetOrderByNumber)
	g.Get("/orders/:id/payment", h.GetOrderPayment)
	g.Get("/reorder/:token", h.GetReorderToken)
	g.Post("/reorder/:token/open", h.MarkReorderOpen)
}
