// Package config defines the typed configuration, its loaders and validation.
package config

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// Config is the single source of truth for every setting.
type Config struct {
	DataDir  string   `koanf:"data_dir" yaml:"data_dir"` // Directory for the default sqlite database and per-tenant database files.
	Database Database `koanf:"database" yaml:"database"` // Store selection.
	Log      Log      `koanf:"log" yaml:"log"`           // Logging.
	Auth     Auth     `koanf:"auth" yaml:"auth"`         // Authentication.
	Tenancy  Tenancy  `koanf:"tenancy" yaml:"tenancy"`   // Tenant derivation.
	Access   Access   `koanf:"access" yaml:"access"`     // Role groups; a tenant's own access block overrides it when non-empty.
	Local    Local    `koanf:"local" yaml:"local"`       // Local command identity.
	Remote   Remote   `koanf:"remote" yaml:"remote"`     // Remote instance.
	Server   Server   `koanf:"server" yaml:"server"`     // HTTP server.
	UI       UI       `koanf:"ui" yaml:"ui"`             // Web UI.
	Views    Views    `koanf:"views" yaml:"views"`       // View-model listener.
	RAG      RAG      `koanf:"rag" yaml:"rag"`           // any-rag push target.
	Notify   Notify   `koanf:"notify" yaml:"notify"`     // Wake target of spec subscriptions.
	Issues   Issues   `koanf:"issues" yaml:"issues"`     // One-way labels on linked issues.
	Update   Update   `koanf:"update" yaml:"update"`     // Updates of the program.
}

// ErrInvalid marks an error caused by invalid configuration; the CLI maps it to
// the config exit code (78) wherever it surfaces.
var ErrInvalid = errors.New("invalid config")

// Database selects the store: sqlite or postgres.
type Database struct {
	Driver string `koanf:"driver" yaml:"driver"` // Store backend: sqlite or postgres.
	URL    string `koanf:"url" yaml:"url"`       // Database URL; a sqlite file: URL or a postgres:// URL.

	UnsafeAllowNewerSchema bool `koanf:"unsafe_allow_newer_schema" yaml:"unsafe_allow_newer_schema"` // Unsafe: start on a database that a newer release has migrated, which may damage data. Off, such a start fails.
}

// Log configures the stderr logger.
type Log struct {
	Level  string `koanf:"level" yaml:"level"`   // Log level: debug, info, warn or error.
	Format string `koanf:"format" yaml:"format"` // Log format: text or json.
}

// Auth configures OIDC and claim mapping.
type Auth struct {
	OIDC   OIDC   `koanf:"oidc" yaml:"oidc"`     // OIDC identity provider.
	Claims Claims `koanf:"claims" yaml:"claims"` // Claim mapping.

	AgentClients       map[string]string `koanf:"agent_clients" yaml:"agent_clients"`               // Token clients (the azp claim) that act for an agent, to a display name; their requests must carry X-Any-Sdd-Agent and may name their session in the auth.agent_session_header header, so that a wake receiver can reach it. Both headers are ignored on any other token's requests.
	AgentApprovalGroup string            `koanf:"agent_approval_group" yaml:"agent_approval_group"` // Token group (after auth.claims mapping) whose agents may approve or reject a spec, on top of the approve role; empty means no agent may. Only clients listed in auth.agent_clients count as agents, any other login as a person, so it requires that list.
	AutonomousAgents   []string          `koanf:"autonomous_agents" yaml:"autonomous_agents"`       // Token clients (keys of auth.agent_clients) whose agents may start a task of a spec nobody approved yet (draft or review); it gives no right to approve.
	WebOnlyApproval    []string          `koanf:"web_only_approval" yaml:"web_only_approval"`       // Tenants whose specs are approved or rejected only in the web page; API, MCP and CLI are refused with a link to it.
	AgentSessionHeader string            `koanf:"agent_session_header" yaml:"agent_session_header"` // Name of the header that carries the calling session of an agent client; empty means X-Any-Sdd-Session.
}

// OIDC identifies the identity provider.
type OIDC struct {
	Issuer   string `koanf:"issuer" yaml:"issuer"`       // OIDC issuer URL (https, or http on a loopback host); empty disables token authentication.
	Audience string `koanf:"audience" yaml:"audience"`   // Expected token audience.
	ClientID string `koanf:"client_id" yaml:"client_id"` // Client ID used by login and the UI.

	TokenTypeCheck string   `koanf:"token_type_check" yaml:"token_type_check"` // bearer requires the typ claim "Bearer" of a Keycloak access token; none also accepts a token without typ, for providers that send none (Dex), and then an ID token without typ with the audience is accepted as an access token; any other typ value stays refused. Issuer, audience, signature and times are verified either way.
	ExtraScopes    []string `koanf:"extra_scopes" yaml:"extra_scopes"`         // Scopes that login and the web UI request on top of their own (openid; the web UI also profile), for example groups with Dex.
}

// Values of auth.oidc.token_type_check.
const (
	TokenTypeBearer = "bearer"
	TokenTypeNone   = "none"
)

// Claims names the token claim that carries groups and how they are renamed.
type Claims struct {
	Groups       string            `koanf:"groups" yaml:"groups"`               // Token claim that carries the group names: a top-level claim name, else a dotted path such as realm_access.roles.
	GroupsPrefix string            `koanf:"groups_prefix" yaml:"groups_prefix"` // Prefix stripped from group names that carry it, before groups_map applies.
	GroupsMap    map[string]string `koanf:"groups_map" yaml:"groups_map"`       // Renames token groups to the group names used in access blocks; a target may not be empty or "*".
}

// Tenancy configures tenant derivation.
type Tenancy struct {
	DefaultTenant string         `koanf:"default_tenant" yaml:"default_tenant"` // Tenant used when no tenants are declared.
	Tenants       []TenantConfig `koanf:"tenants" yaml:"tenants"`               // Tenants declared in config, merged by name across layers; a caller selects one of those its groups admit; enabled: false removes one.
	Feed          TenancyFeed    `koanf:"feed" yaml:"feed"`                     // Projects feed that adds tenants at run time.
}

type TenancyFeed struct {
	URL       string        `koanf:"url" yaml:"url"`               // Full URL of the projects feed (GET, ending in /projects). Empty turns the feed off.
	TokenFile string        `koanf:"token_file" yaml:"token_file"` // File with the projected service account token sent as the bearer token; read on every poll.
	Every     time.Duration `koanf:"every" yaml:"every"`           // Pause between polls, at least 1s.
	Stale     time.Duration `koanf:"stale" yaml:"stale"`           // After this long without a successful poll the feed tenants are dropped; declared tenants stay. At least every.
	Groups    []string      `koanf:"groups" yaml:"groups"`         // Token groups admitted to every feed tenant; at least one, never *.
	Reserved  []string      `koanf:"reserved" yaml:"reserved"`     // Tenant ids the feed may never add.
}

// TenantConfig declares one tenant and the groups admitted to it.
type TenantConfig struct {
	Name   string   `koanf:"name" yaml:"name"`     // Tenant id: lowercase letters, digits, - and _, at most 64 characters; unique.
	Groups []string `koanf:"groups" yaml:"groups"` // Token groups admitted to the tenant; at least one, never *.
	Access Access   `koanf:"access" yaml:"access"` // Role groups within the tenant; an empty block falls back to the top-level access block.
}

// Access names the groups holding each role. Admins hold every role.
type Access struct {
	Readers   []string `koanf:"readers" yaml:"readers"`     // Groups allowed to read specs, documents and tasks.
	Writers   []string `koanf:"writers" yaml:"writers"`     // Groups allowed to create and change specs, documents and tasks.
	Approvers []string `koanf:"approvers" yaml:"approvers"` // Groups allowed to approve or reject a spec in review.
	Admins    []string `koanf:"admins" yaml:"admins"`       // Groups with every role.
}

// IsZero reports whether no group is set in any role.
func (a Access) IsZero() bool {
	return len(a.Readers)+len(a.Writers)+len(a.Approvers)+len(a.Admins) == 0
}

// Local is the identity used by local, unauthenticated commands.
type Local struct {
	Principal Principal `koanf:"principal" yaml:"principal"` // Identity of local, unauthenticated commands.
}

// Principal is a subject with group memberships.
type Principal struct {
	Subject string   `koanf:"subject" yaml:"subject"` // Subject name.
	Groups  []string `koanf:"groups" yaml:"groups"`   // Group memberships; * (local only) matches every role group and is rejected everywhere else.
}

// Remote points the CLI at a remote instance when URL is set.
type Remote struct {
	URL   string `koanf:"url" yaml:"url"`     // Base URL of a remote any-sdd instance; when set, commands run against it.
	Token string `koanf:"token" yaml:"token"` // Bearer token sent to the remote; normally set through ANY_SDD_REMOTE__TOKEN.
}

// Server configures the HTTP listener and the roles it serves.
type Server struct {
	Listen    string   `koanf:"listen" yaml:"listen"`         // HTTP listen address.
	Roles     []string `koanf:"roles" yaml:"roles"`           // Roles the server runs: api, mcp, ui, worker.
	PublicURL string   `koanf:"public_url" yaml:"public_url"` // Externally visible base URL, used in OAuth metadata and links.
}

// Has reports whether the server runs role r.
func (s Server) Has(r Role) bool { return slices.Contains(s.Roles, string(r)) }

type Views struct {
	Listen string `koanf:"listen" yaml:"listen"` // Listen address of the view-model endpoints (/views/...), served behind the same authentication as /api/v1 on a port of their own, which also serves GET /metrics without a token.
}

// UI configures the web UI.
type UI struct {
	SessionKey string `koanf:"session_key" yaml:"session_key"` // Secret that seals UI sessions and cookies, at least 32 characters; normally ANY_SDD_UI_SESSION_KEY. How long a web login lasts is decided by the identity provider, not here.
}

// RAG configures pushing rendered specs and tasks into an any-rag instance.
type RAG struct {
	URL          string        `koanf:"url" yaml:"url"`                     // Base URL of the any-rag instance; required by the worker role and rag push.
	Token        string        `koanf:"token" yaml:"token"`                 // Bearer token sent to any-rag; normally set through ANY_SDD_RAG__TOKEN. Refused with an http rag.url other than loopback.
	TokenURL     string        `koanf:"token_url" yaml:"token_url"`         // OAuth token endpoint for the client credentials grant; with client_id and client_secret, replaces token.
	ClientID     string        `koanf:"client_id" yaml:"client_id"`         // OAuth client id for the client credentials grant.
	ClientSecret string        `koanf:"client_secret" yaml:"client_secret"` // OAuth client secret; normally set through ANY_SDD_RAG__CLIENT_SECRET. Exclusive with token; refused with an http rag.url or token_url other than loopback.
	Collection   string        `koanf:"collection" yaml:"collection"`       // any-rag collection the rendered documents are uploaded to.
	Interval     time.Duration `koanf:"interval" yaml:"interval"`           // Pause between worker pushes, at least 1s.
}

// Notify configures waking agents about the specs they subscribed to.
type Notify struct {
	URL        string            `koanf:"url" yaml:"url"`                 // Base URL of the wake receiver that takes POST /wake; the worker role runs the dispatcher when it is set.
	TokenFile  string            `koanf:"token_file" yaml:"token_file"`   // File holding the bearer token sent to the wake receiver, read on every call (a projected token or a mounted Secret); refused with an http notify.url other than loopback or an in-cluster service host (.svc, .svc.cluster.local).
	Interval   time.Duration     `koanf:"interval" yaml:"interval"`       // Pause between dispatcher passes, at least 1s.
	WakeAgents map[string]string `koanf:"wake_agents" yaml:"wake_agents"` // Tenant to the agent (<namespace>/<name>) that any-sdd subscribes to a spec of that tenant when it moves to review, so that approving wakes it; a spec label wake:<agent> names another and wake:none nobody; a tenant not listed has this off.
	Start      map[string]string `koanf:"start" yaml:"start"`             // Agent to the path under notify.url that starts a new session of it, sent the wake body when the subscription has no session or /wake answers 410; an agent not listed is never started. Requires auth.agent_clients; the receiver must deduplicate on idempotency_key.
	SpecURL    string            `koanf:"spec_url" yaml:"spec_url"`       // Link template of a spec page in wake messages and approval errors, {spec} is replaced by the spec name, {tenant} by the tenant, and a decision link adds #decision-<id>, so the page must render those anchors; empty means server.public_url + "/specs/{spec}" with decision links to its /approvals page (relative links when public_url is empty too).
}

// Issues configures the labels written on linked issues.
type Issues struct {
	Tenants      []string      `koanf:"tenants" yaml:"tenants"`           // Tenants whose issue links get a status label; empty (the default) writes nothing.
	Repositories []string      `koanf:"repositories" yaml:"repositories"` // Repositories that may be written to, each as host/owner/name (GitLab: host/group/project); any other is never touched.
	Interval     time.Duration `koanf:"interval" yaml:"interval"`         // Pause between update passes, at least 1s.
	GitHub       IssueSite     `koanf:"github" yaml:"github"`             // Access to github.com.
	GitLab       GitLab        `koanf:"gitlab" yaml:"gitlab"`             // Access to a GitLab server.
}

// GitLab is the GitLab server and the access to it.
type GitLab struct {
	URL       string `koanf:"url" yaml:"url"`               // Base URL of the server, without a path; refused over http other than loopback or an in-cluster service host.
	TokenFile string `koanf:"token_file" yaml:"token_file"` // File holding the API token, read on every request (a mounted Secret).
}

// IssueSite is the access to one issue tracker.
type IssueSite struct {
	TokenFile string `koanf:"token_file" yaml:"token_file"` // File holding the API token, read on every request (a mounted Secret).
}

// Default returns the configuration used when nothing else is set.
func Default() Config {
	return Config{
		DataDir:  defaultDataDir(),
		Database: Database{Driver: "sqlite"},
		Log:      Log{Level: "info", Format: "text"},
		Auth:     Auth{OIDC: OIDC{TokenTypeCheck: TokenTypeBearer}, Claims: Claims{Groups: "groups"}},
		Tenancy:  Tenancy{DefaultTenant: "default", Feed: TenancyFeed{Every: 30 * time.Second, Stale: 5 * time.Minute}},
		Local:    Local{Principal: Principal{Subject: "local", Groups: []string{"*"}}},
		Server:   Server{Listen: "127.0.0.1:8080", Roles: []string{string(RoleAPI), string(RoleMCP), string(RoleUI)}},
		Views:    Views{Listen: "127.0.0.1:8081"},
		UI:       UI{SessionKey: varOpen + envSessionKey + "}"},
		RAG:      RAG{Collection: "sdd", Interval: 30 * time.Second},
		Notify:   Notify{Interval: 30 * time.Second},
		Issues:   Issues{Interval: 30 * time.Second, GitLab: GitLab{URL: "https://gitlab.com"}},
		Update:   Update{Notice: true},
	}
}

func defaultDataDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".", "any-sdd")
	}
	return filepath.Join(home, ".local", "share", "any-sdd")
}

// Update configures how the program tells about its own releases.
type Update struct {
	Notice bool `koanf:"notice" yaml:"notice"` // Look for a newer release on GitHub at most once a day and tell about it on stderr. Only release and go install builds look; nothing is sent but the request for the release page.
}

// Role is one thing a server instance does.
type Role string

// Server roles.
const (
	RoleAPI    Role = "api"
	RoleMCP    Role = "mcp"
	RoleUI     Role = "ui"
	RoleWorker Role = "worker"
)
