package service

import (
	"context"
	"errors"

	"github.com/xenycx/rivetpanel/internal/hostfiles"
	"github.com/xenycx/rivetpanel/internal/runner"
)

// HostDocker is the host's Docker as the administration needs it.
type HostDocker interface {
	DiskUsage(ctx context.Context) (runner.DiskUsage, error)
	PruneOwnImages(ctx context.Context, keep int) ([]string, error)
}

// ImageSweeper removes images no app needs (the local runner).
type ImageSweeper interface {
	SweepImages(ctx context.Context) (runner.ImageCleanup, error)
}

// HostAdminService serves Docker disk use, the image cleanup and the host
// file manager.
type HostAdminService struct {
	Docker  HostDocker    // nil without a local Docker
	Sweeper ImageSweeper  // nil without a local runner
	Files   *hostfiles.FS // nil: the host file system is not mounted
	// KeepPanelVersions is how many earlier panel images stay for a rollback.
	KeepPanelVersions int
}

// ErrNoDocker means the panel has no local Docker.
var ErrNoDocker = errors.New("this panel has no local Docker")

// DockerUsage reports Docker's disk use.
func (h *HostAdminService) DockerUsage(ctx context.Context) (runner.DiskUsage, error) {
	if h == nil || h.Docker == nil {
		return runner.DiskUsage{}, ErrNoDocker
	}
	return h.Docker.DiskUsage(ctx)
}

// CleanupImages removes unused images now: the runner's sweep, then panel
// versions older than the ones kept.
func (h *HostAdminService) CleanupImages(ctx context.Context) (runner.ImageCleanup, error) {
	if h == nil || h.Docker == nil {
		return runner.ImageCleanup{}, ErrNoDocker
	}
	var res runner.ImageCleanup
	if h.Sweeper != nil {
		r, err := h.Sweeper.SweepImages(ctx)
		if err != nil {
			return res, err
		}
		res = r
	}
	own, err := h.Docker.PruneOwnImages(ctx, h.KeepPanelVersions)
	res.Removed = append(res.Removed, own...)
	return res, err
}
