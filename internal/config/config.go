package config

import (
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/joho/godotenv"
)

type Config struct {
	LogLevel            string
	HTTPPort            int
	ShutdownTimeout     time.Duration
	DatabaseURL         string
	JWTSecret           string
	JWTAccessTTL        time.Duration
	JWTRefreshTTL       time.Duration
	CORSOrigin          string
	UploadDir           string
	PublicBaseURL       string
	S3Bucket            string
	S3Endpoint          string
	S3AccessKey         string
	S3SecretKey         string
	XenditAPIKey        string
	XenditCallbackToken string
	RajaOngkirAPIKey    string
	BiteshipAPIKey      string
}

func Load() (*Config, error) {
	_ = godotenv.Load()

	c := &Config{
		LogLevel:   getenv("LOG_LEVEL", "info"),
		CORSOrigin: getenv("WEB_ORIGIN", "http://localhost:3000"),
		UploadDir:  getenv("UPLOAD_DIR", "./uploads"),
	}

	port, err := strconv.Atoi(getenv("HTTP_PORT", "4000"))
	if err != nil {
		return nil, fmt.Errorf("HTTP_PORT: %w", err)
	}
	c.HTTPPort = port

	d, err := time.ParseDuration(getenv("SHUTDOWN_TIMEOUT", "15s"))
	if err != nil {
		return nil, fmt.Errorf("SHUTDOWN_TIMEOUT: %w", err)
	}
	c.ShutdownTimeout = d

	accessTTL, err := time.ParseDuration(getenv("JWT_ACCESS_TTL", "15m"))
	if err != nil {
		return nil, fmt.Errorf("JWT_ACCESS_TTL: %w", err)
	}
	c.JWTAccessTTL = accessTTL

	refreshTTL, err := time.ParseDuration(getenv("JWT_REFRESH_TTL", "720h"))
	if err != nil {
		return nil, fmt.Errorf("JWT_REFRESH_TTL: %w", err)
	}
	c.JWTRefreshTTL = refreshTTL

	if c.DatabaseURL, err = mustEnv("DATABASE_URL"); err != nil {
		return nil, err
	}
	if c.JWTSecret, err = mustEnv("JWT_SECRET"); err != nil {
		return nil, err
	}

	c.PublicBaseURL = getenv("PUBLIC_API_URL", "http://localhost:4000")
	c.S3Bucket = os.Getenv("S3_BUCKET")
	c.S3Endpoint = os.Getenv("S3_ENDPOINT")
	c.S3AccessKey = os.Getenv("S3_ACCESS_KEY")
	c.S3SecretKey = os.Getenv("S3_SECRET_KEY")
	c.XenditAPIKey = os.Getenv("XENDIT_API_KEY")
	c.XenditCallbackToken = os.Getenv("XENDIT_CALLBACK_TOKEN")
	c.RajaOngkirAPIKey = os.Getenv("RAJAONGKIR_API_KEY")
	c.BiteshipAPIKey = os.Getenv("BITESHIP_API_KEY")

	return c, nil
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func mustEnv(key string) (string, error) {
	v := os.Getenv(key)
	if v == "" {
		return "", fmt.Errorf("env %s required", key)
	}
	return v, nil
}
