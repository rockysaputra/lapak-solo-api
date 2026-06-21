// Package signurl creates and verifies short-lived signed URLs for private
// files (payment proofs). The signature is an HMAC over "<file>:<exp>" keyed by
// a server secret, so a leaked proof link stops working after it expires and
// cannot be forged or altered without the secret.
package signurl

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const proofMarker = "/uploads/proofs/"

func sign(secret, file string, exp int64) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(file + ":" + strconv.FormatInt(exp, 10)))
	return hex.EncodeToString(m.Sum(nil))
}

// Append signs the basename of a /uploads/proofs/<file> URL and returns it with
// ?exp&sig appended. Non-proof or empty URLs are returned unchanged so callers
// can apply it blindly.
func Append(secret, rawURL string, ttl time.Duration) string {
	if rawURL == "" || !strings.Contains(rawURL, proofMarker) {
		return rawURL
	}
	file := rawURL[strings.LastIndex(rawURL, "/")+1:]
	if i := strings.IndexByte(file, '?'); i >= 0 {
		file = file[:i]
	}
	exp := time.Now().Add(ttl).Unix()
	sep := "?"
	if strings.Contains(rawURL, "?") {
		sep = "&"
	}
	return fmt.Sprintf("%s%sexp=%d&sig=%s", rawURL, sep, exp, sign(secret, file, exp))
}

// Verify checks the signature and expiry for a single proof file request.
// Constant-time compare; rejects expired or tampered links.
func Verify(secret, file, expStr, sig string) bool {
	exp, err := strconv.ParseInt(expStr, 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return false
	}
	want := sign(secret, file, exp)
	return hmac.Equal([]byte(want), []byte(sig))
}
