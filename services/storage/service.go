// Package storage persists uploaded files (payment proofs, product images).
// Dev/default: writes to the local UploadDir, served via the /uploads static
// route. When S3_* config is present a future S3 backend can replace Save
// without changing callers. Returns an absolute URL the browser can load.
package storage

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"lapak-solo/api-go/internal/config"
	"lapak-solo/api-go/internal/signurl"
)

// proofURLTTL bounds how long a signed payment-proof link stays valid.
const proofURLTTL = 15 * time.Minute

type Service struct {
	cfg *config.Config
}

func NewService(cfg *config.Config) *Service {
	return &Service{cfg: cfg}
}

// Save writes data under key (e.g. "proofs/<orderId>.jpg") and returns an
// absolute URL. Local backend for now; S3 PutObject can slot in here later.
func (s *Service) Save(key string, data []byte) (string, error) {
	key = strings.TrimPrefix(filepath.Clean("/"+key), "/") // prevent path traversal
	full := filepath.Join(s.cfg.UploadDir, key)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return "", fmt.Errorf("mkdir: %w", err)
	}
	if err := os.WriteFile(full, data, 0o644); err != nil {
		return "", fmt.Errorf("write: %w", err)
	}
	return fmt.Sprintf("%s/uploads/%s", strings.TrimRight(s.cfg.PublicBaseURL, "/"), key), nil
}

// SignProofURL takes a stored payment-proof URL and returns a short-lived signed
// version (?exp&sig). Proof files are served by an authed/signed guard, not the
// public static mount — bare proof URLs 403. No-op for non-proof URLs.
func (s *Service) SignProofURL(rawURL string) string {
	return signurl.Append(s.cfg.JWTSecret, rawURL, proofURLTTL)
}
