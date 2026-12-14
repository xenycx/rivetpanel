package runner

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/xenycx/rivetpanel/internal/domain"
	"github.com/xenycx/rivetpanel/internal/runtimes"
)

// imageDocker adds an image store to the fake Docker.
type imageDocker struct {
	*fakeDocker
	mu      sync.Mutex
	images  map[string]*ImageInfo // by ID
	inUse   map[string]bool       // image IDs containers use
	removed []string
}

func (d *imageDocker) add(id string, age time.Duration, now time.Time, tags ...string) {
	d.images[id] = &ImageInfo{ID: id, Tags: tags, Created: now.Add(-age), Size: 100}
}

func (d *imageDocker) ListImages(context.Context) ([]ImageInfo, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []ImageInfo
	for _, im := range d.images {
		out = append(out, *im)
	}
	return out, nil
}

func (d *imageDocker) ImageID(_ context.Context, ref string) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if im, ok := d.images[ref]; ok {
		return im.ID, nil
	}
	for _, im := range d.images {
		for _, t := range im.Tags {
			if imageRepo(t) == imageRepo(ref) && tagOf(t) == tagOf(ref) {
				return im.ID, nil
			}
		}
	}
	return "", ErrNoImage
}

func tagOf(ref string) string {
	for i := len(ref) - 1; i >= 0 && ref[i] != '/'; i-- {
		if ref[i] == ':' {
			return ref[i+1:]
		}
	}
	return "latest"
}

func (d *imageDocker) ContainerImageIDs(context.Context) (map[string]bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return maps(d.inUse), nil
}

func maps(m map[string]bool) map[string]bool {
	out := map[string]bool{}
	for k, v := range m {
		out[k] = v
	}
	return out
}

func (d *imageDocker) RemoveImage(_ context.Context, ref string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.removed = append(d.removed, ref)
	if im, ok := d.images[ref]; ok {
		delete(d.images, im.ID)
		return nil
	}
	for id, im := range d.images {
		if i := slices.Index(im.Tags, ref); i >= 0 {
			im.Tags = slices.Delete(im.Tags, i, i+1)
			if len(im.Tags) == 0 {
				delete(d.images, id)
			}
		}
	}
	return nil
}

func newImageRig(t *testing.T) (*rig, *imageDocker) {
	g := newRig(t, func(o *Options) { o.ImageCleanup = true })
	d := &imageDocker{fakeDocker: g.fd, images: map[string]*ImageInfo{}, inUse: map[string]bool{}}
	g.r.docker = d
	g.r.setReady(nil, Capabilities{})
	return g, d
}

func TestSweepImagesKeepsWhatAppsNeed(t *testing.T) {
	g, d := newImageRig(t)
	ctx := context.Background()
	node, _ := g.r.cat.Get("nodejs")
	// The test bot is a Node app: its runtime and build images stay.
	d.add("node-run", 48*time.Hour, g.now, node.ImageRef())
	if node.BuilderRef() != node.ImageRef() {
		d.add("node-build", 48*time.Hour, g.now, node.BuilderRef())
	}
	// A Go build image no app uses goes; so does an untagged leftover.
	goRT, _ := g.r.cat.Get("go")
	d.add("go-build", 48*time.Hour, g.now, goRT.BuilderRef())
	d.add("old-pull", 48*time.Hour, g.now)
	// A fresh untagged image (a build in progress) and one a container
	// outside the panel uses stay; so does an image the panel never pulled.
	d.add("fresh", 10*time.Minute, g.now)
	d.add("traefik", 48*time.Hour, g.now, "traefik:v3")
	d.add("someone-else", 48*time.Hour, g.now)
	d.inUse["someone-else"] = true
	// A stopped container app keeps its image.
	if err := g.db.CreateBot(ctx, domain.Bot{ID: "22222222-2222-4333-8444-555555555555", OwnerID: "u", NodeID: domain.LocalNodeID, Name: "maps",
		Kind: domain.KindContainer, Runtime: runtimes.ImageRuntimeID, Argv: []string{}, ImageRef: "ghcr.io/x/maps:latest", MemoryBytes: 256 << 20, NanoCPUs: 5e8, PidsLimit: 128,
		CreatedAtMS: 1, UpdatedAtMS: 1}); err != nil {
		t.Fatal(err)
	}
	d.add("maps", 48*time.Hour, g.now, "ghcr.io/x/maps:latest")
	g.r.mu.Lock()
	g.r.images = map[string]string{"x": "y"}
	g.r.mu.Unlock()

	res, err := g.r.SweepImages(ctx)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(res.Removed)
	want := []string{goRT.BuilderRef(), "old-pull"}
	slices.Sort(want)
	if !slices.Equal(res.Removed, want) {
		t.Fatalf("removed %v, want %v", res.Removed, want)
	}
	for _, keep := range []string{"node-run", "fresh", "traefik", "someone-else", "maps"} {
		if d.images[keep] == nil {
			t.Errorf("%s was removed", keep)
		}
	}
	g.r.mu.Lock()
	cached := len(g.r.images)
	g.r.mu.Unlock()
	if cached != 0 {
		t.Error("resolved image cache was not cleared after a removal")
	}
}

func TestSweepImagesRemovesReleasedRepository(t *testing.T) {
	g, d := newImageRig(t)
	ctx := context.Background()
	// A deleted app's image and its older date-stamped tags go; a tag of the
	// same repository another app still runs stays.
	d.add("ink1", 48*time.Hour, g.now, "inkalibi:20261201")
	d.add("ink2", 24*time.Hour, g.now, "inkalibi:20261210", "inkalibi:latest")
	d.add("ink3", 24*time.Hour, g.now, "inkalibi:shared")
	d.add("other", 24*time.Hour, g.now, "other:1")
	if err := g.db.CreateBot(ctx, domain.Bot{ID: "33333333-2222-4333-8444-555555555555", OwnerID: "u", NodeID: domain.LocalNodeID, Name: "ink2",
		Kind: domain.KindContainer, Runtime: runtimes.ImageRuntimeID, Argv: []string{}, ImageRef: "inkalibi:shared", MemoryBytes: 256 << 20, NanoCPUs: 5e8, PidsLimit: 128,
		CreatedAtMS: 1, UpdatedAtMS: 1}); err != nil {
		t.Fatal(err)
	}
	g.r.releaseImage("inkalibi:20261210")
	if _, err := g.r.SweepImages(ctx); err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{"ink1", "ink2"} {
		if d.images[gone] != nil {
			t.Errorf("%s was kept", gone)
		}
	}
	for _, keep := range []string{"ink3", "other"} {
		if d.images[keep] == nil {
			t.Errorf("%s was removed", keep)
		}
	}
	// The release is used once.
	g.r.mu.Lock()
	n := len(g.r.released)
	g.r.mu.Unlock()
	if n != 0 {
		t.Errorf("released set not consumed: %d", n)
	}
}

func TestPurgeReleasesContainerImage(t *testing.T) {
	g, _ := newImageRig(t)
	ctx := context.Background()
	id := "44444444-2222-4333-8444-555555555555"
	if err := g.db.CreateBot(ctx, domain.Bot{ID: id, OwnerID: "u", NodeID: domain.LocalNodeID, Name: "maps",
		Kind: domain.KindContainer, Runtime: runtimes.ImageRuntimeID, Argv: []string{}, ImageRef: "ghcr.io/x/maps:latest", MemoryBytes: 256 << 20, NanoCPUs: 5e8, PidsLimit: 128,
		CreatedAtMS: 1, UpdatedAtMS: 1}); err != nil {
		t.Fatal(err)
	}
	g.ws.Create(id)
	if err := g.r.Purge(ctx, id); err != nil {
		t.Fatal(err)
	}
	g.r.mu.Lock()
	ok := g.r.released["ghcr.io/x/maps"]
	g.r.mu.Unlock()
	if !ok {
		t.Fatal("deleting a container app did not release its image repository")
	}
	select {
	case <-g.r.sweepKick:
	default:
		t.Fatal("deleting an app did not schedule an image sweep")
	}
}

func TestNoteAppImageReleasesPrevious(t *testing.T) {
	g, _ := newImageRig(t)
	g.r.noteAppImage("b", "inkalibi:1")
	g.r.noteAppImage("b", "inkalibi:1")
	g.r.mu.Lock()
	n := len(g.r.released)
	g.r.mu.Unlock()
	if n != 0 {
		t.Fatal("an unchanged image was released")
	}
	g.r.noteAppImage("b", "inkalibi:2")
	g.r.mu.Lock()
	ok := g.r.released["docker.io/library/inkalibi"]
	g.r.mu.Unlock()
	if !ok {
		t.Fatal("the previous image was not released")
	}
}
