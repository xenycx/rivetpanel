package service

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/xenycx/rivetpanel/internal/domain"
	"github.com/xenycx/rivetpanel/internal/legal"
)

// Legal page settings. The business name, tax ID, address and email are the
// billing seller's, so invoices and the legal pages name the same business.
const (
	SetLegalEnabled     = "legal_enabled"
	SetLegalServiceName = "legal_service_name"
	SetLegalPhone       = "legal_phone"
	SetLegalWebsite     = "legal_website"
	SetLegalServers     = "legal_server_location"
)

func legalBodyKey(id string) string    { return "legal_page_" + id }
func legalUpdatedKey(id string) string { return "legal_page_" + id + "_updated" }

const maxLegalBody = 64 << 10

// LegalStore is the settings storage the legal pages use.
type LegalStore interface {
	Settings(ctx context.Context) (map[string]domain.Setting, error)
	PutSettings(ctx context.Context, set []domain.Setting, nowMS int64) error
}

// LegalService serves the public terms, privacy and refund pages and lets
// administrators edit them.
type LegalService struct {
	Store     LegalStore
	PublicURL func() string
	Now       func() time.Time
}

func (s *LegalService) nowMS() int64 {
	if s.Now != nil {
		return s.Now().UnixMilli()
	}
	return time.Now().UnixMilli()
}

// LegalPageView is one page for the editor.
type LegalPageView struct {
	legal.Page
	Body        string   `json:"body"`    // what is published, with placeholders
	Custom      bool     `json:"custom"`  // false: the built-in draft
	Default     string   `json:"default"` // the built-in draft
	UpdatedAtMS int64    `json:"updated_at_ms"`
	Missing     []string `json:"missing"` // placeholders it uses that are not set
}

// LegalAdminView is everything the editor shows.
type LegalAdminView struct {
	Enabled bool            `json:"enabled"`
	Details legal.Details   `json:"details"`
	Pages   []LegalPageView `json:"pages"`
}

// LegalInput changes the pages. Nil fields are left as they are; an empty
// or default body returns a page to the built-in draft.
type LegalInput struct {
	Enabled *bool              `json:"enabled"`
	Details *legal.Details     `json:"details"`
	Pages   map[string]*string `json:"pages"`
}

func (s *LegalService) load(ctx context.Context) (map[string]domain.Setting, legal.Details, error) {
	st, err := s.Store.Settings(ctx)
	if err != nil {
		return nil, legal.Details{}, err
	}
	get := func(k string) string { return st[k].Value }
	d := legal.Details{ServiceName: get(SetLegalServiceName), BusinessName: get(SetBillingSellerName), TaxID: get(SetBillingSellerTaxID),
		Address: get(SetBillingSellerAddress), Email: get(SetBillingSellerEmail), Phone: get(SetLegalPhone), Website: get(SetLegalWebsite),
		Servers: get(SetLegalServers)}
	return st, d, nil
}

// resolved fills defaults the editor leaves empty: the website is the
// panel's public address.
func (s *LegalService) resolved(d legal.Details) legal.Details {
	if strings.TrimSpace(d.Website) == "" && s.PublicURL != nil {
		d.Website = strings.TrimRight(s.PublicURL(), "/")
	}
	return d
}

func pageBody(st map[string]domain.Setting, id string) (string, bool) {
	if v := st[legalBodyKey(id)].Value; v != "" {
		return v, true
	}
	return legal.Template(id), false
}

func pageUpdated(st map[string]domain.Setting, id string) int64 {
	n, _ := strconv.ParseInt(st[legalUpdatedKey(id)].Value, 10, 64)
	return n
}

// Admin returns the pages for the editor.
func (s *LegalService) Admin(ctx context.Context) (LegalAdminView, error) {
	st, d, err := s.load(ctx)
	if err != nil {
		return LegalAdminView{}, err
	}
	v := LegalAdminView{Enabled: st[SetLegalEnabled].Value == "1", Details: d}
	r := s.resolved(d)
	for _, p := range legal.Pages {
		body, custom := pageBody(st, p.ID)
		missing := legal.Missing(body, r)
		if missing == nil {
			missing = []string{}
		}
		v.Pages = append(v.Pages, LegalPageView{Page: p, Body: body, Custom: custom, Default: legal.Template(p.ID),
			UpdatedAtMS: pageUpdated(st, p.ID), Missing: missing})
	}
	return v, nil
}

// Update saves the editor. A page whose published text changes (its own text
// or a detail it names) gets a new "last updated" date.
func (s *LegalService) Update(ctx context.Context, in LegalInput) (LegalAdminView, error) {
	st, d, err := s.load(ctx)
	if err != nil {
		return LegalAdminView{}, err
	}
	before := map[string]string{}
	for _, p := range legal.Pages {
		b, _ := pageBody(st, p.ID)
		before[p.ID] = legal.Render(b, s.resolved(d))
	}
	var set []domain.Setting
	if in.Enabled != nil {
		v := ""
		if *in.Enabled {
			v = "1"
		}
		set = append(set, domain.Setting{Key: SetLegalEnabled, Value: v})
	}
	if in.Details != nil {
		n := *in.Details
		for _, f := range []struct {
			v    *string
			max  int
			what string
		}{{&n.ServiceName, 100, "service name"}, {&n.BusinessName, 200, "business name"}, {&n.TaxID, 64, "tax ID"},
			{&n.Address, 500, "address"}, {&n.Email, 254, "email"}, {&n.Phone, 64, "phone"}, {&n.Website, 300, "website"},
			{&n.Servers, 200, "server location"}} {
			*f.v = strings.TrimSpace(*f.v)
			if len(*f.v) > f.max {
				return LegalAdminView{}, domain.Invalid("the " + f.what + " is at most " + strconv.Itoa(f.max) + " characters")
			}
		}
		if n.Email != "" && !strings.Contains(n.Email, "@") {
			return LegalAdminView{}, domain.Invalid("the email is not an address")
		}
		if n.Website != "" && !strings.HasPrefix(n.Website, "https://") && !strings.HasPrefix(n.Website, "http://") {
			return LegalAdminView{}, domain.Invalid("the website starts with https://")
		}
		set = append(set, domain.Setting{Key: SetLegalServiceName, Value: n.ServiceName}, domain.Setting{Key: SetBillingSellerName, Value: n.BusinessName},
			domain.Setting{Key: SetBillingSellerTaxID, Value: n.TaxID}, domain.Setting{Key: SetBillingSellerAddress, Value: n.Address},
			domain.Setting{Key: SetBillingSellerEmail, Value: n.Email}, domain.Setting{Key: SetLegalPhone, Value: n.Phone},
			domain.Setting{Key: SetLegalWebsite, Value: n.Website}, domain.Setting{Key: SetLegalServers, Value: n.Servers})
		d = n
	}
	bodies := map[string]string{}
	for id, b := range in.Pages {
		if _, ok := legal.Lookup(id); !ok {
			return LegalAdminView{}, domain.Invalid("there is no legal page " + strconv.Quote(id))
		}
		if b == nil {
			continue
		}
		v := strings.TrimSpace(strings.ReplaceAll(*b, "\r\n", "\n"))
		if len(v) > maxLegalBody {
			return LegalAdminView{}, domain.Invalid("a legal page is at most 64 KiB")
		}
		if v == strings.TrimSpace(legal.Template(id)) {
			v = ""
		}
		set = append(set, domain.Setting{Key: legalBodyKey(id), Value: v})
		bodies[id] = v
	}
	now := s.nowMS()
	for _, p := range legal.Pages {
		b, ok := bodies[p.ID]
		if !ok {
			b, _ = pageBody(st, p.ID)
		} else if b == "" {
			b = legal.Template(p.ID)
		}
		if legal.Render(b, s.resolved(d)) != before[p.ID] {
			set = append(set, domain.Setting{Key: legalUpdatedKey(p.ID), Value: strconv.FormatInt(now, 10)})
		}
	}
	if err := s.Store.PutSettings(ctx, set, now); err != nil {
		return LegalAdminView{}, err
	}
	return s.Admin(ctx)
}

// LegalIndex is what footers and sign-up show.
type LegalIndex struct {
	Enabled bool         `json:"enabled"`
	Pages   []legal.Page `json:"pages"`
}

// Index lists the published pages (none while they are off).
func (s *LegalService) Index(ctx context.Context) (LegalIndex, error) {
	st, err := s.Store.Settings(ctx)
	if err != nil {
		return LegalIndex{}, err
	}
	if st[SetLegalEnabled].Value != "1" {
		return LegalIndex{Pages: []legal.Page{}}, nil
	}
	return LegalIndex{Enabled: true, Pages: legal.Pages}, nil
}

// PublicPage is a page as visitors read it.
type PublicPage struct {
	legal.Page
	Body        string `json:"body"`
	UpdatedAtMS int64  `json:"updated_at_ms"`
}

// Public renders a published page. Pages are not found while they are off.
func (s *LegalService) Public(ctx context.Context, id string) (PublicPage, error) {
	p, ok := legal.Lookup(id)
	if !ok {
		return PublicPage{}, domain.ErrNotFound
	}
	st, d, err := s.load(ctx)
	if err != nil {
		return PublicPage{}, err
	}
	if st[SetLegalEnabled].Value != "1" {
		return PublicPage{}, domain.ErrNotFound
	}
	body, _ := pageBody(st, id)
	return PublicPage{Page: p, Body: legal.Render(body, s.resolved(d)), UpdatedAtMS: pageUpdated(st, id)}, nil
}
