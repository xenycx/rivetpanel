package domain

// Site is a website served by the sites listener. A static site serves
// exactly one immutable release (CurrentRelease) at a time; an app site
// (Mode SiteModeApp) is proxied to the container of its web unit (AppID).
type Site struct {
	ID              string
	WorkspaceID     string
	OwnerID         string
	BotID           *string // set when this is the public page for a Discord bot
	Name            string
	Slug            string  // unique per base domain
	DomainID        *string // base domain the slug lives under (nil only before start-up assigns one)
	SPA             bool    // unknown paths serve /index.html (client-side routing)
	CleanURLs       bool    // /about serves about.html or about/index.html
	Mode            string  // page | files | app
	PageTitle       string
	PageDescription string
	PageTheme       string // midnight | daylight | system
	PageAccent      string // validated #rrggbb
	PageHTML        string // trusted author HTML, served only on the sites origin
	PageCSS         string // scoped by origin, never injected into the panel
	WidgetsPublic   bool   // explicit opt-in: declarative bot widgets are public
	PageLayout      string // JSON PageLayout ("{}" = defaults)
	CurrentRelease  *string
	Disabled        bool // suspended by an administrator
	RepoFullName    *string
	RepoBranch      *string
	RepoRoot        string
	RepoTokenUser   *string // whose GitHub token deploys the repository
	CreatedAtMS     int64
	UpdatedAtMS     int64
	LogoUpdatedMS   int64 // when a custom logo was set (0 = none)
	LogoVariant     int64 // which generated picture is shown without a logo (0 = the original)
	// AutoBackupOff stops scheduled backups of a files site (sites with an
	// app unit use the unit's own switch).
	AutoBackupOff bool

	// AppID is the web unit (a bots row of KindWeb) that builds the site from
	// its repository and, for app sites, runs it. Nil for uploaded sites.
	AppID          *string
	Framework      string // preset id the site was created from (informational)
	BuildOutputDir string // static builds: the directory published as a release
	AppPort        int    // app sites: the port the app listens on (0 = default)
	HealthPath     string // app sites: path probed before traffic is sent
	MaxBodyBytes   int64  // app sites: request body limit (0 = panel default)

	// Filled by listing queries.
	OwnerEmail    string
	WorkspaceName string
	BaseDomain    string // host of DomainID ("" when unassigned)
	Domains       int
	PrimaryDomain string // first verified custom domain ("" = none)
	ReleaseBytes  int64  // size of the current release
	AppState      string // observed state of the web unit ("" without one)
}

// Site modes.
const (
	SiteModePage  = "page"  // a generated bot page
	SiteModeFiles = "files" // static files (uploaded, edited, or built)
	SiteModeApp   = "app"   // a running web app behind the sites listener
)

// DefaultAppPort is the port an app site listens on when none is set ($PORT).
const DefaultAppPort = 3000

// Port returns the port the app listens on.
func (s Site) Port() int {
	if s.AppPort > 0 {
		return s.AppPort
	}
	return DefaultAppPort
}

// Built reports whether the site's files come from a build of its web unit.
func (s Site) Built() bool { return s.AppID != nil && s.Mode == SiteModeFiles }

// SiteRelease is one deployed, immutable set of files.
type SiteRelease struct {
	ID          string
	SiteID      string
	Source      string // upload | github
	SourceLabel *string
	Files       int
	Bytes       int64
	ActorID     *string
	ActorEmail  *string
	SourceRef   *string // commit the release was built from
	CreatedAtMS int64
}

// SiteDomain is a custom host name attached to a site. It is served only
// once VerifiedAtMS is set (DNS TXT ownership proof).
type SiteDomain struct {
	Domain          string
	SiteID          string
	Token           string
	VerifiedAtMS    *int64
	LastCheckedAtMS *int64
	LastError       *string
	CreatedAtMS     int64
	// UserDomainID is the user domain that proved this one (nil: its own
	// per-domain TXT record).
	UserDomainID *string
}

// UserDomain is a domain a user has proven they control with a TXT record
// holding their token. Once verified it covers the domain and every name
// below it, for any site the user adds a custom domain to.
type UserDomain struct {
	ID              string
	UserID          string
	Domain          string
	VerifiedAtMS    *int64
	LastCheckedAtMS *int64
	LastError       *string
	CreatedAtMS     int64
	// Default: preselected when the user creates a site.
	Default bool
}

// UserDomainUse is a site address a user domain verified.
type UserDomainUse struct {
	Domain   string
	SiteID   string
	SiteName string
}

// SiteBaseDomain is a domain every site may live under: a site is served at
// <slug>.<domain>. Domains listed in the configuration are trusted; any other
// is served only once a DNS TXT record proves the administrator controls it.
type SiteBaseDomain struct {
	ID              string
	Domain          string
	Enabled         bool
	Primary         bool   // the default for new sites
	Label           string // display name
	DNSTarget       string // optional host name or address shown in DNS instructions
	FromConfig      bool   // listed in RIVET_SITES_BASE_URL or RIVET_SITES_DOMAINS
	Token           string
	VerifiedAtMS    *int64
	LastCheckedAtMS *int64
	LastError       *string
	CreatedAtMS     int64
	UpdatedAtMS     int64

	Sites int // filled by listing queries
}

// Serving reports whether sites under the domain are served.
func (d SiteBaseDomain) Serving() bool { return d.Enabled && d.VerifiedAtMS != nil }

// SiteRouteTable is everything the sites listener needs to map a host name to
// a site: slug routes per base domain, verified custom domains, and the base
// domains being served.
type SiteRouteTable struct {
	BySlug   map[string]SiteRoute // key: SlugKey(domainID, slug)
	ByDomain map[string]SiteRoute // verified custom domains
	Bases    []SiteBaseDomain     // enabled and verified
}

// SlugKey is the BySlug key of a slug under a base domain.
func SlugKey(domainID, slug string) string { return domainID + "\x00" + slug }

// SiteRoute is what the sites listener needs to serve one host name.
type SiteRoute struct {
	SiteID    string
	Release   string
	SPA       bool
	CleanURLs bool
	Disabled  bool
	Mode      string

	// App sites: the web unit, its container and state, where it listens and
	// the request body limit.
	AppID       string
	ContainerID string
	AppState    string
	AppPort     int
	MaxBody     int64
}

// PublicSitePage is the deliberately small, public view used by the separate
// sites listener. It contains no owner identity, console output, environment,
// raw events, command names, or private analytics.
type PublicSitePage struct {
	SiteID, BotID, BotName, DiscordUsername, DiscordAvatarURL string
	Title, Description, Theme, Accent, HTML, CSS              string
	WidgetsPublic                                             bool
	Layout                                                    PageLayout
	Widgets                                                   []BotWidget
}

// SiteBackup is an archive of a files site's serving release.
type SiteBackup struct {
	ID          string
	SiteID      string
	Kind        string // auto | manual
	ReleaseID   string
	Label       *string
	Files       int
	Bytes       int64
	SHA256      string
	CreatedBy   *string
	CreatedAtMS int64
}

// BacksUpFiles reports whether a site's backups are archives of its releases
// (an uploaded or edited files site). Sites with an app unit are backed up
// as that app; generated bot pages have nothing of their own to back up.
func (s Site) BacksUpFiles() bool { return s.Mode == SiteModeFiles && s.AppID == nil }
