package auth

import (
	"errors"
	"time"

	"gorm.io/gorm"
	"lapak-solo/api-go/internal/auth"
	"lapak-solo/api-go/internal/config"
	"lapak-solo/api-go/internal/model"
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
