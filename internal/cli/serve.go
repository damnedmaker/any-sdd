package cli

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/damnedmaker/any-sdd/internal/api"
	"github.com/damnedmaker/any-sdd/internal/auth"
	"github.com/damnedmaker/any-sdd/internal/config"
	"github.com/damnedmaker/any-sdd/internal/engine"
	"github.com/damnedmaker/any-sdd/internal/issues"
	"github.com/damnedmaker/any-sdd/internal/mcpserver"
	"github.com/damnedmaker/any-sdd/internal/notify"
	"github.com/damnedmaker/any-sdd/internal/ragpush"
	"github.com/damnedmaker/any-sdd/internal/sdd"
	"github.com/damnedmaker/any-sdd/internal/skills"
	"github.com/damnedmaker/any-sdd/internal/tenancyfeed"
	"github.com/damnedmaker/any-sdd/internal/web"
)

// WithOnListen registers a callback that serve calls with the bound address
// once it listens (tests use it to find the port of ":0").
func WithOnListen(f func(net.Addr)) RootOption {
	return func(d *rootDeps) { d.onListen = f }
}

func newServeCmd(deps *rootDeps) *cobra.Command {
	var listen string
	var insecure bool
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Run the HTTP service (API, MCP and web UI, per server.roles)",
		Long: "Serve the HTTP API, the MCP endpoint and the web UI, as selected by server.roles.\n\n" +
			"With auth.oidc.issuer set every request needs a bearer token from that issuer. Without it every client acts as the local principal, " +
			"so a listen address that is not loopback is refused unless --insecure is given.\n\n" +
			"A local tenant (--tenant or ANY_SDD_TENANT) applies only without an issuer.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := loadConfig(cmd)
			if err != nil {
				return err
			}
			if err := cfg.ValidateServe(); err != nil {
				return &ConfigError{Err: err}
			}
			if cmd.Flags().Changed("listen") {
				cfg.Server.Listen = listen
			}
			if err := api.CheckBind(cfg.Server.Listen, cfg.Auth.OIDC.Issuer != "", insecure); err != nil {
				return &ConfigError{Err: err}
			}
			if cfg.Server.Has(config.RoleAPI) {
				if err := api.CheckBind(cfg.Views.Listen, cfg.Auth.OIDC.Issuer != "", insecure); err != nil {
					return &ConfigError{Err: err}
				}
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			return runServe(ctx, cmd, cfg, deps)
		},
	}
	cmd.Flags().StringVar(&listen, "listen", "", "listen address (overrides server.listen)")
	cmd.Flags().BoolVar(&insecure, "insecure", false, "allow a non-loopback listen address without authentication")
	return cmd
}

func runServe(ctx context.Context, cmd *cobra.Command, cfg *config.Config, deps *rootDeps) (err error) {
	log := NewLogger(cmd.ErrOrStderr(), cfg.Log.Level, cfg.Log.Format)
	if cfg.Remote.URL != "" {
		log.Warn("remote.url is ignored by serve: serve always uses its own database")
	}
	tenant := ""
	if cfg.Auth.OIDC.Issuer == "" {
		if tenant, err = localTenant(cmd); err != nil {
			return err
		}
	}
	e, err := engine.New(ctx, cfg, tenant)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, e.Close()) }()
	e.SetLogger(log)
	swaps := []func([]config.TenantConfig){e.SetFeed}
	o := api.Options{Log: log, Ready: e.Ping, Auth: api.Local(e.LocalPrincipal())}
	var login *web.OIDC
	if iss := cfg.Auth.OIDC.Issuer; iss != "" {
		v, err := auth.New(ctx, cfg.Auth, cfg.Tenancy, e.Resolve)
		if err != nil {
			return err
		}
		o.Auth, o.Tenants = v.Authenticate, v.ListTenants
		swaps = append(swaps, v.SetFeed)
		o.Resource = api.NewProtectedResource(cfg.Server.PublicURL, iss)
		if cfg.Server.Has(config.RoleUI) {
			login, err = web.NewOIDC(ctx, web.OIDCConfig{
				Issuer: iss, ClientID: cfg.Auth.OIDC.ClientID, RedirectURL: strings.TrimRight(cfg.Server.PublicURL, "/") + "/auth/callback",
				SessionKey: cfg.UI.SessionKey, Sessions: e.Sessions(), SigningAlgs: auth.SigningAlgs,
				Map: v.MapClaims, Select: v.Select, Tenants: v.Tenants, Resolve: e.Resolve, Log: log,
				ExtraScopes: cfg.Auth.OIDC.ExtraScopes,
			})
			if err != nil {
				return err
			}
		}
	}
	if fc := cfg.Tenancy.Feed; fc.URL != "" && tenant == "" {
		declared := make([]string, 0, len(cfg.Tenancy.Tenants)+1)
		declared = append(declared, cfg.Tenancy.DefaultTenant)
		for _, t := range cfg.Tenancy.Tenants {
			declared = append(declared, t.Name)
		}
		fol := tenancyfeed.New(tenancyfeed.Options{
			URL: fc.URL, TokenFile: fc.TokenFile, Every: fc.Every, Stale: fc.Stale, Groups: fc.Groups,
			Reserved: fc.Reserved, Declared: declared, Log: log,
			Apply: func(t []config.TenantConfig) {
				for _, swap := range swaps {
					swap(t)
				}
			},
		})
		fctx, stopFeed := context.WithCancel(ctx)
		feedDone := make(chan struct{})
		go func() { fol.Run(fctx); close(feedDone) }()
		defer func() { stopFeed(); <-feedDone }()
	}
	if cfg.Server.Has(config.RoleAPI) {
		o.Service = e
	}
	if cfg.Server.Has(config.RoleMCP) {
		reviewURL := ""
		if cfg.Server.Has(config.RoleUI) {
			reviewURL = cfg.Server.PublicURL
		}
		tenants := e.LinkTenant("x") != ""
		o.MCP = mcpserver.Handler(e, func(ctx context.Context) (sdd.Principal, error) {
			if p, ok := api.PrincipalFrom(ctx); ok {
				return p, nil
			}
			return sdd.Principal{}, &sdd.Unauthenticated{Reason: "no principal"}
		}, log, mcpserver.Options{Instructions: skills.Instructions(reviewURL, tenants), Skill: skills.Full(reviewURL, tenants)})
	}
	deliveries := &notify.Metrics{}
	if cfg.Server.Has(config.RoleWorker) {
		principals := func() []sdd.Principal {
			var out []sdd.Principal
			for _, t := range e.Tenants() {
				out = append(out, sdd.Principal{Subject: "any-sdd-worker", TenantID: t, AllGroups: true})
			}
			return out
		}
		wctx, stopWorker := context.WithCancel(ctx)
		var runs []chan error
		start := func(run func(context.Context) error) {
			done := make(chan error, 1)
			runs = append(runs, done)
			go func() { done <- run(wctx) }()
		}
		if cfg.RAG.URL != "" {
			p := &ragpush.Pusher{Svc: e, Src: e, HTTP: ragpush.HTTPClient(ctx, cfg.RAG),
				URL: cfg.RAG.URL, Token: cfg.RAG.Token, Collection: cfg.RAG.Collection, Log: log, UIURL: cfg.Server.PublicURL, LinkTenant: e.LinkTenant}
			start(func(c context.Context) error { return p.Run(c, principals, cfg.RAG.Interval) })
		}
		if cfg.Notify.URL != "" {
			n := &notify.Notifier{Src: e, HTTP: &http.Client{Timeout: 30 * time.Second}, Tenants: e.Tenants, URL: cfg.Notify.URL, TokenFile: cfg.Notify.TokenFile,
				Start: cfg.Notify.Start, Metrics: deliveries, Log: log}
			start(func(c context.Context) error { return n.Run(c, cfg.Notify.Interval) })
		}
		if len(cfg.Issues.Tenants) > 0 {
			u, tenants, _ := issueUpdater(cfg.Issues, e, e.Tenants, log)
			start(func(c context.Context) error { return u.Run(c, tenants, cfg.Issues.Interval) })
		}
		defer func() {
			stopWorker()
			for _, done := range runs {
				err = errors.Join(err, <-done)
			}
		}()
	}
	if cfg.Server.Has(config.RoleUI) {
		o.UI = web.New(web.Options{Service: e, Auth: o.Auth, Resource: o.Resource, OIDC: login, RAGURL: cfg.RAG.URL, Log: log})
	}
	ln, err := net.Listen("tcp", cfg.Server.Listen)
	if err != nil {
		return err
	}
	if deps.onListen != nil {
		deps.onListen(ln.Addr())
	}
	srv := api.New(o)
	var extra []api.Listener
	if cfg.Server.Has(config.RoleAPI) {
		vln, err := net.Listen("tcp", cfg.Views.Listen)
		if err != nil {
			return err
		}
		// metrics take no token, so they are on the port the ingress does not route
		views := http.NewServeMux()
		ragMetrics := ragpush.Metrics(e, e.Tenants, log)
		_, _, issueTenants := issueUpdater(cfg.Issues, e, e.Tenants, log)
		issueMetrics := issues.Metrics(e, issueTenants, log)
		views.HandleFunc("GET /metrics", func(w http.ResponseWriter, r *http.Request) {
			deliveries.ServeHTTP(w, r)
			if cfg.RAG.URL != "" {
				ragMetrics(w, r)
			}
			if len(cfg.Issues.Tenants) > 0 {
				issueMetrics(w, r)
			}
		})
		views.Handle("/", web.Views(e, srv.JSON))
		extra = append(extra, api.Listener{Ln: vln, Handler: views})
		log.Info("serving views", "addr", vln.Addr().String())
	}
	log.Info("serving", "addr", ln.Addr().String(), "roles", cfg.Server.Roles)
	return srv.Serve(ctx, ln, extra...)
}
