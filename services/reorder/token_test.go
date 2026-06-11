package reorder

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"testing"
	"time"
)

func TestVerifyToken(t *testing.T) {
	now := time.Now()
	secret := "test-secret"

	valid := SignToken(secret, "tenant-1", "cust-1", "order-1", now)

	// SignToken always sets Exp = now + reorderTTL, so produce an expired
	// token by signing with a clock far enough in the past.
	expired := SignToken(secret, "tenant-1", "cust-1", "order-1", now.Add(-reorderTTL-time.Minute))

	// Correctly signed token whose payload is missing a required field.
	missingTenant := signRaw(secret, payload{
		T: "", C: "cust-1", O: "order-1",
		Exp: now.Add(time.Hour).UnixMilli(),
	})

	cases := []struct {
		name   string
		secret string
		token  string
		wantOK bool
	}{
		{"valid", secret, valid, true},
		{"wrong secret", "other-secret", valid, false},
		{"garbage", secret, "not-a-token", false},
		{"empty", secret, "", false},
		{"missing signature", secret, valid[:len(valid)-len(".x")] + ".", false},
		{"expired", secret, expired, false},
		{"missing tenant field", secret, missingTenant, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := VerifyToken(tc.secret, tc.token, now)
			if (got != nil) != tc.wantOK {
				t.Fatalf("VerifyToken() = %v, want ok=%v", got, tc.wantOK)
			}
			if !tc.wantOK {
				return
			}
			if got.T != "tenant-1" {
				t.Errorf("payload tenant = %q, want %q", got.T, "tenant-1")
			}
			if got.C != "cust-1" {
				t.Errorf("payload customer = %q, want %q", got.C, "cust-1")
			}
			if got.O != "order-1" {
				t.Errorf("payload order = %q, want %q", got.O, "order-1")
			}
			if got.Exp <= now.UnixMilli() {
				t.Errorf("payload exp = %d, want > now (%d)", got.Exp, now.UnixMilli())
			}
		})
	}
}

func TestVerifyTokenExpiryBoundary(t *testing.T) {
	now := time.Now()
	secret := "test-secret"
	token := SignToken(secret, "tenant-1", "cust-1", "order-1", now)

	if got := VerifyToken(secret, token, now.Add(reorderTTL-time.Minute)); got == nil {
		t.Fatal("token just inside TTL should verify")
	}
	if got := VerifyToken(secret, token, now.Add(reorderTTL+time.Minute)); got != nil {
		t.Fatal("token just past TTL should not verify")
	}
}

func TestTokenHash(t *testing.T) {
	h1 := TokenHash("some-token")
	h2 := TokenHash("some-token")
	if h1 != h2 {
		t.Fatalf("same input produced different hashes: %q vs %q", h1, h2)
	}
	if len(h1) != 64 {
		t.Fatalf("hash length = %d, want 64", len(h1))
	}
	if _, err := hex.DecodeString(h1); err != nil {
		t.Fatalf("hash is not valid hex: %v", err)
	}
	if other := TokenHash("some-other-token"); other == h1 {
		t.Fatalf("different inputs produced identical hash %q", h1)
	}
}

// signRaw signs an arbitrary payload, bypassing SignToken's TTL/field handling.
// Used to craft signature-valid tokens with abnormal payloads.
func signRaw(secret string, p payload) string {
	body, _ := json.Marshal(p)
	enc := base64.RawURLEncoding.EncodeToString(body)
	return enc + "." + tokenHMAC(secret, enc)
}
