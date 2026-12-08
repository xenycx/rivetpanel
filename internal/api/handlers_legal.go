package api

import (
	"strings"

	"github.com/gofiber/fiber/v3"

	"github.com/xenycx/rivetpanel/internal/domain"
	"github.com/xenycx/rivetpanel/internal/legal"
	"github.com/xenycx/rivetpanel/internal/service"
)

// legalPublicRoutes serve the terms, privacy and refund pages to anyone,
// before the session middleware.
func (s *panel) legalPublicRoutes(v1 fiber.Router) {
	v1.Get("/legal", s.legalIndex)
	v1.Get("/legal/:page", s.legalPage)
}

func (s *panel) legalRoutes(authed fiber.Router) {
	admin := s.requirePerm(domain.PermSettingsManage)
	authed.Get("/admin/legal", admin, s.adminLegal)
	authed.Put("/admin/legal", admin, s.adminPutLegal)
}

func (s *panel) legalIndex(c fiber.Ctx) error {
	v, err := s.legal.Index(c.Context())
	if err != nil {
		return err
	}
	c.Set(fiber.HeaderCacheControl, "no-cache")
	return c.JSON(v)
}

func (s *panel) legalPage(c fiber.Ctx) error {
	p, err := s.legal.Public(c.Context(), strings.Clone(c.Params("page")))
	if err != nil {
		return err
	}
	c.Set(fiber.HeaderCacheControl, "no-cache")
	return c.JSON(p)
}

func legalAdminJSON(v service.LegalAdminView) fiber.Map {
	ph := make([]fiber.Map, 0, len(legal.Placeholders))
	for _, p := range legal.Placeholders {
		ph = append(ph, fiber.Map{"key": p.Key, "label": p.Label})
	}
	return fiber.Map{"enabled": v.Enabled, "details": v.Details, "pages": v.Pages, "placeholders": ph}
}

func (s *panel) adminLegal(c fiber.Ctx) error {
	v, err := s.legal.Admin(c.Context())
	if err != nil {
		return err
	}
	return c.JSON(legalAdminJSON(v))
}

func (s *panel) adminPutLegal(c fiber.Ctx) error {
	var in service.LegalInput
	if err := decode(c, &in); err != nil {
		return err
	}
	v, err := s.legal.Update(c.Context(), in)
	if err != nil {
		return err
	}
	return c.JSON(legalAdminJSON(v))
}
