// Package menus serves the DB-driven navigation tree and per-path access checks
// the seller dashboard + admin shells depend on. Ported from the TS backend's
// src/lib/menus.ts. Gating is auth-only — every authenticated user gets their
// own filtered tree; the filtering (role_menus / PLATFORM_ADMIN superuser) is
// what scopes visibility.
package menus

import (
	"strings"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
	"lapak-solo/api-go/internal/model"
	"lapak-solo/api-go/internal/response"
)

// Menu mirrors the menus table. The live schema (Drizzle-migrated) has no
// tenant_id/key/icon columns, so we map only the real columns. Icon is carried
// as an always-null field because the FE MenuNode type expects the key.
type Menu struct {
	ID        string  `gorm:"column:id;type:uuid;primaryKey" json:"id"`
	Area      string  `gorm:"column:area"                    json:"area"`
	ParentID  *string `gorm:"column:parent_id"               json:"parentId"`
	Label     string  `gorm:"column:label"                   json:"label"`
	Path      *string `gorm:"column:path"                    json:"path"`
	SortOrder int     `gorm:"column:sort_order"              json:"sortOrder"`
	IsActive  bool    `gorm:"column:is_active"               json:"isActive"`
	Icon      *string `gorm:"-"                              json:"icon"`
}

func (Menu) TableName() string { return "menus" }

// MenuNode is a top-level menu plus its accessible children — the FE nav shape
// (MenuNode = Menu & { children: Menu[] }).
type MenuNode struct {
	Menu
	Children []Menu `json:"children"`
}

type roleMenu struct {
	MenuID string `gorm:"column:menu_id"`
}

func (roleMenu) TableName() string { return "role_menus" }

// Handler holds the DB handle.
type Handler struct{ db *gorm.DB }

// NewHandler builds a menus handler.
func NewHandler(db *gorm.DB) *Handler { return &Handler{db: db} }

func isValidArea(area string) bool { return area == "admin" || area == "dashboard" }

// accessibleMenuIDs is the set of menu ids the user may access. PLATFORM_ADMIN
// is a superuser (all active menus); everyone else is scoped to role_menus.
func (h *Handler) accessibleMenuIDs(user *model.SessionUser) (map[string]bool, error) {
	set := map[string]bool{}
	if user.RoleSlug == "PLATFORM_ADMIN" {
		var ids []string
		if err := h.db.Model(&Menu{}).Where("is_active = ?", true).Pluck("id", &ids).Error; err != nil {
			return nil, err
		}
		for _, id := range ids {
			set[id] = true
		}
		return set, nil
	}
	if user.RoleID == "" {
		return set, nil
	}
	var rms []roleMenu
	if err := h.db.Where("role_id = ?", user.RoleID).Find(&rms).Error; err != nil {
		return nil, err
	}
	for _, r := range rms {
		set[r.MenuID] = true
	}
	return set, nil
}

// listMenus returns all active menus for an area, ordered by sort_order.
func (h *Handler) listMenus(area string) ([]Menu, error) {
	var ms []Menu
	if err := h.db.Where("area = ? AND is_active = ?", area, true).
		Order("sort_order ASC").
		Find(&ms).Error; err != nil {
		return nil, err
	}
	return ms, nil
}

// List returns the flat active menu list for ?area= (role-builder checklist).
func (h *Handler) List(c *fiber.Ctx) error {
	area := c.Query("area", "dashboard")
	if !isValidArea(area) {
		return response.Error(c, fiber.StatusBadRequest, "invalid_area", "area must be admin or dashboard")
	}
	all, err := h.listMenus(area)
	if err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	return response.OK(c, fiber.Map{"menus": all})
}

// Tree builds the menu tree (one level of grouping) for ?area=, filtered to
// what the user can access. A root shows if it is directly accessible OR has
// any accessible child.
func (h *Handler) Tree(c *fiber.Ctx) error {
	user, ok := c.Locals("user").(*model.SessionUser)
	if !ok || user == nil {
		return response.Error(c, fiber.StatusUnauthorized, "unauthorized", "not authenticated")
	}
	area := c.Query("area")
	if !isValidArea(area) {
		return response.Error(c, fiber.StatusBadRequest, "invalid_area", "area must be admin or dashboard")
	}

	all, err := h.listMenus(area)
	if err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	allowed, err := h.accessibleMenuIDs(user)
	if err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}

	tree := make([]MenuNode, 0)
	for _, root := range all {
		if root.ParentID != nil {
			continue
		}
		kids := make([]Menu, 0)
		for _, m := range all {
			if m.ParentID != nil && *m.ParentID == root.ID && allowed[m.ID] {
				kids = append(kids, m)
			}
		}
		if allowed[root.ID] || len(kids) > 0 {
			tree = append(tree, MenuNode{Menu: root, Children: kids})
		}
	}
	return response.OK(c, fiber.Map{"tree": tree})
}

// CanAccess answers whether the user may open ?path= within ?area=. It finds
// the most specific menu whose path is a prefix of (or equal to) the path; if
// none maps, the route is uncovered and allowed (coarse gates still apply).
func (h *Handler) CanAccess(c *fiber.Ctx) error {
	user, ok := c.Locals("user").(*model.SessionUser)
	if !ok || user == nil {
		return response.Error(c, fiber.StatusUnauthorized, "unauthorized", "not authenticated")
	}
	area := c.Query("area")
	if !isValidArea(area) {
		return response.Error(c, fiber.StatusBadRequest, "invalid_area", "area must be admin or dashboard")
	}
	if user.RoleSlug == "PLATFORM_ADMIN" {
		return response.OK(c, fiber.Map{"allowed": true})
	}

	path := c.Query("path")
	all, err := h.listMenus(area)
	if err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}

	var best *Menu
	for i := range all {
		m := &all[i]
		if m.Path == nil {
			continue
		}
		p := *m.Path
		if path == p || strings.HasPrefix(path, p+"/") {
			if best == nil || len(p) > len(*best.Path) {
				best = m
			}
		}
	}
	if best == nil {
		return response.OK(c, fiber.Map{"allowed": true})
	}

	allowed, err := h.accessibleMenuIDs(user)
	if err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "db_error", err.Error())
	}
	return response.OK(c, fiber.Map{"allowed": allowed[best.ID]})
}
