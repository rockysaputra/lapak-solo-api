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
	CronSecret          string
	OrderExpiryHours    int
	SMTPHost            string
	SMTPPort            string
	SMTPUser            string
	SMTPPass            string
	MailFrom            string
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
	// Fail closed on a weak signing key. HS256 secret IS the master key: a known
	// placeholder or short value lets anyone forge admin/cross-tenant tokens.
	if err := validateJWTSecret(c.JWTSecret); err != nil {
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
	c.CronSecret = os.Getenv("CRON_SECRET")
	expiryHours, convErr := strconv.Atoi(getenv("ORDER_EXPIRY_HOURS", "24"))
	if convErr != nil || expiryHours < 1 {
		expiryHours = 24
	}
	c.OrderExpiryHours = expiryHours
	c.SMTPHost = os.Getenv("SMTP_HOST")
	c.SMTPPort = getenv("SMTP_PORT", "587")
	c.SMTPUser = os.Getenv("SMTP_USER")
	c.SMTPPass = os.Getenv("SMTP_PASS")
	c.MailFrom = getenv("MAIL_FROM", "Lapak Solo <no-reply@lapaksolo.id>")

	return c, nil
}

// validateJWTSecret rejects known placeholders and short keys. 32 bytes is the
// floor for HS256.
func validateJWTSecret(secret string) error {
	weak := map[string]bool{
		"dev-access-secret-change-me": true,
		"dev-access-secret":           true,
		"change-me":                   true,
		"secret":                      true,
	}
	if weak[secret] {
		return fmt.Errorf("JWT_SECRET is a known placeholder; set a random 32+ byte secret (openssl rand -hex 32)")
	}
	if len(secret) < 32 {
		return fmt.Errorf("JWT_SECRET too short (%d chars); use at least 32 (openssl rand -hex 32)", len(secret))
	}
	return nil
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
