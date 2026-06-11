package routes

import (
	"github.com/gofiber/fiber/v2"
	productsh "lapak-solo/api-go/handlers/products"
	mw "lapak-solo/api-go/internal/middleware"
	"lapak-solo/api-go/internal/permissions"
	catalogSvc "lapak-solo/api-go/services/catalog"
	storageSvc "lapak-solo/api-go/services/storage"
)

func registerProducts(app *fiber.App, d Deps, authMW fiber.Handler) {
	svc := catalogSvc.NewService(d.DB)
	storage := storageSvc.NewService(d.Config)
	h := productsh.NewHandler(svc, storage)

	g := app.Group("/products", authMW, mw.RBAC(permissions.ProductsManage))
	g.Get("/", h.List)
	g.Get("/paged", h.ListPaged)
	g.Post("/", h.Create)
	g.Get("/:id", h.Get)
	// FE (resources.ts) updates via PATCH — the TS reference contract.
	g.Patch("/:id", h.Update)
	g.Put("/:id", h.Update)
	g.Delete("/:id", h.Delete)
	g.Get("/:id/images", h.ListImages)
	g.Post("/:id/images", h.AddImage)
	g.Delete("/:id/images/:imageId", h.DeleteImage)
	g.Get("/:id/variants", h.ListVariants)
	g.Post("/:id/variants", h.CreateVariant)
	g.Put("/:id/variants/:variantId", h.UpdateVariant)
	g.Delete("/:id/variants/:variantId", h.DeleteVariant)
}
