package sitehost

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/xenycx/rivetpanel/internal/domain"
)

type pageRouter struct {
	fakeRouter
	page domain.PublicSitePage
}

func (p *pageRouter) PublicPage(context.Context, string) (domain.PublicSitePage, error) { return p.page, nil }

func pageSite(layout string) *Handler {
	l, err := domain.ParsePageLayout([]byte(layout))
	if err != nil {
		panic(err)
	}
	w := func(key, kind, group string, pos int, data string) domain.BotWidget {
		return domain.BotWidget{Key: key, Kind: kind, Title: strings.ToUpper(key), Group: group, Span: 1, Position: pos, PayloadJSON: data, UpdatedAtMS: 1}
	}
	return &Handler{Sites: &pageRouter{
		fakeRouter: fakeRouter{route: domain.SiteRoute{SiteID: "s", Mode: "page"}},
		page: domain.PublicSitePage{Title: "Beacon", BotName: "Beacon", Theme: "midnight", Accent: "#5865f2", WidgetsPublic: true,
			CSS: ".kind-metric{outline:1px solid red}", Layout: l,
			Widgets: []domain.BotWidget{
				w("money", "metric", "Economy", 1, `{"value":5}`),
				w("secret", "metric", "Economy", 2, `{"value":424242}`),
				w("ping", "line", "Overview", 5, `{"points":[{"value":1},{"value":2}]}`),
				w("mods", "metric", "Moderation", 0, `{"value":7}`),
			}},
	}}
}

func feed(t *testing.T, h *Handler) (out struct {
	Widgets []publicWidget
	Groups  []string
}) {
	t.Helper()
	rec := get(h, "/_rivet/widgets.json")
	if rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("feed: %d %v", rec.Code, rec.Header())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// A page saved before layouts existed ("{}") keeps the contract its custom
// CSS and scripts rely on: the W global, widget classes and data attributes.
func TestPublicPageDefaultLayoutKeepsContract(t *testing.T) {
	h := pageSite("{}")
	rec := get(h, "/")
	body := rec.Body.String()
	for _, want := range []string{`var W=[`, `"Key":"money"`, `id="grid"`, `id="groups"`, `class="widget-section"`, `.kind-metric{outline:1px solid red}`,
		`Live from the bot`, `Powered by <span>RivetPanel</span>`, `'widget kind-' + w.Kind`, `c.dataset.widget = w.Key`} {
		if !strings.Contains(body, want) {
			t.Fatalf("default page lacks %q", want)
		}
	}
	if !strings.HasPrefix(body, `<!doctype html><html lang="en"><head>`) {
		t.Fatal("default page sets layout attributes")
	}
	// Overview opens first even though its widgets sort after Economy's.
	if got := feed(t, h).Groups; strings.Join(got, ",") != "Overview,Moderation,Economy" {
		t.Fatalf("groups = %v", got)
	}
}

func TestPublicPageLayoutHidesData(t *testing.T) {
	h := pageSite(`{"palette":"paper","hidden_groups":["Moderation"],"group_order":["Economy"],"default_group":"Overview",
		"hide_branding":true,"section_title":"Live & now","widgets":{"secret":{"hidden":true},"money":{"title":"Cash","span":3,"featured":true},"ping":{"style":"bars"}},
		"hero_widgets":["money","ping","secret"]}`)
	rec := get(h, "/")
	body := rec.Body.String()
	if strings.Contains(body, "424242") || strings.Contains(body, `"mods"`) || strings.Contains(body, "Powered by") {
		t.Fatal("hidden widget, hidden group or branding was sent")
	}
	if !strings.Contains(body, `data-theme="daylight"`) || !strings.Contains(body, `data-palette="paper"`) {
		t.Fatal("paper palette did not switch the page to light")
	}
	if !strings.Contains(body, "Live &amp; now") {
		t.Fatal("section title was not escaped")
	}
	if !strings.Contains(body, `"hero":["money"]`) || !strings.Contains(body, `"initial":"Overview"`) {
		t.Fatalf("hero/initial config wrong: %s", body[strings.Index(body, "L={"):][:200])
	}
	f := feed(t, h)
	if strings.Join(f.Groups, ",") != "Economy,Overview" || len(f.Widgets) != 2 {
		t.Fatalf("feed = %+v", f)
	}
	for _, w := range f.Widgets {
		switch w.Key {
		case "money":
			if w.Title != "Cash" || w.Span != 3 || !w.Featured {
				t.Fatalf("money override = %+v", w)
			}
		case "ping":
			if w.Style != "bars" {
				t.Fatalf("ping style = %q", w.Style)
			}
		default:
			t.Fatalf("unexpected widget %s", w.Key)
		}
	}
}

func TestPublicPageAssets(t *testing.T) {
	h := pageSite("{}")
	if rec := get(h, "/_rivet/fonts/inter.woff2"); rec.Code != 200 || !strings.HasPrefix(rec.Body.String(), "wOF2") {
		t.Fatalf("font: %d", rec.Code)
	}
	for _, p := range []string{"/_rivet/fonts/../widgets.json.woff2", "/_rivet/fonts/nope.woff2", "/_rivet/other", "/about"} {
		if rec := get(h, p); rec.Code != http.StatusNotFound {
			t.Fatalf("%s = %d", p, rec.Code)
		}
	}
}
