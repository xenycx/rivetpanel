package domain

import (
	"slices"
	"strings"

	"github.com/xenycx/rivetpanel/internal/lazyre"
)

// Panel permissions. A user's role grants a set of these; they are checked by
// the API (route middleware) and, for bot access, by BotService itself, so a
// permission missing from a role is refused on the server, not only hidden in
// the interface. The built-in administrator role holds every permission.
const (
	// Resource permissions: what an account may do with its own (or shared)
	// bots, servers, sites and workspaces. The built-in user role has all of
	// them; a custom role may leave some out.
	PermBotsCreate       = "bots.create"
	PermBotsDelete       = "bots.delete"
	PermBotsConsole      = "bots.console"
	PermBotsPower        = "bots.power"
	PermBotsFiles        = "bots.files"
	PermBotsEnv          = "bots.env"
	PermBotsConfigure    = "bots.configure"
	PermBotsBackups      = "bots.backups"
	PermBotsDeploy       = "bots.deploy"
	PermBotsShare        = "bots.share"
	PermSitesCreate      = "sites.create"
	PermWorkspacesCreate = "workspaces.create"
	PermWorkspacesRename = "workspaces.rename"
	PermAPIKeys          = "api_keys.manage"
	PermAIUse            = "ai.use"
	PermTicketsCreate    = "tickets.create"

	// Administration permissions: parts of the administration area a custom
	// role may delegate. Built-in administrators always have them.
	PermUsersView        = "users.view"
	PermUsersManage      = "users.manage"
	PermRolesManage      = "roles.manage"
	PermNodesManage      = "nodes.manage"
	PermBlueprintsManage = "blueprints.manage"
	PermAllocations      = "allocations.manage"
	PermSettingsManage   = "settings.manage"
	PermMailAnnounce     = "mail.announce"
	PermAIManage         = "ai.manage"
	PermSitesManage      = "sites.manage"
	PermWorkspacesView   = "workspaces.view"
	PermWorkspacesManage = "workspaces.manage"
	PermSystemView       = "system.view"
	PermHostFiles        = "host.files"
	PermTicketsViewAll   = "tickets.view_all"
	PermTicketsManage    = "tickets.manage"
	PermKBManage         = "kb.manage"
	PermStatusManage     = "status.manage"
	PermAnalyticsView    = "analytics.view"
	PermExtensionsManage = "extensions.manage"
	PermBillingManage    = "billing.manage"
	PermMailbox          = "mailbox.use"
)

// PermissionInfo describes one permission for the roles editor.
type PermissionInfo struct {
	Name        string `json:"name"`
	Group       string `json:"group"` // resources | administration
	Label       string `json:"label"`
	Description string `json:"description"`
}

// Permissions is the catalog, in display order.
var Permissions = []PermissionInfo{
	{PermBotsCreate, "resources", "Create bots and servers", "Create bots and game servers in workspaces the account may create in."},
	{PermBotsDelete, "resources", "Delete bots and servers", "Delete bots and servers the account owns or administers."},
	{PermBotsConsole, "resources", "View console", "Read console output and logs."},
	{PermBotsPower, "resources", "Power and console input", "Start, stop, restart and kill; send console input and commands."},
	{PermBotsFiles, "resources", "Files", "File manager, SFTP, packages and AI file changes."},
	{PermBotsEnv, "resources", "Environment variables", "Read and change environment variables."},
	{PermBotsConfigure, "resources", "Configuration and startup", "A bot's Configuration tab: runtime, start command, build command and auto-restart, on own bots, full-access shares and shares that tick Configuration, without console, power, files or variables."},
	{PermBotsBackups, "resources", "Backups", "Create, restore, verify and delete backups."},
	{PermBotsDeploy, "resources", "Deployments", "Link GitHub repositories, deploy, publish and push."},
	{PermBotsShare, "resources", "Sharing", "Share apps with other accounts, invitations and ownership transfer."},
	{PermSitesCreate, "resources", "Create sites", "Create static sites."},
	{PermWorkspacesCreate, "resources", "Create workspaces", "Create team workspaces."},
	{PermWorkspacesRename, "resources", "Rename workspaces", "Rename workspaces where the account is a workspace owner or admin, including the personal workspace."},
	{PermAPIKeys, "resources", "API keys and tokens", "Create SFTP API keys, automation tokens and API clients."},
	{PermAIUse, "resources", "AI assistant", "Use the AI assistant."},
	{PermTicketsCreate, "resources", "Support tickets", "Open support tickets and reply to the account's own tickets."},

	{PermUsersView, "administration", "View accounts", "List accounts and open an account's details."},
	{PermUsersManage, "administration", "Manage accounts", "Create, enable and disable accounts, assign roles they hold themselves, verify email addresses and send account invitations."},
	{PermRolesManage, "administration", "Manage roles", "Create, change and delete custom roles (only with permissions they hold themselves)."},
	{PermNodesManage, "administration", "Nodes", "Locations, node enrollment, certificates and node settings; placing apps on nodes."},
	{PermBlueprintsManage, "administration", "Server types", "Import, enable, disable and delete game server blueprints."},
	{PermAllocations, "administration", "Allocations", "Create, change and delete port allocations."},
	{PermSettingsManage, "administration", "Panel settings", "Panel address, sign-in providers, registration, email and the unverified-account policy."},
	{PermMailAnnounce, "administration", "Announcements", "Send announcements to accounts by email."},
	{PermAIManage, "administration", "AI providers", "AI provider profiles and web search settings."},
	{PermSitesManage, "administration", "Sites and domains", "Every site, site base domains and disabling sites."},
	{PermWorkspacesView, "administration", "View workspaces", "List every workspace and read its details."},
	{PermWorkspacesManage, "administration", "Manage workspaces", "Rename and delete any workspace and manage its members from Administration → Workspaces. Limits stay with built-in administrators and node placement with node managers."},
	{PermSystemView, "administration", "Host and diagnostics", "Host monitoring, panel logs and the diagnostics report."},
	{PermHostFiles, "administration", "Host files and disk space", "Browse, read, edit and delete any file on the panel's host (when the host file system is mounted), run the Docker image cleanup and let the AI assistant delete what takes space after approval. System folders, Docker's data and folders running containers use stay protected."},
	{PermTicketsViewAll, "administration", "View all tickets", "Read every support ticket, including internal staff notes."},
	{PermTicketsManage, "administration", "Answer tickets", "Read and answer every support ticket, write internal notes, change status and priority, and assign tickets."},
	{PermKBManage, "administration", "Knowledgebase", "Write, publish and delete help articles and categories, and choose whether the help center is public."},
	{PermStatusManage, "administration", "Status page", "Configure the public status page, its components, incidents and scheduled maintenance."},
	{PermExtensionsManage, "administration", "Extensions", "Turn installed extensions on and off, change their settings and see their status. Installing extensions, granting their capabilities and trusting publisher keys stay with built-in administrators."},
	{PermBillingManage, "administration", "Billing", "Plans, payment providers (TBC, Bank of Georgia, bank transfer), every workspace's subscription, invoices, refunds and billing settings."},
	{PermMailbox, "administration", "Mailbox", "Read the email sent to the panel's mailbox addresses (such as support@) and reply or write from them."},
	{PermAnalyticsView, "administration", "Usage analytics", "Panel-wide usage analytics: accounts, apps, resource use, deployments, backups and top consumers (nodes only with Nodes, tickets only with ticket access)."},
}

// ValidPermission reports whether p is in the catalog or is the permission
// of a well-formed extension id (see ExtensionPermission). An extension
// permission stays valid whether or not that extension is installed, so a
// stored role never becomes invalid; uninstalling an extension removes its
// permission from every role (sqlite DeleteExtension).
func ValidPermission(p string) bool {
	for _, x := range Permissions {
		if x.Name == p {
			return true
		}
	}
	_, ok := ExtensionOfPermission(p)
	return ok
}

// ExtensionPermPrefix starts the per-extension permissions ("ext:<id>").
//
// Holding ext:<id> lets an account see and use the pages and routes that
// extension marks with "perm": "extension" in its manifest. Extension
// permissions are resource permissions: they do not open the administration
// area, do not make an account outrank another one and are not part of the
// built-in User role's defaults. They are not in the fixed catalog
// (Permissions); the roles editor lists one per installed extension, under
// its own "extensions" heading. Built-in administrators hold every one, and a
// delegated role manager may only grant those they hold, as for any other
// permission.
const ExtensionPermPrefix = "ext:"

// PermGroupExtensions is the catalog group of the per-extension permissions
// the roles editor lists.
const PermGroupExtensions = "extensions"

var extensionIDRe = lazyre.New(`^[a-z0-9]+(?:[.-][a-z0-9]+)+$`)

// ValidExtensionID reports whether id is a well-formed extension id:
// reverse-DNS style, lower case, at most 64 characters (dev.example.tool).
func ValidExtensionID(id string) bool {
	return len(id) <= 64 && extensionIDRe.MatchString(id)
}

// ExtensionPermission is the permission to use extension id's pages.
func ExtensionPermission(id string) string { return ExtensionPermPrefix + id }

// ExtensionOfPermission returns the extension id of an extension permission.
func ExtensionOfPermission(p string) (string, bool) {
	id, ok := strings.CutPrefix(p, ExtensionPermPrefix)
	if !ok || !ValidExtensionID(id) {
		return "", false
	}
	return id, true
}

// DefaultUserPermissions is the factory default of the built-in User role:
// every resource permission in the catalog and nothing in the administration
// area (the behaviour regular accounts had before roles existed). From
// migration 0057 on, the role's stored permission list is what accounts with
// it get; this list seeded that row and is what "Restore defaults" restores.
// Migration 0057 spells the list out literally, and a test keeps the two equal.
func DefaultUserPermissions() []string {
	var out []string
	for _, x := range Permissions {
		if x.Group == "resources" {
			out = append(out, x.Name)
		}
	}
	return out
}

// AllPermissions is every permission in the catalog.
func AllPermissions() []string {
	out := make([]string, len(Permissions))
	for i, x := range Permissions {
		out[i] = x.Name
	}
	return out
}

// Role is a named set of permissions. System roles ("admin" and "user") are
// seeded, map to users.role and cannot be deleted or renamed. The
// administrator role holds every permission and cannot be changed; the
// permissions of the built-in User role and of custom roles are stored and
// editable.
type Role struct {
	ID          string
	Name        string
	Description string
	Permissions []string
	System      bool
	// Editable is false only for the administrator role.
	Editable    bool
	Users       int // accounts holding it (listing only)
	CreatedAtMS int64
	UpdatedAtMS int64
}

// System role ids (equal to the users.role values).
const (
	SystemRoleAdmin = RoleAdmin
	SystemRoleUser  = RoleUser
)

// botPermBits maps the per-bot permission bits to the role permission that
// must also be held.
var botPermBits = []struct {
	bit  int
	perm string
}{
	{PermViewConsole, PermBotsConsole},
	{PermPower, PermBotsPower},
	{PermEditFiles, PermBotsFiles},
	{PermManageEnv, PermBotsEnv},
}

// MaskBotPerms removes from a per-bot permission mask the bits the user's
// role does not allow. PermFullAdmin is expanded first, so a role without
// file access cannot regain it through a full-access sub-user grant.
func (u User) MaskBotPerms(mask int) int {
	if u.IsAdmin() {
		return mask
	}
	full := mask&PermFullAdmin != 0
	configure := full || mask&PermConfigure != 0
	mask &^= PermConfigure
	if full {
		mask = PermAll
	}
	for _, b := range botPermBits {
		if !u.Can(b.perm) {
			mask &^= b.bit
		}
	}
	if mask != PermAll {
		mask &^= PermFullAdmin
		// A Configuration grant, or full access the role trimmed, keeps a
		// bot's startup configuration when the role allows that.
		if configure && u.CanConfigure() {
			mask |= PermConfigure
		}
	}
	return mask
}

// CanConfigure reports whether the role allows a bot's startup
// configuration: bots.configure, or all four per-bot permissions (which
// always gave full access, and with it the configuration).
func (u User) CanConfigure() bool {
	if u.Can(PermBotsConfigure) {
		return true
	}
	for _, b := range botPermBits {
		if !u.Can(b.perm) {
			return false
		}
	}
	return true
}

// CanBotBit reports whether the role allows a single per-bot permission bit
// (any bit not mapped to a role permission is allowed).
func (u User) CanBotBit(bit int) bool {
	if u.IsAdmin() {
		return true
	}
	for _, b := range botPermBits {
		if bit&b.bit != 0 && !u.Can(b.perm) {
			return false
		}
	}
	return true
}

// Can reports whether the account holds permission p: administrators hold
// everything; otherwise the custom role (or the built-in user role) decides,
// minus anything the unverified-email policy withholds.
func (u User) Can(p string) bool {
	if u.Client != nil && !slices.Contains(u.Client.Permissions, p) {
		return false
	}
	if u.Role == RoleAdmin {
		return true
	}
	if slices.Contains(u.Withheld, p) {
		return false
	}
	return slices.Contains(u.RolePermissions(), p)
}

// RolePermissions is what the account's role grants, before the
// unverified-email policy: everything for administrators, otherwise the
// stored list of the account's role (custom or the built-in User role). A
// User built in memory, whose role was never read from the store, gets the
// factory defaults of the built-in User role.
func (u User) RolePermissions() []string {
	if u.Role == RoleAdmin {
		return AllPermissions()
	}
	if u.RoleID == "" && !u.PermissionsLoaded {
		return DefaultUserPermissions()
	}
	return u.CustomPermissions
}

// EffectivePermissions is the list of permissions Can grants, in catalog
// order, followed by the extension permissions the role grants (an
// administrator's are implied, not listed: they hold every one).
func (u User) EffectivePermissions() []string {
	var out []string
	for _, p := range AllPermissions() {
		if u.Can(p) {
			out = append(out, p)
		}
	}
	if u.Role != RoleAdmin {
		for _, p := range u.RolePermissions() {
			if _, ok := ExtensionOfPermission(p); ok && u.Can(p) && !slices.Contains(out, p) {
				out = append(out, p)
			}
		}
	}
	return out
}

// HasAnyAdminPermission reports whether the account may open some part of
// the administration area.
func (u User) HasAnyAdminPermission() bool {
	for _, x := range Permissions {
		if x.Group == "administration" && u.Can(x.Name) {
			return true
		}
	}
	return false
}

// BotBitDenied is the permission error for a per-bot bit the role does not
// allow, or nil.
func (u User) BotBitDenied(bit int) error {
	if u.IsAdmin() {
		return nil
	}
	for _, b := range botPermBits {
		if bit&b.bit != 0 && !u.Can(b.perm) {
			return Denied(u, b.perm)
		}
	}
	return nil
}
