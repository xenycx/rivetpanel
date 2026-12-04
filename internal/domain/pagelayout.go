package domain

import (
	"bytes"
	"encoding/json"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// PageLayout is how a generated bot page arranges and dresses its content.
// It is stored as JSON on the site (sites.page_layout); the zero value is
// the default look, so pages created before layouts existed render as they
// did, with the improved widget renderer.
type PageLayout struct {
	Palette    string `json:"palette,omitempty"`    // "" (follow page_theme) | aurora | paper | terminal | ember
	Font       string `json:"font,omitempty"`       // "" sans | grotesk | serif | mono | rounded
	Background string `json:"background,omitempty"` // "" glow | grid | dots | plain
	Radius     string `json:"radius,omitempty"`     // "" soft | sharp | round
	Density    string `json:"density,omitempty"`    // "" comfortable | compact
	Numbers    string `json:"numbers,omitempty"`    // "" full (11,388,400) | compact (11.4M)

	Hero          string     `json:"hero,omitempty"`         // "" large | compact
	HeroWidgets   []string   `json:"hero_widgets,omitempty"` // up to 4 metric/status widgets shown in the hero
	Links         []PageLink `json:"links,omitempty"`        // up to 4 buttons in the hero; the first is primary
	HideBranding  bool       `json:"hide_branding,omitempty"`
	StaticWidgets bool       `json:"static,omitempty"` // true: no live refresh

	SectionTitle    string   `json:"section_title,omitempty"`
	SectionSubtitle string   `json:"section_subtitle,omitempty"`
	Groups          string   `json:"groups,omitempty"` // "" tabs | stacked
	GroupOrder      []string `json:"group_order,omitempty"`
	HiddenGroups    []string `json:"hidden_groups,omitempty"`
	DefaultGroup    string   `json:"default_group,omitempty"`

	Widgets map[string]WidgetOverride `json:"widgets,omitempty"`
}

// PageLink is a call-to-action button in the page hero.
type PageLink struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

// WidgetOverride changes how one bot widget appears on the public page.
// Hidden widgets are removed before the page or its live feed is built, so
// their data never reaches visitors.
type WidgetOverride struct {
	Hidden   bool   `json:"hidden,omitempty"`
	Title    string `json:"title,omitempty"`
	Span     int    `json:"span,omitempty"`  // 0 = the bot's choice, else 1–3
	Style    string `json:"style,omitempty"` // charts: "" | bars | line | area
	Featured bool   `json:"featured,omitempty"`
}

// PageLayout limits.
const (
	MaxPageLayoutBytes = 32768
	maxLayoutWidgets   = 240
	maxLayoutGroups    = 40
)

// layoutKey matches the widget keys bots may publish (service.telemetryName).
var layoutKey = regexp.MustCompile(`^[A-Za-z0-9_.:\- ]{1,64}$`)

func oneOf(field, v string, allowed ...string) error {
	if v == "" {
		return nil
	}
	for _, a := range allowed {
		if v == a {
			return nil
		}
	}
	return Invalid("layout " + field + " must be one of " + strings.Join(allowed, ", "))
}

func layoutText(field, v string, max int) (string, error) {
	v = strings.TrimSpace(v)
	if !utf8.ValidString(v) || strings.ContainsAny(v, "\x00\r\n<>") {
		return "", Invalid("layout " + field + " must be plain single-line text")
	}
	if utf8.RuneCountInString(v) > max {
		return "", Invalid("layout " + field + " must be at most " + strconv.Itoa(max) + " characters")
	}
	return v, nil
}

func groupList(field string, in []string) ([]string, error) {
	if len(in) > maxLayoutGroups {
		return nil, Invalid("layout " + field + " may list at most " + strconv.Itoa(maxLayoutGroups) + " groups")
	}
	seen := map[string]bool{}
	var out []string
	for _, g := range in {
		g, err := layoutText(field, g, 48)
		if err != nil {
			return nil, err
		}
		if g != "" && !seen[g] {
			seen[g] = true
			out = append(out, g)
		}
	}
	return out, nil
}

// ParsePageLayout decodes and validates a stored or submitted layout and
// returns it normalized. Empty input is the default layout.
func ParsePageLayout(raw []byte) (PageLayout, error) {
	var l PageLayout
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return l, nil
	}
	if len(raw) > MaxPageLayoutBytes {
		return l, Invalid("page layout must be at most 32 KB")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&l); err != nil {
		return PageLayout{}, Invalid("page layout is not valid: " + err.Error())
	}
	return l.Normalize()
}

// Normalize validates the layout and trims it to its canonical form.
func (l PageLayout) Normalize() (PageLayout, error) {
	var err error
	for _, c := range []struct {
		field, v string
		allowed  []string
	}{
		{"palette", l.Palette, []string{"aurora", "paper", "terminal", "ember"}},
		{"font", l.Font, []string{"sans", "grotesk", "serif", "mono", "rounded"}},
		{"background", l.Background, []string{"glow", "grid", "dots", "plain"}},
		{"radius", l.Radius, []string{"soft", "sharp", "round"}},
		{"density", l.Density, []string{"comfortable", "compact"}},
		{"numbers", l.Numbers, []string{"full", "compact"}},
		{"hero", l.Hero, []string{"large", "compact"}},
		{"groups", l.Groups, []string{"tabs", "stacked"}},
	} {
		if err := oneOf(c.field, c.v, c.allowed...); err != nil {
			return PageLayout{}, err
		}
	}
	if l.SectionTitle, err = layoutText("section title", l.SectionTitle, 60); err != nil {
		return PageLayout{}, err
	}
	if l.SectionSubtitle, err = layoutText("section subtitle", l.SectionSubtitle, 120); err != nil {
		return PageLayout{}, err
	}
	if l.DefaultGroup, err = layoutText("default group", l.DefaultGroup, 48); err != nil {
		return PageLayout{}, err
	}
	if l.GroupOrder, err = groupList("group order", l.GroupOrder); err != nil {
		return PageLayout{}, err
	}
	if l.HiddenGroups, err = groupList("hidden groups", l.HiddenGroups); err != nil {
		return PageLayout{}, err
	}
	if len(l.HeroWidgets) > 4 {
		return PageLayout{}, Invalid("layout hero_widgets may list at most 4 widgets")
	}
	hero := l.HeroWidgets[:0:0]
	for _, k := range l.HeroWidgets {
		if !layoutKey.MatchString(k) {
			return PageLayout{}, Invalid("layout hero_widgets contains an invalid widget key")
		}
		hero = append(hero, k)
	}
	l.HeroWidgets = hero
	if len(l.Links) > 4 {
		return PageLayout{}, Invalid("layout may have at most 4 links")
	}
	for i, ln := range l.Links {
		if ln.Label, err = layoutText("link label", ln.Label, 40); err != nil {
			return PageLayout{}, err
		}
		u, perr := url.ParseRequestURI(strings.TrimSpace(ln.URL))
		if perr != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || len(ln.URL) > 512 {
			return PageLayout{}, Invalid("layout link URLs must be absolute http(s) addresses")
		}
		if ln.Label == "" {
			return PageLayout{}, Invalid("every layout link needs a label")
		}
		l.Links[i] = PageLink{Label: ln.Label, URL: u.String()}
	}
	if len(l.Widgets) > maxLayoutWidgets {
		return PageLayout{}, Invalid("layout may override at most 240 widgets")
	}
	for k, o := range l.Widgets {
		if !layoutKey.MatchString(k) {
			return PageLayout{}, Invalid("layout widgets contains an invalid widget key")
		}
		if o.Title, err = layoutText("widget title", o.Title, 80); err != nil {
			return PageLayout{}, err
		}
		if o.Span < 0 || o.Span > 3 {
			return PageLayout{}, Invalid("layout widget span must be 1, 2 or 3")
		}
		if err := oneOf("widget style", o.Style, "bars", "line", "area"); err != nil {
			return PageLayout{}, err
		}
		if o == (WidgetOverride{}) {
			delete(l.Widgets, k)
			continue
		}
		l.Widgets[k] = o
	}
	if len(l.Widgets) == 0 {
		l.Widgets = nil
	}
	return l, nil
}

// JSON returns the canonical stored form ("{}" for the default layout).
func (l PageLayout) JSON() string {
	b, err := json.Marshal(l)
	if err != nil {
		return "{}"
	}
	return string(b)
}
