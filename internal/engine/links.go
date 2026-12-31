package engine

import (
	"strings"

	"github.com/damnedmaker/any-sdd/internal/config"
	"github.com/damnedmaker/any-sdd/internal/sdd"
)

// LinkTenant is the tenant links name: t when the server is configured for
// several tenants, else "".
func (e *Engine) LinkTenant(t sdd.TenantID) sdd.TenantID {
	if len(e.tenantConfigs()) > 1 || e.cfg.Tenancy.Feed.URL != "" {
		return t
	}
	return ""
}

func (e *Engine) publicURL() string { return strings.TrimRight(e.cfg.Server.PublicURL, "/") }

// pageURL is the page of r in the web UI; "" without public_url or the ui role.
func (e *Engine) pageURL(t sdd.TenantID, r sdd.Ref) string {
	kind := "/tasks/"
	if r.Type == sdd.NodeSpec {
		kind = "/specs/"
	}
	return e.uiURL(t, kind+r.String())
}

// uiURL is path in the web UI of tenant t; "" without public_url or the ui role.
func (e *Engine) uiURL(t sdd.TenantID, path string) string {
	u := e.publicURL()
	if u == "" || !e.cfg.Server.Has(config.RoleUI) {
		return ""
	}
	return sdd.WithTenant(u+path, e.LinkTenant(t))
}

// withTodoURL is td with the address of its page.
func (e *Engine) withTodoURL(t sdd.TenantID, td sdd.Todo) sdd.Todo {
	td.URL = e.uiURL(t, "/todo/"+td.Ref().String())
	return td
}
