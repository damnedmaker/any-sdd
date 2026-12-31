package web

import (
	"html"
	"html/template"
	"net/http"
	"regexp"
	"strings"

	"github.com/damnedmaker/any-sdd/internal/sdd"
)

const tenantParam = "tenant"

// selected is the tenant a request asks for: header, query, cookie. Not trusted: Select checks it.
func (o *OIDC) selected(r *http.Request, s session) string {
	if t := r.Header.Get(sdd.TenantHeader); t != "" {
		return t
	}
	if t := r.URL.Query().Get(tenantParam); t != "" {
		return t
	}
	return o.chosen(r, s)
}

// namesTenant reports whether a request itself says which tenant it is for.
func namesTenant(r *http.Request) bool {
	return r.URL.Query().Get(tenantParam) != "" || r.Header.Get(sdd.TenantHeader) != ""
}

// linkTenant is the tenant the links of an answer name: p's, for a session
// login with several tenants; else "".
func (h *handler) linkTenant(r *http.Request, p sdd.Principal) sdd.TenantID {
	o := h.o.OIDC
	if o == nil || r.Header.Get("Authorization") != "" || len(o.c.Tenants(p.Groups)) < 2 {
		return ""
	}
	return p.TenantID
}

// remember stores t as the choice of s in the cookie; choose and guard use it.
func (o *OIDC) remember(w http.ResponseWriter, s session, t string) error {
	v, err := o.m.Seal("tenant", tenantChoice{Subject: s.Subject, Tenant: t})
	if err != nil {
		return err
	}
	o.m.SetCookie(w, tenantCookie, v)
	return nil
}

// movedTo is the address of a spec, task or to-do page in the tenant that has the item
// when the link names another one (admin move-spec), else "". It looks only in
// tenants granted to the login, with its rights there, so an item elsewhere
// stays indistinguishable from one that does not exist. Spec names, unlike ids,
// can repeat across tenants: several matches lead nowhere.
func (h *handler) movedTo(r *http.Request) string {
	o, named := h.o.OIDC, r.URL.Query().Get(tenantParam)
	if o == nil || named == "" || r.Method != http.MethodGet || isHTMX(r) || r.Header.Get("Authorization") != "" || r.Header.Get(sdd.TenantHeader) != "" {
		return ""
	}
	s, err := o.session(r)
	if err != nil {
		return ""
	}
	to := ""
	for _, t := range o.c.Tenants(s.Groups) {
		p, err := o.c.Select(s.principal(), string(t))
		if err != nil || !h.has(r, o.c.Resolve(p)) {
			continue
		}
		if to != "" || string(t) == named { // named has it: something else is missing
			return ""
		}
		to = sdd.WithTenant(r.URL.RequestURI(), t)
	}
	return to
}

// has reports whether p can read the spec, task or to-do that the path of r names.
func (h *handler) has(r *http.Request, p sdd.Principal) bool {
	if name := r.PathValue("spec"); name != "" {
		_, err := h.o.Service.GetSpec(r.Context(), p, name)
		return err == nil
	}
	id, err := taskID(r.PathValue("id"))
	switch {
	case err != nil:
	case strings.HasPrefix(r.URL.Path, "/todo/"):
		_, err = h.findTodo(r.Context(), p, int64(id))
	default:
		_, err = h.o.Service.GetTask(r.Context(), p, id)
	}
	return err == nil
}

var siteAttr = regexp.MustCompile(`\b(href|action|data-src|data-approvals)="(/[^"]*)"`)

// sitePath reports whether v is a path of this site that is shown per tenant.
func sitePath(v string) bool {
	return strings.HasPrefix(v, "/") && !strings.HasPrefix(v, "//") && !strings.HasPrefix(v, "/static/") && !strings.HasPrefix(v, "/auth/")
}

// tenantLinks adds the tenant to the site paths of a rendered page.
func tenantLinks(page []byte, t sdd.TenantID) []byte {
	return siteAttr.ReplaceAllFunc(page, func(m []byte) []byte {
		sub := siteAttr.FindSubmatch(m)
		v := html.UnescapeString(string(sub[2]))
		if !sitePath(v) {
			return m
		}
		return []byte(string(sub[1]) + `="` + template.HTMLEscapeString(sdd.WithTenant(v, t)) + `"`)
	})
}

// tenantWriter adds the tenant to a Location header that is a site path.
type tenantWriter struct {
	http.ResponseWriter
	tenant sdd.TenantID
}

func (w tenantWriter) WriteHeader(code int) {
	if loc := w.Header().Get("Location"); sitePath(loc) {
		w.Header().Set("Location", sdd.WithTenant(loc, w.tenant))
	}
	w.ResponseWriter.WriteHeader(code)
}
