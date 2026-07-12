package main

import (
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/cors"
	fiberlog "github.com/gofiber/fiber/v2/middleware/logger"
	"github.com/gofiber/fiber/v2/middleware/recover"
	"lapak-solo/api-go/internal/config"
	"lapak-solo/api-go/internal/db"
	"lapak-solo/api-go/internal/signurl"
	"lapak-solo/api-go/routes"
	storageSvc "lapak-solo/api-go/services/storage"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("config load failed", "err", err)
		os.Exit(1)
	}

	database, err := db.New(cfg.DatabaseURL)
	if err != nil {
		slog.Error("db connect failed", "err", err)
		os.Exit(1)
	}

	app := fiber.New(fiber.Config{
		AppName: "lapak-solo-api-go v0.1.0",
	})

	app.Use(recover.New())
	app.Use(fiberlog.New())
	app.Use(cors.New(cors.Config{
		AllowOrigins:     cfg.CORSOrigin,
		AllowCredentials: true,
		AllowHeaders:     "Origin, Content-Type, Accept, Authorization",
		AllowMethods:     "GET, POST, PUT, PATCH, DELETE, OPTIONS",
	}))

	// Payment proofs are PRIVATE (buyer PII). They are NOT served by the public
	// static mount below — this guarded route intercepts /uploads/proofs/* first
	// and requires a valid short-lived signature (see internal/signurl). Bare or
	// expired links get 403. Registered before app.Static so it wins the match.
	store := storageSvc.NewService(cfg)
	app.Get("/uploads/proofs/:file", func(c *fiber.Ctx) error {
		file := c.Params("file")
		if strings.Contains(file, "..") || strings.ContainsAny(file, "/\\") {
			return fiber.NewError(fiber.StatusBadRequest, "bad path")
		}
		if !signurl.Verify(cfg.JWTSecret, file, c.Query("exp"), c.Query("sig")) {
			return fiber.NewError(fiber.StatusForbidden, "invalid or expired link")
		}
		// S3-backed: hand off to a short-lived presigned GET. Local: SendFile.
		if store.S3Enabled() {
			signed, err := store.PresignProof(file)
			if err != nil {
				return fiber.NewError(fiber.StatusInternalServerError, "storage error")
			}
			return c.Redirect(signed, fiber.StatusFound)
		}
		return c.SendFile(filepath.Join(cfg.UploadDir, "proofs", file))
	})

	// Serve other locally-stored uploads (product images, carousel, qris, logos).
	app.Static("/uploads", cfg.UploadDir)

	routes.Register(app, routes.Deps{DB: database, Config: cfg})

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		slog.Info("lapak-solo-api-go started", "port", cfg.HTTPPort)
		if err := app.Listen(fmt.Sprintf(":%d", cfg.HTTPPort)); err != nil {
			slog.Error("server error", "err", err)
			os.Exit(1)
		}
	}()

	<-quit
	slog.Info("shutting down...")
	if err := app.ShutdownWithTimeout(cfg.ShutdownTimeout); err != nil {
		slog.Error("shutdown error", "err", err)
	}
	slog.Info("lapak-solo-api-go stopped")
}
