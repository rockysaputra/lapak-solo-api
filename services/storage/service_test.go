package storage

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/minio/minio-go/v7"
	"lapak-solo/api-go/internal/config"
)

// TestSaveS3 exercises the S3 backend against a MinIO instance (TEST_S3_ENDPOINT,
// e.g. http://localhost:9000). Skips when unset.
func TestSaveS3(t *testing.T) {
	endpoint := os.Getenv("TEST_S3_ENDPOINT")
	if endpoint == "" {
		t.Skip("no TEST_S3_ENDPOINT — skip S3 storage test")
	}
	cfg := &config.Config{
		S3Bucket:      "lapak-test",
		S3Endpoint:    endpoint,
		S3AccessKey:   "minioadmin",
		S3SecretKey:   "minioadmin",
		PublicBaseURL: "http://localhost:4000",
	}
	svc := NewService(cfg)
	if !svc.S3Enabled() {
		t.Fatal("S3 should be enabled with S3_* config")
	}

	ctx := context.Background()
	if exists, _ := svc.s3.BucketExists(ctx, cfg.S3Bucket); !exists {
		if err := svc.s3.MakeBucket(ctx, cfg.S3Bucket, minio.MakeBucketOptions{}); err != nil {
			t.Fatalf("make bucket: %v", err)
		}
	}

	t.Run("image: uploads to S3, direct URL", func(t *testing.T) {
		url, err := svc.Save("images/test.png", []byte("PNGDATA"))
		if err != nil {
			t.Fatalf("save: %v", err)
		}
		if !strings.Contains(url, "/lapak-test/images/test.png") {
			t.Fatalf("image url should be direct S3, got %q", url)
		}
		if _, err := svc.s3.StatObject(ctx, cfg.S3Bucket, "images/test.png", minio.StatObjectOptions{}); err != nil {
			t.Fatalf("object not in S3: %v", err)
		}
	})

	t.Run("proof: uploads to S3, guarded URL, presign works", func(t *testing.T) {
		url, err := svc.Save("proofs/order1.jpg", []byte("PROOFDATA"))
		if err != nil {
			t.Fatalf("save proof: %v", err)
		}
		if !strings.Contains(url, "/uploads/proofs/order1.jpg") {
			t.Fatalf("proof url should route through the private guard, got %q", url)
		}
		presigned, err := svc.PresignProof("order1.jpg")
		if err != nil {
			t.Fatalf("presign: %v", err)
		}
		if !strings.Contains(presigned, "proofs/order1.jpg") {
			t.Fatalf("presigned url should point at the proof object, got %q", presigned)
		}
	})
}
