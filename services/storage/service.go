// Package storage persists uploaded files (payment proofs, product images).
// Backend is S3-compatible (AWS S3 / Cloudflare R2 / MinIO) when S3_* config is
// present, otherwise the local UploadDir (dev / single-VPS). Callers are
// unchanged: Save returns an absolute URL the browser can load. Proof files stay
// private — served via the guarded /uploads/proofs route (local SendFile, or a
// short-lived presigned S3 GET).
package storage

import (
	"bytes"
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"lapak-solo/api-go/internal/config"
	"lapak-solo/api-go/internal/signurl"
)

// proofURLTTL bounds how long a signed / presigned payment-proof link is valid.
const proofURLTTL = 15 * time.Minute

type Service struct {
	cfg *config.Config
	s3  *minio.Client
}

func NewService(cfg *config.Config) *Service {
	s := &Service{cfg: cfg}
	if cfg.S3Bucket != "" && cfg.S3Endpoint != "" {
		if client, err := newS3(cfg); err == nil {
			s.s3 = client
		}
	}
	return s
}

func newS3(cfg *config.Config) (*minio.Client, error) {
	host := cfg.S3Endpoint
	secure := true
	if u, err := url.Parse(cfg.S3Endpoint); err == nil && u.Host != "" {
		host = u.Host
		secure = u.Scheme != "http"
	}
	return minio.New(host, &minio.Options{
		Creds:  credentials.NewStaticV4(cfg.S3AccessKey, cfg.S3SecretKey, ""),
		Secure: secure,
	})
}

// S3Enabled reports whether uploads are backed by S3 (used by the proof guard).
func (s *Service) S3Enabled() bool { return s.s3 != nil }

func cleanKey(key string) string {
	return strings.TrimPrefix(filepath.Clean("/"+key), "/") // prevent path traversal
}

// Save writes data under key (e.g. "proofs/<orderId>.jpg") and returns an
// absolute URL. Proof keys always return a URL routed through the private
// guarded /uploads/proofs route; other files return a directly-loadable URL.
func (s *Service) Save(key string, data []byte) (string, error) {
	key = cleanKey(key)
	isProof := strings.HasPrefix(key, "proofs/")

	if s.S3Enabled() {
		if _, err := s.s3.PutObject(context.Background(), s.cfg.S3Bucket, key,
			bytes.NewReader(data), int64(len(data)),
			minio.PutObjectOptions{ContentType: contentType(key)}); err != nil {
			return "", fmt.Errorf("s3 put: %w", err)
		}
		if isProof {
			return fmt.Sprintf("%s/uploads/%s", strings.TrimRight(s.cfg.PublicBaseURL, "/"), key), nil
		}
		return fmt.Sprintf("%s/%s/%s", strings.TrimRight(s.cfg.S3Endpoint, "/"), s.cfg.S3Bucket, key), nil
	}

	full := filepath.Join(s.cfg.UploadDir, key)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return "", fmt.Errorf("mkdir: %w", err)
	}
	if err := os.WriteFile(full, data, 0o644); err != nil {
		return "", fmt.Errorf("write: %w", err)
	}
	return fmt.Sprintf("%s/uploads/%s", strings.TrimRight(s.cfg.PublicBaseURL, "/"), key), nil
}

// PresignProof returns a short-lived presigned S3 GET URL for a proof file.
// Empty string when S3 is not configured (the guard then serves from local disk).
func (s *Service) PresignProof(file string) (string, error) {
	if !s.S3Enabled() {
		return "", nil
	}
	u, err := s.s3.PresignedGetObject(context.Background(), s.cfg.S3Bucket, "proofs/"+file, proofURLTTL, nil)
	if err != nil {
		return "", err
	}
	return u.String(), nil
}

// SignProofURL wraps a stored proof URL with a short-lived signature. Proof files
// are served by the guarded route, never the public static mount — bare proof
// URLs 403. No-op for non-proof URLs.
func (s *Service) SignProofURL(rawURL string) string {
	return signurl.Append(s.cfg.JWTSecret, rawURL, proofURLTTL)
}

func contentType(key string) string {
	switch strings.ToLower(filepath.Ext(key)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	default:
		return "application/octet-stream"
	}
}
