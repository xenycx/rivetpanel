package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/xenycx/rivetpanel/internal/domain"
	"github.com/xenycx/rivetpanel/internal/service"
	"github.com/xenycx/rivetpanel/internal/sitehost"
)

type fakeTXT struct {
	mu   sync.Mutex
	recs map[string][]string
}

func (f *fakeTXT) LookupTXT(_ context.Context, name string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r, ok := f.recs[name]; ok {
		return r, nil
	}
	return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
}

func (f *fakeTXT) set(name string, vals ...string) {
	f.mu.Lock()
	f.recs[name] = vals
	f.mu.Unlock()
}

type siteRig struct {
	e     *env
	svc   *service.SiteService
	host  http.Handler
	dns   *fakeTXT
	owner *client
}

func newSiteRig(t *testing.T) *siteRig {
	e := newEnv(t)
	e.bots.Limits.MaxSitesPerUser = 3
	dns := &fakeTXT{recs: map[string][]string{}}
	svc := &service.SiteService{Store: e.db, Bots: e.bots, Dir: filepath.Join(t.TempDir(), "sites"), BaseURL: "http://sites.test:8081",
		PanelHost: "panel.example.com", MaxBytes: 8 << 20, Resolver: dns}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); svc.Wait() })
	if err := svc.Start(ctx); err != nil {
		t.Fatal(err)
	}
	e.app = New(Deps{Log: slog.New(slog.NewTextHandler(io.Discard, nil)), DB: e.db, Auth: e.auth, Bots: e.bots, Catalog: e.bots.Catalog,
		SecureCookies: true, Nodes: e.db, MaxUpload: 2 << 20, Sites: svc})
	return &siteRig{e: e, svc: svc, host: &sitehost.Handler{Sites: svc}, dns: dns, owner: e.user("owner@x.io", domain.RoleUser)}
}

func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for n, c := range files {
		w, err := zw.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(c))
	}
	zw.Close()
	return buf.Bytes()
}

// get requests a hosted page by host name.
func (r *siteRig) get(host, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", path, nil)
	req.Host = host
	rec := httptest.NewRecorder()
	r.host.ServeHTTP(rec, req)
	return rec
}

func TestStaticSiteLifecycle(t *testing.T) {
	r := newSiteRig(t)
	c := r.owner
	var info struct {
		Enabled    bool
		ExampleURL string `json:"example_url"`
	}
	json.Unmarshal(c.mustStatus(200, "GET", "/api/v1/sites-info", nil), &info)
	if !info.Enabled || info.ExampleURL != "http://example.sites.test:8081" {
		t.Fatalf("info = %+v", info)
	}
	var site struct{ ID, Slug, URL string }
	json.Unmarshal(c.mustStatus(201, "POST", "/api/v1/sites", map[string]string{"name": "My Docs!"}), &site)
	if site.Slug != "my-docs" || site.URL != "http://my-docs.sites.test:8081" {
		t.Fatalf("site = %+v", site)
	}
	c.mustStatus(400, "POST", "/api/v1/sites", map[string]string{"name": "x", "slug": "my-docs"})
	c.mustStatus(400, "POST", "/api/v1/sites", map[string]string{"name": "x", "slug": "admin"})
	c.mustStatus(400, "POST", "/api/v1/sites", map[string]string{"name": "x", "slug": "Bad_Slug"})
	host := "my-docs.sites.test:8081"
	if rec := r.get(host, "/"); rec.Code != 503 {
		t.Fatalf("empty site: %d", rec.Code)
	}

	// A zipped dist/ folder is unwrapped; dotfiles are never served.
	up := zipOf(t, map[string]string{"dist/index.html": "home", "dist/about.html": "about", "dist/docs/index.html": "docs",
		"dist/.env": "SECRET=1", "dist/404.html": "custom 404", "dist/app.js": "js"})
	resp, body := c.raw("POST", "/api/v1/sites/"+site.ID+"/upload", up, "application/zip")
	if resp.StatusCode != 201 {
		t.Fatalf("upload: %d %s", resp.StatusCode, body)
	}
	for _, tc := range []struct {
		path, want string
		code       int
	}{
		{"/", "home", 200}, {"/about", "about", 200}, {"/about.html", "about", 200}, {"/docs/", "docs", 200},
		{"/app.js", "js", 200}, {"/.env", "custom 404", 404}, {"/missing", "custom 404", 404}, {"/../../etc/passwd", "custom 404", 404},
	} {
		rec := r.get(host, tc.path)
		if rec.Code != tc.code || rec.Body.String() != tc.want {
			t.Fatalf("GET %s: %d %q", tc.path, rec.Code, rec.Body.String())
		}
	}
	if rec := r.get(host, "/docs"); rec.Code != 301 || rec.Header().Get("Location") != "/docs/" {
		t.Fatalf("directory redirect: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	if rec := r.get(host, "/"); rec.Header().Get("Cache-Control") != "no-cache" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("headers = %v", rec.Header())
	}
	if rec := r.get("nothing.sites.test", "/"); rec.Code != 404 || !strings.Contains(rec.Body.String(), "No site here") {
		t.Fatalf("unknown host: %d", rec.Code)
	}
	if rec := r.get("panel.example.com", "/"); rec.Code != 404 {
		t.Fatalf("panel host served a site: %d", rec.Code)
	}

	// Single-page applications fall back to index.html.
	c.mustStatus(200, "PATCH", "/api/v1/sites/"+site.ID, map[string]any{"spa": true})
	if rec := r.get(host, "/deep/link"); rec.Code != 200 || rec.Body.String() != "home" {
		t.Fatalf("spa fallback: %d %q", rec.Code, rec.Body.String())
	}

	// A new release replaces the old one; rolling back restores it.
	c.raw("POST", "/api/v1/sites/"+site.ID+"/upload", zipOf(t, map[string]string{"index.html": "v2"}), "application/zip")
	if rec := r.get(host, "/"); rec.Body.String() != "v2" {
		t.Fatalf("after second upload: %q", rec.Body.String())
	}
	var detail struct {
		Releases []struct {
			ID      string
			Current bool
		}
	}
	json.Unmarshal(c.mustStatus(200, "GET", "/api/v1/sites/"+site.ID, nil), &detail)
	if len(detail.Releases) != 2 || !detail.Releases[0].Current {
		t.Fatalf("releases = %+v", detail.Releases)
	}
	c.mustStatus(204, "POST", "/api/v1/sites/"+site.ID+"/releases/"+detail.Releases[1].ID+"/activate", nil)
	if rec := r.get(host, "/"); rec.Body.String() != "home" {
		t.Fatalf("after rollback: %q", rec.Body.String())
	}

	// Bad archives change nothing.
	if resp, _ := c.raw("POST", "/api/v1/sites/"+site.ID+"/upload", []byte("not a zip"), "application/zip"); resp.StatusCode != 400 {
		t.Fatalf("bad zip: %d", resp.StatusCode)
	}
	if rec := r.get(host, "/"); rec.Body.String() != "home" {
		t.Fatal("a rejected upload changed the site")
	}

	// Access follows the workspace: outsiders see nothing, viewers only read.
	other := r.e.user("other@x.io", domain.RoleUser)
	other.mustStatus(404, "GET", "/api/v1/sites/"+site.ID, nil)
	var ws wsList
	json.Unmarshal(c.mustStatus(200, "GET", "/api/v1/workspaces", nil), &ws)
	c.mustStatus(200, "PUT", "/api/v1/workspaces/"+ws.Workspaces[0].ID+"/members", map[string]string{"email": "other@x.io", "role": "viewer"})
	other.mustStatus(200, "GET", "/api/v1/sites/"+site.ID, nil)
	if resp, _ := other.raw("POST", "/api/v1/sites/"+site.ID+"/upload", up, "application/zip"); resp.StatusCode != 403 {
		t.Fatalf("viewer upload: %d", resp.StatusCode)
	}

	// Suspension by an administrator stops serving.
	admin := r.e.user("root@x.io", domain.RoleAdmin)
	admin.mustStatus(204, "PATCH", "/api/v1/admin/sites/"+site.ID, map[string]bool{"disabled": true})
	if rec := r.get(host, "/"); rec.Code != 503 {
		t.Fatalf("suspended: %d", rec.Code)
	}
	c.mustStatus(403, "PATCH", "/api/v1/admin/sites/"+site.ID, map[string]bool{"disabled": false})
	admin.mustStatus(204, "PATCH", "/api/v1/admin/sites/"+site.ID, map[string]bool{"disabled": false})

	c.mustStatus(204, "DELETE", "/api/v1/sites/"+site.ID, nil)
	if rec := r.get(host, "/"); rec.Code != 404 {
		t.Fatalf("deleted site still served: %d", rec.Code)
	}
}

func TestBotSitePageAndEditableDraft(t *testing.T) {
	r := newSiteRig(t)
	c := r.owner
	botID := c.createBot("Beacon")

	var detail struct {
		Site struct {
			ID        string  `json:"id"`
			URL       string  `json:"url"`
			Mode      string  `json:"mode"`
			PageTitle string  `json:"page_title"`
			BotID     *string `json:"bot_id"`
		} `json:"site"`
	}
	json.Unmarshal(c.mustStatus(201, "POST", "/api/v1/bots/"+botID+"/site", map[string]string{"slug": "beacon-page"}), &detail)
	if detail.Site.BotID == nil || *detail.Site.BotID != botID || detail.Site.Mode != "page" || detail.Site.PageTitle != "Beacon" {
		t.Fatalf("bot site = %+v", detail.Site)
	}
	c.mustStatus(400, "POST", "/api/v1/bots/"+botID+"/site", map[string]string{"slug": "another-page"})

	// The app's page lists where it answers: verified custom domains, the
	// default address, then pending ones.
	c.mustStatus(201, "POST", "/api/v1/sites/"+detail.Site.ID+"/domains", map[string]string{"domain": "beacon.example.net"})
	var web struct {
		Sites []struct {
			SiteID    string `json:"site_id"`
			Addresses []struct {
				Host     string
				Verified bool
				Default  bool
			}
		}
	}
	json.Unmarshal(c.mustStatus(200, "GET", "/api/v1/bots/"+botID+"/web-addresses", nil), &web)
	if len(web.Sites) != 1 || web.Sites[0].SiteID != detail.Site.ID || len(web.Sites[0].Addresses) != 2 ||
		!strings.HasPrefix(web.Sites[0].Addresses[0].Host, "beacon-page.sites.test") || !web.Sites[0].Addresses[0].Default ||
		web.Sites[0].Addresses[1].Host != "beacon.example.net" || web.Sites[0].Addresses[1].Verified {
		t.Fatalf("web addresses = %+v", web.Sites)
	}
	bare := c.createBot("Quiet")
	json.Unmarshal(c.mustStatus(200, "GET", "/api/v1/bots/"+bare+"/web-addresses", nil), &web)
	if len(web.Sites) != 0 {
		t.Fatalf("bot without a site = %+v", web.Sites)
	}

	patch := map[string]any{
		"page_title": "Beacon community", "page_description": "Commands, status, and community links.",
		"page_theme": "daylight", "page_accent": "#3366cc", "page_html": "<h2>Join us</h2>",
		"page_css": ".author-content{max-width:40rem}", "widgets_public": true,
	}
	c.mustStatus(200, "PATCH", "/api/v1/sites/"+detail.Site.ID, patch)
	rec := r.get("beacon-page.sites.test", "/")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Beacon community") || !strings.Contains(rec.Body.String(), "Join us") {
		t.Fatalf("public page: %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "owner@x.io") || strings.Contains(rec.Body.String(), "Commands, status, and community links.</p></header><section class=\"author-content\"></section>") {
		t.Fatal("public page leaked private identity or omitted configured content")
	}
	if rec := r.get("beacon-page.sites.test", "/private"); rec.Code != 404 {
		t.Fatalf("generated page unknown path = %d", rec.Code)
	}
	// The page layout round-trips, renders, and rejects invalid documents.
	layout := map[string]any{"page_layout": map[string]any{"palette": "aurora", "font": "serif", "groups": "stacked",
		"links":   []map[string]string{{"label": "Invite", "url": "https://discord.com/oauth2/authorize?client_id=1"}},
		"widgets": map[string]any{"gateway": map[string]any{"hidden": true}}}}
	var saved struct {
		Site struct {
			PageLayout map[string]any `json:"page_layout"`
		}
	}
	json.Unmarshal(c.mustStatus(200, "PATCH", "/api/v1/sites/"+detail.Site.ID, layout), &saved)
	if saved.Site.PageLayout["palette"] != "aurora" || saved.Site.PageLayout["groups"] != "stacked" {
		t.Fatalf("saved layout = %+v", saved.Site.PageLayout)
	}
	rec = r.get("beacon-page.sites.test", "/")
	if body := rec.Body.String(); !strings.Contains(body, `data-palette="aurora"`) || !strings.Contains(body, `data-font="serif"`) ||
		!strings.Contains(body, `>Invite</a>`) || !strings.Contains(body, "<h2>Join us</h2>") {
		t.Fatalf("layout not rendered: %s", body)
	}
	for name, bad := range map[string]any{
		"unknown field": map[string]any{"glitter": true},
		"bad palette":   map[string]any{"palette": "neon"},
		"script link":   map[string]any{"links": []map[string]string{{"label": "x", "url": "javascript:alert(1)"}}},
		"wide widget":   map[string]any{"widgets": map[string]any{"gateway": map[string]any{"span": 4}}},
	} {
		if resp, body := c.raw("PATCH", "/api/v1/sites/"+detail.Site.ID, mustJSON(t, map[string]any{"page_layout": bad}), "application/json"); resp.StatusCode != 400 {
			t.Fatalf("%s: %d %s", name, resp.StatusCode, body)
		}
	}
	if rec := r.get("beacon-page.sites.test", "/_rivet/widgets.json"); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"widgets":`) {
		t.Fatalf("widget feed: %d %s", rec.Code, rec.Body.String())
	}
	if rec := r.get("beacon-page.sites.test", "/_rivet/fonts/fraunces.woff2"); rec.Code != 200 || rec.Header().Get("Content-Type") != "font/woff2" {
		t.Fatalf("page font: %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}

	// Site files are a private draft until explicitly published and selected.
	var list struct{ Entries []entryDTO }
	json.Unmarshal(c.mustStatus(200, "GET", "/api/v1/sites/"+detail.Site.ID+"/files?path=.", nil), &list)
	if len(list.Entries) == 0 {
		t.Fatal("new site draft was not seeded")
	}
	resp, body := c.raw("PUT", "/api/v1/sites/"+detail.Site.ID+"/files/content?path=index.html", []byte("<!doctype html><title>Hand made</title><h1>Custom site</h1>"), "text/html")
	if resp.StatusCode != 204 {
		t.Fatalf("write draft: %d %s", resp.StatusCode, body)
	}
	// The whole draft downloads as a zip, its files at the top level.
	resp, body = c.raw("GET", "/api/v1/sites/"+detail.Site.ID+"/files/zip?path=.", nil, "")
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "application/zip" {
		t.Fatalf("draft zip: %d %s", resp.StatusCode, body)
	}
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	if !slices.Contains(names, "index.html") || slices.ContainsFunc(names, func(n string) bool { return strings.HasPrefix(n, "./") }) {
		t.Fatalf("draft zip entries %v", names)
	}
	c.mustStatus(201, "POST", "/api/v1/sites/"+detail.Site.ID+"/files/publish", nil)
	c.mustStatus(200, "PATCH", "/api/v1/sites/"+detail.Site.ID, map[string]string{"mode": "files"})
	rec = r.get("beacon-page.sites.test", "/")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Custom site") {
		t.Fatalf("custom file site: %d %s", rec.Code, rec.Body.String())
	}
}

func TestSiteCustomDomains(t *testing.T) {
	r := newSiteRig(t)
	c := r.owner
	var site struct{ ID string }
	json.Unmarshal(c.mustStatus(201, "POST", "/api/v1/sites", map[string]string{"name": "Blog", "slug": "blog"}), &site)
	c.raw("POST", "/api/v1/sites/"+site.ID+"/upload", zipOf(t, map[string]string{"index.html": "blog"}), "application/zip")
	base := "/api/v1/sites/" + site.ID + "/domains"

	for _, bad := range []string{"panel.example.com", "x.panel.example.com", "blog.sites.test", "localhost", "1.2.3.4", "https://a.com/", "nodot", "a..com", "-a.com"} {
		c.mustStatus(400, "POST", base, map[string]string{"domain": bad})
	}
	var d struct {
		Domain   string
		Verified bool
		TXTZone  string  `json:"txt_zone"`
		TXTName  string  `json:"txt_name"`
		TXTValue string  `json:"txt_value"`
		Error    *string `json:"last_error"`
		RecType  string  `json:"record_type"`
		RecValue string  `json:"record_target"`
	}
	json.Unmarshal(c.mustStatus(201, "POST", base, map[string]string{"domain": " WWW.Example.COM. "}), &d)
	if d.Domain != "www.example.com" || d.Verified || d.TXTZone != "example.com" || d.TXTName != "_rivetpanel-verify.example.com" || !strings.HasPrefix(d.TXTValue, "rivetpanel-verify=") ||
		d.RecType != "CNAME" || d.RecValue != "blog.sites.test" {
		t.Fatalf("domain = %+v", d)
	}
	// Not served, and no certificate, before verification.
	if rec := r.get("www.example.com", "/"); rec.Code != 404 {
		t.Fatalf("unverified domain served: %d", rec.Code)
	}
	if r.svc.TLSAllowed("www.example.com") {
		t.Fatal("certificate allowed for an unverified domain")
	}
	json.Unmarshal(c.mustStatus(200, "POST", base+"/www.example.com/verify", nil), &d)
	if d.Verified || d.Error == nil || !strings.Contains(*d.Error, "No TXT record") {
		t.Fatalf("verify without record = %+v", d)
	}
	r.dns.set(d.TXTName, "unrelated", d.TXTValue)
	json.Unmarshal(c.mustStatus(200, "POST", base+"/www.example.com/verify", nil), &d)
	if !d.Verified {
		t.Fatalf("verify = %+v", d)
	}
	if rec := r.get("www.example.com:443", "/"); rec.Code != 200 || rec.Body.String() != "blog" {
		t.Fatalf("verified domain: %d %q", rec.Code, rec.Body.String())
	}
	if !r.svc.TLSAllowed("www.example.com") || !r.svc.TLSAllowed("blog.sites.test") || r.svc.TLSAllowed("evil.test") {
		t.Fatal("TLS permission wrong")
	}
	// The TLS permission endpoint answers only loopback peers.
	req := httptest.NewRequest("GET", sitehost.TLSAskPath+"?domain=www.example.com", nil)
	req.RemoteAddr = "127.0.0.1:5000"
	rec := httptest.NewRecorder()
	r.host.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("tls ask: %d", rec.Code)
	}
	req.RemoteAddr = "203.0.113.9:5000"
	rec = httptest.NewRecorder()
	r.host.ServeHTTP(rec, req)
	if rec.Code != 404 {
		t.Fatalf("tls ask from outside: %d", rec.Code)
	}

	// Traefik's HTTP provider gets a router per verified custom domain; only
	// loopback and trusted proxies may read it.
	req = httptest.NewRequest("GET", sitehost.TraefikPath+"?web=web&middleware=to-https@file", nil)
	req.RemoteAddr = "127.0.0.1:5000"
	rec = httptest.NewRecorder()
	r.host.ServeHTTP(rec, req)
	var cfg struct {
		HTTP struct {
			Routers map[string]struct {
				EntryPoints []string `json:"entryPoints"`
				Rule        string
				Service     string
				Middlewares []string
				TLS         *struct{} `json:"tls"`
			}
		}
	}
	json.Unmarshal(rec.Body.Bytes(), &cfg)
	sec, web := cfg.HTTP.Routers["rivetpanel-www-example-com"], cfg.HTTP.Routers["rivetpanel-www-example-com-web"]
	if rec.Code != 200 || len(cfg.HTTP.Routers) != 2 || sec.Rule != "Host(`www.example.com`)" || sec.Service != "sites@file" || sec.TLS == nil ||
		sec.EntryPoints[0] != "websecure" || web.EntryPoints[0] != "web" || len(web.Middlewares) != 1 || web.TLS != nil {
		t.Fatalf("traefik config %d: %s", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest("GET", sitehost.TraefikPath+"?service=x`)||Host(`evil", nil)
	req.RemoteAddr = "127.0.0.1:5000"
	rec = httptest.NewRecorder()
	r.host.ServeHTTP(rec, req)
	if rec.Code != 400 {
		t.Fatalf("injected parameter: %d", rec.Code)
	}
	req = httptest.NewRequest("GET", sitehost.TraefikPath, nil)
	req.RemoteAddr = "203.0.113.9:5000"
	rec = httptest.NewRecorder()
	r.host.ServeHTTP(rec, req)
	if rec.Code != 404 {
		t.Fatalf("traefik config from outside: %d", rec.Code)
	}

	// Another site cannot take a verified domain.
	var other struct{ ID string }
	json.Unmarshal(c.mustStatus(201, "POST", "/api/v1/sites", map[string]string{"name": "Other"}), &other)
	c.mustStatus(400, "POST", "/api/v1/sites/"+other.ID+"/domains", map[string]string{"domain": "www.example.com"})
	// The workspace record on example.com already covers every subdomain of
	// it for every site of the workspace: no further TXT record is needed.
	var shop struct {
		Verified bool
		TXTName  string `json:"txt_name"`
		TXTValue string `json:"txt_value"`
	}
	json.Unmarshal(c.mustStatus(201, "POST", "/api/v1/sites/"+other.ID+"/domains", map[string]string{"domain": "shop.eu.example.com"}), &shop)
	if !shop.Verified || shop.TXTName != d.TXTName || shop.TXTValue != d.TXTValue {
		t.Fatalf("subdomain under a verified zone = %+v", shop)
	}
	if rec := r.get("shop.eu.example.com", "/"); rec.Code == 404 {
		t.Fatal("subdomain verified through its zone is not served")
	}
	// A per-domain record from before workspace tokens still verifies.
	var legacy struct {
		Verified bool
		Error    *string `json:"last_error"`
	}
	json.Unmarshal(c.mustStatus(201, "POST", "/api/v1/sites/"+other.ID+"/domains", map[string]string{"domain": "old.test-legacy.org"}), &legacy)
	if legacy.Verified {
		t.Fatalf("verified without any record: %+v", legacy)
	}
	var tok string
	r.e.db.QueryRowContext(context.Background(), `SELECT token FROM site_domains WHERE domain = 'old.test-legacy.org'`).Scan(&tok)
	r.dns.set("_rivetpanel-verify.old.test-legacy.org", "rivetpanel-verify="+tok)
	json.Unmarshal(c.mustStatus(200, "POST", "/api/v1/sites/"+other.ID+"/domains/old.test-legacy.org/verify", nil), &legacy)
	if !legacy.Verified {
		t.Fatalf("legacy per-domain record = %+v", legacy)
	}

	c.mustStatus(204, "DELETE", base+"/www.example.com", nil)
	if rec := r.get("www.example.com", "/"); rec.Code != 404 {
		t.Fatalf("removed domain still served: %d", rec.Code)
	}
	// The per-account site limit applies (3 in this rig).
	c.mustStatus(201, "POST", "/api/v1/sites", map[string]string{"name": "Third"})
	c.mustStatus(400, "POST", "/api/v1/sites", map[string]string{"name": "Fourth"})
}

func TestSiteAddressChange(t *testing.T) {
	r := newSiteRig(t)
	c := r.owner
	var a, b struct{ ID, Slug, URL string }
	json.Unmarshal(c.mustStatus(201, "POST", "/api/v1/sites", map[string]string{"name": "Bluntly", "slug": "page"}), &a)
	json.Unmarshal(c.mustStatus(201, "POST", "/api/v1/sites", map[string]string{"name": "Other", "slug": "other"}), &b)
	c.raw("POST", "/api/v1/sites/"+a.ID+"/upload", zipOf(t, map[string]string{"index.html": "bluntly"}), "application/zip")

	// Taken, reserved and malformed addresses are refused and change nothing.
	for _, bad := range []string{"other", "admin", "Bad_Slug", "ab", "a--b"} {
		c.mustStatus(400, "PATCH", "/api/v1/sites/"+a.ID, map[string]string{"slug": bad})
	}
	if rec := r.get("page.sites.test", "/"); rec.Code != 200 || rec.Body.String() != "bluntly" {
		t.Fatalf("refused change moved the site: %d", rec.Code)
	}
	// A viewer cannot move a site.
	viewer := r.e.user("viewer@x.io", domain.RoleUser)
	var ws wsList
	json.Unmarshal(c.mustStatus(200, "GET", "/api/v1/workspaces", nil), &ws)
	c.mustStatus(200, "PUT", "/api/v1/workspaces/"+ws.Workspaces[0].ID+"/members", map[string]string{"email": "viewer@x.io", "role": "viewer"})
	viewer.mustStatus(403, "PATCH", "/api/v1/sites/"+a.ID, map[string]string{"slug": "bluntly"})

	var detail struct {
		Site struct{ Slug, URL string } `json:"site"`
	}
	json.Unmarshal(c.mustStatus(200, "PATCH", "/api/v1/sites/"+a.ID, map[string]string{"slug": " Bluntly "}), &detail)
	if detail.Site.Slug != "bluntly" || detail.Site.URL != "http://bluntly.sites.test:8081" {
		t.Fatalf("after change = %+v", detail.Site)
	}
	if rec := r.get("bluntly.sites.test", "/"); rec.Code != 200 || rec.Body.String() != "bluntly" {
		t.Fatalf("new address: %d %q", rec.Code, rec.Body.String())
	}
	if rec := r.get("page.sites.test", "/"); rec.Code != 404 {
		t.Fatalf("old address still served: %d", rec.Code)
	}
	// The freed address can be taken by another site.
	c.mustStatus(200, "PATCH", "/api/v1/sites/"+b.ID, map[string]string{"slug": "page"})
	if rec := r.get("page.sites.test", "/"); rec.Code != 503 {
		t.Fatalf("freed address: %d", rec.Code)
	}
}

func TestSiteBaseDomains(t *testing.T) {
	r := newSiteRig(t)
	c := r.owner
	admin := r.e.user("root@x.io", domain.RoleAdmin)
	const api = "/api/v1/admin/site-base-domains"
	type baseDTO struct {
		ID, Domain string
		Enabled    bool
		Primary    bool
		FromConfig bool `json:"from_config"`
		Serving    bool
		Sites      int
		TXTName    string  `json:"txt_name"`
		TXTValue   string  `json:"txt_value"`
		Error      *string `json:"last_error"`
		RecType    string  `json:"record_type"`
	}
	var list struct{ Domains []baseDTO }
	json.Unmarshal(admin.mustStatus(200, "GET", api, nil), &list)
	if len(list.Domains) != 1 || list.Domains[0].Domain != "sites.test" || !list.Domains[0].Primary || !list.Domains[0].FromConfig || !list.Domains[0].Serving {
		t.Fatalf("configured domain = %+v", list.Domains)
	}
	c.mustStatus(403, "GET", api, nil)
	c.mustStatus(403, "POST", api, map[string]string{"domain": "pages.test"})

	var blog struct{ ID string }
	json.Unmarshal(c.mustStatus(201, "POST", "/api/v1/sites", map[string]string{"name": "Blog", "slug": "blog"}), &blog)
	c.raw("POST", "/api/v1/sites/"+blog.ID+"/upload", zipOf(t, map[string]string{"index.html": "first"}), "application/zip")
	json.Unmarshal(c.mustStatus(201, "POST", "/api/v1/sites/"+blog.ID+"/domains", map[string]string{"domain": "www.custom.dev"}), &struct{}{})
	r.dns.set("_rivetpanel-verify.www.custom.dev", "")

	// Overlapping, panel and malformed domains are refused.
	for _, bad := range []string{"sites.test", "a.sites.test", "example.com", "x.panel.example.com", "localhost", "nodot"} {
		admin.mustStatus(400, "POST", api, map[string]string{"domain": bad})
	}
	var pages baseDTO
	json.Unmarshal(admin.mustStatus(201, "POST", api, map[string]string{"domain": "Pages.Test", "label": "Pages"}), &pages)
	if pages.Domain != "pages.test" || pages.Serving || pages.TXTName != "_rivetpanel-domain.pages.test" || !strings.HasPrefix(pages.TXTValue, "rivetpanel-domain=") || pages.RecType != "A" {
		t.Fatalf("added = %+v", pages)
	}
	// Unverified: no sites can be placed there, nothing is served.
	c.mustStatus(400, "POST", "/api/v1/sites", map[string]string{"name": "Blog", "slug": "blog", "domain_id": pages.ID})
	admin.mustStatus(400, "PATCH", api+"/pages.test", map[string]bool{"primary": true})
	json.Unmarshal(admin.mustStatus(200, "POST", api+"/pages.test/verify", nil), &pages)
	if pages.Serving || pages.Error == nil {
		t.Fatalf("verified without a record: %+v", pages)
	}
	r.dns.set(pages.TXTName, pages.TXTValue)
	json.Unmarshal(admin.mustStatus(200, "POST", api+"/pages.test/verify", nil), &pages)
	if !pages.Serving {
		t.Fatalf("verify = %+v", pages)
	}
	// Custom domains cannot be claimed under a sites domain.
	c.mustStatus(400, "POST", "/api/v1/sites/"+blog.ID+"/domains", map[string]string{"domain": "x.pages.test"})

	// The same slug can live under each domain as a different site.
	var info struct {
		Domains []struct{ ID, Domain string } `json:"domains"`
	}
	json.Unmarshal(c.mustStatus(200, "GET", "/api/v1/sites-info", nil), &info)
	if len(info.Domains) != 2 || info.Domains[0].Domain != "sites.test" {
		t.Fatalf("sites-info domains = %+v", info.Domains)
	}
	var other struct{ ID, URL string }
	json.Unmarshal(c.mustStatus(201, "POST", "/api/v1/sites", map[string]string{"name": "Blog 2", "slug": "blog", "domain_id": "pages.test"}), &other)
	if other.URL != "http://blog.pages.test:8081" {
		t.Fatalf("second domain URL = %s", other.URL)
	}
	c.raw("POST", "/api/v1/sites/"+other.ID+"/upload", zipOf(t, map[string]string{"index.html": "second"}), "application/zip")
	if a, b := r.get("blog.sites.test", "/"), r.get("blog.pages.test", "/"); a.Body.String() != "first" || b.Body.String() != "second" {
		t.Fatalf("per-domain slugs: %q %q", a.Body.String(), b.Body.String())
	}
	if rec := r.get("x.blog.pages.test", "/"); rec.Code != 404 {
		t.Fatalf("nested host served: %d", rec.Code)
	}
	// Moving the first site onto the taken address is refused.
	c.mustStatus(400, "PATCH", "/api/v1/sites/"+blog.ID, map[string]string{"domain_id": pages.ID})
	c.mustStatus(200, "PATCH", "/api/v1/sites/"+blog.ID, map[string]string{"domain_id": pages.ID, "slug": "blog-one"})
	if rec := r.get("blog-one.pages.test", "/"); rec.Body.String() != "first" {
		t.Fatalf("moved site: %d %q", rec.Code, rec.Body.String())
	}

	// The primary domain cannot be turned off or removed; another can take over.
	admin.mustStatus(400, "PATCH", api+"/sites.test", map[string]bool{"enabled": false})
	admin.mustStatus(400, "DELETE", api+"/sites.test", nil)
	admin.mustStatus(400, "PATCH", api+"/sites.test", map[string]bool{"primary": false})
	json.Unmarshal(admin.mustStatus(200, "PATCH", api+"/pages.test", map[string]bool{"primary": true}), &pages)
	if !pages.Primary {
		t.Fatal("primary not changed")
	}
	var fresh struct{ URL string }
	json.Unmarshal(c.mustStatus(201, "POST", "/api/v1/sites", map[string]string{"name": "Fresh"}), &fresh)
	if fresh.URL != "http://fresh.pages.test:8081" {
		t.Fatalf("new site not on the new primary: %s", fresh.URL)
	}
	// Turning a domain off stops serving its sites; the sites remain.
	admin.mustStatus(400, "PATCH", api+"/pages.test", map[string]bool{"primary": false})
	admin.mustStatus(200, "PATCH", api+"/sites.test", map[string]bool{"primary": true})
	admin.mustStatus(200, "PATCH", api+"/pages.test", map[string]bool{"enabled": false})
	if rec := r.get("blog.pages.test", "/"); rec.Code != 404 {
		t.Fatalf("disabled domain still served: %d", rec.Code)
	}
	c.mustStatus(200, "GET", "/api/v1/sites/"+other.ID, nil)
	// A domain with sites cannot be removed; moving them is all or nothing.
	admin.mustStatus(400, "DELETE", api+"/pages.test", nil)
	admin.mustStatus(400, "POST", api+"/pages.test/move-sites", map[string]string{"to": "pages.test"})
	var clash struct{ ID string }
	json.Unmarshal(admin.mustStatus(201, "POST", "/api/v1/sites", map[string]string{"name": "Clash", "slug": "fresh"}), &clash)
	admin.mustStatus(400, "POST", api+"/pages.test/move-sites", map[string]string{"to": "sites.test"})
	if rec := r.get("fresh.sites.test", "/"); rec.Code != 503 {
		t.Fatalf("a refused move changed addresses: %d", rec.Code)
	}
	admin.mustStatus(204, "DELETE", "/api/v1/sites/"+clash.ID, nil)
	var moved struct{ Moved int }
	json.Unmarshal(admin.mustStatus(200, "POST", api+"/pages.test/move-sites", map[string]string{"to": "sites.test"}), &moved)
	if moved.Moved != 3 {
		t.Fatalf("moved = %d", moved.Moved)
	}
	if rec := r.get("blog-one.sites.test", "/"); rec.Body.String() != "first" {
		t.Fatalf("after move: %d %q", rec.Code, rec.Body.String())
	}
	admin.mustStatus(204, "DELETE", api+"/pages.test", nil)
	json.Unmarshal(admin.mustStatus(200, "GET", api, nil), &list)
	if len(list.Domains) != 1 {
		t.Fatalf("after delete = %+v", list.Domains)
	}
}

func TestSiteTemplates(t *testing.T) {
	r := newSiteRig(t)
	r.svc.PanelURL = "https://panel.example.com"
	c := r.owner
	var list struct {
		Templates []struct {
			ID, Name, Description string
			Tags                  []string
			Pages                 []string
			Files                 int
			StatusWidget          bool   `json:"status_widget"`
			PreviewURL            string `json:"preview_url"`
		}
	}
	json.Unmarshal(c.mustStatus(200, "GET", "/api/v1/site-templates", nil), &list)
	ids := map[string]bool{}
	for _, tp := range list.Templates {
		ids[tp.ID] = true
		if tp.PreviewURL != "/api/v1/site-templates/"+tp.ID+"/preview" || tp.Files == 0 || len(tp.Pages) == 0 {
			t.Fatalf("template %+v", tp)
		}
		if tp.ID == "game-community" && !tp.StatusWidget {
			t.Fatal("game community template should declare its status widget")
		}
	}
	for _, id := range []string{"landing", "docs", "portfolio", "coming-soon", "game-community"} {
		if !ids[id] {
			t.Fatalf("template %s not listed: %v", id, ids)
		}
	}

	// The preview is a sandboxed, self-contained document.
	resp, body := c.do("GET", "/api/v1/site-templates/docs/preview?page=docs/getting-started.html", nil)
	if resp.StatusCode != 200 || !strings.Contains(resp.Header.Get("Content-Security-Policy"), "sandbox") ||
		resp.Header.Get("X-Frame-Options") != "SAMEORIGIN" || !strings.Contains(string(body), "<style>") {
		t.Fatalf("preview: %d %v %.200s", resp.StatusCode, resp.Header, body)
	}
	c.mustStatus(404, "GET", "/api/v1/site-templates/nope/preview", nil)
	c.mustStatus(404, "GET", "/api/v1/site-templates/docs/preview?page=../../etc/passwd", nil)

	// Creating from a template publishes its files as the first release.
	var site struct {
		ID, Slug       string
		CurrentRelease *string `json:"current_release"`
	}
	json.Unmarshal(c.mustStatus(201, "POST", "/api/v1/sites", map[string]string{"name": "Block Party", "template_id": "game-community"}), &site)
	if site.CurrentRelease == nil {
		t.Fatalf("no release: %+v", site)
	}
	host := site.Slug + ".sites.test:8081"
	rec := r.get(host, "/")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "<title>Block Party</title>") ||
		!strings.Contains(rec.Body.String(), `data-status-api="https://panel.example.com/api/v1/status"`) {
		t.Fatalf("home: %d %.300s", rec.Code, rec.Body.String())
	}
	for _, p := range []string{"/style.css", "/status.js", "/rules.html"} {
		if rec := r.get(host, p); rec.Code != 200 {
			t.Fatalf("%s: %d", p, rec.Code)
		}
	}
	var detail struct {
		Releases []struct {
			SourceLabel *string `json:"source_label"`
		}
	}
	json.Unmarshal(c.mustStatus(200, "GET", "/api/v1/sites/"+site.ID, nil), &detail)
	if len(detail.Releases) != 1 || detail.Releases[0].SourceLabel == nil || *detail.Releases[0].SourceLabel != "Template: Game server community" {
		t.Fatalf("releases: %+v", detail.Releases)
	}

	// An unknown template creates nothing.
	c.mustStatus(400, "POST", "/api/v1/sites", map[string]string{"name": "Ghost", "template_id": "nope"})
	var sites struct{ Sites []struct{ ID string } }
	json.Unmarshal(c.mustStatus(200, "GET", "/api/v1/sites", nil), &sites)
	if len(sites.Sites) != 1 {
		t.Fatalf("sites after a bad template: %+v", sites)
	}

	// Without sites.create the template cannot be used either.
	admin := r.e.user("admin@x.io", domain.RoleAdmin)
	rid := admin.createRole("Console only", domain.PermBotsConsole)
	viewer := r.e.user("viewer@x.io", domain.RoleUser)
	admin.mustStatus(204, "PATCH", "/api/v1/users/"+r.e.userID("viewer@x.io"), map[string]any{"role": rid})
	viewer.mustStatus(403, "POST", "/api/v1/sites", map[string]string{"name": "Nope", "template_id": "landing"})
}

func TestUserDomains(t *testing.T) {
	r := newSiteRig(t)
	c := r.owner
	type udDTO struct {
		ID         string
		Domain     string
		Verified   bool
		Error      *string `json:"last_error"`
		TXTName    string  `json:"txt_name"`
		TXTValue   string  `json:"txt_value"`
		ExampleURL string  `json:"example_url"`
		Uses       int
	}
	for _, bad := range []string{"panel.example.com", "x.sites.test", "localhost", "nodot"} {
		c.mustStatus(400, "POST", "/api/v1/me/domains", map[string]string{"domain": bad})
	}
	var ud udDTO
	json.Unmarshal(c.mustStatus(201, "POST", "/api/v1/me/domains", map[string]string{"domain": "XenYC.ge"}), &ud)
	if ud.Domain != "xenyc.ge" || ud.Verified || ud.TXTName != "_rivetpanel-verify.xenyc.ge" || !strings.HasPrefix(ud.TXTValue, "rivetpanel-verify=") {
		t.Fatalf("added = %+v", ud)
	}
	c.mustStatus(400, "POST", "/api/v1/me/domains", map[string]string{"domain": "xenyc.ge"})

	// An unverified domain cannot take sites.
	c.mustStatus(400, "POST", "/api/v1/sites", map[string]string{"name": "Maps", "user_domain_id": ud.ID})
	json.Unmarshal(c.mustStatus(200, "POST", "/api/v1/me/domains/"+ud.ID+"/verify", nil), &ud)
	if ud.Verified || ud.Error == nil {
		t.Fatalf("verified without a record: %+v", ud)
	}
	// A stale or mistyped value is named in the message.
	r.dns.set(ud.TXTName, "rivetpanel-verify=443dd331")
	json.Unmarshal(c.mustStatus(200, "POST", "/api/v1/me/domains/"+ud.ID+"/verify", nil), &ud)
	if ud.Verified || ud.Error == nil || !strings.Contains(*ud.Error, "443dd331") || !strings.Contains(*ud.Error, ud.TXTValue) {
		t.Fatalf("mismatch = %+v", ud)
	}
	r.dns.set(ud.TXTName, ud.TXTValue)
	json.Unmarshal(c.mustStatus(200, "POST", "/api/v1/me/domains/"+ud.ID+"/verify", nil), &ud)
	if !ud.Verified || ud.Error != nil {
		t.Fatalf("verify = %+v", ud)
	}
	// A name below a verified domain is verified on add.
	var sub udDTO
	json.Unmarshal(c.mustStatus(201, "POST", "/api/v1/me/domains", map[string]string{"domain": "eu.xenyc.ge"}), &sub)
	if !sub.Verified {
		t.Fatalf("subdomain = %+v", sub)
	}
	c.mustStatus(204, "DELETE", "/api/v1/me/domains/"+sub.ID, nil)

	// The domain is offered when creating a site, and the new site answers
	// at <slug>.xenyc.ge straight away.
	var info struct {
		Mine []struct{ ID, Domain string } `json:"my_domains"`
	}
	json.Unmarshal(c.mustStatus(200, "GET", "/api/v1/sites-info", nil), &info)
	if len(info.Mine) != 1 || info.Mine[0].ID != ud.ID {
		t.Fatalf("sites-info my_domains = %+v", info.Mine)
	}
	var site struct{ ID, Slug string }
	json.Unmarshal(c.mustStatus(201, "POST", "/api/v1/sites", map[string]string{"name": "Maps", "slug": "maps", "user_domain_id": ud.ID}), &site)
	var detail struct {
		Domains []struct {
			Domain   string
			Verified bool
			Via      bool `json:"via_user_domain"`
		}
	}
	json.Unmarshal(c.mustStatus(200, "GET", "/api/v1/sites/"+site.ID, nil), &detail)
	if len(detail.Domains) != 1 || detail.Domains[0].Domain != "maps.xenyc.ge" || !detail.Domains[0].Verified || !detail.Domains[0].Via {
		t.Fatalf("site domains = %+v", detail.Domains)
	}
	c.raw("POST", "/api/v1/sites/"+site.ID+"/upload", zipOf(t, map[string]string{"index.html": "maps"}), "application/zip")
	if rec := r.get("maps.xenyc.ge", "/"); rec.Code != 200 || rec.Body.String() != "maps" {
		t.Fatalf("maps.xenyc.ge: %d %q", rec.Code, rec.Body.String())
	}
	// Adding any other subdomain by hand needs no record either.
	var dd struct{ Verified bool }
	json.Unmarshal(c.mustStatus(201, "POST", "/api/v1/sites/"+site.ID+"/domains", map[string]string{"domain": "www.maps.xenyc.ge"}), &dd)
	if !dd.Verified {
		t.Fatal("custom domain under a user domain was not verified on add")
	}
	// A taken address leaves no half-made site behind.
	c.mustStatus(201, "POST", "/api/v1/sites/"+site.ID+"/domains", map[string]string{"domain": "dup.xenyc.ge"})
	var before struct{ Sites []struct{ ID string } }
	json.Unmarshal(c.mustStatus(200, "GET", "/api/v1/sites", nil), &before)
	if b := c.mustStatus(400, "POST", "/api/v1/sites", map[string]string{"name": "Dup", "slug": "dup", "user_domain_id": ud.ID}); !strings.Contains(string(b), "dup.xenyc.ge is already") {
		t.Fatalf("taken address: %s", b)
	}
	var after struct{ Sites []struct{ ID string } }
	json.Unmarshal(c.mustStatus(200, "GET", "/api/v1/sites", nil), &after)
	if len(after.Sites) != len(before.Sites) {
		t.Fatalf("sites %d -> %d", len(before.Sites), len(after.Sites))
	}

	// Another user can neither see nor use the domain, and the record holds
	// the owner's token, not theirs.
	other := r.e.user("other@x.io", domain.RoleUser)
	other.mustStatus(404, "POST", "/api/v1/me/domains/"+ud.ID+"/verify", nil)
	other.mustStatus(404, "DELETE", "/api/v1/me/domains/"+ud.ID, nil)
	other.mustStatus(400, "POST", "/api/v1/sites", map[string]string{"name": "Steal", "user_domain_id": ud.ID})
	var theirs udDTO
	json.Unmarshal(other.mustStatus(201, "POST", "/api/v1/me/domains", map[string]string{"domain": "xenyc.ge"}), &theirs)
	if theirs.Verified || theirs.TXTValue == ud.TXTValue {
		t.Fatalf("other user's domain = %+v", theirs)
	}

	// One default domain, preselected for new sites.
	var def struct{ Default bool }
	json.Unmarshal(c.mustStatus(200, "PATCH", "/api/v1/me/domains/"+ud.ID, map[string]bool{"default": true}), &def)
	if !def.Default {
		t.Fatal("default not set")
	}
	var info2 struct {
		Mine []struct{ Default bool } `json:"my_domains"`
	}
	json.Unmarshal(c.mustStatus(200, "GET", "/api/v1/sites-info", nil), &info2)
	if len(info2.Mine) != 1 || !info2.Mine[0].Default {
		t.Fatalf("sites-info default = %+v", info2.Mine)
	}
	other.mustStatus(404, "PATCH", "/api/v1/me/domains/"+ud.ID, map[string]bool{"default": true})
	other.mustStatus(400, "PATCH", "/api/v1/me/domains/"+theirs.ID, map[string]bool{"default": true}) // not verified
	c.mustStatus(404, "PATCH", "/api/v1/me/domains/"+theirs.ID, map[string]bool{"default": true})

	var list struct {
		Domains []struct {
			udDTO
			Addresses []struct {
				Domain   string
				SiteName string `json:"site_name"`
			}
		}
	}
	json.Unmarshal(c.mustStatus(200, "GET", "/api/v1/me/domains", nil), &list)
	if len(list.Domains) == 1 && (len(list.Domains[0].Addresses) != 3 || list.Domains[0].Addresses[0].SiteName != "Maps") {
		t.Fatalf("addresses = %+v", list.Domains[0].Addresses)
	}
	if len(list.Domains) != 1 || list.Domains[0].Uses != 3 {
		t.Fatalf("list = %+v", list.Domains)
	}
	// Removing it keeps the sites' domains attached.
	c.mustStatus(204, "DELETE", "/api/v1/me/domains/"+ud.ID, nil)
	json.Unmarshal(c.mustStatus(200, "GET", "/api/v1/sites/"+site.ID, nil), &detail)
	if len(detail.Domains) != 3 || !detail.Domains[0].Verified || detail.Domains[0].Via {
		t.Fatalf("after removal = %+v", detail.Domains)
	}
}

func TestContainerWebAddress(t *testing.T) {
	r := newSiteRig(t)
	cs := &service.ContainerService{Bots: r.e.bots, Store: r.e.db, Policy: service.ContainerPolicy{Registries: []string{"ghcr.io", "docker.io"}}}
	r.e.app = New(Deps{Log: slog.New(slog.NewTextHandler(io.Discard, nil)), DB: r.e.db, Auth: r.e.auth, Bots: r.e.bots, Catalog: r.e.bots.Catalog,
		SecureCookies: true, Nodes: r.e.db, MaxUpload: 2 << 20, Sites: r.svc, Containers: cs})
	c := r.owner
	var app struct{ ID, Generation string }
	var created struct {
		ID         string `json:"id"`
		Generation int64  `json:"generation"`
	}
	json.Unmarshal(c.mustStatus(201, "POST", "/api/v1/containers", map[string]any{"name": "stylized-maps", "image": "ghcr.io/xenycx/stylized-maps:latest",
		"ports": []map[string]any{{"container_port": 8080, "host_port": 20000}}}), &created)
	app.ID = created.ID
	base := "/api/v1/bots/" + app.ID + "/web-addresses"

	var web struct {
		Sites []struct {
			SiteID string `json:"site_id"`
		}
	}
	json.Unmarshal(c.mustStatus(200, "GET", base, nil), &web)
	if len(web.Sites) != 0 {
		t.Fatalf("new container has addresses: %+v", web.Sites)
	}
	c.mustStatus(400, "POST", base, map[string]any{"slug": "maps", "port": 0})

	// With one of the user's verified domains it answers there at once.
	var ud struct {
		ID       string
		TXTName  string `json:"txt_name"`
		TXTValue string `json:"txt_value"`
	}
	json.Unmarshal(c.mustStatus(201, "POST", "/api/v1/me/domains", map[string]string{"domain": "xenyc.ge"}), &ud)
	r.dns.set(ud.TXTName, ud.TXTValue)
	c.mustStatus(200, "POST", "/api/v1/me/domains/"+ud.ID+"/verify", nil)

	var st struct {
		ID   string `json:"id"`
		Slug string `json:"slug"`
		Mode string `json:"mode"`
	}
	json.Unmarshal(c.mustStatus(201, "POST", base, map[string]any{"slug": "maps", "port": 8080, "user_domain_id": ud.ID}), &st)
	if st.Slug != "maps" || st.Mode != "app" {
		t.Fatalf("site = %+v", st)
	}
	var addrs struct {
		Sites []struct {
			SiteID    string `json:"site_id"`
			Addresses []struct {
				Host     string
				Verified bool
			}
		}
	}
	json.Unmarshal(c.mustStatus(200, "GET", base, nil), &addrs)
	if len(addrs.Sites) != 1 || addrs.Sites[0].SiteID != st.ID || len(addrs.Sites[0].Addresses) != 2 ||
		addrs.Sites[0].Addresses[0].Host != "maps.xenyc.ge" || !addrs.Sites[0].Addresses[0].Verified {
		t.Fatalf("addresses = %+v", addrs.Sites)
	}
	// The container is recreated on the apps network.
	var after struct {
		Generation int64 `json:"generation"`
	}
	json.Unmarshal(c.mustStatus(200, "GET", "/api/v1/bots/"+app.ID, nil), &after)
	if after.Generation <= created.Generation {
		t.Fatalf("generation %d -> %d", created.Generation, after.Generation)
	}
	// A name taken on the sites domain still works on the user's domain:
	// only the default address gets a suffix.
	var taken struct{ ID, Slug string }
	json.Unmarshal(c.mustStatus(201, "POST", "/api/v1/sites", map[string]string{"name": "Blog", "slug": "blog"}), &taken)
	var onOwn struct{ ID, Slug string }
	json.Unmarshal(c.mustStatus(201, "POST", "/api/v1/sites", map[string]string{"name": "Blog two", "slug": "blog", "user_domain_id": ud.ID}), &onOwn)
	if onOwn.Slug == "blog" || !strings.HasPrefix(onOwn.Slug, "blog-") {
		t.Fatalf("default address = %q", onOwn.Slug)
	}
	var od struct{ Domains []struct{ Domain string } }
	json.Unmarshal(c.mustStatus(200, "GET", "/api/v1/sites/"+onOwn.ID, nil), &od)
	if len(od.Domains) != 1 || od.Domains[0].Domain != "blog.xenyc.ge" {
		t.Fatalf("own address = %+v", od.Domains)
	}
	// One web address per container.
	if b := c.mustStatus(400, "POST", base, map[string]any{"slug": "maps-two", "port": 8080}); !strings.Contains(string(b), "already has a web address") {
		t.Fatalf("second address: %s", b)
	}
	// Others cannot add one.
	r.e.user("stranger@x.io", domain.RoleUser).mustStatus(404, "POST", base, map[string]any{"slug": "x-maps", "port": 8080})
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
