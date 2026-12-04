package sitehost

import (
	_ "embed"
	"encoding/json"
	"html"
	"net/http"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/xenycx/rivetpanel/internal/domain"
)

// Generated bot pages are served from these assets. The page itself is one
// self-contained response (CSS and script inline); fonts and the live widget
// feed are the only other requests, all on the same Sites origin.
var (
	//go:embed assets/page.css
	publicPageCSS string
	//go:embed assets/page.js
	publicPageJS string
	//go:embed assets/inter.woff2
	fontInter []byte
	//go:embed assets/space-grotesk.woff2
	fontGrotesk []byte
	//go:embed assets/fraunces.woff2
	fontFraunces []byte
	//go:embed assets/jetbrains-mono.woff2
	fontMono []byte
	//go:embed assets/nunito.woff2
	fontRounded []byte
)

var pageFonts = map[string][]byte{
	"inter.woff2": fontInter, "space-grotesk.woff2": fontGrotesk, "fraunces.woff2": fontFraunces,
	"jetbrains-mono.woff2": fontMono, "nunito.woff2": fontRounded,
}

// Paths a generated page answers besides "/". Page-mode sites have no files
// of their own, so this prefix cannot shadow anything the owner published.
const (
	pageAssetPrefix = "/_rivet/"
	pageFeedPath    = "/_rivet/widgets.json"
	pageFontPrefix  = "/_rivet/fonts/"
)

// publicWidget is one widget as the page script sees it (the global W). The
// field names are part of the page's contract with author scripts in the
// custom HTML section: keep them stable.
type publicWidget struct {
	Key, Kind, Title, Group   string
	Span, MinHeight, Position int
	Data                      json.RawMessage
	UpdatedAtMS               int64
	Style                     string `json:",omitempty"`
	Featured                  bool   `json:",omitempty"`
}

// pageModel is the public page after the site's layout has been applied:
// hidden widgets and groups are already gone, so their data is never sent.
type pageModel struct {
	Widgets []publicWidget
	Groups  []string
	Initial string
	Hero    []string
}

func buildPageModel(p domain.PublicSitePage) pageModel {
	l := p.Layout
	hiddenGroup := map[string]bool{}
	for _, g := range l.HiddenGroups {
		hiddenGroup[g] = true
	}
	var m pageModel
	firstPos := map[string]int{}
	for _, x := range p.Widgets {
		group := x.Group
		if group == "" {
			group = "Overview"
		}
		o := l.Widgets[x.Key]
		if o.Hidden || hiddenGroup[group] {
			continue
		}
		pw := publicWidget{Key: x.Key, Kind: x.Kind, Title: x.Title, Group: group, Span: x.Span, MinHeight: x.MinHeight,
			Position: x.Position, Data: json.RawMessage(x.PayloadJSON), UpdatedAtMS: x.UpdatedAtMS, Style: o.Style, Featured: o.Featured}
		if len(pw.Data) == 0 || !json.Valid(pw.Data) {
			pw.Data = json.RawMessage("{}")
		}
		if o.Title != "" {
			pw.Title = o.Title
		}
		if o.Span > 0 {
			pw.Span = o.Span
		}
		if pos, ok := firstPos[group]; !ok || x.Position < pos {
			firstPos[group] = x.Position
		}
		m.Widgets = append(m.Widgets, pw)
	}
	// Groups: the owner's order first, then Overview, then the rest by where
	// the bot positioned their first widget.
	rank := map[string]int{}
	for i, g := range l.GroupOrder {
		rank[g] = i + 1
	}
	for g := range firstPos {
		m.Groups = append(m.Groups, g)
	}
	sort.SliceStable(m.Groups, func(i, j int) bool {
		a, b := m.Groups[i], m.Groups[j]
		ra, rb := rank[a], rank[b]
		switch {
		case ra != 0 || rb != 0:
			if ra == 0 {
				return false
			}
			if rb == 0 {
				return true
			}
			return ra < rb
		case (a == "Overview") != (b == "Overview"):
			return a == "Overview"
		case firstPos[a] != firstPos[b]:
			return firstPos[a] < firstPos[b]
		}
		return a < b
	})
	m.Initial = ""
	if len(m.Groups) > 0 {
		m.Initial = m.Groups[0]
		for _, g := range m.Groups {
			if g == l.DefaultGroup {
				m.Initial = g
			}
		}
	}
	// Widgets in group order, keeping the bot's order inside each group.
	order := map[string]int{}
	for i, g := range m.Groups {
		order[g] = i
	}
	sort.SliceStable(m.Widgets, func(i, j int) bool { return order[m.Widgets[i].Group] < order[m.Widgets[j].Group] })
	present := map[string]string{}
	for _, w := range m.Widgets {
		present[w.Key] = w.Kind
	}
	for _, k := range l.HeroWidgets {
		switch present[k] {
		case "metric", "status", "progress", "gauge":
			m.Hero = append(m.Hero, k)
		}
	}
	if m.Widgets == nil {
		m.Widgets = []publicWidget{}
	}
	if m.Groups == nil {
		m.Groups = []string{}
	}
	if m.Hero == nil {
		m.Hero = []string{}
	}
	return m
}

// scriptJSON encodes v for embedding inside an inline <script>: "<", ">"
// and "&" are escaped by encoding/json, and U+2028/2029 are escaped too.
func scriptJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "null"
	}
	return string(b)
}

// publicPage renders the generated bot page from a redacted model. It is
// deliberately served on the sites origin: author HTML, CSS and scripts never
// execute with panel cookies or inside the authenticated panel origin.
func (h *Handler) publicPage(w http.ResponseWriter, r *http.Request, route domain.SiteRoute) {
	clean := path.Clean("/" + r.URL.Path)
	if strings.HasPrefix(clean, pageFontPrefix) {
		servePageFont(w, r, strings.TrimPrefix(clean, pageFontPrefix))
		return
	}
	if clean != "/" && clean != "/index.html" && clean != pageFeedPath {
		page(w, http.StatusNotFound, "Page not found", "There is no page at this address.")
		return
	}
	p, err := h.Sites.PublicPage(r.Context(), route.SiteID)
	if err != nil {
		h.warn("load public page", err)
		if clean == pageFeedPath {
			w.Header().Set("Cache-Control", "no-store")
			http.Error(w, `{"error":"unavailable"}`, http.StatusServiceUnavailable)
			return
		}
		page(w, http.StatusServiceUnavailable, "Page unavailable", "This page cannot be served right now.")
		return
	}
	m := buildPageModel(p)
	if clean == pageFeedPath {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		if r.Method == http.MethodHead {
			return
		}
		_, _ = w.Write([]byte(scriptJSON(map[string]any{"widgets": m.Widgets, "groups": m.Groups, "at": time.Now().UnixMilli()})))
		return
	}
	l := p.Layout
	title := p.Title
	if title == "" {
		title = p.BotName
	}
	identity := p.DiscordUsername
	if identity == "" {
		identity = p.BotName
	}
	avatar := ""
	if p.DiscordAvatarURL != "" {
		avatar = `<img class="avatar" src="` + html.EscapeString(p.DiscordAvatarURL) + `" alt="">`
	} else {
		initial := "B"
		if identity != "" {
			initial = strings.ToUpper(string([]rune(identity)[0]))
		}
		avatar = `<span class="avatar fallback">` + html.EscapeString(initial) + `</span>`
	}
	theme := p.Theme
	switch l.Palette {
	case "paper":
		theme = "daylight"
	case "aurora", "terminal", "ember":
		theme = "midnight"
	}
	var attrs strings.Builder
	if theme == "system" || theme == "daylight" {
		attrs.WriteString(` data-theme="` + theme + `"`)
	}
	for _, a := range [][2]string{{"palette", l.Palette}, {"font", l.Font}, {"bg", l.Background}, {"radius", l.Radius}, {"density", l.Density}, {"hero", l.Hero}} {
		if a[1] != "" {
			attrs.WriteString(` data-` + a[0] + `="` + html.EscapeString(a[1]) + `"`)
		}
	}
	var links strings.Builder
	for i, ln := range l.Links {
		cls := "btn"
		if i == 0 {
			cls = "btn primary"
		}
		links.WriteString(`<a class="` + cls + `" href="` + html.EscapeString(ln.URL) + `" rel="noopener" target="_blank">` + html.EscapeString(ln.Label) + `</a>`)
	}
	linkHTML := ""
	if links.Len() > 0 {
		linkHTML = `<nav class="hero-links" aria-label="Links">` + links.String() + `</nav>`
	}
	sectionTitle, sectionSub := l.SectionTitle, l.SectionSubtitle
	if sectionTitle == "" {
		sectionTitle = "Live from the bot"
	}
	if sectionSub == "" {
		sectionSub = "Updated by the bot through RivetPanel"
	}
	footer := `<footer>Powered by <span>RivetPanel</span></footer>`
	if l.HideBranding {
		footer = `<footer></footer>`
	}
	mode := "tabs"
	if l.Groups == "stacked" {
		mode = "stacked"
	}
	numbers := "full"
	if l.Numbers == "compact" {
		numbers = "compact"
	}
	cfg := map[string]any{"groups": m.Groups, "initial": m.Initial, "mode": mode, "numbers": numbers, "hero": m.Hero,
		"live": !l.StaticWidgets, "feed": pageFeedPath}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Content-Security-Policy", "default-src 'self' https: data: blob:; img-src 'self' https: data:; style-src 'self' 'unsafe-inline' https:; script-src 'self' 'unsafe-inline' https:; object-src 'none'; base-uri 'self'; form-action 'self' https:")
	if r.Method == http.MethodHead {
		return
	}
	var b strings.Builder
	b.Grow(len(publicPageCSS) + len(publicPageJS) + 8192)
	b.WriteString(`<!doctype html><html lang="en"` + attrs.String() + `><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">`)
	b.WriteString(`<title>` + html.EscapeString(title) + `</title><meta name="description" content="` + html.EscapeString(p.Description) + `">`)
	b.WriteString(`<meta name="theme-color" content="` + html.EscapeString(p.Accent) + `"><style>` + publicPageCSS)
	b.WriteString(`:root,html{--accent:` + html.EscapeString(p.Accent) + `}` + p.CSS + `</style></head><body><div class="aurora" aria-hidden="true"></div><main>`)
	b.WriteString(`<header class="hero"><div class="identity">` + avatar + `<span><strong>` + html.EscapeString(identity) + `</strong><small>Discord bot</small></span></div>`)
	b.WriteString(`<h1>` + html.EscapeString(title) + `</h1><p class="lede">` + html.EscapeString(p.Description) + `</p>` + linkHTML)
	b.WriteString(`<div id="hero-stats" class="hero-stats" hidden></div></header>`)
	b.WriteString(`<section class="author-content">` + p.HTML + `</section>`)
	b.WriteString(`<section id="widgets" class="widget-section" hidden><div class="section-head"><h2>` + html.EscapeString(sectionTitle) + `</h2>`)
	b.WriteString(`<p><span>` + html.EscapeString(sectionSub) + `</span><span id="live" class="live" hidden><i></i><em>Live</em></span></p></div>`)
	b.WriteString(`<nav id="groups" aria-label="Widget groups"></nav><div id="grid" class="grid"></div></section>`)
	b.WriteString(footer + `</main><script>var W=` + scriptJSON(m.Widgets) + `,L=` + scriptJSON(cfg) + `;` + publicPageJS + `</script></body></html>`)
	_, _ = w.Write([]byte(b.String()))
}

func servePageFont(w http.ResponseWriter, r *http.Request, name string) {
	data, ok := pageFonts[name]
	if !ok {
		page(w, http.StatusNotFound, "Page not found", "There is no page at this address.")
		return
	}
	w.Header().Set("Content-Type", "font/woff2")
	w.Header().Set("Cache-Control", "public, max-age=604800, stale-while-revalidate=86400")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(data)
}
