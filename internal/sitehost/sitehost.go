// Package sitehost serves hosted static sites on their own listener. It never
// serves the panel: site files are arbitrary user HTML and scripts, so they
// must not share the panel's origin (cookies, CSRF tokens, service workers).
// Hosts are mapped to an immutable release directory opened through os.Root,
// so paths cannot leave the release.
package sitehost

import (
	"context"
	"errors"
	"html"
	"io/fs"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xenycx/rivetpanel/internal/domain"
	"github.com/xenycx/rivetpanel/internal/siterules"
)

// Router resolves hosts to releases (service.SiteService).
type Router interface {
	Resolve(host string) (domain.SiteRoute, bool)
	ReleaseRoot(siteID, releaseID string) (*os.Root, error)
	PublicPage(ctx context.Context, siteID string) (domain.PublicSitePage, error)
	TLSAllowed(host string) bool
	// CustomHosts lists the verified custom domains being served.
	CustomHosts() []string
}

// Handler serves sites.
type Handler struct {
	Sites Router
	Log   *slog.Logger
	Proxy *Proxy // app sites (nil: they answer 503)

	rulesMu sync.Mutex
	rules   map[string]*siterules.Rules // by release ID; nil = no rules
}

const maxCachedRules = 512

// TLSAskPath answers on-demand TLS permission checks (Caddy's "ask").
const TLSAskPath = "/.well-known/rivetpanel/tls-allowed"

// NewServer returns an HTTP server with conservative timeouts.
func NewServer(h *Handler) *http.Server {
	return &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      10 * time.Minute, // large files over slow links
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == TLSAskPath {
		h.tlsAsk(w, r)
		return
	}
	if r.URL.Path == TraefikPath {
		h.traefik(w, r)
		return
	}
	route, ok := h.Sites.Resolve(r.Host)
	switch {
	case !ok:
		page(w, http.StatusNotFound, "No site here", "No site is published at this address.")
		return
	case route.Disabled:
		page(w, http.StatusServiceUnavailable, "Site unavailable", "This site has been suspended by the administrator of this server.")
		return
	case route.Mode == domain.SiteModeApp:
		// The app answers everything itself, headers included.
		h.serveApp(w, r, route)
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		page(w, http.StatusMethodNotAllowed, "Method not allowed", "Hosted sites are static: only GET and HEAD requests are served.")
		return
	}
	switch {
	case route.Mode == "page":
		h.publicPage(w, r, route)
		return
	case route.Release == "":
		page(w, http.StatusServiceUnavailable, "Nothing published yet", "This site exists but nothing has been published to it yet.")
		return
	}
	root, err := h.Sites.ReleaseRoot(route.SiteID, route.Release)
	if err != nil {
		h.warn("open release", err)
		page(w, http.StatusServiceUnavailable, "Site unavailable", "This site cannot be served right now.")
		return
	}
	defer root.Close()
	h.serve(w, r, root, route)
}

// tlsAsk lets a TLS-terminating proxy on this host ask whether to issue a
// certificate for ?domain=. Only loopback peers may ask.
func (h *Handler) tlsAsk(w http.ResponseWriter, r *http.Request) {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		http.NotFound(w, r)
		return
	}
	if h.Sites.TLSAllowed(r.URL.Query().Get("domain")) {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNotFound)
}

// hidden reports whether a path has a dot-segment other than .well-known:
// .git, .env and similar files are never served even when uploaded. The
// rules sources at the root are not served either.
func hidden(p string) bool {
	if p == siterules.RedirectsFile || p == siterules.HeadersFile {
		return true
	}
	for _, seg := range strings.Split(p, "/") {
		if strings.HasPrefix(seg, ".") && seg != ".well-known" {
			return true
		}
	}
	return false
}

func (h *Handler) serve(w http.ResponseWriter, r *http.Request, root *os.Root, route domain.SiteRoute) {
	clean := path.Clean("/" + r.URL.Path)
	rel := strings.TrimPrefix(clean, "/")
	rules := h.rulesFor(root, route.Release)
	rules.Apply(w.Header(), clean)
	if hidden(rel) {
		h.notFound(w, r, root, route)
		return
	}
	name, dir := resolve(root, rel, strings.HasSuffix(r.URL.Path, "/"), route.CleanURLs)
	if m, ok := rules.Redirect(clean, name != "" || dir); ok {
		h.redirect(w, r, root, route, m)
		return
	}
	if dir {
		// /docs → /docs/ so relative links inside the page resolve.
		target := clean + "/"
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, target, http.StatusMovedPermanently)
		return
	}
	if name != "" && h.file(w, r, root, name, http.StatusOK, route.Release) {
		return
	}
	if route.SPA && (path.Ext(rel) == "" || strings.HasSuffix(rel, ".html")) {
		if h.file(w, r, root, "index.html", http.StatusOK, route.Release) {
			return
		}
	}
	h.notFound(w, r, root, route)
}

// resolve maps a release-relative path to the file that answers it. dir
// reports a directory with an index that needs a trailing-slash redirect.
func resolve(root *os.Root, rel string, slash, cleanURLs bool) (name string, dir bool) {
	var candidates []string
	switch {
	case rel == "":
		candidates = []string{"index.html"}
	case slash:
		candidates = []string{rel + "/index.html"}
	default:
		candidates = []string{rel}
		if cleanURLs && path.Ext(rel) == "" {
			candidates = append(candidates, rel+".html")
		}
	}
	for _, c := range candidates {
		st, err := root.Stat(c)
		if err != nil {
			continue
		}
		if st.IsDir() {
			if _, err := root.Stat(path.Join(c, "index.html")); err == nil {
				return "", true
			}
			continue
		}
		if st.Mode().IsRegular() {
			return c, false
		}
	}
	return "", false
}

// redirect applies a _redirects match: an HTTP redirect, an internal rewrite
// (200) or a custom error page (404/410).
func (h *Handler) redirect(w http.ResponseWriter, r *http.Request, root *os.Root, route domain.SiteRoute, m siterules.Match) {
	if m.Status >= 300 && m.Status < 400 {
		target := m.Target
		if !strings.Contains(target, "?") && r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, target, m.Status)
		return
	}
	tpath, _, _ := strings.Cut(m.Target, "?")
	trel := strings.TrimPrefix(path.Clean("/"+tpath), "/")
	if !hidden(trel) {
		name, dir := resolve(root, trel, strings.HasSuffix(tpath, "/"), route.CleanURLs)
		if dir {
			name = path.Join(trel, "index.html")
		}
		if name != "" && h.file(w, r, root, name, m.Status, route.Release) {
			return
		}
	}
	if m.Status == http.StatusGone {
		page(w, http.StatusGone, "Page removed", "This page has been removed.")
		return
	}
	h.notFound(w, r, root, route)
}

func (h *Handler) notFound(w http.ResponseWriter, r *http.Request, root *os.Root, route domain.SiteRoute) {
	if h.file(w, r, root, "404.html", http.StatusNotFound, route.Release) {
		return
	}
	page(w, http.StatusNotFound, "Page not found", "There is no page at this address.")
}

// rulesFor returns the compiled _redirects/_headers of a release. Releases
// are immutable, so the parsed rules are cached by release ID.
func (h *Handler) rulesFor(root *os.Root, release string) *siterules.Rules {
	h.rulesMu.Lock()
	rules, ok := h.rules[release]
	h.rulesMu.Unlock()
	if ok {
		return rules
	}
	data, err := root.ReadFile(siterules.CompiledFile)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		h.warn("read site rules", err)
	}
	if len(data) > 0 {
		if rules, err = siterules.Load(data); err != nil {
			h.warn("load site rules", err)
			rules = nil
		}
	}
	h.rulesMu.Lock()
	if h.rules == nil || len(h.rules) >= maxCachedRules {
		h.rules = map[string]*siterules.Rules{}
	}
	h.rules[release] = rules
	h.rulesMu.Unlock()
	return rules
}

// file serves one regular file; false means it does not exist (or is not a
// regular file). Conditional and range requests are handled for 200s, and
// compressed copies are preferred when the client accepts them.
func (h *Handler) file(w http.ResponseWriter, r *http.Request, root *os.Root, name string, status int, release string) bool {
	f, err := root.Open(name)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			h.warn("open file", err)
		}
		return false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return false
	}
	ext := strings.ToLower(filepath.Ext(name))
	hdr := w.Header()
	if hdr.Get("Content-Type") == "" {
		if ct := mime.TypeByExtension(ext); ct != "" {
			hdr.Set("Content-Type", ct)
		}
	}
	if hdr.Get("Cache-Control") == "" {
		hdr.Set("Cache-Control", cacheControl(name, ext))
	}
	if status != http.StatusOK {
		w.WriteHeader(status)
		if r.Method != http.MethodHead {
			_, _ = copyN(w, f, st.Size())
		}
		return true
	}
	etag := `"` + release[:8] + "-" + strconv.FormatInt(st.Size(), 36) + "-" + strconv.FormatInt(st.ModTime().UnixNano(), 36)
	if siterules.Compressible(ext) {
		hdr.Add("Vary", "Accept-Encoding")
		if r.Header.Get("Range") == "" {
			if cf, enc := compressed(root, r.Header.Get("Accept-Encoding"), name); cf != nil {
				defer cf.Close()
				if cst, err := cf.Stat(); err == nil && cst.Mode().IsRegular() {
					hdr.Set("Content-Encoding", enc)
					hdr.Set("ETag", etag+"-"+enc+`"`)
					http.ServeContent(w, r, name, st.ModTime(), cf)
					return true
				}
			}
		}
	}
	hdr.Set("ETag", etag+`"`)
	http.ServeContent(w, r, name, st.ModTime(), f)
	return true
}

// compressed opens the best precompressed copy of name the client accepts:
// a brotli or gzip sibling shipped with the site, then the gzip copy made at
// publish.
func compressed(root *os.Root, accept, name string) (*os.File, string) {
	if accept == "" {
		return nil, ""
	}
	if acceptsEncoding(accept, "br") {
		if f, err := root.Open(name + ".br"); err == nil {
			return f, "br"
		}
	}
	if acceptsEncoding(accept, "gzip") {
		for _, p := range []string{name + ".gz", path.Join(siterules.GzipDir, name+".gz")} {
			if f, err := root.Open(p); err == nil {
				return f, "gzip"
			}
		}
	}
	return nil, ""
}

// acceptsEncoding reports whether an Accept-Encoding header allows enc.
func acceptsEncoding(header, enc string) bool {
	for _, part := range strings.Split(header, ",") {
		name, params, _ := strings.Cut(part, ";")
		if !strings.EqualFold(strings.TrimSpace(name), enc) {
			continue
		}
		params = strings.ReplaceAll(strings.TrimSpace(params), " ", "")
		if q, ok := strings.CutPrefix(params, "q="); ok {
			v, err := strconv.ParseFloat(q, 64)
			return err == nil && v > 0
		}
		return true
	}
	return false
}

func copyN(w http.ResponseWriter, f *os.File, n int64) (int64, error) {
	buf := make([]byte, 32<<10)
	var total int64
	for total < n {
		m, err := f.Read(buf)
		if m > 0 {
			if _, werr := w.Write(buf[:m]); werr != nil {
				return total, werr
			}
			total += int64(m)
		}
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

func (h *Handler) warn(msg string, err error) {
	if h.Log != nil {
		h.Log.Warn("sitehost: "+msg, "err", err)
	}
}

// page writes a small self-contained status page.
func page(w http.ResponseWriter, status int, title, text string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(`<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">` +
		`<title>` + html.EscapeString(title) + `</title><style>` +
		`:root{color-scheme:light dark}body{margin:0;min-height:100vh;display:grid;place-items:center;font:16px/1.5 system-ui,sans-serif;` +
		`background:#f4f1ee;color:#1d1a18}@media(prefers-color-scheme:dark){body{background:#0b0908;color:#f3ece7}}` +
		`main{max-width:32rem;padding:2rem}p.code{font:600 .8rem ui-monospace,monospace;letter-spacing:.14em;opacity:.6;margin:0}` +
		`h1{margin:.25rem 0 .5rem;font-size:1.6rem}p{margin:0;opacity:.8}</style></head><body><main>` +
		`<p class="code">` + strconv.Itoa(status) + `</p><h1>` + html.EscapeString(title) + `</h1><p>` + html.EscapeString(text) + `</p>` +
		`</main></body></html>`))
}
