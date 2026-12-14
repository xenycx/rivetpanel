package service

import (
	"context"
	"fmt"
	"strings"

	operator "github.com/xenycx/rivetpanel/internal/ai"
	"github.com/xenycx/rivetpanel/internal/domain"
)

// hostToolNames are the disk-space tools. They see paths and sizes, never
// file contents, so no host file reaches the AI provider.
var hostToolNames = map[string]bool{"host_disk_usage": true, "host_largest_files": true, "docker_disk_usage": true, "host_delete": true, "docker_cleanup": true}

func hostTools() []operator.Tool {
	p := map[string]any{"type": "string", "description": "Absolute host path, for example / or /var/log (default /)"}
	return []operator.Tool{
		toolSchema("host_disk_usage", "Free up space on the panel's host: list host folders' entries with the space each takes (folders scanned on their own file system), largest first, plus the disk's used and free space. Pass several folders at once in paths to drill down in one call. Administrators with host file access only; needs the host file system mounted.",
			map[string]any{"path": p, "paths": map[string]any{"type": "array", "maxItems": 8, "items": map[string]any{"type": "string"}, "description": "Several folders to measure in one call"}}),
		toolSchema("host_largest_files", "List the largest files under a host folder (default 30).",
			map[string]any{"path": p, "limit": map[string]any{"type": "integer", "minimum": 1, "maximum": 100}}),
		toolSchema("docker_disk_usage", "Docker's disk use on the panel's host: images, containers, volumes and build cache, with what removing unused ones would free (an estimate).", map[string]any{}),
		toolSchema("docker_cleanup", "Remove Docker images nothing needs: untagged images, runtime/build/add-on images no app uses, deleted apps' images and panel versions older than the previous one. Always asks the person first.", map[string]any{}),
		toolSchema("host_delete", "Delete host files or folders to free space. Always asks the person first, showing every path and its size, Autopilot included. Never delete what you have not checked with host_disk_usage or host_largest_files; prefer logs, caches, old archives and backups the person recognises. System folders, Docker's data and folders running containers use are refused.",
			map[string]any{"paths": map[string]any{"type": "array", "minItems": 1, "maxItems": 20, "items": map[string]any{"type": "string"}}, "reason": map[string]any{"type": "string", "description": "Why these can go, shown to the person"}}, "paths", "reason"),
	}
}

func (s *AIService) hostTool(ctx context.Context, actor domain.User, run *domain.AIRun, call *domain.AIToolCall, a agentArgs) (string, bool, error) {
	h := s.Host
	switch call.Name {
	case "docker_disk_usage":
		if !actor.Can(domain.PermSystemView) {
			return "", false, domain.Denied(actor, domain.PermSystemView)
		}
		du, err := h.DockerUsage(ctx)
		if err != nil {
			return "", false, err
		}
		return jsonText(du), false, nil
	case "docker_cleanup":
		if !actor.Can(domain.PermHostFiles) {
			return "", false, domain.Denied(actor, domain.PermHostFiles)
		}
		if h == nil || h.Docker == nil {
			return "", false, ErrNoDocker
		}
		if !s.awaitMutation(ctx, run, call, "Remove unused Docker images", map[string]any{"action": "docker image cleanup"}) {
			return "Rejected by user.", false, nil
		}
		res, err := h.CleanupImages(ctx)
		s.audit(ctx, actor, run, "panel", "", "ai.docker_cleanup", fmt.Sprintf("%d removed", len(res.Removed)), map[bool]string{true: "ok", false: "error"}[err == nil])
		if err != nil && len(res.Removed) == 0 {
			return "", false, err
		}
		return jsonText(res), len(res.Removed) > 0, nil
	}
	if !actor.Can(domain.PermHostFiles) {
		return "", false, domain.Denied(actor, domain.PermHostFiles)
	}
	if h == nil || h.Files == nil {
		return "", false, domain.Invalid("the host file system is not mounted on this panel (RIVET_HOST_ROOT); use docker_disk_usage and docker_cleanup")
	}
	fs := h.Files
	switch call.Name {
	case "host_disk_usage":
		paths := a.strs("paths")
		if len(paths) == 0 {
			paths = []string{a.str("path")}
		}
		if len(paths) > 8 {
			paths = paths[:8]
		}
		var b strings.Builder
		if total, free, err := fs.Disk(paths[0]); err == nil && total > 0 {
			fmt.Fprintf(&b, "Disk: %s used of %s, %s free\n\n", humanBytes(int64(total-free)), humanBytes(int64(total)), humanBytes(int64(free)))
		}
		for _, p := range paths {
			entries, total, partial, err := fs.Usage(ctx, p)
			if err != nil {
				fmt.Fprintf(&b, "%s: %v\n\n", p, err)
				continue
			}
			if p == "" {
				p = "/"
			}
			fmt.Fprintf(&b, "%s — total %s", p, humanBytes(total))
			if partial {
				b.WriteString(" (the scan ran out of time; sizes are lower bounds)")
			}
			b.WriteString("\n")
			for i, e := range entries {
				if i == 40 {
					fmt.Fprintf(&b, "... %d more\n", len(entries)-40)
					break
				}
				note := ""
				if e.Skipped {
					note = " (system, not scanned)"
				} else if e.Protected {
					note = " (protected)"
				}
				fmt.Fprintf(&b, "%10s  %-7s %s%s\n", humanBytes(e.Size), e.Type, e.Path, note)
			}
			b.WriteString("\n")
		}
		return b.String(), false, nil
	case "host_largest_files":
		n := int(a.int("limit"))
		if n <= 0 {
			n = 30
		}
		files, partial, err := fs.Largest(ctx, a.str("path"), min(n, 100))
		if err != nil {
			return "", false, err
		}
		var b strings.Builder
		if partial {
			b.WriteString("(the scan ran out of time; this is what it reached)\n")
		}
		for _, e := range files {
			note := ""
			if e.Protected {
				note = " (protected)"
			}
			fmt.Fprintf(&b, "%10s  %s%s\n", humanBytes(e.Size), e.Path, note)
		}
		if len(files) == 0 {
			b.WriteString("No files found.")
		}
		return b.String(), false, nil
	case "host_delete":
		paths := a.strs("paths")
		if len(paths) == 0 || len(paths) > 20 {
			return "", false, domain.Invalid("give 1 to 20 paths")
		}
		type item struct {
			Path string `json:"path"`
			Type string `json:"type"`
			Size string `json:"size"`
		}
		var ok []item
		var refused []string
		var total int64
		for _, p := range paths {
			e, why, err := fs.SizeOf(ctx, p)
			if err != nil {
				refused = append(refused, p+": "+err.Error())
				continue
			}
			if why != "" {
				refused = append(refused, p+": "+why)
				continue
			}
			ok = append(ok, item{e.Path, e.Type, humanBytes(e.Size)})
			total += e.Size
		}
		if len(ok) == 0 {
			return "Nothing can be deleted:\n" + strings.Join(refused, "\n"), false, nil
		}
		// Always ask, Autopilot included: host files cannot be restored.
		detail := map[string]any{"delete": ok, "total": humanBytes(total), "reason": a.str("reason"), "refused": refused}
		if !s.awaitMutation(ctx, run, call, fmt.Sprintf("Delete %d host path(s), %s", len(ok), humanBytes(total)), detail) {
			return "Rejected by user.", false, nil
		}
		var b strings.Builder
		var freed int64
		for _, it := range ok {
			n, err := fs.Delete(ctx, it.Path)
			res := "ok"
			if err != nil {
				res = "error"
				fmt.Fprintf(&b, "%s: %v\n", it.Path, err)
			} else {
				freed += n
				fmt.Fprintf(&b, "deleted %s (%s)\n", it.Path, humanBytes(n))
			}
			s.audit(ctx, actor, run, "panel", "", "ai.host_delete", clipService(it.Path, 200), res)
		}
		for _, r := range refused {
			fmt.Fprintf(&b, "refused %s\n", r)
		}
		fmt.Fprintf(&b, "Freed %s.", humanBytes(freed))
		return b.String(), freed > 0, nil
	}
	return "", false, domain.Invalid("unknown tool")
}
