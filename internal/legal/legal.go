// Package legal holds the panel's public legal pages: the built-in drafts
// of the terms of service, privacy policy and refund policy, and the
// placeholders an administrator's business details fill in.
package legal

import (
	"embed"
	"strings"
)

//go:embed templates/*.md
var templates embed.FS

// Page is one public legal page.
type Page struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Path  string `json:"path"` // where the panel serves it
}

// Pages are the legal pages, in the order footers list them.
var Pages = []Page{
	{ID: "terms", Title: "Terms of Service", Path: "/terms"},
	{ID: "privacy", Title: "Privacy Policy", Path: "/privacy"},
	{ID: "refunds", Title: "Refund Policy", Path: "/refunds"},
}

// Lookup finds a page by id.
func Lookup(id string) (Page, bool) {
	for _, p := range Pages {
		if p.ID == id {
			return p, true
		}
	}
	return Page{}, false
}

// Template is a page's built-in draft, with placeholders.
func Template(id string) string {
	b, err := templates.ReadFile("templates/" + id + ".md")
	if err != nil {
		return ""
	}
	return string(b)
}

// Details are the business facts the pages name.
type Details struct {
	ServiceName  string `json:"service_name"`
	BusinessName string `json:"business_name"`
	TaxID        string `json:"tax_id"`
	Address      string `json:"address"`
	Email        string `json:"email"`
	Phone        string `json:"phone"`
	Website      string `json:"website"`
	Servers      string `json:"server_location"`
}

// Placeholders lists what a page may contain, for the editor.
var Placeholders = []struct{ Key, Label string }{
	{"service_name", "Service name"}, {"business_name", "Business name"}, {"tax_id", "Tax ID"},
	{"address", "Address"}, {"email", "Email"}, {"phone", "Phone"}, {"website", "Website"}, {"server_location", "Server location"},
}

// Render fills the placeholders. A detail that is not set shows as a
// bracketed reminder, so a missing fact is visible instead of silently blank.
func Render(body string, d Details) string {
	val := map[string]string{"service_name": d.ServiceName, "business_name": d.BusinessName, "tax_id": d.TaxID,
		"address": d.Address, "email": d.Email, "phone": d.Phone, "website": d.Website, "server_location": d.Servers}
	pairs := make([]string, 0, len(val)*2)
	for _, p := range Placeholders {
		v := strings.TrimSpace(val[p.Key])
		if v == "" {
			v = "[" + strings.ToLower(p.Label) + " not set]"
		}
		// One line: an address with line breaks would break a sentence.
		v = strings.Join(strings.Fields(v), " ")
		pairs = append(pairs, "{{"+p.Key+"}}", v)
	}
	return strings.NewReplacer(pairs...).Replace(body)
}

// Missing lists the details a body uses that are not set.
func Missing(body string, d Details) []string {
	val := map[string]string{"service_name": d.ServiceName, "business_name": d.BusinessName, "tax_id": d.TaxID,
		"address": d.Address, "email": d.Email, "phone": d.Phone, "website": d.Website, "server_location": d.Servers}
	var out []string
	for _, p := range Placeholders {
		if strings.Contains(body, "{{"+p.Key+"}}") && strings.TrimSpace(val[p.Key]) == "" {
			out = append(out, p.Label)
		}
	}
	return out
}
