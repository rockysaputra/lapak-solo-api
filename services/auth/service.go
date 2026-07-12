package auth

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"gorm.io/gorm"
	"lapak-solo/api-go/internal/auth"
	"lapak-solo/api-go/internal/config"
	"lapak-solo/api-go/internal/email"
	"lapak-solo/api-go/internal/model"
	"lapak-solo/api-go/internal/obs"
)

var allPermissionKeys = []string{
	"products.manage",
	"orders.manage",
	"customers.view",
	"settings.manage",
	"staff.manage",
	"reviews.manage",
	"analytics.view",
	"billing.manage",
	"rbac.manage",
	"disputes.manage",
	"verifications.manage",
	"carousel.manage",
	"notifications.view",
	"bank.manage",
}

// dummyPasswordHash equalizes login timing: when the email is unknown we still
// run one scrypt verify against this fixed hash so the response latency does not
// reveal whether the account exists.
var dummyPasswordHash, _ = auth.HashPassword("timing-equalizer-not-a-real-credential")

type Service struct {
	db  *gorm.DB
	cfg *config.Config
}

func NewService(db *gorm.DB, cfg *config.Config) *Service {
	return &Service{db: db, cfg: cfg}
}

// Login authenticates by email+password, issues tokens, creates session.
func (s *Service) Login(email, password string) (accessToken, refreshToken string, user *model.SessionUser, err error) {
	var row struct {
		ID           string
		TenantID     string
		PasswordHash string
	}
	res := s.db.Raw(
		"SELECT id, tenant_id, password_hash FROM users WHERE email = ? LIMIT 1",
		email,
	).Scan(&row)
	if res.Error != nil {
		return "", "", nil, res.Error
	}
	if row.ID == "" || row.PasswordHash == "" {
		// Run a throwaway verify so unknown-email responses cost the same as a
		// wrong-password response (no user enumeration via timing).
		_, _ = auth.VerifyPassword(password, dummyPasswordHash)
		return "", "", nil, errors.New("invalid credentials")
	}

	ok, err := auth.VerifyPassword(password, row.PasswordHash)
	if err != nil || !ok {
		return "", "", nil, errors.New("invalid credentials")
	}

	user, err = s.LoadSessionUser(row.ID)
	if err != nil {
		return "", "", nil, err
	}

	accessToken, err = auth.GenerateAccessToken(*user, s.cfg.JWTSecret, s.cfg.JWTAccessTTL)
	if err != nil {
		return "", "", nil, err
	}

	refreshToken, err = auth.GenerateRefreshToken()
	if err != nil {
		return "", "", nil, err
	}
	tokenHash := auth.HashRefreshToken(refreshToken)
	expiresAt := time.Now().Add(s.cfg.JWTRefreshTTL)

	if err = s.db.Exec(
		"INSERT INTO sessions (id, user_id, token_hash, expires_at) VALUES (gen_random_uuid(), ?, ?, ?)",
		row.ID, tokenHash, expiresAt,
	).Error; err != nil {
		return "", "", nil, err
	}

	return accessToken, refreshToken, user, nil
}

// Refresh validates the refresh token, rotates session, issues new tokens.
func (s *Service) Refresh(refreshToken string) (accessToken, newRefreshToken string, user *model.SessionUser, err error) {
	tokenHash := auth.HashRefreshToken(refreshToken)

	var row struct {
		UserID string
	}
	if err = s.db.Raw(
		"SELECT user_id FROM sessions WHERE token_hash = ? AND expires_at > NOW() LIMIT 1",
		tokenHash,
	).Scan(&row).Error; err != nil {
		return "", "", nil, err
	}
	if row.UserID == "" {
		return "", "", nil, errors.New("invalid or expired refresh token")
	}

	user, err = s.LoadSessionUser(row.UserID)
	if err != nil {
		return "", "", nil, err
	}

	accessToken, err = auth.GenerateAccessToken(*user, s.cfg.JWTSecret, s.cfg.JWTAccessTTL)
	if err != nil {
		return "", "", nil, err
	}

	newRefreshToken, err = auth.GenerateRefreshToken()
	if err != nil {
		return "", "", nil, err
	}
	newTokenHash := auth.HashRefreshToken(newRefreshToken)
	expiresAt := time.Now().Add(s.cfg.JWTRefreshTTL)

	// Rotate: delete old, insert new
	if err = s.db.Exec("DELETE FROM sessions WHERE token_hash = ?", tokenHash).Error; err != nil {
		return "", "", nil, err
	}
	if err = s.db.Exec(
		"INSERT INTO sessions (id, user_id, token_hash, expires_at) VALUES (gen_random_uuid(), ?, ?, ?)",
		row.UserID, newTokenHash, expiresAt,
	).Error; err != nil {
		return "", "", nil, err
	}

	return accessToken, newRefreshToken, user, nil
}

// Logout deletes the session for the given refresh token.
func (s *Service) Logout(refreshToken string) error {
	tokenHash := auth.HashRefreshToken(refreshToken)
	return s.db.Exec("DELETE FROM sessions WHERE token_hash = ?", tokenHash).Error
}

// LoadSessionUser fetches a SessionUser by userID including role + permissions.
func (s *Service) LoadSessionUser(userID string) (*model.SessionUser, error) {
	var userRow struct {
		ID       string
		TenantID string
		Name     string
		Email    string
		RoleID   *string
	}
	if err := s.db.Raw(
		"SELECT id, tenant_id, name, email, role_id FROM users WHERE id = ? LIMIT 1",
		userID,
	).Scan(&userRow).Error; err != nil {
		return nil, err
	}
	if userRow.ID == "" {
		return nil, errors.New("user not found")
	}

	session := &model.SessionUser{
		ID:       userRow.ID,
		TenantID: userRow.TenantID,
		Name:     userRow.Name,
		Email:    userRow.Email,
	}

	if userRow.RoleID == nil || *userRow.RoleID == "" {
		return session, nil
	}
	session.RoleID = *userRow.RoleID

	var roleRow struct {
		ID   string
		Slug string
	}
	if err := s.db.Raw(
		"SELECT id, slug FROM roles WHERE id = ? LIMIT 1",
		*userRow.RoleID,
	).Scan(&roleRow).Error; err != nil {
		return nil, err
	}
	session.RoleSlug = roleRow.Slug
	session.Role = roleRow.Slug

	if roleRow.Slug == "PLATFORM_ADMIN" {
		session.Permissions = allPermissionKeys
		return session, nil
	}

	var permRows []struct {
		Permission string
	}
	if err := s.db.Raw(
		"SELECT permission FROM role_permissions WHERE role_id = ?",
		roleRow.ID,
	).Scan(&permRows).Error; err != nil {
		return nil, err
	}
	perms := make([]string, 0, len(permRows))
	for _, p := range permRows {
		perms = append(perms, p.Permission)
	}
	session.Permissions = perms

	return session, nil
}

// --- Self-serve registration ---

var registerEmailRe = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
var registerSlugStripRe = regexp.MustCompile(`[^a-z0-9]+`)

func registerSlugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = registerSlugStripRe.ReplaceAllString(s, "-")
	return strings.Trim(s, "-")
}

func registerRandomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// RegisterInput is the self-serve signup payload.
type RegisterInput struct {
	StoreName string
	OwnerName string
	Email     string
	Password  string
	Whatsapp  string
	Slug      string // optional; derived from StoreName when empty
	Category  string
	City      string
}

// Sentinel errors the handler maps to HTTP status codes.
var (
	ErrSlugTaken    = errors.New("slug sudah dipakai")
	ErrEmailTaken   = errors.New("email sudah terdaftar")
	ErrInvalidInput = errors.New("invalid input")
)

// Register provisions a PENDING tenant + owner user (SELLER_OWNER) + PENDING
// subscription, then logs the owner in (issues access+refresh, creates a
// session) exactly like Login.
//
// The tenant is created PENDING on purpose: its public storefront stays dark
// (GetTenantID only resolves ACTIVE tenants) until a PLATFORM_ADMIN flips it to
// ACTIVE after confirming the manual subscription transfer. The owner can still
// build the store from the dashboard while PENDING (dashboard auth reads the
// JWT tenant, never GetTenantID).
func (s *Service) Register(in RegisterInput) (accessToken, refreshToken string, user *model.SessionUser, err error) {
	storeName := strings.TrimSpace(in.StoreName)
	ownerName := strings.TrimSpace(in.OwnerName)
	email := strings.ToLower(strings.TrimSpace(in.Email))
	whatsapp := strings.TrimSpace(in.Whatsapp)

	if storeName == "" || ownerName == "" {
		return "", "", nil, fmt.Errorf("%w: nama toko & nama pemilik wajib diisi", ErrInvalidInput)
	}
	if !registerEmailRe.MatchString(email) {
		return "", "", nil, fmt.Errorf("%w: email tidak valid", ErrInvalidInput)
	}
	if len(in.Password) < 8 {
		return "", "", nil, fmt.Errorf("%w: password minimal 8 karakter", ErrInvalidInput)
	}

	slugSrc := storeName
	if strings.TrimSpace(in.Slug) != "" {
		slugSrc = in.Slug
	}
	slug := registerSlugify(slugSrc)
	if slug == "" {
		return "", "", nil, fmt.Errorf("%w: nama toko tidak bisa dijadikan alamat toko", ErrInvalidInput)
	}

	// Uniqueness. slug/subdomain must be unique across tenants; email must be
	// globally unique because Login resolves email WITHOUT a tenant filter — a
	// duplicate would make login ambiguous.
	var slugDupe, emailDupe int64
	s.db.Raw("SELECT count(*) FROM tenants WHERE slug = ? OR subdomain = ?", slug, slug).Scan(&slugDupe)
	if slugDupe > 0 {
		return "", "", nil, ErrSlugTaken
	}
	s.db.Raw("SELECT count(*) FROM users WHERE lower(email) = ?", email).Scan(&emailDupe)
	if emailDupe > 0 {
		return "", "", nil, ErrEmailTaken
	}

	// The global SELLER_OWNER role carries the seller permission + menu grants.
	var roleID *string
	s.db.Raw("SELECT id FROM roles WHERE slug = ? LIMIT 1", "SELLER_OWNER").Scan(&roleID)
	if roleID == nil || *roleID == "" {
		return "", "", nil, errors.New("SELLER_OWNER role missing — run seeds")
	}

	pwHash, err := auth.HashPassword(in.Password)
	if err != nil {
		return "", "", nil, err
	}

	nullable := func(v string) any {
		if strings.TrimSpace(v) == "" {
			return nil
		}
		return strings.TrimSpace(v)
	}

	type idRow struct{ ID string }
	var userID string
	err = s.db.Transaction(func(tx *gorm.DB) error {
		var t idRow
		if err := tx.Raw(`
			INSERT INTO tenants (slug, subdomain, store_name, category, city, whatsapp_number, status, reorder_signing_secret)
			VALUES (?, ?, ?, ?, ?, ?, 'PENDING', ?)
			RETURNING id`,
			slug, slug, storeName, nullable(in.Category), nullable(in.City), nullable(whatsapp), registerRandomHex(32),
		).Scan(&t).Error; err != nil {
			return err
		}
		if t.ID == "" {
			return errors.New("tenant not created")
		}

		var u idRow
		if err := tx.Raw(`
			INSERT INTO users (tenant_id, name, email, phone, password_hash, role, role_id)
			VALUES (?, ?, ?, ?, ?, 'SELLER_OWNER', ?)
			RETURNING id`,
			t.ID, ownerName, email, nullable(whatsapp), pwHash, roleID,
		).Scan(&u).Error; err != nil {
			return err
		}
		if u.ID == "" {
			return errors.New("owner not created")
		}
		userID = u.ID

		// PENDING subscription = what the seller must pay to go live. Not MRR
		// (Stats sums only PAID/DUE/OVERDUE), not a free trial.
		return tx.Exec(`
			INSERT INTO subscriptions (tenant_id, plan_name, cycle, amount, status)
			VALUES (?, 'Pro bulanan', 'monthly', 599000, 'PENDING')`,
			t.ID,
		).Error
	})
	if err != nil {
		return "", "", nil, err
	}

	obs.Event("seller_signup", map[string]any{"slug": slug, "email": email})

	// Email verification (best-effort) — a link to confirm the owner's address.
	defer s.issueEmailVerification(userID, email, ownerName)

	// Log the new owner in — same token machinery as Login.
	user, err = s.LoadSessionUser(userID)
	if err != nil {
		return "", "", nil, err
	}
	accessToken, err = auth.GenerateAccessToken(*user, s.cfg.JWTSecret, s.cfg.JWTAccessTTL)
	if err != nil {
		return "", "", nil, err
	}
	refreshToken, err = auth.GenerateRefreshToken()
	if err != nil {
		return "", "", nil, err
	}
	tokenHash := auth.HashRefreshToken(refreshToken)
	expiresAt := time.Now().Add(s.cfg.JWTRefreshTTL)
	if err = s.db.Exec(
		"INSERT INTO sessions (id, user_id, token_hash, expires_at) VALUES (gen_random_uuid(), ?, ?, ?)",
		userID, tokenHash, expiresAt,
	).Error; err != nil {
		return "", "", nil, err
	}

	return accessToken, refreshToken, user, nil
}

// --- Password reset ---

func (s *Service) mailer() *email.Sender {
	return email.NewSender(s.cfg.SMTPHost, s.cfg.SMTPPort, s.cfg.SMTPUser, s.cfg.SMTPPass, s.cfg.MailFrom)
}

// RequestPasswordReset issues a single-use, 30-min reset token for the email (if
// it maps to a user) and emails the reset link. Always returns nil for an
// unknown email so callers respond identically either way (no enumeration). The
// plain token is NEVER returned to the caller — only emailed.
func (s *Service) RequestPasswordReset(emailAddr string) error {
	emailAddr = strings.ToLower(strings.TrimSpace(emailAddr))
	var row struct {
		ID   string
		Name string
	}
	s.db.Raw("SELECT id, name FROM users WHERE lower(email) = ? LIMIT 1", emailAddr).Scan(&row)
	if row.ID == "" {
		return nil // unknown email — succeed silently
	}
	token, err := auth.GenerateRefreshToken()
	if err != nil {
		return err
	}
	if err := s.db.Exec(
		"INSERT INTO password_resets (user_id, token_hash, expires_at) VALUES (?, ?, ?)",
		row.ID, auth.HashRefreshToken(token), time.Now().Add(30*time.Minute),
	).Error; err != nil {
		return err
	}
	link := strings.TrimRight(s.cfg.CORSOrigin, "/") + "/reset/" + token
	if err := s.mailer().Send(emailAddr, "Reset password — Lapak Solo",
		"Halo "+row.Name+",\n\nKlik link berikut untuk atur ulang password (berlaku 30 menit):\n"+
			link+"\n\nAbaikan email ini jika kamu tidak meminta reset.\n\nLapak Solo"); err != nil {
		// Email is best-effort; the token is stored so a retry/resend still works.
		fmt.Printf("{\"level\":\"error\",\"event\":\"reset_email_failed\",\"error\":%q}\n", err.Error())
	}
	return nil
}

// ResetPassword consumes a valid reset token and sets a new password, then
// invalidates the token and all of the user's sessions (log out everywhere).
func (s *Service) ResetPassword(token, newPassword string) error {
	if len(newPassword) < 8 {
		return fmt.Errorf("%w: password minimal 8 karakter", ErrInvalidInput)
	}
	var row struct {
		ID     string
		UserID string
	}
	s.db.Raw(
		"SELECT id, user_id FROM password_resets WHERE token_hash = ? AND used_at IS NULL AND expires_at > now() LIMIT 1",
		auth.HashRefreshToken(token),
	).Scan(&row)
	if row.ID == "" {
		return errors.New("token reset tidak valid atau kadaluarsa")
	}
	pwHash, err := auth.HashPassword(newPassword)
	if err != nil {
		return err
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("UPDATE users SET password_hash = ?, updated_at = now() WHERE id = ?", pwHash, row.UserID).Error; err != nil {
			return err
		}
		if err := tx.Exec("UPDATE password_resets SET used_at = now() WHERE id = ?", row.ID).Error; err != nil {
			return err
		}
		return tx.Exec("DELETE FROM sessions WHERE user_id = ?", row.UserID).Error
	})
}

// --- Email verification ---

// issueEmailVerification creates a 24h verification token and emails the link.
// Best-effort — never blocks or errors the caller.
func (s *Service) issueEmailVerification(userID, emailAddr, name string) {
	token, err := auth.GenerateRefreshToken()
	if err != nil {
		return
	}
	if err := s.db.Exec(
		"INSERT INTO email_verifications (user_id, token_hash, expires_at) VALUES (?, ?, ?)",
		userID, auth.HashRefreshToken(token), time.Now().Add(24*time.Hour),
	).Error; err != nil {
		return
	}
	link := strings.TrimRight(s.cfg.CORSOrigin, "/") + "/verify/" + token
	if err := s.mailer().Send(emailAddr, "Verifikasi email — Lapak Solo",
		"Halo "+name+",\n\nKlik link berikut untuk verifikasi email toko kamu (berlaku 24 jam):\n"+
			link+"\n\nLapak Solo"); err != nil {
		fmt.Printf("{\"level\":\"error\",\"event\":\"verify_email_failed\",\"error\":%q}\n", err.Error())
	}
}

// ResendVerification re-issues a verification email for a logged-in user.
func (s *Service) ResendVerification(userID, emailAddr, name string) {
	s.issueEmailVerification(userID, emailAddr, name)
}

// VerifyEmail consumes a verification token and marks the user's email verified.
func (s *Service) VerifyEmail(token string) error {
	var row struct {
		ID     string
		UserID string
	}
	s.db.Raw(
		"SELECT id, user_id FROM email_verifications WHERE token_hash = ? AND used_at IS NULL AND expires_at > now() LIMIT 1",
		auth.HashRefreshToken(token),
	).Scan(&row)
	if row.ID == "" {
		return errors.New("token verifikasi tidak valid atau kadaluarsa")
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("UPDATE users SET email_verified = true, updated_at = now() WHERE id = ?", row.UserID).Error; err != nil {
			return err
		}
		return tx.Exec("UPDATE email_verifications SET used_at = now() WHERE id = ?", row.ID).Error
	})
}
