package api

import (
	"errors"
	"io"
	"net/url"
	"path"
	"strconv"

	"github.com/gofiber/fiber/v3"

	"github.com/xenycx/rivetpanel/internal/domain"
	"github.com/xenycx/rivetpanel/internal/hostfiles"
	"github.com/xenycx/rivetpanel/internal/service"
)

// hostAdminRoutes registers Docker disk use, the image cleanup and the host
// file manager (only when the host file system is mounted).
func (s *panel) hostAdminRoutes(r fiber.Router) {
	if s.hostAdmin == nil {
		return
	}
	if s.hostAdmin.Docker != nil {
		r.Get("/admin/docker/disk-usage", s.requirePerm(domain.PermSystemView), s.dockerDiskUsage)
		r.Post("/admin/docker/cleanup", s.requirePerm(domain.PermHostFiles), s.dockerCleanup)
	}
	if s.hostAdmin.Files == nil {
		return
	}
	g := r.Group("/admin/host-files", s.requirePerm(domain.PermHostFiles))
	g.Get("", s.hostFilesList)
	g.Get("/content", s.hostFilesContent)
	g.Put("/content", s.hostFilesWrite)
	g.Get("/usage", s.hostFilesUsage)
	g.Get("/largest", s.hostFilesLargest)
	g.Post("/mkdir", s.hostFilesMkdir)
	g.Post("/rename", s.hostFilesRename)
	g.Delete("", s.hostFilesDelete)
}

func (s *panel) dockerDiskUsage(c fiber.Ctx) error {
	du, err := s.hostAdmin.DockerUsage(c.Context())
	if errors.Is(err, service.ErrNoDocker) {
		return fiber.NewError(fiber.StatusServiceUnavailable, err.Error())
	}
	if err != nil {
		return err
	}
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.JSON(du)
}

func (s *panel) dockerCleanup(c fiber.Ctx) error {
	res, err := s.hostAdmin.CleanupImages(c.Context())
	if errors.Is(err, service.ErrNoDocker) {
		return fiber.NewError(fiber.StatusServiceUnavailable, err.Error())
	}
	if err != nil && len(res.Removed) == 0 {
		return err
	}
	if res.Removed == nil {
		res.Removed = []string{}
	}
	return c.JSON(res)
}

func (s *panel) hostFilesList(c fiber.Ctx) error {
	p, err := hostfiles.Clean(c.Query("path"))
	if err != nil {
		return err
	}
	entries, more, err := s.hostAdmin.Files.List(p)
	if err != nil {
		return err
	}
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.JSON(fiber.Map{"path": p, "entries": entries, "more": more})
}

func (s *panel) hostFilesContent(c fiber.Ctx) error {
	p := c.Query("path")
	c.Set(fiber.HeaderCacheControl, "no-store")
	c.Set("X-Content-Type-Options", "nosniff")
	if c.Query("download") == "1" {
		f, size, err := s.hostAdmin.Files.OpenFile(p)
		if err != nil {
			return err
		}
		c.Set(fiber.HeaderContentType, "application/octet-stream")
		c.Set("Content-Security-Policy", "sandbox; default-src 'none'")
		c.Set(fiber.HeaderContentDisposition, "attachment; filename*=UTF-8''"+url.PathEscape(path.Base(p)))
		return c.SendStream(f, int(size))
	}
	data, truncated, err := s.hostAdmin.Files.Read(p)
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{"content": string(data), "truncated": truncated})
}

func (s *panel) hostFilesWrite(c fiber.Ctx) error {
	body, err := io.ReadAll(io.LimitReader(bodyReader(c), hostfiles.MaxWriteBytes+1))
	if err != nil {
		return err
	}
	if err := s.hostAdmin.Files.Write(c.Context(), c.Query("path"), body); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (s *panel) hostFilesUsage(c fiber.Ctx) error {
	entries, total, partial, err := s.hostAdmin.Files.Usage(c.Context(), c.Query("path"))
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{"entries": entries, "total": total, "partial": partial})
}

func (s *panel) hostFilesLargest(c fiber.Ctx) error {
	n, _ := strconv.Atoi(c.Query("limit"))
	files, partial, err := s.hostAdmin.Files.Largest(c.Context(), c.Query("path"), n)
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{"files": files, "partial": partial})
}

func (s *panel) hostFilesMkdir(c fiber.Ctx) error {
	var in struct {
		Path string `json:"path"`
	}
	if err := c.Bind().JSON(&in); err != nil {
		return domain.Invalid("invalid JSON body")
	}
	if err := s.hostAdmin.Files.Mkdir(c.Context(), in.Path); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (s *panel) hostFilesRename(c fiber.Ctx) error {
	var in struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	if err := c.Bind().JSON(&in); err != nil {
		return domain.Invalid("invalid JSON body")
	}
	if err := s.hostAdmin.Files.Rename(c.Context(), in.From, in.To); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (s *panel) hostFilesDelete(c fiber.Ctx) error {
	freed, err := s.hostAdmin.Files.Delete(c.Context(), c.Query("path"))
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{"freed_bytes": freed})
}
