package runner

import (
	"context"
	"errors"
	"time"

	"github.com/distribution/reference"

	"github.com/xenycx/rivetpanel/internal/addons"
	"github.com/xenycx/rivetpanel/internal/domain"
)

// ErrNoImage means an image is not present locally.
var ErrNoImage = errors.New("image not present locally")

// ImageInfo is one local image.
type ImageInfo struct {
	ID      string
	Tags    []string // repository:tag, without Docker's "<none>:<none>"
	Created time.Time
	Size    int64
}

// ImageCleaner lists and removes local images. Optional: without it the
// runner leaves images alone.
type ImageCleaner interface {
	ListImages(ctx context.Context) ([]ImageInfo, error)
	// ImageID returns the local image a reference names, without pulling;
	// ErrNoImage when it is absent.
	ImageID(ctx context.Context, ref string) (string, error)
	// ContainerImageIDs returns the images of every container on the host,
	// running or not, the panel's or not.
	ContainerImageIDs(ctx context.Context) (map[string]bool, error)
	// RemoveImage removes a tag, or an untagged image by ID. It never forces:
	// Docker refuses an image a container still uses.
	RemoveImage(ctx context.Context, ref string) error
}

// ImageCleanup is the result of one image sweep.
type ImageCleanup struct {
	Removed    []string `json:"removed"`     // tags or image IDs removed
	FreedBytes int64    `json:"freed_bytes"` // size of the images that are now gone
	Skipped    string   `json:"skipped,omitempty"`
}

const (
	// imageSweepEvery is the periodic sweep interval.
	imageSweepEvery = 6 * time.Hour
	// imageSweepDelay lets a replaced container go before the images that
	// were left behind are swept.
	imageSweepDelay = time.Minute
	// danglingMinAge protects an untagged image that is still being built by
	// hand on the host.
	danglingMinAge = time.Hour
)

// releaseImage records that an app no longer uses ref: unused tags of its
// repository are removed at the next sweep.
func (r *Runner) releaseImage(ref string) {
	repo := imageRepo(ref)
	if repo == "" {
		return
	}
	r.mu.Lock()
	if r.released == nil {
		r.released = map[string]bool{}
	}
	r.released[repo] = true
	r.mu.Unlock()
	r.kickImageSweep()
}

// noteAppImage remembers the image a container app runs; when it changes, the
// previous one is released.
func (r *Runner) noteAppImage(botID, ref string) {
	r.mu.Lock()
	if r.appImages == nil {
		r.appImages = map[string]string{}
	}
	prev := r.appImages[botID]
	r.appImages[botID] = ref
	r.mu.Unlock()
	if prev != "" && prev != ref {
		r.releaseImage(prev)
	}
}

// kickImageSweep asks for a sweep shortly (no-op when cleanup is off).
func (r *Runner) kickImageSweep() {
	if !r.opts.ImageCleanup {
		return
	}
	select {
	case r.sweepKick <- struct{}{}:
	default:
	}
}

// imageLoop sweeps images periodically and after a deletion or a pull.
func (r *Runner) imageLoop(ctx context.Context) {
	if !r.opts.ImageCleanup {
		return
	}
	if _, ok := r.docker.(ImageCleaner); !ok {
		return
	}
	next := time.NewTimer(5 * time.Minute) // first sweep once the panel settled
	defer next.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-r.sweepKick:
			if !sleep(ctx, imageSweepDelay) {
				return
			}
		case <-next.C:
		}
		res, err := r.SweepImages(ctx)
		switch {
		case err != nil:
			r.log.Warn("image cleanup", "err", err)
		case len(res.Removed) > 0:
			r.log.Info("removed unused images", "count", len(res.Removed), "freed_bytes", res.FreedBytes, "images", res.Removed)
		}
		if !next.Stop() {
			select {
			case <-next.C:
			default:
			}
		}
		next.Reset(imageSweepEvery)
	}
}

// SweepImages removes images nothing needs any more:
//   - untagged images (left behind when a pull replaced a tag) older than an hour;
//   - runtime, build and add-on images of the panel that no app on this node uses;
//   - tags of an app's image repository once the app was deleted or moved to
//     another image, unless another app uses them.
//
// An image any container uses (the panel's or not) or any remaining app
// needs is kept. Images are never removed by force.
func (r *Runner) SweepImages(ctx context.Context) (ImageCleanup, error) {
	ic, ok := r.docker.(ImageCleaner)
	if !ok {
		return ImageCleanup{Skipped: "this runner cannot manage images"}, nil
	}
	r.sweepMu.Lock()
	defer r.sweepMu.Unlock()
	r.mu.Lock()
	ready := r.ready
	released := r.released
	r.released = nil
	r.mu.Unlock()
	restore := func() {
		r.mu.Lock()
		for k := range released {
			if r.released == nil {
				r.released = map[string]bool{}
			}
			r.released[k] = true
		}
		r.mu.Unlock()
	}
	if ready != nil {
		restore()
		return ImageCleanup{Skipped: "docker is unavailable"}, nil
	}
	refs, err := r.neededImageRefs(ctx)
	if err != nil {
		restore()
		return ImageCleanup{}, err
	}
	needed := map[string]bool{}
	for ref := range refs {
		id, err := ic.ImageID(ctx, ref)
		if errors.Is(err, ErrNoImage) {
			continue
		}
		if err != nil {
			restore()
			return ImageCleanup{}, err
		}
		needed[id] = true
	}
	ours := map[string]bool{}
	for _, ref := range r.panelImageRefs() {
		if id, err := ic.ImageID(ctx, ref); err == nil {
			ours[id] = true
		}
	}
	used, err := ic.ContainerImageIDs(ctx)
	if err != nil {
		restore()
		return ImageCleanup{}, err
	}
	images, err := ic.ListImages(ctx)
	if err != nil {
		restore()
		return ImageCleanup{}, err
	}
	var res ImageCleanup
	now := r.now()
	for _, im := range images {
		if used[im.ID] || needed[im.ID] {
			continue
		}
		var drop []string
		switch {
		case len(im.Tags) == 0:
			if now.Sub(im.Created) >= danglingMinAge {
				drop = []string{im.ID}
			}
		case ours[im.ID]:
			drop = im.Tags
		default:
			for _, t := range im.Tags {
				if released[imageRepo(t)] {
					drop = append(drop, t)
				}
			}
		}
		gone := len(drop) > 0
		for _, ref := range drop {
			if err := ic.RemoveImage(ctx, ref); err != nil {
				r.log.Debug("image kept", "image", ref, "err", err)
				gone = false
				continue
			}
			res.Removed = append(res.Removed, ref)
		}
		if gone && (len(im.Tags) == 0 || len(drop) == len(im.Tags)) {
			res.FreedBytes += im.Size
		}
	}
	if len(res.Removed) > 0 {
		// Cached digests may name an image that is gone: resolve again.
		r.mu.Lock()
		r.images = nil
		r.mu.Unlock()
	}
	return res, nil
}

// neededImageRefs are the images every app on this node needs: its runtime
// and build images (or its own image) and its add-ons'.
func (r *Runner) neededImageRefs(ctx context.Context) (map[string]bool, error) {
	bots, err := r.store.ListBotsByNode(ctx, r.opts.NodeID)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	add := func(ref string) {
		if ref != "" {
			out[ref] = true
		}
	}
	for _, b := range bots {
		if b.DesiredState == domain.DesiredDeleted {
			continue
		}
		rt, ok, err := r.runtimeFor(ctx, b)
		if err != nil {
			return nil, err
		}
		if ok {
			add(rt.ImageRef())
			add(rt.BuilderRef())
		}
		if b.IsContainer() {
			add(b.ImageRef)
		}
		for _, a := range b.Addons {
			if k, ok := addons.Get(a.Kind); ok {
				add(k.Image)
			}
		}
	}
	return out, nil
}

// panelImageRefs are the images the panel itself pulls: runtime and build
// images of its catalog, add-on images and the query tool.
func (r *Runner) panelImageRefs() []string {
	var out []string
	if r.cat != nil {
		for _, rt := range r.cat.List() {
			out = append(out, rt.ImageRef(), rt.BuilderRef())
		}
	}
	for _, k := range addons.List() {
		out = append(out, k.Image)
	}
	return append(out, SQLiteImage)
}

// imageRepo is the normalized repository of an image reference
// ("node:24" -> "docker.io/library/node"), or "" when it is not one.
func imageRepo(ref string) string {
	named, err := reference.ParseNormalizedNamed(ref)
	if err != nil {
		return ""
	}
	return reference.TrimNamed(named).Name()
}

// DiskUsage is Docker's disk use on a host, with what removing unused
// objects would free.
type DiskUsage struct {
	Images           DiskUsageItem `json:"images"`
	Containers       DiskUsageItem `json:"containers"`
	Volumes          DiskUsageItem `json:"volumes"`
	BuildCache       DiskUsageItem `json:"build_cache"`
	TotalBytes       int64         `json:"total_bytes"`
	ReclaimableBytes int64         `json:"reclaimable_bytes"`
	UntaggedImages   int           `json:"untagged_images"`
	UnusedImages     int           `json:"unused_images"`
}

// DiskUsageItem is one kind of Docker object.
type DiskUsageItem struct {
	Count            int   `json:"count"`
	Active           int   `json:"active"`
	SizeBytes        int64 `json:"size_bytes"`
	ReclaimableBytes int64 `json:"reclaimable_bytes"`
}
