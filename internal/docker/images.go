package docker

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/distribution/reference"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/errdefs"

	"github.com/xenycx/rivetpanel/internal/runner"
)

const noneTag = "<none>:<none>"

// ListImages returns the local images (top-level, as `docker images` does).
func (a *Adapter) ListImages(ctx context.Context) ([]runner.ImageInfo, error) {
	ctx, cancel := within(ctx, opTimeout)
	defer cancel()
	list, err := a.cli.ImageList(ctx, image.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]runner.ImageInfo, 0, len(list))
	for _, im := range list {
		info := runner.ImageInfo{ID: im.ID, Created: time.Unix(im.Created, 0), Size: im.Size}
		for _, t := range im.RepoTags {
			if t != "" && t != noneTag {
				info.Tags = append(info.Tags, t)
			}
		}
		out = append(out, info)
	}
	return out, nil
}

// ImageID returns the ID of a local image without pulling it.
func (a *Adapter) ImageID(ctx context.Context, ref string) (string, error) {
	ctx, cancel := within(ctx, opTimeout)
	defer cancel()
	img, err := a.cli.ImageInspect(ctx, ref)
	if errdefs.IsNotFound(err) {
		return "", runner.ErrNoImage
	}
	if err != nil {
		return "", err
	}
	return img.ID, nil
}

// ContainerImageIDs returns the image of every container on the host.
func (a *Adapter) ContainerImageIDs(ctx context.Context) (map[string]bool, error) {
	ctx, cancel := within(ctx, opTimeout)
	defer cancel()
	list, err := a.cli.ContainerList(ctx, container.ListOptions{All: true})
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(list))
	for _, c := range list {
		out[c.ImageID] = true
	}
	return out, nil
}

// RemoveImage removes a tag or an untagged image, never by force; a missing
// image is not an error.
func (a *Adapter) RemoveImage(ctx context.Context, ref string) error {
	ctx, cancel := within(ctx, opTimeout)
	defer cancel()
	_, err := a.cli.ImageRemove(ctx, ref, image.RemoveOptions{PruneChildren: true})
	if errdefs.IsNotFound(err) {
		return nil
	}
	return err
}

var _ runner.ImageCleaner = (*Adapter)(nil)

// DiskUsage reports Docker's disk use, as `docker system df` does.
func (a *Adapter) DiskUsage(ctx context.Context) (runner.DiskUsage, error) {
	ctx, cancel := within(ctx, 2*time.Minute)
	defer cancel()
	du, err := a.cli.DiskUsage(ctx, types.DiskUsageOptions{})
	if err != nil {
		return runner.DiskUsage{}, err
	}
	var out runner.DiskUsage
	out.Images.SizeBytes = du.LayersSize
	var usedImages int64
	for _, im := range du.Images {
		if im == nil {
			continue
		}
		out.Images.Count++
		tagged := false
		for _, t := range im.RepoTags {
			if t != "" && t != noneTag {
				tagged = true
			}
		}
		if !tagged {
			out.UntaggedImages++
		}
		if im.Containers > 0 {
			out.Images.Active++
			if im.SharedSize >= 0 {
				usedImages += im.Size - im.SharedSize
			}
		} else {
			out.UnusedImages++
		}
	}
	// Shared layers count once in LayersSize; what is used is what stays.
	out.Images.ReclaimableBytes = max(du.LayersSize-usedImages-sharedUsed(du.Images), 0)
	for _, c := range du.Containers {
		if c == nil {
			continue
		}
		out.Containers.Count++
		out.Containers.SizeBytes += c.SizeRw
		if c.State == container.StateRunning {
			out.Containers.Active++
		} else {
			out.Containers.ReclaimableBytes += c.SizeRw
		}
	}
	for _, v := range du.Volumes {
		if v == nil || v.UsageData == nil {
			continue
		}
		out.Volumes.Count++
		if v.UsageData.Size > 0 {
			out.Volumes.SizeBytes += v.UsageData.Size
		}
		if v.UsageData.RefCount > 0 {
			out.Volumes.Active++
		} else if v.UsageData.Size > 0 {
			out.Volumes.ReclaimableBytes += v.UsageData.Size
		}
	}
	for _, b := range du.BuildCache {
		if b == nil {
			continue
		}
		out.BuildCache.Count++
		out.BuildCache.SizeBytes += b.Size
		if b.InUse {
			out.BuildCache.Active++
		} else if !b.Shared {
			out.BuildCache.ReclaimableBytes += b.Size
		}
	}
	out.TotalBytes = out.Images.SizeBytes + out.Containers.SizeBytes + out.Volumes.SizeBytes + out.BuildCache.SizeBytes
	out.ReclaimableBytes = out.Images.ReclaimableBytes + out.Containers.ReclaimableBytes + out.Volumes.ReclaimableBytes + out.BuildCache.ReclaimableBytes
	return out, nil
}

// sharedUsed is the size of layers shared by images that containers use
// (counted once: the largest shared size among them is a lower bound).
func sharedUsed(images []*image.Summary) int64 {
	var m int64
	for _, im := range images {
		if im != nil && im.Containers > 0 && im.SharedSize > m {
			m = im.SharedSize
		}
	}
	return m
}

// PruneOwnImages removes older versions of the image the panel's own
// container runs, keeping the current one and the newest keep earlier ones
// for a rollback. Outside a container it does nothing. It returns the tags
// removed.
func (a *Adapter) PruneOwnImages(ctx context.Context, keep int) ([]string, error) {
	if !InContainer() {
		return nil, nil
	}
	var self container.InspectResponse
	var err error
	found := false
	for _, id := range selfCandidates() {
		ictx, cancel := within(ctx, opTimeout)
		self, err = a.cli.ContainerInspect(ictx, id)
		cancel()
		if err == nil {
			found = true
			break
		}
		if !errdefs.IsNotFound(err) {
			return nil, err
		}
	}
	if !found || self.Config == nil {
		return nil, ErrSelfUnknown
	}
	named, err := reference.ParseNormalizedNamed(self.Config.Image)
	if err != nil {
		return nil, fmt.Errorf("panel image %q: %w", self.Config.Image, err)
	}
	repo := reference.TrimNamed(named).Name()
	images, err := a.ListImages(ctx)
	if err != nil {
		return nil, err
	}
	used, err := a.ContainerImageIDs(ctx)
	if err != nil {
		return nil, err
	}
	type cand struct {
		info runner.ImageInfo
		tags []string
	}
	var older []cand
	for _, im := range images {
		if im.ID == self.Image {
			continue
		}
		var tags []string
		for _, t := range im.Tags {
			if n, err := reference.ParseNormalizedNamed(t); err == nil && reference.TrimNamed(n).Name() == repo {
				tags = append(tags, t)
			}
		}
		if len(tags) > 0 {
			older = append(older, cand{im, tags})
		}
	}
	sort.Slice(older, func(i, j int) bool { return older[i].info.Created.After(older[j].info.Created) })
	var removed []string
	var errs []error
	for i, c := range older {
		if i < keep || used[c.info.ID] {
			continue
		}
		for _, t := range c.tags {
			if err := a.RemoveImage(ctx, t); err != nil {
				errs = append(errs, err)
				continue
			}
			removed = append(removed, t)
		}
	}
	return removed, errors.Join(errs...)
}

// BindSources returns the host folders and files running containers have
// bind-mounted: all of them, and those of the panel's own container.
func (a *Adapter) BindSources(ctx context.Context) (all, self []string, err error) {
	ctx, cancel := within(ctx, opTimeout)
	defer cancel()
	list, err := a.cli.ContainerList(ctx, container.ListOptions{})
	if err != nil {
		return nil, nil, err
	}
	me := map[string]bool{}
	in := InContainer()
	if in {
		for _, id := range selfCandidates() {
			me[id] = true
		}
	}
	found := false
	for _, c := range list {
		mine := me[c.ID]
		for _, n := range c.Names {
			mine = mine || me[strings.TrimPrefix(n, "/")]
		}
		if !mine {
			for id := range me {
				if len(id) >= 12 && strings.HasPrefix(c.ID, id) {
					mine = true
				}
			}
		}
		found = found || mine
		if wd := c.Labels["com.docker.compose.project.working_dir"]; wd != "" {
			// Its compose file and environment file (and those of every
			// other compose project) stay out of reach.
			all = append(all, wd)
			if mine {
				self = append(self, wd)
			}
		}
		for _, m := range c.Mounts {
			if m.Type != mount.TypeBind || m.Source == "" {
				continue
			}
			all = append(all, m.Source)
			if mine {
				self = append(self, m.Source)
			}
		}
	}
	if in && !found {
		// The panel's own mounts (its database and keys) are unknown.
		return nil, nil, ErrSelfUnknown
	}
	return all, self, nil
}

// HostPath translates a path inside the panel's container to the Docker
// host's path (unchanged outside a container or without a path map).
func (a *Adapter) HostPath(p string) string {
	if len(a.paths) == 0 {
		return p
	}
	return a.paths.Translate(p)
}
