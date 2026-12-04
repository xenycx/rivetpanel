package api

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/gofiber/fiber/v3"

	"github.com/xenycx/rivetpanel/internal/domain"
	"github.com/xenycx/rivetpanel/internal/reposcan"
	"github.com/xenycx/rivetpanel/internal/runner"
	"github.com/xenycx/rivetpanel/internal/service"
	"github.com/xenycx/rivetpanel/internal/sitetemplates"
)

type siteDTO struct {
	ID              string          `json:"id"`
	WorkspaceID     string          `json:"workspace_id"`
	WorkspaceName   string          `json:"workspace_name"`
	OwnerID         string          `json:"owner_id"`
	OwnerEmail      string          `json:"owner_email"`
	BotID           *string         `json:"bot_id"`
	Name            string          `json:"name"`
	Slug            string          `json:"slug"`
	DomainID        *string         `json:"domain_id"`
	BaseDomain      string          `json:"base_domain"`
	URL             string          `json:"url"`
	SPA             bool            `json:"spa"`
	CleanURLs       bool            `json:"clean_urls"`
	Mode            string          `json:"mode"`
	PageTitle       string          `json:"page_title"`
	PageDescription string          `json:"page_description"`
	PageTheme       string          `json:"page_theme"`
	PageAccent      string          `json:"page_accent"`
	PageHTML        string          `json:"page_html"`
	PageCSS         string          `json:"page_css"`
	WidgetsPublic   bool            `json:"widgets_public"`
	PageLayout      json.RawMessage `json:"page_layout"`
	CurrentRelease  *string         `json:"current_release"`
	ReleaseBytes    int64           `json:"release_bytes"`
	Disabled        bool            `json:"disabled"`
	Domains         int             `json:"domains"`
	// PrimaryURL is the first verified custom domain's address, else the
	// default address: the one to show and link in lists.
	PrimaryURL   string  `json:"primary_url"`
	RepoFullName *string `json:"repo_full_name"`
	RepoBranch   *string `json:"repo_branch"`
	RepoRoot     string  `json:"repo_root"`
	CreatedAtMS  int64   `json:"created_at_ms"`
	UpdatedAtMS  int64   `json:"updated_at_ms"`
	// IconURL serves the custom logo, the release favicon or the bot's logo
	// (404 when there is none); the version changes when any of them may have.
	IconURL    string `json:"icon_url"`
	CustomLogo bool   `json:"custom_logo"`
	// LogoVariant picks the generated picture shown without an icon.
	LogoVariant int64 `json:"logo_variant"`
	// Sites deployed from a repository: the web unit that builds (and for
	// mode "app", runs) the site, its state and settings.
	AppID    *string `json:"app_id"`
	AppState string  `json:"app_state"`
	// AutoBackup: scheduled backups of a files site (sites with an app unit
	// use the unit's auto_backup).
	AutoBackup     bool   `json:"auto_backup"`
	Framework      string `json:"framework"`
	BuildOutputDir string `json:"build_output_dir"`
	AppPort        int    `json:"app_port"`
	HealthPath     string `json:"health_path"`
	MaxBodyBytes   int64  `json:"max_body_bytes"`
}

func (s *panel) toSite(st domain.Site) siteDTO {
	primary := s.sites.URLOf(st)
	if st.PrimaryDomain != "" {
		primary = s.sites.DomainURL(st.PrimaryDomain)
	}
	return siteDTO{PrimaryURL: primary, ID: st.ID, WorkspaceID: st.WorkspaceID, WorkspaceName: st.WorkspaceName, OwnerID: st.OwnerID, OwnerEmail: st.OwnerEmail,
		BotID: st.BotID, Name: st.Name, Slug: st.Slug, DomainID: st.DomainID, BaseDomain: st.BaseDomain, URL: s.sites.URLOf(st), SPA: st.SPA, CleanURLs: st.CleanURLs,
		Mode: st.Mode, PageTitle: st.PageTitle, PageDescription: st.PageDescription, PageTheme: st.PageTheme, PageAccent: st.PageAccent,
		PageHTML: st.PageHTML, PageCSS: st.PageCSS, WidgetsPublic: st.WidgetsPublic, PageLayout: json.RawMessage(defaultJSON(st.PageLayout)), CurrentRelease: st.CurrentRelease,
		ReleaseBytes: st.ReleaseBytes, Disabled: st.Disabled, Domains: st.Domains, RepoFullName: st.RepoFullName, RepoBranch: st.RepoBranch,
		RepoRoot: st.RepoRoot, CreatedAtMS: st.CreatedAtMS, UpdatedAtMS: st.UpdatedAtMS, CustomLogo: st.LogoUpdatedMS > 0, LogoVariant: st.LogoVariant,
		IconURL: fmt.Sprintf("/api/v1/sites/%s/icon?v=%d-%s", st.ID, st.LogoUpdatedMS, strOr(st.CurrentRelease)),
		AppID:   st.AppID, AppState: st.AppState, Framework: st.Framework, BuildOutputDir: st.BuildOutputDir, AppPort: st.Port(),
		HealthPath: st.HealthPath, MaxBodyBytes: st.MaxBodyBytes, AutoBackup: !st.AutoBackupOff}
}

func strOr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func (s *panel) siteList(list []domain.Site) []siteDTO {
	out := make([]siteDTO, len(list))
	for i, st := range list {
		out[i] = s.toSite(st)
	}
	return out
}

// sitesIn lists a workspace's sites for the administrator workspace view
// (empty when hosting is off).
func (s *panel) sitesIn(c fiber.Ctx, workspaceID string) []siteDTO {
	if !s.sites.Enabled() {
		return []siteDTO{}
	}
	list, err := s.sites.ListWorkspace(c.Context(), currentUser(c), workspaceID)
	if err != nil {
		return []siteDTO{}
	}
	return s.siteList(list)
}

type domainDTO struct {
	Domain          string  `json:"domain"`
	URL             string  `json:"url"`
	Verified        bool    `json:"verified"`
	VerifiedAtMS    *int64  `json:"verified_at_ms"`
	LastCheckedAtMS *int64  `json:"last_checked_at_ms"`
	LastError       *string `json:"last_error"`
	// The verification record for the viewer: their own token on the
	// registrable domain (TXTZone), which proves every subdomain of it.
	// ViaUserDomain: verified through one of a user's domains.
	TXTZone       string `json:"txt_zone"`
	ViaUserDomain bool   `json:"via_user_domain"`
	TXTName       string `json:"txt_name"`
	TXTValue      string `json:"txt_value"`
	// The record that routes visitors: CNAME to a host, or A/AAAA to an
	// address ("" = this server's public address, unknown to the panel).
	RecordType   string `json:"record_type"`
	RecordTarget string `json:"record_target"`
}

func (s *panel) toDomain(d domain.SiteDomain, sd service.SiteDetail) domainDTO {
	zone := service.VerificationZone(d.Domain)
	name, value := service.DomainVerificationRecord(zone, sd.DomainToken)
	kind, target := s.sites.TrafficRecord(sd.Site.Slug, sd.Site.BaseDomain)
	return domainDTO{d.Domain, s.sites.DomainURL(d.Domain), d.VerifiedAtMS != nil, d.VerifiedAtMS, d.LastCheckedAtMS, d.LastError,
		zone, d.UserDomainID != nil, name, value, kind, target}
}

type releaseDTO struct {
	ID          string  `json:"id"`
	Source      string  `json:"source"`
	SourceLabel *string `json:"source_label"`
	SourceRef   *string `json:"source_ref"`
	Files       int     `json:"files"`
	Bytes       int64   `json:"bytes"`
	Actor       *string `json:"actor"`
	Current     bool    `json:"current"`
	CreatedAtMS int64   `json:"created_at_ms"`
}

// baseChoiceDTO is a base domain a site can be placed under.
type baseChoiceDTO struct {
	ID         string `json:"id"`
	Domain     string `json:"domain"`
	Label      string `json:"label"`
	Primary    bool   `json:"primary"`
	ExampleURL string `json:"example_url"`
}

// sitesInfo tells the interface whether hosting is on and how addresses look.
func (s *panel) sitesInfo(c fiber.Ctx) error {
	if !s.sites.Enabled() {
		return c.JSON(fiber.Map{"enabled": false})
	}
	bases, err := s.sites.ServingBaseDomains(c.Context())
	if err != nil {
		return err
	}
	choices := make([]baseChoiceDTO, len(bases))
	for i, b := range bases {
		choices[i] = baseChoiceDTO{b.ID, b.Domain, b.Label, b.Primary, s.sites.SiteURL("example", b.Domain)}
	}
	// The caller's verified domains, offered as further addresses.
	type ownChoiceDTO struct {
		ID         string `json:"id"`
		Domain     string `json:"domain"`
		ExampleURL string `json:"example_url"`
		Default    bool   `json:"default"`
	}
	own := []ownChoiceDTO{}
	if list, err := s.sites.ListUserDomains(c.Context(), currentUser(c)); err == nil {
		for _, d := range list {
			if d.VerifiedAtMS != nil {
				own = append(own, ownChoiceDTO{d.ID, d.Domain, s.sites.DomainURL("example." + d.Domain), d.Default})
			}
		}
	}
	return c.JSON(fiber.Map{"enabled": true, "domain": s.sites.SitesDomain(), "example_url": s.sites.SiteURL("example", ""),
		"domains": choices, "my_domains": own, "max_bytes": s.sites.MaxBytes, "max_domains": service.MaxDomainsPerSite,
		"builds_enabled": s.sites.AppsEnabled(), "apps_enabled": s.sites.RunsApps(), "github": s.deploy != nil && s.deploy.Ready() == nil})
}

func (s *panel) listSites(c fiber.Ctx) error {
	list, err := s.sites.List(c.Context(), currentUser(c))
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{"sites": s.siteList(list)})
}

func (s *panel) createSite(c fiber.Ctx) error {
	var in struct {
		Name        string `json:"name"`
		Slug        string `json:"slug"`
		DomainID    string `json:"domain_id"`
		WorkspaceID string `json:"workspace_id"`
		SPA         bool   `json:"spa"`
		// TemplateID seeds the first release from a site template (see
		// GET /site-templates); omitted or "" creates an empty site.
		TemplateID string `json:"template_id"`
		// UserDomainID also serves the site at <slug>.<one of the caller's
		// verified domains> (GET /me/domains).
		UserDomainID string `json:"user_domain_id"`
	}
	if err := decode(c, &in); err != nil {
		return err
	}
	st, err := s.sites.Create(c.Context(), currentUser(c), service.CreateSiteInput{Name: in.Name, Slug: in.Slug, DomainID: in.DomainID,
		WorkspaceID: in.WorkspaceID, SPA: in.SPA, TemplateID: in.TemplateID, UserDomainID: in.UserDomainID})
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(s.toSite(st))
}

// listSiteTemplates lists the built-in site templates. preview_url renders
// a page in a sandboxed, script-free document the panel UI may frame.
func (s *panel) listSiteTemplates(c fiber.Ctx) error {
	type tplDTO struct {
		sitetemplates.Template
		PreviewURL string `json:"preview_url"`
	}
	list := s.sites.SiteTemplates()
	out := make([]tplDTO, 0, len(list))
	for _, t := range list {
		out = append(out, tplDTO{Template: t, PreviewURL: "/api/v1/site-templates/" + t.ID + "/preview"})
	}
	return c.JSON(fiber.Map{"templates": out})
}

func (s *panel) previewSiteTemplate(c fiber.Ctx) error {
	b, err := s.sites.SiteTemplatePreview(strings.Clone(c.Params("tid")), strings.Clone(c.Query("page")))
	if err != nil {
		return err
	}
	// Template HTML never runs with the panel's origin: the sandbox gives it
	// an opaque origin, and nothing but inline styles and data: images load.
	c.Set("Content-Security-Policy", "sandbox; default-src 'none'; style-src 'unsafe-inline'; img-src data:; frame-ancestors 'self'")
	c.Set("X-Frame-Options", "SAMEORIGIN")
	c.Set(fiber.HeaderCacheControl, "private, max-age=300")
	c.Set(fiber.HeaderContentType, "text/html; charset=utf-8")
	return c.Send(b)
}

func (s *panel) createBotSite(c fiber.Ctx) error {
	botID := strings.Clone(c.Params("id"))
	b, err := s.bots.Authorize(c.Context(), currentUser(c), botID, domain.PermEditFiles)
	if err != nil {
		return err
	}
	var in struct {
		Slug     string `json:"slug"`
		DomainID string `json:"domain_id"`
	}
	if err := decode(c, &in); err != nil {
		return err
	}
	st, err := s.sites.Create(c.Context(), currentUser(c), service.CreateSiteInput{
		Name: b.Name, Slug: in.Slug, DomainID: in.DomainID, WorkspaceID: b.WorkspaceID, BotID: b.ID, Mode: "page",
	})
	if err != nil {
		return err
	}
	d, err := s.sites.Get(c.Context(), currentUser(c), st.ID)
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(s.siteDetailJSON(c, d))
}

func (s *panel) getBotSite(c fiber.Ctx) error {
	d, err := s.sites.GetForBot(c.Context(), currentUser(c), strings.Clone(c.Params("id")))
	if err != nil {
		return err
	}
	return c.JSON(s.siteDetailJSON(c, d))
}

// botWebAddresses lists the addresses an app answers on: for each site it
// serves (or the bot's public page), its verified custom domains, then the
// default address, then domains still waiting for DNS.
func (s *panel) botWebAddresses(c fiber.Ctx) error {
	list, err := s.sites.SitesForBot(c.Context(), currentUser(c), strings.Clone(c.Params("id")))
	if err != nil {
		return err
	}
	type addr struct {
		URL      string `json:"url"`
		Host     string `json:"host"`
		Verified bool   `json:"verified"`
		Default  bool   `json:"default"`
	}
	type siteAddrs struct {
		SiteID    string `json:"site_id"`
		Name      string `json:"name"`
		Disabled  bool   `json:"disabled"`
		Addresses []addr `json:"addresses"`
	}
	host := func(u string) string {
		u = strings.TrimPrefix(strings.TrimPrefix(u, "https://"), "http://")
		return strings.TrimSuffix(u, "/")
	}
	out := make([]siteAddrs, 0, len(list))
	for _, d := range list {
		u := s.sites.URLOf(d.Site)
		x := siteAddrs{SiteID: d.Site.ID, Name: d.Site.Name, Disabled: d.Site.Disabled}
		var pending []addr
		for _, dm := range d.Domains {
			a := addr{s.sites.DomainURL(dm.Domain), dm.Domain, dm.VerifiedAtMS != nil, false}
			if a.Verified {
				x.Addresses = append(x.Addresses, a)
			} else {
				pending = append(pending, a)
			}
		}
		x.Addresses = append(x.Addresses, addr{u, host(u), true, true})
		x.Addresses = append(x.Addresses, pending...)
		out = append(out, x)
	}
	return c.JSON(fiber.Map{"sites": out})
}

// addBotWebAddress gives a container app a web address: a site that
// forwards to it, optionally on one of the caller's domains.
func (s *panel) addBotWebAddress(c fiber.Ctx) error {
	var in struct {
		Slug         string `json:"slug"`
		DomainID     string `json:"domain_id"`
		UserDomainID string `json:"user_domain_id"`
		Port         int    `json:"port"`
		HealthPath   string `json:"health_path"`
	}
	if err := decode(c, &in); err != nil {
		return err
	}
	st, err := s.sites.AddContainerWebAddress(c.Context(), currentUser(c), strings.Clone(c.Params("id")), service.ContainerWebAddressInput{
		Slug: in.Slug, DomainID: in.DomainID, UserDomainID: in.UserDomainID, Port: in.Port, HealthPath: in.HealthPath})
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(s.toSite(st))
}

func (s *panel) getSite(c fiber.Ctx) error {
	d, err := s.sites.Get(c.Context(), currentUser(c), strings.Clone(c.Params("sid")))
	if err != nil {
		return err
	}
	return c.JSON(s.siteDetailJSON(c, d))
}

func (s *panel) siteDetailJSON(c fiber.Ctx, d service.SiteDetail) fiber.Map {
	domains := make([]domainDTO, len(d.Domains))
	for i, x := range d.Domains {
		domains[i] = s.toDomain(x, d)
	}
	releases := make([]releaseDTO, len(d.Releases))
	for i, r := range d.Releases {
		releases[i] = releaseDTO{r.ID, r.Source, r.SourceLabel, r.SourceRef, r.Files, r.Bytes, r.ActorEmail,
			d.Site.CurrentRelease != nil && *d.Site.CurrentRelease == r.ID, r.CreatedAtMS}
	}
	m := fiber.Map{"site": s.toSite(d.Site), "role": d.Role, "domains": domains, "releases": releases,
		"deploy": fiber.Map{"running": d.Job.Running, "last_error": d.Job.LastError, "finished_at_ms": d.Job.FinishedMS}}
	if d.App != nil {
		m["app"] = s.viewBot(c, *d.App)
	}
	if d.Repo != nil {
		m["repo"] = toRepo(*d.Repo)
	}
	return m
}

func (s *panel) patchSite(c fiber.Ctx) error {
	var in struct {
		Name            *string          `json:"name"`
		Slug            *string          `json:"slug"`
		DomainID        *string          `json:"domain_id"`
		SPA             *bool            `json:"spa"`
		CleanURLs       *bool            `json:"clean_urls"`
		WorkspaceID     *string          `json:"workspace_id"`
		Mode            *string          `json:"mode"`
		PageTitle       *string          `json:"page_title"`
		PageDescription *string          `json:"page_description"`
		PageTheme       *string          `json:"page_theme"`
		PageAccent      *string          `json:"page_accent"`
		PageHTML        *string          `json:"page_html"`
		PageCSS         *string          `json:"page_css"`
		WidgetsPublic   *bool            `json:"widgets_public"`
		PageLayout      *json.RawMessage `json:"page_layout"`
		Repo            *struct {
			FullName string `json:"full_name"`
			Branch   string `json:"branch"`
			RootDir  string `json:"root_dir"`
			Clear    bool   `json:"clear"`
		} `json:"repo"`
		BuildOutputDir *string `json:"build_output_dir"`
		AppPort        *int    `json:"app_port"`
		HealthPath     *string `json:"health_path"`
		MaxBodyBytes   *int64  `json:"max_body_bytes"`
	}
	if err := decode(c, &in); err != nil {
		return err
	}
	up := service.UpdateSiteInput{Name: in.Name, Slug: in.Slug, DomainID: in.DomainID, SPA: in.SPA, CleanURLs: in.CleanURLs, WorkspaceID: in.WorkspaceID,
		Mode: in.Mode, PageTitle: in.PageTitle, PageDescription: in.PageDescription, PageTheme: in.PageTheme,
		PageAccent: in.PageAccent, PageHTML: in.PageHTML, PageCSS: in.PageCSS, WidgetsPublic: in.WidgetsPublic, PageLayout: in.PageLayout,
		OutputDir: in.BuildOutputDir, AppPort: in.AppPort, HealthPath: in.HealthPath, MaxBodyBytes: in.MaxBodyBytes}
	if in.Repo != nil {
		up.Repo = &service.RepoInput{FullName: in.Repo.FullName, Branch: in.Repo.Branch, RootDir: in.Repo.RootDir, Clear: in.Repo.Clear}
	}
	if _, err := s.sites.Update(c.Context(), currentUser(c), strings.Clone(c.Params("sid")), up); err != nil {
		return err
	}
	return s.getSite(c)
}

func (s *panel) deleteSite(c fiber.Ctx) error {
	if err := s.sites.Delete(c.Context(), currentUser(c), strings.Clone(c.Params("sid"))); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// uploadSite publishes a ZIP archive (the raw request body) as a new release.
func (s *panel) uploadSite(c fiber.Ctx) error {
	if err := s.checkLength(c); err != nil {
		return err
	}
	r, err := s.sites.Upload(c.Context(), currentUser(c), strings.Clone(c.Params("sid")), bodyReader(c))
	if err != nil {
		return mapFSError(err)
	}
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{"release": r.ID, "files": r.Files, "bytes": r.Bytes})
}

func (s *panel) deploySite(c fiber.Ctx) error {
	var in struct {
		SHA string `json:"sha"` // a commit to deploy again (rollback); "" = the branch head
	}
	if len(c.Body()) > 0 {
		if err := decode(c, &in); err != nil {
			return err
		}
	}
	if err := s.sites.DeployLatest(c.Context(), currentUser(c), strings.Clone(c.Params("sid")), in.SHA); err != nil {
		return err
	}
	return c.Status(fiber.StatusAccepted).JSON(fiber.Map{"status": "queued"})
}

func (s *panel) activateRelease(c fiber.Ctx) error {
	if err := s.sites.Activate(c.Context(), currentUser(c), strings.Clone(c.Params("sid")), strings.Clone(c.Params("rid"))); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (s *panel) addSiteDomain(c fiber.Ctx) error {
	var in struct {
		Domain string `json:"domain"`
	}
	if err := decode(c, &in); err != nil {
		return err
	}
	id := strings.Clone(c.Params("sid"))
	d, err := s.sites.AddDomain(c.Context(), currentUser(c), id, in.Domain)
	if err != nil {
		return err
	}
	st, err := s.sites.Get(c.Context(), currentUser(c), id)
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(s.toDomain(d, st))
}

func (s *panel) verifySiteDomain(c fiber.Ctx) error {
	id := strings.Clone(c.Params("sid"))
	d, err := s.sites.VerifyDomain(c.Context(), currentUser(c), id, strings.Clone(c.Params("domain")))
	if err != nil {
		return err
	}
	st, err := s.sites.Get(c.Context(), currentUser(c), id)
	if err != nil {
		return err
	}
	return c.JSON(s.toDomain(d, st))
}

func (s *panel) removeSiteDomain(c fiber.Ctx) error {
	if err := s.sites.RemoveDomain(c.Context(), currentUser(c), strings.Clone(c.Params("sid")), strings.Clone(c.Params("domain"))); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (s *panel) adminListSites(c fiber.Ctx) error {
	list, err := s.sites.ListAll(c.Context(), currentUser(c))
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{"sites": s.siteList(list)})
}

func (s *panel) adminPatchSite(c fiber.Ctx) error {
	var in struct {
		Disabled *bool `json:"disabled"`
	}
	if err := decode(c, &in); err != nil {
		return err
	}
	if in.Disabled == nil {
		return domain.Invalid("nothing to change")
	}
	if err := s.sites.SetDisabled(c.Context(), currentUser(c), strings.Clone(c.Params("sid")), *in.Disabled); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// baseDomainDTO is a base domain as administrators see it, with the DNS
// records that make it work.
type baseDomainDTO struct {
	ID              string  `json:"id"`
	Domain          string  `json:"domain"`
	Label           string  `json:"label"`
	Enabled         bool    `json:"enabled"`
	Primary         bool    `json:"primary"`
	FromConfig      bool    `json:"from_config"`
	Serving         bool    `json:"serving"`
	Verified        bool    `json:"verified"`
	VerifiedAtMS    *int64  `json:"verified_at_ms"`
	LastCheckedAtMS *int64  `json:"last_checked_at_ms"`
	LastError       *string `json:"last_error"`
	DNSTarget       string  `json:"dns_target"`
	Sites           int     `json:"sites"`
	ExampleURL      string  `json:"example_url"`
	TXTName         string  `json:"txt_name"`
	TXTValue        string  `json:"txt_value"`
	// The record that routes visitors for the domain and *.domain: CNAME to
	// a host, or A/AAAA to an address ("" = this server's public address).
	RecordType   string `json:"record_type"`
	RecordTarget string `json:"record_target"`
	CreatedAtMS  int64  `json:"created_at_ms"`
}

func (s *panel) toBaseDomain(b domain.SiteBaseDomain) baseDomainDTO {
	name, value := service.BaseDomainVerificationRecord(b)
	kind, target := s.sites.BaseDomainRecord(b)
	return baseDomainDTO{ID: b.ID, Domain: b.Domain, Label: b.Label, Enabled: b.Enabled, Primary: b.Primary, FromConfig: b.FromConfig,
		Serving: b.Serving(), Verified: b.VerifiedAtMS != nil, VerifiedAtMS: b.VerifiedAtMS, LastCheckedAtMS: b.LastCheckedAtMS,
		LastError: b.LastError, DNSTarget: b.DNSTarget, Sites: b.Sites, ExampleURL: s.sites.SiteURL("example", b.Domain),
		TXTName: name, TXTValue: value, RecordType: kind, RecordTarget: target, CreatedAtMS: b.CreatedAtMS}
}

func (s *panel) adminListBaseDomains(c fiber.Ctx) error {
	list, err := s.sites.ListBaseDomains(c.Context(), currentUser(c))
	if err != nil {
		return err
	}
	out := make([]baseDomainDTO, len(list))
	for i, b := range list {
		out[i] = s.toBaseDomain(b)
	}
	return c.JSON(fiber.Map{"domains": out})
}

func (s *panel) adminAddBaseDomain(c fiber.Ctx) error {
	var in struct {
		Domain    string `json:"domain"`
		Label     string `json:"label"`
		DNSTarget string `json:"dns_target"`
	}
	if err := decode(c, &in); err != nil {
		return err
	}
	b, err := s.sites.AddBaseDomain(c.Context(), currentUser(c), service.BaseDomainInput{Domain: in.Domain, Label: in.Label, DNSTarget: in.DNSTarget})
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(s.toBaseDomain(b))
}

func (s *panel) adminVerifyBaseDomain(c fiber.Ctx) error {
	b, err := s.sites.VerifyBaseDomain(c.Context(), currentUser(c), strings.Clone(c.Params("domain")))
	if err != nil {
		return err
	}
	return c.JSON(s.toBaseDomain(b))
}

func (s *panel) adminPatchBaseDomain(c fiber.Ctx) error {
	var in struct {
		Enabled   *bool   `json:"enabled"`
		Primary   *bool   `json:"primary"`
		Label     *string `json:"label"`
		DNSTarget *string `json:"dns_target"`
	}
	if err := decode(c, &in); err != nil {
		return err
	}
	b, err := s.sites.UpdateBaseDomain(c.Context(), currentUser(c), strings.Clone(c.Params("domain")),
		service.BaseDomainUpdate{Enabled: in.Enabled, Primary: in.Primary, Label: in.Label, DNSTarget: in.DNSTarget})
	if err != nil {
		return err
	}
	return c.JSON(s.toBaseDomain(b))
}

func (s *panel) adminMoveBaseDomainSites(c fiber.Ctx) error {
	var in struct {
		To string `json:"to"`
	}
	if err := decode(c, &in); err != nil {
		return err
	}
	n, err := s.sites.MoveBaseDomainSites(c.Context(), currentUser(c), strings.Clone(c.Params("domain")), in.To)
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{"moved": n})
}

func (s *panel) adminDeleteBaseDomain(c fiber.Ctx) error {
	if err := s.sites.DeleteBaseDomain(c.Context(), currentUser(c), strings.Clone(c.Params("domain"))); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// sitePresets lists the frameworks sites can be built or run with.
func (s *panel) sitePresets(c fiber.Ctx) error {
	return c.JSON(fiber.Map{"presets": reposcan.WebPresets(), "public_build_prefixes": runner.PublicBuildPrefixes()})
}

// analyzeSite suggests a site type and framework for a repository.
func (s *panel) analyzeSite(c fiber.Ctx) error {
	var in struct {
		Repo    string `json:"repo"`
		Branch  string `json:"branch"`
		RootDir string `json:"root_dir"`
	}
	if err := decode(c, &in); err != nil {
		return err
	}
	if s.deploy == nil {
		return domain.Invalid("GitHub is not configured on this panel")
	}
	a, err := s.deploy.AnalyzeWeb(c.Context(), currentUser(c), service.AnalyzeInput{Repo: in.Repo, Branch: in.Branch, RootDir: in.RootDir})
	if err != nil {
		return err
	}
	return c.JSON(a)
}

// createBuiltSite makes a site deployed from a GitHub repository.
func (s *panel) createBuiltSite(c fiber.Ctx) error {
	var in struct {
		Name        string `json:"name"`
		Slug        string `json:"slug"`
		DomainID    string `json:"domain_id"`
		WorkspaceID string `json:"workspace_id"`
		// UserDomainID: also serve at <slug>.<one of the caller's domains>.
		UserDomainID string `json:"user_domain_id"`
		Kind         string `json:"kind"`
		Framework    string `json:"framework"`
		Repo         struct {
			FullName   string `json:"full_name"`
			Branch     string `json:"branch"`
			RootDir    string `json:"root_dir"`
			AutoDeploy bool   `json:"auto_deploy"`
		} `json:"repo"`
		Runtime        string            `json:"runtime"`
		BuildCommand   string            `json:"build_command"`
		OutputDir      string            `json:"output_dir"`
		SPA            bool              `json:"spa"`
		Argv           []string          `json:"argv"`
		Port           int               `json:"port"`
		HealthPath     string            `json:"health_path"`
		ReleaseCommand string            `json:"release_command"`
		MemoryBytes    int64             `json:"memory_bytes"`
		NanoCPUs       int64             `json:"nano_cpus"`
		MaxBodyBytes   int64             `json:"max_body_bytes"`
		Env            map[string]string `json:"env"`
		Addons         []addonIn         `json:"addons"`
	}
	if err := decode(c, &in); err != nil {
		return err
	}
	var addons []service.AddonInput
	for _, a := range in.Addons {
		addons = append(addons, serviceAddon(a))
	}
	st, err := s.sites.CreateBuilt(c.Context(), currentUser(c), service.CreateBuiltSiteInput{
		Name: in.Name, Slug: in.Slug, DomainID: in.DomainID, WorkspaceID: in.WorkspaceID, UserDomainID: in.UserDomainID, Kind: in.Kind, Framework: in.Framework,
		Repo:    service.ConfigureInput{FullName: in.Repo.FullName, Branch: in.Repo.Branch, RootDir: in.Repo.RootDir, AutoDeploy: in.Repo.AutoDeploy},
		Runtime: in.Runtime, BuildCommand: in.BuildCommand, OutputDir: in.OutputDir, SPA: in.SPA, Argv: in.Argv, Port: in.Port,
		HealthPath: in.HealthPath, ReleaseCommand: in.ReleaseCommand, MemoryBytes: in.MemoryBytes, NanoCPUs: in.NanoCPUs,
		MaxBodyBytes: in.MaxBodyBytes, Env: in.Env, Addons: addons,
	})
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(s.toSite(st))
}

// siteForApp resolves a web unit to its site (links in notifications).
func (s *panel) siteForApp(c fiber.Ctx) error {
	st, err := s.sites.ForApp(c.Context(), currentUser(c), strings.Clone(c.Params("id")))
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{"site_id": st.ID})
}

// defaultJSON returns a stored JSON document, or {} when it is empty.
func defaultJSON(s string) string {
	if s == "" {
		return "{}"
	}
	return s
}
