// Package roles serves the platform RBAC config (role builder). Ported from the
// TS backend (src/lib/roles.ts + src/routes/rbac.ts). Mounted at /roles to match
// the frontend roleApi; access gated by RBAC at the route layer.
package roles

import (
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
	"lapak-solo/api-go/internal/response"
	catalogSvc "lapak-solo/api-go/services/catalog"
)

type Handler struct {
	svc *catalogSvc.Service
}

func NewHandler(s *catalogSvc.Service) *Handler { return &Handler{svc: s} }

var slugStripRe = regexp.MustCompile(`[^a-z0-9]+`)

func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = slugStripRe.ReplaceAllString(s, "-")
	return strings.Trim(s, "-")
}

// permissionCatalog is the static permission list for the role-builder UI
// (mirrors TS lib/permissions.ts PERMISSIONS).
var permissionCatalog = []fiber.Map{
	{"key": "platform.admin", "group": "Platform", "label": "Akses panel admin"},
	{"key": "tenants.manage", "group": "Platform", "label": "Kelola tenant"},
	{"key": "users.manage", "group": "Platform", "label": "Kelola user"},
	{"key": "roles.manage", "group": "Platform", "label": "Kelola role & permission"},
	{"key": "products.manage", "group": "Toko", "label": "Kelola produk"},
	{"key": "orders.manage", "group": "Toko", "label": "Kelola pesanan"},
	{"key": "customers.view", "group": "Toko", "label": "Lihat pelanggan"},
	{"key": "settings.manage", "group": "Toko", "label": "Kelola pengaturan toko"},
}

type roleRow struct {
	ID          string    `gorm:"column:id" json:"id"`
	Name        string    `gorm:"column:name" json:"name"`
	Slug        string    `gorm:"column:slug" json:"slug"`
	Description *string   `gorm:"column:description" json:"description"`
	IsSystem    bool      `gorm:"column:is_system" json:"isSystem"`
	CreatedAt   time.Time `gorm:"column:created_at" json:"createdAt"`
	UpdatedAt   time.Time `gorm:"column:updated_at" json:"updatedAt"`
}

// Permissions returns the static permission catalog.
func (h *Handler) Permissions(c *fiber.Ctx) error {
	return response.OK(c, fiber.Map{"permissions": permissionCatalog})
}

// List returns all roles (optionally filtered by ?q) with permissions + userCount.
func (h *Handler) List(c *fiber.Ctx) error {
	db := h.svc.DB()

	where, args := "", []any{}
	if q := strings.TrimSpace(c.Query("q")); q != "" {
		where = " WHERE name ILIKE ?"
		args = append(args, "%"+q+"%")
	}

	roles := []roleRow{}
	if err := db.Raw(`SELECT id, name, slug, description, is_system, created_at, updated_at
		FROM roles`+where+` ORDER BY name ASC`, args...).Scan(&roles).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}

	// permissions per role
	type pRow struct {
		RoleID     string `gorm:"column:role_id"`
		Permission string `gorm:"column:permission"`
	}
	perms := []pRow{}
	db.Raw("SELECT role_id, permission FROM role_permissions").Scan(&perms)
	permsByRole := map[string][]string{}
	for _, p := range perms {
		permsByRole[p.RoleID] = append(permsByRole[p.RoleID], p.Permission)
	}

	// user counts per role
	type cRow struct {
		RoleID string `gorm:"column:role_id"`
		N      int    `gorm:"column:n"`
	}
	counts := []cRow{}
	db.Raw("SELECT role_id, count(*) AS n FROM users WHERE role_id IS NOT NULL GROUP BY role_id").Scan(&counts)
	countByRole := map[string]int{}
	for _, cnt := range counts {
		countByRole[cnt.RoleID] = cnt.N
	}

	out := make([]fiber.Map, 0, len(roles))
	for _, r := range roles {
		p := permsByRole[r.ID]
		if p == nil {
			p = []string{}
		}
		out = append(out, fiber.Map{
			"id": r.ID, "name": r.Name, "slug": r.Slug,
			"description": r.Description, "isSystem": r.IsSystem,
			"createdAt": r.CreatedAt, "updatedAt": r.UpdatedAt,
			"permissions": p, "userCount": countByRole[r.ID],
		})
	}
	return response.OK(c, fiber.Map{"roles": out})
}

// Get returns one role with its permissions + granted menu ids.
func (h *Handler) Get(c *fiber.Ctx) error {
	id := c.Params("id")
	db := h.svc.DB()

	roles := []roleRow{}
	db.Raw(`SELECT id, name, slug, description, is_system, created_at, updated_at
		FROM roles WHERE id = ? LIMIT 1`, id).Scan(&roles)
	if len(roles) == 0 {
		return response.Error(c, fiber.StatusNotFound, "not_found", "role not found")
	}
	r := roles[0]

	perms := []string{}
	db.Raw("SELECT permission FROM role_permissions WHERE role_id = ?", id).Scan(&perms)
	menuIDs := []string{}
	db.Raw("SELECT menu_id FROM role_menus WHERE role_id = ?", id).Scan(&menuIDs)

	role := fiber.Map{
		"id": r.ID, "name": r.Name, "slug": r.Slug,
		"description": r.Description, "isSystem": r.IsSystem,
		"createdAt": r.CreatedAt, "updatedAt": r.UpdatedAt, "permissions": perms,
	}
	return response.OK(c, fiber.Map{"role": role, "menuIds": menuIDs})
}

type roleBody struct {
	Name        string   `json:"name"`
	Description *string  `json:"description"`
	Permissions []string `json:"permissions"`
	MenuIDs     []string `json:"menuIds"`
}

func descPtr(p *string) any {
	if p == nil || strings.TrimSpace(*p) == "" {
		return nil
	}
	return strings.TrimSpace(*p)
}

func (h *Handler) replacePermissions(tx *gorm.DB, roleID string, keys []string) error {
	if err := tx.Exec("DELETE FROM role_permissions WHERE role_id = ?", roleID).Error; err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, k := range keys {
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		if err := tx.Exec("INSERT INTO role_permissions (role_id, permission) VALUES (?, ?)", roleID, k).Error; err != nil {
			return err
		}
	}
	return nil
}

func (h *Handler) setRoleMenus(tx *gorm.DB, roleID string, menuIDs []string) error {
	if err := tx.Exec("DELETE FROM role_menus WHERE role_id = ?", roleID).Error; err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, m := range menuIDs {
		if m == "" || seen[m] {
			continue
		}
		seen[m] = true
		if err := tx.Exec("INSERT INTO role_menus (role_id, menu_id) VALUES (?, ?)", roleID, m).Error; err != nil {
			return err
		}
	}
	return nil
}

// Create makes a custom role + its permission/menu grants.
func (h *Handler) Create(c *fiber.Ctx) error {
	var body roleBody
	if err := c.BodyParser(&body); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "invalid_body", err.Error())
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "Nama role wajib diisi")
	}
	slug := slugify(name)
	if slug == "" {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "Nama role tidak valid")
	}
	db := h.svc.DB()

	var dupe int64
	db.Raw("SELECT count(*) FROM roles WHERE slug = ?", slug).Scan(&dupe)
	if dupe > 0 {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "Role dengan nama itu sudah ada")
	}

	var created []roleRow
	var role roleRow
	if err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Raw(`INSERT INTO roles (slug, name, description, is_system)
			VALUES (?, ?, ?, false) RETURNING id, name, slug, description, is_system, created_at, updated_at`,
			slug, name, descPtr(body.Description)).Scan(&created).Error; err != nil {
			return err
		}
		if len(created) == 0 {
			return errors.New("role not created")
		}
		role = created[0]
		if err := h.replacePermissions(tx, role.ID, body.Permissions); err != nil {
			return err
		}
		return h.setRoleMenus(tx, role.ID, body.MenuIDs)
	}); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", err.Error())
	}
	return response.Created(c, fiber.Map{"role": role})
}

// Update edits a role's label/description + replaces its permission/menu grants.
func (h *Handler) Update(c *fiber.Ctx) error {
	id := c.Params("id")
	var body roleBody
	if err := c.BodyParser(&body); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "invalid_body", err.Error())
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "Nama role wajib diisi")
	}
	db := h.svc.DB()

	var exists int64
	db.Raw("SELECT count(*) FROM roles WHERE id = ?", id).Scan(&exists)
	if exists == 0 {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "Role tidak ditemukan")
	}

	if err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("UPDATE roles SET name = ?, description = ?, updated_at = now() WHERE id = ?",
			name, descPtr(body.Description), id).Error; err != nil {
			return err
		}
		if err := h.replacePermissions(tx, id, body.Permissions); err != nil {
			return err
		}
		return h.setRoleMenus(tx, id, body.MenuIDs)
	}); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", err.Error())
	}
	return response.OK(c, fiber.Map{"ok": true})
}

// Delete removes a custom role (system roles + in-use roles are protected).
func (h *Handler) Delete(c *fiber.Ctx) error {
	id := c.Params("id")
	db := h.svc.DB()

	roles := []roleRow{}
	db.Raw("SELECT id, is_system FROM roles WHERE id = ? LIMIT 1", id).Scan(&roles)
	if len(roles) == 0 {
		return response.OK(c, fiber.Map{"ok": true})
	}
	if roles[0].IsSystem {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "Role sistem tidak bisa dihapus")
	}
	var n int64
	db.Raw("SELECT count(*) FROM users WHERE role_id = ?", id).Scan(&n)
	if n > 0 {
		return response.Error(c, fiber.StatusBadRequest, "bad_request", "Role masih dipakai user")
	}
	if err := db.Exec("DELETE FROM roles WHERE id = ?", id).Error; err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	return response.OK(c, fiber.Map{"ok": true})
}
