package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/xenycx/rivetpanel/internal/domain"
	"github.com/xenycx/rivetpanel/internal/secrets"
	"github.com/xenycx/rivetpanel/internal/service"
	"github.com/xenycx/rivetpanel/internal/store/sqlite"
)

type legalAdminDTO struct {
	Enabled bool `json:"enabled"`
	Details struct {
		BusinessName string `json:"business_name"`
	} `json:"details"`
	Pages []struct {
		ID          string   `json:"id"`
		Body        string   `json:"body"`
		Custom      bool     `json:"custom"`
		UpdatedAtMS int64    `json:"updated_at_ms"`
		Missing     []string `json:"missing"`
	} `json:"pages"`
}

// The legal pages are off until an administrator publishes them; then anyone
// reads them with the business details filled in.
func TestLegalPages(t *testing.T) {
	e := newEnvWith(t, func(d *Deps, _ *secrets.Keyring) {
		d.Legal = &service.LegalService{Store: d.Nodes.(*sqlite.DB), PublicURL: func() string { return "https://panel.example.com/" }}
	})
	admin := e.user("root@x.io", domain.RoleAdmin)
	u := e.user("user@x.io", domain.RoleUser)
	anon := &client{e: e}

	var ix struct {
		Enabled bool              `json:"enabled"`
		Pages   []json.RawMessage `json:"pages"`
	}
	json.Unmarshal(anon.mustStatus(200, "GET", "/api/v1/legal", nil), &ix)
	if ix.Enabled || ix.Pages == nil || len(ix.Pages) != 0 {
		t.Fatalf("index while off: %+v", ix)
	}
	anon.mustStatus(404, "GET", "/api/v1/legal/terms", nil)
	u.mustStatus(403, "GET", "/api/v1/admin/legal", nil)
	u.mustStatus(403, "PUT", "/api/v1/admin/legal", map[string]any{"enabled": true})

	// The built-in drafts are offered and name what is missing.
	var v legalAdminDTO
	json.Unmarshal(admin.mustStatus(200, "GET", "/api/v1/admin/legal", nil), &v)
	if len(v.Pages) != 3 || v.Pages[0].Custom || !strings.Contains(v.Pages[0].Body, "{{business_name}}") || len(v.Pages[0].Missing) == 0 {
		t.Fatalf("admin view: %+v", v)
	}

	expect400(t, admin, "PUT", "/api/v1/admin/legal", map[string]any{"pages": map[string]string{"cookies": "x"}}, "no legal page")
	expect400(t, admin, "PUT", "/api/v1/admin/legal", map[string]any{"details": map[string]string{"website": "panel.example.com"}}, "https://")

	json.Unmarshal(admin.mustStatus(200, "PUT", "/api/v1/admin/legal", map[string]any{"enabled": true,
		"details": map[string]string{"service_name": "Rivet Cloud", "business_name": "Example LLC", "tax_id": "405000000",
			"address": "1 Rustaveli Ave,\nTbilisi", "email": "billing@example.com", "phone": "+995 555 00 00 00", "server_location": "Germany"}}), &v)
	if !v.Enabled || v.Pages[0].UpdatedAtMS == 0 || len(v.Pages[0].Missing) != 0 {
		t.Fatalf("after publishing: %+v", v)
	}

	var p struct {
		Title       string `json:"title"`
		Path        string `json:"path"`
		Body        string `json:"body"`
		UpdatedAtMS int64  `json:"updated_at_ms"`
	}
	json.Unmarshal(anon.mustStatus(200, "GET", "/api/v1/legal/terms", nil), &p)
	if p.Title != "Terms of Service" || p.Path != "/terms" || strings.Contains(p.Body, "{{") || strings.Contains(p.Body, "not set]") ||
		!strings.Contains(p.Body, "Example LLC (identification code 405000000, 1 Rustaveli Ave, Tbilisi)") ||
		!strings.Contains(p.Body, "https://panel.example.com") {
		t.Fatalf("public terms: %+v", p)
	}
	anon.mustStatus(404, "GET", "/api/v1/legal/cookies", nil)

	// The seller on invoices is the same business.
	st, _ := e.db.Settings(t.Context())
	if v := st[service.SetBillingSellerName].Value; v != "Example LLC" {
		t.Fatalf("seller %q", v)
	}

	// A custom text is kept; sending the draft back restores the draft.
	refunds := v.Pages[2]
	json.Unmarshal(admin.mustStatus(200, "PUT", "/api/v1/admin/legal", map[string]any{"pages": map[string]string{"refunds": "No refunds at {{business_name}}."}}), &v)
	if !v.Pages[2].Custom || v.Pages[2].UpdatedAtMS < refunds.UpdatedAtMS {
		t.Fatalf("custom refunds: %+v", v.Pages[2])
	}
	json.Unmarshal(anon.mustStatus(200, "GET", "/api/v1/legal/refunds", nil), &p)
	if p.Body != "No refunds at Example LLC." {
		t.Fatalf("custom body: %q", p.Body)
	}
	json.Unmarshal(admin.mustStatus(200, "PUT", "/api/v1/admin/legal", map[string]any{"pages": map[string]string{"refunds": refunds.Body}}), &v)
	if v.Pages[2].Custom {
		t.Fatalf("draft not restored: %+v", v.Pages[2])
	}
}
